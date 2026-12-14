package syncbackend

import (
	"os"
	"path/filepath"
	"strings"
)

// DetectedCloudDir represents an existing local sync-drive directory detected on this Mac.
type DetectedCloudDir struct {
	Provider      string
	BasePath      string
	SuggestedPath string
}

// DetectLocalCloudDirs performs read-only existence checks for common macOS cloud sync directories
// (iCloud Drive, Nutstore/坚果云, OneDrive, Dropbox, Syncthing) and returns clickable suggestions.
// It NEVER modifies sync_dir automatically.
func DetectLocalCloudDirs(homeDir string) []DetectedCloudDir {
	if homeDir == "" {
		return nil
	}
	var out []DetectedCloudDir
	seen := map[string]struct{}{}
	addIfDir := func(provider, base string) {
		info, err := os.Stat(base)
		if err != nil || !info.IsDir() {
			return
		}
		clean := filepath.Clean(base)
		if _, dup := seen[clean]; dup {
			return
		}
		seen[clean] = struct{}{}
		out = append(out, DetectedCloudDir{
			Provider:      provider,
			BasePath:      clean,
			SuggestedPath: filepath.Join(clean, "RimeSync"),
		})
	}

	// 1. iCloud Drive
	addIfDir("iCloud Drive", filepath.Join(homeDir, "Library", "Mobile Documents", "com~apple~CloudDocs"))

	// 2. 坚果云 (Nutstore)
	addIfDir("坚果云", filepath.Join(homeDir, "Nutstore Files"))
	addIfDir("坚果云", filepath.Join(homeDir, "坚果云"))

	// 3. OneDrive (legacy & macOS FileProvider CloudStorage)
	addIfDir("OneDrive", filepath.Join(homeDir, "OneDrive"))
	cloudStorage := filepath.Join(homeDir, "Library", "CloudStorage")
	if entries, err := os.ReadDir(cloudStorage); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			lower := strings.ToLower(e.Name())
			if strings.HasPrefix(lower, "onedrive") {
				addIfDir("OneDrive", filepath.Join(cloudStorage, e.Name()))
			} else if strings.HasPrefix(lower, "dropbox") {
				addIfDir("Dropbox", filepath.Join(cloudStorage, e.Name()))
			}
		}
	}

	// 4. Dropbox
	addIfDir("Dropbox", filepath.Join(homeDir, "Dropbox"))

	// 5. Syncthing
	addIfDir("Syncthing", filepath.Join(homeDir, "Sync"))
	addIfDir("Syncthing", filepath.Join(homeDir, "Syncthing"))

	return out
}
