package app

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
)

type cachedAppIconUI struct {
	name string
	img  ui.ImageSource
}

var (
	appIconUIMu    sync.RWMutex
	appIconUICache = map[string]cachedAppIconUI{}
)

func resolveAppIconUI(bundleID, fallbackName string) (displayName string, img ui.ImageSource) {
	appIconUIMu.RLock()
	cached, ok := appIconUICache[bundleID]
	appIconUIMu.RUnlock()

	if !ok {
		meta := rime.ResolveAppMeta(bundleID)
		var decoded ui.ImageSource
		if len(meta.IconPNG) > 0 {
			if src, err := ui.DecodeImage(meta.IconPNG); err == nil {
				decoded = src
			}
		}
		cached = cachedAppIconUI{name: meta.Name, img: decoded}
		appIconUIMu.Lock()
		appIconUICache[bundleID] = cached
		appIconUIMu.Unlock()
	}

	displayName = fallbackName
	if cached.name != "" && (displayName == "" || displayName == bundleID) {
		displayName = cached.name
	}
	if displayName == "" {
		displayName = bundleID
	}
	return displayName, cached.img
}

func appMonogram(name, bundleID string) (string, s.Color) {
	palette := []s.Color{navBlue, navGreen, navPurple, navCyan, navAmber, navIndigo, navSlate}
	var h uint32
	for i := 0; i < len(bundleID); i++ {
		h = h*31 + uint32(bundleID[i])
	}
	col := palette[int(h)%len(palette)]

	src := strings.TrimSpace(name)
	if src == "" || src == bundleID {
		parts := strings.Split(bundleID, ".")
		src = parts[len(parts)-1]
	}
	r, _ := utf8.DecodeRuneInString(src)
	if r == utf8.RuneError || r == 0 {
		return "A", col
	}
	return strings.ToUpper(string(r)), col
}

func appearanceView(st *State) {
	c := ui.Current()

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 24, 24, 24), s.Gap(16)).Children(func() {
		// 1. Live Approximate Candidate Bar Preview + Primary Actions Card
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text("候选条实时预览").Style(cardTitle)
						ui.Show(st.AppearanceDirty, func() {
							ui.Text("有未应用草稿").Style(pillWarn)
						})
					})
					ui.Text("预览为近似效果，实际渲染由鼠须管原生窗口负责；应用前自动备份配置，永不改写自有主题。").Style(mutedText)
				})
				ui.Switch(st.PreviewDark, "预览深色").OnChange(func() {
					st.SyncColorInputsFromDraft()
				})
			})

			ui.Dynamic(func() {
				pal := st.DraftLightPalette.Get()
				if st.PreviewDark.Get() {
					pal = st.DraftDarkPalette.Get()
				}
				fontPt := float32(st.DraftFontPoint.Get())
				labelPt := float32(st.DraftLabelFontPoint.Get())
				commentPt := float32(st.DraftCommentFontPoint.Get())
				radius := float32(st.DraftCornerRadius.Get())
				hiRadius := float32(st.DraftHilitedCornerRadius.Get())
				spacing := float32(st.DraftSpacing.Get())
				lineSpacing := float32(st.DraftLineSpacing.Get())
				layout := st.DraftLayout.Get()
				inlinePreedit := st.DraftInlinePreedit.Get()

				renderCandidatePreview(pal, fontPt, labelPt, commentPt, radius, hiRadius, spacing, lineSpacing, layout, inlinePreedit)
			})

			// Quick action toolbar
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Dynamic(func() {
						wpLabel := "壁纸取色"
						if st.WallpaperExtracting.Get() {
							wpLabel = "取色中…"
						}
						ui.Button(wpLabel).Style(compactBtn).Disabled(st.WallpaperExtracting.Get()).OnClick(func() {
							st.ExtractWallpaperTheme(c)
						})
					})
					ui.Button("导入 YAML…").Style(compactBtn).OnClick(func() {
						st.ImportThemeYAML(c)
					})
					ui.Button("导出 YAML…").Style(compactBtn).OnClick(func() {
						st.ExportThemeYAML(c)
					})
				})

				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Show(st.AppearanceDirty, func() {
						ui.Button("放弃更改").Style(compactBtn).OnClick(func() {
							st.applyAppearanceToDraft(st.AppearanceCfg.Peek())
						})
					})
					ui.PrimaryButton("应用外观设置").Style(compactBtn).OnClick(func() {
						st.SaveManagedTheme(c, false)
					})
				})
			})
		})

		// 2. Sub-section switcher
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Segmented(st.AppearanceTab, "主题画廊", "自定义配色", "排版细项", "按应用规则")
			ui.Dynamic(func() {
				cfg := st.AppearanceCfg.Get()
				if cfg.UsingManaged {
					ui.Text("当前使用：鼠管家托管主题").Style(pillSuccess)
				} else if cfg.ColorScheme != "" {
					ui.Text("当前使用自有主题：" + cfg.ColorScheme).Style(pillMuted)
				}
			})
		})

		// 3. Active tab content
		ui.Dynamic(func() {
			switch st.AppearanceTab.Get() {
			case 0:
				renderThemeGalleryTab(st, c)
			case 1:
				renderCustomColorTab(st)
			case 2:
				renderLayoutTab(st)
			default:
				renderAppRulesTab(st, c)
			}
		})
	})
}

func renderThemeGalleryTab(st *State, c *ui.Context) {
	themes := rime.BuiltinThemes()
	cfg := st.AppearanceCfg.Get()
	draftID := st.DraftBaseTheme.Get()
	previewDark := st.PreviewDark.Get()

	ui.Column().Style(cardStyle).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text(fmt.Sprintf("内置主题画廊（%d 套浅/深配对）", len(themes))).Style(cardTitle)
			ui.Text("每套预设均含浅色与深色配对，支持一键应用或载入草稿继续微调配色与排版。").Style(mutedText)
		})

		// Render 2 cards per row
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			for i := 0; i < len(themes); i += 2 {
				left := themes[i]
				var right *rime.BaseTheme
				if i+1 < len(themes) {
					r := themes[i+1]
					right = &r
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					renderThemePresetCard(st, c, left, cfg, draftID, previewDark)
					if right != nil {
						renderThemePresetCard(st, c, *right, cfg, draftID, previewDark)
					} else {
						ui.Box().Style(s.Grow(1))
					}
				})
			}
		})
	})

	// Independent Light/Dark user-scheme switcher (preserves user-owned themes like band_cream)
	if len(cfg.UserSchemes) > 0 {
		ui.Column().Style(cardStyle).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("切回自有主题").Style(cardTitle)
				ui.Text("仅修改 style/color_scheme 与 style/color_scheme_dark 指向，绝不删除任何主题块。").Style(mutedText)
			})

			lightMenu := func(m *ui.Menu) {
				for _, u := range cfg.UserSchemes {
					item := u
					m.Item(item.DisplayLabel()).
						Checked(cfg.ColorScheme == item.ID).
						OnClick(func() {
							st.SwitchToUserScheme(c, "light", item.ID, false)
						})
				}
			}
			darkMenu := func(m *ui.Menu) {
				for _, u := range cfg.UserSchemes {
					item := u
					m.Item(item.DisplayLabel()).
						Checked(cfg.ColorSchemeDark == item.ID).
						OnClick(func() {
							st.SwitchToUserScheme(c, "dark", item.ID, false)
						})
				}
			}

			ui.Row().Style(subRowStyle).Children(func() {
				ui.Text("浅色自有主题 (style/color_scheme)").Style(s.FontSize(13), s.FontWeight(s.Medium))
				curLight := cfg.ColorScheme
				if curLight == "" {
					curLight = "选择浅色主题"
				}
				ui.Button(curLight + " ▾").Style(compactBtn).PopoverMenuButton(lightMenu)
			})
			ui.Row().Style(subRowStyle).Children(func() {
				ui.Text("深色自有主题 (style/color_scheme_dark)").Style(s.FontSize(13), s.FontWeight(s.Medium))
				curDark := cfg.ColorSchemeDark
				if curDark == "" {
					curDark = "选择深色主题"
				}
				ui.Button(curDark + " ▾").Style(compactBtn).PopoverMenuButton(darkMenu)
			})
		})
	}
}

func renderThemePresetCard(st *State, c *ui.Context, t rime.BaseTheme, cfg rime.AppearanceSettings, draftID string, previewDark bool) {
	pal := t.Light
	if previewDark {
		pal = t.Dark
	}
	isActive := cfg.UsingManaged && cfg.BaseThemeID == t.ID
	isDraft := draftID == t.ID

	borderStyle := s.Of(s.BorderWidth(1), s.BorderColor(cardBorderCol))
	if isDraft {
		borderStyle = s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
	}

	ui.Column().Style(
		s.Grow(1),
		s.Padding(12),
		s.Gap(8),
		s.Background(cardSubtleBg),
		s.Radius(10),
		borderStyle,
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(t.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold))
				if t.Tag != "" {
					ui.Text(t.Tag).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
			if isActive {
				ui.Text("当前生效").Style(pillSuccess)
			} else if isDraft {
				ui.Text("预览中").Style(pillWarn)
			}
		})

		// Live mini candidate bar (no static images)
		renderMiniCandidateBar(pal)

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			// Light/Dark accent swatch preview
			ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				colorDot(rime.PreviewHex(t.Light.BackColor), rime.PreviewHex(t.Light.BorderColor))
				colorDot(rime.PreviewHex(t.Light.HilitedCandidateBack), rime.PreviewHex(t.Light.BorderColor))
				colorDot(rime.PreviewHex(t.Dark.BackColor), rime.PreviewHex(t.Dark.BorderColor))
				colorDot(rime.PreviewHex(t.Dark.HilitedCandidateBack), rime.PreviewHex(t.Dark.BorderColor))
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Button("预览").Style(compactBtn).OnClick(func() {
					st.SelectPresetTheme(t.ID)
				})
				ui.PrimaryButton("一键应用").Style(compactBtn).OnClick(func() {
					st.ApplyPresetThemeImmediate(c, t.ID)
				})
			})
		})
	})
}

func renderMiniCandidateBar(p rime.ThemePalette) {
	back := s.Hex(rime.PreviewHex(p.BackColor))
	border := s.Hex(rime.PreviewHex(p.BorderColor))
	candText := s.Hex(rime.PreviewHex(p.CandidateTextColor))
	labelCol := s.Hex(rime.PreviewHex(p.LabelColor))
	hiBack := s.Hex(rime.PreviewHex(p.HilitedCandidateBack))
	hiText := s.Hex(rime.PreviewHex(p.HilitedCandidateText))
	hiLabel := s.Hex(rime.PreviewHex(p.HilitedCandidateLabel))

	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(6, 8),
		s.Gap(6),
		s.Align(s.Center),
		s.Background(back),
		s.BorderWidth(1),
		s.BorderColor(border),
		s.Radius(7),
	).Children(func() {
		ui.Row().Style(s.Padding(2, 6), s.Gap(3), s.Align(s.Center), s.Background(hiBack), s.Radius(4)).Children(func() {
			ui.Text("1").Style(s.FontSize(10), s.TextColor(hiLabel))
			ui.Text("鼠管家").Style(s.FontSize(12), s.TextColor(hiText), s.FontWeight(s.Medium))
		})
		ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
			ui.Text("2").Style(s.FontSize(10), s.TextColor(labelCol))
			ui.Text("雾凇").Style(s.FontSize(12), s.TextColor(candText))
		})
		ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
			ui.Text("3").Style(s.FontSize(10), s.TextColor(labelCol))
			ui.Text("拼音").Style(s.FontSize(12), s.TextColor(candText))
		})
	})
}

func colorDot(fillHex, borderHex string) {
	ui.Box().Style(
		s.Width(12),
		s.Height(12),
		s.Radius(6),
		s.Background(s.Hex(fillHex)),
		s.BorderWidth(1),
		s.BorderColor(s.Hex(borderHex)),
	)
}

func renderCustomColorTab(st *State) {
	isDark := st.PreviewDark.Get()
	modeName := "浅色配色 (squirrel_manager_light)"
	if isDark {
		modeName = "深色配色 (squirrel_manager_dark)"
	}

	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("自定义配色编辑器 · " + modeName).Style(cardTitle)
				ui.Text("输入标准 #RRGGBB 十六进制色值或点右侧快选色点，实时更新上方预览；保存时自动转换为鼠须管 BGR 顺序。").Style(mutedText)
			})
		})

		// Background opacity control (50%..100%)
		ui.Row().Style(subRowStyle).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("背景不透明度 (alpha)").Style(s.FontSize(13), s.FontWeight(s.Medium))
				ui.Text("与「毛玻璃 translucency」搭配使用可获得更柔和的半透明候选窗。").Style(mutedText)
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				alpha := st.ColorBackAlpha.Get()
				for _, preset := range []int{85, 92, 96, 100} {
					p := preset
					ui.Button(fmt.Sprintf("%d%%", p)).Style(
						compactBtn,
						s.When(func() bool { return st.ColorBackAlpha.Get() == p }, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
					).OnClick(func() {
						st.UpdateBackAlpha(p)
					})
				}
				ui.Button("−").Style(compactBtn).Disabled(alpha <= 50).OnClick(func() {
					st.UpdateBackAlpha(alpha - 2)
				})
				ui.Text(fmt.Sprintf("%d%%", alpha)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.Width(42))
				ui.Button("+").Style(compactBtn).Disabled(alpha >= 100).OnClick(func() {
					st.UpdateBackAlpha(alpha + 2)
				})
			})
		})

		// Color fields
		colorEditRow(st, "候选窗背景", "back", st.ColorBackInput, []string{"#FFF9EF", "#FFFFFF", "#F4FAF5", "#FDF6E3", "#2B2118", "#2C2C2E", "#1E1E2E", "#18181B"})
		colorEditRow(st, "窗口边框", "border", st.ColorBorderInput, []string{"#EAD9C2", "#D9D9DE", "#C8DFCC", "#57432C", "#48484A", "#4C566A"})
		colorEditRow(st, "选中项背景（主色）", "hilited_back", st.ColorHiliteBackInput, []string{"#FF9500", "#007AFF", "#2E8B57", "#E85D88", "#7C5CFF", "#C83E37", "#5E81AC", "#27272A"})
		colorEditRow(st, "选中项文字", "hilited_text", st.ColorHiliteTextInput, []string{"#FFFFFF", "#FFFDF9", "#18181B", "#2E3440"})
		colorEditRow(st, "候选文字", "candidate_text", st.ColorCandTextInput, []string{"#3B2F2F", "#262626", "#18181B", "#F5E9D5", "#F2F2F7", "#ECEFF4"})
		colorEditRow(st, "候选编号", "label", st.ColorLabelInput, []string{"#C0A98F", "#A6A6A6", "#84A38C", "#C7A87C", "#98989F", "#9AA5B9"})
		colorEditRow(st, "注释 / 编码文字", "comment", st.ColorCommentInput, []string{"#A68B6B", "#8E8E93", "#6B8F74", "#C7A87C", "#98989F"})
	})
}

func colorEditRow(st *State, label, field string, sig *ui.Signal[string], swatches []string) {
	ui.Row().Style(subRowStyle).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Dynamic(func() {
				hexVal := sig.Get()
				preview := "#CCCCCC"
				if norm, err := rime.NormalizeHexColor(hexVal); err == nil {
					preview = rime.PreviewHex(norm)
				}
				ui.Box().Style(
					s.Width(22),
					s.Height(22),
					s.Radius(5),
					s.Background(s.Hex(preview)),
					s.BorderWidth(1),
					s.BorderColor(cardBorderCol),
				)
			})
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.Width(130))
		})

		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			for _, sw := range swatches {
				swatchHex := sw
				ui.Button("").Style(
					s.Width(18),
					s.Height(18),
					s.Radius(9),
					s.Padding(0),
					s.Background(s.Hex(swatchHex)),
					s.BorderWidth(1),
					s.BorderColor(cardBorderCol),
				).OnClick(func() {
					sig.Set(swatchHex)
					st.UpdateActivePaletteColor(field, swatchHex)
				})
			}

			ui.TextInput(sig).
				Placeholder("#RRGGBB").
				Style(s.Width(100)).
				OnChange(func() {
					st.UpdateActivePaletteColor(field, sig.Peek())
				})
		})
	})
}

func renderLayoutTab(st *State) {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("字体、圆角与排版细项").Style(cardTitle)
				ui.Text("所有数值写入托管主题块内部，应用前可随时恢复默认。").Style(mutedText)
			})
			ui.Button("恢复默认排版").Style(compactBtn).OnClick(func() {
				st.ResetLayoutAdjustmentsToDefault()
			})
		})

		// Font face picker
		ui.Row().Style(subRowStyle).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("候选字体 (font_face)").Style(s.FontSize(13), s.FontWeight(s.Medium))
				ui.Text("留空跟随系统默认字体，也可从系统常用字体中快速选择。").Style(mutedText)
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				fontMenu := func(m *ui.Menu) {
					for _, ff := range rime.SystemFontChoices() {
						choice := ff
						title := choice
						if title == "" {
							title = "跟随系统默认"
						}
						m.Item(title).Checked(st.DraftFontFace.Peek() == choice).OnClick(func() {
							st.DraftFontFace.Set(choice)
							st.AppearanceDirty.Set(true)
						})
					}
				}
				ui.Dynamic(func() {
					cur := strings.TrimSpace(st.DraftFontFace.Get())
					if cur == "" {
						cur = "跟随系统默认"
					}
					ui.Button(cur + " ▾").Style(compactBtn).PopoverMenuButton(fontMenu)
				})
				ui.TextInput(st.DraftFontFace).
					Placeholder("自定义字体名").
					Style(s.Width(150)).
					OnChange(func() {
						st.AppearanceDirty.Set(true)
					})
			})
		})

		stepperRow(st, "候选字号 (font_point)", st.DraftFontPoint, 12, 24, "pt")
		stepperRow(st, "编号字号 (label_font_point)", st.DraftLabelFontPoint, 10, 22, "pt")
		stepperRow(st, "注释字号 (comment_font_point)", st.DraftCommentFontPoint, 10, 22, "pt")
		stepperRow(st, "窗口圆角 (corner_radius)", st.DraftCornerRadius, 0, 16, "px")
		stepperRow(st, "选中项圆角 (hilited_corner_radius)", st.DraftHilitedCornerRadius, 0, 16, "px")
		stepperRow(st, "边框高度 (border_height)", st.DraftBorderHeight, -4, 16, "px")
		stepperRow(st, "边框宽度 (border_width)", st.DraftBorderWidth, -4, 16, "px")
		stepperRow(st, "候选间距 (spacing)", st.DraftSpacing, 0, 20, "px")
		stepperRow(st, "行间距 (line_spacing)", st.DraftLineSpacing, 0, 20, "px")
		stepperRow(st, "窗口阴影 (shadow_size)", st.DraftShadowSize, 0, 12, "px")

		// Candidate layout
		ui.Row().Style(subRowStyle).Children(func() {
			ui.Text("候选排列方向 (candidate_list_layout)").Style(s.FontSize(13), s.FontWeight(s.Medium))
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button("横排 (linear)").Style(
					compactBtn,
					s.When(func() bool { return st.DraftLayout.Get() != "stacked" }, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
				).OnClick(func() {
					st.DraftLayout.Set("linear")
					st.AppearanceDirty.Set(true)
				})
				ui.Button("竖排 (stacked)").Style(
					compactBtn,
					s.When(func() bool { return st.DraftLayout.Get() == "stacked" }, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
				).OnClick(func() {
					st.DraftLayout.Set("stacked")
					st.AppearanceDirty.Set(true)
				})
			})
		})

		// Inline preedit toggle
		ui.Row().Style(subRowStyle).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("行内拼音预览 (inline_preedit)").Style(s.FontSize(13), s.FontWeight(s.Medium))
				ui.Text("开启后拼音直接显示在光标处，候选窗更紧凑。").Style(mutedText)
			})
			ui.Switch(st.DraftInlinePreedit, "").OnChange(func() {
				st.AppearanceDirty.Set(true)
			})
		})

		// Translucency toggle
		ui.Row().Style(subRowStyle).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("毛玻璃半透明 (translucency)").Style(s.FontSize(13), s.FontWeight(s.Medium))
				ui.Text("开启 macOS 原生背景模糊，建议将背景不透明度调至 85%–96%。").Style(mutedText)
			})
			ui.Switch(st.DraftTranslucency, "").OnChange(func() {
				st.AppearanceDirty.Set(true)
			})
		})
	})
}

func renderAppRulesTab(st *State, c *ui.Context) {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("按应用默认中 / 英文").Style(cardTitle)
			ui.Text("写入 squirrel.custom.yaml → app_options/<bundle_id>/ascii_mode。切到对应应用时自动切换中英文。").Style(mutedText)
		})

		// Add custom Bundle ID or pick .app
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.TextInput(st.NewAppBundleID).
				Placeholder("输入 Bundle ID，例如 com.apple.Terminal").
				Label("Bundle ID").
				Style(s.Grow(1))

			ui.Button("选择 .app…").Style(compactBtn).OnClick(func() {
				st.PickAppForRule(c)
			})

			ui.Segmented(st.NewAppMode, "默认英文", "默认中文").Label("默认模式")

			ui.PrimaryButton("添加规则").Style(compactBtn).OnClick(func() {
				bid := strings.TrimSpace(st.NewAppBundleID.Peek())
				if bid == "" {
					c.Toast("请输入或选择一个应用的 Bundle ID")
					return
				}
				mode := rime.AppModeEnglish
				if st.NewAppMode.Peek() == 1 {
					mode = rime.AppModeChinese
				}
				st.SaveAppRule(c, bid, mode, false)
				st.NewAppBundleID.Set("")
			})
		})

		// Quick preset apps row
		ui.Text("常用应用快捷配置").Style(sectionHeading)
		ui.Dynamic(func() {
			cfg := st.AppearanceCfg.Get()
			ruleByID := map[string]rime.AppOptionMode{}
			for _, r := range cfg.AppRules {
				ruleByID[r.BundleID] = r.Mode
			}

			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for _, pa := range rime.PresetApps() {
					preset := pa
					curMode, has := ruleByID[preset.BundleID]
					if !has {
						curMode = rime.AppModeFollow
					}
					renderAppRuleRow(st, c, preset.Name, preset.BundleID, curMode)
				}

				presetSet := map[string]struct{}{}
				for _, pa := range rime.PresetApps() {
					presetSet[pa.BundleID] = struct{}{}
				}
				for _, r := range cfg.AppRules {
					if _, ok := presetSet[r.BundleID]; ok {
						continue
					}
					renderAppRuleRow(st, c, r.AppName, r.BundleID, r.Mode)
				}
			})
		})
	})
}

func renderCandidatePreview(p rime.ThemePalette, fontPt, labelPt, commentPt, radius, hiRadius, spacing, lineSpacing float32, layout string, inlinePreedit bool) {
	candidates := []struct {
		Num     string
		Word    string
		Comment string
	}{
		{"1", "鼠管家", ""},
		{"2", "鼠须管", "shǔ"},
		{"3", "雾凇", ""},
		{"4", "拼音", ""},
		{"5", "配置", ""},
	}

	back := s.Hex(rime.PreviewHex(p.BackColor))
	border := s.Hex(rime.PreviewHex(p.BorderColor))
	candText := s.Hex(rime.PreviewHex(p.CandidateTextColor))
	labelCol := s.Hex(rime.PreviewHex(p.LabelColor))
	commentCol := s.Hex(rime.PreviewHex(p.CommentTextColor))
	textCol := s.Hex(rime.PreviewHex(p.TextColor))
	hiTextCol := s.Hex(rime.PreviewHex(p.HilitedTextColor))
	hiBack := s.Hex(rime.PreviewHex(p.HilitedCandidateBack))
	hiText := s.Hex(rime.PreviewHex(p.HilitedCandidateText))
	hiLabel := s.Hex(rime.PreviewHex(p.HilitedCandidateLabel))

	itemGap := float32(6) + spacing*0.5
	rowGap := float32(4) + lineSpacing*0.5
	if hiRadius > radius {
		hiRadius = radius
	}

	ui.Row().Style(s.Width(s.Fill), s.Padding(12), s.Justify(s.Center), s.Background(cardSubtleBg), s.Radius(10)).Children(func() {
		ui.Column().Style(
			s.Padding(10, 14),
			s.Gap(8),
			s.Background(back),
			s.BorderWidth(1),
			s.BorderColor(border),
			s.Radius(radius),
		).Children(func() {
			if !inlinePreedit {
				ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
					ui.Text("shu'guan'jia").Style(s.FontSize(fontPt-1), s.TextColor(hiTextCol), s.FontWeight(s.Medium))
					ui.Text("|").Style(s.FontSize(fontPt-1), s.TextColor(textCol))
				})
			}

			renderItem := func(idx int, num, word, comment string) {
				if idx == 0 {
					ui.Row().Style(
						s.Padding(4, 9),
						s.Gap(4),
						s.Align(s.Center),
						s.Background(hiBack),
						s.Radius(hiRadius),
					).Children(func() {
						ui.Text(num + ".").Style(s.FontSize(labelPt), s.TextColor(hiLabel))
						ui.Text(word).Style(s.FontSize(fontPt), s.TextColor(hiText), s.FontWeight(s.Medium))
					})
				} else {
					ui.Row().Style(s.Padding(4, 6), s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Text(num + ".").Style(s.FontSize(labelPt), s.TextColor(labelCol))
						ui.Text(word).Style(s.FontSize(fontPt), s.TextColor(candText))
						if comment != "" {
							ui.Text(comment).Style(s.FontSize(commentPt-2), s.TextColor(commentCol))
						}
					})
				}
			}

			if layout == "stacked" {
				ui.Column().Style(s.Gap(rowGap)).Children(func() {
					for i, cand := range candidates {
						renderItem(i, cand.Num, cand.Word, cand.Comment)
					}
				})
			} else {
				ui.Row().Style(s.Gap(itemGap), s.Align(s.Center)).Children(func() {
					for i, cand := range candidates {
						renderItem(i, cand.Num, cand.Word, cand.Comment)
					}
				})
			}
		})
	})
}

func stepperRow(st *State, label string, sig *ui.Signal[int], minV, maxV int, unit string) {
	ui.Row().Style(subRowStyle).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium))
		ui.Dynamic(func() {
			v := sig.Get()
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button("−").Style(compactBtn).Disabled(v <= minV).OnClick(func() {
					if v > minV {
						sig.Set(v - 1)
						st.AppearanceDirty.Set(true)
					}
				})
				ui.Text(fmt.Sprintf("%d %s", v, unit)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.Width(52))
				ui.Button("+").Style(compactBtn).Disabled(v >= maxV).OnClick(func() {
					if v < maxV {
						sig.Set(v + 1)
						st.AppearanceDirty.Set(true)
					}
				})
			})
		})
	})
}

func renderAppRuleRow(st *State, c *ui.Context, name, bundleID string, curMode rime.AppOptionMode) {
	displayName, iconImg := resolveAppIconUI(bundleID, name)

	ui.Row().Style(subRowStyle).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1)).Children(func() {
			if iconImg != nil {
				src := iconImg
				ui.Image(func() ui.ImageSource { return src }).Style(s.Width(32), s.Height(32), s.Radius(7))
			} else {
				ch, bg := appMonogram(displayName, bundleID)
				ui.Row().Style(
					s.Width(32),
					s.Height(32),
					s.Radius(7),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Background(bg),
				).Children(func() {
					ui.Text(ch).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
				})
			}

			ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
				ui.Text(displayName).Style(s.FontSize(13), s.FontWeight(s.Medium))
				if displayName != bundleID {
					ui.Text(bundleID).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				}
			})
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			modeBtn := func(title string, mode rime.AppOptionMode) {
				active := curMode == mode
				ui.Button(title).Style(
					compactBtn,
					s.When(func() bool { return active }, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
				).OnClick(func() {
					if curMode == mode {
						return
					}
					st.SaveAppRule(c, bundleID, mode, false)
				})
			}
			modeBtn("默认英文", rime.AppModeEnglish)
			modeBtn("默认中文", rime.AppModeChinese)
			modeBtn("跟随全局", rime.AppModeFollow)
		})
	})
}
