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
)

var (
	paneKeys  = []string{"general", "sync", "capture", "export", "cite", "reader", "rank", "advanced", "keys", "translate", "cited", "tags", "terms", "appearance", "menus"}
	paneNames = []string{"常规", "同步", "浏览器扩展", "导出", "引用", "阅读器", "期刊分区", "高级", "快捷键", "翻译", "被引次数", "标签", "术语库", "外观", "菜单管理"}
	paneIcons = []string{"settings", "refresh-cw", "globe", "file-text", "quote", "book-open", "graduation-cap", "app-window", "type", "globe", "newspaper", "tag", "list", "palette", "list"}
)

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
	cur := paneKeys[a.settingsPaneIndex()]
	ui.Sidebar(c, &cur, func() {
		for i, name := range paneNames {
			ui.SidebarItem(c, paneKeys[i], icons.Get(paneIcons[i]), tr(name))
		}
	}).Width(180).Label(tr("设置分区"))
	for i, key := range paneKeys {
		if key == cur {
			a.set.pane = i
		}
	}
}

func (a *App) settingsView(c *ui.Context) {
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		a.settingsNav(c)
		ui.Scroll(c).Fill().Padding(20).Gap(12).Children(func() {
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
			case paneRank:
				a.settingsJournalRank(c)
			case paneAdvanced:
				a.settingsAdvanced(c)
			case paneShortcuts:
				a.settingsKeys(c)
			case paneTranslate:
				a.settingsTranslate(c)
			case paneCited:
				a.settingsCited(c)
			case paneTags:
				a.settingsTags(c)
			case paneTerms:
				a.settingsTerms(c)
			case paneAppearance:
				a.settingsAppearance(c)
			case paneMenus:
				a.settingsMenus(c)
			default:
				a.settingsGeneral(c)
			}
		})
	})
}

func (a *App) logf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if a.dbg.record(3, msg) {
		return
	}
	fmt.Fprintln(os.Stderr, msg)
}
