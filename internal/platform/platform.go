package platform

import (
	"context"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/syncbackend"
)

// Platform abstracts OS-specific Rime frontend operations (paths, frontend detection,
// input source checks, deploy/sync triggers, OS credential storage, and system settings)
// so macOS Squirrel and future Windows Weasel (小狼毫) / Linux fcitx5-rime share the same core.
type Platform interface {
	Name() string
	DefaultPaths() rime.Paths
	DetectFrontend(ctx context.Context, paths rime.Paths) rime.SquirrelStatus
	DetectInputSource(ctx context.Context, paths rime.Paths) rime.InputSourceStatus
	IsFrontendRunning() bool
	Deploy(ctx context.Context, paths rime.Paths, opts rime.DeployOptions, onLine func(string)) rime.DeployResult
	Sync(ctx context.Context, paths rime.Paths, opts rime.SyncOptions, onLine func(string)) rime.SyncResult
	SaveCredentials(creds syncbackend.Credentials) error
	LoadCredentials() syncbackend.Credentials
	OpenInputSourceSettings() error
	OpenFrontendDownloadPage() error
}

// Current returns the Platform implementation for the host operating system.
func Current() Platform {
	return newCurrentPlatform()
}
