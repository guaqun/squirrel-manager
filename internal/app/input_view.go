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
	{Value: "commit_code", Label: "上屏编码并切英文 (commit_code)", Desc: "把正在打的字母直接上屏，并切换到英文模式"},
	{Value: "commit_text", Label: "上屏候选词并切英文 (commit_text)", Desc: "把当前第一候选汉字上屏，再切换到英文模式"},
	{Value: "inline_ascii", Label: "行内临时英文 (inline_ascii)", Desc: "在输入框内临时输入英文，回车上屏后回到中文"},
	{Value: "noop", Label: "不切换 (noop)", Desc: "按该 Shift 键不切换中英文状态"},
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
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text("每页候选数").Style(cardTitle)
						ui.Text("控制候选窗每页显示的候选词个数（3–10，写入 default.custom.yaml → menu/page_size）。").Style(mutedText)
					})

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
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("左 / 右 Shift 切中英文行为").Style(cardTitle)
					ui.Text("分别配置单按左 Shift 或右 Shift 时的切换方式（写入 default.custom.yaml → ascii_composer/switch_key）。").Style(mutedText)
				})

				shiftSelectorRow(st, c, "左 Shift (Shift_L)", "Shift_L", cfg.ShiftL)
				shiftSelectorRow(st, c, "右 Shift (Shift_R)", "Shift_R", cfg.ShiftR)
			})

			// 3. Dynamic schema switches card
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
						title := "当前方案开关"
						if cfg.SchemaName != "" {
							title = fmt.Sprintf("当前方案开关（%s）", cfg.SchemaName)
						}
						ui.Text(title).Style(cardTitle)
						ui.Text("动态解析当前方案 *.schema.yaml 的 switches 列表，写入 <方案>.custom.yaml → switches/@i/reset；保存前自动核对下标防错位。").Style(mutedText)
					})
				})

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
	state0 := "关闭 (0)"
	state1 := "开启 (1)"
	if len(sw.States) >= 2 {
		state0 = sw.States[0] + " (0)"
		state1 = sw.States[1] + " (1)"
	}
	isOn := ui.NewSignal(sw.EffectiveReset == 1)

	ui.Row().Style(subRowStyle).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(friendlySwitchName(sw.Name)).Style(s.FontSize(13), s.FontWeight(s.Semibold))
				ui.Text(fmt.Sprintf("@%d · %s", sw.Index, sw.Name)).Style(monoText, s.TextColor(s.Palette.TextMuted))
				if sw.HasOverride {
					ui.Text("已自定义").Style(pillAccent)
				}
			})
			ui.Text(fmt.Sprintf("状态：%s / %s", state0, state1)).Style(mutedText)
		})

		ui.Switch(isOn, "").OnChange(func() {
			val := 0
			if isOn.Peek() {
				val = 1
			}
			st.SaveSchemaSwitch(c, sw.Index, sw.Name, val, false)
		})
	})
}

func friendlySwitchName(name string) string {
	switch name {
	case "ascii_mode":
		return "默认中英文"
	case "ascii_punct":
		return "中英文标点"
	case "traditionalization":
		return "简繁体转换"
	case "emoji":
		return "Emoji 候选项"
	case "full_shape":
		return "全角 / 半角"
	case "search_single_char":
		return "单字模式"
	default:
		return name
	}
}
