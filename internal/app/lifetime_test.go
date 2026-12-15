package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/snapshot"
)

func windowFixture(t *testing.T, phrases int) *State {
	t.Helper()
	st := isolatedState(t)
	st.Paths.SquirrelApp = filepath.Join(st.Paths.HomeDir, "absent.app")
	st.Paths.HIToolboxPlist = filepath.Join(st.Paths.HomeDir, "fake.plist")
	st.Paths.LogDir = t.TempDir()
	st.resolveIcon = func(id string) rime.ResolvedAppMeta { return rime.ResolvedAppMeta{BundleID: id} }
	if err := os.WriteFile(filepath.Join(st.Paths.RimeDir, "custom_phrase.txt"), []byte(strings.Repeat("测试\tceshi\n", phrases)), 0600); err != nil {
		t.Fatal(err)
	}
	return st
}

func waitForView(t *testing.T, view *ui.Tester, ready func() bool) {
	t.Helper()
	until := time.Now().Add(5 * time.Second)
	for !ready() {
		if time.Now().After(until) {
			t.Fatal("timed out waiting for view")
		}
		time.Sleep(time.Millisecond)
		view.Frame()
	}
}

func TestWindowReopen(t *testing.T) {
	st := windowFixture(t, 2000)
	st.Page.Set(PagePhrases)
	v := ui.NewTester(View(st), 860, 560)
	waitForView(t, v, func() bool { return st.PhraseDoc.Peek() != nil })
	ctx := st.windowCtx
	st.Snapshots.Set([]snapshot.Info{{ID: "test"}})
	st.pendingConflictForce = func() { t.Error("unexpected overwrite") }
	v.Close()
	if ctx.Err() == nil || st.Loading.Peek() || st.Loaded.Peek() || st.PhraseDoc.Peek() != nil || st.PhraseEntries.Peek() != nil || st.Snapshots.Peek() != nil || st.pendingConflictForce != nil {
		t.Fatal("transient window data retained after close")
	}
	v = ui.NewTester(View(st), 860, 560)
	waitForView(t, v, func() bool { return st.PhraseDoc.Peek() != nil })
	doc := st.PhraseDoc.Peek()
	st.PhraseEditingLine.Set(3)
	st.PhraseFormWord.Set("草稿")
	v.Close()
	v = ui.NewTester(View(st), 860, 560)
	defer v.Close()
	waitForView(t, v, st.Loaded.Peek)
	if st.PhraseDoc.Peek() != doc || st.PhraseFormWord.Peek() != "草稿" || st.PhraseEditingLine.Peek() != 3 {
		t.Fatal("lost original document or draft on reopen")
	}
}

func TestRulesCancelQueuedIcons(t *testing.T) {
	st := isolatedState(t)
	var calls atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	st.resolveIcon = func(id string) rime.ResolvedAppMeta {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return rime.ResolvedAppMeta{BundleID: id}
	}
	rules := make([]rime.AppOptionRule, 1000)
	for i := range rules {
		rules[i].BundleID = fmt.Sprintf("test.app.%d", i)
		rules[i].Mode = rime.AppModeEnglish
	}
	st.AppearanceCfg.Set(rime.AppearanceSettings{AppRules: rules})
	v := ui.NewTester(func() { appRulesView(st) }, 860, 560)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		close(release)
		v.Close()
		t.Fatal("no icon lookup")
	}
	if !v.HasText("test.app.0") || v.HasText("test.app.999") {
		t.Error("rule virtualization failed")
	}
	v.Close()
	close(release)
	select {
	case st.iconSlot <- struct{}{}:
		<-st.iconSlot
	case <-time.After(2 * time.Second):
		t.Fatal("icon resolver blocked")
	}
	if calls.Load() != 1 {
		t.Fatalf("queued requests ran after closing: %d", calls.Load())
	}
}

func TestRuleCacheBoundAndModes(t *testing.T) {
	var cache ruleIcons
	for i := range ruleIconLimit * 3 {
		cache.remember(ruleIcon{id: fmt.Sprint(i)})
	}
	for i, icon := range cache.entries {
		if icon.id != fmt.Sprint(ruleIconLimit*2+i) {
			t.Fatal("cache did not evict old entries")
		}
	}
	suggestions := suggestedApps([]rime.AppOptionRule{{BundleID: "com.apple.Terminal", Mode: rime.AppModeChinese}})
	if len(suggestions) != len(rime.PresetApps())-1 {
		t.Fatal("configured preset should be absent from suggestions")
	}
	for _, item := range suggestions {
		if item.BundleID == "com.apple.Terminal" || item.AppName == "" || item.Mode != rime.AppModeFollow {
			t.Fatalf("invalid suggestion %+v", item)
		}
	}
}

func TestRuleIconReuse(t *testing.T) {
	st := isolatedState(t)
	png, err := os.ReadFile("../../resources/icon.png")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	st.resolveIcon = func(id string) rime.ResolvedAppMeta {
		calls.Add(1)
		return rime.ResolvedAppMeta{BundleID: id, Name: "已解析名称", IconPNG: png}
	}
	show := ui.NewSignal(true)
	var cache ruleIcons
	v := ui.NewTester(func() {
		ui.Show(show.Get, func() {
			icon := cache.forRow(st, "test.app")
			ui.Text(func() string { return icon().name })
		})
	}, 400, 300)
	defer v.Close()
	waitForView(t, v, func() bool { return v.HasText("已解析名称") })
	if w, h := ui.ImageSize(cache.entries[0].img); w != 64 || h != 64 {
		t.Fatalf("unexpected icon size %v x %v", w, h)
	}
	show.Set(false)
	v.Frame()
	show.Set(true)
	v.Frame()
	if !v.HasText("已解析名称") || calls.Load() != 1 {
		t.Fatal("icon was not reused")
	}
}
