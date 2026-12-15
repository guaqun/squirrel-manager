package syncbackend

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"squirrel-manager/internal/rime"
)

// LaunchAgentLabel is the macOS launchd job label for background scheduled sync.
const LaunchAgentLabel = "com.guaqun.squirrelmanager.sync"

// ScheduleMode determines whether scheduled sync fires daily at HH:MM or every N hours.
type ScheduleMode string

const (
	ScheduleDaily    ScheduleMode = "daily"
	ScheduleInterval ScheduleMode = "interval"
)

// ScheduleConfig is persisted in APP_DIR/schedule.json.
type ScheduleConfig struct {
	Enabled       bool         `json:"enabled"`
	Mode          ScheduleMode `json:"mode"`
	Hour          int          `json:"hour"`           // 0..23
	Minute        int          `json:"minute"`         // 0..59
	IntervalHours int          `json:"interval_hours"` // 1, 2, 4, 6, 12
}

// DefaultScheduleConfig returns the default (disabled) schedule matching 21:30 daily.
func DefaultScheduleConfig() ScheduleConfig {
	return ScheduleConfig{
		Enabled:       false,
		Mode:          ScheduleDaily,
		Hour:          21,
		Minute:        30,
		IntervalHours: 4,
	}
}

// Normalize clamps fields to valid ranges.
func (c ScheduleConfig) Normalize() ScheduleConfig {
	if c.Mode != ScheduleDaily && c.Mode != ScheduleInterval {
		c.Mode = ScheduleDaily
	}
	if c.Hour < 0 || c.Hour > 23 {
		c.Hour = 21
	}
	if c.Minute < 0 || c.Minute > 59 {
		c.Minute = 30
	}
	if c.IntervalHours < 1 || c.IntervalHours > 24 {
		c.IntervalHours = 4
	}
	return c
}

// Describe returns a short human-readable summary of the schedule.
func (c ScheduleConfig) Describe() string {
	c = c.Normalize()
	if !c.Enabled {
		return "未开启"
	}
	if c.Mode == ScheduleInterval {
		return fmt.Sprintf("每 %d 小时自动同步", c.IntervalHours)
	}
	return fmt.Sprintf("每天 %02d:%02d 自动同步", c.Hour, c.Minute)
}

// AutoSyncStatus records the latest background --sync-now execution outcome.
type AutoSyncStatus struct {
	Outcome   rime.SyncOutcome `json:"outcome,omitempty"`
	LastRunAt time.Time        `json:"last_run_at,omitempty"`
	Success   bool             `json:"success"`
	Message   string           `json:"message,omitempty"`
}

func LoadScheduleConfig(appDir string) ScheduleConfig {
	cfg := DefaultScheduleConfig()
	if strings.TrimSpace(appDir) == "" {
		return cfg
	}
	data, err := os.ReadFile(filepath.Join(appDir, "schedule.json"))
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return DefaultScheduleConfig()
	}
	return cfg.Normalize()
}

func SaveScheduleConfig(appDir string, cfg ScheduleConfig) error {
	cfg = cfg.Normalize()
	if strings.TrimSpace(appDir) == "" {
		return nil
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(appDir, "schedule.json")
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func LoadAutoSyncStatus(appDir string) AutoSyncStatus {
	if strings.TrimSpace(appDir) == "" {
		return AutoSyncStatus{}
	}
	data, err := os.ReadFile(filepath.Join(appDir, "auto-sync-status.json"))
	if err != nil {
		return AutoSyncStatus{}
	}
	var st AutoSyncStatus
	_ = json.Unmarshal(data, &st)
	return st
}

func SaveAutoSyncStatus(appDir string, st AutoSyncStatus) error {
	if strings.TrimSpace(appDir) == "" {
		return nil
	}
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	dst := filepath.Join(appDir, "auto-sync-status.json")
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// LaunchAgentPlistPath returns ~/Library/LaunchAgents/com.guaqun.squirrelmanager.sync.plist.
func LaunchAgentPlistPath(homeDir string) string {
	return filepath.Join(homeDir, "Library", "LaunchAgents", LaunchAgentLabel+".plist")
}

// BuildLaunchAgentPlist renders a valid macOS launchd plist XML for zero-resident scheduled sync.
func BuildLaunchAgentPlist(execPath, appDir string, cfg ScheduleConfig) string {
	cfg = cfg.Normalize()
	logPath := filepath.Join(appDir, "auto-sync.log")

	var triggerBlock string
	if cfg.Mode == ScheduleInterval {
		triggerBlock = fmt.Sprintf("  <key>StartInterval</key>\n  <integer>%d</integer>\n", cfg.IntervalHours*3600)
	} else {
		triggerBlock = fmt.Sprintf(
			"  <key>StartCalendarInterval</key>\n  <dict>\n    <key>Hour</key>\n    <integer>%d</integer>\n    <key>Minute</key>\n    <integer>%d</integer>\n  </dict>\n",
			cfg.Hour, cfg.Minute,
		)
	}

	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>--sync-now</string>
  </array>
%s  <key>RunAtLoad</key>
  <false/>
  <key>StandardOutPath</key>
  <string>%s</string>
  <key>StandardErrorPath</key>
  <string>%s</string>
</dict>
</plist>
`, xmlEscape(LaunchAgentLabel), xmlEscape(execPath), triggerBlock, xmlEscape(logPath), xmlEscape(logPath))
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}
