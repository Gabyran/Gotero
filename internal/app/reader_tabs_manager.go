package app

import (
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type tabManagerState struct {
	query   string
	picked  map[int64]bool
	groupID string
	focus   ui.Handle
	focused bool
	list    ui.ListState
}

type tabManagerRowKind int

const (
	mgrRowGroup tabManagerRowKind = iota
	mgrRowTab
	mgrRowRecent
)

type tabManagerRow struct {
	kind   tabManagerRowKind
	group  *tabGroup
	tab    *readerTab
	closed *closedTab
}

func (a *App) tabAuthor(att int64) string {
	if a.st == nil || att == 0 {
		return ""
	}
	rows, err := a.st.Query(`SELECT COALESCE(NULLIF(p.creators_sort,''), i.creators_sort) AS v
		FROM items i LEFT JOIN items p ON p.id=i.parent WHERE i.id=?`, att)
	if err != nil {
		return ""
	}
	for rows.Next() {
		return rows.Str("v")
	}
	return ""
}

func (a *App) tabManagerMatchesTitle(title, author string) bool {
	q := strings.TrimSpace(a.tabs().mgr.query)
	if q == "" {
		return true
	}
	return containsFold(title, q) || containsFold(author, q)
}

func (a *App) tabManagerRows() []tabManagerRow {
	ts := a.tabs()
	var rows []tabManagerRow
	curGroup := ""
	for _, tab := range ts.list {
		if !a.tabManagerMatchesTitle(tab.title, tab.author) {
			continue
		}
		if tab.group != curGroup {
			curGroup = tab.group
			if g := a.tabGroupByID(tab.group); g != nil {
				rows = append(rows, tabManagerRow{kind: mgrRowGroup, group: g})
			}
		}
		rows = append(rows, tabManagerRow{kind: mgrRowTab, tab: tab})
	}
	recent := a.tabManagerRecent()
	if len(recent) > 0 {
		rows = append(rows, tabManagerRow{kind: mgrRowRecent})
		for i := range recent {
			rows = append(rows, tabManagerRow{kind: mgrRowRecent, closed: &recent[i]})
		}
	}
	return rows
}

func (a *App) tabManagerRecent() []closedTab {
	ts := a.tabs()
	var out []closedTab
	for i := len(ts.recent) - 1; i >= 0; i-- {
		c := ts.recent[i]
		if a.tabManagerMatchesTitle(c.title, c.author) {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) tabManagerPickedTabs() []*readerTab {
	ts := a.tabs()
	var out []*readerTab
	for _, t := range ts.list {
		if ts.mgr.picked[t.att] {
			out = append(out, t)
		}
	}
	return out
}

func (a *App) openTabManager() {
	if a.st == nil {
		return
	}
	a.closePanel()
	st := &a.tabs().mgr
	st.query = ""
	st.picked = map[int64]bool{}
	st.groupID = ""
	st.list.Selected = nil
	st.focused = false
	a.panel = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:      a.tray,
		Placement: mygo.PlacementBottom,
		Gap:       4,
		Width:     720,
		Height:    560,
		Focusable: true,
		Shadow:    true,
		Popover:   true,
		Content:   ui.View(a.tabManagerView),
	})
	a.panel.OnClosed(func() { a.panel = nil })
}

func (a *App) tabManagerView(c *ui.Context) {
	t := c.Theme()
	st := &a.tabs().mgr
	if st.picked == nil {
		st.picked = map[int64]bool{}
	}
	if c.Vibrancy() {
		c.Root().Background(ui.Transparent)
	}
	box := ui.Column(c).Fill()
	switch {
	case c.Vibrancy():
	case runtime.GOOS == "windows":
		box.Background(t.Surface)
	default:
		box.Background(t.Surface).Radius(10).Border(1, t.Border)
	}
	box.Children(func() {
		ui.Row(c).Padding(12, 14).Gap(10).AlignItems(ui.Center).Children(func() {
			field := ui.SearchField(c, &st.query).Grow(1).FontSize(14).
				Placeholder("搜索标题或作者").Label("搜索标签页")
			field.Bind(&st.focus)
			if !st.focused {
				st.focused = true
				st.focus.Focus(c)
			}
			if field.Changed() {
				st.list.Selected = nil
			}
			if flatIcon(c, "x", "关闭标签页管理器").Clicked() {
				a.closePanel()
			}
		})
		ui.Divider(c)
		a.tabManagerActions(c)
		ui.Divider(c)
		rows := a.tabManagerRows()
		st.list.Key = func(i int) any {
			if i < 0 || i >= len(rows) {
				return i
			}
			r := rows[i]
			switch {
			case r.group != nil:
				return "g:" + r.group.ID
			case r.tab != nil:
				return "t:" + r.tab.key
			case r.closed != nil:
				return "c:" + strconv.FormatInt(r.closed.att, 10)
			}
			return "h:" + strconv.Itoa(i)
		}
		ui.List(c, &st.list, len(rows), func(i int) { a.tabManagerRow(c, rows[i]) }).Grow(1).Padding(6)
		if c.Shortcut(0, ui.KeyEscape) {
			a.closePanel()
		}
	})
}

func (a *App) tabManagerActions(c *ui.Context) {
	t := c.Theme()
	st := &a.tabs().mgr
	ts := a.tabs()
	picked := a.tabManagerPickedTabs()
	ui.Row(c).Padding(6, 14).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "已选 "+strconv.Itoa(len(picked))+" 个").FontSize(11).TextColor(t.TextMuted)
		if ui.Button(c, "全选").FontSize(11).Clicked() {
			for _, tab := range ts.list {
				if a.tabManagerMatchesTitle(tab.title, tab.author) {
					st.picked[tab.att] = true
				}
			}
		}
		if ui.Button(c, "取消选择").FontSize(11).Clicked() {
			st.picked = map[int64]bool{}
		}
		ui.Spacer(c)
		if len(ts.groups) > 0 {
			labels := make([]string, 0, len(ts.groups))
			if st.groupID == "" {
				st.groupID = ts.groups[0].ID
			}
			label := ts.groups[0].Name
			for _, g := range ts.groups {
				labels = append(labels, g.Name)
				if g.ID == st.groupID {
					label = g.Name
				}
			}
			marginSelect(c, &label, labels).FontSize(11).Width(120).Label("要加入的标签组").OnChange(func() {
				for _, g := range ts.groups {
					if g.Name == label {
						st.groupID = g.ID
					}
				}
			})
			if ui.Button(c, "加入组").FontSize(11).Disabled(len(picked) == 0).Clicked() {
				a.addTabsToGroup(picked, st.groupID)
				st.picked = map[int64]bool{}
			}
			if ui.Button(c, "移出组").FontSize(11).Disabled(len(picked) == 0).Clicked() {
				a.removeTabsFromGroups(picked)
				st.picked = map[int64]bool{}
			}
		}
		if ui.Button(c, "新建组").FontSize(11).Disabled(len(picked) == 0).Clicked() {
			a.addTabsToNewGroup(picked)
			st.picked = map[int64]bool{}
		}
		if ui.Button(c, "关闭选中").FontSize(11).Disabled(len(picked) == 0).Clicked() {
			for _, tab := range picked {
				a.closeTab(tab)
			}
			st.picked = map[int64]bool{}
		}
	})
}

func (a *App) tabManagerRow(c *ui.Context, row tabManagerRow) {
	t := c.Theme()
	st := &a.tabs().mgr
	switch row.kind {
	case mgrRowGroup:
		g := row.group
		n := len(a.tabGroupMembers(g.ID))
		color := a.tabGroupColor(g)
		ui.Row(c).Height(26).Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Width(8).Height(8).Radius(2).Background(color).Shrink(0)
			ui.Text(c, g.Name).FontSize(11.5).Bold().TextColor(color.Mix(t.Text, 0.55))
			ui.Text(c, strconv.Itoa(n)+" 个").FontSize(10).TextColor(t.TextMuted)
			ui.Spacer(c)
			label := "收起组"
			if g.Collapsed {
				label = "展开组"
			}
			if ui.Button(c, label).FontSize(10).Clicked() {
				a.toggleTabGroup(g.ID)
				a.invalidate()
			}
			if ui.Button(c, "整组关闭").FontSize(10).Clicked() {
				a.closeTabGroup(g.ID)
				a.invalidate()
			}
		})
	case mgrRowRecent:
		if row.closed == nil {
			recent := a.tabManagerRecent()
			ui.Row(c).Height(28).Padding(0, 8).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "最近关闭").FontSize(11).Bold().TextColor(t.TextMuted)
				ui.Text(c, strconv.Itoa(len(recent))+" 个").FontSize(10).TextColor(t.TextMuted)
				ui.Spacer(c)
				if ui.Button(c, "清空").FontSize(10).Disabled(len(recent) == 0).Clicked() {
					a.tabs().recent = nil
				}
			})
			return
		}
		closed := *row.closed
		el := ui.Row(c).Height(30).Padding(0, 10).Gap(8).Radius(5).AlignItems(ui.Center)
		hovered := el.Hovered()
		if hovered {
			el.Background(t.SurfaceHover)
		}
		hoverFade(el, hovered)
		el.Children(func() {
			ui.Icon(c, icons.Get("file-text")).FontSize(12).TextColor(t.TextMuted)
			ui.Text(c, closed.title).FontSize(11.5).Grow(1).SingleLine()
			if closed.author != "" {
				ui.Text(c, closed.author).FontSize(10).TextColor(t.TextMuted).SingleLine()
			}
			if ui.Button(c, "找回").FontSize(10).Clicked() {
				a.reopenClosedTab(closed)
				a.closePanel()
			}
		})
	case mgrRowTab:
		tab := row.tab
		if tab == nil {
			return
		}
		el := ui.Row(c).Height(36).Padding(0, 10).Gap(8).Radius(5).AlignItems(ui.Center)
		el.Key(tab.key)
		if a.tabs().cur == tab {
			el.Background(t.Background).Border(1, t.Border)
		} else if el.Hovered() {
			el.Background(t.SurfaceHover)
		}
		chosen := st.picked[tab.att]
		changed := false
		el.Children(func() {
			if ui.Checkbox(c, &chosen, "").Label("选择 " + tab.title).Changed() {
				changed = true
			}
			ui.Icon(c, icons.Get("file-text")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Gap(8).AlignItems(ui.Center).OnClick(func() {
				a.selectTab(tab)
				a.closePanel()
			}).Children(func() {
				ui.Text(c, tab.title).FontSize(12).Grow(1).Shrink(1).SingleLine()
				if tab.author != "" {
					ui.Text(c, tab.author).FontSize(10).TextColor(t.TextMuted).SingleLine()
				}
				if g := a.tabGroupByID(tab.group); g != nil {
					ui.Text(c, g.Name).FontSize(9.5).TextColor(a.tabGroupColor(g)).SingleLine()
				}
			})
			if ui.Button(c, "切换").FontSize(10).Clicked() {
				a.selectTab(tab)
				a.closePanel()
			}
		})
		if changed {
			st.picked[tab.att] = chosen
		}
		if !changed && el.Clicked() {
			a.selectTab(tab)
			a.closePanel()
		}
	}
}
