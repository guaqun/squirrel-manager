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
				ui.Text("正在检测鼠须管、输入源与 Rime 配置目录…").Style(mutedText)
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
					ui.Text("首次上手向导").Style(cardTitle)
					ui.Text("按以下四步即可完成鼠须管与雾凇拼音的初始化（每步自动检测状态）。").Style(mutedText)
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

			// Optional step for migrating from another Mac's sync directory
			ui.Row().Style(subRowStyle).Children(func() {
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text("可选：从旧设备同步目录换机恢复").Style(s.FontSize(13), s.FontWeight(s.Semibold))
					ui.Text("如果已有其他电脑的 Rime 同步目录，可在「备份与同步」页一键导入补丁与短语并合并词库。").Style(mutedText)
				})
				ui.Button("前往换机恢复").Style(compactBtn).OnClick(func() {
					st.NavigateToSync(c)
				})
			})
		})
	}

	// 2. Git checkout notice banner (Section 2.2)
	if rep.GitNotice != "" {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(12, 16),
			s.Radius(10),
			s.Background(accentBg),
			s.Align(s.Center),
			s.Gap(10),
		).Children(func() {
			ui.Text("提示").Style(pillAccent)
			ui.Text(rep.GitNotice).Style(s.FontSize(12), s.TextColor(accentFg), s.Grow(1))
		})
	}

	// 3. Hero health summary card
	isHealthy := rep.ErrorCount == 0 && rep.WarnCount == 0
	ui.Column().Style(cardStyle).Children(func() {
		if isHealthy {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(14)).Children(func() {
				ui.Box().Style(
					s.Width(42),
					s.Height(42),
					s.Radius(999),
					s.Background(successFg),
					s.Align(s.Center),
					s.Justify(s.Center),
				).Children(func() {
					ui.Text("✓").Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(s.Palette.AccentText))
				})
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text("输入法环境健康").Style(s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(successFg))
					ui.Text("全部健康检查均已通过，鼠须管与雾凇拼音状态正常。").Style(mutedText)
				})
			})
		} else {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(28)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("错误").Style(sectionHeading)
					col := s.Palette.TextMuted
					if rep.ErrorCount > 0 {
						col = dangerFg
					}
					ui.Text(fmt.Sprint(rep.ErrorCount)).Style(kpiNumber, s.TextColor(col))
				})
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("警告").Style(sectionHeading)
					col := s.Palette.TextMuted
					if rep.WarnCount > 0 {
						col = warnFg
					}
					ui.Text(fmt.Sprint(rep.WarnCount)).Style(kpiNumber, s.TextColor(col))
				})
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("正常").Style(sectionHeading)
					ui.Text(fmt.Sprint(rep.OKCount)).Style(kpiNumber, s.TextColor(successFg))
				})
			})
		}
	})

	// 4. Individual health check cards
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		for _, item := range rep.Items {
			it := item
			renderDoctorItemCard(st, c, it)
		}
	})
}

func renderDoctorItemCard(st *State, c *ui.Context, item doctor.CheckItem) {
	pill := pillSuccess
	statusLabel := "正常"
	switch item.Level {
	case doctor.LevelWarn:
		pill = pillWarn
		statusLabel = "警告"
	case doctor.LevelError:
		pill = pillDanger
		statusLabel = "错误"
	}

	ui.Column().Style(cardStyle, s.Padding(14, 18), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(statusLabel).Style(pill)
				ui.Text(item.Title).Style(s.FontSize(14), s.FontWeight(s.Semibold))
			})

			if item.ActionLabel != "" {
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
		})

		ui.Text(item.Summary).Style(s.FontSize(13), s.TextColor(s.Palette.Text))

		if item.Detail != "" {
			ui.Text(item.Detail).Style(monoText, s.TextColor(s.Palette.TextMuted))
		}
	})
}

func squirrelDialogs(st *State) {
	c := ui.Current()

	// Pre-action explanation before Homebrew install (admin password prompt notice, Section 4)
	ui.AlertDialog(
		st.ConfirmSquirrelInstall,
		"通过 Homebrew 安装鼠须管",
		"将执行 HOMEBREW_NO_AUTO_UPDATE=1 brew install --cask squirrel-app。安装系统输入法 pkg 期间 macOS 会弹出管理员密码输入框，属于正常现象；安装完成后可能需注销重登才能在系统键盘设置中看到「鼠鬚管」。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label: "打开官方下载页",
			OnClick: func() {
				st.OpenSquirrelDownloadPage(c)
			},
		},
		ui.AlertButton{
			Label: "开始通过 Homebrew 安装",
			OnClick: func() {
				st.InstallSquirrel(c)
			},
		},
	)

	// Pre-action explanation before Homebrew upgrade
	ui.AlertDialog(
		st.ConfirmSquirrelUpgrade,
		"通过 Homebrew 升级鼠须管",
		"升级前会自动为 ~/Library/Rime 创建一份配置快照，再执行 HOMEBREW_NO_AUTO_UPDATE=1 brew upgrade --cask squirrel-app（期间可能弹出管理员密码框），升级完成后自动重新部署验证。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label: "创建快照并升级",
			OnClick: func() {
				st.UpgradeSquirrel(c)
			},
		},
	)
}
