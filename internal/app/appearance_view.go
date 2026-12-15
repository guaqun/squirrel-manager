package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
)

func appearanceView(st *State) {
	c := ui.Current()

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 24, 24, 24), s.Gap(16)).Children(func() {
		// 1. Live Approximate Candidate Bar Preview + Primary Actions Card
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text("候选条预览").Style(cardTitle)
					ui.Show(st.AppearanceDirty, func() {
						ui.Text("未应用").Style(pillWarn)
					})
				})
				ui.Switch(st.PreviewDark, "深色").OnChange(func() {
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
					ui.Button("导入 YAML").Tooltip("从外部 YAML 主题文件导入并预览").Style(compactBtn).OnClick(func() {
						st.ImportThemeYAML(c)
					})
					ui.Button("导出 YAML").Tooltip("将当前托管主题导出为独立 YAML 文件").Style(compactBtn).OnClick(func() {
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

		// 2. Sub-section switcher (3 focused theme tabs)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Segmented(st.AppearanceTab, "主题画廊", "自定义配色", "排版细项")
			ui.Dynamic(func() {
				cfg := st.AppearanceCfg.Get()
				if cfg.UsingManaged {
					ui.Text("当前：托管主题").Style(pillSuccess)
				} else if cfg.ColorScheme != "" {
					ui.Text("当前：" + cfg.ColorScheme).Style(pillMuted)
				}
			})
		})

		// 3. Active tab content
		ui.Dynamic(func() {
			switch st.AppearanceTab.Get() {
			case 1:
				renderCustomColorTab(st)
			case 2:
				renderLayoutTab(st)
			default:
				renderThemeGalleryTab(st, c)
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
		ui.Text(fmt.Sprintf("内置主题（%d 套浅/深配对）", len(themes))).Style(cardTitle)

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

	// Independent Light/Dark user-scheme switcher (preserves user-owned themes)
	if len(cfg.UserSchemes) > 0 {
		ui.Column().Style(cardStyle).Children(func() {
			ui.Text("切回自有主题").Style(cardTitle)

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
				ui.Text("浅色主题").Style(s.FontSize(13), s.FontWeight(s.Medium))
				curLight := cfg.ColorScheme
				if curLight == "" {
					curLight = "选择浅色主题"
				}
				ui.Button(curLight + " ▾").Style(compactBtn).PopoverMenuButton(lightMenu)
			})
			ui.Row().Style(subRowStyle).Children(func() {
				ui.Text("深色主题").Style(s.FontSize(13), s.FontWeight(s.Medium))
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
	modeName := "浅色配色"
	if isDark {
		modeName = "深色配色"
	}

	ui.Column().Style(cardStyle).Children(func() {
		ui.Text("自定义配色 · " + modeName).Style(cardTitle)

		// Background opacity control (50%..100%)
		ui.Row().Style(subRowStyle).Children(func() {
			ui.Text("背景不透明度").Style(s.FontSize(13), s.FontWeight(s.Medium))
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
			ui.Text("字体与排版").Style(cardTitle)
			ui.Button("恢复默认").Style(compactBtn).OnClick(func() {
				st.ResetLayoutAdjustmentsToDefault()
			})
		})

		// Font face picker
		ui.Row().Style(subRowStyle).Children(func() {
			ui.Text("候选字体").Style(s.FontSize(13), s.FontWeight(s.Medium))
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

		stepperRow(st, "候选字号", st.DraftFontPoint, 12, 24, "pt")
		stepperRow(st, "编号字号", st.DraftLabelFontPoint, 10, 22, "pt")
		stepperRow(st, "注释字号", st.DraftCommentFontPoint, 10, 22, "pt")
		stepperRow(st, "窗口圆角", st.DraftCornerRadius, 0, 16, "px")
		stepperRow(st, "选中项圆角", st.DraftHilitedCornerRadius, 0, 16, "px")
		stepperRow(st, "边框高度", st.DraftBorderHeight, -4, 16, "px")
		stepperRow(st, "边框宽度", st.DraftBorderWidth, -4, 16, "px")
		stepperRow(st, "候选间距", st.DraftSpacing, 0, 20, "px")
		stepperRow(st, "行间距", st.DraftLineSpacing, 0, 20, "px")
		stepperRow(st, "窗口阴影", st.DraftShadowSize, 0, 12, "px")

		// Candidate layout
		ui.Row().Style(subRowStyle).Children(func() {
			ui.Text("排列方向").Style(s.FontSize(13), s.FontWeight(s.Medium))
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button("横排").Style(
					compactBtn,
					s.When(func() bool { return st.DraftLayout.Get() != "stacked" }, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
				).OnClick(func() {
					st.DraftLayout.Set("linear")
					st.AppearanceDirty.Set(true)
				})
				ui.Button("竖排").Style(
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
			ui.Text("行内拼音预览").Style(s.FontSize(13), s.FontWeight(s.Medium))
			ui.Switch(st.DraftInlinePreedit, "").OnChange(func() {
				st.AppearanceDirty.Set(true)
			})
		})

		// Translucency toggle
		ui.Row().Style(subRowStyle).Children(func() {
			ui.Text("毛玻璃半透明").Style(s.FontSize(13), s.FontWeight(s.Medium))
			ui.Switch(st.DraftTranslucency, "").OnChange(func() {
				st.AppearanceDirty.Set(true)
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
