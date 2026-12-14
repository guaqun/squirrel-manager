package rime

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPatchFilePreservesCommentsUnknownKeysAndOrder(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "default.custom.yaml")
	orig := `# 个人默认配置注释
patch:
  # 保留未知键和顺序
  custom_unknown_key: keep_me
  menu/page_size: 5 # 行尾注释
  ascii_composer/switch_key/Shift_L: inline_ascii
`
	if err := os.WriteFile(p, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	fp, err := ReadFingerprint(p)
	if err != nil {
		t.Fatal(err)
	}

	// Update page_size, delete Shift_L, add Shift_R
	fp2, err := PatchFile(p, &fp, []PatchOp{
		SetOp("menu/page_size", 9),
		DeleteOp("ascii_composer/switch_key/Shift_L"),
		SetOp("ascii_composer/switch_key/Shift_R", "commit_code"),
	})
	if err != nil {
		t.Fatalf("PatchFile failed: %v", err)
	}
	if fp2.SHA256 == fp.SHA256 {
		t.Errorf("expected fingerprint SHA256 to change after edit")
	}

	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{
		"# 个人默认配置注释",
		"custom_unknown_key: keep_me",
		"menu/page_size: 9",
		"# 行尾注释",
		"ascii_composer/switch_key/Shift_R: commit_code",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("expected output to contain %q, got:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Shift_L") {
		t.Errorf("expected Shift_L to be deleted, got:\n%s", got)
	}
	// Verify order: custom_unknown_key still precedes menu/page_size
	if strings.Index(got, "custom_unknown_key") > strings.Index(got, "menu/page_size") {
		t.Errorf("key order was not preserved:\n%s", got)
	}
}

func TestPatchFileNewFileAndExternalModification(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "rime_ice.custom.yaml")

	fp, err := ReadFingerprint(p)
	if err != nil || fp.Exists {
		t.Fatalf("expected non-existent fingerprint, got %+v, %v", fp, err)
	}

	fp1, err := PatchFile(p, &fp, []PatchOp{SetOp("switches/@3/reset", 0)})
	if err != nil {
		t.Fatalf("PatchFile create failed: %v", err)
	}
	if !fp1.Exists {
		t.Fatalf("expected file to exist after PatchFile")
	}

	// Simulate external modification
	if err := os.WriteFile(p, []byte("patch:\n  switches/@3/reset: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = PatchFile(p, &fp1, []PatchOp{SetOp("switches/@3/reset", 0)})
	if !errors.Is(err, ErrExternalModified) {
		t.Fatalf("expected ErrExternalModified, got %v", err)
	}

	// Force overwrite (expected == nil) should succeed
	if _, err := PatchFile(p, nil, []PatchOp{SetOp("switches/@3/reset", 0)}); err != nil {
		t.Fatalf("force overwrite failed: %v", err)
	}
}

func TestPatchFileWritesThroughSymlink(t *testing.T) {
	tmp := t.TempDir()
	dotfilesDir := filepath.Join(tmp, "dotfiles")
	rimeDir := filepath.Join(tmp, "Rime")
	_ = os.MkdirAll(dotfilesDir, 0o755)
	_ = os.MkdirAll(rimeDir, 0o755)

	realFile := filepath.Join(dotfilesDir, "default.custom.yaml")
	if err := os.WriteFile(realFile, []byte("patch:\n  menu/page_size: 5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkFile := filepath.Join(rimeDir, "default.custom.yaml")
	if err := os.Symlink(realFile, linkFile); err != nil {
		t.Skipf("symlink not supported: %v", err)
	}

	fp, err := ReadFingerprint(linkFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PatchFile(linkFile, &fp, []PatchOp{SetOp("menu/page_size", 7)}); err != nil {
		t.Fatalf("PatchFile through symlink failed: %v", err)
	}

	// Link must still be a symlink!
	linfo, err := os.Lstat(linkFile)
	if err != nil {
		t.Fatal(err)
	}
	if linfo.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %s to remain a symlink, but it was replaced by a regular file", linkFile)
	}

	// Real target file must have the updated content!
	data, err := os.ReadFile(realFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "menu/page_size: 7") {
		t.Errorf("real symlink target was not updated, got:\n%s", string(data))
	}
}

func TestReadInputSettingsAndVerifySwitchIndex(t *testing.T) {
	tmp := t.TempDir()
	writeFixtureFile(t, filepath.Join(tmp, "rime_ice.schema.yaml"), `schema:
  schema_id: rime_ice
  name: 雾凇拼音
switches:
  - name: ascii_mode
    states: [ 中文, 英文 ]
  - name: traditionalization
    states: [ 简, 繁 ]
    reset: 0
  - name: emoji
    states: [ 💀, 😄 ]
    reset: 1
`)
	writeFixtureFile(t, filepath.Join(tmp, "rime_ice.custom.yaml"), "patch:\n  switches/@2/reset: 0\n")

	cfg, err := ReadInputSettings(tmp, "rime_ice", "雾凇拼音")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Switches) != 3 {
		t.Fatalf("len(Switches) = %d, want 3", len(cfg.Switches))
	}
	if cfg.Switches[2].Name != "emoji" || cfg.Switches[2].EffectiveReset != 0 || !cfg.Switches[2].HasOverride {
		t.Errorf("emoji switch = %+v, want EffectiveReset=0 HasOverride=true", cfg.Switches[2])
	}

	if err := VerifySwitchIndex(tmp, "rime_ice", 2, "emoji"); err != nil {
		t.Errorf("VerifySwitchIndex should succeed, got %v", err)
	}
	if err := VerifySwitchIndex(tmp, "rime_ice", 2, "traditionalization"); !errors.Is(err, ErrSwitchIndexMismatch) {
		t.Errorf("VerifySwitchIndex should return ErrSwitchIndexMismatch, got %v", err)
	}
}

func TestPatchFileNestedDeleteCommentOnlyMultiDocAndUnnamedSwitch(t *testing.T) {
	tmp := t.TempDir()

	// P1-2: Nested app_options update & delete
	nestedPath := filepath.Join(tmp, "nested.custom.yaml")
	writeFixtureFile(t, nestedPath, `patch:
  app_options:
    com.apple.Terminal:
      ascii_mode: true
    com.apple.Safari:
      ascii_mode: false
`)
	if _, err := PatchFile(nestedPath, nil, []PatchOp{
		DeleteOp("app_options/com.apple.Terminal/ascii_mode"),
		SetOp("app_options/com.apple.Safari/ascii_mode", true),
	}); err != nil {
		t.Fatalf("nested patch failed: %v", err)
	}
	data, _ := os.ReadFile(nestedPath)
	got := string(data)
	if strings.Contains(got, "Terminal") {
		t.Errorf("nested Terminal rule should be deleted, got:\n%s", got)
	}
	if !strings.Contains(got, "ascii_mode: true") {
		t.Errorf("nested Safari rule should be updated in place to true, got:\n%s", got)
	}

	// P1-3: Comment-only file preserves comments
	commentPath := filepath.Join(tmp, "comment_only.custom.yaml")
	writeFixtureFile(t, commentPath, "# 保留这段顶部注释\n# 第二行注释\n")
	if _, err := PatchFile(commentPath, nil, []PatchOp{SetOp("menu/page_size", 7)}); err != nil {
		t.Fatalf("comment-only patch failed: %v", err)
	}
	cdata, _ := os.ReadFile(commentPath)
	if !strings.Contains(string(cdata), "# 保留这段顶部注释") || !strings.Contains(string(cdata), "menu/page_size: 7") {
		t.Errorf("comment-only file lost comments or key:\n%s", string(cdata))
	}

	// P1-3: Multi-document YAML is rejected
	multiPath := filepath.Join(tmp, "multi.custom.yaml")
	writeFixtureFile(t, multiPath, "patch:\n  a: 1\n---\npatch:\n  b: 2\n")
	if _, err := PatchFile(multiPath, nil, []PatchOp{SetOp("a", 2)}); err == nil {
		t.Errorf("expected multi-document YAML to be rejected")
	}

	// P1-4: VerifySwitchIndex matches by sw.Index even when an unnamed switch precedes it
	writeFixtureFile(t, filepath.Join(tmp, "unnamed.schema.yaml"), `schema:
  schema_id: unnamed
  name: 测试方案
switches:
  - options: [ a, b ]
    states: [ 甲, 乙 ]
  - name: emoji
    states: [ 关, 开 ]
    reset: 1
`)
	if err := VerifySwitchIndex(tmp, "unnamed", 1, "emoji"); err != nil {
		t.Errorf("VerifySwitchIndex should match sw.Index=1 even when index 0 is unnamed, got %v", err)
	}
}
