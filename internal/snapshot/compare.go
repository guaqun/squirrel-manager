package snapshot

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"squirrel-manager/internal/rime"
)

type ChangeKind string

const (
	Add     ChangeKind = "add"
	Replace ChangeKind = "replace"
	Remove  ChangeKind = "remove"
	Keep    ChangeKind = "keep"
)

type Change struct {
	Path string
	Kind ChangeKind
}
type Comparison struct {
	Changes   []Change
	Identical int
	// Only live previews can authorize a restore.
	targetHash    [sha256.Size]byte
	includeUserDB bool
	before        map[string]rime.FileFingerprint
}

// Compare uses only the manifests. A file missing from a snapshot might have
// been excluded by policy, so absence is not a deletion instruction.
func Compare(base, target Info) Comparison {
	files := make(map[string]string, len(base.Files))
	for _, f := range base.Files {
		files[f.RelPath] = f.SHA256
	}
	var diff Comparison
	for _, f := range target.Files {
		hash, exists := files[f.RelPath]
		diff.compare(f, hash, exists)
		delete(files, f.RelPath)
	}
	for path := range files {
		diff.Changes = append(diff.Changes, Change{path, Remove})
	}
	diff.sort()
	return diff
}

// PreviewRestore inspects only files the selected restore can affect.
// Current-only personal files outside the update delta are never candidates.
func PreviewRestore(paths rime.Paths, target Info, includeUserDB bool) (Comparison, error) {
	diff := Comparison{targetHash: manifestDigest(target), includeUserDB: includeUserDB, before: map[string]rime.FileFingerprint{}}
	if !isSafeSnapshotID(target.ID) || target.FileCount != len(target.Files) {
		return diff, fmt.Errorf("快照清单不完整")
	}
	if _, _, err := verifySnapshot(filepath.Join(paths.SnapshotsDir(), target.ID), target, RestoreOptions{IncludeUserDB: includeUserDB}); err != nil {
		return diff, err
	}
	for _, f := range target.Files {
		if !includeUserDB && f.Category == rime.CategoryUserDB {
			continue
		}
		current, err := rime.ReadFingerprint(filepath.Join(paths.RimeDir, f.RelPath))
		if err != nil {
			return diff, fmt.Errorf("无法对比 %s: %w", f.RelPath, err)
		}
		diff.before[f.RelPath] = current
		diff.compare(f, current.SHA256, current.Exists)
	}
	if target.Update != nil {
		for path, hash := range target.Update.Added {
			name := filepath.Join(paths.RimeDir, path)
			st, err := os.Lstat(name)
			if os.IsNotExist(err) {
				diff.before[path] = rime.FileFingerprint{}
				continue
			}
			if err != nil {
				return diff, err
			}
			kind := Keep
			if st.Mode().IsRegular() {
				fp, err := rime.ReadFingerprint(name)
				if err != nil {
					return diff, err
				}
				diff.before[path] = fp
				if fp.Exists && fp.SHA256 == hash {
					kind = Remove
				}
			}
			diff.Changes = append(diff.Changes, Change{path, kind})
		}
	}
	diff.sort()
	return diff, nil
}

func (d *Comparison) compare(f FileEntry, hash string, exists bool) {
	switch {
	case !exists:
		d.Changes = append(d.Changes, Change{f.RelPath, Add})
	case hash != f.SHA256:
		d.Changes = append(d.Changes, Change{f.RelPath, Replace})
	default:
		d.Identical++
	}
}

func (d *Comparison) sort() {
	sort.Slice(d.Changes, func(i, j int) bool { return d.Changes[i].Path < d.Changes[j].Path })
}

func manifestDigest(info Info) [sha256.Size]byte {
	data, _ := json.Marshal(info)
	return sha256.Sum256(data)
}

// Use the automatic backup as a second observation of all selected paths.
// Compare hashes, not just the counts or change kinds shown in the dialog.
func (d *Comparison) checkBackup(backup Info) error {
	files := make(map[string]string, len(backup.Files))
	for _, f := range backup.Files {
		files[f.RelPath] = f.SHA256
	}
	for name, expected := range d.before {
		hash, exists := files[name]
		if exists != expected.Exists || hash != expected.SHA256 {
			return fmt.Errorf("%s 在预览后发生变化，请重新对比: %w", name, rime.ErrExternalModified)
		}
	}
	return nil
}
