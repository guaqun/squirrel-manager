package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/doctor"
)

func overviewView(st *State) {
	c := ui.Current()

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 24, 24, 24), s.Gap(16)).Children(func() {
		ui.Show(func() bool { return st.Loading.Get() && !st.Loaded.Get() }, func() {
			ui.Row().Style(cardStyle, s.Padding(36, 20), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
				ui.Spinner().Label("检测中")
				ui.Text("正在检查输入法环境…").Style(mutedText)
			})
		}, func() {
			ui.Dynamic(func() {
				rep := st.Report.Get()
				renderOverviewContent(st, c, rep)
			})
		})
	})
}

func renderOverviewContent(st *State, c *ui.Context, rep doctor.Report) {
	// 1. Optional 4-step first-run onboarding card (non-modal, dismissible)
	if rep.ShowOnboarding && !st.OnboardingDismissed.Get() {
		ui.Column().Style(
			cardStyle,
			s.BorderColor(accentFg),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("快速上手").Style(cardTitle)
					ui.Text("按以下四步完成鼠须管与雾凇拼音的初始化。").Style(mutedText)
				})
				ui.Button("先跳过").Style(compactBtn).OnClick(func() {
					st.OnboardingDismissed.Set(true)
				})
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				for _, step := range rep.Onboarding {
					ui.Row().Style(subRowStyle).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(0)).Children(func() {
							badgeStyle := pillMuted
							badgeText := fmt.Sprint(step.Number)
							if step.Done {
								badgeStyle = pillSuccess
								badgeText = "✓"
							}
							ui.Text(badgeText).Style(badgeStyle)
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
								ui.Text(step.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold))
								ui.Text(step.Description).Style(mutedText)
							})
						})
						if step.Done {
							ui.Text("已完成").Style(pillSuccess)
						} else {
							switch step.Number {
							case 1:
								ui.PrimaryButton("安装鼠须管").Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
									if st.Snapshot.Peek().Squirrel.BrewPath != "" {
										st.ConfirmSquirrelInstall.Set(true)
									} else {
										st.OpenSquirrelDownloadPage(c)
									}
								})
							case 2:
								ui.Button("打开键盘设置").Style(compactBtn).OnClick(func() {
									st.OpenKeyboardSettings(c)
								})
							case 3:
								ui.PrimaryButton("前往安装雾凇").Style(compactBtn).OnClick(func() {
									st.Page.Set(PageSchemas)
								})
							case 4:
								ui.PrimaryButton("重新部署").Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
									st.RunDeploy(c)
								})
							default:
								ui.Text("待完成").Style(pillWarn)
							}
						}
					})
				}
			})

			ui.Row().Style(subRowStyle).Children(func() {
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text("从旧电脑恢复配置").Style(s.FontSize(13), s.FontWeight(s.Semibold))
					ui.Text("已有同步目录时，可一键导入配置并合并词库。").Style(mutedText)
				})
				ui.Button("去恢复").Style(compactBtn).OnClick(func() {
					st.NavigateToSync(c)
				})
			})
		})
	}

	// 2. Hero health summary card
	isHealthy := rep.ErrorCount == 0 && rep.WarnCount == 0
	ui.Column().Style(cardStyle).Children(func() {
		if isHealthy {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(14), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Box().Style(
						s.Width(40),
						s.Height(40),
						s.Radius(999),
						s.Background(successFg),
						s.Align(s.Center),
						s.Justify(s.Center),
					).Children(func() {
						ui.Text("✓").Style(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(s.Palette.AccentText))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text("输入法环境健康").Style(s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(successFg))
						ui.Text(fmt.Sprintf("%d 项检查全部通过", rep.OKCount)).Style(mutedText)
					})
				})
				if rep.GitNotice != "" {
					ui.Text("Git 安全复制").Tooltip(rep.GitNotice).Style(pillMuted)
				}
			})
		} else {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(28)).Children(func() {
					if rep.ErrorCount > 0 {
						ui.Column().Style(s.Gap(2)).Children(func() {
							ui.Text("需修复").Style(sectionHeading)
							ui.Text(fmt.Sprint(rep.ErrorCount)).Style(kpiNumber, s.TextColor(dangerFg))
						})
					}
					if rep.WarnCount > 0 {
						ui.Column().Style(s.Gap(2)).Children(func() {
							ui.Text("建议处理").Style(sectionHeading)
							ui.Text(fmt.Sprint(rep.WarnCount)).Style(kpiNumber, s.TextColor(warnFg))
						})
					}
					ui.Column().Style(s.Gap(2)).Children(func() {
						ui.Text("通过").Style(sectionHeading)
						ui.Text(fmt.Sprint(rep.OKCount)).Style(kpiNumber, s.TextColor(successFg))
					})
				})
				if rep.GitNotice != "" {
					ui.Text("Git 安全复制").Tooltip(rep.GitNotice).Style(pillMuted)
				}
			})
		}
	})

	// 3. Compact expandable health checks list (all items in one clean card; click to inspect details)
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text("环境检查").Style(cardTitle)
			ui.Text("点击任意条目查看详情").Style(mutedText)
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			for _, item := range rep.Items {
				it := item
				renderDoctorCheckRow(st, c, it)
			}
		})
	})
}

func renderDoctorCheckRow(st *State, c *ui.Context, item doctor.CheckItem) {
	pill := pillSuccess
	statusLabel := "通过"
	defaultOpen := false
	switch item.Level {
	case doctor.LevelWarn:
		pill = pillWarn
		statusLabel = "提醒"
		defaultOpen = true
	case doctor.LevelError:
		pill = pillDanger
		statusLabel = "未通过"
		defaultOpen = true
	}

	expanded := ui.NewSignal(defaultOpen)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Radius(10),
		s.Background(cardSubtleBg),
		s.Gap(6),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
			ui.Row().
				Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(0), s.Cursor(s.CursorPointer)).
				OnClick(func() { expanded.Set(!expanded.Peek()) }).
				Children(func() {
					ui.Text(statusLabel).Style(pill)
					ui.Text(item.Title).Style(s.FontSize(13), s.FontWeight(s.Medium))
				})

			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				renderDoctorActionButton(st, c, item)
				ui.Button(func() string {
					if expanded.Get() {
						return "收起"
					}
					return "详情"
				}).Style(compactBtn).OnClick(func() {
					expanded.Set(!expanded.Peek())
				})
			})
		})

		ui.Show(expanded, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(4, 0, 0, 0), s.Gap(3)).Children(func() {
				ui.Text(item.Summary).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
				if item.Detail != "" {
					ui.Text(item.Detail).Style(mutedText)
				}
			})
		})
	})
}

func renderDoctorActionButton(st *State, c *ui.Context, item doctor.CheckItem) {
	if item.ActionLabel == "" {
		return
	}
	switch item.ActionID {
	case "open_keyboard_settings":
		ui.Button(item.ActionLabel).Style(compactBtn).OnClick(func() {
			st.OpenKeyboardSettings(c)
		})
	case "check_squirrel_update":
		ui.Button(func() string {
			if st.UpdateChecking.Get() {
				return "检查中…"
			}
			return item.ActionLabel
		}).Style(compactBtn).Disabled(st.UpdateChecking).OnClick(func() {
			st.CheckSquirrelUpdate(c)
		})
	case "deploy":
		ui.PrimaryButton(func() string {
			if st.Deploying.Get() {
				return "部署中…"
			}
			return "重新部署"
		}).Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
			st.RunDeploy(c)
		})
	case "install_squirrel":
		ui.PrimaryButton(item.ActionLabel).Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
			if st.Snapshot.Peek().Squirrel.BrewPath != "" {
				st.ConfirmSquirrelInstall.Set(true)
			} else {
				st.OpenSquirrelDownloadPage(c)
			}
		})
	case "update_squirrel":
		ui.PrimaryButton(item.ActionLabel).Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
			st.ConfirmSquirrelUpgrade.Set(true)
		})
	case "open_squirrel_releases":
		ui.Button(item.ActionLabel).Style(compactBtn).OnClick(func() {
			st.OpenSquirrelDownloadPage(c)
		})
	case "install_rime_ice":
		ui.PrimaryButton(item.ActionLabel).Style(compactBtn).OnClick(func() {
			st.Page.Set(PageSchemas)
		})
	case "open_backup":
		ui.PrimaryButton(item.ActionLabel).Style(compactBtn).OnClick(func() {
			st.NavigateToSync(c)
		})
	default:
		ui.Button(item.ActionLabel).Style(compactBtn).Disabled(true).OnClick(func() {})
	}
}

func squirrelDialogs(st *State) {
	c := ui.Current()

	ui.AlertDialog(
		st.ConfirmSquirrelInstall,
		"通过 Homebrew 安装鼠须管",
		"将执行 Homebrew 安装鼠须管。安装系统输入法期间 macOS 会弹出管理员密码输入框，属于正常现象；安装完成后可能需注销重登才能在系统键盘设置中看到「鼠鬚管」。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label: "打开官方下载页",
			OnClick: func() {
				st.OpenSquirrelDownloadPage(c)
			},
		},
		ui.AlertButton{
			Label: "开始安装",
			OnClick: func() {
				st.InstallSquirrel(c)
			},
		},
	)

	ui.AlertDialog(
		st.ConfirmSquirrelUpgrade,
		"升级鼠须管",
		"升级前会自动备份当前配置，再通过 Homebrew 升级鼠须管（期间可能弹出管理员密码框），升级完成后自动重新部署。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label: "备份并升级",
			OnClick: func() {
				st.UpgradeSquirrel(c)
			},
		},
	)
}
