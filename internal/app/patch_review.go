package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
)

type patchReview struct {
	name       string
	deleteRule string
	lines      []rime.PatchLine
	commit     func()
}

func previewPreferencePath(dir string) string { return filepath.Join(dir, "preview-patches") }

func loadPreviewPreference(dir string) bool {
	data, err := os.ReadFile(previewPreferencePath(dir))
	return err == nil && string(data) == "1"
}

func (st *State) savePreviewPreference(c *ui.Context) {
	value := "0"
	enabled := st.PreviewPatches.Peek()
	if enabled {
		value = "1"
	}
	if err := rime.AtomicWriteFile(previewPreferencePath(st.Paths.AppDir), []byte(value), 0o600); err != nil {
		st.PreviewPatches.Set(!enabled)
		c.Toast("无法保存预览设置：" + err.Error())
	}
}

// beforeSave is deliberately deferred until confirmation. Opening or cancelling
// the dialog must not write a file or create a theme snapshot.
func (st *State) reviewPatch(c *ui.Context, path string, plan rime.PreparedPatch, err error, beforeSave func() error, done func(rime.FileFingerprint, error)) {
	if err != nil {
		done(rime.FileFingerprint{}, err)
		return
	}
	commit := func() {
		if beforeSave != nil {
			if err := beforeSave(); err != nil {
				done(rime.FileFingerprint{}, err)
				return
			}
		}
		done(plan.Save())
	}
	if !st.PreviewPatches.Peek() {
		commit()
		return
	}
	lines := plan.Changes()
	if len(lines) == 0 {
		c.Toast("配置内容未变化")
		return
	}
	st.PatchReview.Set(&patchReview{name: filepath.Base(path), lines: lines, commit: commit})
	st.PatchReviewOpen.Set(true)
}

func patchReviewDialog(st *State) {
	ui.Watch(st.PatchReviewOpen.Get, func(open, _ bool) {
		if !open {
			st.PatchReview.Set(nil)
		}
	})
	ui.Dialog(st.PatchReviewOpen, func(panel ui.Element) {
		panel.Label("确认配置变更").Style(s.Width(630), s.Padding(20), s.Gap(12), s.Radius(12))
		ui.Dynamic(func() {
			view := st.PatchReview.Get()
			if view == nil {
				return
			}
			title, action := "预览配置变更", "确认保存"
			if view.deleteRule != "" {
				title, action = "删除应用规则", "确认删除"
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(title).Style(cardTitle, s.Grow(1))
				if len(view.lines) > 0 {
					added := 0
					for _, line := range view.lines {
						if line.Added {
							added++
						}
					}
					ui.Text(fmt.Sprintf("− %d 行", len(view.lines)-added)).Style(pillDanger)
					ui.Text(fmt.Sprintf("+ %d 行", added)).Style(pillSuccess)
				}
			})
			if view.deleteRule != "" {
				ui.Text(view.deleteRule).Style(monoText)
				ui.Text("只移除此应用的默认中英文设置，保留其他选项。重新部署后使用鼠须管的默认行为。").Style(mutedText)
			}
			if len(view.lines) > 0 {
				ui.Text(view.name).Style(monoText)
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(min(282, max(60, len(view.lines)*26))), s.Gap(2)).Children(func() {
					for _, line := range view.lines {
						fg, bg, mark := dangerFg, dangerBg, "−"
						if line.Added {
							fg, bg, mark = successFg, successBg, "+"
						}
						text := strings.TrimSuffix(line.Text, "\n")
						if strings.HasSuffix(text, "\r") {
							text = strings.TrimSuffix(text, "\r") + " ␍"
						}
						if !strings.HasSuffix(line.Text, "\n") {
							text += " 〔无换行〕"
						}
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Padding(4, 8), s.Background(bg)).Children(func() {
							ui.Text(fmt.Sprintf("%s %4d", mark, line.Number)).Style(monoText, s.TextColor(fg))
							ui.Text(text).Style(monoText, s.Grow(1), s.MinWidth(0))
						})
					}
				})
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.End), s.Gap(8)).Children(func() {
				if view.deleteRule == "" {
					ui.Text("仅显示变更行，保存后需重新部署。").Style(mutedText, s.Grow(1))
				}
				ui.Button("取消").Style(compactBtn).OnClick(func() { st.PatchReviewOpen.Set(false); st.PatchReview.Set(nil) })
				ui.PrimaryButton(action).Style(compactBtn, s.When(func() bool { return view.deleteRule != "" }, s.Background(s.Palette.Danger))).Disabled(st.IsBusy).OnClick(func() {
					if st.PatchReview.Peek() != view {
						return
					}
					st.PatchReviewOpen.Set(false)
					st.PatchReview.Set(nil)
					view.commit()
				})
			})
		})
	})
}
