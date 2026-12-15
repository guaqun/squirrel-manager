package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/doctor"
	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/snapshot"
)

func backupView(st *State) {
	c := ui.Current()

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 24, 24, 24), s.Gap(16)).Children(func() {
		// 1. Sync State Machine Card (Local w/ cloud dir suggestions | S3 | WebDAV)
		ui.Dynamic(func() {
			snap := st.Snapshot.Get()
			dirty := st.SyncDirty.Get()
			stepMsg := st.SyncStepStatus.Get()
			mode := st.SyncBackendMode.Get()

			ui.Column().Style(
				cardStyle,
				s.When(st.SyncCardHighlight, s.Of(s.BorderWidth(2), s.BorderColor(accentFg))),
			).Children(func() {
				// Header row: status pills + single primary action button
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text("词库同步").Style(cardTitle)
							if !snap.Sync.Configured {
								ui.Text("未启用").Style(pillWarn)
							} else if !snap.Sync.HasSynced {
								ui.Text("待首次同步").Style(pillWarn)
							} else {
								ui.Text("已同步").Style(pillSuccess)
							}
							if dirty {
								ui.Text("未保存").Style(pillWarn)
							}
						})
						ui.Text("个人词频自动双向合并，配置单向备份").Style(mutedText)
					})

					ui.Button("同步历史").Style(compactBtn).OnClick(func() { st.showSyncHistory(c) })
					if !snap.Sync.Configured {
						ui.PrimaryButton("启用同步").
							Tooltip("一键完成：保存配置 → 自动快照 → 写入 installation.yaml → 首次同步并验证").
							Style(compactBtn).
							Disabled(st.IsBusy).
							OnClick(func() {
								st.EnableOrSaveAndSync(c, false)
							})
					} else if dirty {
						ui.PrimaryButton("保存并同步").
							Tooltip("自动快照 → 保存修改的同步设置 → 立即同步并验证").
							Style(compactBtn).
							Disabled(st.IsBusy).
							OnClick(func() {
								st.EnableOrSaveAndSync(c, false)
							})
					} else if !snap.Sync.HasSynced {
						ui.PrimaryButton("立即同步").
							Tooltip("执行首次同步并验证同步目录更新").
							Style(compactBtn).
							Disabled(st.IsBusy).
							OnClick(func() {
								st.RunSync(c)
							})
					} else {
						ui.Button("立即同步").
							Tooltip("执行词库同步并验证更新").
							Style(compactBtn).
							Disabled(st.IsBusy).
							OnClick(func() {
								st.RunSync(c)
							})
					}
				})

				// Live step progress
				if stepMsg != "" {
					ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Radius(10), s.Background(accentBg), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Spinner().Label("同步中")
						ui.Text(stepMsg).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(accentFg))
					})
				}

				// Sync result banner
				ui.Show(st.HasSyncResult, func() {
					ui.Dynamic(func() {
						res := st.SyncResult.Get()
						bg, fg := successBg, successFg
						if res.Outcome == rime.SyncNoChange || res.Outcome == rime.SyncCanceled {
							bg, fg = warnBg, warnFg
						} else if res.Outcome == rime.SyncFailed {
							bg, fg = dangerBg, dangerFg
						}
						ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Radius(10), s.Background(bg), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
								ui.Text(res.Message).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(fg))
								if res.Detail != "" {
									ui.Text(res.Detail).Style(s.FontSize(11), s.TextColor(fg))
								}
							})
							ui.Button("关闭").Style(compactBtn).OnClick(func() { st.HasSyncResult.Set(false) })
						})
					})
				})

				// State-specific body
				if !snap.Sync.Configured {
					// State A: Unconfigured -> choose transport (Local / S3 / WebDAV) + fill form
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
						ui.Text("同步方式").Style(s.FontSize(12), s.FontWeight(s.Medium))
						ui.Segmented(st.SyncBackendMode, "本地目录 / 网盘", "S3 (R2/OSS/MinIO)", "WebDAV").Label("同步方式")
					})

					renderSyncBackendForm(st, c, mode, false)
				} else {
					// State B / C: Configured
					if !snap.Sync.HasSynced {
						ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Radius(10), s.Background(warnBg), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text("提示").Style(pillWarn)
							ui.Text("同步配置已保存，点击右上角「立即同步」完成首次同步后，总览页警告将消除。").Style(s.FontSize(12), s.TextColor(warnFg), s.Grow(1))
						})
					}

					modeLabel := "本地目录"
					if mode == 1 {
						modeLabel = "S3 · " + st.S3Bucket.Get()
					} else if mode == 2 {
						modeLabel = "WebDAV · " + st.WebDAVURL.Get()
					}
					statRow("同步方式", modeLabel)
					if mode == 0 {
						statRow("同步目录", rime.ShortPath(snap.Sync.SyncDir, snap.Paths.HomeDir))
					}
					if snap.Sync.HasSynced {
						statRow("上次同步", snap.Sync.LastSyncTime.Format("2006-01-02 15:04"))
					}

					// Scheduled auto-sync (macOS launchd, zero resident RAM)
					renderScheduledSyncRow(st, c)

					// Collapsible settings
					ui.Collapsible("修改同步设置", st.SyncAdvancedOpen, func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(8, 0, 0, 0), s.Gap(10)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
								ui.Text("同步方式").Style(s.FontSize(12), s.FontWeight(s.Medium))
								ui.Segmented(st.SyncBackendMode, "本地目录 / 网盘", "S3 (R2/OSS/MinIO)", "WebDAV").
									OnChange(func() { st.SyncDirty.Set(true) }).
									Label("同步方式")
							})

							renderSyncBackendForm(st, c, st.SyncBackendMode.Get(), true)

							ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
								ui.Text("设备标识 (installation_id，已有标识建议保持不变)").Style(s.FontSize(12), s.FontWeight(s.Medium))
								ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
									ui.TextInput(st.SyncIDInput).
										Placeholder("例如：my-macbook").
										OnChange(func() { st.SyncDirty.Set(true) }).
										Label("设备标识").
										Style(s.Grow(1))
									ui.PrimaryButton("保存并同步").Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
										st.EnableOrSaveAndSync(c, false)
									})
								})
							})
						})
					}).Style(s.Width(s.Fill))
				}
			})
		})

		// 1.5 Cross-device migration restore (from other devices in sync_dir)
		ui.Dynamic(func() {
			devs := st.OtherSyncDevices.Get()
			if len(devs) == 0 {
				return
			}
			ui.Column().Style(cardStyle).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("换机恢复（从其他设备同步目录导入配置）").Style(cardTitle)
					ui.Text("Rime 同步会自动合并用户词库，但个人补丁与自定义短语需手动导入。恢复前会自动备份当前配置。").Style(mutedText)
				})
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					for _, item := range devs {
						dev := item
						ui.Row().Style(subRowStyle).Children(func() {
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
								ui.Text(fmt.Sprintf("设备备份 · %d 个配置文件", len(dev.ConfigFiles))).Style(s.FontSize(13), s.FontWeight(s.Semibold))
								ui.Text("最近更新：" + dev.LastMod.Format("2006-01-02 15:04")).Style(mutedText)
							})
							ui.PrimaryButton("导入配置并部署").Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
								st.PendingRestoreSyncDev.Set(dev)
								st.ConfirmRestoreSyncDev.Set(true)
							})
						})
					}
				})
			})
		})

		// 2. Snapshots & Rollback card
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text("快照与回滚").Style(cardTitle)
					ui.Text("配置快照保存设置与短语，完整快照额外包含个人词频").Style(mutedText)
				})

				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Button("新建配置快照").Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
						st.CreateSnapshot(c, snapshot.TypeConfig, "手动配置快照")
					})
					ui.Button("新建完整快照").Tooltip("备份配置并包含用户词库（*.userdb）").Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
						st.ConfirmFullSnapshot.Set(true)
					})
				})
			})

			ui.Text(func() string {
				snaps, keep := st.Snapshots.Get(), st.SnapshotKeepCount.Get()
				var total, reclaim int64
				for i, sp := range snaps {
					total += sp.TotalBytes
					if i >= keep {
						reclaim += sp.TotalBytes
					}
				}
				text := fmt.Sprintf("共 %d 份 · 备份文件总大小 %s", len(snaps), doctor.FormatBytes(total))
				if len(snaps) > keep {
					text += fmt.Sprintf(" · 可清理 %d 份（约 %s）", len(snaps)-keep, doctor.FormatBytes(reclaim))
				}
				return text
			}).Style(mutedText)

			// Retention policy row
			ui.Row().Style(subRowStyle).Children(func() {
				ui.Text("自动清理旧快照").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Button("−").Style(compactBtn).Disabled(func() bool { return st.SnapshotKeepCount.Get() <= 3 }).OnClick(func() {
						if v := st.SnapshotKeepCount.Peek(); v > 3 {
							st.SnapshotKeepCount.Set(v - 1)
						}
					})
					ui.Text(func() string { return fmt.Sprintf("保留最近 %d 份", st.SnapshotKeepCount.Get()) }).Style(monoText)
					ui.Button("+").Style(compactBtn).Disabled(func() bool { return st.SnapshotKeepCount.Get() >= 50 }).OnClick(func() {
						if v := st.SnapshotKeepCount.Peek(); v < 50 {
							st.SnapshotKeepCount.Set(v + 1)
						}
					})
					ui.Button("立即清理").Style(compactBtn).Disabled(func() bool { return st.IsBusy() || len(st.Snapshots.Get()) <= st.SnapshotKeepCount.Get() }).OnClick(func() {
						st.PruneSnapshots(c)
					})
				})
			})

			// Snapshot list
			ui.Dynamic(func() {
				snaps := st.Snapshots.Get()
				if len(snaps) == 0 {
					ui.Text("暂无快照。执行雾凇更新、鼠须管升级或手动点击上方按钮后，快照会显示在这里。").Style(mutedText)
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					for _, item := range snaps {
						sp := item
						ui.Row().Style(subRowStyle).Children(func() {
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
								ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
									ui.Text(sp.CreatedAt.Format("2006-01-02 15:04:05")).Style(s.FontSize(13), s.FontWeight(s.Semibold))
									if sp.Type == snapshot.TypeFull {
										ui.Text("完整快照").Style(pillPurple)
									} else {
										ui.Text("配置快照").Style(pillAccent)
									}
									if sp.Trigger == snapshot.TriggerAuto {
										ui.Text("自动").Style(pillMuted)
									} else {
										ui.Text("手动").Style(pillSuccess)
									}
									ui.Text(sp.Reason).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								})
								detail := fmt.Sprintf("%d 个文件 · %s", sp.FileCount, doctor.FormatBytes(sp.TotalBytes))
								ui.Text(detail).Style(mutedText)
							})

							ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
								ui.Button("详情").Style(compactBtn).OnClick(func() {
									st.openSnapshotDetails(c, sp.ID)
								})
								ui.Button("对比与恢复").Tooltip("对比当前配置或其他快照，确认后恢复").Style(compactBtn).Disabled(st.IsBusy).OnClick(func() {
									st.PendingRestoreSnap.Set(sp)
									st.RestoreIncludeUserDB.Set(false)
									st.compareSnapshot(c, snapshot.Info{})
									st.ConfirmRestoreSnapshot.Set(true)
								})
								ui.Button("删除").Style(compactBtn, s.TextColor(s.Palette.Danger)).Disabled(st.IsBusy).OnClick(func() {
									st.PendingDeleteSnap.Set(sp)
									st.ConfirmDeleteSnapshot.Set(true)
								})
							})
						})
					}
				})
			})
		})
	})
}

func renderSyncBackendForm(st *State, c *ui.Context, mode int, markDirtyOnChange bool) {
	onEdit := func() {
		if markDirtyOnChange {
			st.SyncDirty.Set(true)
		}
	}

	switch mode {
	case 1: // S3
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Text("兼容 Cloudflare R2、阿里云 OSS、腾讯云 COS、MinIO 与 AWS S3。凭证仅存入 macOS 钥匙串，不落明文。").Style(mutedText)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.TextInput(st.S3Endpoint).Placeholder("Endpoint，如 xxx.r2.cloudflarestorage.com").OnChange(onEdit).Label("Endpoint").Style(s.Grow(2))
				ui.TextInput(st.S3Region).Placeholder("Region，如 auto").OnChange(onEdit).Label("Region").Style(s.Grow(1))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.TextInput(st.S3Bucket).Placeholder("Bucket 名称").OnChange(onEdit).Label("Bucket").Style(s.Grow(1))
				ui.TextInput(st.S3Prefix).Placeholder("目录前缀，默认 rime-sync").OnChange(onEdit).Label("Prefix").Style(s.Grow(1))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.TextInput(st.S3AccessKey).Placeholder("Access Key ID（存钥匙串）").OnChange(onEdit).Label("Access Key").Style(s.Grow(1))
				ui.TextInput(st.S3SecretKey).Placeholder("Secret Access Key（存钥匙串）").OnChange(onEdit).Label("Secret Key").Style(s.Grow(1))
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Switch(st.S3UseSSL, "使用 HTTPS (SSL)").OnChange(onEdit)
				ui.Button(func() string {
					if st.TestingConnection.Get() {
						return "测试中…"
					}
					return "测试连接"
				}).Style(compactBtn).Disabled(st.TestingConnection).OnClick(func() {
					st.TestSyncBackendConnection(c)
				})
			})
		})

	case 2: // WebDAV
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Text("标准 WebDAV 协议（支持坚果云 WebDAV、Nextcloud、自建 NAS 等）。密码仅存入 macOS 钥匙串，不落明文。").Style(mutedText)
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.TextInput(st.WebDAVURL).Placeholder("WebDAV 地址，如 https://dav.jianguoyun.com/dav/").OnChange(onEdit).Label("WebDAV URL").Style(s.Grow(2))
				ui.TextInput(st.WebDAVPrefix).Placeholder("子目录，默认 rime-sync").OnChange(onEdit).Label("子目录").Style(s.Grow(1))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.TextInput(st.WebDAVUser).Placeholder("用户名（存钥匙串）").OnChange(onEdit).Label("用户名").Style(s.Grow(1))
				ui.TextInput(st.WebDAVPass).Placeholder("应用密码（存钥匙串）").OnChange(onEdit).Label("密码").Style(s.Grow(1))
			})
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
				ui.Button(func() string {
					if st.TestingConnection.Get() {
						return "测试中…"
					}
					return "测试连接"
				}).Style(compactBtn).Disabled(st.TestingConnection).OnClick(func() {
					st.TestSyncBackendConnection(c)
				})
			})
		})

	default: // Local directory + detected local cloud drive recommendations
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			label := "同步目录（推荐默认路径，尚未生效；点击「启用同步」自动保存并执行首次同步）"
			if markDirtyOnChange {
				label = "同步目录 (sync_dir)"
			}
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium))
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.TextInput(st.SyncDirInput).
					Placeholder("选择同步目录，如 ~/Documents/鼠须管备份 或 iCloud 目录").
					OnChange(onEdit).
					Label("同步目录").
					Style(s.Grow(1))
				ui.Button("选择目录").Tooltip("选择本地或云盘同步目录").Style(compactBtn).OnClick(func() {
					st.ChooseSyncDir(c)
				})
			})

			// Detected local cloud sync directories (clickable recommendations; never auto-applied)
			dirs := st.DetectedCloudDirs.Get()
			if len(dirs) > 0 {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
					ui.Text("检测到本机同步盘（点击选用）：").Style(mutedText)
					for _, d := range dirs {
						item := d
						ui.Button(item.Provider).
							Tooltip("填入推荐路径：" + item.SuggestedPath).
							Style(compactBtn).
							OnClick(func() {
								st.SyncDirInput.Set(item.SuggestedPath)
								onEdit()
								c.Toast("已填入 " + item.Provider + " 推荐路径（确认后点主按钮生效）")
							})
					}
				})
			}
		})
	}
}

func backupDialogs(st *State) {
	c := ui.Current()

	ui.Watch(st.SnapshotDetailOpen.Get, func(open, _ bool) {
		if !open {
			st.ViewingSnapshot.Set(snapshot.Info{})
		}
	})
	// Snapshot detail & exclusion audit dialog
	ui.Dialog(st.SnapshotDetailOpen, func(panel ui.Element) {
		panel.Label("快照详情").Style(s.Width(600), s.MaxHeight(520), s.Padding(20), s.Gap(12), s.Radius(12))
		ui.Dynamic(func() {
			sp := st.ViewingSnapshot.Get()
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text("快照详情 · "+sp.ID).Style(s.FontSize(16), s.FontWeight(s.Semibold))
				ui.Button("关闭").Style(compactBtn).OnClick(func() {
					st.SnapshotDetailOpen.Set(false)
				})
			})
			ui.Text(fmt.Sprintf("原因：%s · 包含 %d 个文件（%s）· 排除 %d 项", sp.Reason, sp.FileCount, doctor.FormatBytes(sp.TotalBytes), len(sp.Excluded))).Style(mutedText)

			height := 340
			if len(sp.Excluded) > 0 {
				ui.Text("已排除项（未纳入本快照）").Style(sectionHeading)
				h := min(120, len(sp.Excluded)*40)
				height -= h + 40
				ui.List(sp.Excluded, func(ex snapshot.ExcludedEntry) string { return ex.RelPath }, func(ex snapshot.ExcludedEntry, _ ui.ListRow) {
					ui.Row().Style(subRowStyle).Children(func() {
						ui.Text(ex.RelPath).Style(monoText, s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(ex.RelPath)
						ui.Text(ex.Reason).Style(mutedText, s.SingleLine(true)).Tooltip(ex.Reason)
					})
				}).RowHeight(40).Style(s.Width(s.Fill), s.Height(h))
			}
			ui.Text(fmt.Sprintf("已备份文件（共 %d 个）", len(sp.Files))).Style(sectionHeading)
			ui.List(sp.Files, func(f snapshot.FileEntry) string { return f.RelPath }, func(f snapshot.FileEntry, _ ui.ListRow) {
				ui.Row().Style(subRowStyle).Children(func() {
					ui.Text(f.RelPath).Style(monoText, s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(f.RelPath)
					ui.Text(doctor.FormatBytes(f.Size)).Style(mutedText)
				})
			}).RowHeight(40).Style(s.Width(s.Fill), s.Height(height))
		})
	})

	ui.AlertDialog(
		st.ConfirmFullSnapshot,
		"创建完整快照（包含 *.userdb 用户词库）",
		func() string {
			if rime.IsSquirrelRunning() {
				return "检测到鼠须管当前正在运行！运行中直接复制 LevelDB 用户词库（*.userdb）可能导致词库文件不一致。建议先切到其他输入法并退出鼠须管后再创建完整快照，或改用「配置快照」。"
			}
			return "完整快照将额外备份 *.userdb 用户词库目录，体积会稍大。是否继续创建？"
		},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label: "仍然创建完整快照",
			OnClick: func() {
				st.CreateSnapshot(c, snapshot.TypeFull, "手动完整快照")
			},
		},
	)

	snapshotReviewDialog(st)
	syncHistoryDialog(st)

	ui.AlertDialog(
		st.ConfirmRestoreSyncDev,
		"确认从其他设备同步目录导入配置？",
		func() string {
			d := st.PendingRestoreSyncDev.Get()
			return fmt.Sprintf("将导入 %d 个个人配置文件（*.custom.yaml / custom_phrase*.txt）。导入前会自动创建当前配置快照，导入后自动重新部署验证。", len(d.ConfigFiles))
		},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label: "自动快照并导入",
			OnClick: func() {
				st.RestoreFromSyncDeviceConfirmed(c)
			},
		},
	)

	ui.AlertDialog(
		st.ConfirmDeleteSnapshot,
		func() string {
			return "确认删除快照 " + st.PendingDeleteSnap.Get().ID + "？"
		},
		"删除后该快照不可恢复，不影响当前 ~/Library/Rime 配置。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label:       "确认删除",
			Destructive: true,
			OnClick: func() {
				st.DeleteSnapshotConfirmed(c)
			},
		},
	)
}

func renderScheduledSyncRow(st *State, c *ui.Context) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Radius(10),
		s.Background(cardSubtleBg),
		s.Gap(8),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("定时自动同步").Style(s.FontSize(13), s.FontWeight(s.Medium))
				ui.Text("系统调度 · 不常驻内存").Tooltip("由 macOS launchd 按时后台唤醒执行，关闭鼠管家也会自动同步，平时 0 内存占用").Style(pillMuted)
			})
			ui.Switch(st.ScheduleEnabled, "").OnChange(func() {
				st.SaveScheduleSettings(c)
			})
		})

		ui.Show(st.ScheduleEnabled, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Segmented(st.ScheduleMode, "每天定时", "按间隔")

				ui.Dynamic(func() {
					if st.ScheduleMode.Get() == 1 {
						cur := st.ScheduleInterval.Get()
						ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
							for _, h := range []int{1, 2, 4, 6, 12} {
								hrs := h
								ui.Button(fmt.Sprintf("%d 小时", hrs)).Style(
									compactBtn,
									s.When(func() bool { return cur == hrs }, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
								).OnClick(func() {
									st.ScheduleInterval.Set(hrs)
									st.SaveScheduleSettings(c)
								})
							}
						})
					} else {
						hr := st.ScheduleHour.Get()
						mn := st.ScheduleMinute.Get()
						ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Button("−").Style(compactBtn).OnClick(func() {
								st.ScheduleHour.Set((hr + 23) % 24)
							})
							ui.Text(fmt.Sprintf("%02d 时", hr)).Style(monoText)
							ui.Button("+").Style(compactBtn).OnClick(func() {
								st.ScheduleHour.Set((hr + 1) % 24)
							})
							ui.Button("−").Style(compactBtn).OnClick(func() {
								st.ScheduleMinute.Set((mn + 55) % 60)
							})
							ui.Text(fmt.Sprintf("%02d 分", mn)).Style(monoText)
							ui.Button("+").Style(compactBtn).OnClick(func() {
								st.ScheduleMinute.Set((mn + 5) % 60)
							})
							ui.PrimaryButton("应用").Style(compactBtn).OnClick(func() {
								st.SaveScheduleSettings(c)
							})
						})
					}
				})
			})

			ui.Dynamic(func() {
				autoSt := st.AutoSyncStatus.Get()
				if autoSt.LastRunAt.IsZero() {
					return
				}
				prefix := "上次定时同步：" + autoSt.LastRunAt.Format("2006-01-02 15:04") + " · "
				if autoSt.Outcome == rime.SyncNoChange {
					ui.Text(prefix+autoSt.Message).Style(s.FontSize(11), s.TextColor(warnFg))
				} else if autoSt.Success {
					ui.Text(prefix+autoSt.Message).Style(s.FontSize(11), s.TextColor(successFg))
				} else {
					ui.Text(prefix+autoSt.Message).Style(s.FontSize(11), s.TextColor(dangerFg))
				}
			})
		})
	})
}
