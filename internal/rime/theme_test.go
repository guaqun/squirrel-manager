package rime

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBGRRGBRoundTrip(t *testing.T) {
	cases := []struct {
		rgb string
		bgr string
	}{
		{"#FAF7F2", "0xF2F7FA"},
		{"#EB7A34", "0x347AEB"},
		{"#112233", "0x332211"},
		{"#80112233", "0x80332211"},
	}
	for _, tc := range cases {
		gotBGR, err := RGBHexToBGRHex(tc.rgb)
		if err != nil {
			t.Fatalf("RGBHexToBGRHex(%q): %v", tc.rgb, err)
		}
		if gotBGR != tc.bgr {
			t.Errorf("RGBHexToBGRHex(%q) = %q, want %q", tc.rgb, gotBGR, tc.bgr)
		}
		gotRGB, err := BGRHexToRGBHex(gotBGR)
		if err != nil {
			t.Fatalf("BGRHexToRGBHex(%q): %v", gotBGR, err)
		}
		if gotRGB != tc.rgb {
			t.Errorf("BGRHexToRGBHex(%q) = %q, want %q", gotBGR, gotRGB, tc.rgb)
		}
	}
	if _, err := RGBHexToBGRHex("#12345"); err == nil {
		t.Errorf("expected invalid length hex to error")
	}
	if _, err := RGBHexToBGRHex("#GGGGGG"); err == nil {
		t.Errorf("expected invalid chars hex to error")
	}
}

func TestApplyManagedThemePreservesUserSchemesAndSelectUserScheme(t *testing.T) {
	tmp := t.TempDir()
	sqPath := filepath.Join(tmp, "squirrel.custom.yaml")
	orig := `patch:
  preset_color_schemes/my_personal_theme:
    name: 我的自有主题
    back_color: 0xFFFFFF
  style/color_scheme: my_personal_theme
`
	if err := os.WriteFile(sqPath, []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}

	fp, err := ReadFingerprint(sqPath)
	if err != nil {
		t.Fatal(err)
	}

	adj := ThemeAdjustments{
		FontPoint:           18,
		LabelFontPoint:      14,
		CornerRadius:        10,
		CandidateListLayout: "stacked",
		InlinePreedit:       false,
	}
	fp2, err := ApplyManagedTheme(sqPath, &fp, BaseThemeCreamOrange, adj)
	if err != nil {
		t.Fatalf("ApplyManagedTheme failed: %v", err)
	}

	data, _ := os.ReadFile(sqPath)
	text := string(data)
	// User's own theme MUST remain untouched
	if !strings.Contains(text, "my_personal_theme") || !strings.Contains(text, "我的自有主题") {
		t.Errorf("user scheme was modified or deleted:\n%s", text)
	}
	// Managed blocks & pointers must exist
	for _, want := range []string{
		"preset_color_schemes/squirrel_manager_light",
		"preset_color_schemes/squirrel_manager_dark",
		"style/color_scheme: squirrel_manager_light",
		"style/color_scheme_dark: squirrel_manager_dark",
		"font_point: 18",
		"corner_radius: 10",
		"candidate_list_layout: stacked",
		"inline_preedit: false",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("expected %q in squirrel.custom.yaml, got:\n%s", want, text)
		}
	}

	// Read back and verify
	appCfg, err := ReadAppearanceSettings(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if !appCfg.UsingManaged || appCfg.Adjustments.FontPoint != 18 || appCfg.Adjustments.CandidateListLayout != "stacked" {
		t.Errorf("ReadAppearanceSettings = %+v", appCfg)
	}
	if len(appCfg.UserSchemes) != 1 || appCfg.UserSchemes[0].ID != "my_personal_theme" {
		t.Errorf("UserSchemes = %+v, want [my_personal_theme]", appCfg.UserSchemes)
	}

	// Switch ONLY light scheme -> dark scheme pointer MUST stay squirrel_manager_dark (P0-4)
	if _, err := SelectUserScheme(sqPath, &fp2, "my_personal_theme", ""); err != nil {
		t.Fatalf("SelectUserScheme light-only failed: %v", err)
	}
	data2, _ := os.ReadFile(sqPath)
	text2 := string(data2)
	if !strings.Contains(text2, "style/color_scheme: my_personal_theme") ||
		!strings.Contains(text2, "style/color_scheme_dark: squirrel_manager_dark") ||
		!strings.Contains(text2, "squirrel_manager_light") {
		t.Errorf("SelectUserScheme light-only should not overwrite dark scheme or delete blocks:\n%s", text2)
	}

	// P0-3: Verify active user scheme adjustments (17/12/10) are loaded into draft
	writeFixtureFile(t, sqPath, `patch:
  style/color_scheme: custom_cream
  style/color_scheme_dark: custom_cream_dark
  preset_color_schemes/custom_cream:
    name: "奶油橙 Light"
    font_point: 17
    label_font_point: 12
    corner_radius: 10
    candidate_list_layout: linear
    inline_preedit: true
`)
	appCfg3, err := ReadAppearanceSettings(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if appCfg3.Adjustments.FontPoint != 17 || appCfg3.Adjustments.LabelFontPoint != 12 || appCfg3.Adjustments.CornerRadius != 10 {
		t.Errorf("expected active scheme adjustments 17/12/10, got %+v", appCfg3.Adjustments)
	}
}

func TestSaveAppRule(t *testing.T) {
	tmp := t.TempDir()
	sqPath := filepath.Join(tmp, "squirrel.custom.yaml")

	fp, _ := ReadFingerprint(sqPath)
	fp, err := SaveAppRule(sqPath, &fp, "com.apple.Terminal", AppModeEnglish)
	if err != nil {
		t.Fatal(err)
	}
	fp, err = SaveAppRule(sqPath, &fp, "com.tencent.xinWeChat", AppModeChinese)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := ReadAppearanceSettings(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.AppRules) != 2 {
		t.Fatalf("len(AppRules) = %d, want 2", len(cfg.AppRules))
	}

	// Follow global deletes the key
	if _, err := SaveAppRule(sqPath, &fp, "com.apple.Terminal", AppModeFollow); err != nil {
		t.Fatal(err)
	}
	cfg2, _ := ReadAppearanceSettings(tmp)
	if len(cfg2.AppRules) != 1 || cfg2.AppRules[0].BundleID != "com.tencent.xinWeChat" {
		t.Errorf("AppRules after delete = %+v, want only WeChat", cfg2.AppRules)
	}
}

func TestBuiltinThemesGalleryValid(t *testing.T) {
	themes := BuiltinThemes()
	if len(themes) < 8 {
		t.Fatalf("expected at least 8 built-in themes, got %d", len(themes))
	}
	seen := map[string]bool{}
	adj := DefaultThemeAdjustments()
	for _, bt := range themes {
		if bt.ID == "" || bt.Name == "" {
			t.Errorf("theme missing ID or Name: %+v", bt)
		}
		if seen[bt.ID] {
			t.Errorf("duplicate theme ID: %s", bt.ID)
		}
		seen[bt.ID] = true
		if _, err := BuildManagedThemeNode(bt.Light, adj); err != nil {
			t.Errorf("BuildManagedThemeNode(%s light) failed: %v", bt.ID, err)
		}
		if _, err := BuildManagedThemeNode(bt.Dark, adj); err != nil {
			t.Errorf("BuildManagedThemeNode(%s dark) failed: %v", bt.ID, err)
		}
	}
}

func TestSplitAndJoinColorAlpha(t *testing.T) {
	rgb, pct := SplitColorAlpha("#F7FFF9EF")
	if rgb != "#FFF9EF" || pct != 97 {
		t.Errorf("SplitColorAlpha(#F7FFF9EF) = (%q, %d), want (#FFF9EF, 97)", rgb, pct)
	}
	joined, err := JoinColorAlpha("#FFF9EF", 100)
	if err != nil || joined != "#FFF9EF" {
		t.Errorf("JoinColorAlpha(100) = (%q, %v), want #FFF9EF", joined, err)
	}
	joined80, err := JoinColorAlpha("#FFF9EF", 80)
	if err != nil || !strings.HasPrefix(joined80, "#CC") || len(joined80) != 9 {
		t.Errorf("JoinColorAlpha(80) = (%q, %v), want #CCFFF9EF", joined80, err)
	}
}

func TestThemeExportImportRoundTripAndValidation(t *testing.T) {
	srcTheme := FindBuiltinTheme(BaseThemeNordFrost)
	adj := DefaultThemeAdjustments()
	adj.FontFace = "PingFang SC"
	adj.FontPoint = 19
	adj.BorderHeight = 4
	adj.BorderWidth = 6
	adj.Spacing = 8
	adj.LineSpacing = 5
	adj.ShadowSize = 4
	adj.Translucency = true
	adj.CandidateListLayout = "stacked"

	raw, err := ExportManagedThemeYAML(srcTheme.Light, srcTheme.Dark, adj)
	if err != nil {
		t.Fatalf("ExportManagedThemeYAML failed: %v", err)
	}
	gotLight, gotDark, gotAdj, err := ParseImportedThemeYAML(raw)
	if err != nil {
		t.Fatalf("ParseImportedThemeYAML failed: %v", err)
	}
	if gotLight.HilitedCandidateBack != srcTheme.Light.HilitedCandidateBack {
		t.Errorf("light accent = %q, want %q", gotLight.HilitedCandidateBack, srcTheme.Light.HilitedCandidateBack)
	}
	if gotDark.BackColor != srcTheme.Dark.BackColor {
		t.Errorf("dark back = %q, want %q", gotDark.BackColor, srcTheme.Dark.BackColor)
	}
	if gotAdj.FontFace != "PingFang SC" || gotAdj.FontPoint != 19 || gotAdj.BorderWidth != 6 || gotAdj.Spacing != 8 || !gotAdj.Translucency {
		t.Errorf("imported adjustments mismatch: %+v", gotAdj)
	}

	// Reject malformed / invalid files
	badCases := [][]byte{
		[]byte(""),
		[]byte("not: [valid yaml"),
		[]byte("other_scheme:\n  back_color: 0xFFFFFF\n"),
		[]byte("squirrel_manager_light:\n  back_color: not_a_color\n"),
	}
	for i, bad := range badCases {
		if _, _, _, err := ParseImportedThemeYAML(bad); err == nil {
			t.Errorf("case %d: expected ParseImportedThemeYAML to reject invalid input", i)
		}
	}
}

func TestGeneratePalettesFromImage(t *testing.T) {
	// Create a synthetic 64x64 vibrant teal/emerald image
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{R: 28, G: 158, B: 120, A: 255})
		}
	}
	light, dark, accent := GeneratePalettesFromImage(img)
	if !strings.HasPrefix(accent, "#") || len(accent) != 7 {
		t.Fatalf("unexpected accent hex: %q", accent)
	}
	adj := DefaultThemeAdjustments()
	if _, err := BuildManagedThemeNode(light, adj); err != nil {
		t.Errorf("wallpaper light palette failed YAML build: %v", err)
	}
	if _, err := BuildManagedThemeNode(dark, adj); err != nil {
		t.Errorf("wallpaper dark palette failed YAML build: %v", err)
	}
	if light.BackColor == dark.BackColor {
		t.Errorf("expected distinct light and dark backgrounds, both were %q", light.BackColor)
	}
}

func TestResolveAppMetaSafe(t *testing.T) {
	// Should never panic for unknown or empty bundle IDs
	empty := ResolveAppMeta("")
	if empty.BundleID != "" {
		t.Errorf("expected empty meta for empty bundle ID")
	}
	missing := ResolveAppMeta("com.example.nonexistent.app.id")
	if missing.BundleID != "com.example.nonexistent.app.id" || len(missing.IconPNG) != 0 {
		t.Errorf("unexpected meta for missing app: %+v", missing)
	}
	// On macOS, Terminal should resolve cleanly with a compact 64x64 PNG (<64KB)
	term := ResolveAppMeta("com.apple.Terminal")
	t.Logf("Terminal: appPath=%q name=%q iconBytes=%d", term.AppPath, term.Name, len(term.IconPNG))
	if term.AppPath != "" && (len(term.IconPNG) == 0 || len(term.IconPNG) > 64*1024) {
		t.Errorf("unexpected Terminal IconPNG size: %d bytes", len(term.IconPNG))
	}
}

func TestDeleteAppRulePathVariants(t *testing.T) {
	for _, line := range []string{
		"app_options/com.example.App/ascii_mode: true",
		"app_options/com.example.App: {ascii_mode: true}",
		"app_options: {com.example.App: {ascii_mode: true}}",
		"app_options: {com.example.App/ascii_mode: true}",
	} {
		t.Run(line, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "squirrel.custom.yaml")
			writeFixtureFile(t, path, "patch:\n  "+line+"\n  app_options/com.example.App2/ascii_mode: false\n")
			cfg, err := ReadAppearanceSettings(dir)
			if err != nil || len(cfg.AppRules) != 2 {
				t.Fatalf("read %v %v", cfg.AppRules, err)
			}
			fp, err := SaveAppRule(path, &cfg.Fingerprint, "com.example.App", AppModeChinese)
			if err != nil {
				t.Fatal(err)
			}
			if cfg, err = ReadAppearanceSettings(dir); err != nil || cfg.AppRules[0].Mode != AppModeChinese {
				t.Fatalf("update %v %v", cfg.AppRules, err)
			}
			if _, err = SaveAppRule(path, &fp, "com.example.App", AppModeFollow); err != nil {
				t.Fatal(err)
			}
			cfg, err = ReadAppearanceSettings(dir)
			if err != nil || len(cfg.AppRules) != 1 || cfg.AppRules[0].BundleID != "com.example.App2" {
				t.Fatalf("delete %v %v", cfg.AppRules, err)
			}
		})
	}
}

func TestAppRuleDuplicateRepresentations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "squirrel.custom.yaml")
	writeFixtureFile(t, path, `patch:
  app_options/com.example.Test/ascii_mode: true
  app_options/com.example.Test: {ascii_mode: false, custom: 42}
  app_options:
    com.example.Test:
      ascii_mode: false
      inline: true
`)
	cfg, err := ReadAppearanceSettings(dir)
	if err != nil || len(cfg.AppRules) != 1 || cfg.AppRules[0].Mode != AppModeEnglish {
		t.Fatalf("inconsistent overrides: %v %v", cfg.AppRules, err)
	}
	if _, err = SaveAppRule(path, &cfg.Fingerprint, "com.example.Test", AppModeFollow); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "ascii_mode") || !strings.Contains(string(data), "inline: true") || !strings.Contains(string(data), "custom: 42") {
		t.Fatalf("unexpected delete: %s %v", data, err)
	}
}
