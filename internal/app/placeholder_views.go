package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
)

func settingsView(st *State) {
	c := ui.Current()
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 24, 24, 24), s.Gap(16)).Children(func() {
		ui.Dynamic(func() {
			paths := st.Snapshot.Get().Paths
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("目录与路径").Style(cardTitle)
				pathCopyRow(c, "Rime 配置目录", paths.RimeDir, paths.HomeDir)
				pathCopyRow(c, "应用数据目录", paths.AppDir, paths.HomeDir)
				pathCopyRow(c, "鼠须管应用路径", paths.SquirrelApp, paths.HomeDir)
				pathCopyRow(c, "鼠须管日志目录", paths.LogDir, paths.HomeDir)
			})
		})

		ui.Column().Style(cardStyle).Children(func() {
			ui.Text("日志导出").Style(cardTitle)
			ui.Text("导出前会自动将用户家目录路径脱敏为 ~，不包含自定义短语与用户词库内容。").Style(mutedText)
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button("复制脱敏日志").Style(compactBtn).OnClick(func() {
					st.CopyLogs(c)
				})
				ui.Button("导出日志文件").Tooltip("导出脱敏诊断日志（家目录自动替换为 ~）").Style(compactBtn).OnClick(func() {
					st.ExportLogs(c)
				})
			})
		})

		ui.Column().Style(cardStyle).Children(func() {
			ui.Text("关于 " + rime.AppName).Style(cardTitle)
			ui.Text(fmt.Sprintf("%s (%s) v%s", rime.AppName, rime.AppNameEn, rime.AppVersion)).Style(s.FontSize(13))
			ui.Text("用于管理 macOS 鼠须管（Squirrel / Rime）与雾凇拼音全生命周期的原生桌面工具。所有配置修改均只写补丁层，永不改写上游文件。").Style(mutedText)
		})
	})
}

func statRow(label, value string) {
	ui.Row().Style(subRowStyle).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Text(value).Style(monoText)
	})
}

func pathCopyRow(c *ui.Context, label, fullPath, home string) {
	p := fullPath
	ui.Row().Style(subRowStyle).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium))
			ui.Text(rime.ShortPath(p, home)).Style(monoText, s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Button("复制").Style(compactBtn).OnClick(func() {
			c.WriteClipboard(p)
			c.Toast("已复制 " + label)
		})
	})
}
