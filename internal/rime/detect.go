package rime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// SchemaInfo describes an installed Rime input schema (*.schema.yaml).
type SchemaInfo struct {
	ID        string
	Name      string
	FilePath  string
	Enabled   bool
	IsCurrent bool
}

// CustomYAMLStatus records the syntax and structure validation result of a *.custom.yaml file.
type CustomYAMLStatus struct {
	FileName  string
	Path      string
	Valid     bool
	ErrorLine int
	ErrorMsg  string
}

// DictStats summarizes read-only dictionary/script file counts and sizes in RIME_DIR.
type DictStats struct {
	CNDictFiles int
	CNDictBytes int64
	ENDictFiles int
	ENDictBytes int64
	OpenCCFiles int
	OpenCCBytes int64
	LuaFiles    int
	LuaBytes    int64
}

// AppManifest represents the rime-ice manifest written to APP_DIR/manifest.json.
type AppManifest struct {
	Source    string            `json:"source"`
	Commit    string            `json:"commit"`
	Date      string            `json:"date"`
	UpdatedAt string            `json:"updated_at"`
	Files     map[string]string `json:"files,omitempty"`
}

// RimeIceStatus summarizes the detected state of rime-ice in RIME_DIR.
type RimeIceStatus struct {
	Installed    bool
	ManagedByApp bool
	Commit       string
	Date         string
	GitInstalled bool // True only when .git exists AND remote points to rime-ice
	GitCommit    string
	GitDate      string
	DictStats    DictStats
}

// DisplayVersion returns a concise version label for the top bar and overview.
func (r RimeIceStatus) DisplayVersion() string {
	if !r.Installed {
		return "未安装"
	}
	if r.ManagedByApp && r.Commit != "" {
		short := r.Commit
		if len(short) > 7 {
			short = short[:7]
		}
		if r.Date != "" {
			return short + " · " + r.Date
		}
		return short
	}
	if r.GitInstalled && r.GitCommit != "" {
		short := r.GitCommit
		if len(short) > 7 {
			short = short[:7]
		}
		if r.GitDate != "" {
			return "git " + short + " · " + r.GitDate
		}
		return "git " + short
	}
	return "未知版本（非本应用安装）"
}

// DeployState represents whether build/ is up to date with configuration files.
type DeployState string

const (
	DeployStateDeployed DeployState = "deployed"
	DeployStatePending  DeployState = "pending"
	DeployStateUnknown  DeployState = "unknown"
)

// DeployCheckStatus holds the result of comparing config mtimes vs build/ mtimes.
type DeployCheckStatus struct {
	State            DeployState
	BuildExists      bool
	LatestConfigTime time.Time
	LatestBuildTime  time.Time
	Reason           string
}

// SyncStatus holds Rime sync settings read from installation.yaml.
type SyncStatus struct {
	Configured     bool
	SyncDir        string
	InstallationID string
	HasSynced      bool
	LastSyncTime   time.Time
}

// PhraseStats summarizes the active custom phrase dictionary file.
type PhraseStats struct {
	FileName string
	FilePath string
	Exists   bool
	Count    int
	ReadErr  string
}

// UserDBStats summarizes *.userdb directories in RIME_DIR.
type UserDBStats struct {
	Dirs       []string
	Count      int
	TotalBytes int64
}

// TrashStatus indicates whether RIME_DIR/trash exists (left by Rime on config errors).
type TrashStatus struct {
	Exists    bool
	Path      string
	ItemCount int
}

// EnvironmentSnapshot is the complete read-only snapshot of the user's Squirrel/Rime setup.
type EnvironmentSnapshot struct {
	Paths             Paths
	DetectedAt        time.Time
	Squirrel          SquirrelStatus
	InputSource       InputSourceStatus
	RimeDirExists     bool
	HasGit            bool
	RimeIce           RimeIceStatus
	Schemas           []SchemaInfo
	CurrentSchemaID   string
	CurrentSchemaName string
	CustomYAMLs       []CustomYAMLStatus
	Deploy            DeployCheckStatus
	Sync              SyncStatus
	Phrases           PhraseStats
	UserDB            UserDBStats
	Trash             TrashStatus
}

// Detect performs a completely read-only, strictly local inspection of Squirrel, input sources, and RIME_DIR.
func Detect(ctx context.Context, paths Paths) EnvironmentSnapshot {
	snap := EnvironmentSnapshot{
		Paths:      paths,
		DetectedAt: time.Now(),
	}

	// 1. Squirrel.app (local Info.plist only; brew update check is explicit & separate)
	snap.Squirrel = DetectSquirrel(ctx, paths.SquirrelApp)

	// 2. macOS Input Source
	snap.InputSource = DetectInputSource(ctx, paths.HIToolboxPlist)

	// 3. RIME_DIR existence
	info, err := os.Stat(paths.RimeDir)
	if err != nil || !info.IsDir() {
		snap.Deploy = DeployCheckStatus{
			State:  DeployStateUnknown,
			Reason: "未找到 Rime 配置目录",
		}
		return snap
	}
	snap.RimeDirExists = true

	// 4. .git detection
	if gi, err := os.Stat(filepath.Join(paths.RimeDir, ".git")); err == nil && (gi.IsDir() || gi.Mode().IsRegular()) {
		snap.HasGit = true
	}

	// 5. Custom YAMLs syntax + structure validation (*.custom.yaml)
	snap.CustomYAMLs = validateCustomYAMLs(paths.RimeDir)

	// 6. Schemas & active schema (base from default.yaml, overridden by default.custom.yaml)
	enabledOrder := readEnabledSchemas(paths.RimeDir)
	currentID := readPreviouslySelectedSchema(filepath.Join(paths.RimeDir, "user.yaml"))
	snap.Schemas = scanSchemas(paths.RimeDir, enabledOrder, currentID)

	if currentID == "" {
		// Fall back ONLY to the first enabled schema; never guess alphabetically.
		for _, sc := range snap.Schemas {
			if sc.Enabled {
				currentID = sc.ID
				break
			}
		}
	}
	snap.CurrentSchemaID = currentID
	for i := range snap.Schemas {
		if snap.Schemas[i].ID == currentID && currentID != "" {
			snap.Schemas[i].IsCurrent = true
			snap.CurrentSchemaName = snap.Schemas[i].Name
			break
		}
	}
	if snap.CurrentSchemaName == "" {
		snap.CurrentSchemaName = currentID
	}

	// 7. Rime-ice status (installed strictly by rime_ice.schema.yaml; manifest & git provide version metadata)
	snap.RimeIce = detectRimeIce(ctx, paths, snap.HasGit)

	// 8. Deploy status (max build/*.yaml mtime vs all config + dict/script mtimes)
	snap.Deploy = detectDeployStatus(paths.RimeDir)

	// 9. Sync status (installation.yaml with ~ expansion and strict installation_id check)
	snap.Sync = detectSyncStatus(paths.RimeDir, paths.HomeDir)

	// 10. Custom phrase count (with path traversal guard and large scanner buffer)
	snap.Phrases = detectPhrases(paths.RimeDir, snap.CurrentSchemaID)

	// 11. UserDB stats (*.userdb/)
	snap.UserDB = detectUserDB(paths.RimeDir)

	// 12. trash/ residue
	snap.Trash = detectTrash(paths.RimeDir)

	return snap
}

var yamlLineRe = regexp.MustCompile(`line (\d+)`)

func validateCustomYAMLs(rimeDir string) []CustomYAMLStatus {
	entries, err := os.ReadDir(rimeDir)
	if err != nil {
		return nil
	}
	var out []CustomYAMLStatus
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(name), ".custom.yaml") {
			continue
		}
		full := filepath.Join(rimeDir, name)
		st := CustomYAMLStatus{
			FileName: name,
			Path:     full,
			Valid:    true,
		}
		data, rerr := os.ReadFile(full)
		if rerr != nil {
			st.Valid = false
			st.ErrorMsg = "无法读取文件: " + rerr.Error()
			out = append(out, st)
			continue
		}
		var doc yaml.Node
		if yerr := yaml.Unmarshal(data, &doc); yerr != nil {
			st.Valid = false
			st.ErrorMsg = yerr.Error()
			if m := yamlLineRe.FindStringSubmatch(yerr.Error()); len(m) == 2 {
				if line, perr := strconv.Atoi(m[1]); perr == nil {
					st.ErrorLine = line
				}
			}
			out = append(out, st)
			continue
		}
		if line, msg := validatePatchStructure(&doc); msg != "" {
			st.Valid = false
			st.ErrorLine = line
			st.ErrorMsg = msg
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].FileName < out[j].FileName
	})
	return out
}

// validatePatchStructure checks that a non-empty *.custom.yaml has a top-level mapping
// with a mapping-typed "patch" key and no duplicate keys in any mapping.
func validatePatchStructure(doc *yaml.Node) (int, string) {
	if doc == nil || len(doc.Content) == 0 {
		return 0, "" // Empty / comment-only file is harmless
	}
	root := doc.Content[0]
	if root.Kind == 0 || (root.Kind == yaml.ScalarNode && root.Tag == "!!null") {
		return 0, ""
	}
	if root.Kind != yaml.MappingNode {
		return root.Line, "补丁文件顶层必须是键值对映射（包含 patch:）"
	}
	if line, dupKey := findDuplicateMappingKey(root); dupKey != "" {
		return line, fmt.Sprintf("存在重复键 %q，后定义的值会覆盖前者或导致异常", dupKey)
	}
	var patchVal *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "patch" {
			patchVal = root.Content[i+1]
			break
		}
	}
	if patchVal == nil {
		return root.Line, "缺少顶层 patch: 节点（Rime 补丁文件需要 patch: 块）"
	}
	// Allow empty `patch:` (null) without error, but reject scalar/sequence values.
	if patchVal.Kind != yaml.MappingNode && !(patchVal.Kind == yaml.ScalarNode && patchVal.Tag == "!!null") {
		return patchVal.Line, "patch: 的值必须是键值对映射"
	}
	return 0, ""
}

func findDuplicateMappingKey(node *yaml.Node) (int, string) {
	if node == nil {
		return 0, ""
	}
	if node.Kind == yaml.MappingNode {
		seen := make(map[string]struct{}, len(node.Content)/2)
		for i := 0; i+1 < len(node.Content); i += 2 {
			k := node.Content[i]
			v := node.Content[i+1]
			if _, exists := seen[k.Value]; exists {
				return k.Line, k.Value
			}
			seen[k.Value] = struct{}{}
			if line, dup := findDuplicateMappingKey(v); dup != "" {
				return line, dup
			}
		}
	} else if node.Kind == yaml.SequenceNode {
		for _, item := range node.Content {
			if line, dup := findDuplicateMappingKey(item); dup != "" {
				return line, dup
			}
		}
	}
	return 0, ""
}

// readEnabledSchemas reads default.yaml as base schema_list, then overrides with default.custom.yaml patch.schema_list if defined.
func readEnabledSchemas(rimeDir string) []string {
	base := readSchemaListFromDefault(filepath.Join(rimeDir, "default.yaml"))
	if custom, ok := readSchemaListFromCustom(filepath.Join(rimeDir, "default.custom.yaml")); ok {
		return custom
	}
	return base
}

func readSchemaListFromDefault(defaultPath string) []string {
	data, err := os.ReadFile(defaultPath)
	if err != nil {
		return nil
	}
	var raw struct {
		SchemaList []struct {
			Schema string `yaml:"schema"`
		} `yaml:"schema_list"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil
	}
	var out []string
	for _, item := range raw.SchemaList {
		if sid := strings.TrimSpace(item.Schema); sid != "" {
			out = append(out, sid)
		}
	}
	return out
}

func readSchemaListFromCustom(defaultCustomPath string) ([]string, bool) {
	data, err := os.ReadFile(defaultCustomPath)
	if err != nil {
		return nil, false
	}
	var raw struct {
		Patch map[string]any `yaml:"patch"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil || raw.Patch == nil {
		return nil, false
	}
	listRaw, ok := raw.Patch["schema_list"]
	if !ok {
		return nil, false
	}
	items, ok := listRaw.([]any)
	if !ok {
		return nil, false
	}
	var out []string
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if sid, ok := m["schema"].(string); ok && strings.TrimSpace(sid) != "" {
			out = append(out, strings.TrimSpace(sid))
		}
	}
	return out, true
}

func readPreviouslySelectedSchema(userYAMLPath string) string {
	data, err := os.ReadFile(userYAMLPath)
	if err != nil {
		return ""
	}
	var raw struct {
		Var struct {
			PreviouslySelectedSchema string `yaml:"previously_selected_schema"`
		} `yaml:"var"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return ""
	}
	return strings.TrimSpace(raw.Var.PreviouslySelectedSchema)
}

func scanSchemas(rimeDir string, enabledOrder []string, currentID string) []SchemaInfo {
	entries, err := os.ReadDir(rimeDir)
	if err != nil {
		return nil
	}
	enabledIndex := map[string]int{}
	for i, id := range enabledOrder {
		enabledIndex[id] = i
	}

	var schemas []SchemaInfo
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".schema.yaml") {
			continue
		}
		full := filepath.Join(rimeDir, e.Name())
		id, name := parseSchemaHeader(full)
		if id == "" {
			id = strings.TrimSuffix(e.Name(), ".schema.yaml")
		}
		if name == "" {
			name = id
		}
		_, isEnabled := enabledIndex[id]
		schemas = append(schemas, SchemaInfo{
			ID:        id,
			Name:      name,
			FilePath:  full,
			Enabled:   isEnabled,
			IsCurrent: id == currentID && currentID != "",
		})
	}

	sort.Slice(schemas, func(i, j int) bool {
		ei, oki := enabledIndex[schemas[i].ID]
		ej, okj := enabledIndex[schemas[j].ID]
		if oki && okj {
			return ei < ej
		}
		if oki != okj {
			return oki
		}
		return schemas[i].ID < schemas[j].ID
	})
	return schemas
}

func parseSchemaHeader(path string) (string, string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	var raw struct {
		Schema struct {
			SchemaID string `yaml:"schema_id"`
			Name     string `yaml:"name"`
		} `yaml:"schema"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return "", ""
	}
	return strings.TrimSpace(raw.Schema.SchemaID), strings.TrimSpace(raw.Schema.Name)
}

func detectRimeIce(ctx context.Context, paths Paths, hasGit bool) RimeIceStatus {
	st := RimeIceStatus{}

	// Installed strictly requires rime_ice.schema.yaml to exist (manifest alone never counts).
	if info, err := os.Stat(filepath.Join(paths.RimeDir, "rime_ice.schema.yaml")); err == nil && !info.IsDir() {
		st.Installed = true
	}

	// Read app-managed manifest for version metadata only.
	if data, err := os.ReadFile(paths.ManifestPath()); err == nil {
		var m AppManifest
		if json.Unmarshal(data, &m) == nil && m.Commit != "" {
			st.ManagedByApp = true
			st.Commit = m.Commit
			st.Date = m.Date
		}
	}

	// Verify git remote actually points to rime-ice before treating .git as a rime-ice git install.
	if hasGit && isRimeIceGitRepo(ctx, paths.RimeDir) {
		st.GitInstalled = true
		if commit, date, err := readGitHead(ctx, paths.RimeDir); err == nil {
			st.GitCommit = commit
			st.GitDate = date
		}
	}

	// Compute dict/script folder stats
	st.DictStats.CNDictFiles, st.DictStats.CNDictBytes = dirStats(filepath.Join(paths.RimeDir, "cn_dicts"))
	st.DictStats.ENDictFiles, st.DictStats.ENDictBytes = dirStats(filepath.Join(paths.RimeDir, "en_dicts"))
	st.DictStats.OpenCCFiles, st.DictStats.OpenCCBytes = dirStats(filepath.Join(paths.RimeDir, "opencc"))
	st.DictStats.LuaFiles, st.DictStats.LuaBytes = dirStats(filepath.Join(paths.RimeDir, "lua"))

	return st
}

// isRimeIceGitRepo checks whether the git repository in repoDir has a remote URL referencing rime-ice.
func isRimeIceGitRepo(ctx context.Context, repoDir string) bool {
	// Parse [remote "..."] url = ... lines in .git/config (avoids false positives on branch/path names).
	if data, err := os.ReadFile(filepath.Join(repoDir, ".git", "config")); err == nil {
		if gitConfigHasRimeIceRemote(string(data)) {
			return true
		}
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, gitBin, "-C", repoDir, "remote", "-v").Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.Contains(strings.ToLower(fields[1]), "rime-ice") {
			return true
		}
	}
	return false
}

func gitConfigHasRimeIceRemote(cfg string) bool {
	inRemote := false
	for _, rawLine := range strings.Split(cfg, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			lower := strings.ToLower(line)
			inRemote = strings.HasPrefix(lower, "[remote ")
			continue
		}
		if !inRemote {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			if strings.EqualFold(strings.TrimSpace(k), "url") &&
				strings.Contains(strings.ToLower(strings.TrimSpace(v)), "rime-ice") {
				return true
			}
		}
	}
	return false
}

func readGitHead(ctx context.Context, repoDir string) (string, string, error) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return "", "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, gitBin, "-C", repoDir, "log", "-1", "--format=%h %cs").Output()
	if err != nil {
		return "", "", err
	}
	fields := strings.Fields(strings.TrimSpace(string(out)))
	if len(fields) == 0 {
		return "", "", errors.New("empty git log")
	}
	if len(fields) >= 2 {
		return fields[0], fields[1], nil
	}
	return fields[0], "", nil
}

func dirStats(dir string) (int, int64) {
	var files int
	var total int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, ierr := d.Info(); ierr == nil {
			files++
			total += info.Size()
		}
		return nil
	})
	return files, total
}

func detectDeployStatus(rimeDir string) DeployCheckStatus {
	buildDir := filepath.Join(rimeDir, "build")
	bInfo, err := os.Stat(buildDir)
	if err != nil || !bInfo.IsDir() {
		return DeployCheckStatus{
			State:       DeployStatePending,
			BuildExists: false,
			Reason:      "尚未生成编译产物（build 目录不存在），需要重新部署",
		}
	}

	// Take the maximum mtime across ALL build/*.yaml files so incremental builds
	// (e.g. build/squirrel.yaml rebuilt when only squirrel.custom.yaml changed) are respected.
	var latestBuild time.Time
	if entries, rerr := os.ReadDir(buildDir); rerr == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".yaml") {
				continue
			}
			if info, serr := os.Stat(filepath.Join(buildDir, e.Name())); serr == nil && info.ModTime().After(latestBuild) {
				latestBuild = info.ModTime()
			}
		}
	}

	if latestBuild.IsZero() {
		return DeployCheckStatus{
			State:       DeployStatePending,
			BuildExists: true,
			Reason:      "build 目录中暂无已编译的配置文件，需要重新部署",
		}
	}

	// Find newest config/dict/script file mtime in RIME_DIR
	var latestCfg time.Time
	updateLatest := func(t time.Time) {
		if t.After(latestCfg) {
			latestCfg = t
		}
	}

	if entries, rerr := os.ReadDir(rimeDir); rerr == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			lower := strings.ToLower(e.Name())
			if strings.HasSuffix(lower, ".custom.yaml") ||
				strings.HasSuffix(lower, ".schema.yaml") ||
				strings.HasSuffix(lower, ".dict.yaml") ||
				(strings.HasPrefix(lower, "custom_phrase") && strings.HasSuffix(lower, ".txt")) ||
				lower == "default.yaml" ||
				lower == "squirrel.yaml" {
				if info, serr := os.Stat(filepath.Join(rimeDir, e.Name())); serr == nil {
					updateLatest(info.ModTime())
				}
			}
		}
	}

	// Also include upstream dict/script subdirectories so dict/lua/opencc updates mark pending deploy.
	for _, sub := range []string{"cn_dicts", "en_dicts", "lua", "opencc"} {
		subDir := filepath.Join(rimeDir, sub)
		_ = filepath.WalkDir(subDir, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil || d.IsDir() {
				return nil
			}
			if info, serr := os.Stat(p); serr == nil {
				updateLatest(info.ModTime())
			}
			return nil
		})
	}

	// Allow 1-second tolerance for filesystem timestamp granularity
	if !latestCfg.IsZero() && latestCfg.After(latestBuild.Add(time.Second)) {
		return DeployCheckStatus{
			State:            DeployStatePending,
			BuildExists:      true,
			LatestConfigTime: latestCfg,
			LatestBuildTime:  latestBuild,
			Reason:           "存在比编译产物更新的配置或词库文件，需要重新部署才能生效",
		}
	}

	return DeployCheckStatus{
		State:            DeployStateDeployed,
		BuildExists:      true,
		LatestConfigTime: latestCfg,
		LatestBuildTime:  latestBuild,
		Reason:           "编译产物已是最新",
	}
}

func detectSyncStatus(rimeDir, homeDir string) SyncStatus {
	st := SyncStatus{}
	data, err := os.ReadFile(filepath.Join(rimeDir, "installation.yaml"))
	if err != nil {
		return st
	}
	var raw struct {
		SyncDir        string `yaml:"sync_dir"`
		InstallationID string `yaml:"installation_id"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return st
	}
	rawSyncDir := strings.TrimSpace(raw.SyncDir)
	st.InstallationID = strings.TrimSpace(raw.InstallationID)
	if rawSyncDir == "" {
		return st
	}
	st.SyncDir = resolveSyncDir(rawSyncDir, rimeDir, homeDir)
	st.Configured = true

	// Require a non-empty installation_id and an existing <sync_dir>/<installation_id>/ directory
	// before reporting HasSynced=true.
	if st.InstallationID == "" {
		return st
	}
	targetDir := filepath.Join(st.SyncDir, st.InstallationID)
	if info, serr := os.Stat(targetDir); serr == nil && info.IsDir() {
		latest := info.ModTime()
		if entries, rerr := os.ReadDir(targetDir); rerr == nil {
			for _, e := range entries {
				if ei, ierr := e.Info(); ierr == nil && ei.ModTime().After(latest) {
					latest = ei.ModTime()
				}
			}
		}
		st.HasSynced = true
		st.LastSyncTime = latest
	}
	return st
}

func resolveSyncDir(raw, rimeDir, homeDir string) string {
	if raw == "~" && homeDir != "" {
		return filepath.Clean(homeDir)
	}
	if strings.HasPrefix(raw, "~/") && homeDir != "" {
		return filepath.Clean(filepath.Join(homeDir, strings.TrimPrefix(raw, "~/")))
	}
	if !filepath.IsAbs(raw) {
		return filepath.Clean(filepath.Join(rimeDir, raw))
	}
	return filepath.Clean(raw)
}

func detectPhrases(rimeDir, currentSchemaID string) PhraseStats {
	fileName := "custom_phrase.txt"
	if currentSchemaID != "" {
		if alias := readCustomPhraseUserDict(filepath.Join(rimeDir, currentSchemaID+".custom.yaml")); alias != "" {
			if !strings.HasSuffix(strings.ToLower(alias), ".txt") {
				alias += ".txt"
			}
			fileName = alias
		}
	}
	full := filepath.Join(rimeDir, fileName)
	st := PhraseStats{
		FileName: fileName,
		FilePath: full,
	}
	f, err := os.Open(full)
	if err != nil {
		return st
	}
	defer f.Close()
	st.Exists = true

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		st.Count++
	}
	if err := sc.Err(); err != nil {
		st.ReadErr = err.Error()
	}
	return st
}

// readCustomPhraseUserDict extracts custom_phrase/user_dict from <schema>.custom.yaml
// and strictly validates that it is a single safe filename inside RIME_DIR (no path traversal).
func readCustomPhraseUserDict(schemaCustomPath string) string {
	data, err := os.ReadFile(schemaCustomPath)
	if err != nil {
		return ""
	}
	var raw struct {
		Patch map[string]any `yaml:"patch"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil || raw.Patch == nil {
		return ""
	}
	var candidate string
	if v, ok := raw.Patch["custom_phrase/user_dict"].(string); ok && strings.TrimSpace(v) != "" {
		candidate = strings.TrimSpace(v)
	} else if cp, ok := raw.Patch["custom_phrase"].(map[string]any); ok {
		if v, ok := cp["user_dict"].(string); ok && strings.TrimSpace(v) != "" {
			candidate = strings.TrimSpace(v)
		}
	}
	if !isSafeBasename(candidate) {
		return ""
	}
	return candidate
}

func isSafeBasename(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, `/\`) || strings.Contains(name, "..") {
		return false
	}
	return filepath.Base(name) == name
}

func detectUserDB(rimeDir string) UserDBStats {
	st := UserDBStats{}
	entries, err := os.ReadDir(rimeDir)
	if err != nil {
		return st
	}
	for _, e := range entries {
		if !e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".userdb") {
			continue
		}
		st.Dirs = append(st.Dirs, e.Name())
		st.Count++
		_, size := dirStats(filepath.Join(rimeDir, e.Name()))
		st.TotalBytes += size
	}
	sort.Strings(st.Dirs)
	return st
}

func detectTrash(rimeDir string) TrashStatus {
	p := filepath.Join(rimeDir, "trash")
	info, err := os.Stat(p)
	if err != nil || !info.IsDir() {
		return TrashStatus{Path: p}
	}
	count := 0
	if entries, rerr := os.ReadDir(p); rerr == nil {
		for _, e := range entries {
			if e.Name() != ".DS_Store" {
				count++
			}
		}
	}
	return TrashStatus{
		Exists:    true,
		Path:      p,
		ItemCount: count,
	}
}
