package syncbackend

import (
	"context"
	"errors"
	"fmt"
	"time"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/runner"
)

// RunHeadlessSync executes a complete background sync (Local, S3, or WebDAV) without starting the GUI.
// Designed to be invoked by macOS launchd (`鼠管家 --sync-now`) so scheduled sync uses 0 MB resident RAM.
func RunHeadlessSync(ctx context.Context, paths rime.Paths) error {
	netCfg := runner.LoadNetworkConfig(paths.AppDir)
	runner.SetActiveNetworkConfig(netCfg)

	record := func(ok bool, msg string) {
		_ = SaveAutoSyncStatus(paths.AppDir, AutoSyncStatus{
			LastRunAt: time.Now(),
			Success:   ok,
			Message:   msg,
		})
	}

	env := rime.Detect(ctx, paths)
	syncInfo := env.Sync
	if !syncInfo.Configured {
		msg := "未配置同步，已跳过定时同步"
		record(false, msg)
		return errors.New(msg)
	}

	cfg := LoadConfig(paths.AppDir)
	if cfg.Type == BackendLocal || cfg.Type == "" {
		res := rime.RunSync(ctx, paths, rime.SyncOptions{}, nil)
		if res.Outcome == rime.SyncFailed {
			record(false, res.Message+": "+res.Detail)
			return fmt.Errorf("%s: %s", res.Message, res.Detail)
		}
		record(true, res.Message)
		return nil
	}

	creds := LoadCredentials()
	client, err := NewRemoteClient(cfg, creds)
	if err != nil {
		record(false, err.Error())
		return err
	}
	res, err := RunRemoteSync(ctx, paths, client, syncInfo.InstallationID, func(sctx context.Context, _ string) rime.SyncResult {
		return rime.RunSync(sctx, paths, rime.SyncOptions{}, nil)
	}, nil)
	if err != nil {
		record(false, err.Error())
		return err
	}
	summary := fmt.Sprintf("同步完成（拉取 %d / 上传 %d / 跳过 %d）", res.Pulled, res.Pushed, res.Skipped)
	record(true, summary)
	return nil
}
