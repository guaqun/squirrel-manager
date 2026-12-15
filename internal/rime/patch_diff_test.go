package rime

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestPatchPreviewReadsOnlyAndDetectsEdits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "default.custom.yaml")
	original := "# comment\npatch:\n  menu/page_size: 5\n  unrelated: hello\n"
	writeFixtureFile(t, path, original)
	plan, err := PreparePatch(path, nil, []PatchOp{SetOp("menu/page_size", 6)})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != original {
		t.Fatalf("preview wrote file: %s %v", got, err)
	}
	want := []PatchLine{{false, 3, "  menu/page_size: 5\n"}, {true, 3, "  menu/page_size: 6\n"}}
	if lines := plan.Changes(); !slices.Equal(lines, want) {
		t.Fatalf("changes %+v", lines)
	}
	writeFixtureFile(t, path, "patch: {external: 7}\n")
	if _, err := plan.Save(); !errors.Is(err, ErrExternalModified) {
		t.Fatalf("stale commit: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "patch: {external: 7}\n" {
		t.Fatal("external edit lost")
	}
}

func TestPatchPreviewSpecialCases(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		changed       int
	}{
		{"", "one\ntwo\n", 2}, {"a\nb\n", "", 2}, {"same", "same", 0}, {"a\nb", "a\nb\n", 2},
		{"a\nb\nc\nd\ne\n", "A\nb\nc\nD\ne\n", 4},
		{strings.Repeat("a\n", 1100), strings.Repeat("b\n", 1100), 2200},
	} {
		plan := PreparedPatch{original: []byte(tc.before), updated: []byte(tc.after)}
		if got := len(plan.Changes()); got != tc.changed {
			t.Errorf("got %d lines, want %d", got, tc.changed)
		}
	}
}
