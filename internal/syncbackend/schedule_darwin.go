//go:build darwin

package syncbackend

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"squirrel-manager/internal/rime"
)

// ApplyLaunchAgent installs/updates or removes the macOS LaunchAgent plist for scheduled sync.
// Because launchd triggers `鼠管家 --sync-now` on demand, the GUI app does not need to stay open.
func ApplyLaunchAgent(paths rime.Paths, cfg ScheduleConfig) error {
	cfg = cfg.Normalize()
	plistPath := LaunchAgentPlistPath(paths.HomeDir)
	domain := fmt.Sprintf("gui/%d", os.Getuid())

	if !cfg.Enabled {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, "/bin/launchctl", "bootout", domain, plistPath).Run()
		if err := os.Remove(plistPath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("移除定时任务配置文件失败: %w", err)
		}
		return SaveScheduleConfig(paths.AppDir, cfg)
	}

	execPath, err := os.Executable()
	if err != nil || strings.TrimSpace(execPath) == "" {
		return fmt.Errorf("无法定位当前应用可执行文件路径: %w", err)
	}
	if resolved, rerr := filepath.EvalSymlinks(execPath); rerr == nil && resolved != "" {
		execPath = resolved
	}

	if err := os.MkdirAll(filepath.Dir(plistPath), 0o755); err != nil {
		return fmt.Errorf("创建 LaunchAgents 目录失败: %w", err)
	}
	if err := os.MkdirAll(paths.AppDir, 0o755); err != nil {
		return fmt.Errorf("创建应用数据目录失败: %w", err)
	}

	plistContent := BuildLaunchAgentPlist(execPath, paths.AppDir, cfg)
	tmp := plistPath + ".tmp"
	if err := os.WriteFile(tmp, []byte(plistContent), 0o644); err != nil {
		return fmt.Errorf("写入定时任务配置失败: %w", err)
	}
	if err := os.Rename(tmp, plistPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("保存定时任务配置失败: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	// Unload any previous registration before bootstrapping the updated plist
	_ = exec.CommandContext(ctx, "/bin/launchctl", "bootout", domain, plistPath).Run()
	if out, berr := exec.CommandContext(ctx, "/bin/launchctl", "bootstrap", domain, plistPath).CombinedOutput(); berr != nil {
		return fmt.Errorf("注册 macOS 定时任务失败: %w (%s)", berr, strings.TrimSpace(string(out)))
	}

	return SaveScheduleConfig(paths.AppDir, cfg)
}
