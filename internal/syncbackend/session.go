package syncbackend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"squirrel-manager/internal/rime"
)

// A Session holds an OS lock across configuration changes, merge and upload.
// Closing the descriptor (including on process exit) releases the lock.
type Session struct {
	paths rime.Paths
	lock  *os.File
}

func BeginSync(paths rime.Paths) (*Session, error) {
	if err := os.MkdirAll(paths.AppDir, 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(paths.AppDir, "sync.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("其他同步任务正在运行，请稍后重试")
		}
		return nil, err
	}
	return &Session{paths: paths, lock: f}, nil
}

func (s *Session) Close() { _ = s.lock.Close() }

// Run uses the saved configuration, including the directory Squirrel actually reads.
func (s *Session) Run(ctx context.Context, trigger Trigger, onLine, onStep func(string)) rime.SyncResult {
	entry := HistoryEntry{Started: time.Now(), Trigger: trigger}
	res := s.run(ctx, &entry, onLine, onStep)
	entry.DurationMS = time.Since(entry.Started).Milliseconds()
	entry.Outcome = res.Outcome
	entry.Message = res.Message
	if entry.Backend == BackendLocal {
		entry.Local = len(res.ChangedFiles)
		entry.addFiles("", res.ChangedFiles)
	}
	if err := appendHistory(s.paths.AppDir, entry); err != nil {
		res.Detail = strings.TrimSpace(res.Detail + " · 无法保存同步历史")
		if onLine != nil {
			onLine(err.Error())
		}
	}
	return res
}

func (s *Session) run(ctx context.Context, entry *HistoryEntry, onLine, onStep func(string)) rime.SyncResult {
	cfg, err := readConfig(s.paths.AppDir)
	if err != nil {
		return rime.SyncResult{Outcome: rime.SyncFailed, Message: "读取同步配置失败", Detail: err.Error()}
	}
	entry.Backend = cfg.Type
	info := rime.DetectSyncStatus(s.paths)
	if !info.Configured || !rime.ValidInstallationID(info.InstallationID) {
		return rime.SyncResult{Outcome: rime.SyncFailed, Message: "请先配置有效的同步目录和设备标识"}
	}
	opts := rime.SyncOptions{SyncDir: info.SyncDir, InstallationID: info.InstallationID}
	if cfg.Type == BackendLocal {
		if info.SyncDir == legacyStagingDir(s.paths.AppDir) || strings.HasPrefix(info.SyncDir, filepath.Join(s.paths.AppDir, "sync-targets")+string(filepath.Separator)) {
			return rime.SyncResult{Outcome: rime.SyncFailed, Message: "本地同步目录指向远端中转目录，请重新选择同步目录"}
		}
		return rime.RunSync(ctx, s.paths, opts, onLine)
	}
	creds := LoadCredentials()
	dir := RemoteStagingDir(s.paths.AppDir, cfg, creds)
	if info.SyncDir != dir && info.SyncDir != legacyStagingDir(s.paths.AppDir) {
		return rime.SyncResult{Outcome: rime.SyncFailed, Message: "同步目录与远端设置不匹配，请重新保存同步配置"}
	}
	client, err := NewRemoteClient(cfg, creds)
	if err != nil {
		return rime.SyncResult{Outcome: rime.SyncFailed, Message: "初始化同步失败", Detail: err.Error()}
	}
	return s.runRemote(ctx, opts, client, entry, onLine, onStep)
}

func (s *Session) runRemote(ctx context.Context, opts rime.SyncOptions, client RemoteClient, entry *HistoryEntry, onLine, onStep func(string)) rime.SyncResult {
	summary, err := runRemoteSync(ctx, opts.SyncDir, client, opts.InstallationID, func(ctx context.Context, dir string) rime.SyncResult {
		opts.SyncDir = dir
		return rime.RunSync(ctx, s.paths, opts, onLine)
	}, onStep)
	entry.Pulled, entry.Pushed, entry.Skipped = summary.Pulled, summary.Pushed, summary.Skipped
	entry.addFiles("↓ ", summary.pulledFiles)
	entry.addFiles("↑ ", summary.pushedFiles)
	if errors.Is(err, context.Canceled) {
		return rime.SyncResult{Outcome: rime.SyncCanceled, Message: "已取消远端同步"}
	}
	if err != nil {
		return rime.SyncResult{Outcome: rime.SyncFailed, Message: "远端同步失败", Detail: err.Error()}
	}
	res := summary.LocalSyncResult
	if res.Outcome == rime.SyncSuccess {
		res.Message = "远端双向同步成功"
		res.Detail = ""
	}
	res.Detail = strings.TrimSpace(fmt.Sprintf("拉取 %d 个文件 · 推送 %d 个文件 · 跳过未变更 %d 个  %s", summary.Pulled, summary.Pushed, summary.Skipped, res.Detail))
	return res
}
