package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
)

type shiftOption struct {
	Value string
	Label string
	Desc  string
}

var shiftOptions = []shiftOption{
	{Value: "commit_code", Label: "上屏编码并切英文", Desc: "把正在打的字母直接上屏并切到英文"},
	{Value: "commit_text", Label: "上屏候选词并切英文", Desc: "把当前第一候选汉字上屏并切到英文"},
	{Value: "inline_ascii", Label: "行内临时英文", Desc: "在输入框内临时打英文，回车上屏后回到中文"},
	{Value: "noop", Label: "不切换", Desc: "按该 Shift 键不切换中英文"},
}

func shiftOptionLabel(val string) string {
	for _, opt := range shiftOptions {
		if opt.Value == val {
			return opt.Label
		}
	}
	if val == "" {
		return "跟随默认"
	}
	return val
}

func inputView(st *State) {
	c := ui.Current()

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 24, 24, 24), s.Gap(16)).Children(func() {
		ui.Dynamic(func() {
			cfg := st.InputCfg.Get()

			// 1. Page size card
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
					ui.Text("每页候选数").Style(cardTitle)

					ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Button("−").Style(compactBtn, s.MinWidth(32)).Disabled(cfg.PageSize <= 3).OnClick(func() {
							st.SavePageSize(c, cfg.PageSize-1, false)
						})
						ui.Text(fmt.Sprintf("%d", cfg.PageSize)).Style(s.FontSize(18), s.FontWeight(s.Bold), s.MinWidth(28))
						ui.Button("+").Style(compactBtn, s.MinWidth(32)).Disabled(cfg.PageSize >= 10).OnClick(func() {
							st.SavePageSize(c, cfg.PageSize+1, false)
						})
					})
				})
			})

			// 2. Shift_L / Shift_R card
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("Shift 切中英文").Style(cardTitle)

				shiftSelectorRow(st, c, "左 Shift", "Shift_L", cfg.ShiftL)
				shiftSelectorRow(st, c, "右 Shift", "Shift_R", cfg.ShiftR)
			})

			// 3. Dynamic schema switches card
			ui.Column().Style(cardStyle).Children(func() {
				title := "方案开关"
				if cfg.SchemaName != "" {
					title = fmt.Sprintf("方案开关 · %s", cfg.SchemaName)
				}
				ui.Text(title).Style(cardTitle)

				if len(cfg.Switches) == 0 {
					ui.Text("未检测到当前方案的可配置开关。请先确认已安装并启用输入方案（如雾凇拼音）。").Style(mutedText)
				} else {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						for _, sw := range cfg.Switches {
							item := sw
							renderSchemaSwitchRow(st, c, item)
						}
					})
				}
			})
		})
	})
}

func shiftSelectorRow(st *State, c *ui.Context, label, keyName, currentVal string) {
	menuFn := func(m *ui.Menu) {
		for _, opt := range shiftOptions {
			o := opt
			m.Item(o.Label).
				Subtitle(o.Desc).
				Checked(o.Value == currentVal).
				OnClick(func() {
					st.SaveShiftKey(c, keyName, o.Value, false)
				})
		}
	}

	ui.Row().Style(subRowStyle).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium))
		ui.Button(shiftOptionLabel(currentVal) + " ▾").Style(compactBtn).PopoverMenuButton(menuFn)
	})
}

func renderSchemaSwitchRow(st *State, c *ui.Context, sw rime.SchemaSwitch) {
	isOn := ui.NewSignal(sw.EffectiveReset == 1)
	title, offDesc, onDesc := friendlySwitchCopy(sw)

	ui.Row().Style(subRowStyle).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold))
				if sw.HasOverride {
					ui.Text("已自定义").Style(pillAccent)
				}
			})
			ui.Text(func() string {
				if isOn.Get() {
					return "当前：" + onDesc
				}
				return "当前：" + offDesc
			}).Style(mutedText)
		})

		ui.Switch(isOn, "").OnChange(func() {
			val := 0
			if isOn.Peek() {
				val = 1
			}
			if st.PreviewPatches.Peek() {
				isOn.Set(sw.EffectiveReset == 1)
			}
			st.SaveSchemaSwitch(c, sw.Index, sw.Name, val, false)
		})
	})
}

func friendlySwitchCopy(sw rime.SchemaSwitch) (title, offDesc, onDesc string) {
	switch sw.Name {
	case "ascii_mode":
		return "默认英文输入", "默认中文", "默认英文"
	case "ascii_punct":
		return "英文标点", "中文标点（，。）", "英文标点（,.）"
	case "traditionalization":
		return "繁体中文", "简体输出", "繁体输出"
	case "emoji":
		return "Emoji 候选", "隐藏 Emoji", "显示 Emoji"
	case "full_shape":
		return "全角字符", "半角", "全角"
	case "search_single_char":
		return "单字模式", "正常词组", "仅显示单字"
	default:
		off, on := "关闭", "开启"
		if len(sw.States) >= 2 {
			off, on = sw.States[0], sw.States[1]
		}
		return sw.Name, off, on
	}
}
