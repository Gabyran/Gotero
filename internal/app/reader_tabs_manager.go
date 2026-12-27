package app

import (
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type tabManagerState struct {
	query   string
	picked  map[int64]bool
	groupID string

	sigOnce       sync.Once
	revSig        *ui.Signal[int]
	querySig      *ui.Signal[string]
	groupLabelSig *ui.Signal[string]
}

func (st *tabManagerState) initSigs() {
	st.sigOnce.Do(func() {
		st.revSig = ui.NewSignal(0)
		st.querySig = ui.NewSignal(st.query)
		st.groupLabelSig = ui.NewSignal("")
	})
}

func (st *tabManagerState) bump() {
	if st.revSig != nil {
		bumpRev(st.revSig)
	}
}

type tabManagerRowKind int

const (
	mgrRowGroup tabManagerRowKind = iota
	mgrRowTab
	mgrRowRecent
)

type tabManagerRow struct {
	key    string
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
	for _, tab := range a.tabOrder() {
		if tab == nil {
			title := a.libraryTabTitle(nil)
			if !a.tabManagerMatchesTitle(title, "") {
				continue
			}
			curGroup = ""
			active := ts.cur == nil
			pinned := a.tabPinned(nil)
			rows = append(rows, tabManagerRow{
				key:  "t:home:" + strconv.FormatBool(pinned) + ":" + strconv.FormatBool(active) + ":" + title,
				kind: mgrRowTab,
				tab:  nil,
			})
			continue
		}
		title := a.tabDisplayTitle(tab)
		if !a.tabManagerMatchesTitle(title, tab.author) {
			continue
		}
		if tab.pinned {
			curGroup = ""
		} else if tab.group != curGroup {
			curGroup = tab.group
			if g := a.tabGroupByID(tab.group); g != nil {
				rows = append(rows, tabManagerRow{
					key:   "g:" + g.ID + ":" + g.Name + ":" + strconv.FormatBool(g.Collapsed) + ":" + strconv.Itoa(len(a.tabGroupMembers(g.ID))),
					kind:  mgrRowGroup,
					group: g,
				})
			}
		}
		picked := tab.att != 0 && ts.mgr.picked[tab.att]
		active := ts.cur == tab
		rows = append(rows, tabManagerRow{
			key:  "t:" + tab.key + ":" + tab.group + ":" + strconv.FormatBool(tab.pinned) + ":" + strconv.FormatBool(picked) + ":" + strconv.FormatBool(active) + ":" + title,
			kind: mgrRowTab,
			tab:  tab,
		})
	}
	recent := a.tabManagerRecent()
	if len(recent) > 0 {
		rows = append(rows, tabManagerRow{
			key:  "h:recent:" + strconv.Itoa(len(recent)),
			kind: mgrRowRecent,
		})
		for i := range recent {
			rows = append(rows, tabManagerRow{
				key:    "c:" + strconv.FormatInt(recent[i].att, 10) + ":" + recent[i].title,
				kind:   mgrRowRecent,
				closed: &recent[i],
			})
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
		if t != nil && t.att != 0 && ts.mgr.picked[t.att] {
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
	opts, ok := a.panelFlyoutOptions(720, 560, ui.View(a.tabManagerView))
	if !ok {
		return
	}
	st := &a.tabs().mgr
	st.initSigs()
	st.query = ""
	st.querySig.Set("")
	st.picked = map[int64]bool{}
	st.groupID = ""
	st.bump()
	a.panel = mygo.NewFlyout(opts)
	a.panel.OnClosed(func() { a.panel = nil })
}

func (a *App) tabManagerView() {
	c := ui.Current()
	a.useTheme()
	ts := a.tabs()
	ts.initSigs()
	st := &ts.mgr
	st.initSigs()
	if st.picked == nil {
		st.picked = map[int64]bool{}
	}
	querySig := ui.NewSignal(st.query)
	ui.Watch(querySig.Get, func(q string, _ string) {
		if st.query != q {
			st.query = q
			st.bump()
		}
	})

	a.langScope(func() {
		ui.Shortcut(0, ui.KeyEscape, a.closePanel)
		flyoutBox(c).Children(func() {
			ui.Row().Style(s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.SearchField(querySig).
					Placeholder(tr("搜索标题或作者")).
					AutoFocus().
					Label(tr("搜索标签页")).
					Style(s.Grow(1), s.FontSize(14))
				wp3bFlatIcon("x", tr("关闭标签页管理器")).OnClick(a.closePanel)
			})
			ui.Divider()
			a.tabManagerActions()
			ui.Divider()
			rowsMemo := ui.NewMemoFunc(func() []tabManagerRow {
				ts.revSig.Get()
				st.revSig.Get()
				return a.tabManagerRows()
			}, nil)
			ui.List(rowsMemo, func(r tabManagerRow) string { return r.key }, func(r tabManagerRow, _ ui.ListRow) {
				a.tabManagerRow(c, r)
			}).RowStyle(flyoutRowLook).Style(s.Grow(1), s.Padding(spaceGroup))
		})
	})
}

func (a *App) tabManagerActions() {
	ts := a.tabs()
	st := &ts.mgr
	ui.Dynamic(func() {
		ts.revSig.Get()
		st.revSig.Get()
		if st.picked == nil {
			st.picked = map[int64]bool{}
		}
		picked := a.tabManagerPickedTabs()
		ui.Row().Style(s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Text(trf("已选 %d 个", len(picked))).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Button(tr("全选")).OnClick(func() {
				if st.picked == nil {
					st.picked = map[int64]bool{}
				}
				for _, tab := range ts.list {
					if a.tabManagerMatchesTitle(tab.title, tab.author) {
						st.picked[tab.att] = true
					}
				}
				st.bump()
			}).Style(s.FontSize(11))
			ui.Button(tr("取消选择")).OnClick(func() {
				st.picked = map[int64]bool{}
				st.bump()
			}).Style(s.FontSize(11))
			ui.Spacer()
			if len(ts.groups) > 0 {
				labels := make([]string, 0, len(ts.groups))
				if st.groupID == "" || a.tabGroupByID(st.groupID) == nil {
					st.groupID = ts.groups[0].ID
				}
				label := ts.groups[0].Name
				for _, g := range ts.groups {
					labels = append(labels, g.Name)
					if g.ID == st.groupID {
						label = g.Name
					}
				}
				groupLabelSig := ui.NewSignal(label)
				ui.Watch(groupLabelSig.Get, func(_ string, chosen string) {
					for _, g := range ts.groups {
						if g.Name == chosen {
							st.groupID = g.ID
							return
						}
					}
				})
				marginSelect(groupLabelSig, labels).Label(tr("要加入的标签组")).Style(s.FontSize(11), s.Width(120))
				ui.Button(tr("加入组")).Disabled(len(picked) == 0).OnClick(func() {
					p := a.tabManagerPickedTabs()
					a.addTabsToGroup(p, st.groupID)
					st.picked = map[int64]bool{}
					st.bump()
				}).Style(s.FontSize(11))
				ui.Button(tr("移出组")).Disabled(len(picked) == 0).OnClick(func() {
					p := a.tabManagerPickedTabs()
					a.removeTabsFromGroups(p)
					st.picked = map[int64]bool{}
					st.bump()
				}).Style(s.FontSize(11))
			}
			ui.Button(tr("新建组")).Disabled(len(picked) == 0).OnClick(func() {
				p := a.tabManagerPickedTabs()
				a.addTabsToNewGroup(p)
				st.picked = map[int64]bool{}
				st.bump()
			}).Style(s.FontSize(11))
			ui.Button(tr("关闭选中")).Disabled(len(picked) == 0).OnClick(func() {
				p := a.tabManagerPickedTabs()
				for _, tab := range p {
					a.closeTab(tab)
				}
				st.picked = map[int64]bool{}
				st.bump()
			}).Style(s.FontSize(11))
		})
	})
}

func (a *App) tabManagerRow(c *ui.Context, row tabManagerRow) {
	ts := a.tabs()
	st := &ts.mgr
	switch row.kind {
	case mgrRowGroup:
		g := row.group
		if g == nil {
			return
		}
		n := len(a.tabGroupMembers(g.ID))
		color := a.tabGroupColor(g)
		ui.Row().Style(s.Height(26), s.Padding(0, spaceGroup), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(color), s.NoShrink(true))
			ui.Text(g.Name).Style(s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(func() s.Color { return color.Mix(c.Theme().Text, 0.55) }))
			ui.Text(trf("%d 个", n)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			label := tr("收起组")
			if g.Collapsed {
				label = tr("展开组")
			}
			ui.Button(label).OnClick(func() {
				a.toggleTabGroup(g.ID)
				a.invalidate()
			}).Style(s.FontSize(10))
			ui.Button(tr("整组关闭")).OnClick(func() {
				a.closeTabGroup(g.ID)
				a.invalidate()
			}).Style(s.FontSize(10))
		})
	case mgrRowRecent:
		if row.closed == nil {
			recent := a.tabManagerRecent()
			ui.Row().Style(s.Height(28), s.Padding(0, spaceGroup), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("最近关闭")).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
				ui.Text(trf("%d 个", len(recent))).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				ui.Spacer()
				ui.Button(tr("清空")).Disabled(len(recent) == 0).OnClick(func() {
					a.tabs().recent = nil
					a.bumpTabs()
				}).Style(s.FontSize(10))
			})
			return
		}
		closed := *row.closed
		ui.Row().Style(
			s.Height(30), s.Padding(0, spaceGroup), s.Gap(spaceGroup), s.Radius(5), s.Align(s.Center),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		).Children(func() {
			ui.Icon(icons.Get("file-text")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Text(closed.title).Style(s.FontSize(11.5), s.Grow(1), s.SingleLine(true))
			if closed.author != "" {
				ui.Text(closed.author).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
			ui.Button(tr("找回")).OnClick(func() {
				a.reopenClosedTab(closed)
				a.closePanel()
			}).Style(s.FontSize(10))
		})
	case mgrRowTab:
		tab := row.tab
		if tab == nil {
			return
		}
		checkedSig := ui.NewSignal(st.picked[tab.att])
		subClicked := false

		var rowLook s.Attr
		if ts.cur == tab {
			rowLook = s.Of(s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
		} else {
			rowLook = s.Hover(s.Background(s.Palette.SurfaceHover))
		}
		el := ui.Row().Key(tab.key).OnClick(func() {
			if subClicked {
				subClicked = false
				return
			}
			a.selectTab(tab)
			a.closePanel()
		}).Style(s.Height(36), s.Padding(0, spaceGroup), s.Gap(spaceGroup), s.Radius(5), s.Align(s.Center), rowLook)

		el.Children(func() {
			cb := ui.Checkbox(checkedSig, "").Label(trf("选择 %s", tab.title))
			cb.OnChange(func() {
				subClicked = true
				if st.picked == nil {
					st.picked = map[int64]bool{}
				}
				st.picked[tab.att] = checkedSig.Peek()
				st.bump()
			})
			ui.Icon(icons.Get("file-text")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Row().OnClick(func() {
				subClicked = true
				a.selectTab(tab)
				a.closePanel()
			}).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tab.title).Style(s.FontSize(12), s.Grow(1), s.Shrink(1), s.SingleLine(true))
				if tab.author != "" {
					ui.Text(tab.author).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
				if g := a.tabGroupByID(tab.group); g != nil {
					ui.Text(g.Name).Style(s.FontSize(9.5), s.TextColor(a.tabGroupColor(g)), s.SingleLine(true))
				}
			})
			ui.Button(tr("切换")).OnClick(func() {
				subClicked = true
				a.selectTab(tab)
				a.closePanel()
			}).Style(s.FontSize(10))
		})
	}
}
