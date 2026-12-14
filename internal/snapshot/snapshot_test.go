package snapshot

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"squirrel-manager/internal/rime"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotCreateRestoreAndPreRestoreAutoSnapshot(t *testing.T) {
	tmp := t.TempDir()
	paths := rime.Paths{
		HomeDir: tmp,
		RimeDir: filepath.Join(tmp, "Rime"),
		AppDir:  filepath.Join(tmp, "AppDir"),
	}

	origPatch := "# 保留注释\npatch:\n  menu/page_size: 9\n"
	origPhrase := "# 短语注释\n测试词\tcsc\t100\n"
	writeTestFile(t, filepath.Join(paths.RimeDir, "default.custom.yaml"), origPatch)
	writeTestFile(t, filepath.Join(paths.RimeDir, "custom_phrase.txt"), origPhrase)
	writeTestFile(t, filepath.Join(paths.RimeDir, "build", "default.yaml"), "should-not-be-backed-up\n")
	writeTestFile(t, filepath.Join(paths.RimeDir, "rime_ice.userdb", "000001.ldb"), "leveldb-data")

	// 1. Create config snapshot (must exclude build/ and *.userdb)
	snap, err := Create(paths, CreateOptions{
		Type:    TypeConfig,
		Trigger: TriggerManual,
		Reason:  "测试配置快照",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if snap.IncludesUserDB {
		t.Errorf("config snapshot should not include userdb")
	}
	if snap.FileCount != 2 {
		t.Errorf("FileCount = %d, want 2 (default.custom.yaml + custom_phrase.txt), files=%+v", snap.FileCount, snap.Files)
	}

	// 2. Corrupt default.custom.yaml
	writeTestFile(t, filepath.Join(paths.RimeDir, "default.custom.yaml"), "broken: [yaml")

	// 3. Restore snapshot
	time.Sleep(5 * time.Millisecond)
	res, err := Restore(paths, snap.ID, RestoreOptions{
		IncludeUserDB:       false,
		SquirrelRunningFunc: func() bool { return false },
	})
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if res.PreRestoreSnapshotID == "" {
		t.Errorf("expected automatic pre-restore snapshot ID")
	}

	// Verify restored content matches original byte-for-byte
	gotPatch, _ := os.ReadFile(filepath.Join(paths.RimeDir, "default.custom.yaml"))
	if string(gotPatch) != origPatch {
		t.Errorf("restored patch mismatch:\ngot:  %q\nwant: %q", string(gotPatch), origPatch)
	}

	// Verify List shows both snapshots (newest first: pre-restore then original)
	list, err := List(paths)
	if err != nil || len(list) != 2 {
		t.Fatalf("List = (%d, %v), want 2", len(list), err)
	}

	// Verify Prune keeps only 1
	pruned, err := Prune(paths, 1)
	if err != nil || pruned != 1 {
		t.Fatalf("Prune(1) = (%d, %v), want 1", pruned, err)
	}
}

func TestFullSnapshotUserDBRestoreGuard(t *testing.T) {
	tmp := t.TempDir()
	paths := rime.Paths{
		HomeDir: tmp,
		RimeDir: filepath.Join(tmp, "Rime"),
		AppDir:  filepath.Join(tmp, "AppDir"),
	}
	writeTestFile(t, filepath.Join(paths.RimeDir, "default.custom.yaml"), "patch:\n  menu/page_size: 9\n")
	writeTestFile(t, filepath.Join(paths.RimeDir, "rime_ice.userdb", "000001.ldb"), "leveldb-v1")

	fullSnap, err := Create(paths, CreateOptions{
		Type:    TypeFull,
		Trigger: TriggerManual,
		Reason:  "完整快照",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !fullSnap.IncludesUserDB {
		t.Fatalf("expected full snapshot IncludesUserDB=true")
	}

	// Must refuse restoring userdb while Squirrel is running
	_, err = Restore(paths, fullSnap.ID, RestoreOptions{
		IncludeUserDB:       true,
		SquirrelRunningFunc: func() bool { return true },
	})
	if !errors.Is(err, ErrSquirrelRunningForUserDB) {
		t.Errorf("expected ErrSquirrelRunningForUserDB when Squirrel is running, got %v", err)
	}

	// When Squirrel is stopped, restore succeeds
	writeTestFile(t, filepath.Join(paths.RimeDir, "rime_ice.userdb", "000001.ldb"), "leveldb-v2")
	res, err := Restore(paths, fullSnap.ID, RestoreOptions{
		IncludeUserDB:       true,
		SquirrelRunningFunc: func() bool { return false },
	})
	if err != nil || !res.RestoredUserDB {
		t.Fatalf("expected userdb restore to succeed when Squirrel stopped, got (%+v, %v)", res, err)
	}
	gotDB, _ := os.ReadFile(filepath.Join(paths.RimeDir, "rime_ice.userdb", "000001.ldb"))
	if string(gotDB) != "leveldb-v1" {
		t.Errorf("userdb content = %q, want leveldb-v1", string(gotDB))
	}
}

func TestConfigSnapshotExcludesUpstreamDirsAndLargeUnknownFiles(t *testing.T) {
	tmp := t.TempDir()
	paths := rime.Paths{
		HomeDir: tmp,
		RimeDir: filepath.Join(tmp, "Rime"),
		AppDir:  filepath.Join(tmp, "AppDir"),
	}
	writeTestFile(t, filepath.Join(paths.RimeDir, "default.custom.yaml"), "patch:\n  menu/page_size: 9\n")
	writeTestFile(t, filepath.Join(paths.RimeDir, "cn_dicts", "8105.dict.yaml"), "upstream-dict")
	writeTestFile(t, filepath.Join(paths.RimeDir, "lua", "date.lua"), "upstream-lua")
	writeTestFile(t, filepath.Join(paths.RimeDir, "small_extra.yaml"), "keep-small\n")
	// Large unknown file (>2MB) must be excluded and recorded in Excluded
	big := make([]byte, MaxUnknownFileBytes+1024)
	_ = os.WriteFile(filepath.Join(paths.RimeDir, "huge_model.gram"), big, 0o644)

	info, err := Create(paths, CreateOptions{
		Type:    TypeConfig,
		Trigger: TriggerManual,
		Reason:  "测试排除大文件与上游目录",
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if info.FileCount != 3 {
		t.Errorf("FileCount = %d, want 3 (default.custom.yaml + lua/date.lua + small_extra.yaml), got %+v", info.FileCount, info.Files)
	}
	if len(info.Excluded) < 2 {
		t.Errorf("expected at least 2 excluded entries (cn_dicts/, huge_model.gram), got %+v", info.Excluded)
	}
}
