package syncbackend

import (
	"context"
	"errors"
	"time"

	"squirrel-manager/internal/rime"
)

// RunHeadlessSync shares the GUI pipeline without starting the GUI or scanning the full Rime directory.
func RunHeadlessSync(ctx context.Context, paths rime.Paths) error {
	session, err := BeginSync(paths)
	if err != nil {
		return err
	}
	defer session.Close()
	res := session.Run(ctx, Scheduled, nil, nil)
	msg := res.Message
	if res.Detail != "" {
		msg += " · " + res.Detail
	}
	if res.Outcome == rime.SyncFailed || res.Outcome == rime.SyncCanceled {
		err = errors.New(msg)
	}
	statusErr := SaveAutoSyncStatus(paths.AppDir, AutoSyncStatus{LastRunAt: time.Now(), Success: err == nil, Message: msg, Outcome: res.Outcome})
	return errors.Join(err, statusErr)
}
