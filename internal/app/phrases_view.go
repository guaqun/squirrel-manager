package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"squirrel-manager/internal/rime"
)

// Store indexes into the immutable entry slice so broad searches don't
// duplicate every word, code and weight string header on each keystroke.
func filterPhrases(all []rime.PhraseEntry, query string) []int {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []int
	for i, e := range all {
		if q == "" || strings.Contains(e.Code, q) || strings.Contains(e.Word, q) ||
			strings.Contains(e.Weight, q) || strings.Contains(strings.ToLower(e.Code), q) ||
			strings.Contains(strings.ToLower(e.Word), q) {
			if out == nil {
				out = make([]int, 0, len(all)-i)
			}
			out = append(out, i)
		}
	}
	return out
}

func phrasesView(st *State) {
	c := ui.Current()

	matches := ui.NewMemoFunc(func() []int { return filterPhrases(st.PhraseEntries.Get(), st.PhraseQuery.Get()) }, nil)
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(16, 24, 24, 24), s.Gap(14)).Children(func() {
		// Read error warning if phrase file had scanner/read errors (P1-8)
		ui.Show(func() bool { return st.Snapshot.Get().Phrases.ReadErr != "" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(10, 14), s.Radius(10), s.Background(warnBg), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text("警告").Style(pillWarn)
				ui.Text(func() string {
					return "读取短语文件时出现异常：" + st.Snapshot.Get().Phrases.ReadErr
				}).Style(s.FontSize(12), s.TextColor(warnFg), s.Grow(1))
			})
		})

		// Add / Edit form card
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Text(func() string {
					if st.PhraseEditingLine.Get() >= 0 {
						return "编辑短语"
					}
					return "新增短语"
				}).Style(cardTitle)

				ui.Show(func() bool { return st.PhraseEditingLine.Get() >= 0 }, func() {
					ui.Button("取消编辑").Style(compactBtn).OnClick(func() {
						st.PhraseEditingLine.Set(-1)
						st.PhraseFormWord.Set("")
						st.PhraseFormCode.Set("")
						st.PhraseFormWeight.Set("")
					})
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.TextInput(st.PhraseFormWord).
					Placeholder("词条内容，如：谢谢老板").
					OnSubmit(func() { st.SubmitPhraseForm(c, false) }).
					Label("词条").
					Style(s.Grow(2))

				ui.TextInput(st.PhraseFormCode).
					Placeholder("编码，如：xxlb").
					OnSubmit(func() { st.SubmitPhraseForm(c, false) }).
					Label("编码").
					Style(s.Grow(1))

				ui.TextInput(st.PhraseFormWeight).
					Placeholder("权重（可选）").
					OnSubmit(func() { st.SubmitPhraseForm(c, false) }).
					Label("权重").
					Style(s.Width(120))

				ui.PrimaryButton(func() string {
					if st.PhraseEditingLine.Get() >= 0 {
						return "保存修改"
					}
					return "添加"
				}).Style(compactBtn).OnClick(func() {
					st.SubmitPhraseForm(c, false)
				})
			})
		})

		// Search & batch toolbar
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
			ui.SearchField(st.PhraseQuery).
				Placeholder("搜索词条、编码或权重…").
				Label("搜索短语").
				Style(s.Width(260))

			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(func() string {
					return fmt.Sprintf("共 %d 条", len(matches.Get()))
				}).Style(mutedText)

				ui.Button("批量导入").Tooltip("批量粘贴多行短语并导入（支持 Tab 或空格分隔）").Style(compactBtn).OnClick(func() {
					st.BatchBuf.Reset("")
					st.BatchImportOpen.Set(true)
				})

				ui.Button("导出 txt").Tooltip("将自定义短语导出为 txt 文件").Style(compactBtn).OnClick(func() {
					st.ExportPhrases(c)
				})
			})
		})

		// Phrase list card
		ui.Column().Style(cardStyle, s.Grow(1), s.MinHeight(0)).Children(func() {
			// Table header
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 12, 6, 12), s.BorderWidth(0, 0, 1, 0), s.BorderColor(hairlineCol)).Children(func() {
				ui.Text("词条").Style(sectionHeading, s.Grow(2))
				ui.Text("编码").Style(sectionHeading, s.Grow(1))
				ui.Text("权重").Style(sectionHeading, s.Width(80))
				ui.Text("操作").Style(sectionHeading, s.Width(110))
			})

			ui.Dynamic(func() {
				list := matches.Get()
				hiLine := st.PhraseHighlightLine.Get()
				if len(list) == 0 {
					ui.Text("暂无匹配的自定义短语。可在上方直接添加，或点击「批量粘贴导入」。").Style(mutedText)
					return
				}
				entries := st.PhraseEntries.Peek()
				rows := ui.List(list, func(i int) int { return entries[i].LineIndex }, func(i int, _ ui.ListRow) {
					e := entries[i]
					rowStyle := subRowStyle
					if e.LineIndex == hiLine {
						rowStyle = s.Of(subRowStyle, s.Background(warnBg))
					}
					ui.Row().Style(rowStyle).Children(func() {
						ui.Text(e.Word).Style(s.FontSize(13), s.FontWeight(s.Medium), s.Grow(2), s.SingleLine(true))
						ui.Text(e.Code).Style(monoText, s.Grow(1), s.SingleLine(true))
						wLabel := e.Weight
						if wLabel == "" {
							wLabel = "默认"
						}
						ui.Text(wLabel).Style(mutedText, s.Width(80))
						ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Width(110)).Children(func() {
							ui.Button("编辑").Style(compactBtn).OnClick(func() {
								st.PhraseEditingLine.Set(e.LineIndex)
								st.PhraseFormWord.Set(e.Word)
								st.PhraseFormCode.Set(e.Code)
								st.PhraseFormWeight.Set(e.Weight)
								st.PhraseHighlightLine.Set(-1)
							})
							ui.Button("删除").Style(compactBtn, s.TextColor(s.Palette.Danger)).OnClick(func() {
								st.PendingDeletePhrase.Set(e)
								st.ConfirmDeletePhrase.Set(true)
							})
						})
					})
				}).RowHeight(52).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
				if hiLine >= 0 {
					for i, index := range list {
						if entries[index].LineIndex == hiLine {
							rows.ScrollTo(i, s.Center)
							break
						}
					}
				}

			})
		})

		// Footer: actual phrase file path (Section 3.4)
		ui.Text(func() string {
			snap := st.Snapshot.Get()
			return "当前短语文件：" + rime.ShortPath(snap.Phrases.FilePath, snap.Paths.HomeDir) + "（保存时保留原有注释与空行顺序）"
		}).Style(mutedText)
	})
}

func phraseDialogs(st *State) {
	c := ui.Current()

	// Delete confirmation dialog (Section 5.5)
	ui.AlertDialog(
		st.ConfirmDeletePhrase,
		func() string {
			p := st.PendingDeletePhrase.Get()
			return fmt.Sprintf("确认删除短语「%s」？", p.Word)
		},
		"删除后将从自定义短语文件中移除该行（可随时重新添加）。",
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label:       "确认删除",
			Destructive: true,
			OnClick: func() {
				st.DeletePhraseConfirmed(c, false)
			},
		},
	)

	// Batch import dialog
	ui.Dialog(st.BatchImportOpen, func(panel ui.Element) {
		panel.Label("批量粘贴导入短语").Style(s.Width(580), s.MaxHeight(500), s.Padding(20), s.Gap(12), s.Radius(12))

		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text("批量粘贴导入短语").Style(s.FontSize(16), s.FontWeight(s.Semibold))
			ui.Text("每行一条，支持 Tab 或空格分隔：词条 编码 [权重]；自动跳过 # 注释行、空行和已有重复项。").Style(mutedText)
		})

		editor.View(st.BatchEditorState).Style(
			s.Width(s.Fill),
			s.Height(260),
			s.Radius(8),
			s.BorderWidth(1),
			s.BorderColor(cardBorderCol),
		)

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("取消").Style(compactBtn).OnClick(func() {
				st.BatchImportOpen.Set(false)
			})
			ui.PrimaryButton("开始导入").Style(compactBtn).OnClick(func() {
				st.ImportBatchPhrases(c, false)
			})
		})
	})
}
