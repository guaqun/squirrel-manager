package rime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// SyncOutcome classifies the 3-state (+ canceled) result of Squirrel --sync verification.
type SyncOutcome string

const (
	SyncSuccess  SyncOutcome = "success"
	SyncNoChange SyncOutcome = "no_change"
	SyncFailed   SyncOutcome = "failed"
	SyncCanceled SyncOutcome = "canceled"
)

// SyncResult holds the outcome of a manual Rime sync run.
type SyncResult struct {
	ChangedFiles []string
	Outcome      SyncOutcome
	Message      string
	Detail       string
	LogTail      string
	Elapsed      time.Duration
}

// SyncOptions allows tuning poll timings and injecting a test sync hook.
type SyncOptions struct {
	SyncDir        string
	InstallationID string
	PollInterval   time.Duration
	PollTimeout    time.Duration
	SyncFunc       func(ctx context.Context) error
}

func ValidInstallationID(id string) bool {
	return isSafeBasename(id) && !strings.ContainsAny(id, " \t\r\n")
}

// SaveSyncSettings updates ONLY top-level `sync_dir` and `installation_id` in installation.yaml
// using yaml.Node so all other keys (distribution_*, install_time, rime_version, comments, order) are preserved.
func SaveSyncSettings(installationYAMLPath string, expected *FileFingerprint, syncDir, installationID string) (FileFingerprint, error) {
	syncDir = strings.TrimSpace(syncDir)
	installationID = strings.TrimSpace(installationID)
	if syncDir == "" {
		return FileFingerprint{}, errors.New("同步目录（sync_dir）不能为空")
	}
	if !filepath.IsAbs(syncDir) {
		return FileFingerprint{}, errors.New("同步目录必须是绝对路径")
	}
	if installationID == "" {
		return FileFingerprint{}, errors.New("设备标识（installation_id）不能为空")
	}
	if !ValidInstallationID(installationID) {
		return FileFingerprint{}, errors.New("设备标识不能包含斜杠、空格或 ..")
	}

	if expected != nil {
		cur, err := ReadFingerprint(installationYAMLPath)
		if err != nil {
			return FileFingerprint{}, err
		}
		if !cur.Equals(*expected) {
			return cur, ErrExternalModified
		}
	}

	target, err := ResolveWriteTarget(installationYAMLPath)
	if err != nil {
		return FileFingerprint{}, err
	}

	var doc yaml.Node
	raw, rerr := os.ReadFile(target)
	if rerr != nil {
		if !os.IsNotExist(rerr) {
			return FileFingerprint{}, rerr
		}
		doc = yaml.Node{
			Kind:    yaml.DocumentNode,
			Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}},
		}
	} else if len(bytes.TrimSpace(raw)) == 0 {
		doc = yaml.Node{
			Kind:    yaml.DocumentNode,
			Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}},
		}
	} else {
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		if err := dec.Decode(&doc); err != nil {
			if errors.Is(err, io.EOF) {
				doc = yaml.Node{
					Kind:    yaml.DocumentNode,
					Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}},
				}
			} else {
				return FileFingerprint{}, fmt.Errorf("解析 installation.yaml 失败: %w", err)
			}
		}
	}

	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		doc = yaml.Node{
			Kind:    yaml.DocumentNode,
			Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}},
		}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return FileFingerprint{}, errors.New("installation.yaml 顶层必须是键值对映射")
	}

	syncNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: syncDir}
	idNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: installationID}
	setMappingKey(root, "sync_dir", syncNode)
	setMappingKey(root, "installation_id", idNode)

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		_ = enc.Close()
		return FileFingerprint{}, err
	}
	if err := enc.Close(); err != nil {
		return FileFingerprint{}, err
	}

	outBytes := buf.Bytes()
	var check yaml.Node
	if err := yaml.Unmarshal(outBytes, &check); err != nil {
		return FileFingerprint{}, fmt.Errorf("生成的 installation.yaml 校验失败: %w", err)
	}

	if err := AtomicWriteFileChecked(installationYAMLPath, outBytes, 0o644, expected); err != nil {
		return FileFingerprint{}, err
	}
	return ReadFingerprint(installationYAMLPath)
}

type syncFileState struct {
	MtimeNano int64
	Size      int64
}

// RunSync triggers `Squirrel --sync` + immediate SquirrelSyncNotification and verifies
// that <sync_dir>/<installation_id>/ updates within PollTimeout (default 30s).
func RunSync(ctx context.Context, paths Paths, opts SyncOptions, onLine func(string)) SyncResult {
	start := time.Now()
	if strings.TrimSpace(opts.SyncDir) == "" || !ValidInstallationID(opts.InstallationID) {
		return SyncResult{
			Outcome: SyncFailed,
			Message: "尚未配置同步目录或设备标识",
			Detail:  "请先在下方设置 sync_dir 与 installation_id 并保存。",
			Elapsed: time.Since(start),
		}
	}

	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = 400 * time.Millisecond
	}
	pollTimeout := opts.PollTimeout
	if pollTimeout <= 0 {
		pollTimeout = 30 * time.Second
	}

	logLine := func(s string) {
		if onLine != nil {
			onLine(s)
		}
	}

	targetDir := filepath.Join(opts.SyncDir, opts.InstallationID)
	beforeSync := snapshotDirFiles(targetDir)
	beforeLogs := snapshotLogOffsets(paths.LogDir)

	squirrelBin := filepath.Join(paths.SquirrelApp, "Contents", "MacOS", "Squirrel")
	if opts.SyncFunc != nil {
		logLine("执行同步命令（测试钩子）")
		if err := opts.SyncFunc(ctx); err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return SyncResult{Outcome: SyncCanceled, Message: "已取消同步", Elapsed: time.Since(start)}
			}
			tail, _, _ := ReadSquirrelLogTail(paths.LogDir, paths.HomeDir, 30)
			return SyncResult{
				Outcome: SyncFailed,
				Message: "执行同步命令失败",
				Detail:  err.Error(),
				LogTail: tail,
				Elapsed: time.Since(start),
			}
		}
	} else {
		// In test-directory mode (SQUIRREL_MANAGER_RIME_DIR), Squirrel --sync reads ~/Library/Rime/installation.yaml,
		// not the copy directory. Return immediately with a clear explanation instead of hanging 30s.
		if paths.IsCustomRimeDir() {
			return SyncResult{
				Outcome: SyncNoChange,
				Message: "测试目录模式：已跳过鼠须管同步验证",
				Detail:  "当前指向测试目录（" + ShortPath(paths.RimeDir, paths.HomeDir) + "），鼠须管进程实际读取 ~/Library/Rime/installation.yaml，因此不在测试目录等待同步产物。",
				Elapsed: time.Since(start),
			}
		}
		if _, err := os.Stat(squirrelBin); err != nil {
			return SyncResult{
				Outcome: SyncFailed,
				Message: "未找到鼠须管可执行文件，无法执行同步",
				Detail:  "请先确认鼠须管已安装于 " + paths.SquirrelApp,
				Elapsed: time.Since(start),
			}
		}
		logLine(fmt.Sprintf("%q --sync", squirrelBin))
		cmd := exec.CommandContext(ctx, squirrelBin, "--sync")
		out, err := cmd.CombinedOutput()
		if len(out) > 0 {
			logLine(strings.TrimSpace(string(out)))
		}
		if err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return SyncResult{Outcome: SyncCanceled, Message: "已取消同步", Elapsed: time.Since(start)}
			}
			tail, _, _ := ReadSquirrelLogTail(paths.LogDir, paths.HomeDir, 30)
			return SyncResult{
				Outcome: SyncFailed,
				Message: "执行 Squirrel --sync 失败",
				Detail:  err.Error(),
				LogTail: tail,
				Elapsed: time.Since(start),
			}
		}
		postImmediateSquirrelSyncNotification()
	}

	logLine("已发送同步通知，正在验证同步目录 " + ShortPath(opts.SyncDir, paths.HomeDir) + " 更新…")

	deadline := time.Now().Add(pollTimeout)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		if errLines := scanNewLogErrors(paths.LogDir, paths.HomeDir, beforeLogs); len(errLines) > 0 {
			return SyncResult{
				Outcome: SyncFailed,
				Message: "同步期间鼠须管报告错误",
				Detail:  errLines[0],
				LogTail: strings.Join(errLines, "\n"),
				Elapsed: time.Since(start),
			}
		}

		afterSync := snapshotDirFiles(targetDir)
		if files := changedSyncFiles(beforeSync, afterSync); len(files) > 0 {
			return SyncResult{
				ChangedFiles: files,
				Outcome:      SyncSuccess,
				Message:      "词库同步成功",
				Detail:       fmt.Sprintf("已同步至 %s（耗时 %.1f 秒）", ShortPath(opts.SyncDir, paths.HomeDir), time.Since(start).Seconds()),
				Elapsed:      time.Since(start),
			}
		}

		if time.Now().After(deadline) {
			tail, _, _ := ReadSquirrelLogTail(paths.LogDir, paths.HomeDir, 30)
			return SyncResult{
				Outcome: SyncNoChange,
				Message: "未检测到同步目录变化",
				Detail:  "鼠须管进程可能未处于运行状态，或同步目录内容无变化。请先切换到鼠须管打几个字再重试，或点菜单栏鼠须管图标的「同步用户资料」。",
				LogTail: tail,
				Elapsed: time.Since(start),
			}
		}

		select {
		case <-ctx.Done():
			return SyncResult{
				Outcome: SyncCanceled,
				Message: "已取消同步验证",
				Elapsed: time.Since(start),
			}
		case <-ticker.C:
		}
	}
}

func snapshotDirFiles(dir string) map[string]syncFileState {
	out := map[string]syncFileState{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == ".DS_Store" {
			continue
		}
		if info, err := e.Info(); err == nil {
			out[e.Name()] = syncFileState{
				MtimeNano: info.ModTime().UnixNano(),
				Size:      info.Size(),
			}
		}
	}
	return out
}

func changedSyncFiles(before, after map[string]syncFileState) []string {
	var names []string
	for name, a := range after {
		if b, existed := before[name]; !existed || a != b {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// SyncDeviceBackup describes another device's subdirectory found inside sync_dir,
// containing one-way backed-up personal config files (*.custom.yaml, custom_phrase*.txt).
type SyncDeviceBackup struct {
	DeviceID    string
	DirPath     string
	ConfigFiles []string
	LastMod     time.Time
}

// ListOtherSyncDevices scans syncDir for subdirectories belonging to other devices
// that contain personal patch or custom phrase files eligible for migration restore.
func ListOtherSyncDevices(syncDir, currentDeviceID string) []SyncDeviceBackup {
	if strings.TrimSpace(syncDir) == "" {
		return nil
	}
	entries, err := os.ReadDir(syncDir)
	if err != nil {
		return nil
	}
	var out []SyncDeviceBackup
	for _, e := range entries {
		if !e.IsDir() || e.Name() == currentDeviceID || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		devPath := filepath.Join(syncDir, e.Name())
		subEntries, rerr := os.ReadDir(devPath)
		if rerr != nil {
			continue
		}
		var cfgFiles []string
		var latest time.Time
		for _, se := range subEntries {
			if se.IsDir() {
				continue
			}
			lower := strings.ToLower(se.Name())
			if strings.HasSuffix(lower, ".custom.yaml") ||
				(strings.HasPrefix(lower, "custom_phrase") && strings.HasSuffix(lower, ".txt")) {
				cfgFiles = append(cfgFiles, se.Name())
				if info, ierr := se.Info(); ierr == nil && info.ModTime().After(latest) {
					latest = info.ModTime()
				}
			}
		}
		if len(cfgFiles) > 0 {
			out = append(out, SyncDeviceBackup{
				DeviceID:    e.Name(),
				DirPath:     devPath,
				ConfigFiles: cfgFiles,
				LastMod:     latest,
			})
		}
	}
	return out
}

// RestoreConfigsFromSyncDevice copies *.custom.yaml and custom_phrase*.txt from a sync device backup
// into paths.RimeDir atomically. Caller must take an automatic snapshot before calling.
func RestoreConfigsFromSyncDevice(paths Paths, dev SyncDeviceBackup) (int, error) {
	if err := os.MkdirAll(paths.RimeDir, 0o755); err != nil {
		return 0, err
	}
	copied := 0
	for _, name := range dev.ConfigFiles {
		if !isSafeBasename(name) {
			continue
		}
		src := filepath.Join(dev.DirPath, name)
		data, err := os.ReadFile(src)
		if err != nil {
			return copied, fmt.Errorf("读取同步备份文件 %s 失败: %w", name, err)
		}
		dst := filepath.Join(paths.RimeDir, name)
		if err := AtomicWriteFile(dst, data, 0o644); err != nil {
			return copied, fmt.Errorf("恢复文件 %s 失败: %w", name, err)
		}
		copied++
	}
	return copied, nil
}
