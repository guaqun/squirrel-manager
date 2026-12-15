package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/snapshot"
	"squirrel-manager/internal/syncbackend"
)

func isolatedState(t *testing.T) *State {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv(rime.EnvRimeDir, t.TempDir())
	return NewState()
}

func clickControl(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	if err := view.Click(label); err != nil {
		t.Fatalf("%s: %v (%v)", label, err, view.Texts())
	}
	view.Advance(300 * time.Millisecond)
}

func TestPreviewCancelThenCommit(t *testing.T) {
	st := isolatedState(t)
	name := filepath.Join(st.Paths.RimeDir, "default.custom.yaml")
	st.InputCfg.Set(rime.InputSettings{DefaultCustomPath: name, PageSize: 5})
	st.PreviewPatches.Set(true)
	view := ui.NewTester(func() {
		inputView(st)
		patchReviewDialog(st)
	}, 860, 560)
	defer view.Close()
	clickControl(t, view, "+")
	if !view.HasText("menu/page_size: 6") {
		t.Fatalf("missing diff: %v", view.Texts())
	}
	clickControl(t, view, "取消")
	if _, err := os.Stat(name); !os.IsNotExist(err) || st.PendingDeploy.Peek() {
		t.Fatalf("cancel wrote a patch: %v", err)
	}
	clickControl(t, view, "+")
	clickControl(t, view, "确认保存")
	data, err := os.ReadFile(name)
	if err != nil || !strings.Contains(string(data), "menu/page_size: 6") || !st.PendingDeploy.Peek() {
		t.Fatalf("patch not saved %q: %v", data, err)
	}
}

func TestBackupReviewDialogs(t *testing.T) {
	st := isolatedState(t)
	if err := syncbackend.RunHeadlessSync(context.Background(), st.Paths); err == nil {
		t.Fatal("expected missing sync settings")
	}
	name := filepath.Join(st.Paths.RimeDir, "default.custom.yaml")
	if err := os.WriteFile(name, []byte("patch: {}"), 0o600); err != nil {
		t.Fatal(err)
	}
	target, err := snapshot.Create(st.Paths, snapshot.CreateOptions{Type: snapshot.TypeFull})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("patch: {test: 1}"), 0o600); err != nil {
		t.Fatal(err)
	}
	base, err := snapshot.Create(st.Paths, snapshot.CreateOptions{Reason: "修改后的快照"})
	if err != nil {
		t.Fatal(err)
	}
	st.Snapshots.Set([]snapshot.Info{target, base})
	view := ui.NewTester(func() {
		backupView(st)
		backupDialogs(st)
	}, 1080, 900)
	defer view.Close()

	clickControl(t, view, "同步历史")
	if !view.HasText("定时") || !view.HasText("失败") {
		t.Fatalf("history: %v", view.Texts())
	}
	clickControl(t, view, "关闭")
	clickControl(t, view, "对比与恢复")
	deadline := time.Now().Add(3 * time.Second)
	for !view.HasText("覆盖") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		view.Frame()
	}
	if !view.HasText("覆盖") || !view.HasText("default.custom.yaml") {
		t.Fatalf("comparison: %v", view.Texts())
	}
	clickControl(t, view, "当前配置 ▾")
	clickControl(t, view, base.CreatedAt.Format("2006-01-02 15:04:05")+" · "+base.Reason)
	deadline = time.Now().Add(3 * time.Second)
	for !view.HasText("有变化") && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		view.Frame()
	}
	if !view.HasText("有变化") || view.HasText("确认恢复并部署") {
		t.Fatalf("snapshot comparison should be read-only: %v", view.Texts())
	}
	clickControl(t, view, "关闭")
	if data, err := os.ReadFile(name); err != nil || string(data) != "patch: {test: 1}" {
		t.Fatalf("preview modified file: %q %v", data, err)
	}
}

func TestDirectSaveAndPreviewPreference(t *testing.T) {
	st := isolatedState(t)
	if st.PreviewPatches.Peek() {
		t.Fatal("preview must be opt-in")
	}
	name := filepath.Join(st.Paths.RimeDir, "default.custom.yaml")
	st.InputCfg.Set(rime.InputSettings{DefaultCustomPath: name, PageSize: 5})
	var ctx *ui.Context
	view := ui.NewTester(func() {
		ctx = ui.Current()
		inputView(st)
		patchReviewDialog(st)
	}, 860, 560)
	defer view.Close()
	clickControl(t, view, "+")
	if data, err := os.ReadFile(name); err != nil || !strings.Contains(string(data), "page_size: 6") {
		t.Fatalf("direct save %q: %v", data, err)
	}
	st.PreviewPatches.Set(true)
	st.savePreviewPreference(ctx)
	if !loadPreviewPreference(st.Paths.AppDir) {
		t.Fatal("preference missing after save")
	}
}
