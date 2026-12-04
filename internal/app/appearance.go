package app

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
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
	a.set.accent = h
	a.invalidate()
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

func colorMix(c ui.Color, to ui.Color, f float32) ui.Color {
	f = max(0, min(f, 1))
	mix := func(x, y uint8) uint8 {
		return uint8(math.Round(float64(x) + (float64(y)-float64(x))*float64(f)))
	}
	return ui.RGBA(mix(c.R, to.R), mix(c.G, to.G), mix(c.B, to.B), float32(c.A)/255)
}

func colorLuma(c ui.Color) float64 {
	return 0.2126*float64(c.R)/255 + 0.7152*float64(c.G)/255 + 0.0722*float64(c.B)/255
}

func accentTextColor(c ui.Color) ui.Color {
	if colorLuma(c) > 0.62 {
		return ui.RGB(24, 24, 27)
	}
	return ui.RGB(255, 255, 255)
}

func (a *App) styledTheme(base *ui.Theme) *ui.Theme {
	var th ui.Theme
	if base != nil {
		th = *base
	} else {
		th = *ui.LightTheme()
	}
	if th.Dark {
		th.Background = ui.Hex("#16181c")
		th.Surface = ui.Hex("#22252b")
		th.SurfaceHover = ui.Hex("#2a2d34")
		th.SurfacePressed = ui.Hex("#343841")
		th.Border = ui.Hex("#3a3e47")
		th.Text = ui.Hex("#ecebe6")
		th.TextMuted = ui.Hex("#858a95")
		th.Accent = ui.Hex("#9db8dc")
		th.AccentHover = ui.Hex("#b4c9e6")
		th.AccentPressed = colorMix(th.Accent, ui.RGB(0, 0, 0), 0.16)
		th.AccentText = ui.Hex("#0f1a2b")
		th.Danger = ui.Hex("#f08a7b")
		th.Warning = ui.Hex("#e0a458")
		th.Success = ui.Hex("#6dbb88")
		th.Selection = th.Accent.Alpha(0.35)
		th.Focus = th.Accent.Alpha(0.50)
		th.Scrollbar = ui.RGBA(255, 255, 255, 0.32)
	} else {
		th.Background = ui.Hex("#fbfbf9")
		th.Surface = ui.Hex("#ffffff")
		th.SurfaceHover = ui.Hex("#f4f3ef")
		th.SurfacePressed = ui.Hex("#e8e7e1")
		th.Border = ui.Hex("#dcdad3")
		th.Text = ui.Hex("#111318")
		th.TextMuted = ui.Hex("#7b8291")
		th.Accent = ui.Hex("#1d3557")
		th.AccentHover = ui.Hex("#162944")
		th.AccentPressed = colorMix(th.Accent, ui.RGB(0, 0, 0), 0.16)
		th.AccentText = ui.Hex("#ffffff")
		th.Danger = ui.Hex("#a3271b")
		th.Warning = ui.Hex("#b06a1b")
		th.Success = ui.Hex("#2f7a4b")
		th.Selection = th.Accent.Alpha(0.25)
		th.Focus = th.Accent.Alpha(0.45)
		th.Scrollbar = ui.RGBA(0, 0, 0, 0.32)
	}
	th.Spacing = a.viewSpacing()
	th.FontSize = a.viewFontSize()
	hex := a.accentHex()
	if hex != "" {
		accent := ui.Hex(hex)
		white, black := ui.RGB(255, 255, 255), ui.RGB(0, 0, 0)
		th.Accent = accent
		th.AccentText = accentTextColor(accent)
		th.AccentHover = colorMix(accent, white, 0.18)
		th.AccentPressed = colorMix(accent, black, 0.16)
		th.Selection = accent.Alpha(0.28)
		th.Focus = accent.Alpha(0.55)
	}
	return &th
}

func (a *App) settingsAppearance(c *ui.Context) {
	a.settingsSection(c, tr("配色方案"))
	scheme := 0
	switch a.st.Pref(prefColorScheme, "auto") {
	case "light":
		scheme = 1
	case "dark":
		scheme = 2
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("配色方案："))
		if !ui.Segmented(c.Key("appearance.colorScheme"), &scheme, tr("自动"), tr("浅色"), tr("深色")).FontSize(settingsTextSize).Background(marginColor(c.Theme())).Changed() {
			return
		}
		if err := a.st.SetPref(prefColorScheme, []string{"auto", "light", "dark"}[scheme]); err != nil {
			a.setStatus(err.Error())
		} else {
			a.applyColorScheme()
		}
	})

	a.settingsSection(c, tr("主题色"))
	a.settingsHint(c, tr("选一个预设颜色，或者填一个自己的颜色，整个界面马上跟着换。"))
	cur := a.accentHex()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		for _, p := range accentPresets {
			preset := p
			on := strings.EqualFold(cur, preset.Hex)
			b := ui.ButtonBase(c.Key("accent:"+preset.Key)).Size(26, 26).Radius(7).Shrink(0).
				Label(tr(preset.Label)).Tooltip(tr(preset.Label))
			b.Background(ui.Hex(preset.Hex))
			if on || b.Hovered() {
				b.Border(2, c.Theme().Text)
			} else {
				b.Border(1, c.Theme().Border)
			}
			if b.Clicked() {
				a.setAccentHex(preset.Hex)
			}
		}
	})
	if !a.set.accentOwn {
		a.set.accent = cur
		a.set.accentOwn = true
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("自选颜色："))
		if ui.TextInput(c, &a.set.accent).Width(110).FontSize(settingsTextSize).Label(tr("自选主题色")).Placeholder("#2563eb").Changed() {
			if h, ok := normalizeHex(a.set.accent); ok {
				a.setAccentHex(h)
			}
		}
		a.settingsHint(c, tr("填 #rrggbb，例如 #2563eb"))
	})

	a.settingsSection(c, tr("列表行高"))
	density := a.rowDensity()
	idx := 1
	switch density {
	case densityCompact:
		idx = 0
	case densityRoomy:
		idx = 2
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("行高："))
		if ui.Segmented(c, &idx, tr("紧凑"), tr("标准"), tr("宽松")).FontSize(settingsTextSize).Changed() {
			a.setRowDensity([]string{densityCompact, densityComfortable, densityRoomy}[idx])
		}
	})

	a.settingsSection(c, tr("字体大小"))
	if a.set.fontScale <= 0 {
		a.set.fontScale = float64(a.viewFontScale())
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("大小："))
		if ui.Slider(c, &a.set.fontScale, 0.77, 1.85).Width(220).Label(tr("字体大小")).Changed() {
			a.setFontSize(strconv.FormatFloat(a.set.fontScale, 'f', 2, 64))
		}
		a.settingsHint(c, strings.TrimSuffix(strconv.FormatFloat(a.set.fontScale*100, 'f', 0, 64), ".0")+"%")
	})

	a.settingsSection(c, tr("预览"))
	a.appearancePreview(c)

	a.settingsSection(c, tr("条目侧栏按钮"))
	a.settingsHint(c, tr("右侧栏顶部那一排小按钮，想显示哪些就勾哪些。"))
	for _, d := range quickActionDefs {
		def := d
		on := a.quickActionOn(def.Key)
		if ui.Checkbox(c, &on, tr(def.Label)).FontSize(settingsTextSize).Changed() {
			a.setQuickAction(def.Key, on)
		}
	}
}

func (a *App) appearancePreview(c *ui.Context) {
	th := a.styledTheme(c.Theme())
	ui.Themed(c, th).Fill().Padding(10, 12).Radius(8).Background(th.Background).Border(1, th.Border).Children(func() {
		ui.Column(c).Fill().Children(func() {
			for i, row := range []string{tr("小说的艺术 — 米兰·昆德拉"), tr("百年孤独 — 加西亚·马尔克斯"), tr("追忆似水年华 — 普鲁斯特")} {
				el := ui.Row(c).Padding(4, 8).Gap(8).AlignItems(ui.Center)
				if i == 0 {
					el.Background(th.Accent.Alpha(0.18))
				}
				el.Children(func() {
					ui.Text(c, row).FontSize(12.5)
					ui.Spacer(c)
					ui.Text(c, "2024").FontSize(11).TextColor(th.TextMuted)
				})
			}
			ui.Row(c).Padding(6, 0, 0, 0).Gap(6).Children(func() {
				ui.Text(c, tr("按钮")).FontSize(11.5).Padding(4, 10).Radius(5).Background(th.Accent).TextColor(th.AccentText)
				ui.Text(c, trCtx("badge", "标签")).FontSize(11.5).Padding(4, 8).Radius(999).Background(th.SurfaceHover).TextColor(th.Text)
			})
		})
	})
}
