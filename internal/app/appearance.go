package app

import (
	"fmt"
	"math"
	"strconv"
	"strings"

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
	m := margin(&th)
	th.Background = m.Paper
	th.Surface = m.Card
	th.Text = m.Ink
	th.TextMuted = m.InkTertiary
	th.Accent = m.Accent
	th.Warning = m.Warn
	th.Success = m.OK
	if th.Dark {
		th.SurfaceHover = ui.Hex("#2a2d34")
		th.SurfacePressed = ui.Hex("#343841")
		th.Border = ui.Hex("#3a3e47")
		th.AccentHover = ui.Hex("#b4c9e6")
		th.AccentPressed = colorMix(th.Accent, ui.RGB(0, 0, 0), 0.16)
		th.AccentText = ui.Hex("#0f1a2b")
		th.Danger = ui.Hex("#f08a7b")
		th.Selection = th.Accent.Alpha(0.35)
		th.Focus = th.Accent.Alpha(0.50)
		th.Scrollbar = ui.RGBA(255, 255, 255, 0.32)
	} else {
		th.SurfaceHover = ui.Hex("#f4f3ef")
		th.SurfacePressed = ui.Hex("#e8e7e1")
		th.Border = ui.Hex("#dcdad3")
		th.AccentHover = ui.Hex("#162944")
		th.AccentPressed = colorMix(th.Accent, ui.RGB(0, 0, 0), 0.16)
		th.AccentText = ui.Hex("#ffffff")
		th.Danger = ui.Hex("#a3271b")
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
	t := c.Theme()
	a.settingsHead(c, tr("外观"), tr("改了马上生效，下面的预览跟着变。"))

	a.settingsCard(c, func() {
		scheme := 0
		switch a.st.Pref(prefColorScheme, "auto") {
		case "light":
			scheme = 1
		case "dark":
			scheme = 2
		}
		a.settingsRow(c, tr("配色方案"), "", func() {
			if ui.Segmented(c.Key("appearance.colorScheme"), &scheme, tr("自动"), tr("浅色"), tr("深色")).
				FontSize(settingsRowLabel).Background(marginColor(t)).Label(tr("配色方案")).Changed() {
				if err := a.st.SetPref(prefColorScheme, []string{"auto", "light", "dark"}[scheme]); err != nil {
					a.setStatus(err.Error())
				} else {
					a.applyColorScheme()
				}
			}
		})
		a.settingsRowSep(c)

		cur := a.accentHex()
		if !a.set.accentOwn {
			a.set.accent = cur
			a.set.accentOwn = true
		}
		preset := false
		for _, p := range accentPresets {
			if strings.EqualFold(cur, p.Hex) || (cur == "" && p.Key == "ink-blue") {
				preset = true
			}
		}
		a.settingsRow(c, tr("主题色"), tr("按钮、选中行和开关用这个颜色"), func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				for _, p := range accentPresets {
					p := p
					on := strings.EqualFold(cur, p.Hex) || (cur == "" && p.Key == "ink-blue")
					if a.accentSwatch(c, t, "accent:"+p.Key, tr(p.Label), ui.Hex(p.Hex), on, false) {
						a.setAccentHex(p.Hex)
						a.set.accentPick = false
					}
				}
				own := t.Accent
				if !preset && cur != "" {
					own = ui.Hex(cur)
				}
				if a.accentSwatch(c, t, "accent:custom", tr("自选主题色"), own, !preset, preset) {
					a.set.accentPick = !a.set.accentPick
				}
			})
		})
		if a.set.accentPick || !preset {
			a.settingsRowSep(c)
			wellColor := t.Accent
			if cur != "" {
				wellColor = ui.Hex(cur)
			}
			a.settingsRow(c, tr("自选颜色"), tr("点色块打开调色盘，或直接填色值"), func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
					if ui.ColorWell(c.Key("appearance.accent.well"), &wellColor).Label(tr("自选色盘")).Tooltip(tr("打开调色盘")).Changed() {
						a.setAccentHex(fmt.Sprintf("#%02x%02x%02x", wellColor.R, wellColor.G, wellColor.B))
					}
					if ui.TextInput(c.Key("appearance.accent.input"), &a.set.accent).Width(86).FontSize(settingsRowDesc).Label(tr("自选主题色色值")).Placeholder("#1d3557").Changed() {
						if h, ok := normalizeHex(a.set.accent); ok {
							a.setAccentHex(h)
						}
					}
				})
			})
		}
	})

	a.settingsCap(c, tr("条目列表"), nil)
	a.settingsCard(c, func() {
		density := a.rowDensity()
		idx := 1
		switch density {
		case densityCompact:
			idx = 0
		case densityRoomy:
			idx = 2
		}
		a.settingsRow(c, tr("行高"), "", func() {
			if ui.Segmented(c.Key("appearance.density"), &idx, tr("紧凑"), tr("标准"), tr("宽松")).
				FontSize(settingsRowLabel).Background(marginColor(t)).Label(tr("行高")).Changed() {
				a.setRowDensity([]string{densityCompact, densityComfortable, densityRoomy}[idx])
			}
		})
		a.settingsRowSep(c)

		if a.set.fontScale <= 0 {
			a.set.fontScale = float64(a.viewFontScale())
		}
		a.settingsRow(c, tr("字号"), "", func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "A").FontSize(11).TextColor(t.Text)
				if ui.Slider(c.Key("appearance.fontScale"), &a.set.fontScale, 0.77, 1.85).Width(156).Label(tr("字号")).Changed() {
					a.setFontSize(strconv.FormatFloat(a.set.fontScale, 'f', 2, 64))
				}
				ui.Text(c, "A").FontSize(16).TextColor(t.Text)
				pct := strconv.FormatFloat(math.Round(a.set.fontScale*100), 'f', 0, 64) + "%"
				ui.Box(c).Width(38).AlignItems(ui.End).Children(func() {
					ui.Text(c, pct).FontSize(settingsRowDesc).TextColor(t.TextMuted).SingleLine()
				})
			})
		})
		a.appearancePreview(c)
	})

	a.settingsCap(c, tr("条目右栏顶部的按钮"), nil)
	a.settingsCard(c, func() {
		a.settingsRow(c, tr("预览"), "", func() {
			ui.Row(c).Gap(2).Padding(4).Radius(8).Background(marginColor(t)).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
				shown := 0
				for _, d := range quickActionDefs {
					if !a.quickActionOn(d.Key) {
						continue
					}
					shown++
					ui.Box(c).Size(28, 26).Radius(6).Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Justify(ui.Center).Tooltip(tr(d.Label)).Children(func() {
						ui.Icon(c, icons.Get(d.Icon)).FontSize(15).TextColor(t.Text)
					})
				}
				if shown == 0 {
					ui.Text(c, tr("已全部隐藏")).FontSize(settingsRowDesc).TextColor(t.TextMuted).Padding(3, 8)
				}
			})
		})
		a.settingsRowSep(c)

		a.settingsStackRow(c, "", "", func() {
			ui.Grid(c).Columns(2).FillWidth().GapY(10).GapX(16).Padding(2, 0).Children(func() {
				for _, d := range quickActionDefs {
					def := d
					on := a.quickActionOn(def.Key)
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						if ui.Checkbox(c.Key("appearance.qa."+def.Key), &on, "").Label(tr(def.Label)).Changed() {
							a.setQuickAction(def.Key, on)
						}
						lbl := ui.Row(c).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Grow(1).MinWidth(0)
						lbl.Children(func() {
							ui.Icon(c, icons.Get(def.Icon)).FontSize(14).TextColor(t.TextMuted).Shrink(0)
							ui.Text(c, tr(def.Label)).FontSize(settingsRowLabel).TextColor(t.Text).SingleLine()
						})
						if lbl.Clicked() {
							a.setQuickAction(def.Key, !on)
						}
					})
				}
			})
		})
	})
}

func (a *App) accentSwatch(c *ui.Context, t *ui.Theme, key, label string, col ui.Color, on, plus bool) bool {
	b := ui.ButtonBase(c.Key(key)).Size(26, 26).Radius(999).Shrink(0).Cursor(ui.CursorPointer).
		AlignItems(ui.Center).Justify(ui.Center).Label(label).Tooltip(label)
	if plus {
		b.Border(1, t.Border)
		hovered := b.Hovered()
		if hovered {
			b.Background(t.SurfaceHover)
		}
		hoverFade(b, hovered)
	} else {
		b.Background(col).Border(1, t.Text.Alpha(0.12))
	}
	b.Children(func() {
		switch {
		case plus:
			ui.Icon(c, icons.Get("plus")).FontSize(13).TextColor(t.TextMuted)
		case on:
			ui.Icon(c, icons.Get("check")).FontSize(13).TextColor(accentTextColor(col))
		}
	})
	return b.Clicked()
}

func (a *App) appearancePreview(c *ui.Context) {
	th := a.styledTheme(c.Theme())
	scale := a.viewFontScale()
	if scale <= 0 {
		scale = 1
	}
	rowPadV := float32(6)
	switch a.rowDensity() {
	case densityCompact:
		rowPadV = 4
	case densityRoomy:
		rowPadV = 8
	}
	titleSize := float32(13) * scale
	metaSize := float32(12) * scale
	rows := []struct {
		title  string
		author string
		year   string
	}{
		{"Attention Is All You Need", tr("Vaswani 等"), "2017"},
		{tr("百年孤独"), tr("加西亚·马尔克斯"), "1967"},
		{"Deep Residual Learning for Image Recognition", tr("He 等"), "2016"},
	}
	ui.Themed(c, th).FillWidth().Padding(4, 6, 8, 6).Background(th.Surface).Radius(0, 0, 9, 9).Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			for i, r := range rows {
				el := ui.Row(c).FillWidth().Padding(rowPadV, 10).Gap(10).Radius(6).AlignItems(ui.Center)
				if i == 0 {
					el.Background(th.Accent.Alpha(0.14))
				}
				el.Children(func() {
					ui.Text(c, r.title).FontSize(titleSize).TextColor(th.Text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
					ui.Box(c).Width(106).Shrink(0).Children(func() {
						ui.Text(c, r.author).FontSize(metaSize).TextColor(th.TextMuted).SingleLine()
					})
					ui.Box(c).Width(34).AlignItems(ui.End).Shrink(0).Children(func() {
						ui.Text(c, r.year).FontSize(metaSize).TextColor(th.TextMuted).SingleLine()
					})
				})
			}
		})
	})
}
