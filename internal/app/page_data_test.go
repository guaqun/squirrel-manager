package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
)

func TestPhrasePageLifetime(t *testing.T) {
	st := isolatedState(t)
	path := filepath.Join(st.Paths.RimeDir, "custom_phrase.txt")
	var data strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&data, "词条%d\tcode\n", i)
	}
	if err := os.WriteFile(path, []byte(data.String()), 0600); err != nil {
		t.Fatal(err)
	}
	st.Snapshot.Set(rime.EnvironmentSnapshot{Phrases: rime.PhraseStats{FilePath: path, Count: 2000}})
	st.Loaded.Set(true)
	view := ui.NewTester(func() {
		st.watchPage(ui.Current())
		ui.Dynamic(func() {
			if st.Page.Get() == PagePhrases && st.PhraseDoc.Get() != nil {
				phrasesView(st)
			}
		})
	}, 860, 560)
	defer view.Close()
	visit := func(page string) { st.Page.Set(page); view.Frame() }
	if st.PhraseDoc.Peek() != nil || st.syncBackendLoaded {
		t.Fatal("overview loaded inactive page data")
	}
	visit(PagePhrases)
	visit(PageOverview)
	visit(PagePhrases)
	deadline := time.Now().Add(3 * time.Second)
	for st.PhraseDoc.Peek() == nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		view.Frame()
	}
	if !view.HasText("词条0") || view.HasText("词条1999") || len(view.Texts()) > 200 {
		t.Fatalf("unexpected visible rows, text count %d", len(view.Texts()))
	}
	st.PhraseQuery.Set("词条1999")
	view.Frame()
	if !view.HasText("词条1999") || view.HasText("词条0") {
		t.Fatal("search did not reveal last entry")
	}
	old := st.PhraseDoc.Peek()
	st.PhraseEditingLine.Set(1999)
	visit(PageOverview)
	visit(PagePhrases)
	if st.PhraseDoc.Peek() != old {
		t.Fatal("draft lost its original document")
	}
	st.PhraseEditingLine.Set(-1)
	visit(PageOverview)
	if st.PhraseDoc.Peek() != nil || st.PhraseEntries.Peek() != nil || st.Snapshot.Peek().Phrases.Count != 2000 {
		t.Fatal("expected only the sidebar count to remain")
	}
}

func TestConfigWatcherCreateReplaceAndRemove(t *testing.T) {
	st := isolatedState(t)
	dir := st.Paths.RimeDir
	st.recordWatchedMtimes(dir)
	path := filepath.Join(dir, "default.custom.yaml")
	stop, done := make(chan struct{}), make(chan struct{})
	changed := make(chan bool, 8)
	go func() {
		defer close(done)
		watchConfigDir(stop, dir, func() {
			select {
			case changed <- st.checkWatchedMtimesChanged(dir):
			case <-stop:
			}
		})
	}()
	defer func() {
		close(stop)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("watcher failed to stop")
		}
	}()
	wait := func(want bool) {
		t.Helper()
		deadline := time.After(3 * time.Second)
		for {
			select {
			case got := <-changed:
				if got == want {
					return
				}
			case <-deadline:
				t.Fatalf("watcher did not report changed=%v", want)
			}
		}
	}
	wait(false)
	if err := os.WriteFile(path, []byte("patch: {}"), 0600); err != nil {
		t.Fatal(err)
	}
	wait(true)
	if err := rime.AtomicWriteFile(path, []byte("patch: {test: 1}"), 0600); err != nil {
		t.Fatal(err)
	}
	wait(true)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	wait(true)
}
