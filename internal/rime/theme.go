package rime

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	ManagedLightScheme = "squirrel_manager_light"
	ManagedDarkScheme  = "squirrel_manager_dark"

	BaseThemeCreamOrange = "cream_orange"
	BaseThemeClearBlue   = "clear_blue"
)

// ThemePalette stores RGB/ARGB hex colors (#RRGGBB or #AARRGGBB) for UI preview and BGR YAML export.
type ThemePalette struct {
	Name                    string
	BackColor               string
	BorderColor             string
	TextColor               string
	HilitedTextColor        string
	HilitedBackColor        string
	HilitedCandidateText    string
	HilitedCandidateBack    string
	HilitedCandidateLabel   string
	HilitedCommentTextColor string
	CandidateTextColor      string
	LabelColor              string
	CommentTextColor        string
}

// BaseTheme pairs a light and dark palette for a built-in Squirrel Manager theme.
type BaseTheme struct {
	ID    string
	Name  string
	Light ThemePalette
	Dark  ThemePalette
}

// BuiltinThemes returns the built-in base themes (奶油橙 Light/Dark & 清透蓝 Light/Dark).
func BuiltinThemes() []BaseTheme {
	return []BaseTheme{
		{
			ID:   BaseThemeCreamOrange,
			Name: "奶油橙",
			Light: ThemePalette{
				Name:                    "奶油橙 Light",
				BackColor:               "#F7FFF9EF",
				BorderColor:             "#EAD9C2",
				CandidateTextColor:      "#3B2F2F",
				LabelColor:              "#C0A98F",
				CommentTextColor:        "#A68B6B",
				TextColor:               "#A68B6B",
				HilitedTextColor:        "#3B2F2F",
				HilitedCandidateBack:    "#FF9500",
				HilitedCandidateText:    "#FFFFFF",
				HilitedCandidateLabel:   "#FFF3E0",
				HilitedCommentTextColor: "#FFF3E0",
				HilitedBackColor:        "#F7FFF9EF",
			},
			Dark: ThemePalette{
				Name:                    "奶油橙 Dark",
				BackColor:               "#F52B2118",
				BorderColor:             "#57432C",
				CandidateTextColor:      "#F5E9D5",
				LabelColor:              "#C7A87C",
				CommentTextColor:        "#C7A87C",
				TextColor:               "#C7A87C",
				HilitedTextColor:        "#F5E9D5",
				HilitedCandidateBack:    "#FF9F0A",
				HilitedCandidateText:    "#FFFFFF",
				HilitedCandidateLabel:   "#FFE3B3",
				HilitedCommentTextColor: "#FFE3B3",
				HilitedBackColor:        "#F52B2118",
			},
		},
		{
			ID:   BaseThemeClearBlue,
			Name: "清透蓝",
			Light: ThemePalette{
				Name:                    "清透蓝 Light",
				BackColor:               "#F5FFFFFF",
				BorderColor:             "#D9D9DE",
				CandidateTextColor:      "#262626",
				LabelColor:              "#A6A6A6",
				CommentTextColor:        "#8E8E93",
				TextColor:               "#8E8E93",
				HilitedTextColor:        "#262626",
				HilitedCandidateBack:    "#007AFF",
				HilitedCandidateText:    "#FFFFFF",
				HilitedCandidateLabel:   "#D6E9FF",
				HilitedCommentTextColor: "#EAF4FF",
				HilitedBackColor:        "#F5FFFFFF",
			},
			Dark: ThemePalette{
				Name:                    "清透蓝 Dark",
				BackColor:               "#F52C2C2E",
				BorderColor:             "#48484A",
				CandidateTextColor:      "#F2F2F7",
				LabelColor:              "#98989F",
				CommentTextColor:        "#98989F",
				TextColor:               "#98989F",
				HilitedTextColor:        "#F2F2F7",
				HilitedCandidateBack:    "#0A84FF",
				HilitedCandidateText:    "#FFFFFF",
				HilitedCandidateLabel:   "#D6E9FF",
				HilitedCommentTextColor: "#EAF4FF",
				HilitedBackColor:        "#F52C2C2E",
			},
		},
	}
}

// FindBuiltinTheme looks up a built-in base theme by ID, falling back to cream_orange.
func FindBuiltinTheme(id string) BaseTheme {
	themes := BuiltinThemes()
	for _, t := range themes {
		if t.ID == id {
			return t
		}
	}
	return themes[0]
}

// PreviewHex converts #RRGGBB or #AARRGGBB into opaque #RRGGBB suitable for UI Hex preview.
func PreviewHex(c string) string {
	s := strings.TrimPrefix(strings.TrimSpace(c), "#")
	if len(s) == 8 {
		return "#" + s[2:]
	}
	if len(s) == 6 {
		return "#" + s
	}
	return "#FFFFFF"
}

// RGBHexToBGRHex converts a web RGB hex color (#RRGGBB or #AARRGGBB) to Squirrel's BGR hex (0xBBGGRR or 0xAABBGGRR).
func RGBHexToBGRHex(rgb string) (string, error) {
	s := strings.TrimSpace(rgb)
	s = strings.TrimPrefix(s, "#")
	s = strings.TrimPrefix(s, "0x")
	s = strings.TrimPrefix(s, "0X")
	s = strings.ToUpper(s)
	if len(s) != 6 && len(s) != 8 {
		return "", fmt.Errorf("无效的颜色值 %q（需要 6 位或 8 位十六进制）", rgb)
	}
	for _, ch := range s {
		if !((ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'F')) {
			return "", fmt.Errorf("颜色值 %q 包含非法十六进制字符", rgb)
		}
	}
	if len(s) == 6 {
		return "0x" + s[4:6] + s[2:4] + s[0:2], nil
	}
	return "0x" + s[0:2] + s[6:8] + s[4:6] + s[2:4], nil
}

// BGRHexToRGBHex converts Squirrel's BGR hex (0xBBGGRR or 0xAABBGGRR) to web RGB hex (#RRGGBB or #AARRGGBB).
func BGRHexToRGBHex(bgr string) (string, error) {
	s := strings.TrimSpace(bgr)
	s = strings.TrimPrefix(s, "0x")
	s = strings.TrimPrefix(s, "0X")
	s = strings.TrimPrefix(s, "#")
	s = strings.ToUpper(s)
	if len(s) != 6 && len(s) != 8 {
		return "", fmt.Errorf("无效的 BGR 颜色值 %q", bgr)
	}
	for _, ch := range s {
		if !((ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'F')) {
			return "", fmt.Errorf("BGR 颜色值 %q 包含非法十六进制字符", bgr)
		}
	}
	if len(s) == 6 {
		return "#" + s[4:6] + s[2:4] + s[0:2], nil
	}
	return "#" + s[0:2] + s[6:8] + s[4:6] + s[2:4], nil
}

// ThemeAdjustments holds the user-tunable layout and typography properties written INSIDE the managed preset blocks.
type ThemeAdjustments struct {
	FontPoint           int    // 12..24
	LabelFontPoint      int    // 10..22
	CommentFontPoint    int    // 10..22
	CornerRadius        int    // 0..16
	HilitedCornerRadius int    // 0..16
	CandidateListLayout string // "linear" or "stacked"
	InlinePreedit       bool
}

// DefaultThemeAdjustments returns defaults matching the reference Squirrel theme layout.
func DefaultThemeAdjustments() ThemeAdjustments {
	return ThemeAdjustments{
		FontPoint:           17,
		LabelFontPoint:      12,
		CommentFontPoint:    16,
		CornerRadius:        10,
		HilitedCornerRadius: 7,
		CandidateListLayout: "linear",
		InlinePreedit:       true,
	}
}

// BuildManagedThemeNode creates the YAML mapping node for a managed preset_color_schemes block,
// including all Squirrel layout/padding/alpha fields so applying it never downgrades visual polish.
func BuildManagedThemeNode(p ThemePalette, adj ThemeAdjustments) (*yaml.Node, error) {
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	addStr := func(k, v string) {
		m.Content = append(m.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v},
		)
	}
	addInt := func(k string, v int) {
		m.Content = append(m.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprint(v)},
		)
	}
	addBool := func(k string, v bool) {
		val := "false"
		if v {
			val = "true"
		}
		m.Content = append(m.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: val},
		)
	}
	addBGR := func(k, rgb string) error {
		bgr, err := RGBHexToBGRHex(rgb)
		if err != nil {
			return fmt.Errorf("%s: %w", k, err)
		}
		m.Content = append(m.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: bgr},
		)
		return nil
	}

	layout := adj.CandidateListLayout
	if layout != "stacked" {
		layout = "linear"
	}
	fontPt := clampRange(adj.FontPoint, 12, 24)
	labelPt := clampRange(adj.LabelFontPoint, 10, 22)
	commentPt := adj.CommentFontPoint
	if commentPt == 0 {
		commentPt = clampRange(fontPt-1, 10, 22)
	} else {
		commentPt = clampRange(commentPt, 10, 22)
	}
	corner := clampRange(adj.CornerRadius, 0, 16)
	hiCorner := adj.HilitedCornerRadius
	if hiCorner == 0 && corner >= 3 {
		hiCorner = corner - 3
	} else {
		hiCorner = clampRange(hiCorner, 0, corner)
	}

	addStr("name", p.Name)
	addStr("author", AppName)
	addStr("candidate_list_layout", layout)
	addStr("text_orientation", "horizontal")
	addBool("inline_preedit", adj.InlinePreedit)
	addBool("inline_candidate", false)
	addBool("translucency", false)
	addInt("corner_radius", corner)
	addInt("hilited_corner_radius", hiCorner)
	addInt("border_height", -2)
	addInt("border_width", -2)
	addInt("line_spacing", 0)
	addInt("spacing", 0)
	addInt("shadow_size", 0)
	addInt("font_point", fontPt)
	addInt("label_font_point", labelPt)
	addInt("comment_font_point", commentPt)
	addStr("color_space", "srgb")

	colorFields := [][2]string{
		{"back_color", p.BackColor},
		{"border_color", p.BorderColor},
		{"candidate_text_color", p.CandidateTextColor},
		{"label_color", p.LabelColor},
		{"comment_text_color", p.CommentTextColor},
		{"text_color", p.TextColor},
		{"hilited_text_color", p.HilitedTextColor},
		{"hilited_candidate_back_color", p.HilitedCandidateBack},
		{"hilited_candidate_text_color", p.HilitedCandidateText},
		{"hilited_candidate_label_color", p.HilitedCandidateLabel},
		{"hilited_comment_text_color", p.HilitedCommentTextColor},
		{"hilited_back_color", p.HilitedBackColor},
	}
	for _, cf := range colorFields {
		if cf[1] == "" {
			continue
		}
		if err := addBGR(cf[0], cf[1]); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func clampRange(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// AppOptionMode represents the per-app ascii_mode setting.
type AppOptionMode string

const (
	AppModeEnglish AppOptionMode = "english" // ascii_mode: true
	AppModeChinese AppOptionMode = "chinese" // ascii_mode: false
	AppModeFollow  AppOptionMode = "follow"  // delete key -> follow global
)

// AppOptionRule represents one per-app input mode rule in squirrel.custom.yaml.
type AppOptionRule struct {
	BundleID string
	AppName  string
	Mode     AppOptionMode
}

// PresetApp represents a common macOS application with a recommended default input mode.
type PresetApp struct {
	BundleID    string
	Name        string
	DefaultMode AppOptionMode
}

// PresetApps returns the P0 built-in list of common macOS apps (Section 3.5).
func PresetApps() []PresetApp {
	return []PresetApp{
		{BundleID: "com.apple.Terminal", Name: "终端 (Terminal)", DefaultMode: AppModeEnglish},
		{BundleID: "com.googlecode.iterm2", Name: "iTerm2", DefaultMode: AppModeEnglish},
		{BundleID: "com.microsoft.VSCode", Name: "VS Code", DefaultMode: AppModeEnglish},
		{BundleID: "com.apple.dt.Xcode", Name: "Xcode", DefaultMode: AppModeEnglish},
		{BundleID: "com.apple.Spotlight", Name: "聚焦搜索 (Spotlight)", DefaultMode: AppModeEnglish},
		{BundleID: "com.tencent.xinWeChat", Name: "微信 (WeChat)", DefaultMode: AppModeChinese},
		{BundleID: "com.google.Chrome", Name: "Google Chrome", DefaultMode: AppModeChinese},
		{BundleID: "com.apple.Safari", Name: "Safari", DefaultMode: AppModeChinese},
	}
}

// UserSchemeInfo describes a non-managed color scheme discovered in squirrel.custom.yaml.
type UserSchemeInfo struct {
	ID         string
	Name       string
	IsDarkHint bool
}

// DisplayLabel returns a user-friendly label including light/dark hint if inferred.
func (u UserSchemeInfo) DisplayLabel() string {
	base := u.ID
	if u.Name != "" && u.Name != u.ID {
		base = fmt.Sprintf("%s (%s)", u.Name, u.ID)
	}
	if u.IsDarkHint {
		return base + " · 深色"
	}
	return base + " · 浅色"
}

// AppearanceSettings holds the current theme selection, adjustments, user schemes, and per-app rules.
type AppearanceSettings struct {
	SquirrelCustomPath string
	Fingerprint        FileFingerprint
	ColorScheme        string
	ColorSchemeDark    string
	UsingManaged       bool
	BaseThemeID        string
	Adjustments        ThemeAdjustments
	UserSchemes        []UserSchemeInfo
	AppRules           []AppOptionRule
}

// ReadAppearanceSettings reads theme and app_options state from squirrel.custom.yaml.
// Initial Adjustments are read from the currently active light scheme (whether managed or user-owned)
// so opening Appearance never resets user's font/corner settings to hardcoded defaults.
func ReadAppearanceSettings(rimeDir string) (AppearanceSettings, error) {
	sqCustomPath := filepath.Join(rimeDir, "squirrel.custom.yaml")
	fp, err := ReadFingerprint(sqCustomPath)
	if err != nil {
		return AppearanceSettings{}, err
	}

	res := AppearanceSettings{
		SquirrelCustomPath: sqCustomPath,
		Fingerprint:        fp,
		BaseThemeID:        BaseThemeCreamOrange,
		Adjustments:        DefaultThemeAdjustments(),
	}

	patchMap, err := readPatchMap(sqCustomPath)
	if err != nil || patchMap == nil {
		return res, nil
	}

	if v, ok := lookupString(patchMap, "style/color_scheme"); ok {
		res.ColorScheme = v
	}
	if v, ok := lookupString(patchMap, "style/color_scheme_dark"); ok {
		res.ColorSchemeDark = v
	}
	res.UsingManaged = res.ColorScheme == ManagedLightScheme || res.ColorSchemeDark == ManagedDarkScheme

	// Collect all preset_color_schemes maps (both flat and nested)
	allSchemes := map[string]map[string]any{}
	for k, v := range patchMap {
		if strings.HasPrefix(k, "preset_color_schemes/") {
			id := strings.TrimPrefix(k, "preset_color_schemes/")
			if id != "" && !strings.Contains(id, "/") {
				if m, ok := v.(map[string]any); ok {
					allSchemes[id] = m
				}
			}
		}
	}
	if nested, ok := patchMap["preset_color_schemes"].(map[string]any); ok {
		for id, v := range nested {
			if m, ok := v.(map[string]any); ok {
				allSchemes[id] = m
			}
		}
	}

	// Build UserSchemes list (all non-managed schemes)
	for id, m := range allSchemes {
		if id == ManagedLightScheme || id == ManagedDarkScheme {
			continue
		}
		name, _ := m["name"].(string)
		lower := strings.ToLower(id + " " + name)
		isDark := strings.Contains(lower, "dark") || strings.Contains(name, "深色") || id == res.ColorSchemeDark
		res.UserSchemes = append(res.UserSchemes, UserSchemeInfo{
			ID:         id,
			Name:       strings.TrimSpace(name),
			IsDarkHint: isDark,
		})
	}
	sort.Slice(res.UserSchemes, func(i, j int) bool {
		return res.UserSchemes[i].ID < res.UserSchemes[j].ID
	})

	// Read initial adjustments from active scheme first (so user's own theme settings are preserved in draft!),
	// falling back to managed light scheme.
	if activeMap, ok := allSchemes[res.ColorScheme]; ok {
		readAdjustmentsFromSchemeMap(activeMap, &res)
	} else if managedMap, ok := allSchemes[ManagedLightScheme]; ok {
		readAdjustmentsFromSchemeMap(managedMap, &res)
	}

	// Read app_options/<bundle_id>/ascii_mode (both slash-path and nested forms)
	rulesMap := map[string]AppOptionMode{}
	for k, v := range patchMap {
		if strings.HasPrefix(k, "app_options/") && strings.HasSuffix(k, "/ascii_mode") {
			bid := strings.TrimSuffix(strings.TrimPrefix(k, "app_options/"), "/ascii_mode")
			if bid != "" {
				if b, ok := v.(bool); ok {
					if b {
						rulesMap[bid] = AppModeEnglish
					} else {
						rulesMap[bid] = AppModeChinese
					}
				}
			}
		}
	}
	if nested, ok := patchMap["app_options"].(map[string]any); ok {
		for bid, raw := range nested {
			if m, ok := raw.(map[string]any); ok {
				if b, ok := m["ascii_mode"].(bool); ok {
					if b {
						rulesMap[bid] = AppModeEnglish
					} else {
						rulesMap[bid] = AppModeChinese
					}
				}
			}
		}
	}

	presetNames := map[string]string{}
	for _, pa := range PresetApps() {
		presetNames[pa.BundleID] = pa.Name
	}
	for bid, mode := range rulesMap {
		name := presetNames[bid]
		if name == "" {
			name = bid
		}
		res.AppRules = append(res.AppRules, AppOptionRule{
			BundleID: bid,
			AppName:  name,
			Mode:     mode,
		})
	}
	sort.Slice(res.AppRules, func(i, j int) bool {
		return res.AppRules[i].BundleID < res.AppRules[j].BundleID
	})

	return res, nil
}

func readAdjustmentsFromSchemeMap(m map[string]any, res *AppearanceSettings) {
	if name, ok := m["name"].(string); ok {
		if strings.Contains(name, "清透蓝") || strings.Contains(strings.ToLower(name), "blue") {
			res.BaseThemeID = BaseThemeClearBlue
		} else if strings.Contains(name, "奶油橙") || strings.Contains(strings.ToLower(name), "cream") {
			res.BaseThemeID = BaseThemeCreamOrange
		}
	}
	if v, ok := lookupInt(m, "font_point"); ok {
		res.Adjustments.FontPoint = clampRange(v, 12, 24)
	}
	if v, ok := lookupInt(m, "label_font_point"); ok {
		res.Adjustments.LabelFontPoint = clampRange(v, 10, 22)
	}
	if v, ok := lookupInt(m, "comment_font_point"); ok {
		res.Adjustments.CommentFontPoint = clampRange(v, 10, 22)
	}
	if v, ok := lookupInt(m, "corner_radius"); ok {
		res.Adjustments.CornerRadius = clampRange(v, 0, 16)
	}
	if v, ok := lookupInt(m, "hilited_corner_radius"); ok {
		res.Adjustments.HilitedCornerRadius = clampRange(v, 0, 16)
	}
	if v, ok := lookupString(m, "candidate_list_layout"); ok && (v == "linear" || v == "stacked") {
		res.Adjustments.CandidateListLayout = v
	}
	if v, ok := lookupBool(m, "inline_preedit"); ok {
		res.Adjustments.InlinePreedit = v
	}
}

// ApplyManagedTheme writes squirrel_manager_light & squirrel_manager_dark blocks and points
// style/color_scheme & style/color_scheme_dark to them, leaving all user schemes untouched.
func ApplyManagedTheme(squirrelCustomPath string, expected *FileFingerprint, baseThemeID string, adj ThemeAdjustments) (FileFingerprint, error) {
	theme := FindBuiltinTheme(baseThemeID)
	lightNode, err := BuildManagedThemeNode(theme.Light, adj)
	if err != nil {
		return FileFingerprint{}, err
	}
	darkNode, err := BuildManagedThemeNode(theme.Dark, adj)
	if err != nil {
		return FileFingerprint{}, err
	}
	return PatchFile(squirrelCustomPath, expected, []PatchOp{
		SetNodeOp("preset_color_schemes/"+ManagedLightScheme, lightNode),
		SetNodeOp("preset_color_schemes/"+ManagedDarkScheme, darkNode),
		SetOp("style/color_scheme", ManagedLightScheme),
		SetOp("style/color_scheme_dark", ManagedDarkScheme),
	})
}

// SelectUserScheme switches style/color_scheme (if lightScheme != "") and/or style/color_scheme_dark
// (if darkScheme != "") independently without deleting any preset blocks.
func SelectUserScheme(squirrelCustomPath string, expected *FileFingerprint, lightScheme, darkScheme string) (FileFingerprint, error) {
	var ops []PatchOp
	if strings.TrimSpace(lightScheme) != "" {
		ops = append(ops, SetOp("style/color_scheme", strings.TrimSpace(lightScheme)))
	}
	if strings.TrimSpace(darkScheme) != "" {
		ops = append(ops, SetOp("style/color_scheme_dark", strings.TrimSpace(darkScheme)))
	}
	if len(ops) == 0 {
		return FileFingerprint{}, errors.New("未指定目标主题名称")
	}
	return PatchFile(squirrelCustomPath, expected, ops)
}

// SaveAppRule sets or deletes app_options/<bundle_id>/ascii_mode in squirrel.custom.yaml.
func SaveAppRule(squirrelCustomPath string, expected *FileFingerprint, bundleID string, mode AppOptionMode) (FileFingerprint, error) {
	bid := strings.TrimSpace(bundleID)
	if bid == "" || strings.ContainsAny(bid, " /\t\r\n") {
		return FileFingerprint{}, errors.New("无效的 Bundle ID（不能包含空格或斜杠）")
	}
	key := "app_options/" + bid + "/ascii_mode"
	switch mode {
	case AppModeEnglish:
		return PatchFile(squirrelCustomPath, expected, []PatchOp{SetOp(key, true)})
	case AppModeChinese:
		return PatchFile(squirrelCustomPath, expected, []PatchOp{SetOp(key, false)})
	case AppModeFollow:
		return PatchFile(squirrelCustomPath, expected, []PatchOp{DeleteOp(key)})
	default:
		return FileFingerprint{}, fmt.Errorf("未知的模式: %q", mode)
	}
}

// ReadBundleIDFromApp reads CFBundleIdentifier and display name from a macOS .app bundle's Info.plist.
func ReadBundleIDFromApp(ctx context.Context, appPath string) (bundleID, appName string, err error) {
	plistPath := filepath.Join(appPath, "Contents", "Info.plist")
	dict, err := readPlistDict(ctx, plistPath)
	if err != nil {
		return "", "", fmt.Errorf("无法读取应用 Info.plist: %w", err)
	}
	if v, ok := dict["CFBundleIdentifier"].(string); ok {
		bundleID = strings.TrimSpace(v)
	}
	if bundleID == "" {
		return "", "", errors.New("未在 Info.plist 中找到 CFBundleIdentifier")
	}
	if v, ok := dict["CFBundleDisplayName"].(string); ok && strings.TrimSpace(v) != "" {
		appName = strings.TrimSpace(v)
	} else if v, ok := dict["CFBundleName"].(string); ok && strings.TrimSpace(v) != "" {
		appName = strings.TrimSpace(v)
	} else {
		appName = strings.TrimSuffix(filepath.Base(appPath), ".app")
	}
	return bundleID, appName, nil
}
