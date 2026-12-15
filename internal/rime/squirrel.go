package rime

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"squirrel-manager/internal/runner"
)

// SquirrelOfficialDownloadURL is the official GitHub Releases page for manual Squirrel pkg installs.
const SquirrelOfficialDownloadURL = "https://github.com/rime/squirrel/releases"

// UpdateCheckStatus represents the result of checking for a newer Squirrel release.
type UpdateCheckStatus string

const (
	UpdateUnchecked  UpdateCheckStatus = "unchecked"
	UpdateUpToDate   UpdateCheckStatus = "up_to_date"
	UpdateAvailable  UpdateCheckStatus = "available"
	UpdateNotBrew    UpdateCheckStatus = "not_brew"
	UpdateCheckError UpdateCheckStatus = "error"
)

// SquirrelStatus holds read-only detection results for the Squirrel.app bundle.
type SquirrelStatus struct {
	Installed     bool
	Version       string
	BuildVersion  string
	AppPath       string
	BrewPath      string
	UpdateStatus  UpdateCheckStatus
	LatestVersion string
}

// InputSourceStatus holds whether Squirrel is enabled in macOS HIToolbox preferences,
// plus diagnostic metadata so fallbacks are never silent.
type InputSourceStatus struct {
	Checked           bool
	Enabled           bool
	WeakHistory       bool // True only when Squirrel appears in AppleInputSourceHistory but not Enabled/Selected
	MatchedIDs        []string
	Source            string // "carbon_tis", "defaults", or "plist"
	TotalEnabledCount int
	CurrentSourceID   string
	SquirrelRunning   bool
	TISError          string
	Error             string
}

// DetectSquirrel inspects Squirrel.app without ever launching Squirrel --version.
// Falls back to CFBundleVersion when CFBundleShortVersionString is absent (Squirrel 1.1.x).
func DetectSquirrel(ctx context.Context, appPath string) SquirrelStatus {
	st := SquirrelStatus{
		AppPath:      appPath,
		BrewPath:     FindBrew(),
		UpdateStatus: UpdateUnchecked,
	}
	info, err := os.Stat(appPath)
	if err != nil || !info.IsDir() {
		return st
	}
	st.Installed = true

	plistPath := filepath.Join(appPath, "Contents", "Info.plist")
	if dict, err := readPlistDict(ctx, plistPath); err == nil {
		if v, ok := dict["CFBundleShortVersionString"].(string); ok {
			st.Version = strings.TrimSpace(v)
		}
		if v, ok := dict["CFBundleVersion"].(string); ok {
			st.BuildVersion = strings.TrimSpace(v)
		}
	}
	if st.Version == "" && st.BuildVersion != "" {
		st.Version = st.BuildVersion
	}
	return st
}

// CheckSquirrelUpdate checks brew outdated for squirrel-app with HOMEBREW_NO_AUTO_UPDATE=1.
func CheckSquirrelUpdate(ctx context.Context, brewPath string) (UpdateCheckStatus, string) {
	if brewPath == "" {
		return UpdateNotBrew, ""
	}
	brewEnv, _ := runner.BuildExternalNetworkEnv(ctx, []string{
		"HOMEBREW_NO_AUTO_UPDATE=1",
		"HOMEBREW_NO_ENV_HINTS=1",
	})

	// 1. Local-only check: is squirrel-app installed via Homebrew cask?
	listCtx, listCancel := context.WithTimeout(ctx, 5*time.Second)
	defer listCancel()
	listCmd := exec.CommandContext(listCtx, brewPath, "list", "--cask", "squirrel-app")
	listCmd.Env = brewEnv
	if err := listCmd.Run(); err != nil {
		return UpdateNotBrew, ""
	}

	// 2. Check outdated status without triggering tap auto-update
	cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, brewPath, "outdated", "--cask", "--json=v2", "squirrel-app")
	cmd.Env = brewEnv
	out, err := cmd.Output()
	if err != nil {
		return UpdateCheckError, ""
	}

	var parsed struct {
		Casks []struct {
			Name           string `json:"name"`
			CurrentVersion string `json:"current_version"`
		} `json:"casks"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return UpdateCheckError, ""
	}
	if len(parsed.Casks) > 0 && parsed.Casks[0].CurrentVersion != "" {
		return UpdateAvailable, parsed.Casks[0].CurrentVersion
	}
	return UpdateUpToDate, ""
}

// FindBrew locates the Homebrew binary on macOS.
func FindBrew() string {
	if p, err := exec.LookPath("brew"); err == nil && p != "" {
		return p
	}
	for _, candidate := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew"} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// IsSquirrelRunning returns true if a Squirrel process is currently running.
func IsSquirrelRunning() bool {
	cmd := exec.Command("pgrep", "-x", "Squirrel")
	return cmd.Run() == nil
}

// createSudoAskpassHelper writes a temporary 0700 osascript askpass helper so Homebrew's
// `sudo -A /usr/sbin/installer` can prompt via a native macOS hidden-password dialog in GUI .app mode.
// Squirrel Manager never reads, logs, or stores the password.
func createSudoAskpassHelper() (string, func(), error) {
	dir, err := os.MkdirTemp("", "squirrel-askpass-*")
	if err != nil {
		return "", func() {}, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	scriptPath := filepath.Join(dir, "askpass.sh")
	script := "#!/bin/sh\n" +
		"/usr/bin/osascript -e 'display dialog \"安装或升级鼠须管输入法需要管理员权限，请输入 macOS 登录密码：\" default answer \"\" with title \"鼠管家\" with icon caution with hidden answer' -e 'text returned of result'\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return scriptPath, cleanup, nil
}

// InstallSquirrelViaBrew installs squirrel-app via Homebrew cask with streaming output and cancellation.
func InstallSquirrelViaBrew(ctx context.Context, brewPath, homeDir string, onLine func(string)) (string, error) {
	if brewPath == "" {
		return "", errors.New("未检测到 Homebrew，请前往官方下载页手动安装")
	}
	extraEnv := []string{"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1"}
	if askpass, cleanup, err := createSudoAskpassHelper(); err == nil {
		defer cleanup()
		extraEnv = append(extraEnv, "SUDO_ASKPASS="+askpass)
	}
	return runner.RunStreaming(
		ctx,
		brewPath,
		[]string{"install", "--cask", "squirrel-app"},
		extraEnv,
		homeDir,
		onLine,
	)
}

// UpgradeSquirrelViaBrew upgrades squirrel-app via Homebrew cask with streaming output and cancellation.
func UpgradeSquirrelViaBrew(ctx context.Context, brewPath, homeDir string, onLine func(string)) (string, error) {
	if brewPath == "" {
		return "", errors.New("未检测到 Homebrew，无法通过 brew 升级")
	}
	extraEnv := []string{"HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ENV_HINTS=1"}
	if askpass, cleanup, err := createSudoAskpassHelper(); err == nil {
		defer cleanup()
		extraEnv = append(extraEnv, "SUDO_ASKPASS="+askpass)
	}
	return runner.RunStreaming(
		ctx,
		brewPath,
		[]string{"upgrade", "--cask", "squirrel-app"},
		extraEnv,
		homeDir,
		onLine,
	)
}

// DetectInputSource checks whether Squirrel is enabled in macOS input sources.
// For the real system plist, it queries Carbon TISCreateInputSourceList first (via purego,
// works in both CGO_ENABLED=0 .app and go run), recording diagnostic metadata with no silent fallback.
func DetectInputSource(ctx context.Context, plistPath string) InputSourceStatus {
	if isSystemHIToolboxPlist(plistPath) {
		running := IsSquirrelRunning()
		if st, ok := detectInputSourceViaCarbonTIS(); ok {
			st.SquirrelRunning = running
			return st
		} else {
			tisErr := st.TISError
			if dst, dok := detectInputSourceViaDefaults(ctx); dok {
				dst.Source = "defaults"
				dst.TISError = tisErr
				dst.SquirrelRunning = running
				return dst
			}
			fst := detectInputSourceFromFile(ctx, plistPath)
			fst.Source = "plist"
			fst.TISError = tisErr
			fst.SquirrelRunning = running
			return fst
		}
	}
	fst := detectInputSourceFromFile(ctx, plistPath)
	fst.Source = "plist"
	return fst
}

func isSystemHIToolboxPlist(plistPath string) bool {
	if plistPath == "" {
		return false
	}
	clean := filepath.Clean(plistPath)
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return false
	}
	defaultPath := filepath.Join(home, "Library", "Preferences", "com.apple.HIToolbox.plist")
	return clean == filepath.Clean(defaultPath)
}

func detectInputSourceViaDefaults(ctx context.Context) (InputSourceStatus, bool) {
	defaultsBin, err := exec.LookPath("defaults")
	if err != nil {
		return InputSourceStatus{}, false
	}
	cctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, defaultsBin, "read", "com.apple.HIToolbox").Output()
	if err != nil {
		return InputSourceStatus{}, false
	}
	return parseDefaultsHIToolboxDomain(string(out)), true
}

var defaultsTopKeyRe = regexp.MustCompile(`(?m)^    (Apple\w+) =`)

// parseDefaultsHIToolboxDomain parses the full `defaults read com.apple.HIToolbox` output
// across AppleEnabledInputSources, AppleSelectedInputSources, and AppleInputSourceHistory.
func parseDefaultsHIToolboxDomain(raw string) InputSourceStatus {
	locs := defaultsTopKeyRe.FindAllStringSubmatchIndex(raw, -1)
	sections := map[string]string{}
	for i, loc := range locs {
		keyName := raw[loc[2]:loc[3]]
		start := loc[1]
		end := len(raw)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		sections[keyName] = raw[start:end]
	}

	enHit, enIDs := parseDefaultsInputSources(sections["AppleEnabledInputSources"])
	selHit, selIDs := parseDefaultsInputSources(sections["AppleSelectedInputSources"])
	histHit, histIDs := parseDefaultsInputSources(sections["AppleInputSourceHistory"])

	enabled := enHit || selHit
	weakHist := !enabled && histHit
	ids := mergeUniqueStrings(enIDs, selIDs)
	if len(ids) == 0 && weakHist {
		ids = histIDs
	}

	return InputSourceStatus{
		Checked:     true,
		Enabled:     enabled,
		WeakHistory: weakHist,
		MatchedIDs:  ids,
	}
}

func mergeUniqueStrings(slices ...[]string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, s := range slices {
		for _, v := range s {
			if _, ok := seen[v]; !ok {
				seen[v] = struct{}{}
				out = append(out, v)
			}
		}
	}
	return out
}

var defaultsKVRe = regexp.MustCompile(`(?m)^\s*"?([^"=\n]+?)"?\s*=\s*"?([^";\n]+?)"?\s*;`)

// parseDefaultsInputSources parses the NeXTSTEP plist text output of
// `defaults read com.apple.HIToolbox AppleEnabledInputSources`.
func parseDefaultsInputSources(raw string) (enabled bool, matchedIDs []string) {
	seen := map[string]struct{}{}
	// Split into dictionary blocks `{ ... }`
	blocks := strings.Split(raw, "{")
	for _, blk := range blocks[1:] {
		if end := strings.IndexByte(blk, '}'); end >= 0 {
			blk = blk[:end]
		}
		matches := defaultsKVRe.FindAllStringSubmatch(blk, -1)
		blockMatched := false
		var id string
		for _, m := range matches {
			if len(m) < 3 {
				continue
			}
			k := strings.TrimSpace(m[1])
			v := strings.TrimSpace(m[2])
			if strings.Contains(strings.ToLower(v), "squirrel") {
				blockMatched = true
				if k == "Bundle ID" || k == "Input Mode" {
					id = v
				} else if id == "" {
					id = v
				}
			}
		}
		if blockMatched {
			enabled = true
			if id != "" {
				if _, dup := seen[id]; !dup {
					seen[id] = struct{}{}
					matchedIDs = append(matchedIDs, id)
				}
			}
		}
	}
	return enabled, matchedIDs
}

func detectInputSourceFromFile(ctx context.Context, plistPath string) InputSourceStatus {
	st := InputSourceStatus{}
	if _, err := os.Stat(plistPath); err != nil {
		st.Error = "未找到系统输入源配置文件"
		return st
	}

	dict, err := readPlistDict(ctx, plistPath)
	if err != nil {
		st.Error = "未能解析系统输入源配置"
		return st
	}
	st.Checked = true

	enHit, enIDs := matchSquirrelInSourceList(dict["AppleEnabledInputSources"])
	selHit, selIDs := matchSquirrelInSourceList(dict["AppleSelectedInputSources"])
	histHit, histIDs := matchSquirrelInSourceList(dict["AppleInputSourceHistory"])

	st.Enabled = enHit || selHit
	st.WeakHistory = !st.Enabled && histHit
	st.MatchedIDs = mergeUniqueStrings(enIDs, selIDs)
	if len(st.MatchedIDs) == 0 && st.WeakHistory {
		st.MatchedIDs = histIDs
	}
	return st
}

func matchSquirrelInSourceList(raw any) (bool, []string) {
	sources, ok := raw.([]any)
	if !ok {
		return false, nil
	}
	seen := map[string]struct{}{}
	var ids []string
	matchedAny := false
	for _, item := range sources {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		matched := false
		var id string
		for k, v := range m {
			sv, ok := v.(string)
			if !ok {
				continue
			}
			if strings.Contains(strings.ToLower(sv), "squirrel") {
				matched = true
				if k == "Bundle ID" || k == "Input Mode" {
					id = sv
				} else if id == "" {
					id = sv
				}
			}
		}
		if matched {
			matchedAny = true
			if id != "" {
				if _, dup := seen[id]; !dup {
					seen[id] = struct{}{}
					ids = append(ids, id)
				}
			}
		}
	}
	return matchedAny, ids
}

// readPlistDict reads a macOS plist (binary, XML, or JSON test fixture) into a map[string]any.
func readPlistDict(ctx context.Context, path string) (map[string]any, error) {
	if strings.HasSuffix(strings.ToLower(path), ".json") {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, err
		}
		return out, nil
	}

	if plutil, err := exec.LookPath("plutil"); err == nil {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out, err := exec.CommandContext(cctx, plutil, "-convert", "json", "-o", "-", path).Output()
		if err == nil {
			var dict map[string]any
			if jerr := json.Unmarshal(out, &dict); jerr == nil {
				return dict, nil
			}
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseSimpleXMLPlist(data)
}

func parseSimpleXMLPlist(data []byte) (map[string]any, error) {
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	dict := map[string]any{}
	var currentKey string
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "dict" {
				depth++
			} else if depth == 1 && t.Name.Local == "key" {
				var k string
				if dec.DecodeElement(&k, &t) == nil {
					currentKey = k
				}
			} else if depth == 1 && t.Name.Local == "string" && currentKey != "" {
				var v string
				if dec.DecodeElement(&v, &t) == nil {
					dict[currentKey] = v
				}
				currentKey = ""
			}
		case xml.EndElement:
			if t.Name.Local == "dict" {
				depth--
			}
		}
	}
	if len(dict) == 0 {
		return nil, errors.New("empty or unsupported plist")
	}
	return dict, nil
}
