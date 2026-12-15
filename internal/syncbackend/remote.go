package syncbackend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"squirrel-manager/internal/rime"
)

// RemoteObject describes one file stored in a remote S3 bucket or WebDAV directory.
type RemoteObject struct {
	RelPath      string // Relative to configured prefix, e.g. "<device_id>/rime_ice.userdb.txt"
	Size         int64
	ETag         string
	LastModified time.Time
}

// RemoteClient abstracts S3 and WebDAV operations for the bidirectional Rime sync engine.
type RemoteClient interface {
	TestConnection(ctx context.Context) error
	List(ctx context.Context) ([]RemoteObject, error)
	Download(ctx context.Context, relPath string) ([]byte, error)
	Upload(ctx context.Context, relPath string, data []byte) error
}

type syncFileRecord struct {
	ETag         string `json:"etag,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	Size         int64  `json:"size"`
	LastModified int64  `json:"last_modified,omitempty"`
}

type syncStateStore struct {
	Files map[string]syncFileRecord `json:"files"`
}

// RemoteSyncResult summarizes a completed remote Pull -> Local Rime Merge -> Push cycle.
type RemoteSyncResult struct {
	Pulled                   int
	Pushed                   int
	Skipped                  int
	LocalSyncResult          rime.SyncResult
	pulledFiles, pushedFiles []string
}

// NewRemoteClient constructs the appropriate RemoteClient (S3 or WebDAV) from Config + Credentials.
func NewRemoteClient(cfg Config, creds Credentials) (RemoteClient, error) {
	switch cfg.Type {
	case BackendS3:
		return NewS3Client(cfg, creds)
	case BackendWebDAV:
		return NewWebDAVClient(cfg, creds)
	default:
		return nil, fmt.Errorf("当前模式 %q 不是远端同步后端", cfg.Type)
	}
}

// runRemoteSync executes the safe multi-device bidirectional sync pipeline:
// 1. TestConnection
// 2. Pull other devices' subdirectories into stagingDir (atomic writes, incremental skip)
// 3. Run local Squirrel --sync merge against stagingDir
// 4. Push changed files from stagingDir/<localDeviceID>/ to remote
func runRemoteSync(
	ctx context.Context,
	stagingDir string,
	client RemoteClient,
	localDeviceID string,
	localSyncFn func(ctx context.Context, stagingDir string) rime.SyncResult,
	onStep func(string),
) (RemoteSyncResult, error) {
	if client == nil {
		return RemoteSyncResult{}, errors.New("远端同步客户端未初始化")
	}
	if !rime.ValidInstallationID(localDeviceID) {
		return RemoteSyncResult{}, errors.New("设备标识（installation_id）无效")
	}
	step := func(msg string) {
		if onStep != nil {
			onStep(msg)
		}
	}

	statePath := stagingDir + ".json"
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		return RemoteSyncResult{}, fmt.Errorf("创建本地中转目录失败: %w", err)
	}

	state := loadSyncState(statePath)
	var summary RemoteSyncResult

	// Step 1: Test connection
	step("步骤 1/4：正在连接远端存储…")
	if err := client.TestConnection(ctx); err != nil {
		return summary, fmt.Errorf("步骤 1/4 失败（连接远端失败，本地目录未受影响）: %w", err)
	}

	// Step 2: Pull other devices' subdirectories
	step("步骤 2/4：正在拉取其他设备同步文件…")
	objects, err := client.List(ctx)
	if err != nil {
		return summary, fmt.Errorf("步骤 2/4 失败（列举远端文件失败，本地目录未受影响）: %w", err)
	}
	remoteSizes := make(map[string]int64)
	for _, obj := range objects {
		rel := strings.TrimPrefix(filepath.ToSlash(obj.RelPath), "/")
		if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel || strings.Contains(rel, "..") {
			continue
		}
		firstSeg, _, hasSlash := strings.Cut(rel, "/")
		if strings.EqualFold(firstSeg, localDeviceID) {
			remoteSizes[rel] = obj.Size
			continue
		}
		if !hasSlash || firstSeg == "" {
			// Skip root files and our own device directory during Pull
			continue
		}
		dstPath := filepath.Join(stagingDir, filepath.FromSlash(rel))
		prev, hasPrev := state.Files["pull:"+rel]
		if hasPrev && fileExists(dstPath) && sameRemoteRecord(prev, obj) {
			summary.Skipped++
			continue
		}
		data, derr := client.Download(ctx, rel)
		if derr != nil {
			return summary, fmt.Errorf("步骤 2/4 失败（拉取 %s 失败，已有本地文件完好）: %w", rel, derr)
		}
		if werr := rime.AtomicWriteFile(dstPath, data, 0o644); werr != nil {
			return summary, fmt.Errorf("步骤 2/4 失败（写入本地中转文件 %s 失败）: %w", rel, werr)
		}
		state.Files["pull:"+rel] = syncFileRecord{
			ETag:         obj.ETag,
			Size:         obj.Size,
			LastModified: obj.LastModified.Unix(),
		}
		summary.Pulled++
		if len(summary.pulledFiles) < HistoryFileLimit {
			summary.pulledFiles = append(summary.pulledFiles, rel)
		}
	}

	// Step 3: Local Squirrel --sync merge
	step("步骤 3/4：正在触发鼠须管本地合并（Squirrel --sync）…")
	if localSyncFn != nil {
		localRes := localSyncFn(ctx, stagingDir)
		summary.LocalSyncResult = localRes
		if localRes.Outcome == rime.SyncFailed {
			return summary, fmt.Errorf("步骤 3/4 失败（鼠须管本地同步出错）: %s", localRes.Detail)
		}
		if localRes.Outcome == rime.SyncCanceled {
			return summary, context.Canceled
		}
	}

	// Step 4: Push changed files from localDeviceID subdirectory
	step("步骤 4/4：正在推送本机变更文件到远端…")
	localDevDir := filepath.Join(stagingDir, localDeviceID)
	if info, serr := os.Stat(localDevDir); serr != nil && !os.IsNotExist(serr) {
		return summary, serr
	} else if serr == nil && info.IsDir() {
		walkErr := filepath.WalkDir(localDevDir, func(fullPath string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if !d.Type().IsRegular() || d.Name() == ".DS_Store" {
				return nil
			}
			relFromStaging, rerr := filepath.Rel(stagingDir, fullPath)
			if rerr != nil {
				return rerr
			}
			relSlash := filepath.ToSlash(relFromStaging)
			data, rerr := os.ReadFile(fullPath)
			if rerr != nil {
				return fmt.Errorf("读取待推送文件 %s 失败: %w", relSlash, rerr)
			}
			sum := sha256.Sum256(data)
			hashHex := hex.EncodeToString(sum[:])

			prev, hasPrev := state.Files["push:"+relSlash]
			remoteSize, exists := remoteSizes[relSlash]
			if exists && remoteSize == int64(len(data)) && hasPrev && prev.SHA256 == hashHex && prev.Size == int64(len(data)) {
				summary.Skipped++
				return nil
			}
			if uerr := client.Upload(ctx, relSlash, data); uerr != nil {
				return fmt.Errorf("上传 %s 失败: %w", relSlash, uerr)
			}
			state.Files["push:"+relSlash] = syncFileRecord{
				SHA256: hashHex,
				Size:   int64(len(data)),
			}
			summary.Pushed++
			if len(summary.pushedFiles) < HistoryFileLimit {
				summary.pushedFiles = append(summary.pushedFiles, relSlash)
			}
			return nil
		})
		if walkErr != nil {
			_ = saveSyncState(statePath, state)
			return summary, fmt.Errorf("步骤 4/4 失败（推送到远端失败，本地中转目录完好）: %w", walkErr)
		}
	}

	return summary, saveSyncState(statePath, state)
}

func sameRemoteRecord(prev syncFileRecord, obj RemoteObject) bool {
	if prev.Size != obj.Size {
		return false
	}
	if prev.ETag != "" && obj.ETag != "" {
		return prev.ETag == obj.ETag
	}
	if prev.LastModified > 0 && !obj.LastModified.IsZero() {
		return prev.LastModified == obj.LastModified.Unix()
	}
	return false
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

func loadSyncState(statePath string) syncStateStore {
	st := syncStateStore{Files: map[string]syncFileRecord{}}
	data, err := os.ReadFile(statePath)
	if err != nil {
		return st
	}
	_ = json.Unmarshal(data, &st)
	if st.Files == nil {
		st.Files = map[string]syncFileRecord{}
	}
	return st
}

func saveSyncState(statePath string, st syncStateStore) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return rime.AtomicWriteFile(statePath, data, 0o644)
}
