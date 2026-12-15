package app

import (
	"context"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/snapshot"
)

// MyGo drops posts to destroyed windows. Keep the completion handler alive
// for operations which can change files or the active input source.
func (st *State) AttachWindow(win *mygo.Window) {
	st.Win = win
	win.OnShow(func() { st.closeWhenIdle = false })
	win.OnClose(func(e *mygo.CloseEvent) {
		if st.IsBusy() {
			e.PreventDefault()
			st.closeWhenIdle = true
			win.Hide()
		}
	})
}

func (st *State) watchWindow(c *ui.Context) {
	ctx, cancel := context.WithCancel(context.Background())
	st.windowCtx = ctx
	ui.Watch(st.IsBusy, func(busy, _ bool) {
		if !busy && st.closeWhenIdle {
			// Finish the current event first. A restore may start a deploy.
			c.Post(func() {
				if st.closeWhenIdle && !st.IsBusy() && st.Win != nil && ctx.Err() == nil {
					st.Win.Close()
				}
			})
		}
	})
	ui.OnCleanup(func() {
		cancel()
		st.releaseWindow()
	})
}

// The same State is reused on macOS when the Dock reopens the window.
// Keep user drafts and operation results, release transient views and callbacks.
func (st *State) releaseWindow() {
	st.Win = nil
	st.closeWhenIdle = false
	st.refreshGen++
	st.refreshQueued = false
	st.stopPageLoad()
	st.detailGeneration++
	st.Loading.Set(false)
	st.Loaded.Set(false)
	st.UpdateChecking.Set(false)
	st.TestingConnection.Set(false)
	st.WallpaperExtracting.Set(false)
	st.RimeIceChecking.Set(false)
	st.SyncCardHighlight.Set(false)
	st.HasUpdateReport.Set(false)
	if st.DeployResult.Peek().Outcome == rime.DeploySuccess {
		st.HasDeployResult.Set(false)
	}
	if st.SyncResult.Peek().Outcome == rime.SyncSuccess {
		st.HasSyncResult.Set(false)
	}
	st.PatchReviewOpen.Set(false)
	st.PatchReview.Set(nil)
	st.ConfirmOverwrite.Set(false)
	st.pendingConflictReload, st.pendingConflictForce = nil, nil
	st.ConfirmDeletePhrase.Set(false)
	st.ConfirmRestoreSnapshot.Set(false)
	st.SnapshotReview.Set(nil)
	st.SnapshotDetailOpen.Set(false)
	st.ViewingSnapshot.Set(snapshot.Info{})
	st.SyncHistoryOpen.Set(false)
	st.SyncHistory.Set(nil)
	st.releasePage(PageBackup)
	st.releasePage(PagePhrases)
}
