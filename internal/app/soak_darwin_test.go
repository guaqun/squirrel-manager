package app

import (
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestWindowSoak runs explicitly so a normal test run doesn't wait through
// the watcher's one-minute recheck. It measures this test process, without
// the native window compositor, real app icon lookups or a live Rime setup.
func TestWindowSoak(t *testing.T) {
	if os.Getenv("SQUIRREL_MANAGER_SOAK") != "1" {
		t.Skip("set SQUIRREL_MANAGER_SOAK=1 to run")
	}
	st := windowFixture(t, 50000)
	sample := func(cycle int) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("closed %d windows: Go heap %.2f MiB, %d goroutines", cycle, float64(m.HeapAlloc)/(1<<20), runtime.NumGoroutine())
	}
	for i := 1; i <= 100; i++ {
		v := ui.NewTester(View(st), 860, 560)
		waitForView(t, v, st.Loaded.Peek)
		st.Page.Set(PagePhrases)
		v.Frame()
		waitForView(t, v, func() bool { return len(st.PhraseEntries.Peek()) == 50000 })
		st.Page.Set(PageAppRules)
		v.Frame()
		st.Page.Set(PageOverview)
		v.Frame()
		v.Close()
		if st.PhraseDoc.Peek() != nil || st.windowCtx.Err() == nil {
			t.Fatal("closed window retained page state")
		}
		if i%25 == 0 || i == 10 {
			time.Sleep(25 * time.Millisecond)
			sample(i)
		}
	}
	v := ui.NewTester(View(st), 860, 560)
	defer v.Close()
	waitForView(t, v, st.Loaded.Peek)
	time.Sleep(300 * time.Millisecond)
	v.Frame()
	gen := st.refreshGen
	cpu := func() time.Duration {
		var r syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
			t.Fatal(err)
		}
		return time.Duration(r.Utime.Nano() + r.Stime.Nano())
	}
	start, before := time.Now(), cpu()
	time.Sleep(65 * time.Second)
	t.Logf("idle %.1fs: process CPU %s", time.Since(start).Seconds(), cpu()-before)
	v.Frame()
	if st.refreshGen != gen {
		t.Fatal("unchanged files triggered a refresh")
	}
}
