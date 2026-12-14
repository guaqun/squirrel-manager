package snapshot

import (
	"crypto/sha256"
	"encoding/hex"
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

// Info is the persisted metadata stored in APP_DIR/snapshots/<id>/manifest.json.
type Info struct {
	ID                  string          `json:"id"`
	CreatedAt           time.Time       `json:"created_at"`
	Type                Type            `json:"type"`
	Trigger             Trigger         `json:"trigger"`
	Reason              string          `json:"reason"`
	AppVersion          string          `json:"app_version"`
	RimeIceCommit       string          `json:"rime_ice_commit,omitempty"`
	IncludesUserDB      bool            `json:"includes_userdb"`
	HasUpstreamManifest bool            `json:"has_upstream_manifest"`
	FileCount           int             `json:"file_count"`
	TotalBytes          int64           `json:"total_bytes"`
	Files               []FileEntry     `json:"files"`
	Excluded            []ExcludedEntry `json:"excluded,omitempty"`
}

// CreateOptions configures what a snapshot captures.
type CreateOptions struct {
	Type               Type
	Trigger            Trigger
	Reason             string
	RimeIceCommit      string
	ExtraUpstreamPaths []string // Specific upstream files (e.g. overwritten/deleted in an update) to capture for rollback
}

// RestoreOptions configures snapshot restore behavior.
type RestoreOptions struct {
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
	id := fmt.Sprintf("%s-%03d", now.Format("20060102-150405"), now.Nanosecond()/1e6)
	snapDir := filepath.Join(paths.SnapshotsDir(), id)
	filesDir := filepath.Join(snapDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		return Info{}, fmt.Errorf("创建快照目录失败: %w", err)
	}

	cleanupOnErr := func() {
		_ = os.RemoveAll(snapDir)
	}

	// Load current upstream manifest (if any) so ClassifyPath knows upstream vs unknown
	var upstreamSet map[string]struct{}
	var hasUpstreamManifest bool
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
			if err := rime.AtomicWriteFile(filepath.Join(snapDir, "upstream_manifest.json"), mdata, 0o644); err == nil {
				hasUpstreamManifest = true
			}
		}
	}

	extraSet := rime.NormalizeManifestSet(opts.ExtraUpstreamPaths)

	info := Info{
		ID:                  id,
		CreatedAt:           now,
		Type:                opts.Type,
		Trigger:             opts.Trigger,
		Reason:              opts.Reason,
		AppVersion:          rime.AppVersion,
		RimeIceCommit:       opts.RimeIceCommit,
		HasUpstreamManifest: hasUpstreamManifest,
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
	if st, err := os.Stat(paths.RimeDir); err == nil && st.IsDir() {
		walkErr := filepath.WalkDir(paths.RimeDir, func(fullPath string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			rel, rerr := filepath.Rel(paths.RimeDir, fullPath)
			if rerr != nil || rel == "." {
				return nil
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

			if !shouldInclude && isExtra {
				shouldInclude = true
			}

			if !shouldInclude {
				return nil
			}

			data, err := os.ReadFile(fullPath)
			if err != nil {
				return fmt.Errorf("读取待备份文件 %s 失败: %w", relSlash, err)
			}
			dstPath := filepath.Join(filesDir, filepath.FromSlash(relSlash))
			if err := rime.AtomicWriteFile(dstPath, data, 0o644); err != nil {
				return fmt.Errorf("写入快照文件 %s 失败: %w", relSlash, err)
			}
			sum := sha256.Sum256(data)
			info.Files = append(info.Files, FileEntry{
				RelPath:  relSlash,
				Category: cat,
				Size:     int64(len(data)),
				SHA256:   hex.EncodeToString(sum[:]),
			})
			info.FileCount++
			info.TotalBytes += int64(len(data))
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

// List returns all valid snapshots in APP_DIR/snapshots sorted newest-first.
func List(paths rime.Paths) ([]Info, error) {
	entries, err := os.ReadDir(paths.SnapshotsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Info
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		mpath := filepath.Join(paths.SnapshotsDir(), e.Name(), "manifest.json")
		data, rerr := os.ReadFile(mpath)
		if rerr != nil {
			continue
		}
		var info Info
		if json.Unmarshal(data, &info) == nil && info.ID != "" {
			out = append(out, info)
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
	if !isSafeSnapshotID(id) {
		return RestoreResult{}, errors.New("无效的快照 ID")
	}
	snapDir := filepath.Join(paths.SnapshotsDir(), id)
	mdata, err := os.ReadFile(filepath.Join(snapDir, "manifest.json"))
	if err != nil {
		return RestoreResult{}, fmt.Errorf("读取快照清单失败: %w", err)
	}
	var info Info
	if err := json.Unmarshal(mdata, &info); err != nil {
		return RestoreResult{}, fmt.Errorf("解析快照清单失败: %w", err)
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

	// 1. Always take an automatic pre-restore snapshot first (Red Line #3)
	preSnap, err := Create(paths, CreateOptions{
		Type:    TypeConfig,
		Trigger: TriggerAuto,
		Reason:  "恢复前自动快照",
	})
	if err != nil {
		return RestoreResult{}, fmt.Errorf("恢复前自动快照失败，已中止恢复: %w", err)
	}

	// 2. Restore files atomically (symlink-safe)
	filesDir := filepath.Join(snapDir, "files")
	restored := 0
	restoredUserDB := false
	for _, f := range info.Files {
		if f.Category == rime.CategoryUserDB && !opts.IncludeUserDB {
			continue
		}
		if strings.Contains(f.RelPath, "..") || filepath.IsAbs(f.RelPath) {
			continue
		}
		src := filepath.Join(filesDir, filepath.FromSlash(f.RelPath))
		data, rerr := os.ReadFile(src)
		if rerr != nil {
			return RestoreResult{PreRestoreSnapshotID: preSnap.ID}, fmt.Errorf("读取快照文件 %s 失败: %w", f.RelPath, rerr)
		}
		dst := filepath.Join(paths.RimeDir, filepath.FromSlash(f.RelPath))
		if werr := rime.AtomicWriteFile(dst, data, 0o644); werr != nil {
			return RestoreResult{PreRestoreSnapshotID: preSnap.ID}, fmt.Errorf("恢复文件 %s 失败: %w", f.RelPath, werr)
		}
		restored++
		if f.Category == rime.CategoryUserDB {
			restoredUserDB = true
		}
	}

	// 3. Restore APP_DIR/manifest.json if snapshot captured it
	if info.HasUpstreamManifest {
		if um, rerr := os.ReadFile(filepath.Join(snapDir, "upstream_manifest.json")); rerr == nil {
			_ = rime.AtomicWriteFile(paths.ManifestPath(), um, 0o644)
		}
	}

	return RestoreResult{
		PreRestoreSnapshotID: preSnap.ID,
		RestoredFiles:        restored,
		RestoredUserDB:       restoredUserDB,
	}, nil
}

func isSafeSnapshotID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	return !strings.ContainsAny(id, `/\`) && !strings.Contains(id, "..")
}
