//go:build darwin

package platform

import (
	"context"
	"os/exec"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/syncbackend"
)

type darwinPlatform struct{}

func newCurrentPlatform() Platform {
	return darwinPlatform{}
}

func (darwinPlatform) Name() string {
	return "darwin"
}

func (darwinPlatform) DefaultPaths() rime.Paths {
	return rime.DefaultPaths()
}

func (darwinPlatform) DetectFrontend(ctx context.Context, paths rime.Paths) rime.SquirrelStatus {
	return rime.DetectSquirrel(ctx, paths.SquirrelApp)
}

func (darwinPlatform) DetectInputSource(ctx context.Context, paths rime.Paths) rime.InputSourceStatus {
	return rime.DetectInputSource(ctx, paths.HIToolboxPlist)
}

func (darwinPlatform) IsFrontendRunning() bool {
	return rime.IsSquirrelRunning()
}

func (darwinPlatform) Deploy(ctx context.Context, paths rime.Paths, opts rime.DeployOptions, onLine func(string)) rime.DeployResult {
	return rime.Deploy(ctx, paths, opts, onLine)
}

func (darwinPlatform) Sync(ctx context.Context, paths rime.Paths, opts rime.SyncOptions, onLine func(string)) rime.SyncResult {
	return rime.RunSync(ctx, paths, opts, onLine)
}

func (darwinPlatform) SaveCredentials(creds syncbackend.Credentials) error {
	return syncbackend.SaveCredentials(creds)
}

func (darwinPlatform) LoadCredentials() syncbackend.Credentials {
	return syncbackend.LoadCredentials()
}

func (darwinPlatform) OpenInputSourceSettings() error {
	const target = "x-apple.systempreferences:com.apple.Keyboard-Settings.extension"
	if err := exec.Command("open", target).Run(); err != nil {
		return exec.Command("open", "/System/Applications/System Settings.app").Run()
	}
	return nil
}

func (darwinPlatform) OpenFrontendDownloadPage() error {
	return exec.Command("open", rime.SquirrelOfficialDownloadURL).Run()
}
