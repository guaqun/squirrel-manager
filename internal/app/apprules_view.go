package app

import (
	"strings"
	"sync"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"squirrel-manager/internal/rime"
)

type cachedAppIconUI struct {
	name string
	img  ui.ImageSource
}

var (
	appIconUIMu    sync.RWMutex
	appIconUICache = map[string]cachedAppIconUI{}
	appIconLoading = map[string]bool{}
)

// PreloadAppIcons resolves macOS app icons & localized names asynchronously in a background goroutine
// so opening the App Rules page never blocks the UI thread.
func (st *State) PreloadAppIcons(c *ui.Context, rules []rime.AppOptionRule) {
	seen := map[string]struct{}{}
	var todo []string
	addIfNeeded := func(bid string) {
		bid = strings.TrimSpace(bid)
		if bid == "" {
			return
		}
		if _, dup := seen[bid]; dup {
			return
		}
		seen[bid] = struct{}{}
		appIconUIMu.RLock()
		_, cached := appIconUICache[bid]
		loading := appIconLoading[bid]
		appIconUIMu.RUnlock()
		if !cached && !loading {
			todo = append(todo, bid)
		}
	}
	for _, pa := range rime.PresetApps() {
		addIfNeeded(pa.BundleID)
	}
	for _, r := range rules {
		addIfNeeded(r.BundleID)
	}
	if len(todo) == 0 {
		return
	}

	appIconUIMu.Lock()
	for _, bid := range todo {
		appIconLoading[bid] = true
	}
	appIconUIMu.Unlock()

	go func() {
		updated := false
		for _, bid := range todo {
			meta := rime.ResolveAppMeta(bid)
			var decoded ui.ImageSource
			if len(meta.IconPNG) > 0 {
				if src, err := ui.DecodeImage(meta.IconPNG); err == nil {
					decoded = src
				}
			}
			appIconUIMu.Lock()
			appIconUICache[bid] = cachedAppIconUI{name: meta.Name, img: decoded}
			delete(appIconLoading, bid)
			appIconUIMu.Unlock()
			updated = true
		}
		if updated && c != nil {
			c.Post(func() {
				st.AppIconsVer.Set(st.AppIconsVer.Peek() + 1)
			})
		}
	}()
}

// lookupCachedAppIconUI is a non-blocking cache lookup (0ms) used during UI rendering.
func lookupCachedAppIconUI(bundleID, fallbackName string) (displayName string, img ui.ImageSource) {
	appIconUIMu.RLock()
	cached, ok := appIconUICache[bundleID]
	appIconUIMu.RUnlock()

	displayName = fallbackName
	if ok && cached.name != "" && (displayName == "" || displayName == bundleID) {
		displayName = cached.name
	}
	if displayName == "" {
		displayName = bundleID
	}
	return displayName, cached.img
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

	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Padding(16, 24, 24, 24), s.Gap(16)).Children(func() {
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
					st.NewAppBundleID.Set("")
					st.PreloadAppIcons(c, []rime.AppOptionRule{{BundleID: bid}})
				})
			})
		})

		// App rules list
		ui.Column().Style(cardStyle).Children(func() {
			ui.Dynamic(func() {
				cfg := st.AppearanceCfg.Get()
				_ = st.AppIconsVer.Get()
				ruleByID := map[string]rime.AppOptionMode{}
				for _, r := range cfg.AppRules {
					ruleByID[r.BundleID] = r.Mode
				}

				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					for _, pa := range rime.PresetApps() {
						preset := pa
						curMode, has := ruleByID[preset.BundleID]
						if !has {
							curMode = rime.AppModeFollow
						}
						renderAppRuleRow(st, c, preset.Name, preset.BundleID, curMode)
					}

					presetSet := map[string]struct{}{}
					for _, pa := range rime.PresetApps() {
						presetSet[pa.BundleID] = struct{}{}
					}
					for _, r := range cfg.AppRules {
						if _, ok := presetSet[r.BundleID]; ok {
							continue
						}
						renderAppRuleRow(st, c, r.AppName, r.BundleID, r.Mode)
					}
				})
			})
		})
	})
}

func renderAppRuleRow(st *State, c *ui.Context, name, bundleID string, curMode rime.AppOptionMode) {
	displayName, iconImg := lookupCachedAppIconUI(bundleID, name)

	ui.Row().Style(subRowStyle).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1)).Tooltip(bundleID).Children(func() {
			if iconImg != nil {
				src := iconImg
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

			ui.Text(displayName).Style(s.FontSize(13), s.FontWeight(s.Medium))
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
			modeBtn("跟随全局", rime.AppModeFollow)
		})
	})
}
