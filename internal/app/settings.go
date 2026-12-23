package app

import (
	"context"
	"fmt"
	"os"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

func (a *App) openSettings() {
	bumpRev(a.setSig().route)
	if a.settingsWin != nil {
		a.settingsWin.Focus()
		return
	}
	a.styleIDs = map[string]string{}
	a.loadStyles()
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("Gotero 设置"),
		Width:     760,
		Height:    560,
		MinWidth:  640,
		MinHeight: 440,
		Content:   ui.View(a.settingsView),
	})
	a.settingsWin.OnClosed(func() { a.settingsWin = nil })
	a.settingsWin.Show()
	a.settingsWin.Focus()
}

func (a *App) openAnnotColorSettings() {
	a.set.pane = paneReader
	a.openSettingsFn()
	bumpRev(a.setSig().route)
}

func (a *App) loadStyles() {
	a.readStyles()
	bumpRev(a.setSig().styles)
}

func (a *App) readStyles() {
	ctx := context.Background()
	if err := a.seedStyles(); err != nil {
		a.setStatus(tr("样式加载失败：") + err.Error())
	}
	styles, err := a.st.List(ctx)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.styles = a.styles[:0]
	a.styleIDs = map[string]string{}
	for _, s := range styles {
		if s.Hidden {
			continue
		}
		a.styles = append(a.styles, s.Title)
		a.styleIDs[s.Title] = s.ID
	}
	cur := a.st.Pref("cite.style", "")
	a.setStyle = ""
	for _, s := range styles {
		if s.ID == cur {
			a.setStyle = s.Title
		}
	}
	if a.setStyle == "" && len(a.styles) > 0 {
		a.setStyle = a.styles[0]
	}
}

const (
	paneGeneral = iota
	paneSync
	paneCapture
	paneExport
	paneCite
	paneReader
	paneRank
	paneAdvanced
	paneShortcuts
	paneTranslate
	paneCited
	paneTags
	paneTerms
	paneAppearance
	paneMenus
	panePlugins
	paneAI
	paneOCR
	paneBilingual
)

var (
	paneKeys  = []string{"general", "sync", "capture", "export", "cite", "reader", "rank", "advanced", "keys", "translate", "cited", "tags", "terms", "appearance", "menus", "plugins", "ai", "ocr", "bilingual"}
	paneNames = []string{"常规", "同步", "浏览器扩展", "导出", "引用", "阅读器", "期刊分区", "高级", "快捷键", "翻译", "被引次数", "标签", "术语库", "外观", "菜单管理", "插件", "AI 问答", "文字识别", "双语对照"}
	paneIcons = []string{"settings", "refresh-cw", "puzzle", "file-text", "quote", "book-open", "graduation-cap", "app-window", "keyboard", "languages", "newspaper", "tag", "book", "palette", "list", "layout-grid", "message-square-text", "text-select", "align-left"}
)

type settingsNavGroup struct {
	title string
	panes []int
}

var settingsNavGroups = []settingsNavGroup{
	{panes: []int{paneGeneral, paneAppearance, paneShortcuts, paneMenus, paneAdvanced}},
	{title: "文库", panes: []int{paneSync, paneCapture, paneTags, paneCite, paneExport}},
	{title: "阅读", panes: []int{paneReader}},
	{title: "插件", panes: []int{panePlugins}},
}

type settingsNavEntry struct {
	pane  int
	plug  string
	label string
	icon  string
	off   bool
}

func (e settingsNavEntry) key() string {
	if e.plug != "" {
		return "plug:" + e.plug
	}
	return paneKeys[e.pane]
}

func settingsNavOrder() []int {
	out := make([]int, 0, len(paneKeys))
	for _, g := range settingsNavGroups {
		out = append(out, g.panes...)
	}
	return out
}

func (a *App) settingsNavEntries() [][]settingsNavEntry {
	out := make([][]settingsNavEntry, 0, len(settingsNavGroups))
	for _, g := range settingsNavGroups {
		var es []settingsNavEntry
		for _, idx := range g.panes {
			es = append(es, settingsNavEntry{pane: idx, label: tr(paneNames[idx]), icon: paneIcons[idx]})
			if idx == panePlugins {
				for _, pg := range a.pluginPages() {
					es = append(es, settingsNavEntry{pane: panePlugins, plug: pg.key, label: pg.name, icon: pg.icon, off: !pg.on})
				}
			}
		}
		out = append(out, es)
	}
	return out
}

func (a *App) settingsNavFlat() []settingsNavEntry {
	var out []settingsNavEntry
	for _, g := range a.settingsNavEntries() {
		out = append(out, g...)
	}
	return out
}

func (a *App) settingsNavCurrent(e settingsNavEntry) bool {
	if e.pane != a.settingsPaneIndex() {
		return false
	}
	if e.pane != panePlugins {
		return true
	}
	return e.plug == a.set.plug
}

func (a *App) stepSettingsPane(delta int) {
	a.routeSettingsPane()
	order := a.settingsNavFlat()
	if len(order) == 0 {
		return
	}
	pos := 0
	for i, e := range order {
		if a.settingsNavCurrent(e) {
			pos = i
			break
		}
	}
	next := pos + delta
	if next < 0 {
		next = 0
	} else if next >= len(order) {
		next = len(order) - 1
	}
	a.selectSettingsEntry(order[next])
}

func (a *App) selectSettingsEntry(e settingsNavEntry) {
	a.set.pane = e.pane
	a.set.plug = e.plug
	bumpRev(a.setSig().route)
}

func (a *App) routeSettingsPane() {
	if a.set.pane == panePlugins || a.set.pane < 0 || a.set.pane >= len(paneKeys) {
		return
	}
	for _, p := range builtinPlugins() {
		if p.Pane >= 0 && p.Pane == a.set.pane {
			a.set.pane = panePlugins
			a.set.plug = builtinPluginKey(p.ID)
			return
		}
	}
}

func (a *App) settingsPaneIndex() int {
	n := len(paneKeys)
	if a.set.pane < 0 || a.set.pane >= n {
		return 0
	}
	return a.set.pane
}

func (a *App) settingsPaneName(i int) string {
	if i < 0 || i >= len(paneNames) {
		return tr(paneNames[0])
	}
	return tr(paneNames[i])
}

func (a *App) settingsNav() {
	c := ui.Current()
	a.routeSettingsPane()
	nav := ui.ScrollView().
		Focusable().
		FocusRing(false).
		Label(tr("设置分区")).
		Role(ui.RoleTree)
	nav.Style(s.Width(180), s.Height(s.Fill), s.NoShrink(true), s.Padding(spaceGroup), s.Gap(spaceTight),
		s.Background(func() s.Color { return marginColor(c.Theme()) }),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border))
	nav.OnShortcut(0, ui.KeyDown, func() { a.stepSettingsPane(1) })
	nav.OnShortcut(0, ui.KeyUp, func() { a.stepSettingsPane(-1) })
	nav.OnShortcut(0, ui.KeyHome, func() {
		if order := a.settingsNavFlat(); len(order) > 0 {
			a.selectSettingsEntry(order[0])
		}
	})
	nav.OnShortcut(0, ui.KeyEnd, func() {
		if order := a.settingsNavFlat(); len(order) > 0 {
			a.selectSettingsEntry(order[len(order)-1])
		}
	})
	nav.Children(func() {
		ui.DynamicOn(a.setSig().plugins.Get, func(int) {
			for gi, g := range a.settingsNavEntries() {
				if title := settingsNavGroups[gi].title; title != "" {
					ui.Text(tr(title)).Style(s.Margin(spacePair, 0, 0, 0), s.Padding(0, spaceGroup), s.FontSize(12), s.FontWeight(600),
						s.LineHeight(1.33), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				}
				for _, e := range g {
					a.settingsNavRow(nav, e)
				}
			}
		})
	})
}

func (a *App) settingsNavRow(nav ui.Element, e settingsNavEntry) {
	c := ui.Current()
	chosen := ui.NewMemo(func() bool {
		a.setSig().route.Get()
		return a.settingsNavCurrent(e)
	})
	hovered := ui.NewSignal(false)
	row := ui.Row().
		Role(ui.RoleTreeItem).
		Label(e.label).
		AccessSelected(chosen.Get).
		OnHover(hovered.Set).
		OnClick(func() {
			a.selectSettingsEntry(e)
			nav.Focus()
		})
	row.Style(s.Width(s.Fill), s.Height(28), s.NoShrink(true), s.Padding(0, spaceGroup), s.Gap(spaceGroup), s.Radius(8),
		s.Align(s.Center), s.BorderWidth(1), s.Dynamic(func() s.Attr {
			t := c.Theme()
			text := t.Resolve(t.Text)
			if !chosen.Get() {
				return s.Of(s.BorderColor(s.Transparent), hoverFade(s.Background(text.Alpha(0.04))))
			}
			ring := text.Alpha(0.09)
			if nav.Focused() {
				ring = t.Resolve(t.Accent).Alpha(0.45)
			}
			return s.Of(s.Background(s.Palette.Surface), s.BorderColor(ring),
				s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: text.Alpha(0.06)}))
		}))
	row.Children(func() {
		icons.Animated(e.icon, icons.AnimOptions{
			Size:    15,
			Hovered: hovered.Get,
			ColorFunc: func() s.Color {
				if chosen.Get() {
					return s.Palette.Accent
				}
				if hovered.Get() {
					return s.Palette.Text
				}
				return s.Palette.TextMuted
			},
		})
		ui.Text(e.label).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.Dynamic(func() s.Attr {
			weight, color := s.FontWeight(400), s.Palette.Text
			if chosen.Get() {
				weight = s.FontWeight(500)
			} else if e.off {
				color = s.Palette.TextMuted
			}
			return s.Of(weight, s.TextColor(color))
		}))
	})
}

func (a *App) settingsView() {
	a.useTheme()
	a.langScope(func() {
		route, prefs := a.setSig().route, a.sig().prefsRev
		a.routeSettingsPane()
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(s.Palette.Background)).Children(func() {
			a.settingsNav()
			ui.DynamicOn(func() string {
				route.Get()
				a.routeSettingsPane()
				return a.settingsBodyKey()
			}, func(string) {
				ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Shrink(1), s.MinWidth(0),
					s.Padding(spaceSection, spaceSection, spaceSection, spaceSection), s.Gap(spaceGroup)).Children(func() {
					ui.DynamicOn(prefs.Get, func(int) { a.settingsBody() })
				})
			})
		})
	})
}

func (a *App) settingsBody() {
	switch a.settingsPaneIndex() {
	case paneSync:
		a.settingsSync()
	case paneCapture:
		a.captureExtPane()
	case paneExport:
		a.settingsExport()
		a.autobibSettings()
	case paneCite:
		a.settingsCite()
	case paneReader:
		a.settingsReader()
	case paneAdvanced:
		a.settingsAdvanced()
	case paneShortcuts:
		a.settingsKeys()
	case paneTags:
		a.settingsTags()
	case paneAppearance:
		a.settingsAppearance()
	case paneMenus:
		a.settingsMenus()
	case panePlugins:
		if a.set.plug == "" {
			a.settingsPlugins()
		} else {
			a.pluginPageView(a.set.plug)
		}
	default:
		a.settingsGeneral()
	}
}

func (a *App) settingsBodyKey() string {
	if a.settingsPaneIndex() == panePlugins && a.set.plug != "" {
		return a.set.plug
	}
	return paneKeys[a.settingsPaneIndex()]
}

func (a *App) logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if a.dbg.record(3, msg) {
		return
	}
	fmt.Fprintln(os.Stderr, msg)
}
