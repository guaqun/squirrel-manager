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
		// 1. Live Approximate Candidate Bar Preview Card
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("候选条近似预览").Style(cardTitle)
					ui.Text("预览为近似效果，实际渲染由鼠须管原生窗口负责；浅色与深色会随 macOS 外观自动切换。").Style(mutedText)
				})
				ui.Switch(st.PreviewDark, "预览深色")
			})

			ui.Dynamic(func() {
				theme := rime.FindBuiltinTheme(st.DraftBaseTheme.Get())
				pal := theme.Light
				if st.PreviewDark.Get() {
					pal = theme.Dark
				}
				fontPt := float32(st.DraftFontPoint.Get())
				labelPt := float32(st.DraftLabelFontPoint.Get())
				radius := float32(st.DraftCornerRadius.Get())
				layout := st.DraftLayout.Get()
				inlinePreedit := st.DraftInlinePreedit.Get()

				renderCandidatePreview(pal, fontPt, labelPt, radius, layout, inlinePreedit)
			})
		})

		// 2. Theme & Layout Controls Card
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Text("主题与排版").Style(cardTitle)
						ui.Show(st.AppearanceDirty, func() {
							ui.Text("有未应用草稿").Style(pillWarn)
						})
					})
					ui.Text("应用仅管理 squirrel_manager_light / dark 两个托管主题块，保留完整圆角/边距/半透明色值，绝不修改或删除你的自有主题。").Style(mutedText)
				})

				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Show(st.AppearanceDirty, func() {
						ui.Button("还原").Style(compactBtn).OnClick(func() {
							st.applyAppearanceToDraft(st.AppearanceCfg.Peek())
						})
					})
					ui.PrimaryButton("应用外观设置").Style(compactBtn).OnClick(func() {
						st.SaveManagedTheme(c, false)
					})
				})
			})

			// Base theme picker
			ui.Row().Style(subRowStyle).Children(func() {
				ui.Text("内置基底主题").Style(s.FontSize(13), s.FontWeight(s.Medium))
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					for _, bt := range rime.BuiltinThemes() {
						t := bt
						ui.Button(t.Name).Style(
							compactBtn,
							s.When(func() bool { return st.DraftBaseTheme.Get() == t.ID }, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
						).OnClick(func() {
							st.DraftBaseTheme.Set(t.ID)
							st.AppearanceDirty.Set(true)
						})
					}
				})
			})

			// Font size stepper (12..24)
			stepperRow(st, "候选字号 (font_point)", st.DraftFontPoint, 12, 24, "pt")
			// Label font size stepper (10..22)
			stepperRow(st, "编号字号 (label_font_point)", st.DraftLabelFontPoint, 10, 22, "pt")
			// Corner radius stepper (0..16)
			stepperRow(st, "窗口圆角 (corner_radius)", st.DraftCornerRadius, 0, 16, "px")

			// Layout linear / stacked
			ui.Row().Style(subRowStyle).Children(func() {
				ui.Text("候选排列方向").Style(s.FontSize(13), s.FontWeight(s.Medium))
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

			// Switch back to existing user theme (independent Light & Dark selectors, P0-4)
			ui.Dynamic(func() {
				cfg := st.AppearanceCfg.Get()
				if len(cfg.UserSchemes) == 0 {
					return
				}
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
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Row().Style(subRowStyle).Children(func() {
						ui.Column().Style(s.Gap(2)).Children(func() {
							ui.Text("浅色自有主题 (style/color_scheme)").Style(s.FontSize(13), s.FontWeight(s.Medium))
							ui.Text("仅修改浅色主题指向，不影响深色配对，也不删除任何主题块。").Style(mutedText)
						})
						curLight := cfg.ColorScheme
						if curLight == "" {
							curLight = "选择浅色主题"
						}
						ui.Button(curLight + " ▾").Style(compactBtn).PopoverMenuButton(lightMenu)
					})

					ui.Row().Style(subRowStyle).Children(func() {
						ui.Column().Style(s.Gap(2)).Children(func() {
							ui.Text("深色自有主题 (style/color_scheme_dark)").Style(s.FontSize(13), s.FontWeight(s.Medium))
							ui.Text("仅修改深色主题指向，不影响浅色配对。").Style(mutedText)
						})
						curDark := cfg.ColorSchemeDark
						if curDark == "" {
							curDark = "选择深色主题"
						}
						ui.Button(curDark + " ▾").Style(compactBtn).PopoverMenuButton(darkMenu)
					})
				})
			})
		})

		// 3. Per-App Default English/Chinese Rules Card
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

					// Show any extra custom rules not in presets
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
	})
}

func renderCandidatePreview(p rime.ThemePalette, fontPt, labelPt, radius float32, layout string, inlinePreedit bool) {
	candidates := []struct {
		Num  string
		Word string
	}{
		{"1", "鼠管家"},
		{"2", "鼠须管"},
		{"3", "雾凇"},
		{"4", "拼音"},
		{"5", "配置"},
	}

	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(20),
		s.Radius(10),
		s.Background(cardSubtleBg),
		s.Justify(s.Center),
		s.Align(s.Center),
	).Children(func() {
		ui.Column().Style(
			s.Padding(10, 14),
			s.Gap(8),
			s.Radius(radius),
			s.Background(s.Hex(rime.PreviewHex(p.BackColor))),
			s.BorderWidth(1),
			s.BorderColor(s.Hex(rime.PreviewHex(p.BorderColor))),
		).Children(func() {
			if !inlinePreedit {
				ui.Text("shu guan jia").Style(
					s.FontSize(fontPt*0.85),
					s.TextColor(s.Hex(rime.PreviewHex(p.HilitedTextColor))),
				)
			}

			renderItems := func() {
				for i, cand := range candidates {
					isFirst := i == 0
					itemBg := s.Hex(rime.PreviewHex(p.BackColor))
					wordCol := s.Hex(rime.PreviewHex(p.CandidateTextColor))
					numCol := s.Hex(rime.PreviewHex(p.LabelColor))
					if isFirst {
						itemBg = s.Hex(rime.PreviewHex(p.HilitedCandidateBack))
						wordCol = s.Hex(rime.PreviewHex(p.HilitedCandidateText))
						numCol = s.Hex(rime.PreviewHex(p.HilitedCandidateLabel))
					}
					ui.Row().Style(
						s.Padding(3, 8),
						s.Radius(radius*0.6),
						s.Background(itemBg),
						s.Align(s.Center),
						s.Gap(4),
					).Children(func() {
						ui.Text(cand.Num + ".").Style(s.FontSize(labelPt), s.TextColor(numCol))
						ui.Text(cand.Word).Style(s.FontSize(fontPt), s.TextColor(wordCol))
					})
				}
			}

			if layout == "stacked" {
				ui.Column().Style(s.Gap(4)).Children(renderItems)
			} else {
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(renderItems)
			}
		})
	})
}

func stepperRow(st *State, label string, sig *ui.Signal[int], minVal, maxVal int, unit string) {
	ui.Row().Style(subRowStyle).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium))
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button("−").Style(compactBtn, s.MinWidth(30)).Disabled(func() bool {
				return sig.Get() <= minVal
			}).OnClick(func() {
				if v := sig.Peek(); v > minVal {
					sig.Set(v - 1)
					st.AppearanceDirty.Set(true)
				}
			})
			ui.Text(func() string {
				return fmt.Sprintf("%d %s", sig.Get(), unit)
			}).Style(monoText, s.MinWidth(52))
			ui.Button("+").Style(compactBtn, s.MinWidth(30)).Disabled(func() bool {
				return sig.Get() >= maxVal
			}).OnClick(func() {
				if v := sig.Peek(); v < maxVal {
					sig.Set(v + 1)
					st.AppearanceDirty.Set(true)
				}
			})
		})
	})
}

func renderAppRuleRow(st *State, c *ui.Context, name, bundleID string, curMode rime.AppOptionMode) {
	bid := bundleID
	modeBtn := func(label string, target rime.AppOptionMode) {
		active := curMode == target
		stStyle := compactBtn
		if active {
			switch target {
			case rime.AppModeEnglish:
				stStyle = s.Of(compactBtn, s.Background(accentBg), s.TextColor(accentFg))
			case rime.AppModeChinese:
				stStyle = s.Of(compactBtn, s.Background(successBg), s.TextColor(successFg))
			default:
				stStyle = s.Of(compactBtn, s.Background(s.Palette.SurfaceHover))
			}
		}
		ui.Button(label).Style(stStyle).OnClick(func() {
			if curMode == target {
				return
			}
			st.SaveAppRule(c, bid, target, false)
		})
	}

	ui.Row().Style(subRowStyle).Children(func() {
		ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(name).Style(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true))
			if name != bid {
				ui.Text(bid).Style(monoText, s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
			modeBtn("默认英文", rime.AppModeEnglish)
			modeBtn("默认中文", rime.AppModeChinese)
			modeBtn("跟随全局", rime.AppModeFollow)
		})
	})
}
