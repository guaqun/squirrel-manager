package rime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSaveSyncSettingsPreservesOtherKeysAndComments(t *testing.T) {
	tmp := t.TempDir()
	instPath := filepath.Join(tmp, "installation.yaml")
	orig := `# Rime installation info
distribution_code_name: Squirrel
distribution_name: "鼠鬚管"
distribution_version: 1.1.2
install_time: "Sat Jan  1 00:00:00 2024"
installation_id: "old-uuid"
rime_version: 1.16.0
`
	if err := os.WriteFile(instPath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	fp, err := ReadFingerprint(instPath)
	if err != nil {
		t.Fatal(err)
	}

	syncDir := filepath.Join(tmp, "RimeSync")
	if _, err := SaveSyncSettings(instPath, &fp, syncDir, "my-mac"); err != nil {
		t.Fatalf("SaveSyncSettings failed: %v", err)
	}

	data, _ := os.ReadFile(instPath)
	got := string(data)
	for _, want := range []string{
		"# Rime installation info",
		"distribution_code_name: Squirrel",
		"distribution_version: 1.1.2",
		"rime_version: 1.16.0",
		"installation_id: my-mac",
		"sync_dir: " + syncDir,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected %q in installation.yaml, got:\n%s", want, got)
		}
	}

	// Reject relative sync_dir
	if _, err := SaveSyncSettings(instPath, nil, "relative/sync", "my-mac"); err == nil {
		t.Errorf("expected relative sync_dir to be rejected")
	}
}

func TestRunSyncThreeStates(t *testing.T) {
	tmp := t.TempDir()
	syncDir := filepath.Join(tmp, "RimeSync")
	deviceDir := filepath.Join(syncDir, "mac-01")
	paths := Paths{HomeDir: tmp, RimeDir: filepath.Join(tmp, "Rime"), LogDir: filepath.Join(tmp, "logs")}

	// 1. Success: sync creates file in <sync_dir>/<installation_id>/
	res1 := RunSync(context.Background(), paths, SyncOptions{
		SyncDir:        syncDir,
		InstallationID: "mac-01",
		PollInterval:   10 * time.Millisecond,
		PollTimeout:    400 * time.Millisecond,
		SyncFunc: func(_ context.Context) error {
			go func() {
				time.Sleep(25 * time.Millisecond)
				writeFixtureFile(t, filepath.Join(deviceDir, "rime_ice.userdb.txt"), "# synced\n")
			}()
			return nil
		},
	}, nil)
	if res1.Outcome != SyncSuccess {
		t.Errorf("expected SyncSuccess, got %+v", res1)
	}

	// 2. NoChange: nothing updated
	res2 := RunSync(context.Background(), paths, SyncOptions{
		SyncDir:        syncDir,
		InstallationID: "mac-01",
		PollInterval:   10 * time.Millisecond,
		PollTimeout:    60 * time.Millisecond,
		SyncFunc:       func(_ context.Context) error { return nil },
	}, nil)
	if res2.Outcome != SyncNoChange {
		t.Errorf("expected SyncNoChange, got %+v", res2)
	}
}

func TestListOtherSyncDevicesAndRestoreConfigs(t *testing.T) {
	tmp := t.TempDir()
	syncDir := filepath.Join(tmp, "SyncDir")
	rimeDir := filepath.Join(tmp, "Rime")

	writeFixtureFile(t, filepath.Join(syncDir, "this-mac", "default.custom.yaml"), "patch:\n  menu/page_size: 5\n")
	writeFixtureFile(t, filepath.Join(syncDir, "old-mac", "default.custom.yaml"), "patch:\n  menu/page_size: 9\n")
	writeFixtureFile(t, filepath.Join(syncDir, "old-mac", "custom_phrase.txt"), "测试词\tcsc\t100\n")
	writeFixtureFile(t, filepath.Join(syncDir, "old-mac", "rime_ice.userdb.txt"), "# userdb ignored here\n")

	devs := ListOtherSyncDevices(syncDir, "this-mac")
	if len(devs) != 1 || devs[0].DeviceID != "old-mac" || len(devs[0].ConfigFiles) != 2 {
		t.Fatalf("ListOtherSyncDevices = %+v, want 1 device (old-mac) with 2 config files", devs)
	}

	n, err := RestoreConfigsFromSyncDevice(Paths{HomeDir: tmp, RimeDir: rimeDir}, devs[0])
	if err != nil || n != 2 {
		t.Fatalf("RestoreConfigsFromSyncDevice = (%d, %v), want (2, nil)", n, err)
	}
	got, _ := os.ReadFile(filepath.Join(rimeDir, "default.custom.yaml"))
	if !strings.Contains(string(got), "menu/page_size: 9") {
		t.Errorf("restored default.custom.yaml = %q", string(got))
	}
}
