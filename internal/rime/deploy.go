package rime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// DeployOutcome classifies the 3-state (+ canceled) result of Squirrel --reload verification (Section 2.4).
type DeployOutcome string

const (
	DeploySuccess  DeployOutcome = "success"
	DeployNoChange DeployOutcome = "no_change"
	DeployFailed   DeployOutcome = "failed"
	DeployCanceled DeployOutcome = "canceled"
)

// DeployResult holds the full outcome of a deploy + build verification run.
type DeployResult struct {
	Outcome DeployOutcome
	Message string
	Detail  string
	LogTail string
	Elapsed time.Duration
}

// DeployOptions allows tuning polling timeouts, pending hint, progress callback, and test reload hook.
type DeployOptions struct {
	PollInterval time.Duration
	PollTimeout  time.Duration
	// WasPending indicates whether there were pending config edits before triggering deploy.
	WasPending bool
	// OnProgress receives live phase updates ("已发送部署通知" / "鼠须管正在编译" / "验证编译产物") + elapsed duration.
	OnProgress func(stage string, elapsed time.Duration)
	// ReloadFunc overrides executing `Squirrel --reload` (used in unit tests).
	ReloadFunc func(ctx context.Context) error
}

type buildFileState struct {
	MtimeNano int64
	Size      int64
	SHA256    string // Empty for .bin files (mtime+size only to avoid hashing large binaries)
}

// Deploy runs `Squirrel --reload` and polls build/*.yaml + build/*.bin up to 30s to verify
// that Squirrel recompiled the configuration, while scanning newly appended Squirrel logs for ERRORs.
func Deploy(ctx context.Context, paths Paths, opts DeployOptions, onLine func(string)) DeployResult {
	start := time.Now()
	endActivity := BeginNoAppNapActivity("Squirrel Manager Deploy Verification")
	defer endActivity()

	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = 150 * time.Millisecond
	}
	pollTimeout := opts.PollTimeout
	if pollTimeout <= 0 {
		if opts.WasPending {
			pollTimeout = 30 * time.Second
		} else {
			pollTimeout = 5 * time.Second
		}
	}

	reportProgress := func(stage string) {
		if opts.OnProgress != nil {
			opts.OnProgress(stage, time.Since(start))
		}
	}

	logLine := func(s string) {
		if onLine != nil {
			onLine(s)
		}
	}

	buildDir := filepath.Join(paths.RimeDir, "build")
	userYAMLPath := filepath.Join(paths.RimeDir, "user.yaml")
	var copier FileCopier
	beforeBuild := snapshotBuildFiles(buildDir, &copier)
	beforeLastBuild := readUserLastBuildTime(userYAMLPath)
	beforeLogs := snapshotLogOffsets(paths.LogDir)

	curSrcAtStart := CurrentInputSourceID()
	sqRunning := IsSquirrelRunning()
	if opts.ReloadFunc == nil {
		logLine(fmt.Sprintf("部署前状态：当前输入源=%s · 鼠须管进程存活=%v · 待部署=%v", curSrcAtStart, sqRunning, opts.WasPending))
	}

	squirrelBin := filepath.Join(paths.SquirrelApp, "Contents", "MacOS", "Squirrel")
	if opts.ReloadFunc != nil {
		logLine("执行重新部署命令（测试钩子）")
		if err := opts.ReloadFunc(ctx); err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return DeployResult{
					Outcome: DeployCanceled,
					Message: "已取消重新部署",
					Elapsed: time.Since(start),
				}
			}
			tail, _, _ := ReadSquirrelLogTail(paths.LogDir, paths.HomeDir, 30)
			return DeployResult{
				Outcome: DeployFailed,
				Message: "重新部署命令执行失败",
				Detail:  err.Error(),
				LogTail: tail,
				Elapsed: time.Since(start),
			}
		}
	} else {
		// In test-directory mode (SQUIRREL_MANAGER_RIME_DIR), Squirrel.app still operates on ~/Library/Rime,
		// so polling the copy directory's build/ would always time out. Skip waiting immediately.
		if paths.IsCustomRimeDir() {
			return DeployResult{
				Outcome: DeployNoChange,
				Message: "测试目录模式：已跳过鼠须管部署验证",
				Detail:  "当前指向测试目录（" + ShortPath(paths.RimeDir, paths.HomeDir) + "），鼠须管进程实际读取 ~/Library/Rime，因此不在测试目录等待编译产物变化。",
				Elapsed: time.Since(start),
			}
		}
		if _, err := os.Stat(squirrelBin); err != nil {
			return DeployResult{
				Outcome: DeployFailed,
				Message: "未找到鼠须管可执行文件，无法执行重新部署",
				Detail:  "请先确认鼠须管已安装于 " + paths.SquirrelApp,
				Elapsed: time.Since(start),
			}
		}
		logLine(fmt.Sprintf("%q --reload", squirrelBin))
		cmd := exec.CommandContext(ctx, squirrelBin, "--reload")
		out, err := cmd.CombinedOutput()
		if len(out) > 0 {
			logLine(strings.TrimSpace(string(out)))
		}
		if err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return DeployResult{
					Outcome: DeployCanceled,
					Message: "已取消重新部署",
					Elapsed: time.Since(start),
				}
			}
			tail, _, _ := ReadSquirrelLogTail(paths.LogDir, paths.HomeDir, 30)
			return DeployResult{
				Outcome: DeployFailed,
				Message: "执行 Squirrel --reload 失败",
				Detail:  err.Error(),
				LogTail: tail,
				Elapsed: time.Since(start),
			}
		}
		// Also broadcast SquirrelReloadNotification directly with deliverImmediately=true
		// from our live app process so background/suspended Squirrel receives it immediately.
		postImmediateSquirrelReloadNotification()
	}

	notifySentAt := time.Now()
	logLine("已发送重新部署通知（含 CFNotificationCenter deliverImmediately=true），正在验证 build/ 编译产物与鼠须管日志…")
	reportProgress("已发送部署通知")

	isOnSquirrel := curSrcAtStart == "" || strings.Contains(strings.ToLower(curSrcAtStart), "squirrel")
	deadline := time.Now().Add(pollTimeout)
	// When user is on a non-Squirrel input source (e.g. ABC) and Squirrel never starts compiling
	// (no log growth within 5s), surface the 1-click "切到鼠须管并部署" guidance within 5s instead of waiting 30s.
	inactiveWakeDeadline := notifySentAt.Add(5 * time.Second)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	sawLogGrowth := false
	for {
		// 1. Check newly appended Squirrel logs for ERRORs first so broken configs never falsely report success.
		if errLines := scanNewLogErrors(paths.LogDir, paths.HomeDir, beforeLogs); len(errLines) > 0 {
			tail := strings.Join(errLines, "\n")
			return DeployResult{
				Outcome: DeployFailed,
				Message: "重新部署期间鼠须管报告配置错误",
				Detail:  errLines[0],
				LogTail: tail,
				Elapsed: time.Since(start),
			}
		}

		// Detect if Squirrel INFO log has grown (means Squirrel received notification and is actively compiling)
		if !sawLogGrowth && logsGrew(paths.LogDir, beforeLogs) {
			sawLogGrowth = true
			logLine(fmt.Sprintf("鼠须管已收到通知并开始编译（通知→日志增长 +%.2fs）", time.Since(notifySentAt).Seconds()))
		}
		if sawLogGrowth {
			reportProgress("鼠须管正在编译")
		} else if time.Since(notifySentAt) > 1500*time.Millisecond {
			reportProgress("等待验证编译产物")
		} else {
			reportProgress("已发送部署通知")
		}

		// 2. Check build/*.yaml + build/*.bin changes, or user.yaml var/last_build_time advancing
		afterBuild := snapshotBuildFiles(buildDir, &copier)
		afterLastBuild := readUserLastBuildTime(userYAMLPath)
		lastBuildAdvanced := afterLastBuild > 0 && afterLastBuild != beforeLastBuild
		if buildSnapshotChanged(beforeBuild, afterBuild) || lastBuildAdvanced {
			if errLines := scanNewLogErrors(paths.LogDir, paths.HomeDir, beforeLogs); len(errLines) > 0 {
				return DeployResult{
					Outcome: DeployFailed,
					Message: "重新部署期间鼠须管报告配置错误",
					Detail:  errLines[0],
					LogTail: strings.Join(errLines, "\n"),
					Elapsed: time.Since(start),
				}
			}
			notifyDelta := time.Since(notifySentAt).Seconds()
			totalElapsed := time.Since(start)
			logLine(fmt.Sprintf("检测到 build/ 产物变化（通知→产物变化 +%.2fs，总耗时 %.2fs）", notifyDelta, totalElapsed.Seconds()))
			msg := "重新部署成功，配置已编译生效"
			detail := fmt.Sprintf("检测到 build/ 编译产物已更新（通知→产物 +%.2f 秒，总耗时 %.1f 秒）", notifyDelta, totalElapsed.Seconds())
			if !buildSnapshotChanged(beforeBuild, afterBuild) && lastBuildAdvanced {
				msg = "已确认部署状态"
				detail = fmt.Sprintf("鼠须管已完成增量检查并更新 last_build_time（通知→完成 +%.2f 秒，总耗时 %.1f 秒）", notifyDelta, totalElapsed.Seconds())
			}
			return DeployResult{
				Outcome: DeploySuccess,
				Message: msg,
				Detail:  detail,
				Elapsed: totalElapsed,
			}
		}

		now := time.Now()
		fastNoWake := opts.ReloadFunc == nil && !isOnSquirrel && !sawLogGrowth && now.After(inactiveWakeDeadline)
		if now.After(deadline) || fastNoWake {
			tail, _, _ := ReadSquirrelLogTail(paths.LogDir, paths.HomeDir, 30)
			curSrc := CurrentInputSourceID()
			if curSrc == "" {
				curSrc = curSrcAtStart
			}
			detail := "鼠须管进程可能未激活，分布式通知未触发编译。可点击右侧「切到鼠须管并部署」，或点顶部菜单栏鼠须管图标的「重新部署」。"
			if curSrc != "" && !strings.Contains(strings.ToLower(curSrc), "squirrel") {
				detail = fmt.Sprintf("当前系统输入源为 %s（非鼠须管），鼠须管未在 5 秒内响应。可点击右侧「切到鼠须管并部署」一键唤醒并完成部署。", curSrc)
			}
			if !opts.WasPending {
				detail = "当前本无待部署的配置改动，鼠须管增量检查未重写 build/ 产物（若刚在外部改过文件，请先切到鼠须管打几个字再重试）。"
			}
			return DeployResult{
				Outcome: DeployNoChange,
				Message: "未检测到编译产物变化",
				Detail:  detail,
				LogTail: tail,
				Elapsed: time.Since(start),
			}
		}
		select {
		case <-ctx.Done():
			return DeployResult{
				Outcome: DeployCanceled,
				Message: "已取消部署验证",
				Detail:  "取消仅停止等待验证，不影响已有配置。",
				Elapsed: time.Since(start),
			}
		case <-ticker.C:
		}
	}
}

func snapshotBuildFiles(buildDir string, copier *FileCopier) map[string]buildFileState {
	out := map[string]buildFileState{}
	entries, err := os.ReadDir(buildDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		isYAML := strings.HasSuffix(lower, ".yaml")
		isBin := strings.HasSuffix(lower, ".bin")
		if !isYAML && !isBin {
			continue
		}
		full := filepath.Join(buildDir, e.Name())
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		st := buildFileState{
			MtimeNano: info.ModTime().UnixNano(),
			Size:      info.Size(),
		}
		// Only hash .yaml files; .bin dictionary binaries can be tens of MBs.
		if isYAML {
			_, st.SHA256, _ = copier.Digest(full)
		}
		out[e.Name()] = st
	}
	return out
}

func buildSnapshotChanged(before, after map[string]buildFileState) bool {
	if len(after) == 0 {
		return false
	}
	for name, a := range after {
		b, existed := before[name]
		if !existed {
			return true
		}
		if a.MtimeNano != b.MtimeNano || a.Size != b.Size || a.SHA256 != b.SHA256 {
			return true
		}
	}
	return false
}

func snapshotLogOffsets(logDir string) map[string]int64 {
	out := map[string]int64{}
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !isSquirrelLogFile(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil {
			out[e.Name()] = info.Size()
		}
	}
	return out
}

var glogErrorLineRe = regexp.MustCompile(`^E\d{4}\s`)

// scanNewLogErrors reads ONLY bytes appended after beforeOffsets across Squirrel logs
// and returns any newly emitted ERROR lines (with homeDir redacted to ~).
func scanNewLogErrors(logDir, homeDir string, beforeOffsets map[string]int64) []string {
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return nil
	}
	var found []string
	for _, e := range entries {
		if e.IsDir() || !isSquirrelLogFile(e.Name()) {
			continue
		}
		full := filepath.Join(logDir, e.Name())
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		prevSize := beforeOffsets[e.Name()]
		if info.Size() <= prevSize {
			continue
		}
		// Read only the newly appended slice (cap at 256KB for safety)
		f, err := os.Open(full)
		if err != nil {
			continue
		}
		offset := prevSize
		if info.Size()-offset > 256*1024 {
			offset = info.Size() - 256*1024
		}
		_, _ = f.Seek(offset, io.SeekStart)
		delta, _ := io.ReadAll(f)
		_ = f.Close()

		isErrFile := strings.Contains(strings.ToUpper(e.Name()), "ERROR")
		for _, rawLine := range strings.Split(string(delta), "\n") {
			line := strings.TrimSpace(rawLine)
			if line == "" {
				continue
			}
			if isErrFile || glogErrorLineRe.MatchString(line) || strings.Contains(line, "ERROR") {
				if homeDir != "" {
					line = strings.ReplaceAll(line, homeDir, "~")
				}
				found = append(found, fmt.Sprintf("[%s] %s", e.Name(), line))
			}
		}
	}
	return found
}

func logsGrew(logDir string, beforeOffsets map[string]int64) bool {
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.IsDir() || !isSquirrelLogFile(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil && info.Size() > beforeOffsets[e.Name()] {
			return true
		}
	}
	return false
}

func readUserLastBuildTime(userYAMLPath string) int64 {
	data, err := os.ReadFile(userYAMLPath)
	if err != nil {
		return 0
	}
	var raw struct {
		Var struct {
			LastBuildTime int64 `yaml:"last_build_time"`
		} `yaml:"var"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return 0
	}
	return raw.Var.LastBuildTime
}

func isSquirrelLogFile(name string) bool {
	return strings.HasPrefix(name, "rime.Squirrel.") || strings.Contains(strings.ToLower(name), "squirrel")
}

// ReadSquirrelLogTail reads the last maxLines lines from the newest Squirrel log file in logDir,
// redacting homeDir to ~.
func ReadSquirrelLogTail(logDir, homeDir string, maxLines int) (content string, filePath string, err error) {
	if maxLines <= 0 {
		maxLines = 80
	}
	entries, err := os.ReadDir(logDir)
	if err != nil {
		return "", "", err
	}
	var chosen string
	var newest time.Time
	for _, e := range entries {
		if e.IsDir() || !isSquirrelLogFile(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil && (chosen == "" || info.ModTime().After(newest)) {
			chosen = filepath.Join(logDir, e.Name())
			newest = info.ModTime()
		}
	}
	if chosen == "" {
		return "", "", os.ErrNotExist
	}
	file, err := os.Open(chosen)
	if err != nil {
		return "", chosen, err
	}
	defer file.Close()
	end, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return "", chosen, err
	}
	// Scan backwards, skipping trailing LF characters as before. Keep no
	// reference to the rest of a long-running Squirrel process's log.
	var buf [8192]byte
	var chunks []string
	started := false
	for end > 0 {
		n := min(end, int64(len(buf)))
		end -= n
		if _, err := file.ReadAt(buf[:n], end); err != nil {
			return "", chosen, err
		}
		part := buf[:n]
		if !started {
			for len(part) > 0 && part[len(part)-1] == '\n' {
				part = part[:len(part)-1]
			}
			if len(part) == 0 {
				continue
			}
			started = true
		}
		for i := len(part) - 1; i >= 0; i-- {
			if part[i] == '\n' {
				maxLines--
				if maxLines == 0 {
					part = part[i+1:]
					end = 0
					break
				}
			}
		}
		chunks = append(chunks, string(part))
	}
	slices.Reverse(chunks)
	text := strings.Join(chunks, "")
	if homeDir != "" {
		text = strings.ReplaceAll(text, homeDir, "~")
	}
	return text, chosen, nil
}
