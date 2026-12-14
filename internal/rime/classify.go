package rime

import (
	"path/filepath"
	"strings"
)

// FileCategory classifies every path under RIME_DIR according to the safety model (Section 2.2).
type FileCategory string

const (
	CategoryUpstream  FileCategory = "upstream"  // Upstream rime-ice files tracked by manifest
	CategoryPatch     FileCategory = "patch"     // Personal patch layer (*.custom.yaml)
	CategoryPhrase    FileCategory = "phrase"    // Custom phrase files (custom_phrase*.txt)
	CategoryUserDB    FileCategory = "userdb"    // LevelDB user dictionary directories (*.userdb/)
	CategoryState     FileCategory = "state"     // Rime state files (user.yaml, installation.yaml)
	CategoryGenerated FileCategory = "generated" // Compiled build output (build/)
	CategoryUnknown   FileCategory = "unknown"   // Everything else (user dicts, .git/, etc.)
)

// NormalizeManifestSet normalizes manifest keys (slash-separated, lowercased for APFS safety)
// and drops any unsafe paths (empty, absolute, or containing "..").
func NormalizeManifestSet(paths []string) map[string]struct{} {
	out := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		norm, ok := normalizeSafeRelPath(p)
		if !ok {
			continue
		}
		out[strings.ToLower(norm)] = struct{}{}
	}
	return out
}

// ClassifyPath determines the safety category of a path relative to RIME_DIR.
// Personal/protected categories are evaluated before manifestFiles so a bad manifest
// can never classify personal files as upstream.
// Unsafe paths (absolute or containing "..") are rejected and classified as CategoryUnknown (protected).
func ClassifyPath(relPath string, manifestFiles map[string]struct{}) FileCategory {
	norm, ok := normalizeSafeRelPath(relPath)
	if !ok {
		return CategoryUnknown
	}

	lower := strings.ToLower(norm)
	firstSeg := lower
	if idx := strings.IndexByte(lower, '/'); idx >= 0 {
		firstSeg = lower[:idx]
	}

	// 1. Generated build output (case-insensitive for APFS)
	if firstSeg == "build" {
		return CategoryGenerated
	}

	// 2. User dictionary directories (*.userdb/...)
	if strings.HasSuffix(firstSeg, ".userdb") {
		return CategoryUserDB
	}

	// 3. Top-level personal files (case-insensitive for APFS)
	isTopLevel := !strings.Contains(lower, "/")
	if isTopLevel {
		if strings.HasSuffix(lower, ".custom.yaml") {
			return CategoryPatch
		}
		if lower == "custom_phrase.txt" || lower == "custom_phrase_double.txt" ||
			(strings.HasPrefix(lower, "custom_phrase") && strings.HasSuffix(lower, ".txt")) {
			return CategoryPhrase
		}
		if lower == "user.yaml" || lower == "installation.yaml" {
			return CategoryState
		}
	}

	// 4. Upstream files tracked by manifest (O(1) lookup; callers should normalize via NormalizeManifestSet)
	if manifestFiles != nil {
		if _, found := manifestFiles[norm]; found {
			return CategoryUpstream
		}
		if _, found := manifestFiles[lower]; found {
			return CategoryUpstream
		}
	}

	// 5. Unknown files (preserved by default)
	return CategoryUnknown
}

// CanOverwrite returns true ONLY for upstream files tracked by the manifest.
func CanOverwrite(cat FileCategory) bool {
	return cat == CategoryUpstream
}

// CanDelete returns true ONLY for upstream files tracked by the manifest.
func CanDelete(cat FileCategory) bool {
	return cat == CategoryUpstream
}

// IsProtected returns true for every category that must never be overwritten or deleted
// during an upstream update (everything except CategoryUpstream, including build/).
func IsProtected(cat FileCategory) bool {
	return !CanOverwrite(cat) && !CanDelete(cat)
}

// normalizeSafeRelPath converts a relative path to clean slash form and rejects
// empty paths, absolute paths, and any path traversal ("..").
func normalizeSafeRelPath(p string) (string, bool) {
	raw := strings.TrimSpace(p)
	if raw == "" {
		return "", false
	}
	slashed := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(slashed, "/") || filepath.IsAbs(raw) {
		return "", false
	}
	// Reject any raw ".." segment before Clean can collapse it away.
	for _, seg := range strings.Split(slashed, "/") {
		if seg == ".." {
			return "", false
		}
	}
	clean := filepath.ToSlash(filepath.Clean(slashed))
	clean = strings.TrimPrefix(clean, "./")
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", false
	}
	return clean, true
}
