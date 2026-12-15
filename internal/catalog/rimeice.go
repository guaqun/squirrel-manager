package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/runner"
	"squirrel-manager/internal/snapshot"
)

// RimeIceRepoURL is the official upstream rime-ice repository.
const RimeIceRepoURL = "https://github.com/iDvel/rime-ice.git"

// Source describes a catalog source (extensible for P1 plum recipes / other packages).
type Source struct {
	ID      string
	Name    string
	RepoURL string
}

// DefaultRimeIceSource returns the built-in P0 rime-ice source.
func DefaultRimeIceSource() Source {
	return Source{
		ID:      "rime-ice",
		Name:    "雾凇拼音 (rime-ice)",
		RepoURL: RimeIceRepoURL,
	}
}

// UpdateCheckResult summarizes the result of comparing local rime-ice commit against remote HEAD.
type UpdateCheckResult struct {
	Checked      bool
	HasUpdate    bool
	LocalCommit  string
	RemoteCommit string
	Error        string
}

// UpdatePlan is the reviewed diff between staging and RIME_DIR before copying any files.
type UpdatePlan struct {
	Source         Source
	StagingDir     string
	OldCommit      string
	NewCommit      string
	NewDate        string
	IsFirstInstall bool
	Add            []string // New upstream files to copy
	Overwrite      []string // Existing upstream files to replace
	Delete         []string // Obsolete upstream files (in old manifest, absent in staging)
	Preserved      []string // Protected personal/state/userdb/unknown files untouched
	StagingFiles   map[string]string
	Unchanged      []string
	Conflicts      []string          // Unmanaged name collisions and locally edited upstream files
	hashes         map[string]string // All managed files after applying, including unchanged files
	expected       map[string]rime.FileFingerprint
}

// UpdateReport summarizes a completed rime-ice install or upgrade.
type UpdateReport struct {
	OldCommit   string
	NewCommit   string
	NewDate     string
	Added       int
	Overwritten int
	Deleted     int
	Preserved   int
	SnapshotID  string
}

// CheckUpdate checks remote HEAD via `git ls-remote` without pulling or modifying RIME_DIR.
func CheckUpdate(ctx context.Context, paths rime.Paths, repoURL string) UpdateCheckResult {
	if repoURL == "" {
		repoURL = RimeIceRepoURL
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return UpdateCheckResult{Error: "未检测到 git，请先安装 Xcode Command Line Tools（xcode-select --install）"}
	}

	localCommit := readLocalRimeIceCommit(ctx, paths)

	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, gitBin, "ls-remote", repoURL, "HEAD")
	cmd.Env, _ = runner.BuildExternalNetworkEnv(cctx, nil)
	out, err := cmd.Output()
	if err != nil {
		return UpdateCheckResult{
			LocalCommit: localCommit,
			Error:       "未能检查远端更新（网络不可用或无法访问 GitHub）",
		}
	}
	fields := strings.Fields(strings.TrimSpace(string(out)))
	if len(fields) == 0 {
		return UpdateCheckResult{
			LocalCommit: localCommit,
			Error:       "未能解析远端仓库 HEAD",
		}
	}
	remoteCommit := fields[0]
	hasUpdate := true
	if localCommit != "" && (strings.HasPrefix(remoteCommit, localCommit) || strings.HasPrefix(localCommit, remoteCommit)) {
		hasUpdate = false
	}
	return UpdateCheckResult{
		Checked:      true,
		HasUpdate:    hasUpdate,
		LocalCommit:  localCommit,
		RemoteCommit: remoteCommit,
	}
}

func readLocalRimeIceCommit(ctx context.Context, paths rime.Paths) string {
	if data, err := os.ReadFile(paths.ManifestPath()); err == nil {
		var m rime.AppManifest
		if json.Unmarshal(data, &m) == nil && m.Commit != "" {
			return m.Commit
		}
	}
	if gitBin, err := exec.LookPath("git"); err == nil {
		if _, err := os.Stat(filepath.Join(paths.RimeDir, ".git")); err == nil {
			cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			if out, err := exec.CommandContext(cctx, gitBin, "-C", paths.RimeDir, "rev-parse", "HEAD").Output(); err == nil {
				return strings.TrimSpace(string(out))
			}
		}
	}
	return ""
}

// StageAndPlan shallow-clones upstream rime-ice into APP_DIR/staging/ and computes the safe diff plan.
// Never modifies RIME_DIR.
func StageAndPlan(ctx context.Context, paths rime.Paths, src Source, onLine func(string)) (*UpdatePlan, error) {
	if src.RepoURL == "" {
		src = DefaultRimeIceSource()
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return nil, errors.New("未检测到 git，请先在终端执行 xcode-select --install 安装命令行工具")
	}

	stagingRoot := filepath.Join(paths.AppDir, "staging")
	if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
		return nil, fmt.Errorf("创建暂存目录失败: %w", err)
	}
	stagingDir := filepath.Join(stagingRoot, fmt.Sprintf("rime-ice-%s", time.Now().Format("20060102-150405")))

	_, err = runner.RunStreaming(
		ctx,
		gitBin,
		[]string{"clone", "--depth", "1", "--progress", src.RepoURL, stagingDir},
		nil,
		paths.HomeDir,
		onLine,
	)
	if err != nil {
		_ = os.RemoveAll(stagingDir)
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, context.Canceled
		}
		return nil, fmt.Errorf("下载雾凇拼音失败（未改动任何本地配置）: %w", err)
	}

	commit, date := readRepoCommitAndDate(ctx, gitBin, stagingDir)
	oldCommit := readLocalRimeIceCommit(ctx, paths)

	var old rime.AppManifest
	if data, readErr := os.ReadFile(paths.ManifestPath()); readErr == nil {
		if err := json.Unmarshal(data, &old); err != nil {
			_ = os.RemoveAll(stagingDir)
			return nil, fmt.Errorf("读取旧版上游清单失败: %w", err)
		}
	} else if !os.IsNotExist(readErr) {
		_ = os.RemoveAll(stagingDir)
		return nil, readErr
	}

	plan, err := BuildUpdatePlan(paths.RimeDir, stagingDir, old.Files)
	if err != nil {
		_ = os.RemoveAll(stagingDir)
		return nil, err
	}
	plan.Source = src
	plan.OldCommit = oldCommit
	plan.NewCommit = commit
	plan.NewDate = date
	plan.IsFirstInstall = len(old.Files) == 0
	return plan, nil
}

// BuildUpdatePlan computes Add / Overwrite / Delete / Preserved sets between stagingDir and rimeDir
// strictly using rime.ClassifyPath + rime.CanOverwrite + rime.CanDelete whitelist (Red Line #2).
func BuildUpdatePlan(rimeDir, stagingDir string, oldFiles map[string]string) (*UpdatePlan, error) {
	oldHashes := make(map[string]string, len(oldFiles))
	var oldKeys []string
	for path, hash := range oldFiles {
		oldKeys = append(oldKeys, path)
		oldHashes[strings.ToLower(path)] = hash
	}
	oldManifestSet := rime.NormalizeManifestSet(oldKeys)
	stagingFiles := map[string]string{} // relSlash -> absStagingPath
	var stagingKeys []string

	err := filepath.WalkDir(stagingDir, func(fullPath string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		rel, rerr := filepath.Rel(stagingDir, fullPath)
		if rerr != nil || rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		lower := strings.ToLower(relSlash)
		if d.IsDir() {
			if lower == ".git" || lower == ".github" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Base(relSlash) == ".DS_Store" || strings.HasPrefix(lower, ".git") {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("暂存文件类型不支持: %s", relSlash)
		}
		stagingFiles[relSlash] = fullPath
		stagingKeys = append(stagingKeys, relSlash)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("扫描暂存目录失败: %w", err)
	}

	newManifestSet := rime.NormalizeManifestSet(stagingKeys)
	plan := &UpdatePlan{
		StagingDir:   stagingDir,
		StagingFiles: stagingFiles,
		hashes:       map[string]string{},
		expected:     map[string]rime.FileFingerprint{},
	}

	// 1. Determine Add vs Overwrite strictly via CanOverwrite whitelist
	for _, rel := range stagingKeys {
		cat := rime.ClassifyPath(rel, newManifestSet)
		if !rime.CanOverwrite(cat) {
			// Never overwrite protected files (e.g. custom_phrase.txt, *.custom.yaml, user.yaml, etc.)
			continue
		}
		src, err := rime.ReadFingerprint(stagingFiles[rel])
		if err != nil {
			return nil, err
		}
		if !src.Exists {
			return nil, fmt.Errorf("暂存文件已消失: %s", rel)
		}
		dst := filepath.Join(rimeDir, rel)
		if st, err := os.Lstat(dst); err == nil && !st.Mode().IsRegular() {
			plan.Conflicts = append(plan.Conflicts, rel)
			continue
		} else if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		local, err := rime.ReadFingerprint(dst)
		if err != nil {
			return nil, err
		}
		switch {
		case !local.Exists:
			plan.Add = append(plan.Add, rel)
		case local.SHA256 == src.SHA256:
			plan.Unchanged = append(plan.Unchanged, rel)
		case oldHashes[strings.ToLower(rel)] == local.SHA256:
			plan.Overwrite = append(plan.Overwrite, rel)
		default:
			// Never claim ownership of a colliding local file in the next manifest.
			plan.Conflicts = append(plan.Conflicts, rel)
			continue
		}
		plan.hashes[rel] = src.SHA256
		plan.expected[rel] = local
	}

	// Delete only previously managed files with the original content.
	for rel, hash := range oldFiles {
		lower := strings.ToLower(rel)
		if _, ok := newManifestSet[lower]; ok || !rime.CanDelete(rime.ClassifyPath(rel, oldManifestSet)) {
			continue
		}
		dst := filepath.Join(rimeDir, rel)
		st, err := os.Lstat(dst)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			plan.Conflicts = append(plan.Conflicts, rel)
			continue
		}
		local, err := rime.ReadFingerprint(dst)
		if err != nil {
			return nil, err
		}
		if local.SHA256 != hash {
			plan.Conflicts = append(plan.Conflicts, rel)
			continue
		}
		plan.Delete = append(plan.Delete, rel)
		plan.expected[rel] = local
	}

	// 3. Count all protected existing files in RIME_DIR as Preserved
	combinedManifest := rime.NormalizeManifestSet(stagingKeys)
	for k := range oldManifestSet {
		combinedManifest[k] = struct{}{}
	}
	if st, err := os.Stat(rimeDir); err == nil && st.IsDir() {
		_ = filepath.WalkDir(rimeDir, func(fullPath string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return nil
			}
			rel, rerr := filepath.Rel(rimeDir, fullPath)
			if rerr != nil || rel == "." {
				return nil
			}
			relSlash := filepath.ToSlash(rel)
			lower := strings.ToLower(relSlash)
			if d.IsDir() {
				if lower == ".git" || lower == "build" || lower == "trash" {
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Base(relSlash) == ".DS_Store" {
				return nil
			}
			cat := rime.ClassifyPath(relSlash, combinedManifest)
			if rime.IsProtected(cat) {
				plan.Preserved = append(plan.Preserved, relSlash)
			}
			return nil
		})
	}

	plan.Preserved = append(plan.Preserved, plan.Conflicts...)
	sort.Strings(plan.Conflicts)
	sort.Strings(plan.Add)
	sort.Strings(plan.Overwrite)
	sort.Strings(plan.Delete)
	sort.Strings(plan.Preserved)
	return plan, nil
}

// ApplyUpdatePlan creates an automatic pre-update snapshot, atomically copies Add/Overwrite files,
// removes obsolete upstream Delete files (re-checking whitelist), writes APP_DIR/manifest.json,
// and cleans up the staging directory.
func ApplyUpdatePlan(paths rime.Paths, plan *UpdatePlan, onLine func(string)) (UpdateReport, error) {
	if plan == nil {
		return UpdateReport{}, errors.New("更新计划为空")
	}
	logLine := func(s string) {
		if onLine != nil {
			onLine(s)
		}
	}

	// 1. Automatic snapshot before any modification (Red Line #3)
	// Include Overwrite + Delete upstream files in snapshot so rollback can restore them too.
	extraUpstream := make([]string, 0, len(plan.Overwrite)+len(plan.Delete))
	extraUpstream = append(extraUpstream, plan.Overwrite...)
	extraUpstream = append(extraUpstream, plan.Delete...)

	added := make(map[string]string, len(plan.Add))
	for _, rel := range plan.Add {
		if _, err := os.Lstat(filepath.Join(paths.RimeDir, rel)); err == nil {
			return UpdateReport{}, fmt.Errorf("%s: %w", rel, rime.ErrExternalModified)
		} else if !os.IsNotExist(err) {
			return UpdateReport{}, err
		}
		added[rel] = plan.hashes[rel]
	}
	logLine("正在创建更新前自动快照…")
	snapInfo, err := snapshot.Create(paths, snapshot.CreateOptions{
		Type:               snapshot.TypeConfig,
		Trigger:            snapshot.TriggerAuto,
		Reason:             "雾凇更新前",
		RimeIceCommit:      plan.OldCommit,
		ExtraUpstreamPaths: extraUpstream,
		Update:             &snapshot.UpdateDelta{Added: added},
	})
	if err != nil {
		return UpdateReport{}, fmt.Errorf("创建更新前快照失败，已中止更新: %w", err)
	}
	// Refuse a partial backup, e.g. a dictionary directory that could not be traversed.
	backedUp := make(map[string]string, len(snapInfo.Files))
	for _, f := range snapInfo.Files {
		backedUp[strings.ToLower(f.RelPath)] = f.SHA256
	}
	for _, rel := range extraUpstream {
		if backedUp[strings.ToLower(rel)] != plan.expected[rel].SHA256 {
			return UpdateReport{}, fmt.Errorf("更新前快照缺少文件或内容已变更 %s: %w", rel, rime.ErrExternalModified)
		}
	}
	logLine("已创建更新前快照：" + snapInfo.ID)

	if err := os.MkdirAll(paths.RimeDir, 0o755); err != nil {
		return UpdateReport{SnapshotID: snapInfo.ID}, fmt.Errorf("创建 Rime 目录失败: %w", err)
	}

	newManifestKeys := make([]string, 0, len(plan.StagingFiles))
	for k := range plan.StagingFiles {
		newManifestKeys = append(newManifestKeys, k)
	}
	newManifestSet := rime.NormalizeManifestSet(newManifestKeys)

	// 2. Copy Add + Overwrite files atomically (re-verifying CanOverwrite)
	copyList := make([]string, 0, len(plan.Add)+len(plan.Overwrite))
	copyList = append(copyList, plan.Add...)
	copyList = append(copyList, plan.Overwrite...)

	var copier rime.FileCopier
	for _, rel := range copyList {
		cat := rime.ClassifyPath(rel, newManifestSet)
		if !rime.CanOverwrite(cat) {
			continue
		}
		srcPath := plan.StagingFiles[rel]
		dstPath := filepath.Join(paths.RimeDir, rel)
		expected := plan.expected[rel]
		if _, _, werr := copier.Copy(srcPath, dstPath, plan.hashes[rel], &expected); werr != nil {
			return UpdateReport{SnapshotID: snapInfo.ID}, fmt.Errorf("复制文件 %s 失败: %w", rel, werr)
		}
	}

	// 3. Remove obsolete upstream files (re-verifying CanDelete)
	deleted := 0
	for _, rel := range plan.Delete {
		// Re-check against old manifest semantics
		cat := rime.ClassifyPath(rel, map[string]struct{}{strings.ToLower(rel): {}})
		if !rime.CanDelete(cat) {
			continue
		}
		dstPath := filepath.Join(paths.RimeDir, filepath.FromSlash(rel))
		fp, err := rime.ReadFingerprint(dstPath)
		if err != nil {
			return UpdateReport{SnapshotID: snapInfo.ID}, err
		}
		if !fp.Equals(plan.expected[rel]) {
			return UpdateReport{SnapshotID: snapInfo.ID}, fmt.Errorf("%s: %w", rel, rime.ErrExternalModified)
		}
		if err := os.Remove(dstPath); err != nil {
			return UpdateReport{SnapshotID: snapInfo.ID}, err
		}
		deleted++
	}

	// 4. Write new APP_DIR/manifest.json
	manifest := rime.AppManifest{
		Source:    plan.Source.ID,
		Commit:    plan.NewCommit,
		Date:      plan.NewDate,
		UpdatedAt: time.Now().Format(time.RFC3339),
		Files:     plan.hashes,
	}
	mBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return UpdateReport{SnapshotID: snapInfo.ID}, err
	}
	if err := rime.AtomicWriteFile(paths.ManifestPath(), mBytes, 0o644); err != nil {
		return UpdateReport{SnapshotID: snapInfo.ID}, fmt.Errorf("写入 manifest 失败: %w", err)
	}

	// 5. Clean up staging directory
	if plan.StagingDir != "" {
		_ = os.RemoveAll(plan.StagingDir)
	}

	return UpdateReport{
		OldCommit:   plan.OldCommit,
		NewCommit:   plan.NewCommit,
		NewDate:     plan.NewDate,
		Added:       len(plan.Add),
		Overwritten: len(plan.Overwrite),
		Deleted:     deleted,
		Preserved:   len(plan.Preserved),
		SnapshotID:  snapInfo.ID,
	}, nil
}

// CleanupStaging removes a staging directory when the user cancels before applying.
func CleanupStaging(plan *UpdatePlan) {
	if plan != nil && plan.StagingDir != "" {
		_ = os.RemoveAll(plan.StagingDir)
	}
}

func readRepoCommitAndDate(ctx context.Context, gitBin, repoDir string) (string, string) {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, gitBin, "-C", repoDir, "log", "-1", "--format=%H %cs").Output()
	if err != nil {
		return "", ""
	}
	fields := strings.Fields(strings.TrimSpace(string(out)))
	if len(fields) >= 2 {
		return fields[0], fields[1]
	}
	if len(fields) == 1 {
		return fields[0], ""
	}
	return "", ""
}
