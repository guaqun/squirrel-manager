package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/snapshot"
	"squirrel-manager/internal/syncbackend"
)

type snapshotReview struct {
	base    snapshot.Info
	diff    snapshot.Comparison
	err     error
	loading bool
}

func (st *State) compareSnapshot(c *ui.Context, base snapshot.Info) {
	target := st.PendingRestoreSnap.Peek()
	include := st.RestoreIncludeUserDB.Peek()
	paths := st.Paths
	pending := &snapshotReview{base: base, loading: true}
	st.SnapshotReview.Set(pending)
	go func() {
		result := &snapshotReview{base: base}
		full, err := snapshot.Load(paths, target.ID)
		if err != nil {
			result.err = err
		} else if base.ID == "" {
			result.diff, result.err = snapshot.PreviewRestore(paths, full, include)
		} else if other, err := snapshot.Load(paths, base.ID); err != nil {
			result.err = err
		} else {
			result.diff = snapshot.Compare(other, full)
		}
		c.Post(func() {
			if st.SnapshotReview.Peek() == pending {
				st.SnapshotReview.Set(result)
			}
		})
	}()
}

func snapshotReviewDialog(st *State) {
	ui.Watch(st.ConfirmRestoreSnapshot.Get, func(open, _ bool) {
		if !open {
			st.SnapshotReview.Set(nil)
		}
	})
	c := ui.Current()
	ui.Dialog(st.ConfirmRestoreSnapshot, func(panel ui.Element) {
		panel.Label("对比与恢复").Style(s.Width(610), s.Padding(20), s.Gap(12), s.Radius(12))
		ui.Dynamic(func() {
			target := st.PendingRestoreSnap.Get()
			view := st.SnapshotReview.Get()
			if view == nil {
				return
			}
			live := view.base.ID == ""
			ui.Text("对比与恢复").Style(cardTitle)
			statRow("目标快照", target.CreatedAt.Format("2006-01-02 15:04:05")+" · "+target.Reason)
			label := "当前配置"
			if !live {
				label = view.base.CreatedAt.Format("2006-01-02 15:04:05") + " · " + view.base.Reason
			}
			ui.Row().Style(subRowStyle).Children(func() {
				ui.Text("对比基准").Style(mutedText)
				ui.Button(label + " ▾").Style(compactBtn).PopoverMenuButton(func(m *ui.Menu) {
					m.Item("当前配置").Checked(live).OnClick(func() { st.compareSnapshot(c, snapshot.Info{}) })
					for _, sp := range st.Snapshots.Peek() {
						if sp.ID == target.ID {
							continue
						}
						m.Item(sp.CreatedAt.Format("2006-01-02 15:04:05") + " · " + sp.Reason).Checked(sp.ID == view.base.ID).OnClick(func() { st.compareSnapshot(c, sp) })
					}
				})
			})
			if live && target.IncludesUserDB {
				ui.Switch(st.RestoreIncludeUserDB, "同时恢复用户词库（请先退出鼠须管）").OnChange(func() { st.compareSnapshot(c, snapshot.Info{}) })
			}
			switch {
			case view.loading:
				ui.Spinner().Label("正在对比快照…")
			case view.err != nil:
				ui.Text(view.err.Error()).Style(mutedText, s.TextColor(dangerFg))
			default:
				diff := view.diff
				ui.Text(fmt.Sprintf("差异 %d 项 · 内容相同 %d 项", len(diff.Changes), diff.Identical)).Style(sectionHeading)
				if len(diff.Changes) == 0 {
					ui.Text("所选文件内容一致").Style(mutedText)
				} else {
					ui.List(diff.Changes, func(change snapshot.Change) string { return change.Path }, func(change snapshot.Change, _ ui.ListRow) {
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
							switch change.Kind {
							case snapshot.Add:
								if live {
									ui.Text("新增").Style(pillSuccess)
								} else {
									ui.Text("仅目标").Style(pillAccent)
								}
							case snapshot.Replace:
								if live {
									ui.Text("覆盖").Style(pillWarn)
								} else {
									ui.Text("有变化").Style(pillWarn)
								}
							case snapshot.Remove:
								if live {
									ui.Text("移除").Style(pillDanger)
								} else {
									ui.Text("仅基准").Style(pillPurple)
								}
							case snapshot.Keep:
								ui.Text("保留修改").Style(pillMuted)
							}
							ui.Text(change.Path).Style(monoText, s.Grow(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(change.Path)
						})
					}).RowHeight(28).Style(s.Width(s.Fill), s.Height(min(176, max(36, len(diff.Changes)*28))))
				}

			}
			if live {
				ui.Text("恢复前会自动备份当前配置。回滚仅移除更新时新增且内容未变的文件。").Style(mutedText)
			} else {
				ui.Text("仅对比两份快照的文件清单。排除规则不同也会导致文件只在一侧出现。").Style(mutedText)
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("关闭").Style(compactBtn).OnClick(func() { st.ConfirmRestoreSnapshot.Set(false) })
				if !live {
					ui.Button("与当前配置对比").Style(compactBtn).OnClick(func() { st.compareSnapshot(c, snapshot.Info{}) })
				} else {
					ui.PrimaryButton("确认恢复并部署").Style(compactBtn).Disabled(func() bool { return view.loading || view.err != nil || st.IsBusy() }).OnClick(func() {
						st.ConfirmRestoreSnapshot.Set(false)
						st.RestoreSnapshotByID(c, target.ID, snapshot.RestoreOptions{IncludeUserDB: st.RestoreIncludeUserDB.Peek(), Preview: &view.diff})
					})
				}
			})
		})
	})
}

func (st *State) showSyncHistory(c *ui.Context) {
	entries, err := syncbackend.LoadHistory(st.Paths.AppDir)
	if err != nil {
		c.Toast(err.Error())
		return
	}
	st.SyncHistory.Set(entries)
	st.SyncHistoryOpen.Set(true)
}

func syncHistoryDialog(st *State) {
	c := ui.Current()
	ui.Dialog(st.SyncHistoryOpen, func(panel ui.Element) {
		panel.Label("同步历史").Style(s.Width(610), s.Padding(20), s.Gap(12), s.Radius(12))
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text("同步历史").Style(cardTitle, s.Grow(1))
			ui.Button("刷新").Style(compactBtn).OnClick(func() { st.showSyncHistory(c) })
			ui.Button("关闭").Style(compactBtn).OnClick(func() { st.SyncHistoryOpen.Set(false) })
		})
		ui.Text(fmt.Sprintf("仅保留本机最近 %d 次记录，文件名最多展示 %d 个。", syncbackend.HistoryLimit, syncbackend.HistoryFileLimit)).Style(mutedText)
		ui.Dynamic(func() {
			entries := st.SyncHistory.Get()
			height := 0
			for _, entry := range entries {
				height += 68
				if len(entry.Files) > 0 {
					height += 24 + 18*(len(entry.Files)/3)
				}
			}
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(min(330, max(40, height))), s.Gap(8)).Children(func() {
				if len(entries) == 0 {
					ui.Text("暂无同步历史。下次手动或定时同步后会在这里显示。").Style(mutedText)
				}
				for _, entry := range entries {
					ui.Column().Style(s.Width(s.Fill), s.Background(cardSubtleBg), s.Padding(10, 12), s.Gap(6), s.Radius(8)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							switch entry.Outcome {
							case rime.SyncSuccess:
								ui.Text("成功").Style(pillSuccess)
							case rime.SyncNoChange:
								ui.Text("无变化").Style(pillWarn)
							case rime.SyncCanceled:
								ui.Text("已取消").Style(pillMuted)
							default:
								ui.Text("失败").Style(pillDanger)
							}
							trigger := "手动"
							if entry.Trigger == syncbackend.Scheduled {
								trigger = "定时"
							}
							backend := map[syncbackend.BackendType]string{syncbackend.BackendLocal: "本地", syncbackend.BackendWebDAV: "WebDAV", syncbackend.BackendS3: "S3"}[entry.Backend]
							ui.Text(strings.TrimSpace(trigger+" "+backend)).Style(monoText, s.Grow(1))
							ui.Text(fmt.Sprintf("%s · %.1f 秒", entry.Started.Local().Format("2006-01-02 15:04:05"), float64(entry.DurationMS)/1000)).Style(mutedText)
						})
						line := entry.Message
						if entry.Backend == syncbackend.BackendWebDAV || entry.Backend == syncbackend.BackendS3 {
							line += fmt.Sprintf(" · 拉取 %d · 上传 %d · 跳过 %d", entry.Pulled, entry.Pushed, entry.Skipped)
						} else if entry.Local > 0 {
							line += fmt.Sprintf(" · 变更 %d 个文件", entry.Local)
						}
						ui.Text(line).Style(mutedText)
						if len(entry.Files) > 0 {
							ui.Text(strings.Join(entry.Files, "  ·  ")).Style(monoText)
						}
					})
				}
			})
		})
	})
}

func (st *State) openSnapshotDetails(c *ui.Context, id string) {
	paths := st.Paths
	st.detailGeneration++
	gen := st.detailGeneration
	go func() {
		info, err := snapshot.Load(paths, id)
		c.Post(func() {
			if gen != st.detailGeneration {
				return
			}
			if err != nil {
				c.Toast(err.Error())
				return
			}
			st.ViewingSnapshot.Set(info)
			st.SnapshotDetailOpen.Set(true)
		})
	}()
}
