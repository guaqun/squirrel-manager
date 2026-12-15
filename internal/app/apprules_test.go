package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
)

func ruleEditor(t *testing.T, source string, preview bool) (*State, *ui.Tester, string) {
	t.Helper()
	st := isolatedState(t)
	st.resolveIcon = func(id string) rime.ResolvedAppMeta { return rime.ResolvedAppMeta{BundleID: id} }
	path := filepath.Join(st.Paths.RimeDir, "squirrel.custom.yaml")
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := rime.ReadAppearanceSettings(st.Paths.RimeDir)
	if err != nil {
		t.Fatal(err)
	}
	st.AppearanceCfg.Set(cfg)
	st.PreviewPatches.Set(preview)
	v := ui.NewTester(func() {
		appRulesView(st)
		patchReviewDialog(st)
		externalConflictDialog(st)
	}, 680, 470)
	t.Cleanup(v.Close)
	return st, v, path
}

func TestDeleteAppRuleCancelThenConfirm(t *testing.T) {
	const source = "patch:\n  app_options/com.apple.Terminal:\n    ascii_mode: true\n    inline: false # keep\n"
	st, v, path := ruleEditor(t, source, false)
	clickControl(t, v, "删除")
	if !v.HasText("com.apple.Terminal") || !v.HasText("确认删除") {
		t.Fatalf("confirmation %v", v.Texts())
	}
	clickControl(t, v, "取消")
	if data, err := os.ReadFile(path); err != nil || string(data) != source || st.PendingDeploy.Peek() {
		t.Fatal("cancel changed the rule")
	}
	clickControl(t, v, "删除")
	clickControl(t, v, "确认删除")
	if v.HasText("终端 (Terminal)") || slices.Contains(v.Texts(), "删除") || len(st.AppearanceCfg.Peek().AppRules) != 0 || !st.PendingDeploy.Peek() {
		t.Fatalf("deleted preset still shown as a rule: %v", v.Texts())
	}
	if data, err := os.ReadFile(path); err != nil || strings.Contains(string(data), "ascii_mode") || !strings.Contains(string(data), "inline: false # keep") {
		t.Fatalf("unrelated options changed: %s %v", data, err)
	}
	clickControl(t, v, "常用应用")
	if !v.HasText("终端 (Terminal)") || slices.Contains(v.Texts(), "删除") {
		t.Fatalf("preset unavailable: %v", v.Texts())
	}
}

func TestDeleteAppRulePreviewConflict(t *testing.T) {
	const source = "patch:\n  app_options/com.example.App/ascii_mode: false\n"
	st, v, path := ruleEditor(t, source, true)
	clickControl(t, v, "删除")
	if !v.HasText("app_options/com.example.App/ascii_mode: false") {
		t.Fatalf("missing diff %v", v.Texts())
	}
	changed := source + "  style/font_point: 19\n"
	if err := os.WriteFile(path, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	clickControl(t, v, "确认删除")
	if data, err := os.ReadFile(path); err != nil || string(data) != changed || !st.ConfirmOverwrite.Peek() || st.PendingDeploy.Peek() {
		t.Fatalf("concurrent edit lost %s %v", data, err)
	}
	clickControl(t, v, "取消")
	if data, err := os.ReadFile(path); err != nil || string(data) != changed {
		t.Fatal("cancel overwrote concurrent edits")
	}
}
