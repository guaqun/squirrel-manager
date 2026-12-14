package rime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestDetectEmptyRimeDir(t *testing.T) {
	tmp := t.TempDir()
	paths := Paths{
		HomeDir:        tmp,
		RimeDir:        filepath.Join(tmp, "Rime"),
		AppDir:         filepath.Join(tmp, "AppDir"),
		SquirrelApp:    filepath.Join(tmp, "MissingSquirrel.app"),
		HIToolboxPlist: filepath.Join(tmp, "missing.plist"),
	}

	snap := Detect(context.Background(), paths)
	if snap.Squirrel.Installed {
		t.Errorf("expected Squirrel.Installed=false")
	}
	if snap.RimeDirExists {
		t.Errorf("expected RimeDirExists=false")
	}
	if snap.RimeIce.Installed {
		t.Errorf("expected RimeIce.Installed=false")
	}
	if snap.InputSource.Enabled {
		t.Errorf("expected InputSource.Enabled=false")
	}
}

func TestDetectFullEnvironmentAndBrokenYAML(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")
	appDir := filepath.Join(tmp, "AppDir")
	squirrelApp := filepath.Join(tmp, "Squirrel.app")
	syncDir := filepath.Join(tmp, "RimeSync")

	// Fake Squirrel.app Info.plist (XML)
	writeFixtureFile(t, filepath.Join(squirrelApp, "Contents", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>CFBundleShortVersionString</key>
	<string>1.1.2</string>
	<key>CFBundleVersion</key>
	<string>112</string>
</dict>
</plist>`)

	// Fake HIToolbox plist (JSON fixture)
	hitoolboxPath := filepath.Join(tmp, "com.apple.HIToolbox.json")
	writeFixtureFile(t, hitoolboxPath, `{
  "AppleEnabledInputSources": [
    {"InputSourceKind": "Keyboard Layout", "KeyboardLayout Name": "ABC"},
    {"Bundle ID": "im.rime.inputmethod.Squirrel", "Input Mode": "im.rime.inputmethod.Squirrel.Hans", "InputSourceKind": "Input Mode"}
  ]
}`)

	// Fake RIME_DIR with rime_ice, verified .git remote, patches, broken YAML, phrases, userdb, sync, trash, build
	writeFixtureFile(t, filepath.Join(rimeDir, ".git", "config"), "[remote \"origin\"]\n\turl = https://github.com/iDvel/rime-ice.git\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "rime_ice.schema.yaml"), "schema:\n  schema_id: rime_ice\n  name: 雾凇拼音\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "double_pinyin.schema.yaml"), "schema:\n  schema_id: double_pinyin\n  name: 自然码双拼\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "default.custom.yaml"), "patch:\n  schema_list:\n    - schema: rime_ice\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "squirrel.custom.yaml"), "patch:\n  style:\n    font_point: [broken\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "user.yaml"), "var:\n  previously_selected_schema: rime_ice\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "installation.yaml"), "installation_id: test-mac\nsync_dir: "+syncDir+"\n")
	writeFixtureFile(t, filepath.Join(syncDir, "test-mac", "rime_ice.userdb.txt"), "# synced\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "custom_phrase.txt"), "# comment\n\n测试词\tcsc\t100\n示例词\tslc\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "rime_ice.userdb", "000001.ldb"), "leveldb-bytes")
	writeFixtureFile(t, filepath.Join(rimeDir, "trash", "old.yaml"), "broken")
	writeFixtureFile(t, filepath.Join(rimeDir, "cn_dicts", "8105.dict.yaml"), "dict-data")

	// Build file older than configs -> pending deploy
	buildDefault := filepath.Join(rimeDir, "build", "default.yaml")
	writeFixtureFile(t, buildDefault, "schema_list: []\n")
	past := time.Now().Add(-10 * time.Minute)
	_ = os.Chtimes(buildDefault, past, past)

	paths := Paths{
		HomeDir:        tmp,
		RimeDir:        rimeDir,
		AppDir:         appDir,
		SquirrelApp:    squirrelApp,
		HIToolboxPlist: hitoolboxPath,
	}

	snap := Detect(context.Background(), paths)

	if !snap.Squirrel.Installed || snap.Squirrel.Version != "1.1.2" {
		t.Errorf("Squirrel = %+v, want Installed=true Version=1.1.2", snap.Squirrel)
	}
	if !snap.InputSource.Checked || !snap.InputSource.Enabled {
		t.Errorf("InputSource = %+v, want Checked=true Enabled=true", snap.InputSource)
	}
	if !snap.HasGit || !snap.RimeIce.GitInstalled {
		t.Errorf("expected HasGit=true and RimeIce.GitInstalled=true")
	}
	if !snap.RimeIce.Installed {
		t.Errorf("expected RimeIce.Installed=true")
	}
	if snap.CurrentSchemaID != "rime_ice" || snap.CurrentSchemaName != "雾凇拼音" {
		t.Errorf("CurrentSchema = (%q, %q), want (rime_ice, 雾凇拼音)", snap.CurrentSchemaID, snap.CurrentSchemaName)
	}
	if len(snap.Schemas) != 2 {
		t.Errorf("len(Schemas) = %d, want 2", len(snap.Schemas))
	}
	if snap.Phrases.Count != 2 {
		t.Errorf("Phrases.Count = %d, want 2", snap.Phrases.Count)
	}
	if snap.UserDB.Count != 1 || snap.UserDB.TotalBytes == 0 {
		t.Errorf("UserDB = %+v, want Count=1 TotalBytes>0", snap.UserDB)
	}
	if !snap.Sync.Configured || !snap.Sync.HasSynced || snap.Sync.InstallationID != "test-mac" {
		t.Errorf("Sync = %+v, want Configured=true HasSynced=true", snap.Sync)
	}
	if !snap.Trash.Exists || snap.Trash.ItemCount != 1 {
		t.Errorf("Trash = %+v, want Exists=true ItemCount=1", snap.Trash)
	}
	if snap.Deploy.State != DeployStatePending {
		t.Errorf("Deploy.State = %q, want %q", snap.Deploy.State, DeployStatePending)
	}

	foundBroken := false
	for _, y := range snap.CustomYAMLs {
		if y.FileName == "squirrel.custom.yaml" {
			foundBroken = !y.Valid && y.ErrorLine > 0
		}
	}
	if !foundBroken {
		t.Errorf("expected squirrel.custom.yaml to be flagged invalid with line number, got %+v", snap.CustomYAMLs)
	}

	// Make build newer than configs -> deployed
	future := time.Now().Add(10 * time.Second)
	_ = os.Chtimes(buildDefault, future, future)
	snap2 := Detect(context.Background(), paths)
	if snap2.Deploy.State != DeployStateDeployed {
		t.Errorf("after touching build, Deploy.State = %q, want %q", snap2.Deploy.State, DeployStateDeployed)
	}
}

func TestDetectIncrementalSquirrelBuildAndDictUpdate(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")

	day1 := time.Date(2026, 11, 16, 10, 0, 0, 0, time.Local)
	day2 := time.Date(2026, 11, 17, 10, 0, 0, 0, time.Local)
	day3 := time.Date(2026, 11, 18, 10, 0, 0, 0, time.Local)

	setTime := func(p string, ts time.Time) {
		t.Helper()
		if err := os.Chtimes(p, ts, ts); err != nil {
			t.Fatalf("chtimes %s: %v", p, err)
		}
	}

	defCustom := filepath.Join(rimeDir, "default.custom.yaml")
	sqCustom := filepath.Join(rimeDir, "squirrel.custom.yaml")
	dictFile := filepath.Join(rimeDir, "cn_dicts", "8105.dict.yaml")
	bDef := filepath.Join(rimeDir, "build", "default.yaml")
	bIce := filepath.Join(rimeDir, "build", "rime_ice.schema.yaml")
	bSq := filepath.Join(rimeDir, "build", "squirrel.yaml")

	writeFixtureFile(t, defCustom, "patch:\n  schema_list:\n    - schema: rime_ice\n")
	writeFixtureFile(t, sqCustom, "patch:\n  style/font_point: 16\n")
	writeFixtureFile(t, dictFile, "---\nname: 8105\n")
	writeFixtureFile(t, bDef, "schema_list: []\n")
	writeFixtureFile(t, bIce, "schema: {}\n")
	writeFixtureFile(t, bSq, "style: {}\n")

	setTime(defCustom, day1)
	setTime(dictFile, day1)
	setTime(bDef, day1)
	setTime(bIce, day1)
	setTime(sqCustom, day2)
	setTime(bSq, day2)

	snap := Detect(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir})
	if snap.Deploy.State != DeployStateDeployed {
		t.Fatalf("incremental build/squirrel.yaml should be Deployed, got %q (%s)", snap.Deploy.State, snap.Deploy.Reason)
	}

	setTime(dictFile, day3)
	snap2 := Detect(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir})
	if snap2.Deploy.State != DeployStatePending {
		t.Fatalf("updated cn_dicts file should trigger Pending, got %q", snap2.Deploy.State)
	}
}

func TestDetectEnabledSchemasFallbackToDefaultYAML(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")

	writeFixtureFile(t, filepath.Join(rimeDir, "aaa_other.schema.yaml"), "schema:\n  schema_id: aaa_other\n  name: 其他方案\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "rime_ice.schema.yaml"), "schema:\n  schema_id: rime_ice\n  name: 雾凇拼音\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "default.yaml"), "schema_list:\n  - schema: rime_ice\n")

	snap := Detect(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir})
	if snap.CurrentSchemaID != "rime_ice" {
		t.Errorf("CurrentSchemaID = %q, want rime_ice", snap.CurrentSchemaID)
	}
	if len(snap.Schemas) != 2 || !snap.Schemas[0].Enabled || snap.Schemas[0].ID != "rime_ice" {
		t.Errorf("Schemas = %+v, want rime_ice enabled first", snap.Schemas)
	}

	_ = os.Remove(filepath.Join(rimeDir, "default.yaml"))
	snap2 := Detect(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir})
	if snap2.CurrentSchemaID != "" {
		t.Errorf("CurrentSchemaID = %q, want empty when no enabled or previously selected schema exists", snap2.CurrentSchemaID)
	}
}

func TestDetectRimeIceManifestAndGitValidation(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")
	appDir := filepath.Join(tmp, "AppDir")

	writeFixtureFile(t, filepath.Join(appDir, "manifest.json"), `{"source":"rime-ice","commit":"deadbeef","date":"2026-12-01"}`)
	// Unrelated remote with a branch named rime-ice must NOT match!
	writeFixtureFile(t, filepath.Join(rimeDir, ".git", "config"), `[branch "rime-ice"]
	remote = origin
[remote "origin"]
	url = https://github.com/someone/unrelated-dotfiles.git
`)

	paths := Paths{HomeDir: tmp, RimeDir: rimeDir, AppDir: appDir}
	snap := Detect(context.Background(), paths)
	if snap.RimeIce.Installed {
		t.Errorf("expected RimeIce.Installed=false when rime_ice.schema.yaml is absent despite manifest.json")
	}
	if snap.RimeIce.GitInstalled {
		t.Errorf("expected RimeIce.GitInstalled=false when only branch name contains rime-ice")
	}

	writeFixtureFile(t, filepath.Join(rimeDir, ".git", "config"), `[remote "origin"]
	url = https://github.com/iDvel/rime-ice.git
`)
	writeFixtureFile(t, filepath.Join(rimeDir, "rime_ice.schema.yaml"), "schema:\n  schema_id: rime_ice\n  name: 雾凇拼音\n")

	snap2 := Detect(context.Background(), paths)
	if !snap2.RimeIce.Installed {
		t.Errorf("expected RimeIce.Installed=true when rime_ice.schema.yaml exists")
	}
	if !snap2.RimeIce.GitInstalled {
		t.Errorf("expected RimeIce.GitInstalled=true when git remote URL references rime-ice")
	}
}

func TestDetectSyncTildeAndEmptyInstallationID(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")
	syncDir := filepath.Join(tmp, "iCloudSync")
	if err := os.MkdirAll(syncDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeFixtureFile(t, filepath.Join(rimeDir, "installation.yaml"), "sync_dir: \"~/iCloudSync\"\n")
	snap := Detect(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir})
	if !snap.Sync.Configured || snap.Sync.SyncDir != syncDir {
		t.Errorf("Sync = %+v, want Configured=true SyncDir=%q", snap.Sync, syncDir)
	}
	if snap.Sync.HasSynced {
		t.Errorf("expected HasSynced=false when installation_id is empty")
	}

	writeFixtureFile(t, filepath.Join(rimeDir, "installation.yaml"), "installation_id: mac-01\nsync_dir: \"~/iCloudSync\"\n")
	writeFixtureFile(t, filepath.Join(syncDir, "mac-01", "rime_ice.userdb.txt"), "# sync\n")
	snap2 := Detect(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir})
	if !snap2.Sync.HasSynced {
		t.Errorf("expected HasSynced=true when <sync_dir>/<installation_id>/ exists")
	}
}

func TestDetectCustomPhraseAliasAndTraversalGuard(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")
	writeFixtureFile(t, filepath.Join(rimeDir, "double_pinyin.schema.yaml"), "schema:\n  schema_id: double_pinyin\n  name: 自然码双拼\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "user.yaml"), "var:\n  previously_selected_schema: double_pinyin\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "double_pinyin.custom.yaml"), "patch:\n  \"custom_phrase/user_dict\": custom_phrase_double\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "custom_phrase_double.txt"), "双拼短语\tspdy\t99\n")

	snap := Detect(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir})
	if snap.Phrases.FileName != "custom_phrase_double.txt" || snap.Phrases.Count != 1 {
		t.Errorf("Phrases = %+v, want FileName=custom_phrase_double.txt Count=1", snap.Phrases)
	}

	writeFixtureFile(t, filepath.Join(rimeDir, "double_pinyin.custom.yaml"), "patch:\n  \"custom_phrase/user_dict\": ../../etc/passwd\n")
	snap2 := Detect(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir})
	if snap2.Phrases.FileName != "custom_phrase.txt" {
		t.Errorf("traversal alias should fall back to custom_phrase.txt, got %q", snap2.Phrases.FileName)
	}
}

func TestValidateCustomYAMLStructureAndDuplicateKeys(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")

	writeFixtureFile(t, filepath.Join(rimeDir, "valid.custom.yaml"), "patch:\n  menu/page_size: 9\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "bad_patch.custom.yaml"), "patch: not_a_mapping\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "dup_key.custom.yaml"), "patch:\n  menu/page_size: 5\n  menu/page_size: 9\n")
	writeFixtureFile(t, filepath.Join(rimeDir, "syntax.custom.yaml"), "patch:\n  style:\n    font_point: [broken\n")

	snap := Detect(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir})
	byName := map[string]CustomYAMLStatus{}
	for _, y := range snap.CustomYAMLs {
		byName[y.FileName] = y
	}

	if !byName["valid.custom.yaml"].Valid {
		t.Errorf("valid.custom.yaml should be valid, got %+v", byName["valid.custom.yaml"])
	}
	if byName["bad_patch.custom.yaml"].Valid {
		t.Errorf("bad_patch.custom.yaml should be invalid (patch is scalar)")
	}
	if byName["dup_key.custom.yaml"].Valid || byName["dup_key.custom.yaml"].ErrorLine != 3 {
		t.Errorf("dup_key.custom.yaml should be invalid at line 3, got %+v", byName["dup_key.custom.yaml"])
	}
	if byName["syntax.custom.yaml"].Valid || byName["syntax.custom.yaml"].ErrorLine == 0 {
		t.Errorf("syntax.custom.yaml should be invalid with line number, got %+v", byName["syntax.custom.yaml"])
	}
}

func TestParseDefaultsInputSourcesAndCFBundleVersionFallback(t *testing.T) {
	// P0-1: defaults read com.apple.HIToolbox AppleEnabledInputSources output format
	defaultsOut := `(
        {
        InputSourceKind = "Keyboard Layout";
        "KeyboardLayout ID" = 252;
        "KeyboardLayout Name" = ABC;
    },
        {
        "Bundle ID" = "im.rime.inputmethod.Squirrel";
        "Input Mode" = "im.rime.inputmethod.Squirrel.Hans";
        InputSourceKind = "Input Mode";
    }
)`
	enabled, ids := parseDefaultsInputSources(defaultsOut)
	if !enabled || len(ids) == 0 {
		t.Fatalf("parseDefaultsInputSources = (%v, %v), want enabled=true", enabled, ids)
	}

	// P0-2: Squirrel.app Info.plist with only CFBundleVersion (no CFBundleShortVersionString)
	tmp := t.TempDir()
	sqApp := filepath.Join(tmp, "Squirrel.app")
	writeFixtureFile(t, filepath.Join(sqApp, "Contents", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
	<key>CFBundleVersion</key>
	<string>1.1.2</string>
</dict>
</plist>`)
	st := DetectSquirrel(context.Background(), sqApp)
	if !st.Installed || st.Version != "1.1.2" {
		t.Errorf("DetectSquirrel fallback = %+v, want Version=1.1.2", st)
	}
}

func TestParseDefaultsHIToolboxThreeKeys(t *testing.T) {
	// Case 1: AppleEnabledInputSources is stale (only ABC), but AppleSelectedInputSources has Squirrel -> Enabled=true
	selectedDomain := `{
    AppleEnabledInputSources =     (
                {
            InputSourceKind = "Keyboard Layout";
            "KeyboardLayout ID" = 252;
            "KeyboardLayout Name" = ABC;
        }
    );
    AppleSelectedInputSources =     (
                {
            "Bundle ID" = "im.rime.inputmethod.Squirrel";
            "Input Mode" = "im.rime.inputmethod.Squirrel.Hans";
            InputSourceKind = "Input Mode";
        }
    );
    AppleInputSourceHistory =     (
                {
            "Bundle ID" = "im.rime.inputmethod.Squirrel";
            "Input Mode" = "im.rime.inputmethod.Squirrel.Hans";
            InputSourceKind = "Input Mode";
        }
    );
}`
	st1 := parseDefaultsHIToolboxDomain(selectedDomain)
	if !st1.Checked || !st1.Enabled || st1.WeakHistory {
		t.Errorf("Selected hit should yield Enabled=true WeakHistory=false, got %+v", st1)
	}

	// Case 2: Only AppleInputSourceHistory has Squirrel -> Enabled=false, WeakHistory=true
	historyOnlyDomain := `{
    AppleEnabledInputSources =     (
                {
            InputSourceKind = "Keyboard Layout";
            "KeyboardLayout Name" = ABC;
        }
    );
    AppleSelectedInputSources =     (
                {
            InputSourceKind = "Keyboard Layout";
            "KeyboardLayout Name" = ABC;
        }
    );
    AppleInputSourceHistory =     (
                {
            "Bundle ID" = "im.rime.inputmethod.Squirrel";
            "Input Mode" = "im.rime.inputmethod.Squirrel.Hans";
            InputSourceKind = "Input Mode";
        }
    );
}`
	st2 := parseDefaultsHIToolboxDomain(historyOnlyDomain)
	if !st2.Checked || st2.Enabled || !st2.WeakHistory {
		t.Errorf("History-only hit should yield Enabled=false WeakHistory=true, got %+v", st2)
	}
}
