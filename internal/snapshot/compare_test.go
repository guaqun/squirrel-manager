package snapshot

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"squirrel-manager/internal/rime"
)

func TestCompareManifests(t *testing.T) {
	base := Info{Files: []FileEntry{{RelPath: "x", SHA256: "1"}, {RelPath: "z", SHA256: "2"}, {RelPath: "a", SHA256: "3"}}}
	target := Info{Files: []FileEntry{{RelPath: "x", SHA256: "new"}, {RelPath: "y", SHA256: "4"}, {RelPath: "a", SHA256: "3"}}}
	got := Compare(base, target)
	if got.Identical != 1 || !slices.Equal(got.Changes, []Change{{"x", Replace}, {"y", Add}, {"z", Remove}}) {
		t.Fatalf("diff %+v", got)
	}
}

func TestRestorePreviewMatchesActualRollback(t *testing.T) {
	p := rime.Paths{RimeDir: t.TempDir(), AppDir: t.TempDir()}
	write := func(name, text string) { writeTestFile(t, filepath.Join(p.RimeDir, name), text) }
	write("a.custom.yaml", "old")
	write("b.custom.yaml", "old")
	write("dict.userdb/CURRENT", "old")
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("added")))
	target, err := Create(p, CreateOptions{Type: TypeFull, Update: &UpdateDelta{Added: map[string]string{"new.yaml": hash, "edited.yaml": hash}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(p.RimeDir, "a.custom.yaml")); err != nil {
		t.Fatal(err)
	}
	write("b.custom.yaml", "current")
	write("new.yaml", "added")
	write("edited.yaml", "personal")
	write("extra.yaml", "ignored")
	write("dict.userdb/CURRENT", "changed")
	diff, err := PreviewRestore(p, target, false)
	want := []Change{{"a.custom.yaml", Add}, {"b.custom.yaml", Replace}, {"edited.yaml", Keep}, {"new.yaml", Remove}}
	if err != nil || !slices.Equal(diff.Changes, want) {
		t.Fatalf("preview=%+v err=%v", diff, err)
	}
	full, err := PreviewRestore(p, target, true)
	if err != nil || !slices.Contains(full.Changes, Change{"dict.userdb/CURRENT", Replace}) {
		t.Fatalf("full preview=%+v err=%v", full, err)
	}
	if snapshots, _ := List(p); len(snapshots) != 1 {
		t.Fatal("preview created an extra snapshot")
	}
	if _, err := Restore(p, target.ID, RestoreOptions{Preview: &diff}); err != nil {
		t.Fatal(err)
	}
	for path, expected := range map[string]string{"a.custom.yaml": "old", "b.custom.yaml": "old", "edited.yaml": "personal", "extra.yaml": "ignored", "dict.userdb/CURRENT": "changed"} {
		if got, err := os.ReadFile(filepath.Join(p.RimeDir, path)); err != nil || string(got) != expected {
			t.Errorf("%s=%q err=%v", path, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(p.RimeDir, "new.yaml")); !os.IsNotExist(err) {
		t.Fatalf("unmodified addition remains: %v", err)
	}
}

func TestRestoreRejectsEditAfterPreview(t *testing.T) {
	p := rime.Paths{RimeDir: t.TempDir(), AppDir: t.TempDir()}
	name := filepath.Join(p.RimeDir, "z.custom.yaml")
	first := filepath.Join(p.RimeDir, "a.custom.yaml")
	writeTestFile(t, name, "snapshot")
	writeTestFile(t, first, "snapshot")
	target, err := Create(p, CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, first, "current")
	writeTestFile(t, name, "at preview")
	preview, err := PreviewRestore(p, target, false)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, name, "later")
	if _, err := Restore(p, target.ID, RestoreOptions{Preview: &preview}); !errors.Is(err, rime.ErrExternalModified) {
		t.Fatalf("stale preview accepted: %v", err)
	}
	for path, want := range map[string]string{first: "current", name: "later"} {
		if got, _ := os.ReadFile(path); string(got) != want {
			t.Errorf("%s altered before abort", path)
		}
	}
}
