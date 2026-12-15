package rime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	ManagedLightScheme = "squirrel_manager_light"
	ManagedDarkScheme  = "squirrel_manager_dark"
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
	Tag   string
	Light ThemePalette
	Dark  ThemePalette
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

// NormalizeHexColor validates and normalizes a #RRGGBB or #AARRGGBB string.
func NormalizeHexColor(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "#")
	s = strings.ToUpper(s)
	if len(s) != 6 && len(s) != 8 {
		return "", fmt.Errorf("无效的颜色值 %q（请输入 6 位 #RRGGBB 或 8 位 #AARRGGBB）", raw)
	}
	for _, ch := range s {
		if !((ch >= '0' && ch <= '9') || (ch >= 'A' && ch <= 'F')) {
			return "", fmt.Errorf("颜色值 %q 包含非法十六进制字符", raw)
		}
	}
	return "#" + s, nil
}

// SplitColorAlpha splits #RRGGBB or #AARRGGBB into opaque #RRGGBB and alpha percentage (0..100).
func SplitColorAlpha(hex string) (rgbHex string, alphaPct int) {
	norm, err := NormalizeHexColor(hex)
	if err != nil {
		return "#FFFFFF", 100
	}
	s := strings.TrimPrefix(norm, "#")
	if len(s) == 6 {
		return "#" + s, 100
	}
	a, _ := strconv.ParseUint(s[:2], 16, 8)
	pct := int((float64(a)/255.0)*100.0 + 0.5)
	return "#" + s[2:], clampRange(pct, 0, 100)
}

// JoinColorAlpha combines an RGB hex (#RRGGBB or #AARRGGBB) with an alpha percentage (0..100).
// When alphaPct >= 100 it returns 6-digit #RRGGBB; otherwise #AARRGGBB.
func JoinColorAlpha(rgbHex string, alphaPct int) (string, error) {
	norm, err := NormalizeHexColor(rgbHex)
	if err != nil {
		return "", err
	}
	s := strings.TrimPrefix(norm, "#")
	if len(s) == 8 {
		s = s[2:]
	}
	pct := clampRange(alphaPct, 0, 100)
	if pct >= 100 {
		return "#" + s, nil
	}
	a := uint8(float64(pct)/100.0*255.0 + 0.5)
	return fmt.Sprintf("#%02X%s", a, s), nil
}

// SystemFontChoices returns curated macOS system & CJK font faces suitable for Squirrel candidate bars.
func SystemFontChoices() []string {
	return []string{
		"", // 跟随系统默认
		"PingFang SC",
		"Hiragino Sans GB",
		"SF Pro",
		"Songti SC",
		"Kaiti SC",
		"Heiti SC",
		"LXGW WenKai",
		"Menlo",
		"JetBrains Mono",
	}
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
	FontFace            string // Empty = follow macOS/Squirrel default
	FontPoint           int    // 12..24
	LabelFontPoint      int    // 10..22
	CommentFontPoint    int    // 10..22
	CornerRadius        int    // 0..16
	HilitedCornerRadius int    // 0..16
	BorderHeight        int    // -4..16 (default -2)
	BorderWidth         int    // -4..16 (default -2)
	Spacing             int    // 0..20 (default 0)
	LineSpacing         int    // 0..20 (default 0)
	ShadowSize          int    // 0..12 (default 0)
	Translucency        bool   // macOS vibrancy / blur
	CandidateListLayout string // "linear" or "stacked"
	InlinePreedit       bool
}

// DefaultThemeAdjustments returns defaults matching the reference Squirrel theme layout.
func DefaultThemeAdjustments() ThemeAdjustments {
	return ThemeAdjustments{
		FontFace:            "",
		FontPoint:           17,
		LabelFontPoint:      12,
		CommentFontPoint:    16,
		CornerRadius:        10,
		HilitedCornerRadius: 7,
		BorderHeight:        -2,
		BorderWidth:         -2,
		Spacing:             0,
		LineSpacing:         0,
		ShadowSize:          0,
		Translucency:        false,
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
	addBool("translucency", adj.Translucency)
	addInt("corner_radius", corner)
	addInt("hilited_corner_radius", hiCorner)
	addInt("border_height", clampRange(adj.BorderHeight, -4, 16))
	addInt("border_width", clampRange(adj.BorderWidth, -4, 16))
	addInt("line_spacing", clampRange(adj.LineSpacing, 0, 20))
	addInt("spacing", clampRange(adj.Spacing, 0, 20))
	addInt("shadow_size", clampRange(adj.ShadowSize, 0, 12))
	if ff := strings.TrimSpace(adj.FontFace); ff != "" {
		addStr("font_face", ff)
		addStr("label_font_face", ff)
		addStr("comment_font_face", ff)
	}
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

// AppearanceSettings holds the current theme selection, adjustments, palettes, user schemes, and per-app rules.
type AppearanceSettings struct {
	SquirrelCustomPath string
	Fingerprint        FileFingerprint
	ColorScheme        string
	ColorSchemeDark    string
	UsingManaged       bool
	BaseThemeID        string
	LightPalette       ThemePalette
	DarkPalette        ThemePalette
	Adjustments        ThemeAdjustments
	UserSchemes        []UserSchemeInfo
	AppRules           []AppOptionRule
}

// ReadAppearanceSettings reads theme and app_options state from squirrel.custom.yaml.
// Initial Adjustments are read from the currently active light scheme (whether managed or user-owned)
// so opening Appearance never resets user's font/corner settings to hardcoded defaults.
func ReadAppearanceSettings(rimeDir string) (AppearanceSettings, error) {
	sqCustomPath := filepath.Join(rimeDir, "squirrel.custom.yaml")
	patchMap, fp, err := readPatchMap(sqCustomPath)
	if err != nil {
		return AppearanceSettings{}, err
	}

	defTheme := FindBuiltinTheme(BaseThemeCreamOrange)
	res := AppearanceSettings{
		SquirrelCustomPath: sqCustomPath,
		Fingerprint:        fp,
		BaseThemeID:        BaseThemeCreamOrange,
		LightPalette:       defTheme.Light,
		DarkPalette:        defTheme.Dark,
		Adjustments:        DefaultThemeAdjustments(),
	}

	if patchMap == nil {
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

	// Read initial adjustments & palettes from active scheme first (so user's own theme settings are preserved in draft!),
	// falling back to managed light/dark schemes.
	if activeMap, ok := allSchemes[res.ColorScheme]; ok {
		readAdjustmentsFromSchemeMap(activeMap, &res)
		res.LightPalette = readPaletteFromSchemeMap(activeMap, res.LightPalette)
	} else if managedMap, ok := allSchemes[ManagedLightScheme]; ok {
		readAdjustmentsFromSchemeMap(managedMap, &res)
		res.LightPalette = readPaletteFromSchemeMap(managedMap, res.LightPalette)
	}
	if activeDarkMap, ok := allSchemes[res.ColorSchemeDark]; ok {
		res.DarkPalette = readPaletteFromSchemeMap(activeDarkMap, res.DarkPalette)
	} else if managedDarkMap, ok := allSchemes[ManagedDarkScheme]; ok {
		res.DarkPalette = readPaletteFromSchemeMap(managedDarkMap, res.DarkPalette)
	}

	// Accept flat, nested and partially flattened app_options patches.
	rulesMap := make(map[string]AppOptionMode)
	// Prefer an explicit slash key over a map at the same level, regardless
	// of Go's map iteration order. Updating or deleting handles every copy.
	collect := func(options map[string]any, prefix string) {
		for key, raw := range options {
			id, ok := strings.CutPrefix(key, prefix)
			if !ok {
				continue
			}
			bid, flat := strings.CutSuffix(id, "/ascii_mode")
			if bid == "" || strings.Contains(bid, "/") {
				continue
			}
			if !flat {
				if _, ok := options[key+"/ascii_mode"].(bool); ok {
					continue
				}
				entry, _ := raw.(map[string]any)
				raw = entry["ascii_mode"]
			}
			if english, ok := raw.(bool); ok {
				if english {
					rulesMap[bid] = AppModeEnglish
				} else {
					rulesMap[bid] = AppModeChinese
				}
			}
		}
	}
	if nested, ok := patchMap["app_options"].(map[string]any); ok {
		collect(nested, "")
	}
	collect(patchMap, "app_options/")
	res.AppRules = make([]AppOptionRule, 0, len(rulesMap))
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
		lower := strings.ToLower(name)
		for _, bt := range BuiltinThemes() {
			if strings.Contains(name, bt.Name) || strings.Contains(lower, strings.ReplaceAll(bt.ID, "_", " ")) {
				res.BaseThemeID = bt.ID
				res.LightPalette = bt.Light
				res.DarkPalette = bt.Dark
				break
			}
		}
	}
	if v, ok := lookupString(m, "font_face"); ok {
		res.Adjustments.FontFace = strings.TrimSpace(v)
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
	if v, ok := lookupInt(m, "border_height"); ok {
		res.Adjustments.BorderHeight = clampRange(v, -4, 16)
	}
	if v, ok := lookupInt(m, "border_width"); ok {
		res.Adjustments.BorderWidth = clampRange(v, -4, 16)
	}
	if v, ok := lookupInt(m, "spacing"); ok {
		res.Adjustments.Spacing = clampRange(v, 0, 20)
	}
	if v, ok := lookupInt(m, "line_spacing"); ok {
		res.Adjustments.LineSpacing = clampRange(v, 0, 20)
	}
	if v, ok := lookupInt(m, "shadow_size"); ok {
		res.Adjustments.ShadowSize = clampRange(v, 0, 12)
	}
	if v, ok := lookupBool(m, "translucency"); ok {
		res.Adjustments.Translucency = v
	}
	if v, ok := lookupString(m, "candidate_list_layout"); ok && (v == "linear" || v == "stacked") {
		res.Adjustments.CandidateListLayout = v
	}
	if v, ok := lookupBool(m, "inline_preedit"); ok {
		res.Adjustments.InlinePreedit = v
	}
}

func readPaletteFromSchemeMap(m map[string]any, fallback ThemePalette) ThemePalette {
	p := fallback
	if name, ok := m["name"].(string); ok && strings.TrimSpace(name) != "" {
		p.Name = strings.TrimSpace(name)
	}
	readColor := func(key string, dst *string) {
		raw, ok := m[key]
		if !ok || raw == nil {
			return
		}
		var bgrStr string
		switch v := raw.(type) {
		case string:
			bgrStr = strings.TrimSpace(v)
		case int:
			if v > 0xFFFFFF {
				bgrStr = fmt.Sprintf("0x%08X", uint64(v))
			} else if v >= 0 {
				bgrStr = fmt.Sprintf("0x%06X", uint64(v))
			}
		case int64:
			if v > 0xFFFFFF {
				bgrStr = fmt.Sprintf("0x%08X", uint64(v))
			} else if v >= 0 {
				bgrStr = fmt.Sprintf("0x%06X", uint64(v))
			}
		case uint64:
			if v > 0xFFFFFF {
				bgrStr = fmt.Sprintf("0x%08X", v)
			} else {
				bgrStr = fmt.Sprintf("0x%06X", v)
			}
		}
		if bgrStr == "" {
			return
		}
		if rgb, err := BGRHexToRGBHex(bgrStr); err == nil {
			*dst = rgb
		}
	}
	readColor("back_color", &p.BackColor)
	readColor("border_color", &p.BorderColor)
	readColor("candidate_text_color", &p.CandidateTextColor)
	readColor("label_color", &p.LabelColor)
	readColor("comment_text_color", &p.CommentTextColor)
	readColor("text_color", &p.TextColor)
	readColor("hilited_text_color", &p.HilitedTextColor)
	readColor("hilited_candidate_back_color", &p.HilitedCandidateBack)
	readColor("hilited_candidate_text_color", &p.HilitedCandidateText)
	readColor("hilited_candidate_label_color", &p.HilitedCandidateLabel)
	readColor("hilited_comment_text_color", &p.HilitedCommentTextColor)
	readColor("hilited_back_color", &p.HilitedBackColor)
	return p
}

// ApplyManagedTheme writes squirrel_manager_light & squirrel_manager_dark blocks for a built-in preset
// and points style/color_scheme & style/color_scheme_dark to them, leaving all user schemes untouched.
func ApplyManagedTheme(squirrelCustomPath string, expected *FileFingerprint, baseThemeID string, adj ThemeAdjustments) (FileFingerprint, error) {
	theme := FindBuiltinTheme(baseThemeID)
	return ApplyManagedPalettes(squirrelCustomPath, expected, theme.Light, theme.Dark, adj)
}

// ApplyManagedPalettes writes custom Light & Dark ThemePalettes into squirrel_manager_light &
// squirrel_manager_dark and points style/color_scheme & style/color_scheme_dark to them.
func ApplyManagedPalettes(squirrelCustomPath string, expected *FileFingerprint, light, dark ThemePalette, adj ThemeAdjustments) (FileFingerprint, error) {
	return savePrepared(PrepareManagedPalettes(squirrelCustomPath, expected, light, dark, adj))
}

func PrepareManagedPalettes(squirrelCustomPath string, expected *FileFingerprint, light, dark ThemePalette, adj ThemeAdjustments) (PreparedPatch, error) {
	if strings.TrimSpace(light.Name) == "" {
		light.Name = "鼠管家自定义 Light"
	}
	if strings.TrimSpace(dark.Name) == "" {
		dark.Name = "鼠管家自定义 Dark"
	}
	lightNode, err := BuildManagedThemeNode(light, adj)
	if err != nil {
		return PreparedPatch{}, err
	}
	darkNode, err := BuildManagedThemeNode(dark, adj)
	if err != nil {
		return PreparedPatch{}, err
	}
	return PreparePatch(squirrelCustomPath, expected, []PatchOp{
		SetNodeOp("preset_color_schemes/"+ManagedLightScheme, lightNode),
		SetNodeOp("preset_color_schemes/"+ManagedDarkScheme, darkNode),
		SetOp("style/color_scheme", ManagedLightScheme),
		SetOp("style/color_scheme_dark", ManagedDarkScheme),
	})
}

// ExportManagedThemeYAML exports the managed light & dark theme blocks as a standalone YAML snippet.
func ExportManagedThemeYAML(light, dark ThemePalette, adj ThemeAdjustments) ([]byte, error) {
	lightNode, err := BuildManagedThemeNode(light, adj)
	if err != nil {
		return nil, err
	}
	darkNode, err := BuildManagedThemeNode(dark, adj)
	if err != nil {
		return nil, err
	}
	root := &yaml.Node{
		Kind: yaml.MappingNode,
		Tag:  "!!map",
		Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: ManagedLightScheme},
			lightNode,
			{Kind: yaml.ScalarNode, Tag: "!!str", Value: ManagedDarkScheme},
			darkNode,
		},
	}
	var buf bytes.Buffer
	buf.WriteString("# 鼠管家 (Squirrel Manager) 主题配置文件\n")
	buf.WriteString("# 仅包含托管主题块（squirrel_manager_light / squirrel_manager_dark），可在外观页直接导入\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return nil, err
	}
	_ = enc.Close()
	return buf.Bytes(), nil
}

// ParseImportedThemeYAML validates and parses a standalone theme YAML snippet exported by Squirrel Manager
// (or a preset_color_schemes snippet containing squirrel_manager_light/dark).
func ParseImportedThemeYAML(data []byte) (light, dark ThemePalette, adj ThemeAdjustments, err error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return ThemePalette{}, ThemePalette{}, ThemeAdjustments{}, errors.New("导入的主题文件为空")
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return ThemePalette{}, ThemePalette{}, ThemeAdjustments{}, fmt.Errorf("YAML 语法错误: %w", err)
	}
	if len(doc) == 0 {
		return ThemePalette{}, ThemePalette{}, ThemeAdjustments{}, errors.New("未解析到有效的 YAML 映射结构")
	}

	// Support either top-level squirrel_manager_light/dark OR nested under preset_color_schemes / patch
	schemes := doc
	if p, ok := doc["patch"].(map[string]any); ok {
		schemes = p
	}
	if nested, ok := schemes["preset_color_schemes"].(map[string]any); ok {
		schemes = nested
	}

	lightRaw, hasLight := schemes[ManagedLightScheme].(map[string]any)
	darkRaw, hasDark := schemes[ManagedDarkScheme].(map[string]any)
	if !hasLight && !hasDark {
		return ThemePalette{}, ThemePalette{}, ThemeAdjustments{},
			fmt.Errorf("未找到托管主题块 %s 或 %s，请确认文件是由鼠管家导出的主题片段", ManagedLightScheme, ManagedDarkScheme)
	}

	// Validate color fields strictly so malformed files are rejected cleanly
	validateSchemeColors := func(blockName string, m map[string]any) error {
		colorKeys := []string{
			"back_color", "border_color", "candidate_text_color", "label_color",
			"comment_text_color", "text_color", "hilited_text_color",
			"hilited_candidate_back_color", "hilited_candidate_text_color",
			"hilited_candidate_label_color", "hilited_comment_text_color", "hilited_back_color",
		}
		validCount := 0
		for _, k := range colorKeys {
			v, exists := m[k]
			if !exists || v == nil {
				continue
			}
			switch tv := v.(type) {
			case string:
				if _, err := BGRHexToRGBHex(tv); err != nil {
					return fmt.Errorf("%s.%s 颜色值无效: %w", blockName, k, err)
				}
				validCount++
			case int, int64, uint64:
				validCount++
			default:
				return fmt.Errorf("%s.%s 必须是 0x 十六进制颜色值", blockName, k)
			}
		}
		if validCount == 0 {
			return fmt.Errorf("%s 缺少有效配色字段", blockName)
		}
		return nil
	}

	if hasLight {
		if err := validateSchemeColors(ManagedLightScheme, lightRaw); err != nil {
			return ThemePalette{}, ThemePalette{}, ThemeAdjustments{}, err
		}
	}
	if hasDark {
		if err := validateSchemeColors(ManagedDarkScheme, darkRaw); err != nil {
			return ThemePalette{}, ThemePalette{}, ThemeAdjustments{}, err
		}
	}

	defTheme := FindBuiltinTheme(BaseThemeCreamOrange)
	res := AppearanceSettings{
		BaseThemeID:  BaseThemeCreamOrange,
		LightPalette: defTheme.Light,
		DarkPalette:  defTheme.Dark,
		Adjustments:  DefaultThemeAdjustments(),
	}
	if hasLight {
		readAdjustmentsFromSchemeMap(lightRaw, &res)
		res.LightPalette = readPaletteFromSchemeMap(lightRaw, res.LightPalette)
	}
	if hasDark {
		if !hasLight {
			readAdjustmentsFromSchemeMap(darkRaw, &res)
		}
		res.DarkPalette = readPaletteFromSchemeMap(darkRaw, res.DarkPalette)
	} else {
		res.DarkPalette = res.LightPalette
		res.DarkPalette.Name = strings.TrimSuffix(res.LightPalette.Name, " Light") + " Dark"
	}
	if !hasLight && hasDark {
		res.LightPalette = res.DarkPalette
		res.LightPalette.Name = strings.TrimSuffix(res.DarkPalette.Name, " Dark") + " Light"
	}
	return res.LightPalette, res.DarkPalette, res.Adjustments, nil
}

// SelectUserScheme switches style/color_scheme (if lightScheme != "") and/or style/color_scheme_dark
// (if darkScheme != "") independently without deleting any preset blocks.
func SelectUserScheme(squirrelCustomPath string, expected *FileFingerprint, lightScheme, darkScheme string) (FileFingerprint, error) {
	return savePrepared(PrepareUserScheme(squirrelCustomPath, expected, lightScheme, darkScheme))
}

func PrepareUserScheme(squirrelCustomPath string, expected *FileFingerprint, lightScheme, darkScheme string) (PreparedPatch, error) {
	var ops []PatchOp
	if strings.TrimSpace(lightScheme) != "" {
		ops = append(ops, SetOp("style/color_scheme", strings.TrimSpace(lightScheme)))
	}
	if strings.TrimSpace(darkScheme) != "" {
		ops = append(ops, SetOp("style/color_scheme_dark", strings.TrimSpace(darkScheme)))
	}
	if len(ops) == 0 {
		return PreparedPatch{}, errors.New("未指定目标主题名称")
	}
	return PreparePatch(squirrelCustomPath, expected, ops)
}

// SaveAppRule sets or deletes app_options/<bundle_id>/ascii_mode in squirrel.custom.yaml.
func SaveAppRule(squirrelCustomPath string, expected *FileFingerprint, bundleID string, mode AppOptionMode) (FileFingerprint, error) {
	return savePrepared(PrepareAppRule(squirrelCustomPath, expected, bundleID, mode))
}

func PrepareAppRule(squirrelCustomPath string, expected *FileFingerprint, bundleID string, mode AppOptionMode) (PreparedPatch, error) {
	bid := strings.TrimSpace(bundleID)
	if bid == "" || strings.ContainsAny(bid, " /\t\r\n") {
		return PreparedPatch{}, errors.New("无效的 Bundle ID（不能包含空格或斜杠）")
	}
	key := "app_options/" + bid + "/ascii_mode"
	switch mode {
	case AppModeEnglish:
		return PreparePatch(squirrelCustomPath, expected, []PatchOp{SetOp(key, true)})
	case AppModeChinese:
		return PreparePatch(squirrelCustomPath, expected, []PatchOp{SetOp(key, false)})
	case AppModeFollow:
		return PreparePatch(squirrelCustomPath, expected, []PatchOp{DeleteOp(key)})
	default:
		return PreparedPatch{}, fmt.Errorf("未知的模式: %q", mode)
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
