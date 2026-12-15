package app

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fsnotify/fsnotify"
)

func watchedConfig(name string) bool {
	name = strings.ToLower(name)
	return strings.HasSuffix(name, ".custom.yaml") || strings.HasSuffix(name, ".txt") || name == "installation.yaml"
}

func (st *State) StartConfigWatcher(c *ui.Context) func() {
	dir := st.Paths.RimeDir
	st.recordWatchedMtimes(dir)
	stop := make(chan struct{})
	pending := false
	refresh := func() {
		if st.phraseDraftActive() {
			c.Toast("检测到配置文件被外部修改，保存前将进行冲突校验")
		}
		st.Refresh(c)
	}
	ui.Watch(st.IsBusy, func(busy, _ bool) {
		if !busy && pending {
			pending = false
			refresh()
		}
	})
	go watchConfigDir(stop, dir, func() {
		if st.checkWatchedMtimesChanged(dir) {
			c.Post(func() {
				if st.IsBusy() {
					pending = true
					return
				}
				refresh()
			})
		}
	})
	return func() { close(stop) }
}

// Coalesce bursts from editors' temporary files and atomic renames. Recheck
// periodically for symlink targets and retry when the directory is missing.
func watchConfigDir(stop <-chan struct{}, dir string, check func()) {
	for {
		w, err := fsnotify.NewWatcher()
		if err == nil {
			if err = w.Add(dir); err == nil {
				check()
				watchEvents(stop, w, dir, check)
			}
			w.Close()
		}
		select {
		case <-stop:
			return
		case <-time.After(5 * time.Second):
			check()
		}
	}
}

func watchEvents(stop <-chan struct{}, w *fsnotify.Watcher, dir string, check func()) {
	fallback := time.NewTicker(time.Minute)
	defer fallback.Stop()
	timer := time.NewTimer(time.Second)
	timer.Stop()
	defer timer.Stop()
	for {
		select {
		case <-stop:
			return
		case event, ok := <-w.Events:
			if !ok || (event.Name == dir && event.Has(fsnotify.Remove|fsnotify.Rename)) {
				return
			}
			if watchedConfig(filepath.Base(event.Name)) {
				timer.Reset(200 * time.Millisecond)
			}
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
			timer.Reset(200 * time.Millisecond)
		case <-timer.C:
			check()
		case <-fallback.C:
			check()
		}
	}
}
