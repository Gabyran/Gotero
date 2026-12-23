package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

const (
	prefAccent       = "appearance.accent"
	densityRoomy     = "roomy"
	viewSpacingRoomy = 3.6
)

type accentPreset struct {
	Key   string
	Label string
	Hex   string
}

var accentPresets = []accentPreset{
	{Key: "ink-blue", Label: "墨蓝", Hex: "#1d3557"},
	{Key: "teal-ink", Label: "黛青", Hex: "#2f5d62"},
	{Key: "pine-green", Label: "松绿", Hex: "#3c6e47"},
	{Key: "ochre", Label: "赭石", Hex: "#8a5a2b"},
	{Key: "sandalwood", Label: "紫檀", Hex: "#5b3a6b"},
	{Key: "graphite", Label: "石墨", Hex: "#3f4450"},
}

func normalizeHex(s string) (string, bool) {
	v := strings.TrimSpace(strings.ToLower(s))
	v = strings.TrimPrefix(v, "#")
	if len(v) == 3 {
		v = string([]byte{v[0], v[0], v[1], v[1], v[2], v[2]})
	}
	if len(v) != 6 {
		return "", false
	}
	for _, r := range v {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return "", false
		}
	}
	return "#" + v, true
}

func (a *App) accentHex() string {
	if h, ok := normalizeHex(a.st.Pref(prefAccent, "")); ok {
		return h
	}
	return ""
}

func (a *App) setAccentHex(hex string) {
	h, ok := normalizeHex(hex)
	if !ok {
		return
	}
	if err := a.st.SetPref(prefAccent, h); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.restyle()
}

func (a *App) rowDensity() string {
	switch a.vopts.density {
	case densityCompact, densityRoomy:
		return a.vopts.density
	}
	return densityComfortable
}

func (a *App) setRowDensity(density string) {
	switch density {
	case densityCompact, densityComfortable, densityRoomy:
	default:
		return
	}
	a.setUIDensity(density)
}

func colorMix(c s.Color, to s.Color, f float32) s.Color {
	f = max(0, min(f, 1))
	mix := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x) + (float64(y)-float64(x))*float64(f)))
	}
	return s.RGBA(mix(c.R, to.R), mix(c.G, to.G), mix(c.B, to.B), float32(c.A)/255)
}

func colorLuma(c s.Color) float64 {
	return 0.2126*float64(c.R)/255 + 0.7152*float64(c.G)/255 + 0.0722*float64(c.B)/255
}

func accentTextColor(c s.Color) s.Color {
	if colorLuma(c) > 0.62 {
		return s.RGB(24, 24, 27)
	}
	return s.RGB(255, 255, 255)
}

func (a *App) styledTheme(base *ui.Theme) *ui.Theme {
	var th ui.Theme
	if base != nil {
		th = *base
	} else {
		th = *ui.LightTheme()
	}
	m := margin(&th)
	th.Background = m.Paper
	th.Surface = m.Card
	th.Text = m.Ink
	th.TextMuted = m.InkTertiary
	th.Accent = m.Accent
	th.Warning = m.Warn
	th.Success = m.OK
	if th.Dark {
		th.SurfaceHover = s.Hex("#2a2d34")
		th.SurfacePressed = s.Hex("#343841")
		th.Border = s.Hex("#3a3e47")
		th.AccentHover = s.Hex("#b4c9e6")
		th.AccentPressed = colorMix(th.Accent, s.RGB(0, 0, 0), 0.16)
		th.AccentText = s.Hex("#0f1a2b")
		th.Danger = s.Hex("#f08a7b")
		th.Selection = th.Accent.Alpha(0.35)
		th.Focus = th.Accent.Alpha(0.50)
		th.Scrollbar = s.RGBA(255, 255, 255, 0.32)
	} else {
		th.SurfaceHover = s.Hex("#f4f3ef")
		th.SurfacePressed = s.Hex("#e8e7e1")
		th.Border = s.Hex("#dcdad3")
		th.AccentHover = s.Hex("#162944")
		th.AccentPressed = colorMix(th.Accent, s.RGB(0, 0, 0), 0.16)
		th.AccentText = s.Hex("#ffffff")
		th.Danger = s.Hex("#a3271b")
		th.Selection = th.Accent.Alpha(0.25)
		th.Focus = th.Accent.Alpha(0.45)
		th.Scrollbar = s.RGBA(0, 0, 0, 0.32)
	}
	th.Spacing = a.viewSpacing()
	th.FontSize = a.viewFontSize()
	hex := a.accentHex()
	if hex != "" {
		accent := s.Hex(hex)
		white, black := s.RGB(255, 255, 255), s.RGB(0, 0, 0)
		th.Accent = accent
		th.AccentText = accentTextColor(accent)
		th.AccentHover = colorMix(accent, white, 0.18)
		th.AccentPressed = colorMix(accent, black, 0.16)
		th.Selection = accent.Alpha(0.28)
		th.Focus = accent.Alpha(0.55)
	}
	return &th
}

func accentIsPreset(hex string) bool {
	if hex == "" {
		return true
	}
	for _, p := range accentPresets {
		if strings.EqualFold(hex, p.Hex) {
			return true
		}
	}
	return false
}

func colorSchemeIndex(pref string) int {
	switch pref {
	case "light":
		return 1
	case "dark":
		return 2
	}
	return 0
}

func densityIndex(density string) int {
	switch density {
	case densityCompact:
		return 0
	case densityRoomy:
		return 2
	}
	return 1
}

func (a *App) settingsAppearance() {
	c := ui.Current()
	sg := a.sig()
	scheme := ui.NewSignal(0)
	accent := ui.NewSignal("")
	accentText := ui.NewSignal("")
	accentPick := ui.NewSignal(false)
	well := ui.NewSignal(s.Color{})
	density := ui.NewSignal(1)
	fontScale := ui.NewSignal(1.0)
	quick := make(map[string]*ui.Signal[bool], len(quickActionDefs))
	for _, d := range quickActionDefs {
		quick[d.Key] = ui.NewSignal(true)
	}
	ui.Watch(func() int { return sg.lookRev.Get() + sg.prefsRev.Get() }, func(int, int) {
		hex := a.accentHex()
		scheme.Set(colorSchemeIndex(a.st.Pref(prefColorScheme, "auto")))
		accent.Set(hex)
		accentText.Set(hex)
		if hex != "" {
			well.Set(s.Hex(hex))
		} else {
			well.Set(margin(c.Theme()).Accent)
		}
		density.Set(densityIndex(a.rowDensity()))
		fontScale.Set(float64(a.viewFontScale()))
		for _, d := range quickActionDefs {
			quick[d.Key].Set(a.quickActionOn(d.Key))
		}
	})
	custom := func() bool { return !accentIsPreset(accent.Get()) }

	a.settingsHead(tr("外观"), tr("改了马上生效，下面的预览跟着变。"))

	a.settingsCard(func() {
		a.settingsRow(tr("配色方案"), "", func() {
			ui.Segmented(scheme, tr("自动"), tr("浅色"), tr("深色")).
				Style(s.FontSize(settingsRowLabel), s.Background(marginStyle.Margin)).Label(tr("配色方案")).OnChange(func() {
				if err := a.st.SetPref(prefColorScheme, []string{"auto", "light", "dark"}[scheme.Peek()]); err != nil {
					a.setStatus(err.Error())
					return
				}
				a.applyColorScheme()
			})
		})
		a.settingsRowSep()

		a.settingsRow(tr("主题色"), tr("按钮、选中行和开关用这个颜色"), func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup), s.NoShrink(true)).Children(func() {
				for _, p := range accentPresets {
					col := s.Hex(p.Hex)
					fixed := func() s.Color { return col }
					on := func() bool {
						cur := accent.Get()
						return strings.EqualFold(cur, p.Hex) || (cur == "" && p.Key == "ink-blue")
					}
					accentSwatch(tr(p.Label), fixed, on).OnClick(func() {
						a.setAccentHex(p.Hex)
						accentPick.Set(false)
					})
				}
				togglePick := func() { accentPick.Set(!accentPick.Peek()) }
				ui.Show(custom, func() {
					accentSwatch(tr("自选主题色"), well.Get, func() bool { return true }).OnClick(togglePick)
				}, func() {
					accentSwatchBase(tr("自选主题色")).
						Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border), hoverFade(s.Background(s.Palette.SurfaceHover))).
						OnClick(togglePick).Children(func() {
						ui.Icon(icons.Get("plus")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
				})
			})
		})
		ui.Show(func() bool { return accentPick.Get() || custom() }, func() {
			a.settingsRowSep()
			a.settingsRow(tr("自选颜色"), tr("点色块打开调色盘，或直接填色值"), func() {
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.ColorWell(well).Label(tr("自选色盘")).Tooltip(tr("打开调色盘")).OnChange(func() {
						w := well.Peek()
						a.setAccentHex(fmt.Sprintf("#%02x%02x%02x", w.R, w.G, w.B))
					})
					ui.TextInput(accentText).Placeholder("#1d3557").OnChange(func() {
						if h, ok := normalizeHex(accentText.Peek()); ok {
							a.setAccentHex(h)
						}
					}).Style(s.Width(86), s.FontSize(settingsRowDesc)).Label(tr("自选主题色色值"))
				})
			})
		})
	})

	a.settingsCap(tr("条目列表"), nil)
	a.settingsCard(func() {
		a.settingsRow(tr("行高"), "", func() {
			ui.Segmented(density, tr("紧凑"), tr("标准"), tr("宽松")).
				Style(s.FontSize(settingsRowLabel), s.Background(marginStyle.Margin)).Label(tr("行高")).OnChange(func() {
				a.setRowDensity([]string{densityCompact, densityComfortable, densityRoomy}[density.Peek()])
			})
		})
		a.settingsRowSep()

		a.settingsRow(tr("字号"), "", func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text("A").Style(s.FontSize(11))
				ui.Slider(fontScale, 0.77, 1.85).Style(s.Width(156)).Label(tr("字号")).OnChange(func() {
					a.setFontSize(strconv.FormatFloat(fontScale.Peek(), 'f', 2, 64))
				})
				ui.Text("A").Style(s.FontSize(16))
				ui.Box().Style(s.Width(38), s.Align(s.End)).Children(func() {
					ui.Text(func() string {
						return strconv.FormatFloat(math.Round(fontScale.Get()*100), 'f', 0, 64) + "%"
					}).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
		})
		appearancePreview(density, fontScale)
	})

	a.settingsCap(tr("条目右栏顶部的按钮"), nil)
	a.settingsCard(func() {
		a.settingsRow(tr("预览"), "", func() {
			ui.Row().Style(s.Gap(spaceTight), s.Padding(spaceTight), s.Radius(8), s.Align(s.Center),
				s.Background(marginStyle.Margin), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
				for _, d := range quickActionDefs {
					ui.Show(quick[d.Key], func() {
						ui.Box().Style(s.Width(28), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
							s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Tooltip(tr(d.Label)).Children(func() {
							ui.Icon(icons.Get(d.Icon)).Style(s.FontSize(15))
						})
					})
				}
				ui.Show(func() bool {
					for _, on := range quick {
						if on.Get() {
							return false
						}
					}
					return true
				}, func() {
					ui.Text(tr("已全部隐藏")).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.Padding(spaceTight, spaceGroup))
				})
			})
		})
		a.settingsRowSep()

		a.settingsStackRow("", "", func() {
			ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Width(s.Fill), s.GapY(spacePair), s.GapX(spaceInset), s.Padding(spaceHair, 0)).Children(func() {
				for _, d := range quickActionDefs {
					on := quick[d.Key]
					ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
						ui.Checkbox(on, "").Label(tr(d.Label)).OnChange(func() {
							a.setQuickAction(d.Key, on.Peek())
						})
						ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Grow(1), s.MinWidth(0)).OnClick(func() {
							on.Set(!on.Peek())
							a.setQuickAction(d.Key, on.Peek())
						}).Children(func() {
							ui.Icon(icons.Get(d.Icon)).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							ui.Text(tr(d.Label)).Style(s.FontSize(settingsRowLabel), s.SingleLine(true))
						})
					})
				}
			})
		})
	})
}

func accentSwatchBase(label string) ui.Element {
	return ui.ButtonBase().Style(s.Width(26), s.Height(26), s.Radius(999), s.NoShrink(true),
		s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center)).Label(label).Tooltip(label)
}

func accentSwatch(label string, color func() s.Color, on func() bool) ui.Element {
	return accentSwatchBase(label).
		Style(s.Background(color), s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.12))).
		Children(func() {
			ui.Show(on, func() {
				ui.Icon(icons.Get("check")).Style(s.FontSize(13), s.TextColor(func() s.Color { return accentTextColor(color()) }))
			})
		})
}

func appearancePreview(density *ui.Signal[int], fontScale *ui.Signal[float64]) {
	rows := []struct {
		title  string
		author string
		year   string
	}{
		{"Attention Is All You Need", tr("Vaswani 等"), "2017"},
		{tr("百年孤独"), tr("加西亚·马尔克斯"), "1967"},
		{"Deep Residual Learning for Image Recognition", tr("He 等"), "2016"},
	}
	rowPad := func() s.Edges { return s.Pad(float32(4+2*density.Get()), 10) }
	titleSize := func() float32 { return 13 * float32(fontScale.Get()) }
	metaSize := func() float32 { return 12 * float32(fontScale.Get()) }
	meta := s.Of(s.FontSize(metaSize), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	ui.Column().Style(s.Width(s.Fill), s.Padding(spaceTight, spaceGroup, spaceGroup, spaceGroup), s.Background(s.Palette.Surface), s.Radius(0, 0, 9, 9)).Children(func() {
		for i, r := range rows {
			el := ui.Row().Style(s.Width(s.Fill), s.Padding(rowPad), s.Gap(spaceGroup), s.Radius(6), s.Align(s.Center))
			if i == 0 {
				el.Style(s.Background(s.Palette.Accent.Alpha(0.14)))
			}
			el.Children(func() {
				ui.Text(r.title).Style(s.FontSize(titleSize), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				ui.Box().Style(s.Width(106), s.NoShrink(true)).Children(func() {
					ui.Text(r.author).Style(meta)
				})
				ui.Box().Style(s.Width(34), s.Align(s.End), s.NoShrink(true)).Children(func() {
					ui.Text(r.year).Style(meta)
				})
			})
		}
	})
}
