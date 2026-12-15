package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/snapshot"
)

func benchmarkFile(b *testing.B, name string, data []byte) {
	b.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0o600); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkLogTail(b *testing.B) {
	dir := b.TempDir()
	benchmarkFile(b, filepath.Join(dir, "rime.Squirrel.INFO"), []byte(strings.Repeat(strings.Repeat("x", 63)+"\n", 131072)))
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := rime.ReadSquirrelLogTail(dir, "", 80); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPhraseModel(b *testing.B) {
	path := filepath.Join(b.TempDir(), "custom_phrase.txt")
	benchmarkFile(b, path, []byte(strings.Repeat("你好\tnihao\t10\textra\n", 50000)))
	b.ReportAllocs()
	for b.Loop() {
		doc, err := rime.LoadPhraseDoc(path)
		if err != nil {
			b.Fatal(err)
		}
		runtime.KeepAlive(doc.Entries())
	}
}

func BenchmarkPhraseView(b *testing.B) {
	b.Setenv("HOME", b.TempDir())
	st := NewState()
	entries := make([]rime.PhraseEntry, 2000)
	for i := range entries {
		entries[i] = rime.PhraseEntry{LineIndex: i, Word: fmt.Sprintf("测试%d", i), Code: "ceshi"}
	}
	st.PhraseEntries.Set(entries)
	b.ReportAllocs()
	for b.Loop() {
		v := ui.NewTester(func() { phrasesView(st) }, 860, 560)
		if !v.HasText("测试0") {
			b.Fatal("first row missing")
		}
		v.Close()
	}
}

func BenchmarkSnapshotList(b *testing.B) {
	p := rime.Paths{AppDir: b.TempDir()}
	sp := snapshot.Info{CreatedAt: time.Now(), FileCount: 500}
	for i := range sp.FileCount {
		sp.Files = append(sp.Files, snapshot.FileEntry{RelPath: fmt.Sprintf("dict.userdb/%06d.ldb", i), SHA256: strings.Repeat("1", 64)})
	}
	for i := range 30 {
		sp.ID = fmt.Sprintf("snapshot-%d", i)
		data, err := json.MarshalIndent(sp, "", "  ")
		if err != nil {
			b.Fatal(err)
		}
		benchmarkFile(b, filepath.Join(p.SnapshotsDir(), sp.ID, "manifest.json"), data)
	}
	b.ReportAllocs()
	for b.Loop() {
		list, err := snapshot.List(p)
		if err != nil || len(list) != 30 {
			b.Fatalf("list %d: %v", len(list), err)
		}
		runtime.KeepAlive(list)
	}
}

func BenchmarkFullSnapshot(b *testing.B) {
	p := rime.Paths{AppDir: b.TempDir(), RimeDir: b.TempDir()}
	benchmarkFile(b, filepath.Join(p.RimeDir, "dict.userdb", "000001.ldb"), make([]byte, 8<<20))
	b.ReportAllocs()
	for b.Loop() {
		info, err := snapshot.Create(p, snapshot.CreateOptions{Type: snapshot.TypeFull})
		if err != nil {
			b.Fatal(err)
		}
		if err := snapshot.Delete(p, info.ID); err != nil {
			b.Fatal(err)
		}
	}
}

// Exercise the overview's local reads with a synthetic environment. No system
// plist, installed application, Keychain or live Rime directory is accessed.
func BenchmarkOverviewReads(b *testing.B) {
	root := b.TempDir()
	paths := rime.Paths{HomeDir: root, RimeDir: filepath.Join(root, "Rime"), AppDir: filepath.Join(root, "app"), HIToolboxPlist: filepath.Join(root, "fake.plist"), SquirrelApp: filepath.Join(root, "fake.app"), LogDir: filepath.Join(root, "logs")}
	benchmarkFile(b, filepath.Join(paths.RimeDir, "custom_phrase.txt"), []byte(strings.Repeat("你好\tnihao\t10\n", 50000)))
	benchmarkFile(b, filepath.Join(paths.RimeDir, "build", "default.yaml"), []byte("config_version: 1"))
	for i := range 250 {
		benchmarkFile(b, filepath.Join(paths.RimeDir, fmt.Sprintf("dict-%d.dict.yaml", i)), nil)
		benchmarkFile(b, filepath.Join(paths.RimeDir, "cn_dicts", fmt.Sprintf("%d.txt", i)), nil)
	}
	b.ReportAllocs()
	for b.Loop() {
		snap := rime.Detect(b.Context(), paths)
		if snap.Phrases.Count != 50000 || snap.RimeIce.DictStats.CNDictFiles != 250 {
			b.Fatal("incomplete overview")
		}
		_, _ = rime.ReadInputSettings(paths.RimeDir, snap.CurrentSchemaID, snap.CurrentSchemaName)
		_, _ = rime.ReadAppearanceSettings(paths.RimeDir)
		_, _, _ = rime.ReadSquirrelLogTail(paths.LogDir, root, 80)
	}
}

func BenchmarkPhraseSearch(b *testing.B) {
	entries := make([]rime.PhraseEntry, 50000)
	for i := range entries {
		entries[i] = rime.PhraseEntry{LineIndex: i, Word: "你好", Code: "nihao"}
	}
	b.ReportAllocs()
	for b.Loop() {
		if len(filterPhrases(entries, "ni")) != len(entries) {
			b.Fatal("missing results")
		}
	}
}

func BenchmarkRuleList(b *testing.B) {
	b.Setenv("HOME", b.TempDir())
	st := NewState()
	// Keep native AppKit calls out of the list layout benchmark.
	st.resolveIcon = func(string) rime.ResolvedAppMeta { return rime.ResolvedAppMeta{} }
	rules := make([]rime.AppOptionRule, 1000)
	for i := range rules {
		rules[i] = rime.AppOptionRule{AppName: fmt.Sprintf("App %d", i), BundleID: fmt.Sprintf("test.app.%d", i), Mode: rime.AppModeEnglish}
	}
	st.AppearanceCfg.Set(rime.AppearanceSettings{AppRules: rules})
	b.ReportAllocs()
	for b.Loop() {
		v := ui.NewTester(func() { appRulesView(st) }, 860, 560)
		if !v.HasText("App 0") {
			b.Fatal("missing first rule")
		}
		v.Close()
	}
}

func BenchmarkSidebarIcon(b *testing.B) {
	data, err := os.ReadFile("../../resources/icon.png")
	if err != nil {
		b.Fatal(err)
	}
	st := &State{}
	b.ReportAllocs()
	for b.Loop() {
		st.SetAppIcon(data)
		if st.sidebarIcon() == nil {
			b.Fatal("missing app icon")
		}
	}
	w, h := ui.ImageSize(st.sidebarIcon())
	b.ReportMetric(float64(w*h*4), "RGBA-bytes")
}

// Read the same three custom files used by the startup and manual refresh paths.
func BenchmarkSettingsRead(b *testing.B) {
	dir := b.TempDir()
	for _, name := range []string{"default", "demo", "squirrel"} {
		benchmarkFile(b, filepath.Join(dir, name+".custom.yaml"), []byte("patch:\n  menu/page_size: 7\n  app_options/test.app/ascii_mode: true\n"))
	}
	b.ReportAllocs()
	for b.Loop() {
		input, err := rime.ReadInputSettings(dir, "demo", "Demo")
		if err != nil || input.PageSize != 7 {
			b.Fatal("input settings", err)
		}
		appearance, err := rime.ReadAppearanceSettings(dir)
		if err != nil || len(appearance.AppRules) != 1 {
			b.Fatal("app settings", err)
		}
	}
}

func BenchmarkUnchangedRules(b *testing.B) {
	b.Setenv("HOME", b.TempDir())
	st := NewState()
	st.resolveIcon = func(id string) rime.ResolvedAppMeta { return rime.ResolvedAppMeta{BundleID: id} }
	cfg := rime.AppearanceSettings{AppRules: make([]rime.AppOptionRule, 1000)}
	for i := range cfg.AppRules {
		cfg.AppRules[i] = rime.AppOptionRule{AppName: fmt.Sprintf("App %d", i), BundleID: fmt.Sprintf("test.app.%d", i), Mode: rime.AppModeEnglish}
	}
	st.AppearanceCfg.Set(cfg)
	v := ui.NewTester(func() { appRulesView(st) }, 860, 560)
	defer v.Close()
	v.Frame()
	b.ReportAllocs()
	for b.Loop() {
		cfg.Adjustments.FontPoint++
		st.AppearanceCfg.Set(cfg)
		v.Frame()
	}
}
