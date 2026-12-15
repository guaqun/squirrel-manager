package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/doctor"
	"squirrel-manager/internal/snapshot"
)

func schemasView(st *State) {
	c := ui.Current()

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 24, 24, 24), s.Gap(16)).Children(func() {
		// 1. Rime-ice upstream catalog card
		ui.Dynamic(func() {
			snap := st.Snapshot.Get()
			chk := st.RimeIceCheck.Get()

			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text("雾凇拼音 (rime-ice)").Style(cardTitle)
							if snap.RimeIce.Installed {
								ui.Text(snap.RimeIce.DisplayVersion()).Style(pillCyan)
							} else {
								ui.Text("未安装").Style(pillWarn)
							}
						})
						ui.Text("安全更新，自动保留个人补丁、短语与用户词库").Style(mutedText)
					})

					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Button(func() string {
							if st.RimeIceChecking.Get() {
								return "检查中…"
							}
							return "检查更新"
						}).Style(compactBtn).Disabled(func() bool {
							return st.RimeIceChecking.Get() || st.IsBusy()
						}).OnClick(func() {
							st.CheckRimeIceUpdate(c)
						})

						btnLabel := "更新词库"
						if !snap.RimeIce.Installed {
							btnLabel = "一键安装雾凇"
						}
						ui.PrimaryButton(btnLabel).Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
							st.StartRimeIceStage(c)
						})
					})
				})

				if chk.Checked {
					if chk.HasUpdate {
						shortRemote := chk.RemoteCommit
						if len(shortRemote) > 7 {
							shortRemote = shortRemote[:7]
						}
						ui.Row().Style(subRowStyle, s.Background(accentBg)).Children(func() {
							ui.Text("发现上游新提交："+shortRemote+"（点击「更新词库」将先下载到暂存目录并展示变更清单供你确认）。").Style(s.FontSize(12), s.TextColor(accentFg))
						})
					} else {
						ui.Text("检查结果：当前已是上游最新版本。").Style(mutedText)
					}
				} else if chk.Error != "" {
					ui.Text("检查结果：" + chk.Error).Style(mutedText)
				}
			})
		})

		// Last update report card (if any)
		ui.Show(st.HasUpdateReport, func() {
			ui.Dynamic(func() {
				rep := st.LastUpdateReport.Get()
				ui.Column().Style(cardStyle, s.BorderColor(successFg)).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("本次雾凇更新报告").Style(cardTitle)
						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							if rep.SnapshotID != "" {
								snapID := rep.SnapshotID
								ui.Button("回滚到更新前快照").Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
									st.RestoreSnapshotByID(c, snapID, snapshot.RestoreOptions{})
								})
							}
							ui.Button("关闭").Style(compactBtn).OnClick(func() {
								st.HasUpdateReport.Set(false)
							})
						})
					})
					newShort := rep.NewCommit
					if len(newShort) > 7 {
						newShort = newShort[:7]
					}
					statRow("新版本", newShort+" · "+rep.NewDate)
					statRow("变更计数", fmt.Sprintf("新增 %d · 覆盖 %d · 删除 %d · 保留个人文件 %d", rep.Added, rep.Overwritten, rep.Deleted, rep.Preserved))
					statRow("更新前自动快照", rep.SnapshotID)
				})
			})
		})

		// 2. Installed schemas (enable/disable + reorder -> default.custom.yaml schema_list)
		ui.Dynamic(func() {
			snap := st.Snapshot.Get()
			enabledCount := 0
			for _, sc := range snap.Schemas {
				if sc.Enabled {
					enabledCount++
				}
			}

			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(fmt.Sprintf("已安装输入方案（%d 个，已启用 %d 个）", len(snap.Schemas), enabledCount)).Style(cardTitle)
					ui.Text("排在第一位为默认方案").Style(mutedText)
				})

				if len(snap.Schemas) == 0 {
					ui.Text("未检测到 *.schema.yaml 文件。可点击上方「一键安装雾凇」安装标准拼音方案。").Style(mutedText)
				} else {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						enabledIdx := 0
						for _, item := range snap.Schemas {
							sc := item
							myEnabledPos := -1
							if sc.Enabled {
								myEnabledPos = enabledIdx
								enabledIdx++
							}
							ui.Row().Style(subRowStyle).Children(func() {
								displayName := sc.Name
								if displayName == "" {
									displayName = sc.ID
								}
								ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0)).Tooltip(sc.ID).Children(func() {
									ui.Text(displayName).Style(s.FontSize(13), s.FontWeight(s.Semibold))
									if sc.IsCurrent {
										ui.Text("当前使用").Style(pillAccent)
									}
									if myEnabledPos == 0 {
										ui.Text("默认").Style(pillSuccess)
									}
								})

								ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
									if sc.Enabled {
										ui.Button("↑").Tooltip("上移").Style(compactBtn).Disabled(myEnabledPos <= 0).OnClick(func() {
											st.MoveSchema(c, sc.ID, -1, false)
										})
										ui.Button("↓").Tooltip("下移").Style(compactBtn).Disabled(myEnabledPos >= enabledCount-1).OnClick(func() {
											st.MoveSchema(c, sc.ID, 1, false)
										})
										ui.Button("停用").Style(compactBtn).Disabled(enabledCount <= 1).OnClick(func() {
											st.ToggleSchemaEnabled(c, sc.ID, false, false)
										})
									} else {
										ui.Button("启用").Style(compactBtn).OnClick(func() {
											st.ToggleSchemaEnabled(c, sc.ID, true, false)
										})
									}
								})
							})
						}
					})
				}
			})

			// 3. Dictionary & Lua stats (read-only)
			ds := snap.RimeIce.DictStats
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("词库与脚本构成（只读）").Style(cardTitle)
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					statRow("中文词库 (cn_dicts)", fmt.Sprintf("%d 个文件 · %s", ds.CNDictFiles, doctor.FormatBytes(ds.CNDictBytes)))
					statRow("英文词库 (en_dicts)", fmt.Sprintf("%d 个文件 · %s", ds.ENDictFiles, doctor.FormatBytes(ds.ENDictBytes)))
					statRow("OpenCC 滤镜 (opencc)", fmt.Sprintf("%d 个文件 · %s", ds.OpenCCFiles, doctor.FormatBytes(ds.OpenCCBytes)))
					statRow("Lua 扩展 (lua)", fmt.Sprintf("%d 个文件 · %s", ds.LuaFiles, doctor.FormatBytes(ds.LuaBytes)))
				})
			})
		})
	})
}

func schemasDialogs(st *State) {
	c := ui.Current()
	ui.Dialog(st.ConfirmUpdatePlan, func(panel ui.Element) {
		panel.Label("确认雾凇拼音变更计划").Style(s.Width(540), s.Padding(20), s.Gap(12), s.Radius(12))

		ui.Dynamic(func() {
			plan := st.PendingUpdatePlan.Get()
			if plan == nil {
				return
			}
			newShort := plan.NewCommit
			if len(newShort) > 7 {
				newShort = newShort[:7]
			}
			ui.Text("确认雾凇拼音变更计划").Style(s.FontSize(16), s.FontWeight(s.Semibold))
			ui.Text(fmt.Sprintf("目标提交：%s（%s）· 正式复制前会自动创建配置快照。", newShort, plan.NewDate)).Style(mutedText)

			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				if len(plan.Conflicts) > 0 {
					names := plan.Conflicts[:min(3, len(plan.Conflicts))]
					ui.Text(fmt.Sprintf("保留 %d 个本地修改或同名文件，包括 %s。请手动核对这些文件的上游变更。", len(plan.Conflicts), strings.Join(names, "、"))).Style(mutedText, s.TextColor(warnFg))
				}
				statRow("跳过内容相同的文件", fmt.Sprintf("%d 个", len(plan.Unchanged)))
				statRow("新增上游文件", fmt.Sprintf("%d 个", len(plan.Add)))
				statRow("覆盖上游文件", fmt.Sprintf("%d 个", len(plan.Overwrite)))
				statRow("删除过期上游文件", fmt.Sprintf("%d 个", len(plan.Delete)))
				statRow("受保护并保留的个人文件", fmt.Sprintf("%d 个（*.custom.yaml / 短语 / userdb / 未知文件）", len(plan.Preserved)))
			})

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").Style(compactBtn).OnClick(func() {
					st.CancelRimeIcePlan()
				})
				ui.PrimaryButton("创建快照并应用更新").Style(compactBtn).OnClick(func() {
					st.ConfirmApplyRimeIceUpdate(c)
				})
			})
		})
	})
}
