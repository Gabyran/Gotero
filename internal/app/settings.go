//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

func (a *App) openSettings() {
	if a.settingsWin != nil {
		a.settingsWin.Focus()
		return
	}
	a.styleIDs = map[string]string{}
	a.loadStyles()
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("gotero 设置"),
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
	a.invalidate()
}

func (a *App) loadStyles() {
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
	a.set.pane = order[next].pane
	a.set.plug = order[next].plug
}

func (a *App) selectSettingsEntry(e settingsNavEntry) {
	a.set.pane = e.pane
	a.set.plug = e.plug
}

// routeSettingsPane 把旧的插件分区编号转成对应的插件页。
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

func (a *App) settingsNav(c *ui.Context) {
	t := c.Theme()
	a.routeSettingsPane()
	nav := ui.Scroll(c.Key("settings.nav")).
		Width(180).FillHeight().Shrink(0).
		Padding(6, 10).Gap(1).
		Background(marginColor(t)).
		BorderWidth(0, 1, 0, 0).BorderColor(t.Border).
		Focusable().FocusRing(false).
		Label(tr("设置分区")).Role(ui.RoleTree)
	navFocused := nav.Focused()
	nav.OnShortcut(0, ui.KeyDown, func() {
		a.stepSettingsPane(1)
	})
	nav.OnShortcut(0, ui.KeyUp, func() {
		a.stepSettingsPane(-1)
	})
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
		for gi, g := range a.settingsNavEntries() {
			if title := settingsNavGroups[gi].title; title != "" {
				ui.Text(c, tr(title)).
					Margin(8, 0, 0, 0).Padding(1, 8).
					FontSize(12).FontWeight(600).LineHeight(1.33).
					TextColor(t.TextMuted).Shrink(0)
			}
			for _, e := range g {
				e := e
				label := e.label
				chosen := a.settingsNavCurrent(e)
				row := ui.Row(c.Key("nav:"+e.key())).
					FillWidth().Height(32).Shrink(0).
					Padding(0, 7).Gap(9).Radius(8).
					AlignItems(ui.Center).
					Role(ui.RoleTreeItem).Label(label)
				iconColor := t.TextMuted
				weight := 400
				if chosen {
					ring := t.Text.Alpha(0.09)
					if navFocused {
						ring = t.Accent.Alpha(0.45)
					}
					row.Background(t.Surface).Border(1, ring).Shadow(0, 1, 2, 0, t.Text.Alpha(0.06))
					iconColor = t.Accent
					weight = 500
				} else {
					row.Border(1, ui.Transparent)
					if row.Hovered() {
						row.Background(t.Text.Alpha(0.04))
					}
				}
				row.OnClick(func() {
					a.selectSettingsEntry(e)
					nav.Focus()
				})
				textColor := t.Text
				if e.off && !chosen {
					textColor = t.TextMuted
				}
				row.Children(func() {
					ui.Icon(c, icons.Get(e.icon)).FontSize(15).TextColor(iconColor).Shrink(0)
					ui.Text(c, label).FontSize(13).FontWeight(weight).TextColor(textColor).SingleLine().Grow(1).Shrink(1)
				})
			}
		}
	})
}

func (a *App) settingsView(c *ui.Context) {
	th := a.styledTheme(c.Theme())
	c.SetTheme(th)
	a.routeSettingsPane()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(th.Background).Children(func() {
		a.settingsNav(c)
		ui.Scroll(c.Key("settings.body:"+a.settingsBodyKey())).Fill().Padding(22, 28, 28, 28).Gap(6).Children(func() {
			switch a.settingsPaneIndex() {
			case paneSync:
				a.settingsSync(c)
			case paneCapture:
				a.captureExtPane(c)
			case paneExport:
				a.settingsExport(c)
				a.autobibSettings(c)
			case paneCite:
				a.settingsCite(c)
			case paneReader:
				a.settingsReader(c)
			case paneAdvanced:
				a.settingsAdvanced(c)
			case paneShortcuts:
				a.settingsKeys(c)
			case paneTags:
				a.settingsTags(c)
			case paneAppearance:
				a.settingsAppearance(c)
			case paneMenus:
				a.settingsMenus(c)
			case panePlugins:
				if a.set.plug == "" {
					a.settingsPlugins(c)
				} else {
					a.pluginPageView(c, a.set.plug)
				}
			default:
				a.settingsGeneral(c)
			}
		})
	})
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
