package app

import (
	"context"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/snapshot"
)

// View returns the root view function for mygo.WindowOptions.Content.
func View(st *State) func() {
	return func() {
		c := ui.Current()

		// Theme switching
		st.ApplyTheme(c, st.ThemeMode.Peek())
		ui.Watch(st.ThemeMode.Get, func(mode, _ int) {
			st.ApplyTheme(c, mode)
		})

		// Global keyboard shortcuts (Section 4)
		ui.Shortcut(ui.Cmd, ui.Key1, func() { st.Page.Set(PageOverview) })
		ui.Shortcut(ui.Cmd, ui.Key2, func() { st.Page.Set(PageSchemas) })
		ui.Shortcut(ui.Cmd, ui.Key3, func() { st.Page.Set(PageInput) })
		ui.Shortcut(ui.Cmd, ui.Key4, func() { st.Page.Set(PagePhrases) })
		ui.Shortcut(ui.Cmd, ui.Key5, func() { st.Page.Set(PageAppearance) })
		ui.Shortcut(ui.Cmd, ui.Key6, func() { st.Page.Set(PageAppRules) })
		ui.Shortcut(ui.Cmd, ui.Key7, func() { st.Page.Set(PageBackup) })
		ui.Shortcut(ui.Cmd, ui.KeyComma, func() { st.Page.Set(PageSettings) })
		ui.Shortcut(ui.Cmd, ui.KeyR, func() { st.Refresh(c) })
		ui.Shortcut(ui.Cmd, ui.KeyD, func() { st.RunDeploy(c) })

		// Initial fast local detection + external file watcher
		st.watchWindow(c)
		ui.OnCleanup(st.StartConfigWatcher(c))
		st.watchPage(c)

		ui.Row().Style(rootRow).Children(func() {
			sidebarPanel(st)

			ui.Column().Style(mainCol).Children(func() {
				topStatusBar(st)

				// Non-modal pending deploy banner (Section 3)
				ui.Show(func() bool { return st.PendingDeploy.Get() && !st.Deploying.Get() }, func() {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(8, 24),
						s.Background(warnBg),
						s.Align(s.Center),
						s.Justify(s.SpaceBetween),
						s.Gap(10),
					).Children(func() {
						ui.Text("配置已修改，重新部署后生效。").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(warnFg))
						ui.PrimaryButton("立即重新部署").Style(compactBtn).OnClick(func() {
							st.RunDeploy(c)
						})
					})
				})

				// 3-state deploy verification result banner (dismissible)
				ui.Show(st.HasDeployResult, func() {
					ui.Dynamic(func() {
						res := st.DeployResult.Get()
						bg, fg := successBg, successFg
						switch res.Outcome {
						case rime.DeployNoChange, rime.DeployCanceled:
							bg, fg = warnBg, warnFg
						case rime.DeployFailed:
							bg, fg = dangerBg, dangerFg
						}
						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(10, 24),
							s.Background(bg),
							s.Align(s.Center),
							s.Justify(s.SpaceBetween),
							s.Gap(12),
						).Children(func() {
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
								ui.Text(res.Message).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(fg))
								if res.Detail != "" {
									ui.Text(res.Detail).Style(s.FontSize(11), s.TextColor(fg))
								}
							})
							ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
								if res.Outcome == rime.DeployNoChange {
									ui.PrimaryButton("切到鼠须管并部署").Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
										st.SwitchToSquirrelAndDeploy(c)
									})
								}
								if res.Outcome == rime.DeployFailed {
									if rbID := st.RollbackCandidateID.Get(); rbID != "" {
										ui.PrimaryButton("一键回滚到更新前快照").Style(compactBtn).OnClick(func() {
											st.RestoreSnapshotByID(c, rbID, snapshot.RestoreOptions{})
										})
									}
								}
								if res.Outcome == rime.DeployNoChange || res.Outcome == rime.DeployFailed {
									ui.Button("查看日志").Style(compactBtn).OnClick(func() {
										st.LogTab.Set(1)
										st.LogOpen.Set(true)
									})
								}
								ui.Button("关闭").Style(compactBtn).OnClick(func() {
									st.HasDeployResult.Set(false)
								})
							})
						})
					})
				})

				// Active page body
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
					ui.DynamicOn(st.Page.Get, func(page string) {
						switch page {
						case PageSchemas:
							schemasView(st)
						case PageInput:
							inputView(st)
						case PagePhrases:
							ui.Dynamic(func() {
								if msg := st.PhraseLoadError.Get(); msg != "" {
									ui.Text(msg)
									return
								}
								if st.PhraseDoc.Get() == nil {
									ui.Text("正在读取短语…")
									return
								}
								phrasesView(st)
							})
						case PageAppearance:
							appearanceView(st)
						case PageAppRules:
							appRulesView(st)
						case PageBackup:
							ui.Dynamic(func() {
								if !st.BackupReady.Get() {
									ui.Text("正在读取备份与同步设置…")
									return
								}
								backupView(st)
							})
						case PageSettings:
							settingsView(st)
						default:
							overviewView(st)
						}
					})
				})

				bottomStatusBar(st)
			})
		})

		// Dialogs
		activityLogDialog(st)
		externalConflictDialog(st)
		patchReviewDialog(st)
		phraseDialogs(st)
		schemasDialogs(st)
		backupDialogs(st)
		squirrelDialogs(st)
	}
}

func externalConflictDialog(st *State) {
	ui.AlertDialog(
		st.ConfirmOverwrite,
		func() string {
			return fmt.Sprintf("文件 %s 已被外部修改", st.ConflictFile.Get())
		},
		"该文件在加载后被其他程序修改过。请选择重新加载外部版本，或强制覆盖写入。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label: "重新加载外部版本",
			OnClick: func() {
				st.HandleConflictReload()
			},
		},
		ui.AlertButton{
			Label:       "强制覆盖保存",
			Destructive: true,
			OnClick: func() {
				st.HandleConflictForce()
			},
		},
	)
}

func sidebarNavItem(st *State, pageID, iconText string, iconColor s.Color, title, tip string, badge func()) {
	isActive := func() bool { return st.Page.Get() == pageID }

	ui.Row().
		Style(
			navRowStyle,
			s.When(isActive, navRowSelected),
		).
		Tooltip(tip).
		OnClick(func() { st.Page.Set(pageID) }).
		Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(9), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Box().Style(
					s.Width(22),
					s.Height(22),
					s.Radius(6),
					s.Background(iconColor),
					s.Align(s.Center),
					s.Justify(s.Center),
				).Children(func() {
					ui.Text(iconText).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Hex("#ffffff")))
				})
				ui.Text(title).Style(
					s.FontSize(13),
					s.FontWeight(s.Medium),
					s.SingleLine(true),
					s.When(isActive, s.TextColor(s.Palette.AccentText)),
				)
			})
			if badge != nil {
				badge()
			}
		})
}

func sidebarPanel(st *State) {
	ui.Column().Style(sidebarCol).Children(func() {
		// Top brand header: crisp app icon + name only (version stays in footer)
		ui.Row().Style(s.Width(s.Fill), s.Padding(14, 14, 10, 14), s.Align(s.Center), s.Gap(10)).Children(func() {
			if load := st.sidebarIcon; load != nil {
				icon := ui.NewAsync(nil, func(context.Context, bool) (ui.ImageSource, error) { return load(), nil })
				ui.Image(icon.Get).Style(s.Width(28), s.Height(28), s.Radius(7))
			}
			ui.Text(rime.AppName).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
		})

		// Middle navigation
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(4, 12), s.Gap(4)).Children(func() {

			sidebarNavItem(st, PageOverview, "✓", navGreen, "总览", "总览 / 健康检查 (⌘1)", func() {
				ui.Show(func() bool {
					rep := st.Report.Get()
					return rep.ErrorCount+rep.WarnCount > 0
				}, func() {
					ui.Badge(func() string {
						rep := st.Report.Get()
						return fmt.Sprint(rep.ErrorCount + rep.WarnCount)
					}).Style(s.Dynamic(func() s.Attr {
						if st.Report.Get().ErrorCount > 0 {
							return s.Of(s.Background(s.Palette.Danger), s.TextColor(s.Palette.AccentText))
						}
						return pillWarn
					}))
				})
			})

			sidebarNavItem(st, PageSchemas, "词", navBlue, "方案与词库", "方案与词库 (⌘2)", func() {
				ui.Show(func() bool { return len(st.Snapshot.Get().Schemas) > 0 }, func() {
					ui.Badge(func() string { return fmt.Sprint(len(st.Snapshot.Get().Schemas)) })
				})
			})

			sidebarNavItem(st, PageInput, "键", navPurple, "输入设置", "输入设置 (⌘3)", nil)

			sidebarNavItem(st, PagePhrases, "语", navCyan, "我的词", "自定义短语 (⌘4)", func() {
				ui.Show(func() bool { return st.Snapshot.Get().Phrases.Count > 0 }, func() {
					ui.Badge(func() string { return fmt.Sprint(st.Snapshot.Get().Phrases.Count) })
				})
			})

			sidebarNavItem(st, PageAppearance, "颜", navAmber, "外观主题", "外观主题 (⌘5)", nil)

			sidebarNavItem(st, PageAppRules, "应", navBlue, "应用规则", "按应用默认中/英文 (⌘6)", func() {
				ui.Show(func() bool { return len(st.AppearanceCfg.Get().AppRules) > 0 }, func() {
					ui.Badge(func() string { return fmt.Sprint(len(st.AppearanceCfg.Get().AppRules)) })
				})
			})

			sidebarNavItem(st, PageBackup, "备", navIndigo, "备份与同步", "备份与同步 (⌘7)", nil)
		})

		// Bottom fixed footer: Settings + Theme + Version
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(10, 12, 12, 12),
			s.Gap(8),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(hairlineCol),
		).Children(func() {
			sidebarNavItem(st, PageSettings, "⚙", navSlate, "设置", "设置 (⌘,)", nil)

			ui.Segmented(st.ThemeMode, "自动", "浅色", "深色").FillEqually().Label("外观主题")

			ui.Row().Style(s.Width(s.Fill), s.Padding(2, 4, 0, 4), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Text("v"+rime.AppVersion).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

func topStatusBar(st *State) {
	c := ui.Current()

	ui.Column().Style(topBar).Children(func() {
		// Row 1: Page title + action buttons
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
			ui.Text(func() string {
				switch st.Page.Get() {
				case PageSchemas:
					return "方案与词库"
				case PageInput:
					return "输入设置"
				case PagePhrases:
					return "我的词"
				case PageAppearance:
					return "外观主题"
				case PageAppRules:
					return "应用规则"
				case PageBackup:
					return "备份与同步"
				case PageSettings:
					return "设置"
				default:
					return "总览"
				}
			}).Style(titleText)

			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button(func() string {
					n := len(st.Logs.Get())
					if n > 0 {
						return fmt.Sprintf("日志 (%d)", n)
					}
					return "日志"
				}).Tooltip("查看操作日志与鼠须管运行日志").Style(compactBtn).OnClick(func() {
					st.LogOpen.Set(true)
				})

				ui.Button("刷新").Tooltip("重新检测当前环境 (⌘R)").Style(compactBtn).Disabled(func() bool {
					return st.Loading.Get()
				}).OnClick(func() {
					st.Refresh(c)
				})

				ui.PrimaryButton(func() string {
					if st.Deploying.Get() {
						return "部署中…"
					}
					return "重新部署"
				}).
					Tooltip("执行 Squirrel --reload 并验证编译产物更新 (⌘D)").
					Style(compactBtn).
					Disabled(st.Deploying).
					OnClick(func() {
						st.RunDeploy(c)
					})
			})
		})

		// Row 2: Persistent status pills
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Dynamic(func() {
				snap := st.Snapshot.Get()
				if !st.Loaded.Get() {
					ui.Text("正在检测鼠须管与 Rime 环境…").Style(pillMuted)
					return
				}

				if snap.Squirrel.Installed {
					ver := snap.Squirrel.Version
					if ver == "" {
						ver = "已安装"
					} else {
						ver = "v" + ver
					}
					ui.Text("鼠须管 " + ver).Style(pillAccent)
				} else {
					ui.Text("鼠须管 未安装").Style(pillDanger)
				}

				schemaLabel := "当前方案：未检测到"
				if snap.CurrentSchemaName != "" {
					schemaLabel = "当前方案：" + snap.CurrentSchemaName
				}
				ui.Text(schemaLabel).Style(pillPurple)

				if snap.RimeIce.Installed {
					ui.Text("雾凇：" + snap.RimeIce.DisplayVersion()).Style(pillCyan)
				} else {
					ui.Text("雾凇：未安装").Style(pillWarn)
				}

				if st.PendingDeploy.Get() {
					ui.Text("待部署").Style(pillWarn)
				} else {
					switch snap.Deploy.State {
					case rime.DeployStateDeployed:
						ui.Text("已部署").Style(pillSuccess)
					case rime.DeployStatePending:
						ui.Text("待部署").Style(pillWarn)
					default:
						ui.Text("部署状态未知").Style(pillMuted)
					}
				}
			})
		})
	})
}

func bottomStatusBar(st *State) {
	c := ui.Current()
	ui.Row().Style(statusBar).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Show(func() bool { return st.Loading.Get() || st.Deploying.Get() || st.BusyMessage.Get() != "" }, func() {
				ui.Spinner().Label("执行中")
			})

			ui.Text(func() string {
				if msg := st.BusyMessage.Get(); msg != "" {
					return msg
				}
				if st.Deploying.Get() {
					if stage := st.DeployStage.Get(); stage != "" {
						return "重新部署中：" + stage
					}
					return "正在执行重新部署并验证 build/ 更新…"
				}
				if st.Loading.Get() {
					return "正在检测本地环境…"
				}
				if !st.Loaded.Get() {
					return "准备就绪"
				}
				rep := st.Report.Get()
				return fmt.Sprintf("就绪 · %d 正常 · %d 警告 · %d 错误", rep.OKCount, rep.WarnCount, rep.ErrorCount)
			}).Style(mutedText, s.SingleLine(true))
		})

		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Show(st.IsBusy, func() {
				ui.Button("查看日志").Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
					st.LogTab.Set(0)
					st.LogOpen.Set(true)
				})
				ui.Button("取消").Style(s.Padding(2, 8), s.FontSize(11), s.TextColor(s.Palette.Danger)).OnClick(func() {
					st.CancelBusy(c)
				})
			})
			ui.Show(func() bool { return st.Snapshot.Get().Paths.IsCustomRimeDir() }, func() {
				ui.Text("测试目录").Style(pillWarn)
			})
			ui.Text(func() string {
				snap := st.Snapshot.Get()
				return rime.ShortPath(snap.Paths.RimeDir, snap.Paths.HomeDir)
			}).Style(mutedText, s.SingleLine(true))
		})
	})
}

func activityLogDialog(st *State) {
	c := ui.Current()
	ui.Dialog(st.LogOpen, func(panel ui.Element) {
		panel.Label("日志").Style(s.Width(660), s.MaxHeight(540), s.Padding(20), s.Gap(12), s.Radius(12))

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text("日志").Style(s.FontSize(16), s.FontWeight(s.Semibold))
				ui.Segmented(st.LogTab, "操作日志", "鼠须管运行日志").Label("日志类型")
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Button("复制").Tooltip("复制脱敏日志到剪贴板").Style(compactBtn).OnClick(func() {
					st.CopyLogs(c)
				})
				ui.Button("导出").Tooltip("导出脱敏日志文件").Style(compactBtn).OnClick(func() {
					st.ExportLogs(c)
				})
				ui.Button("清空").Tooltip("清空操作日志列表").Style(compactBtn).OnClick(func() {
					st.Logs.Set(nil)
				})
				ui.Button("关闭").Style(compactBtn).OnClick(func() {
					st.LogOpen.Set(false)
				})
			})
		})

		ui.DynamicOn(st.LogTab.Get, func(tab int) {
			if tab == 1 {
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text(func() string {
						p := st.SquirrelLogPath.Get()
						if p == "" {
							return "未在 " + st.Paths.LogDir + " 找到鼠须管日志文件。"
						}
						return "源文件（已脱敏展示尾部）：" + rime.ShortPath(p, st.Paths.HomeDir)
					}).Style(mutedText)

					ui.ScrollView().Style(
						s.Width(s.Fill),
						s.Height(350),
						s.Padding(10),
						s.Radius(8),
						s.Background(s.Palette.Background),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					).Children(func() {
						ui.Text(func() string {
							t := st.SquirrelLogTail.Get()
							if t == "" {
								return "暂无鼠须管运行日志内容。"
							}
							return t
						}).Style(monoText, s.TextColor(s.Palette.TextMuted))
					})
				})
				return
			}

			ui.ScrollView().Style(s.Width(s.Fill), s.Height(370), s.Gap(8)).Children(func() {
				ui.Show(func() bool { return len(st.Logs.Get()) == 0 }, func() {
					ui.Text("暂无操作日志记录。").Style(mutedText)
				}, func() {
					ui.For(st.Logs, func(e LogEntry) int { return e.ID }, func(e LogEntry) {
						ui.Column().Style(
							s.Width(s.Fill),
							s.Padding(10, 12),
							s.Gap(4),
							s.Radius(8),
							s.Background(s.Palette.Surface),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
						).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
								ui.Text(e.Command).Style(monoText, s.FontWeight(s.Semibold))
								ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
									if e.Failed {
										ui.Text("失败").Style(pillDanger)
									} else {
										ui.Text("正常").Style(pillSuccess)
									}
									ui.Text(e.Time).Style(mutedText)
								})
							})
							if e.Output != "" {
								ui.Text(e.Output).Style(monoText, s.TextColor(s.Palette.TextMuted))
							}
						})
					})
				})
			})
		})
	})
}
