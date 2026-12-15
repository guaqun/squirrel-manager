package rime

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	// AppName is the canonical Chinese display name of the application.
	AppName = "鼠管家"
	// AppNameEn is the English display name of the application.
	AppNameEn = "Squirrel Manager"
	// AppVersion is the current application version.
	AppVersion = "0.1.1"
	// EnvRimeDir overrides the default ~/Library/Rime directory for testing/debugging.
	EnvRimeDir = "SQUIRREL_MANAGER_RIME_DIR"
)

// Paths holds all filesystem paths used by the domain layer.
// Injecting this struct makes all detection and mutation logic testable against testdata.
type Paths struct {
	HomeDir        string
	RimeDir        string
	AppDir         string
	SquirrelApp    string
	HIToolboxPlist string
	LogDir         string
}

// DefaultPaths returns the standard macOS paths for Squirrel / Rime and Squirrel Manager.
func DefaultPaths() Paths {
	home, _ := os.UserHomeDir()
	rimeDir := filepath.Join(home, "Library", "Rime")
	if override := strings.TrimSpace(os.Getenv(EnvRimeDir)); override != "" {
		rimeDir = filepath.Clean(override)
	}
	tmpDir := os.TempDir()
	return Paths{
		HomeDir:        home,
		RimeDir:        rimeDir,
		AppDir:         filepath.Join(home, "Library", "Application Support", "SquirrelManager"),
		SquirrelApp:    "/Library/Input Methods/Squirrel.app",
		HIToolboxPlist: filepath.Join(home, "Library", "Preferences", "com.apple.HIToolbox.plist"),
		LogDir:         filepath.Join(tmpDir, "rime.squirrel"),
	}
}

// ManifestPath returns the path to the app-managed rime-ice manifest in APP_DIR.
func (p Paths) ManifestPath() string {
	return filepath.Join(p.AppDir, "manifest.json")
}

// IsCustomRimeDir returns true when RimeDir was overridden (e.g. SQUIRREL_MANAGER_RIME_DIR=/tmp/rime-copy)
// and differs from the real ~/Library/Rime directory.
func (p Paths) IsCustomRimeDir() bool {
	if p.HomeDir == "" || p.RimeDir == "" {
		return false
	}
	realRime := filepath.Clean(filepath.Join(p.HomeDir, "Library", "Rime"))
	return filepath.Clean(p.RimeDir) != realRime
}

// SnapshotsDir returns the directory for configuration/full snapshots in APP_DIR.
func (p Paths) SnapshotsDir() string {
	return filepath.Join(p.AppDir, "snapshots")
}

// ShortPath replaces the user's home directory prefix with ~ for display and log redaction.
func ShortPath(path, home string) string {
	if path == "" || home == "" {
		return path
	}
	cleanHome := filepath.Clean(home)
	cleanPath := filepath.Clean(path)
	if cleanPath == cleanHome {
		return "~"
	}
	prefix := cleanHome + string(filepath.Separator)
	if strings.HasPrefix(cleanPath, prefix) {
		return "~" + string(filepath.Separator) + strings.TrimPrefix(cleanPath, prefix)
	}
	return path
}
