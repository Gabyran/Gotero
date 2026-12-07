//go:build mygo_v0_pending

package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

const (
	prefTabsPlacement = "tabs.placement"
	prefTabsCollapsed = "tabs.verticalCollapsed"
)

var tabGroupColors = []string{
	"#6f8fe0", "#d98f4a", "#4faa72", "#b576cc", "#d36767", "#3fa3b5",
}

type tabGroup struct {
	ID        string
	Name      string
	Color     string
	Collapsed bool
}

func (a *App) tabsVertical() bool {
	if a.st == nil {
		return false
	}
	return a.st.Pref(prefTabsPlacement, "top") == "left"
}

func (a *App) tabsCollapsed() bool {
	if a.st == nil {
		return false
	}
	return a.st.PrefBool(prefTabsCollapsed, false)
}

func (a *App) tabGroupByID(id string) *tabGroup {
	if id == "" {
		return nil
	}
	for _, g := range a.tabs().groups {
		if g.ID == id {
			return g
		}
	}
	return nil
}

func (a *App) nextTabGroupID() string {
	max := 0
	for _, g := range a.tabs().groups {
		if n, err := strconv.Atoi(strings.TrimPrefix(g.ID, "g")); err == nil && n > max {
			max = n
		}
	}
	return "g" + strconv.Itoa(max+1)
}

func (a *App) newTabGroup(name string) *tabGroup {
	ts := a.tabs()
	g := &tabGroup{ID: a.nextTabGroupID(), Name: name, Color: tabGroupColors[len(ts.groups)%len(tabGroupColors)]}
	if strings.TrimSpace(name) == "" {
		g.Name = "新标签组"
	}
	ts.groups = append(ts.groups, g)
	return g
}

func (a *App) tabGroupMembers(id string) []*readerTab {
	var out []*readerTab
	for _, t := range a.tabs().list {
		if t.group == id {
			out = append(out, t)
		}
	}
	return out
}

func (a *App) addTabToNewGroup(tab *readerTab) *tabGroup {
	if tab == nil {
		return nil
	}
	g := a.newTabGroup("")
	tab.group = g.ID
	a.normalizeTabGroups()
	a.saveTabSession()
	return g
}

func (a *App) addTabsToNewGroup(tabs []*readerTab) *tabGroup {
	tabs = a.liveTabs(tabs)
	if len(tabs) == 0 {
		return nil
	}
	g := a.newTabGroup("")
	for _, t := range tabs {
		t.group = g.ID
	}
	a.normalizeTabGroups()
	a.saveTabSession()
	return g
}

func (a *App) addTabToGroup(tab *readerTab, id string) {
	a.addTabsToGroup([]*readerTab{tab}, id)
}

func (a *App) addTabsToGroup(tabs []*readerTab, id string) {
	if a.tabGroupByID(id) == nil {
		return
	}
	tabs = a.liveTabs(tabs)
	if len(tabs) == 0 {
		return
	}
	for _, t := range tabs {
		t.group = id
	}
	a.normalizeTabGroups()
	a.saveTabSession()
}

func (a *App) removeTabFromGroup(tab *readerTab) {
	if tab == nil || tab.group == "" {
		return
	}
	tab.group = ""
	a.normalizeTabGroups()
	a.saveTabSession()
}

func (a *App) removeTabsFromGroups(tabs []*readerTab) {
	changed := false
	for _, t := range a.liveTabs(tabs) {
		if t.group != "" {
			t.group = ""
			changed = true
		}
	}
	if !changed {
		return
	}
	a.normalizeTabGroups()
	a.saveTabSession()
}

func (a *App) renameTabGroup(id, name string) {
	g := a.tabGroupByID(id)
	name = strings.TrimSpace(name)
	if g == nil || name == "" {
		return
	}
	g.Name = name
	a.saveTabSession()
}

func (a *App) toggleTabGroup(id string) {
	if g := a.tabGroupByID(id); g != nil {
		g.Collapsed = !g.Collapsed
		a.saveTabSession()
	}
}

func (a *App) closeTabGroup(id string) {
	ts := a.tabs()
	members := a.tabGroupMembers(id)
	if len(members) == 0 {
		a.pruneTabGroups()
		return
	}
	batch := closedBatch{cur: a.currentTabAtt()}
	for _, t := range members {
		batch.tabs = append(batch.tabs, a.closedEntry(t))
	}
	a.pushClosedBatch(batch)
	a.pushRecentClosed(batch.tabs)
	closedActive := false
	for _, t := range members {
		i := a.tabIndex(t)
		a.pluginReaderChanged(t.att, "close")
		t.closeReader()
		if i >= 0 {
			ts.list = append(ts.list[:i:i], ts.list[i+1:]...)
		}
		if ts.cur == t {
			ts.cur = nil
			closedActive = true
		}
	}
	if closedActive {
		var next *readerTab
		for _, t := range ts.list {
			if next == nil || t.used > next.used {
				next = t
			}
		}
		a.selectTab(next)
	}
	a.normalizeTabGroups()
	a.saveTabSession()
	a.releaseLimit()
}

func (a *App) liveTabs(tabs []*readerTab) []*readerTab {
	out := make([]*readerTab, 0, len(tabs))
	for _, t := range tabs {
		if t != nil && a.tabIndex(t) >= 0 {
			out = append(out, t)
		}
	}
	return out
}

func (a *App) normalizeTabGroups() {
	ts := a.tabs()
	for _, t := range ts.list {
		if t.group != "" && a.tabGroupByID(t.group) == nil {
			t.group = ""
		}
	}
	seen := map[string]bool{}
	out := make([]*readerTab, 0, len(ts.list))
	for _, t := range ts.list {
		if t.group == "" {
			out = append(out, t)
			continue
		}
		if seen[t.group] {
			continue
		}
		seen[t.group] = true
		for _, o := range ts.list {
			if o.group == t.group {
				out = append(out, o)
			}
		}
	}
	ts.list = out
	a.pruneTabGroups()
}

func (a *App) pruneTabGroups() {
	ts := a.tabs()
	used := map[string]bool{}
	for _, t := range ts.list {
		if t.group != "" {
			used[t.group] = true
		}
	}
	keep := ts.groups[:0]
	for _, g := range ts.groups {
		if used[g.ID] {
			keep = append(keep, g)
		}
	}
	ts.groups = keep
}

func (a *App) tabGroupColor(g *tabGroup) ui.Color {
	if g == nil {
		return ui.Transparent
	}
	if parsedHexColor(g.Color) {
		return ui.Hex(g.Color)
	}
	return ui.Hex(tabGroupColors[0])
}

func parsedHexColor(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func (a *App) tabChrome(c *ui.Context, body func()) {
	if !a.tabsVertical() {
		ui.Column(c).Fill().Children(func() {
			if a.showWindowMenuBar() {
				a.windowTitleMenuBar(c)
			}
			a.marginaliaTabStrip(c)
			body()
		})
		return
	}
	t := c.Theme()
	m := margin(t)
	bar := c.TitleBar()
	ui.Column(c).Fill().Children(func() {
		if a.showWindowMenuBar() {
			a.windowTitleMenuBar(c)
		} else if bar.Height > 0 {
			ui.Row(c).Height(bar.Height).Padding(0, bar.Right+10, 0, bar.Left+10).Gap(4).AlignItems(ui.Center).
				Background(m.Margin).DragWindow().Children(func() {
				ui.Spacer(c)
				a.updatePill(c)
				a.windowSettingsButton(c)
			})
		}
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			a.tabRail(c)
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(body)
		})
	})
}

func (a *App) marginaliaTabStrip(c *ui.Context) {
	ts := a.tabs()
	t := c.Theme()
	m := margin(t)
	if a.showWindowMenuBar() {
		ui.Row(c).Height(32).Padding(0, 10, 0, 10).Gap(2).AlignItems(ui.End).
			Background(m.Margin).DragWindow().Label(tr("标签栏")).Children(func() {
			a.marginaliaTabButton(c, nil, -1)
			for i, tab := range ts.list {
				a.marginaliaTabButton(c, tab, i)
			}
			ui.Spacer(c)
		})
		return
	}
	bar := c.TitleBar()
	h := max(bar.Height, 34)
	ui.Row(c).Height(h).Padding(0, bar.Right+10, 0, bar.Left+10).Gap(2).AlignItems(ui.End).
		Background(m.Margin).DragWindow().Label(tr("标签栏")).Children(func() {
		a.marginaliaTabButton(c, nil, -1)
		for i, tab := range ts.list {
			a.marginaliaTabButton(c, tab, i)
		}
		ui.Spacer(c)
		ui.Row(c).Height(h).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
			a.updatePill(c)
			a.windowSettingsButton(c)
		})
	})
}

func (a *App) marginaliaTabButton(c *ui.Context, tab *readerTab, idx int) {
	t := c.Theme()
	m := margin(t)
	icon, title := "library-big", tr(libName)
	if tab != nil {
		icon, title = "file-text", tab.title
	}
	active := a.tabs().cur == tab
	el := ui.Row(c).Height(28).Gap(6).AlignItems(ui.Center).Focusable().Label(title).Tooltip(title)
	if tab != nil {
		el.Key(tab.key).Padding(0, 8, 0, 12).Width(210).Shrink(1)
		el.Drag(tabDrag{tab: tab})
	} else {
		el.Padding(0, 12)
	}
	iconCol := m.InkTertiary
	textCol := m.InkTertiary
	switch {
	case active:
		el.Background(m.Paper).BorderWidth(1, 1, 0, 1).BorderColor(m.Separator).Radius(7, 7, 0, 0)
		iconCol = m.Ink
		textCol = m.Ink
	case el.Hovered():
		el.Background(m.Fill).Radius(7, 7, 0, 0)
	default:
		el.Radius(7, 7, 0, 0)
	}
	if _, over := ui.DragOver[tabDrag](el); over {
		el.Border(2, t.Accent)
	}
	if d, ok := ui.Drop[tabDrag](el); ok {
		a.moveTab(d.tab, max(0, idx))
	}
	closed := false
	el.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(14).TextColor(iconCol)
		ui.Text(c, title).FontSize(12).TextColor(textCol).SingleLine().Grow(1).Shrink(1)
		if tab != nil && flatIcon(c, "x", tr("关闭标签页")).Clicked() {
			closed = true
			a.closeTab(tab)
		}
		if tab != nil {
			a.tabProgressLine(c, t, tab.att)
		}
	})
	el.PopoverMenu(func(menu *ui.Menu) { a.tabMenu(menu, tab, idx) })
	if !closed && el.Clicked() {
		a.selectTab(tab)
	}
}

func (a *App) tabRail(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	collapsed := a.tabsCollapsed()
	width := float32(196)
	if collapsed {
		width = 46
	}
	ui.Column(c).Width(width).Basis(width).Shrink(0).Background(m.Margin).
		BorderWidth(0, 0, 0, 1).BorderColor(m.Separator).Label("标签列").Children(func() {
		a.tabRailHeader(c, collapsed)
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Padding(4, 5).Gap(3).Children(func() {
				a.tabRailItem(c, nil, -1, collapsed)
				ts := a.tabs()
				list := append([]*readerTab(nil), ts.list...)
				for i := 0; i < len(list); {
					tab := list[i]
					g := a.tabGroupByID(tab.group)
					if g == nil {
						a.tabRailItem(c, tab, i, collapsed)
						i++
						continue
					}
					n := a.tabGroupRun(list, i, g.ID)
					a.tabRailGroupHeader(c, g, n, collapsed)
					if !g.Collapsed {
						for k := 0; k < n; k++ {
							a.tabRailItem(c, list[i+k], i+k, collapsed)
						}
					}
					i += n
				}
			})
		})
		if !collapsed {
			ui.Row(c).Padding(2, 6, 6, 6).Gap(6).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, "标签页管理器").FontSize(11).Grow(1).Clicked() {
					a.openTabManager()
				}
			})
		} else if !a.showWindowMenuBar() && c.TitleBar().Height == 0 {
			ui.Column(c).Padding(4, 0, 6, 0).Gap(4).AlignItems(ui.Center).Children(func() {
				a.windowSettingsButton(c)
			})
		}
	})
}

func (a *App) tabRailHeader(c *ui.Context, collapsed bool) {
	t := c.Theme()
	bar := c.TitleBar()
	ui.Row(c).Height(34).Padding(0, 8).Gap(4).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).DragWindow().Children(func() {
		if collapsed {
			if flatIcon(c, "panel-left", "展开标签列").Clicked() {
				a.setBoolPref(prefTabsCollapsed, false)
				a.invalidate()
			}
			return
		}
		ui.Text(c, "标签页").FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
		if !a.showWindowMenuBar() && bar.Height == 0 {
			a.windowSettingsButton(c)
		}
		if flatIcon(c, "list-tree", "标签页管理器").Clicked() {
			a.openTabManager()
		}
		if flatIcon(c, "panel-left", "收起标签列").Clicked() {
			a.setBoolPref(prefTabsCollapsed, true)
			a.invalidate()
		}
	})
}

func (a *App) tabRailItem(c *ui.Context, tab *readerTab, idx int, collapsed bool) {
	t := c.Theme()
	icon, title := "library-big", libName
	if tab != nil {
		icon, title = "file-text", tab.title
	}
	height := float32(34)
	if tab != nil && !collapsed {
		height = 44
	}
	el := ui.Row(c).Height(height).Padding(0, 4).Gap(6).Radius(5).AlignItems(ui.Center).
		Focusable().Label(title).Tooltip(title)
	if tab != nil {
		el.Key(tab.key).Drag(tabDrag{tab: tab})
	}
	switch {
	case a.tabs().cur == tab:
		el.Background(t.Background).Border(1, t.Border)
	case el.Hovered():
		el.Background(t.SurfaceHover)
	}
	if tab != nil {
		if _, over := ui.DragOver[tabDrag](el); over {
			el.Border(2, t.Accent)
		}
		if d, ok := ui.Drop[tabDrag](el); ok {
			a.moveTab(d.tab, max(0, idx))
			a.invalidate()
		}
	}
	closed := false
	ts := a.tabs()
	if tab != nil {
		if b, down := el.PressedButton(); down && b == 2 {
			ts.midPressed = tab
		} else if ts.midPressed == tab {
			ts.midPressed = nil
			if !el.PressCanceled() && el.Hovered() {
				closed = true
				a.closeTab(tab)
			}
		}
	}
	el.Children(func() {
		if tab != nil {
			if g := a.tabGroupByID(tab.group); g != nil {
				ui.Box(c).Width(3).Height(height - 16).Radius(2).Background(a.tabGroupColor(g)).Shrink(0)
			}
		}
		ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(t.TextMuted).Shrink(0)
		if collapsed {
			if tab != nil {
				a.tabProgressLine(c, t, tab.att)
			}
			return
		}
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Justify(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(11.5).MaxLines(2).Ellipsis("…")
		})
		if tab != nil && flatIcon(c, "x", "关闭标签页").Clicked() {
			closed = true
			a.closeTab(tab)
		}
		if tab != nil {
			a.tabProgressLine(c, t, tab.att)
		}
	})
	el.PopoverMenu(func(m *ui.Menu) { a.tabMenu(m, tab, idx) })
	if !closed && el.Clicked() {
		a.selectTab(tab)
	}
}

func (a *App) tabGroupRun(list []*readerTab, start int, id string) int {
	n := 0
	for i := start; i < len(list) && list[i].group == id; i++ {
		n++
	}
	return n
}

func (a *App) tabRailGroupHeader(c *ui.Context, g *tabGroup, n int, collapsed bool) {
	t := c.Theme()
	color := a.tabGroupColor(g)
	if collapsed {
		bar := ui.Row(c).Height(10).Margin(4, 2, 4, 2).Radius(3).Background(color).
			Focusable().Label("标签组 " + g.Name).Tooltip(g.Name)
		if bar.Clicked() {
			a.toggleTabGroup(g.ID)
			a.invalidate()
		}
		bar.PopoverMenu(func(m *ui.Menu) { a.tabGroupMenu(m, g) })
		return
	}
	if a.tabs().groupEditing == g.ID {
		a.tabGroupRenameRow(c, g)
		return
	}
	row := ui.Row(c).Height(24).Padding(0, 5).Gap(5).Radius(4).AlignItems(ui.Center).
		Background(color.Alpha(0.14)).Label("标签组 " + g.Name).Tooltip(g.Name)
	if g.Collapsed {
		row.Opacity(0.9)
	}
	if _, over := ui.DragOver[tabDrag](row); over {
		row.Border(1, color)
	}
	if d, ok := ui.Drop[tabDrag](row); ok {
		a.addTabToGroup(d.tab, g.ID)
		a.invalidate()
	}
	row.Children(func() {
		chevron := "chevron-down"
		chevronLabel := "收起标签组"
		if g.Collapsed {
			chevron = "chevron-right"
			chevronLabel = "展开标签组"
		}
		if flatIcon(c, chevron, chevronLabel).Clicked() {
			a.toggleTabGroup(g.ID)
			a.invalidate()
		}
		ui.Box(c).Width(8).Height(8).Radius(2).Background(color).Shrink(0)
		ui.Text(c, g.Name).FontSize(11).TextColor(color.Mix(t.Text, 0.55)).SingleLine().Grow(1).Shrink(1)
		ui.Text(c, strconv.Itoa(n)).FontSize(10).TextColor(t.TextMuted).Shrink(0)
		if flatIcon(c, "x", "关闭整组").Clicked() {
			a.closeTabGroup(g.ID)
			a.invalidate()
		}
	})
	row.PopoverMenu(func(m *ui.Menu) { a.tabGroupMenu(m, g) })
}

func (a *App) tabGroupMenu(m *ui.Menu, g *tabGroup) {
	if g == nil {
		return
	}
	if m.Item("收起").Disabled(g.Collapsed).Chosen() {
		a.toggleTabGroup(g.ID)
		a.invalidate()
	}
	if m.Item("展开").Disabled(!g.Collapsed).Chosen() {
		a.toggleTabGroup(g.ID)
		a.invalidate()
	}
	m.Separator()
	if m.Item("重命名…").Chosen() {
		ts := a.tabs()
		ts.groupEditing = g.ID
		ts.groupDraft = g.Name
		a.invalidate()
	}
	if m.Item("整组关闭").Chosen() {
		a.closeTabGroup(g.ID)
		a.invalidate()
	}
}

func (a *App) tabGroupRenameRow(c *ui.Context, g *tabGroup) {
	ts := a.tabs()
	ui.Row(c).Height(26).Padding(0, 4).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Width(8).Height(8).Radius(2).Background(a.tabGroupColor(g)).Shrink(0)
		in := ui.TextInput(c, &ts.groupDraft).FontSize(11).Grow(1).AutoFocus().Label("标签组名称")
		switch {
		case in.Submitted():
			a.renameTabGroup(g.ID, ts.groupDraft)
			ts.groupEditing = ""
			a.invalidate()
		case c.Shortcut(0, ui.KeyEscape):
			ts.groupEditing = ""
			a.invalidate()
		}
	})
}
