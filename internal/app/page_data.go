package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/snapshot"
	"squirrel-manager/internal/syncbackend"
)

func (st *State) phraseDraftActive() bool {
	return st.PhraseEditingLine.Peek() >= 0 || st.PhraseFormWord.Peek() != "" ||
		st.PhraseFormCode.Peek() != "" || st.PhraseFormWeight.Peek() != "" ||
		st.BatchImportOpen.Peek() || st.ConfirmDeletePhrase.Peek()
}

func (st *State) setPhraseEntries(entries []rime.PhraseEntry) {
	st.PhraseEntries.Set(entries)
	snap := st.Snapshot.Peek()
	if snap.Phrases.Count != len(entries) {
		snap.Phrases.Count = len(entries)
		st.Snapshot.Set(snap)
	}
}

// A draft keeps its original line numbers and fingerprint until saved or explicitly reloaded.
func (st *State) reloadPhrases(c *ui.Context) {
	st.PhraseEditingLine.Set(-1)
	st.PhraseDoc.Set(nil)
	st.PhraseEntries.Set(nil)
	st.Refresh(c)
}

func (st *State) watchPage(c *ui.Context) {
	ui.Watch(st.Page.Get, func(page, previous string) {
		if previous == "" && !st.Loaded.Peek() {
			st.Refresh(c)
			return
		}
		st.releasePage(previous)
		st.loadPageData(c)
	})
}

func (st *State) releasePage(page string) {
	if page == PagePhrases && !st.phraseDraftActive() {
		st.PhraseDoc.Set(nil)
		st.PhraseEntries.Set(nil)
	}
	if page == PageBackup {
		st.BackupReady.Set(false)
		st.Snapshots.Set(nil)
		st.OtherSyncDevices.Set(nil)
		st.DetectedCloudDirs.Set(nil)
	}
}

func (st *State) stopPageLoad() {
	if st.pageCancel != nil {
		st.pageCancel()
		st.pageCancel = nil
	}
}

func (st *State) beginPageLoad() context.Context {
	st.stopPageLoad()
	ctx, cancel := context.WithCancel(st.windowCtx)
	st.pageCancel = cancel
	return ctx
}

func (st *State) loadPageData(c *ui.Context) {
	st.stopPageLoad()
	if !st.Loaded.Peek() || st.Loading.Peek() {
		return
	}
	switch st.Page.Peek() {
	case PageSettings:
		st.RefreshSystemProxy(c)
	case PagePhrases:
		if st.PhraseDoc.Peek() != nil && st.phraseDraftActive() {
			return
		}
		path := st.Snapshot.Peek().Phrases.FilePath
		st.PhraseDoc.Set(nil)
		st.PhraseEntries.Set(nil)
		st.PhraseLoadError.Set("")
		if path == "" {
			st.PhraseLoadError.Set("未找到 Rime 配置目录")
			return
		}
		ctx := st.beginPageLoad()
		go func() {
			doc, err := rime.LoadPhraseDocContext(ctx, path)
			if ctx.Err() != nil {
				return
			}
			var entries []rime.PhraseEntry
			if err == nil {
				entries = doc.Entries()
			}
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				if err != nil {
					st.PhraseLoadError.Set("读取短语失败：" + err.Error())
					return
				}
				st.setPhraseEntries(entries)
				st.PhraseDoc.Set(doc)
			})
		}()
	case PageBackup:
		st.loadBackupData(c, st.beginPageLoad())
	}
}

func (st *State) loadBackupData(c *ui.Context, ctx context.Context) {
	paths, snap := st.Paths, st.Snapshot.Peek()
	needCreds := !st.syncBackendLoaded
	go func() {
		snaps, _ := snapshot.ListContext(ctx, paths)
		if ctx.Err() != nil {
			return
		}
		cloudDirs := syncbackend.DetectLocalCloudDirs(paths.HomeDir)
		backendCfg := syncbackend.LoadConfig(paths.AppDir)
		var backendCreds syncbackend.Credentials
		if needCreds {
			backendCreds = syncbackend.LoadCredentials()
		}
		if ctx.Err() != nil {
			return
		}
		otherDevices := rime.ListOtherSyncDevices(snap.Sync.SyncDir, snap.Sync.InstallationID)
		autoStatus := syncbackend.LoadAutoSyncStatus(paths.AppDir)
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			st.Snapshots.Set(snaps)
			st.DetectedCloudDirs.Set(cloudDirs)
			if needCreds {
				st.syncBackendLoaded = true
				switch backendCfg.Type {
				case syncbackend.BackendS3:
					st.SyncBackendMode.Set(1)
				case syncbackend.BackendWebDAV:
					st.SyncBackendMode.Set(2)
				default:
					st.SyncBackendMode.Set(0)
				}
				st.S3Endpoint.Set(backendCfg.S3Endpoint)
				if backendCfg.S3Region != "" {
					st.S3Region.Set(backendCfg.S3Region)
				}
				st.S3Bucket.Set(backendCfg.S3Bucket)
				if backendCfg.S3Prefix != "" {
					st.S3Prefix.Set(backendCfg.S3Prefix)
				}
				st.S3UseSSL.Set(backendCfg.S3UseSSL)
				st.WebDAVURL.Set(backendCfg.WebDAVURL)
				if backendCfg.WebDAVPrefix != "" {
					st.WebDAVPrefix.Set(backendCfg.WebDAVPrefix)
				}
				st.S3AccessKey.Set(backendCreds.S3AccessKey)
				st.S3SecretKey.Set(backendCreds.S3SecretKey)
				st.WebDAVUser.Set(backendCreds.WebDAVUser)
				st.WebDAVPass.Set(backendCreds.WebDAVPass)
			}
			if !st.SyncDirty.Peek() {
				dir := snap.Sync.SyncDir
				if (dir == "" || backendCfg.Type != syncbackend.BackendLocal) && paths.HomeDir != "" {
					dir = filepath.Join(paths.HomeDir, "Documents", "鼠须管备份")
				}
				st.SyncDirInput.Set(dir)
				id := snap.Sync.InstallationID
				if id == "" {
					if host, err := os.Hostname(); err == nil && host != "" {
						id = strings.TrimSuffix(host, ".local")
					}
					if id == "" {
						id = "mac"
					}
				}
				st.SyncIDInput.Set(id)
			}
			st.OtherSyncDevices.Set(otherDevices)
			st.AutoSyncStatus.Set(autoStatus)
			st.BackupReady.Set(true)
		})
	}()
}
