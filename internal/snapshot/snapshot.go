package snapshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"squirrel-manager/internal/rime"
)

// Type distinguishes lightweight config snapshots from full snapshots that include *.userdb.
type Type string

const (
	TypeConfig Type = "config"
	TypeFull   Type = "full"
)

// Trigger records whether the snapshot was user-initiated or automatic.
type Trigger string

const (
	TriggerManual Trigger = "manual"
	TriggerAuto   Trigger = "auto"
)

// ErrSquirrelRunningForUserDB is returned when restoring *.userdb while Squirrel is running.
var ErrSquirrelRunningForUserDB = errors.New("检测到鼠须管正在运行，恢复用户词库（*.userdb）前请先切到其他输入法并退出鼠须管，以免损坏 LevelDB")

// MaxUnknownFileBytes caps unknown files included in config snapshots (2 MB) so large
// language models or unmanifested dictionaries do not bloat snapshots.
const MaxUnknownFileBytes int64 = 2 * 1024 * 1024

// FileEntry records one backed-up file inside a snapshot manifest.
type FileEntry struct {
	RelPath  string            `json:"rel_path"`
	Category rime.FileCategory `json:"category"`
	Size     int64             `json:"size"`
	SHA256   string            `json:"sha256"`
}

// ExcludedEntry records a file or directory intentionally skipped during snapshot creation.
type ExcludedEntry struct {
	RelPath string `json:"rel_path"`
	Reason  string `json:"reason"`
}

// UpdateDelta records only files introduced by this update, with the exact
// content that may be removed on rollback. Older snapshots have no delta.
type UpdateDelta struct {
	Added map[string]string `json:"added,omitempty"`
}

// Info is the persisted metadata stored in APP_DIR/snapshots/<id>/manifest.json.
type Info struct {
	ID                     string          `json:"id"`
	CreatedAt              time.Time       `json:"created_at"`
	Type                   Type            `json:"type"`
	Trigger                Trigger         `json:"trigger"`
	Reason                 string          `json:"reason"`
	AppVersion             string          `json:"app_version"`
	RimeIceCommit          string          `json:"rime_ice_commit,omitempty"`
	IncludesUserDB         bool            `json:"includes_userdb"`
	Update                 *UpdateDelta    `json:"update,omitempty"`
	UpstreamManifestSHA256 string          `json:"upstream_manifest_sha256,omitempty"`
	HasUpstreamManifest    bool            `json:"has_upstream_manifest"`
	FileCount              int             `json:"file_count"`
	TotalBytes             int64           `json:"total_bytes"`
	Files                  []FileEntry     `json:"files"`
	Excluded               []ExcludedEntry `json:"excluded,omitempty"`
}

// CreateOptions configures what a snapshot captures.
type CreateOptions struct {
	Type               Type
	Trigger            Trigger
	Reason             string
	RimeIceCommit      string
	Update             *UpdateDelta
	ExtraUpstreamPaths []string // Specific upstream files (e.g. overwritten/deleted in an update) to capture for rollback
}

// RestoreOptions configures snapshot restore behavior.
type RestoreOptions struct {
	Preview             *Comparison
	IncludeUserDB       bool
	SquirrelRunningFunc func() bool // Optional override for unit tests; defaults to rime.IsSquirrelRunning
}

// RestoreResult summarizes what Restore performed.
type RestoreResult struct {
	PreRestoreSnapshotID string
	RestoredFiles        int
	RestoredUserDB       bool
}

// Create captures a snapshot of RIME_DIR into APP_DIR/snapshots/<timestamp>/.
func Create(paths rime.Paths, opts CreateOptions) (Info, error) {
	if opts.Type == "" {
		opts.Type = TypeConfig
	}
	if opts.Trigger == "" {
		opts.Trigger = TriggerManual
	}
	if strings.TrimSpace(opts.Reason) == "" {
		opts.Reason = "手动快照"
	}

	now := time.Now()
	if err := os.MkdirAll(paths.SnapshotsDir(), 0o755); err != nil {
		return Info{}, err
	}
	snapDir, err := os.MkdirTemp(paths.SnapshotsDir(), now.Format("20060102-150405")+"-")
	if err != nil {
		return Info{}, err
	}
	id := filepath.Base(snapDir)
	filesDir := filepath.Join(snapDir, "files")
	if err := os.Mkdir(filesDir, 0o755); err != nil {
		_ = os.RemoveAll(snapDir)
		return Info{}, fmt.Errorf("创建快照目录失败: %w", err)
	}

	cleanupOnErr := func() {
		_ = os.RemoveAll(snapDir)
	}

	// Load current upstream manifest (if any) so ClassifyPath knows upstream vs unknown
	var upstreamSet map[string]struct{}
	var manifestHash string
	if mdata, err := os.ReadFile(paths.ManifestPath()); err == nil {
		var am rime.AppManifest
		if json.Unmarshal(mdata, &am) == nil {
			keys := make([]string, 0, len(am.Files))
			for k := range am.Files {
				keys = append(keys, k)
			}
			upstreamSet = rime.NormalizeManifestSet(keys)
			if opts.RimeIceCommit == "" {
				opts.RimeIceCommit = am.Commit
			}
			if err := rime.AtomicWriteFile(filepath.Join(snapDir, "upstream_manifest.json"), mdata, 0o644); err != nil {
				cleanupOnErr()
				return Info{}, err
			}
			manifestHash = fmt.Sprintf("%x", sha256.Sum256(mdata))
		} else if opts.Update != nil {
			cleanupOnErr()
			return Info{}, errors.New("上游文件清单损坏，无法创建更新快照")
		}
	} else if !os.IsNotExist(err) {
		cleanupOnErr()
		return Info{}, err
	}

	extraSet := rime.NormalizeManifestSet(opts.ExtraUpstreamPaths)

	info := Info{
		ID:                     id,
		CreatedAt:              now,
		Type:                   opts.Type,
		Trigger:                opts.Trigger,
		Reason:                 opts.Reason,
		AppVersion:             rime.AppVersion,
		RimeIceCommit:          opts.RimeIceCommit,
		HasUpstreamManifest:    manifestHash != "",
		UpstreamManifestSHA256: manifestHash,
		Update:                 opts.Update,
	}

	// Known large upstream dictionary directories (cn_dicts/en_dicts) that should not bloat config snapshots
	// when no app manifest exists. Smaller lua/opencc/others files (<2MB) ARE included so user custom Lua
	// scripts are never missed.
	knownUpstreamDirs := map[string]bool{
		"cn_dicts": true,
		"en_dicts": true,
	}
	hasExtraInDir := func(dirName string) bool {
		prefix := dirName + "/"
		for k := range extraSet {
			if strings.HasPrefix(k, prefix) {
				return true
			}
		}
		return false
	}

	// Walk RIME_DIR and copy eligible files
	if st, err := os.Stat(paths.RimeDir); err != nil && !os.IsNotExist(err) {
		cleanupOnErr()
		return Info{}, err
	} else if err == nil && st.IsDir() {
		root, err := filepath.EvalSymlinks(paths.RimeDir)
		if err != nil {
			cleanupOnErr()
			return Info{}, err
		}
		var copier rime.FileCopier
		walkErr := filepath.WalkDir(root, func(fullPath string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			rel, rerr := filepath.Rel(root, fullPath)
			if rerr != nil || rel == "." {
				return rerr
			}
			relSlash := filepath.ToSlash(rel)
			lowerRel := strings.ToLower(relSlash)

			// Never back up .git/, build/, trash/, or .DS_Store
			if d.IsDir() {
				if lowerRel == ".git" || lowerRel == "build" || lowerRel == "trash" {
					return filepath.SkipDir
				}
				if knownUpstreamDirs[lowerRel] && !hasExtraInDir(lowerRel) {
					info.Excluded = append(info.Excluded, ExcludedEntry{
						RelPath: relSlash + "/",
						Reason:  "已知上游词库/脚本目录（可由上游重下，不纳入配置快照）",
					})
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Base(relSlash) == ".DS_Store" {
				return nil
			}

			cat := rime.ClassifyPath(relSlash, upstreamSet)
			_, isExtra := extraSet[lowerRel]
			shouldInclude := false
			switch cat {
			case rime.CategoryPatch, rime.CategoryPhrase, rime.CategoryState:
				shouldInclude = true
			case rime.CategoryUnknown:
				// Exclude files inside known upstream dirs unless explicitly requested via ExtraUpstreamPaths
				firstSeg := lowerRel
				if idx := strings.IndexByte(lowerRel, '/'); idx >= 0 {
					firstSeg = lowerRel[:idx]
				}
				if knownUpstreamDirs[firstSeg] && !isExtra {
					shouldInclude = false
				} else if fi, ferr := d.Info(); ferr == nil && fi.Size() > MaxUnknownFileBytes && !isExtra {
					info.Excluded = append(info.Excluded, ExcludedEntry{
						RelPath: relSlash,
						Reason:  fmt.Sprintf("超过 %d MB 的未知大文件（不纳入配置快照）", MaxUnknownFileBytes/(1024*1024)),
					})
					shouldInclude = false
				} else {
					shouldInclude = true
				}
			case rime.CategoryUserDB:
				if opts.Type == TypeFull {
					shouldInclude = true
					info.IncludesUserDB = true
				}
			case rime.CategoryUpstream:
				if isExtra {
					shouldInclude = true
				}
			case rime.CategoryGenerated:
				shouldInclude = false
			}

			if !shouldInclude && isExtra && cat != rime.CategoryUserDB && cat != rime.CategoryGenerated {
				shouldInclude = true
			}

			if !shouldInclude {
				return nil
			}

			dstPath := filepath.Join(filesDir, filepath.FromSlash(relSlash))
			size, hash, err := copier.Copy(fullPath, dstPath, "", nil)
			if err != nil {
				return fmt.Errorf("备份文件 %s 失败: %w", relSlash, err)
			}
			info.Files = append(info.Files, FileEntry{
				RelPath:  relSlash,
				Category: cat,
				Size:     size,
				SHA256:   hash,
			})
			info.FileCount++
			info.TotalBytes += size
			return nil
		})
		if walkErr != nil {
			cleanupOnErr()
			return Info{}, walkErr
		}
	}

	sort.Slice(info.Files, func(i, j int) bool {
		return info.Files[i].RelPath < info.Files[j].RelPath
	})

	manifestBytes, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		cleanupOnErr()
		return Info{}, err
	}
	if err := rime.AtomicWriteFile(filepath.Join(snapDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		cleanupOnErr()
		return Info{}, err
	}
	return info, nil
}

// Load reads the full manifest only for a selected snapshot.
func Load(paths rime.Paths, id string) (Info, error) {
	if !isSafeSnapshotID(id) {
		return Info{}, errors.New("无效的快照 ID")
	}
	data, err := os.ReadFile(filepath.Join(paths.SnapshotsDir(), id, "manifest.json"))
	if err != nil {
		return Info{}, fmt.Errorf("读取快照清单失败: %w", err)
	}
	var info Info
	if err := json.Unmarshal(data, &info); err != nil {
		return Info{}, fmt.Errorf("解析快照清单失败: %w", err)
	}
	if info.ID != id || info.FileCount != len(info.Files) {
		return Info{}, errors.New("快照清单不完整或 ID 不匹配")
	}
	return info, nil
}

// List returns newest-first summaries. File hashes, exclusions and update
// deltas are intentionally left out. Use Load for comparison or details.
func List(paths rime.Paths) ([]Info, error) {
	return ListContext(context.Background(), paths)
}

// ListContext stops scanning manifests when the backup page goes away.
func ListContext(ctx context.Context, paths rime.Paths) ([]Info, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(paths.SnapshotsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]Info, 0, len(entries))
	var buffer bytes.Buffer
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !e.IsDir() {
			continue
		}
		mpath := filepath.Join(paths.SnapshotsDir(), e.Name(), "manifest.json")
		f, err := os.Open(mpath)
		if err != nil {
			continue
		}
		buffer.Reset()
		_, readErr := buffer.ReadFrom(f)
		_ = f.Close()
		if readErr != nil {
			continue
		}
		// Skip arrays without allocating one object or string per entry.
		var row struct {
			ID             string    `json:"id"`
			CreatedAt      time.Time `json:"created_at"`
			Type           Type      `json:"type"`
			Trigger        Trigger   `json:"trigger"`
			Reason         string    `json:"reason"`
			IncludesUserDB bool      `json:"includes_userdb"`
			FileCount      int       `json:"file_count"`
			TotalBytes     int64     `json:"total_bytes"`
		}
		if json.Unmarshal(buffer.Bytes(), &row) == nil && row.ID == e.Name() && isSafeSnapshotID(row.ID) {
			out = append(out, Info{ID: row.ID, CreatedAt: row.CreatedAt, Type: row.Type, Trigger: row.Trigger, Reason: row.Reason, IncludesUserDB: row.IncludesUserDB, FileCount: row.FileCount, TotalBytes: row.TotalBytes})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

// Delete removes a snapshot directory by ID.
func Delete(paths rime.Paths, id string) error {
	if !isSafeSnapshotID(id) {
		return errors.New("无效的快照 ID")
	}
	target := filepath.Join(paths.SnapshotsDir(), id)
	return os.RemoveAll(target)
}

// Prune removes the oldest snapshots when total count exceeds keep, returning how many were deleted.
func Prune(paths rime.Paths, keep int) (int, error) {
	if keep <= 0 {
		return 0, nil
	}
	list, err := List(paths)
	if err != nil || len(list) <= keep {
		return 0, err
	}
	deleted := 0
	for _, s := range list[keep:] {
		if err := Delete(paths, s.ID); err == nil {
			deleted++
		}
	}
	return deleted, nil
}

// Restore restores a snapshot into RIME_DIR.
// Always creates an automatic pre-restore snapshot first.
// Refuses to overwrite *.userdb while Squirrel is running.
func Restore(paths rime.Paths, id string, opts RestoreOptions) (RestoreResult, error) {
	info, err := Load(paths, id)
	if err != nil {
		return RestoreResult{}, err
	}
	snapDir := filepath.Join(paths.SnapshotsDir(), id)
	if preview := opts.Preview; preview != nil && (preview.targetHash != manifestDigest(info) || preview.includeUserDB != opts.IncludeUserDB) {
		return RestoreResult{}, errors.New("快照或恢复选项已变化，请重新对比")
	}
	if info.IncludesUserDB && opts.IncludeUserDB {
		checkRunning := opts.SquirrelRunningFunc
		if checkRunning == nil {
			checkRunning = rime.IsSquirrelRunning
		}
		if checkRunning() {
			return RestoreResult{}, ErrSquirrelRunningForUserDB
		}
	}

	extra, upstream, err := verifySnapshot(snapDir, info, opts)
	if err != nil {
		return RestoreResult{}, err
	}
	typ := TypeConfig
	if info.IncludesUserDB && opts.IncludeUserDB {
		typ = TypeFull
	}

	preSnap, err := Create(paths, CreateOptions{
		Type:               typ,
		ExtraUpstreamPaths: extra,
		Trigger:            TriggerAuto,
		Reason:             "恢复前自动快照",
	})
	if err != nil {
		return RestoreResult{}, fmt.Errorf("恢复前自动快照失败，已中止恢复: %w", err)
	}

	filesDir := filepath.Join(snapDir, "files")
	var copier rime.FileCopier
	result := RestoreResult{PreRestoreSnapshotID: preSnap.ID}
	if opts.Preview != nil {
		if err := opts.Preview.checkBackup(preSnap); err != nil {
			return result, err
		}
	}
	for _, f := range info.Files {
		if f.Category == rime.CategoryUserDB && !opts.IncludeUserDB {
			continue
		}
		dst := filepath.Join(paths.RimeDir, filepath.FromSlash(f.RelPath))
		var expected *rime.FileFingerprint
		if opts.Preview != nil {
			fp := opts.Preview.before[f.RelPath]
			expected = &fp
		}
		if _, _, werr := copier.Copy(filepath.Join(filesDir, f.RelPath), dst, f.SHA256, expected); werr != nil {
			return result, fmt.Errorf("恢复文件 %s 失败: %w", f.RelPath, werr)
		}
		result.RestoredFiles++
		if f.Category == rime.CategoryUserDB {
			result.RestoredUserDB = true
		}
	}

	if info.Update != nil {
		if err := removeUnchangedAdditions(paths.RimeDir, info.Update.Added, preSnap.Files); err != nil {
			return result, err
		}
	}
	if info.HasUpstreamManifest {
		err = rime.AtomicWriteFile(paths.ManifestPath(), upstream, 0o644)
	} else if info.Update != nil {
		// First install: there was no manager-owned manifest before the update.
		err = os.Remove(paths.ManifestPath())
		if os.IsNotExist(err) {
			err = nil
		}
	}
	if err != nil {
		return result, fmt.Errorf("恢复上游文件清单失败: %w", err)
	}

	return result, nil
}

func verifySnapshot(snapDir string, info Info, opts RestoreOptions) ([]string, []byte, error) {
	// Verify all selected files before changing any local file. Recheck each
	// buffer on the second pass so memory use stays bounded by the largest file.
	filesDir := filepath.Join(snapDir, "files")
	var extra []string
	var copier rime.FileCopier
	for _, f := range info.Files {
		category := rime.ClassifyPath(f.RelPath, nil)
		if !filepath.IsLocal(f.RelPath) || filepath.Clean(f.RelPath) != f.RelPath || f.RelPath == "." || category == rime.CategoryGenerated {
			return nil, nil, fmt.Errorf("无效快照路径 %q", f.RelPath)
		}
		if category == rime.CategoryUserDB {
			if !info.IncludesUserDB || f.Category != rime.CategoryUserDB {
				return nil, nil, errors.New("快照词库信息不一致")
			}
			if !opts.IncludeUserDB {
				continue
			}
		}
		size, hash, err := copier.Digest(filepath.Join(filesDir, f.RelPath))
		if err != nil {
			return nil, nil, fmt.Errorf("读取快照文件 %s 失败: %w", f.RelPath, err)
		}
		if size != f.Size || hash != f.SHA256 {
			return nil, nil, fmt.Errorf("快照文件 %s 大小或 SHA-256 校验失败", f.RelPath)
		}
		extra = append(extra, f.RelPath)
	}
	var upstream []byte
	var err error
	if info.HasUpstreamManifest {
		upstream, err = os.ReadFile(filepath.Join(snapDir, "upstream_manifest.json"))
		var am rime.AppManifest
		if err != nil || json.Unmarshal(upstream, &am) != nil || (info.UpstreamManifestSHA256 != "" && fmt.Sprintf("%x", sha256.Sum256(upstream)) != info.UpstreamManifestSHA256) {
			return nil, nil, errors.New("快照中的上游文件清单校验失败")
		}
	}
	if info.Update != nil {
		for rel := range info.Update.Added {
			if !validUpdatePath(rel) {
				return nil, nil, fmt.Errorf("快照中新增文件路径无效 %q", rel)
			}
			extra = append(extra, rel)
		}
	}
	return extra, upstream, nil
}

// Only delete files that were backed up just now and still match the update.
// A symlink or a user edit after the update always wins.
func removeUnchangedAdditions(dir string, added map[string]string, backedUp []FileEntry) error {
	for _, f := range backedUp {
		if hash, ok := added[f.RelPath]; !ok || hash != f.SHA256 {
			continue
		}
		path := filepath.Join(dir, f.RelPath)
		st, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			continue
		}
		fp, err := rime.ReadFingerprint(path)
		if err != nil {
			return err
		}
		if fp.Exists && fp.SHA256 == f.SHA256 {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}

func isSafeSnapshotID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	return !strings.ContainsAny(id, `/\`) && !strings.Contains(id, "..")
}

func validUpdatePath(rel string) bool {
	if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel || strings.HasPrefix(strings.ToLower(rel), ".git") {
		return false
	}
	return rime.CanDelete(rime.ClassifyPath(rel, rime.NormalizeManifestSet([]string{rel})))
}
