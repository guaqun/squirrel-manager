package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/snapshot"
)

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRimeIceUpdatePlanPropertyAndFullUpgradeRollback(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmp := t.TempDir()
	remoteRepo := filepath.Join(tmp, "remote-rime-ice")
	_ = os.MkdirAll(remoteRepo, 0o755)
	runGit(t, remoteRepo, "init")

	// Commit v1: rime_ice.schema.yaml, cn_dicts/a.dict.yaml, cn_dicts/old.dict.yaml, plus template custom_phrase.txt
	writeFile(t, filepath.Join(remoteRepo, "rime_ice.schema.yaml"), "schema:\n  schema_id: rime_ice\n  name: 雾凇 v1\n")
	writeFile(t, filepath.Join(remoteRepo, "cn_dicts", "a.dict.yaml"), "dict-a-v1\n")
	writeFile(t, filepath.Join(remoteRepo, "cn_dicts", "old.dict.yaml"), "dict-old-v1\n")
	writeFile(t, filepath.Join(remoteRepo, "custom_phrase.txt"), "# upstream template must NEVER overwrite user phrase\n")
	runGit(t, remoteRepo, "add", ".")
	runGit(t, remoteRepo, "commit", "-m", "v1")

	paths := rime.Paths{
		HomeDir: tmp,
		RimeDir: filepath.Join(tmp, "Rime"),
		AppDir:  filepath.Join(tmp, "AppDir"),
	}

	// Pre-populate RIME_DIR with personal protected files (patches, phrases, userdb, state, unknown)
	origPatch := "# personal patch\npatch:\n  menu/page_size: 9\n"
	origPhrase := "# personal phrases\n测试短语\tcsdy\t100\n"
	origUserDB := "leveldb-binary-state"
	origUnknown := "my-personal-extra-dict\n"
	writeFile(t, filepath.Join(paths.RimeDir, "default.custom.yaml"), origPatch)
	writeFile(t, filepath.Join(paths.RimeDir, "custom_phrase.txt"), origPhrase)
	writeFile(t, filepath.Join(paths.RimeDir, "rime_ice.userdb", "000001.ldb"), origUserDB)
	writeFile(t, filepath.Join(paths.RimeDir, "user.yaml"), "var:\n  previously_selected_schema: rime_ice\n")
	writeFile(t, filepath.Join(paths.RimeDir, "my_extra.dict.yaml"), origUnknown)

	src := Source{ID: "rime-ice", Name: "雾凇测试", RepoURL: remoteRepo}

	// 1. Install v1 (first install without clearing RIME_DIR)
	plan1, err := StageAndPlan(context.Background(), paths, src, nil)
	if err != nil {
		t.Fatalf("StageAndPlan v1 failed: %v", err)
	}
	assertNoProtectedInMutation(t, plan1)

	rep1, err := ApplyUpdatePlan(paths, plan1, nil)
	if err != nil {
		t.Fatalf("ApplyUpdatePlan v1 failed: %v", err)
	}
	if rep1.Added != 3 { // rime_ice.schema.yaml, a.dict.yaml, old.dict.yaml (custom_phrase.txt excluded!)
		t.Errorf("v1 Added = %d, want 3 (plan.Add=%v)", rep1.Added, plan1.Add)
	}

	// 2. Upstream commits v2: updates a.dict.yaml, deletes old.dict.yaml, adds new.dict.yaml
	writeFile(t, filepath.Join(remoteRepo, "cn_dicts", "a.dict.yaml"), "dict-a-v2\n")
	writeFile(t, filepath.Join(remoteRepo, "cn_dicts", "new.dict.yaml"), "dict-new-v2\n")
	_ = os.Remove(filepath.Join(remoteRepo, "cn_dicts", "old.dict.yaml"))
	runGit(t, remoteRepo, "add", "-A")
	runGit(t, remoteRepo, "commit", "-m", "v2")

	// CheckUpdate must detect HasUpdate=true
	chk := CheckUpdate(context.Background(), paths, remoteRepo)
	if !chk.Checked || !chk.HasUpdate {
		t.Fatalf("CheckUpdate = %+v, want Checked=true HasUpdate=true", chk)
	}

	// StageAndPlan v2
	plan2, err := StageAndPlan(context.Background(), paths, src, nil)
	if err != nil {
		t.Fatalf("StageAndPlan v2 failed: %v", err)
	}
	assertNoProtectedInMutation(t, plan2)
	if len(plan2.Add) != 1 || plan2.Add[0] != "cn_dicts/new.dict.yaml" {
		t.Errorf("plan2.Add = %v, want [cn_dicts/new.dict.yaml]", plan2.Add)
	}
	if len(plan2.Delete) != 1 || plan2.Delete[0] != "cn_dicts/old.dict.yaml" {
		t.Errorf("plan2.Delete = %v, want [cn_dicts/old.dict.yaml]", plan2.Delete)
	}

	if !slices.Equal(plan2.Unchanged, []string{"rime_ice.schema.yaml"}) || !slices.Equal(plan2.Overwrite, []string{"cn_dicts/a.dict.yaml"}) {
		t.Fatalf("unchanged=%v overwritten=%v", plan2.Unchanged, plan2.Overwrite)
	}
	// Apply v2
	rep2, err := ApplyUpdatePlan(paths, plan2, nil)
	if err != nil {
		t.Fatalf("ApplyUpdatePlan v2 failed: %v", err)
	}
	data, err := os.ReadFile(paths.ManifestPath())
	var manifest rime.AppManifest
	if err != nil || json.Unmarshal(data, &manifest) != nil || manifest.Files["rime_ice.schema.yaml"] == "" {
		t.Fatalf("unchanged file missing in manifest: %v", err)
	}
	if rep2.Deleted != 1 || rep2.SnapshotID == "" {
		t.Errorf("rep2 = %+v, want Deleted=1 and non-empty SnapshotID", rep2)
	}

	// Verify personal files are byte-for-byte untouched!
	assertFileContent(t, filepath.Join(paths.RimeDir, "default.custom.yaml"), origPatch)
	assertFileContent(t, filepath.Join(paths.RimeDir, "custom_phrase.txt"), origPhrase)
	assertFileContent(t, filepath.Join(paths.RimeDir, "rime_ice.userdb", "000001.ldb"), origUserDB)
	assertFileContent(t, filepath.Join(paths.RimeDir, "my_extra.dict.yaml"), origUnknown)
	assertFileContent(t, filepath.Join(paths.RimeDir, "cn_dicts", "a.dict.yaml"), "dict-a-v2\n")
	if _, err := os.Stat(filepath.Join(paths.RimeDir, "cn_dicts", "old.dict.yaml")); !os.IsNotExist(err) {
		t.Errorf("old.dict.yaml should have been deleted in v2")
	}

	// 3. Rollback to pre-v2 snapshot -> a.dict.yaml & old.dict.yaml restored to v1!
	if _, err := snapshot.Restore(paths, rep2.SnapshotID, snapshot.RestoreOptions{
		SquirrelRunningFunc: func() bool { return false },
	}); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	assertFileContent(t, filepath.Join(paths.RimeDir, "cn_dicts", "a.dict.yaml"), "dict-a-v1\n")
	assertFileContent(t, filepath.Join(paths.RimeDir, "cn_dicts", "old.dict.yaml"), "dict-old-v1\n")
	assertFileContent(t, filepath.Join(paths.RimeDir, "default.custom.yaml"), origPatch)

	if _, err := os.Stat(filepath.Join(paths.RimeDir, "cn_dicts", "new.dict.yaml")); !os.IsNotExist(err) {
		t.Errorf("v2 addition should be removed, got %v", err)
	}
	// 4. Simulate failed download (invalid repo URL) -> RIME_DIR has zero changes
	_, err = StageAndPlan(context.Background(), paths, Source{ID: "rime-ice", RepoURL: filepath.Join(tmp, "nonexistent-repo")}, nil)
	if err == nil {
		t.Errorf("expected StageAndPlan to fail on invalid repo URL")
	}
	assertFileContent(t, filepath.Join(paths.RimeDir, "cn_dicts", "a.dict.yaml"), "dict-a-v1\n")
}

// Property-style assertion (Section 6.1): no protected file may EVER appear in Add, Overwrite, or Delete.
func assertNoProtectedInMutation(t *testing.T, plan *UpdatePlan) {
	t.Helper()
	checkList := func(label string, items []string) {
		for _, rel := range items {
			lower := strings.ToLower(rel)
			if strings.HasSuffix(lower, ".custom.yaml") ||
				strings.HasPrefix(lower, "custom_phrase") ||
				strings.Contains(lower, ".userdb") ||
				lower == "user.yaml" ||
				lower == "installation.yaml" ||
				strings.HasPrefix(lower, "build/") ||
				strings.HasPrefix(lower, ".git") {
				t.Errorf("RED LINE VIOLATION: protected file %q appeared in plan.%s", rel, label)
			}
		}
	}
	checkList("Add", plan.Add)
	checkList("Overwrite", plan.Overwrite)
	checkList("Delete", plan.Delete)
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != want {
		t.Errorf("%s mismatch:\ngot:  %q\nwant: %q", path, string(got), want)
	}
}

func TestPreserveLocalConflictsAndEditedAdditions(t *testing.T) {
	p := rime.Paths{RimeDir: t.TempDir(), AppDir: t.TempDir()}
	staging := t.TempDir()
	for _, rel := range []string{"mine.dict.yaml", "changed.yaml", "removed.yaml"} {
		writeFile(t, filepath.Join(p.RimeDir, rel), "local edits")
	}
	for _, rel := range []string{"mine.dict.yaml", "changed.yaml", "new.yaml", "other.yaml"} {
		writeFile(t, filepath.Join(staging, rel), "upstream")
	}
	plan, err := BuildUpdatePlan(p.RimeDir, staging, map[string]string{"changed.yaml": "old", "removed.yaml": "old"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"changed.yaml", "mine.dict.yaml", "removed.yaml"}
	if !slices.Equal(plan.Conflicts, want) || len(plan.Delete)+len(plan.Overwrite) != 0 {
		t.Fatalf("plan=%+v", plan)
	}
	report, err := ApplyUpdatePlan(p, plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range want {
		assertFileContent(t, filepath.Join(p.RimeDir, name), "local edits")
		if _, ok := plan.hashes[name]; ok {
			t.Errorf("took ownership of %s", name)
		}
	}
	writeFile(t, filepath.Join(p.RimeDir, "new.yaml"), "my changes")
	if _, err := snapshot.Restore(p, report.SnapshotID, snapshot.RestoreOptions{}); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, filepath.Join(p.RimeDir, "new.yaml"), "my changes")
	for _, name := range []string{filepath.Join(p.RimeDir, "other.yaml"), p.ManifestPath()} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Errorf("%s still exists after first-install rollback", name)
		}
	}
}

func TestUpdateRejectsChangeAfterReview(t *testing.T) {
	p := rime.Paths{RimeDir: t.TempDir(), AppDir: t.TempDir()}
	staging := t.TempDir()
	writeFile(t, filepath.Join(staging, "example.yaml"), "upstream")
	plan, err := BuildUpdatePlan(p.RimeDir, staging, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(p.RimeDir, "example.yaml"), "new local file")
	if _, err := ApplyUpdatePlan(p, plan, nil); !errors.Is(err, rime.ErrExternalModified) {
		t.Fatalf("expected conflict, got %v", err)
	}
	assertFileContent(t, filepath.Join(p.RimeDir, "example.yaml"), "new local file")
}
