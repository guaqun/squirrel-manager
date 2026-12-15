package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
)

// Each mounted rules page holds at most 1 MiB of cached 64×64 RGBA pixels.
// Rows keep their own displayed image until the virtual list releases them.
const ruleIconLimit = 64

type ruleIcon struct {
	id, name string
	img      ui.ImageSource
}

type ruleIcons struct {
	entries [ruleIconLimit]ruleIcon
	next    int
}

func (cache *ruleIcons) remember(icon ruleIcon) {
	cache.entries[cache.next] = icon
	cache.next = (cache.next + 1) % len(cache.entries)
}

// The cache belongs to the UI thread. MyGo cancels queued lookups as rows
// disappear. Serialize AppKit work even across rapid page switches.
func (cache *ruleIcons) forRow(st *State, id string) func() ruleIcon {
	for _, icon := range cache.entries {
		if icon.id == id {
			return func() ruleIcon { return icon }
		}
	}
	result := ui.NewSignal(ruleIcon{})
	slot, resolve := st.iconSlot, st.resolveIcon
	lookup := ui.NewAsync(func() string { return id }, func(ctx context.Context, key string) (ruleIcon, error) {
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		case <-ctx.Done():
			return ruleIcon{}, nil
		}
		if ctx.Err() != nil {
			return ruleIcon{}, nil
		}
		meta := resolve(key)
		icon := ruleIcon{id: key, name: meta.Name}
		if ctx.Err() == nil && len(meta.IconPNG) > 0 {
			if bitmap, err := ui.DecodeBitmapScaled(meta.IconPNG, 64); err == nil {
				icon.img = bitmap
			}
		}
		return icon, nil
	})
	ui.Watch(lookup.Get, func(icon, _ ruleIcon) {
		cache.remember(icon)
		result.Set(icon)
	})
	return result.Get
}

// Suggestions are not saved rules. A deleted preset can be added again here.
func suggestedApps(rules []rime.AppOptionRule) []rime.AppOptionRule {
	presets := rime.PresetApps()
	rows := make([]rime.AppOptionRule, 0, len(presets))
	for _, preset := range presets {
		if slices.ContainsFunc(rules, func(r rime.AppOptionRule) bool { return r.BundleID == preset.BundleID }) {
			continue
		}
		rows = append(rows, rime.AppOptionRule{BundleID: preset.BundleID, AppName: preset.Name, Mode: rime.AppModeFollow})
	}
	return rows
}

func appMonogram(name, bundleID string) (string, s.Color) {
	palette := []s.Color{navBlue, navGreen, navPurple, navCyan, navAmber, navIndigo, navSlate}
	var h uint32
	for i := 0; i < len(bundleID); i++ {
		h = h*31 + uint32(bundleID[i])
	}
	col := palette[int(h)%len(palette)]

	src := strings.TrimSpace(name)
	if src == "" || src == bundleID {
		parts := strings.Split(bundleID, ".")
		src = parts[len(parts)-1]
	}
	r, _ := utf8.DecodeRuneInString(src)
	if r == utf8.RuneError || r == 0 {
		return "A", col
	}
	return strings.ToUpper(string(r)), col
}

func appRulesView(st *State) {
	c := ui.Current()

	icons := &ruleIcons{}
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(16, 24, 24, 24), s.Gap(16)).Children(func() {
		// Quick add bar
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.TextInput(st.NewAppBundleID).
					Placeholder("输入 Bundle ID 或点右侧选择应用").
					Style(s.Grow(1))

				ui.Button("选择应用").Tooltip("从系统目录选择 .app 自动读取应用标识").Style(compactBtn).OnClick(func() {
					st.PickAppForRule(c)
				})

				ui.Segmented(st.NewAppMode, "默认英文", "默认中文")

				ui.PrimaryButton("添加").Tooltip("添加该应用的默认中/英文规则").Style(compactBtn).OnClick(func() {
					bid := strings.TrimSpace(st.NewAppBundleID.Peek())
					if bid == "" {
						c.Toast("请输入或选择一个应用")
						return
					}
					mode := rime.AppModeEnglish
					if st.NewAppMode.Peek() == 1 {
						mode = rime.AppModeChinese
					}
					st.SaveAppRule(c, bid, mode, false)
				})
			})
		})

		ui.Column().Style(cardStyle, s.Grow(1), s.MinHeight(0)).Children(func() {
			rows := ui.NewMemoFunc(func() []rime.AppOptionRule {
				rules := st.AppearanceCfg.Get().AppRules
				if st.AppRuleTab.Get() == 1 {
					return suggestedApps(rules)
				}
				return rules
			}, slices.Equal[[]rime.AppOptionRule])
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Segmented(st.AppRuleTab, "已设置", "常用应用")
				ui.Text(func() string {
					if st.AppRuleTab.Get() == 1 {
						return "选择默认中英文即可添加规则"
					}
					return fmt.Sprintf("共 %d 条规则", len(rows.Get()))
				}).Style(mutedText)
			})
			ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
				ui.Text(func() string {
					if st.AppRuleTab.Get() == 1 {
						return "常用应用均已设置。"
					}
					return "暂无应用规则。可在上方添加，或从「常用应用」中选择。"
				}).Style(mutedText)
			})
			ui.List(rows, func(rule rime.AppOptionRule) string { return rule.BundleID }, func(rule rime.AppOptionRule, _ ui.ListRow) {
				renderAppRuleRow(st, c, rule, icons.forRow(st, rule.BundleID))
			}).RowHeight(56).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
		})
	})
}

func renderAppRuleRow(st *State, c *ui.Context, rule rime.AppOptionRule, icon func() ruleIcon) {
	bundleID, curMode := rule.BundleID, rule.Mode
	ui.Row().Style(subRowStyle).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(0)).Tooltip(bundleID).Children(func() {
			ui.Dynamic(func() {
				data := icon()
				displayName := rule.AppName
				if displayName == "" || displayName == bundleID {
					displayName = data.name
					if displayName == "" {
						displayName = bundleID
					}
				}
				if data.img != nil {
					src := data.img
					ui.Image(func() ui.ImageSource { return src }).Style(s.Width(30), s.Height(30), s.Radius(7))
				} else {
					ch, bg := appMonogram(displayName, bundleID)
					ui.Row().Style(
						s.Width(30),
						s.Height(30),
						s.Radius(7),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Background(bg),
					).Children(func() {
						ui.Text(ch).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Hex("#FFFFFF")))
					})
				}

				ui.Text(displayName).Style(s.FontSize(13), s.FontWeight(s.Medium), s.MinWidth(0), s.SingleLine(true))
			})
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			modeBtn := func(title string, mode rime.AppOptionMode) {
				active := curMode == mode
				ui.Button(title).Style(
					compactBtn,
					s.When(func() bool { return active }, s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))),
				).OnClick(func() {
					if curMode == mode {
						return
					}
					st.SaveAppRule(c, bundleID, mode, false)
				})
			}
			modeBtn("默认英文", rime.AppModeEnglish)
			modeBtn("默认中文", rime.AppModeChinese)
			if curMode != rime.AppModeFollow {
				ui.Button("删除").Style(compactBtn, s.TextColor(s.Palette.Danger)).Tooltip("删除此应用的默认中英文设置").Disabled(st.IsBusy).OnClick(func() {
					st.SaveAppRule(c, bundleID, rime.AppModeFollow, false)
				})
			}
		})
	})
}
