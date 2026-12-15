package syncbackend

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"squirrel-manager/internal/rime"
)

func TestHistoryBoundedAndPrivate(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < HistoryLimit+3; i++ {
		e := HistoryEntry{DurationMS: int64(i)}
		for n := 0; n < HistoryFileLimit+3; n++ {
			e.addFiles("↑ ", []string{fmt.Sprintf("private-device/file-%d.txt", n)})
		}
		if err := appendHistory(dir, e); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := LoadHistory(dir)
	if err != nil || len(entries) != HistoryLimit {
		t.Fatalf("entries=%d err=%v", len(entries), err)
	}
	if entries[0].DurationMS != HistoryLimit+2 || entries[HistoryLimit-1].DurationMS != 3 || len(entries[0].Files) != HistoryFileLimit {
		t.Fatal("limit/order")
	}
	st, err := os.Stat(historyPath(dir))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("history permissions: %v %v", st, err)
	}
	data, _ := os.ReadFile(historyPath(dir))
	if strings.Contains(string(data), "private-device") {
		t.Fatal("history includes device paths")
	}
}

func TestManualAndScheduledHistory(t *testing.T) {
	p := rime.Paths{HomeDir: t.TempDir(), RimeDir: t.TempDir(), AppDir: t.TempDir()}
	if err := RunHeadlessSync(context.Background(), p); err == nil {
		t.Fatal("missing config")
	}
	if _, err := rime.SaveSyncSettings(filepath.Join(p.RimeDir, "installation.yaml"), nil, t.TempDir(), "test-device"); err != nil {
		t.Fatal(err)
	}
	s, err := BeginSync(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Run(context.Background(), Manual, nil, nil)
	history, err := LoadHistory(p.AppDir)
	if err != nil || len(history) != 2 || history[0].Trigger != Manual || history[0].Outcome != rime.SyncNoChange || history[1].Trigger != Scheduled || history[1].Outcome != rime.SyncFailed {
		t.Fatalf("got %+v err=%v", history, err)
	}
	data, _ := os.ReadFile(historyPath(p.AppDir))
	if strings.Contains(string(data), p.RimeDir) {
		t.Fatal("history contains raw diagnostic details")
	}
}
