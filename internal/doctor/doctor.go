package doctor

import (
	"fmt"
	"strings"

	"squirrel-manager/internal/rime"
)

// Level indicates the severity of a doctor health check item.
type Level string

const (
	LevelOK    Level = "ok"
	LevelWarn  Level = "warn"
	LevelError Level = "error"
)

// CheckItem is a single card item in the Overview / Doctor page.
type CheckItem struct {
	ID          string
	Title       string
	Level       Level
	Summary     string
	Detail      string
	ActionLabel string // Optional action button label
	ActionID    string // Action identifier handled by UI
}

// OnboardingStep represents one step of the 4-step first-run checklist.
type OnboardingStep struct {
	Number      int
	Title       string
	Description string
	Done        bool
}

// Report is the aggregated health check output derived from an EnvironmentSnapshot.
type Report struct {
	Items          []CheckItem
	OKCount        int
	WarnCount      int
	ErrorCount     int
	ShowOnboarding bool
	Onboarding     []OnboardingStep
	GitNotice      string
}

// Evaluate builds a read-only doctor report from a detected EnvironmentSnapshot.
func Evaluate(snap rime.EnvironmentSnapshot) Report {
	var rep Report

	add := func(item CheckItem) {
		rep.Items = append(rep.Items, item)
		switch item.Level {
		case LevelOK:
			rep.OKCount++
		case LevelWarn:
			rep.WarnCount++
		case LevelError:
			rep.ErrorCount++
		}
	}

	// Git notice when RIME_DIR is confirmed to be a rime-ice git checkout
	if snap.RimeIce.GitInstalled {
		rep.GitNotice = "检测到 git 方式安装，更新将走安全复制，不影响仓库。"
	}

	// First-run 4-step onboarding checklist (shown if Squirrel, Input Source, or rime-ice is missing)
	step1 := snap.Squirrel.Installed
	step2 := snap.InputSource.Enabled
	step3 := snap.RimeIce.Installed
	step4 := step1 && step2 && step3 && snap.Deploy.State == rime.DeployStateDeployed

	rep.ShowOnboarding = !step1 || !step2 || !step3
	rep.Onboarding = []OnboardingStep{
		{
			Number:      1,
			Title:       "安装鼠须管",
			Description: "安装 macOS 鼠须管（Squirrel）输入法本体",
			Done:        step1,
		},
		{
			Number:      2,
			Title:       "添加系统输入源",
			Description: "在系统设置 → 键盘 → 文本输入中添加「鼠鬚管」",
			Done:        step2,
		},
		{
			Number:      3,
			Title:       "安装雾凇拼音",
			Description: "安装雾凇拼音输入方案与词库（拼音规则与字词数据）",
			Done:        step3,
		},
		{
			Number:      4,
			Title:       "重新部署并验证打字",
			Description: "部署（将配置编译生效）后切换到鼠须管打字测试",
			Done:        step4,
		},
	}

	// 1. Squirrel.app installation & version
	add(evalSquirrel(snap))

	// 2. macOS Input Source
	add(evalInputSource(snap))

	// 3. RIME_DIR, rime-ice & active schema
	add(evalRimeAndIce(snap))

	// 4. *.custom.yaml syntax & structure check
	add(evalCustomYAMLs(snap))

	// 5. Build / Deploy freshness
	add(evalDeploy(snap))

	// 6. Sync configuration
	add(evalSync(snap))

	// 7. Custom phrases & userdb summary
	add(evalPhrasesAndUserDB(snap))

	// 8. trash/ residue check
	add(evalTrash(snap))

	return rep
}

func evalSquirrel(snap rime.EnvironmentSnapshot) CheckItem {
	if !snap.Squirrel.Installed {
		return CheckItem{
			ID:          "squirrel",
			Title:       "鼠须管本体",
			Level:       LevelError,
			Summary:     "未检测到鼠须管（Squirrel.app），请先安装输入法本体。",
			Detail:      "检查路径：" + snap.Paths.SquirrelApp,
			ActionLabel: "安装鼠须管",
			ActionID:    "install_squirrel",
		}
	}

	ver := snap.Squirrel.Version
	if ver == "" {
		ver = "未知版本"
	} else {
		ver = "v" + ver
	}

	var updateSuffix string
	level := LevelOK
	actionLabel := ""
	actionID := ""
	switch snap.Squirrel.UpdateStatus {
	case rime.UpdateAvailable:
		level = LevelWarn
		updateSuffix = fmt.Sprintf("（有新版 v%s 可更新）", snap.Squirrel.LatestVersion)
		actionLabel = "升级鼠须管"
		actionID = "update_squirrel"
	case rime.UpdateUpToDate:
		updateSuffix = "（已是最新）"
	case rime.UpdateNotBrew:
		updateSuffix = "（非 Homebrew 安装，请前往官网检查/下载新版）"
		actionLabel = "官方下载页"
		actionID = "open_squirrel_releases"
	case rime.UpdateCheckError:
		updateSuffix = "（未能检查新版）"
		if snap.Squirrel.BrewPath != "" {
			actionLabel = "重试检查新版"
			actionID = "check_squirrel_update"
		}
	default: // UpdateUnchecked
		if snap.Squirrel.BrewPath != "" {
			actionLabel = "检查新版"
			actionID = "check_squirrel_update"
		}
	}

	detail := "路径：" + snap.Paths.SquirrelApp
	if snap.Squirrel.BrewPath != "" {
		detail += " · 已检测到 Homebrew"
	}
	return CheckItem{
		ID:          "squirrel",
		Title:       "鼠须管本体",
		Level:       level,
		Summary:     fmt.Sprintf("已安装鼠须管 %s%s。", ver, updateSuffix),
		Detail:      detail,
		ActionLabel: actionLabel,
		ActionID:    actionID,
	}
}

func evalInputSource(snap rime.EnvironmentSnapshot) CheckItem {
	if !snap.InputSource.Checked {
		return CheckItem{
			ID:      "input_source",
			Title:   "系统输入源",
			Level:   LevelWarn,
			Summary: "未能读取系统输入源列表，请手动确认已在系统设置中添加「鼠鬚管」。",
			Detail:  snap.InputSource.Error,
		}
	}
	if !snap.InputSource.Enabled {
		if snap.InputSource.WeakHistory {
			return CheckItem{
				ID:      "input_source",
				Title:   "系统输入源",
				Level:   LevelWarn,
				Summary: "曾使用过鼠须管，但未确认当前已启用（如已能正常切换打字可忽略）。",
				Detail:  "命中历史记录：" + strings.Join(snap.InputSource.MatchedIDs, ", "),
			}
		}
		return CheckItem{
			ID:          "input_source",
			Title:       "系统输入源",
			Level:       LevelWarn,
			Summary:     "系统尚未启用鼠须管输入源。请前往「系统设置 → 键盘 → 文本输入 → 编辑 → + → 简体中文 → 鼠鬚管」（新装后可能需要注销重登）。",
			Detail:      "配置文件：" + rime.ShortPath(snap.Paths.HIToolboxPlist, snap.Paths.HomeDir),
			ActionLabel: "打开键盘设置",
			ActionID:    "open_keyboard_settings",
		}
	}
	detail := ""
	if len(snap.InputSource.MatchedIDs) > 0 {
		detail = "已启用条目：" + strings.Join(snap.InputSource.MatchedIDs, ", ")
	}
	return CheckItem{
		ID:      "input_source",
		Title:   "系统输入源",
		Level:   LevelOK,
		Summary: "已在 macOS 系统输入源中启用鼠须管。",
		Detail:  detail,
	}
}

func evalRimeAndIce(snap rime.EnvironmentSnapshot) CheckItem {
	shortDir := rime.ShortPath(snap.Paths.RimeDir, snap.Paths.HomeDir)
	if !snap.RimeDirExists {
		return CheckItem{
			ID:          "rime_dir",
			Title:       "配置目录与雾凇拼音",
			Level:       LevelError,
			Summary:     "未找到 Rime 配置目录，尚未安装输入方案（如雾凇拼音）。",
			Detail:      "预期路径：" + shortDir,
			ActionLabel: "前往安装雾凇",
			ActionID:    "install_rime_ice",
		}
	}

	schemaDesc := "未检测到当前方案"
	if snap.CurrentSchemaName != "" {
		if snap.CurrentSchemaName != snap.CurrentSchemaID && snap.CurrentSchemaID != "" {
			schemaDesc = fmt.Sprintf("当前方案：%s（%s）", snap.CurrentSchemaName, snap.CurrentSchemaID)
		} else {
			schemaDesc = "当前方案：" + snap.CurrentSchemaName
		}
	}

	if !snap.RimeIce.Installed {
		return CheckItem{
			ID:          "rime_dir",
			Title:       "配置目录与雾凇拼音",
			Level:       LevelWarn,
			Summary:     fmt.Sprintf("配置目录已存在，但未检测到雾凇拼音词库。%s。", schemaDesc),
			Detail:      fmt.Sprintf("目录：%s · 已扫描到 %d 个方案", shortDir, len(snap.Schemas)),
			ActionLabel: "前往安装雾凇",
			ActionID:    "install_rime_ice",
		}
	}

	return CheckItem{
		ID:      "rime_dir",
		Title:   "配置目录与雾凇拼音",
		Level:   LevelOK,
		Summary: fmt.Sprintf("雾凇拼音已就绪（%s），%s。", snap.RimeIce.DisplayVersion(), schemaDesc),
		Detail:  fmt.Sprintf("目录：%s · 共 %d 个已安装方案", shortDir, len(snap.Schemas)),
	}
}

func evalCustomYAMLs(snap rime.EnvironmentSnapshot) CheckItem {
	if !snap.RimeDirExists {
		return CheckItem{
			ID:      "custom_yaml",
			Title:   "个人补丁语法",
			Level:   LevelWarn,
			Summary: "配置目录不存在，跳过补丁文件检查。",
		}
	}
	if len(snap.CustomYAMLs) == 0 {
		return CheckItem{
			ID:      "custom_yaml",
			Title:   "个人补丁语法",
			Level:   LevelOK,
			Summary: "暂无个人补丁文件（*.custom.yaml），使用上游默认配置。",
		}
	}

	var broken []string
	for _, f := range snap.CustomYAMLs {
		if !f.Valid {
			if f.ErrorLine > 0 {
				broken = append(broken, fmt.Sprintf("%s 第 %d 行", f.FileName, f.ErrorLine))
			} else {
				broken = append(broken, f.FileName)
			}
		}
	}

	if len(broken) > 0 {
		var details []string
		for _, f := range snap.CustomYAMLs {
			if !f.Valid {
				details = append(details, fmt.Sprintf("%s: %s", f.FileName, f.ErrorMsg))
			}
		}
		return CheckItem{
			ID:      "custom_yaml",
			Title:   "个人补丁语法",
			Level:   LevelError,
			Summary: fmt.Sprintf("发现 %d 个补丁文件存在 YAML 语法或结构错误（%s），可能导致重新部署失败。", len(broken), strings.Join(broken, "、")),
			Detail:  strings.Join(details, "\n"),
		}
	}

	return CheckItem{
		ID:      "custom_yaml",
		Title:   "个人补丁语法",
		Level:   LevelOK,
		Summary: fmt.Sprintf("全部 %d 个个人补丁文件（*.custom.yaml）语法与结构正常。", len(snap.CustomYAMLs)),
	}
}

func evalDeploy(snap rime.EnvironmentSnapshot) CheckItem {
	if !snap.RimeDirExists {
		return CheckItem{
			ID:      "deploy",
			Title:   "部署状态",
			Level:   LevelWarn,
			Summary: "配置目录尚未创建，暂无需部署（将配置文件编译为输入法可读产物）。",
		}
	}
	switch snap.Deploy.State {
	case rime.DeployStateDeployed:
		detail := ""
		if !snap.Deploy.LatestBuildTime.IsZero() {
			detail = "最近编译时间：" + snap.Deploy.LatestBuildTime.Format("2006-01-02 15:04:05")
		}
		return CheckItem{
			ID:      "deploy",
			Title:   "部署状态",
			Level:   LevelOK,
			Summary: "当前配置已部署生效，编译产物（build）已是最新。",
			Detail:  detail,
		}
	case rime.DeployStatePending:
		return CheckItem{
			ID:          "deploy",
			Title:       "部署状态",
			Level:       LevelWarn,
			Summary:     snap.Deploy.Reason + "。",
			Detail:      "部署会把 YAML 配置和词库编译到 build/ 目录，修改后需重新部署才会生效。",
			ActionLabel: "重新部署",
			ActionID:    "deploy",
		}
	default:
		return CheckItem{
			ID:      "deploy",
			Title:   "部署状态",
			Level:   LevelWarn,
			Summary: "未能确认部署状态。",
			Detail:  snap.Deploy.Reason,
		}
	}
}

func evalSync(snap rime.EnvironmentSnapshot) CheckItem {
	if !snap.RimeDirExists {
		return CheckItem{
			ID:      "sync",
			Title:   "词库同步",
			Level:   LevelWarn,
			Summary: "配置目录不存在，尚未配置同步目录。",
		}
	}
	if !snap.Sync.Configured {
		return CheckItem{
			ID:          "sync",
			Title:       "词库同步",
			Level:       LevelWarn,
			Summary:     "尚未在 installation.yaml 中配置 sync_dir，建议设置同步目录以保护日常打字积累的用户词库。",
			ActionLabel: "前往配置同步",
			ActionID:    "open_backup",
		}
	}
	shortSync := rime.ShortPath(snap.Sync.SyncDir, snap.Paths.HomeDir)
	if snap.Sync.HasSynced {
		return CheckItem{
			ID:      "sync",
			Title:   "词库同步",
			Level:   LevelOK,
			Summary: fmt.Sprintf("已配置同步目录，上次同步时间：%s。", snap.Sync.LastSyncTime.Format("2006-01-02 15:04")),
			Detail:  fmt.Sprintf("目录：%s · 设备标识：%s", shortSync, snap.Sync.InstallationID),
		}
	}
	return CheckItem{
		ID:          "sync",
		Title:       "词库同步",
		Level:       LevelWarn,
		Summary:     "已配置同步目录，但尚未完成首次同步（完成后本警告将消除）。",
		Detail:      fmt.Sprintf("目录：%s", shortSync),
		ActionLabel: "前往立即同步",
		ActionID:    "open_backup",
	}
}

func evalPhrasesAndUserDB(snap rime.EnvironmentSnapshot) CheckItem {
	if !snap.RimeDirExists {
		return CheckItem{
			ID:      "user_data",
			Title:   "自定义短语与用户词库",
			Level:   LevelOK,
			Summary: "暂无个人短语与用户词库数据。",
		}
	}
	phrasePart := fmt.Sprintf("自定义短语（%s）：%d 条", snap.Phrases.FileName, snap.Phrases.Count)
	level := LevelOK
	detail := "自定义短语用于置顶固定编码词条；用户词库记录日常打字词频，更新时均受保护。"
	if !snap.Phrases.Exists {
		phrasePart = fmt.Sprintf("自定义短语（%s）：尚未创建", snap.Phrases.FileName)
	} else if snap.Phrases.ReadErr != "" {
		level = LevelWarn
		phrasePart = fmt.Sprintf("自定义短语（%s）：读取中断（已读 %d 条）", snap.Phrases.FileName, snap.Phrases.Count)
		detail = "读取错误：" + snap.Phrases.ReadErr
	}
	userdbPart := "用户词库：暂无"
	if snap.UserDB.Count > 0 {
		userdbPart = fmt.Sprintf("用户词库：%d 个（%s）", snap.UserDB.Count, FormatBytes(snap.UserDB.TotalBytes))
	}
	return CheckItem{
		ID:      "user_data",
		Title:   "自定义短语与用户词库",
		Level:   level,
		Summary: phrasePart + "；" + userdbPart + "。",
		Detail:  detail,
	}
}

func evalTrash(snap rime.EnvironmentSnapshot) CheckItem {
	if !snap.Trash.Exists {
		return CheckItem{
			ID:      "trash",
			Title:   "异常残留检查",
			Level:   LevelOK,
			Summary: "未发现 trash/ 异常残留目录。",
		}
	}
	return CheckItem{
		ID:      "trash",
		Title:   "异常残留检查",
		Level:   LevelWarn,
		Summary: fmt.Sprintf("检测到 trash/ 目录（含 %d 项）。配置出错时 Rime 会将异常文件移入此处，请手动检查后再清理，应用不会自动删除。", snap.Trash.ItemCount),
		Detail:  "路径：" + rime.ShortPath(snap.Trash.Path, snap.Paths.HomeDir),
	}
}

// FormatBytes formats a byte count into a human-readable string (B, KB, MB, GB).
func FormatBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	v := float64(n) / 1024
	for _, u := range units {
		if v < 1024 {
			return fmt.Sprintf("%.1f %s", v, u)
		}
		v /= 1024
	}
	return fmt.Sprintf("%.1f PB", v)
}
