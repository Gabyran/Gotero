package app

import (
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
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
	maxID := 0
	for _, g := range a.tabs().groups {
		if n, err := strconv.Atoi(strings.TrimPrefix(g.ID, "g")); err == nil && n > maxID {
			maxID = n
		}
	}
	return "g" + strconv.Itoa(maxID+1)
}

func (a *App) newTabGroup(name string) *tabGroup {
	ts := a.tabs()
	g := &tabGroup{ID: a.nextTabGroupID(), Name: name, Color: tabGroupColors[len(ts.groups)%len(tabGroupColors)]}
	if strings.TrimSpace(name) == "" {
		g.Name = tr("新标签组")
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
	a.bumpTabs()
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
	a.bumpTabs()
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
	a.bumpTabs()
}

func (a *App) removeTabFromGroup(tab *readerTab) {
	if tab == nil || tab.group == "" {
		return
	}
	tab.group = ""
	a.normalizeTabGroups()
	a.saveTabSession()
	a.bumpTabs()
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
	a.bumpTabs()
}

func (a *App) renameTabGroup(id, name string) {
	g := a.tabGroupByID(id)
	name = strings.TrimSpace(name)
	if g == nil || name == "" {
		return
	}
	g.Name = name
	a.saveTabSession()
	a.bumpTabs()
}

func (a *App) toggleTabGroup(id string) {
	if g := a.tabGroupByID(id); g != nil {
		g.Collapsed = !g.Collapsed
		a.saveTabSession()
		a.bumpTabs()
	}
}

func (a *App) closeTabGroup(id string) {
	ts := a.tabs()
	members := a.tabGroupMembers(id)
	if len(members) == 0 {
		a.pruneTabGroups()
		a.bumpTabs()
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
	a.bumpTabs()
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

func (a *App) tabGroupColor(g *tabGroup) s.Color {
	if g == nil {
		return s.Transparent
	}
	if parsedHexColor(g.Color) {
		return s.Hex(g.Color)
	}
	return s.Hex(tabGroupColors[0])
}

func parsedHexColor(hex string) bool {
	hex = strings.TrimSpace(hex)
	if len(hex) != 7 || hex[0] != '#' {
		return false
	}
	for i := 1; i < len(hex); i++ {
		c := hex[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func (a *App) tabChrome(body func()) {
	ts := a.tabs()
	ts.initSigs()
	c := ui.Current()
	bar := c.TitleBar()

	ui.Show(func() bool {
		ts.revSig.Get()
		a.sig().prefsRev.Get()
		return !a.tabsVertical()
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			if a.showWindowMenuBar() {
				a.windowTitleMenuBar()
			}
			a.marginaliaTabStrip()
			body()
		})
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			if a.showWindowMenuBar() {
				a.windowTitleMenuBar()
			} else {
				ui.Show(func() bool { return bar.Get().Height > 0 }, func() {
					ui.Row().DragWindow().Style(
						s.Gap(spaceTight), s.Align(s.Center), s.Background(marginStyle.Margin),
						s.Dynamic(func() s.Attr {
							b := bar.Get()
							return s.Of(s.Height(b.Height), s.Padding(0, b.Right+spaceGroup, 0, b.Left+spaceGroup))
						}),
					).Children(func() {
						ui.Spacer()
						a.updatePill()
						a.windowSettingsButton()
					})
				})
			}
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
				a.tabRail()
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(body)
			})
		})
	})
}

const (
	tabStripMaxWidth     float32 = 210
	tabStripCompactWidth float32 = 140
	tabStripMinWidth     float32 = 96
	tabStripPinnedWidth  float32 = 36
	tabStripScrollStep   float32 = 2 * (tabStripMinWidth + spaceTight)
)

func tabIconName(tab *readerTab) string {
	if tab == nil {
		return "library-big"
	}
	switch tab.kind {
	case tabLibrary:
		return "library-big"
	case tabNote:
		return "notebook-pen"
	case tabAdvanced:
		return "search"
	default:
		return "file-text"
	}
}

func tabStripItemKey(tab *readerTab) string {
	if tab == nil {
		return "home-lib"
	}
	return tab.key
}

func (a *App) tabDisplayTitle(tab *readerTab) string {
	if tab == nil || tab.kind == tabLibrary {
		return a.libraryTabTitle(tab)
	}
	return tab.title
}

var tabStripNavLook = s.Of(
	s.Width(24), s.Height(24), s.Radius(6),
	s.Justify(s.Center), s.Align(s.Center), s.NoShrink(true),
	hoverFade(s.Background(marginStyle.Fill)),
)

type tabScrollRevealKey struct {
	active   bool
	overflow bool
}

func tabStripTabWidth(slotW float32, count int) float32 {
	if count <= 0 || slotW <= 0 {
		return tabStripMaxWidth
	}
	avail := slotW - float32(count-1)*spaceTight
	w := float32(math.Floor(float64(avail / float32(count))))
	if w >= tabStripMaxWidth {
		return tabStripMaxWidth
	}
	if w < tabStripMinWidth {
		return tabStripMinWidth
	}
	return w
}

func tabStripHandleScroll(scroll *ui.ScrollState, ev ui.ScrollEvent) bool {
	maxX := scroll.MaxX()
	if maxX <= 0.5 || ev.DX != 0 || ev.DY == 0 {
		return false
	}
	curX, _, ok := scroll.Target()
	if !ok {
		curX = scroll.X()
	}
	scroll.ScrollTo(max(0, min(curX+ev.DY, maxX)), 0)
	return true
}

func (a *App) tabOverflowMenu(m *ui.Menu) {
	ts := a.tabs()
	m.MaxWidth(320)
	order := a.tabOrder()
	for _, tab := range order {
		t := tab
		m.Item(a.tabDisplayTitle(t)).Checked(ts.cur == t).OnClick(func() {
			a.selectTab(t)
		})
	}
	if len(order) > 0 {
		m.Separator()
	}
	m.Item(tr("标签页管理器")).OnClick(a.openTabManager)
}

func (a *App) marginaliaTabStripContent(scroll *ui.ScrollState) {
	ts := a.tabs()
	pinnedMemo := ui.NewMemoFunc(func() []*readerTab {
		ts.revSig.Get()
		var out []*readerTab
		for _, t := range a.tabOrder() {
			if a.tabPinned(t) {
				out = append(out, t)
			}
		}
		return out
	}, nil)
	unpinnedMemo := ui.NewMemoFunc(func() []*readerTab {
		ts.revSig.Get()
		var out []*readerTab
		for _, t := range a.tabOrder() {
			if !a.tabPinned(t) {
				out = append(out, t)
			}
		}
		return out
	}, nil)
	ui.For(pinnedMemo, tabStripItemKey, func(tab *readerTab) {
		a.marginaliaTabButton(tab, nil)
	})
	slot := ui.Row().Style(
		s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.End),
	)
	slotSize := slot.Size()
	ui.Watch(func() float32 {
		return slotSize.Get().Width
	}, func(w, _ float32) {
		if w > 0 && w != ts.stripSlotW.Peek() {
			ts.stripSlotW.Set(w)
		}
	})
	tabWidthMemo := ui.NewMemo(func() float32 {
		ts.revSig.Get()
		return tabStripTabWidth(ts.stripSlotW.Get(), len(unpinnedMemo.Get()))
	})
	slot.Children(func() {
		ui.Row().
			TrackScroll(scroll).
			Scrollbars(false).
			OnScroll(func(ev ui.ScrollEvent) bool {
				return tabStripHandleScroll(scroll, ev)
			}).
			Style(
				s.Height(s.Fill), s.Shrink(1), s.MinWidth(0),
				s.Gap(spaceTight), s.Align(s.End), s.Overflow(s.ScrollX),
			).
			Children(func() {
				ui.For(unpinnedMemo, tabStripItemKey, func(tab *readerTab) {
					a.marginaliaTabButton(tab, tabWidthMemo)
				})
			})
		ui.Show(func() bool {
			return scroll.MaxX() > 0.5
		}, func() {
			ui.Row().Style(
				s.Height(28), s.Align(s.Center), s.Gap(spaceHair),
				s.Margin(0, 0, 0, spaceTight), s.NoShrink(true),
			).Children(func() {
				ui.Box().Style(s.Width(1), s.Height(14), s.Margin(0, spaceHair), s.Background(marginStyle.Separator), s.NoShrink(true))
				ui.ButtonBase().Key("tab-scroll-left").Style(tabStripNavLook).
					Label(tr("向左滚动标签页")).Tooltip(tr("向左滚动标签页")).
					Disabled(func() bool { return scroll.X() <= 0.5 }).
					OnClick(func() {
						scroll.ScrollTo(max(0, scroll.X()-tabStripScrollStep), 0)
					}).
					Children(func() {
						ui.Icon(icons.Get("chevron-left")).Style(s.FontSize(13), s.TextColor(marginStyle.InkSecondary))
					})
				ui.ButtonBase().Key("tab-scroll-right").Style(tabStripNavLook).
					Label(tr("向右滚动标签页")).Tooltip(tr("向右滚动标签页")).
					Disabled(func() bool { return scroll.MaxX()-scroll.X() <= 0.5 }).
					OnClick(func() {
						scroll.ScrollTo(min(scroll.MaxX(), scroll.X()+tabStripScrollStep), 0)
					}).
					Children(func() {
						ui.Icon(icons.Get("chevron-right")).Style(s.FontSize(13), s.TextColor(marginStyle.InkSecondary))
					})
				ui.ButtonBase().Key("tab-overflow-menu").Style(tabStripNavLook).
					Label(tr("所有标签页")).Tooltip(tr("所有标签页")).
					PopoverMenuButton(a.tabOverflowMenu).
					Children(func() {
						ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(13), s.TextColor(marginStyle.InkSecondary))
					})
			})
		})
		ui.Spacer()
	})
}

func (a *App) marginaliaTabStrip() {
	ts := a.tabs()
	ts.initSigs()
	c := ui.Current()
	if a.showWindowMenuBar() {
		stripRow := ui.Row().DragWindow().Label(tr("标签栏")).Style(
			s.Height(32), s.Padding(0, spacePair, 0, spacePair), s.Gap(spaceTight), s.Align(s.End),
			s.Background(marginStyle.Margin),
		)
		a.trackTabStripElement(stripRow)
		a.bindTabStripSurfaceDrops(stripRow)
		stripRow.Children(func() {
			a.marginaliaTabStripContent(ts.stripScroll)
		})
		return
	}
	bar := c.TitleBar()
	stripRow := ui.Row().DragWindow().Label(tr("标签栏")).Style(
		s.Gap(spaceTight), s.Align(s.End), s.Background(marginStyle.Margin),
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			h := max(b.Height, 34)
			return s.Of(s.Height(h), s.Padding(0, b.Right+spaceGroup, 0, b.Left+spaceGroup))
		}),
	)
	a.trackTabStripElement(stripRow)
	a.bindTabStripSurfaceDrops(stripRow)
	stripRow.Children(func() {
		a.marginaliaTabStripContent(ts.stripScroll)
		ui.Row().Style(
			s.Align(s.Center), s.Gap(spaceTight), s.NoShrink(true),
			s.Dynamic(func() s.Attr { return s.Height(max(bar.Get().Height, 34)) }),
		).Children(func() {
			a.updatePill()
			a.windowSettingsButton()
		})
	})
}

func (a *App) marginaliaTabButton(tab *readerTab, tabWidth *ui.Memo[float32]) {
	ts := a.tabs()
	c := ui.Current()
	icon := tabIconName(tab)
	isPinned := ui.NewMemo(func() bool {
		ts.revSig.Get()
		return a.tabPinned(tab)
	})
	isCur := ui.NewMemo(func() bool {
		ts.revSig.Get()
		return ts.cur == tab
	})
	titleMemo := ui.NewMemo(func() string {
		ts.revSig.Get()
		a.sig().langRev.Get()
		if tab == nil || tab.kind == tabLibrary {
			a.sig().nav.Get()
			a.sig().cur.Get()
			return ui.Untrack(func() string { return a.libraryTabTitle(tab) })
		}
		return tab.title
	})
	dragOver := ui.NewSignal(false)
	closed := false
	midDown := false
	hovered := false

	el := ui.Row().Focusable().Key(tabStripItemKey(tab)).Label(titleMemo.Get).Tooltip(titleMemo.Get)
	if tab != nil {
		if a.canNativeTabDrag() {
			a.bindTabDrag(el, tab)
		} else {
			el.Drag(tabDrag{tab: tab, from: a})
		}
	}
	el.OnDropOperation(func(_ tabDrag, _ transfer.Offer) transfer.Operation {
		return transfer.Move
	})
	el.OnDragOver(func(_ tabDrag, over bool) { dragOver.Set(over) })
	el.OnDrop(func(d tabDrag, _ ui.Point) {
		dragOver.Set(false)
		idx := 0
		if tab != nil {
			idx = max(0, a.tabIndex(tab))
		}
		c.Post(func() {
			a.acceptTabDrop(d, idx)
		})
	})
	a.bindTabHoverSwitch(el, tab)
	if tab != nil {
		el.OnHover(func(in bool) { hovered = in })
		el.OnPointer(func(ev ui.PointerEvent) {
			if ev.Button != 2 {
				return
			}
			switch ev.Kind {
			case ui.PointerPress:
				midDown = true
				ts.midPressed = tab
			case ui.PointerCancel:
				midDown = false
				if ts.midPressed == tab {
					ts.midPressed = nil
				}
			case ui.PointerRelease:
				wasDown := midDown || ts.midPressed == tab
				midDown = false
				if ts.midPressed == tab {
					ts.midPressed = nil
				}
				inside := hovered
				if b := el.Bounds(); b.W > 0 && b.H > 0 {
					inside = ev.X >= 0 && ev.Y >= 0 && ev.X <= b.W && ev.Y <= b.H
				}
				if wasDown && inside && !a.tabPinned(tab) {
					closed = true
					a.closeTab(tab)
				}
			}
		})
	}
	el.OnClick(func() {
		if closed {
			closed = false
			return
		}
		a.selectTab(tab)
	})
	el.PopoverMenu(func(menu *ui.Menu) {
		idx := -1
		if tab != nil {
			idx = a.tabIndex(tab)
		}
		a.tabMenu(menu, tab, idx)
	})

	stateAttr := s.Dynamic(func() s.Attr {
		if dragOver.Get() {
			return s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
		}
		if isCur.Get() {
			return s.Of(
				s.Background(marginStyle.Paper),
				s.BorderWidth(1, 1, 0, 1), s.BorderColor(marginStyle.Separator),
			)
		}
		return s.Hover(s.Background(marginStyle.Fill))
	})
	ui.Watch(func() tabScrollRevealKey {
		return tabScrollRevealKey{
			active:   !isPinned.Get() && isCur.Get(),
			overflow: ts.stripScroll.MaxX() > 0.5,
		}
	}, func(k, _ tabScrollRevealKey) {
		if k.active {
			el.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
		}
	})
	el.Style(
		s.Height(28), s.Align(s.Center), s.NoShrink(true), s.Radius(7, 7, 0, 0),
		s.Dynamic(func() s.Attr {
			if isPinned.Get() {
				return s.Of(s.Width(tabStripPinnedWidth), s.Justify(s.Center), s.Padding(0), s.Gap(0))
			}
			if tab == nil && tabWidth == nil {
				return s.Of(s.Padding(0, spacePair), s.Gap(spaceGroup))
			}
			w := tabStripMaxWidth
			if tabWidth != nil {
				w = tabWidth.Get()
			}
			if w < tabStripCompactWidth {
				return s.Of(s.Width(w), s.Padding(0, spaceHair, 0, spaceTight), s.Gap(spaceHair))
			}
			return s.Of(s.Width(w), s.Padding(0, spaceGroup, 0, spacePair), s.Gap(spaceGroup))
		}),
		stateAttr,
	)
	el.Children(func() {
		ui.Icon(icons.Get(icon)).Style(
			s.FontSize(14), s.NoShrink(true),
			s.TextColor(func() s.Color {
				if isCur.Get() {
					return marginStyle.Ink
				}
				return marginStyle.InkTertiary
			}),
		)
		ui.Show(func() bool { return !isPinned.Get() }, func() {
			ui.Text(titleMemo.Get).Style(
				s.FontSize(12), s.SingleLine(true), s.Grow(1), s.Shrink(1),
				s.TextColor(func() s.Color {
					if isCur.Get() {
						return marginStyle.Ink
					}
					return marginStyle.InkTertiary
				}),
			)
			wp3bFlatIcon("x", tr("关闭标签页")).OnClick(func() {
				closed = true
				a.requestCloseTab(tab, false)
			})
		})
		if tab != nil && tab.att != 0 {
			ui.DynamicOn(func() tabProgressKey {
				ts.revSig.Get()
				t := c.Theme()
				e, ok := a.tabProgress(tab.att)
				return tabProgressKey{ok: ok, pct: e.Pct, accent: t.Accent, success: t.Success}
			}, func(tabProgressKey) {
				a.tabProgressLine(themeSnap(c), tab.att)
			})
		}
	})
}

type railItem struct {
	key        string
	isGroup    bool
	group      *tabGroup
	groupCount int
	tab        *readerTab
}

func (a *App) tabRail() {
	ts := a.tabs()
	ts.initSigs()
	c := ui.Current()
	bar := c.TitleBar()
	collapsedMemo := ui.NewMemo(func() bool {
		ts.revSig.Get()
		a.sig().prefsRev.Get()
		return a.tabsCollapsed()
	})

	railCol := ui.Column().Label(tr("标签列")).Style(
		s.NoShrink(true), s.Background(marginStyle.Margin),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(marginStyle.Separator),
		s.Dynamic(func() s.Attr {
			w := float32(196)
			if collapsedMemo.Get() {
				w = 46
			}
			return s.Of(s.Width(w), s.Basis(w))
		}),
	)
	a.trackTabStripElement(railCol)
	a.bindTabStripSurfaceDrops(railCol)
	railCol.Children(func() {
		a.tabRailHeader(collapsedMemo)
		ui.ScrollView().Style(s.Grow(1)).Children(func() {
			ui.Column().Style(s.Padding(spaceTight, spaceTight), s.Gap(spaceTight)).Children(func() {
				itemsMemo := ui.NewMemoFunc(func() []railItem {
					ts.revSig.Get()
					order := a.tabOrder()
					var out []railItem
					for i := 0; i < len(order); {
						tab := order[i]
						if tab == nil {
							out = append(out, railItem{key: "t:home-lib", tab: nil})
							i++
							continue
						}
						g := a.tabGroupByID(tab.group)
						if g == nil || tab.pinned {
							out = append(out, railItem{key: "t:" + tab.key, tab: tab})
							i++
							continue
						}
						n := a.tabGroupRun(order, i, g.ID)
						out = append(out, railItem{
							key:        "g:" + g.ID,
							isGroup:    true,
							group:      g,
							groupCount: n,
						})
						if !g.Collapsed {
							for k := 0; k < n; k++ {
								t := order[i+k]
								out = append(out, railItem{key: "t:" + t.key, tab: t})
							}
						}
						i += n
					}
					return out
				}, nil)
				ui.For(itemsMemo, func(it railItem) string { return it.key }, func(it railItem) {
					if it.isGroup {
						a.tabRailGroupHeader(it.group, collapsedMemo)
						return
					}
					a.tabRailItem(it.tab, collapsedMemo)
				})
			})
		})
		ui.Show(func() bool { return !collapsedMemo.Get() }, func() {
			ui.Row().Style(s.Padding(spaceHair, spaceGroup, spaceGroup, spaceGroup), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Button(tr("标签页管理器")).OnClick(a.openTabManager).Style(s.FontSize(11), s.Grow(1))
			})
		}, func() {
			ui.Show(func() bool { return !a.showWindowMenuBar() && bar.Get().Height == 0 }, func() {
				ui.Column().Style(s.Padding(spaceTight, 0, spaceGroup, 0), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					a.windowSettingsButton()
				})
			})
		})
	})
}

func (a *App) tabRailHeader(collapsedMemo *ui.Memo[bool]) {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Row().DragWindow().Style(
		s.Height(34), s.Padding(0, spaceGroup), s.Gap(spaceTight), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Show(collapsedMemo.Get, func() {
			wp3bFlatIcon("panel-left", tr("展开标签列")).OnClick(func() {
				a.setBoolPref(prefTabsCollapsed, false)
				a.prefsChanged()
				a.invalidate()
			})
		}, func() {
			ui.Text(tr("标签页")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
			ui.Show(func() bool { return !a.showWindowMenuBar() && bar.Get().Height == 0 }, func() {
				a.windowSettingsButton()
			})
			wp3bFlatIcon("list-tree", tr("标签页管理器")).OnClick(a.openTabManager)
			wp3bFlatIcon("panel-left", tr("收起标签列")).OnClick(func() {
				a.setBoolPref(prefTabsCollapsed, true)
				a.prefsChanged()
				a.invalidate()
			})
		})
	})
}

func (a *App) tabRailItem(tab *readerTab, collapsedMemo *ui.Memo[bool]) {
	ts := a.tabs()
	c := ui.Current()
	icon := tabIconName(tab)
	isPinned := ui.NewMemo(func() bool {
		ts.revSig.Get()
		return a.tabPinned(tab)
	})
	isCur := ui.NewMemo(func() bool {
		ts.revSig.Get()
		return ts.cur == tab
	})
	titleMemo := ui.NewMemo(func() string {
		ts.revSig.Get()
		a.sig().langRev.Get()
		if tab == nil || tab.kind == tabLibrary {
			a.sig().nav.Get()
			a.sig().cur.Get()
			return ui.Untrack(func() string { return a.libraryTabTitle(tab) })
		}
		return tab.title
	})
	dragOver := ui.NewSignal(false)
	closed := false
	midDown := false
	hovered := false

	el := ui.Row().Focusable().Key(tabStripItemKey(tab)).Label(titleMemo.Get).Tooltip(titleMemo.Get)
	if tab != nil {
		if a.canNativeTabDrag() {
			a.bindTabDrag(el, tab)
		} else {
			el.Drag(tabDrag{tab: tab, from: a})
		}
	}
	el.OnDropOperation(func(_ tabDrag, _ transfer.Offer) transfer.Operation {
		return transfer.Move
	})
	el.OnDragOver(func(_ tabDrag, over bool) { dragOver.Set(over) })
	el.OnDrop(func(d tabDrag, _ ui.Point) {
		dragOver.Set(false)
		idx := 0
		if tab != nil {
			idx = max(0, a.tabIndex(tab))
		}
		c.Post(func() {
			a.acceptTabDrop(d, idx)
			a.invalidate()
		})
	})
	a.bindTabHoverSwitch(el, tab)
	if tab != nil {
		el.OnHover(func(in bool) { hovered = in })
		el.OnPointer(func(ev ui.PointerEvent) {
			if ev.Button != 2 {
				return
			}
			switch ev.Kind {
			case ui.PointerPress:
				midDown = true
				ts.midPressed = tab
			case ui.PointerCancel:
				midDown = false
				if ts.midPressed == tab {
					ts.midPressed = nil
				}
			case ui.PointerRelease:
				wasDown := midDown || ts.midPressed == tab
				midDown = false
				if ts.midPressed == tab {
					ts.midPressed = nil
				}
				inside := hovered
				if b := el.Bounds(); b.W > 0 && b.H > 0 {
					inside = ev.X >= 0 && ev.Y >= 0 && ev.X <= b.W && ev.Y <= b.H
				}
				if wasDown && inside && !a.tabPinned(tab) {
					closed = true
					a.closeTab(tab)
				}
			}
		})
	}
	el.OnClick(func() {
		if closed {
			closed = false
			return
		}
		a.selectTab(tab)
	})
	el.ContextMenu(func(m *ui.Menu) {
		idx := -1
		if tab != nil {
			idx = a.tabIndex(tab)
		}
		a.tabMenu(m, tab, idx)
	})

	el.Style(
		s.Padding(0, spaceTight), s.Gap(spaceGroup), s.Radius(5), s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			h := float32(34)
			if tab != nil && !collapsedMemo.Get() {
				h = 44
			}
			if dragOver.Get() {
				return s.Of(s.Height(h), s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
			}
			if isCur.Get() {
				return s.Of(
					s.Height(h),
					s.Background(s.Palette.Background),
					s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				)
			}
			return s.Of(s.Height(h), s.Hover(s.Background(s.Palette.SurfaceHover)))
		}),
	)

	el.Children(func() {
		if tab != nil {
			ui.Dynamic(func() {
				ts.revSig.Get()
				if g := a.tabGroupByID(tab.group); g != nil {
					h := float32(34)
					if !collapsedMemo.Get() {
						h = 44
					}
					ui.Box().Style(
						s.Width(3), s.Height(h-16), s.Radius(2),
						s.Background(a.tabGroupColor(g)), s.NoShrink(true),
					)
				}
			})
		}
		ui.Icon(icons.Get(icon)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Show(collapsedMemo.Get, func() {
			if tab != nil && tab.att != 0 {
				ui.DynamicOn(func() tabProgressKey {
					ts.revSig.Get()
					t := c.Theme()
					e, ok := a.tabProgress(tab.att)
					return tabProgressKey{ok: ok, pct: e.Pct, accent: t.Accent, success: t.Success}
				}, func(tabProgressKey) {
					a.tabProgressLine(themeSnap(c), tab.att)
				})
			}
		}, func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Justify(s.Center)).Children(func() {
				ui.Text(titleMemo.Get).Style(s.FontSize(11.5), s.MaxLines(2), s.Ellipsis("…"))
			})
			ui.Show(func() bool { return !isPinned.Get() }, func() {
				wp3bFlatIcon("x", tr("关闭标签页")).OnClick(func() {
					closed = true
					a.requestCloseTab(tab, false)
				})
			})
			if tab != nil && tab.att != 0 {
				ui.DynamicOn(func() tabProgressKey {
					ts.revSig.Get()
					t := c.Theme()
					e, ok := a.tabProgress(tab.att)
					return tabProgressKey{ok: ok, pct: e.Pct, accent: t.Accent, success: t.Success}
				}, func(tabProgressKey) {
					a.tabProgressLine(themeSnap(c), tab.att)
				})
			}
		})
	})
}

func (a *App) tabGroupRun(list []*readerTab, start int, id string) int {
	n := 0
	for i := start; i < len(list) && list[i] != nil && !list[i].pinned && list[i].group == id; i++ {
		n++
	}
	return n
}

func (a *App) tabRailGroupHeader(g *tabGroup, collapsedMemo *ui.Memo[bool]) {
	ts := a.tabs()
	c := ui.Current()
	ui.Show(collapsedMemo.Get, func() {
		bar := ui.Row().Focusable().
			Label(func() string {
				ts.revSig.Get()
				return trf("标签组 %s", g.Name)
			}).
			Tooltip(func() string {
				ts.revSig.Get()
				return g.Name
			}).
			OnClick(func() {
				a.toggleTabGroup(g.ID)
				a.invalidate()
			}).
			Style(
				s.Height(10), s.Margin(spaceTight, spaceHair, spaceTight, spaceHair), s.Radius(3),
				s.Dynamic(func() s.Attr {
					ts.revSig.Get()
					return s.Background(a.tabGroupColor(g))
				}),
			)
		bar.PopoverMenu(func(m *ui.Menu) { a.tabGroupMenu(m, g) })
	}, func() {
		ui.Show(func() bool {
			ts.revSig.Get()
			return ts.groupEditing == g.ID
		}, func() {
			a.tabGroupRenameRow(g)
		}, func() {
			dragOver := ui.NewSignal(false)
			row := ui.Row().
				Label(func() string {
					ts.revSig.Get()
					return trf("标签组 %s", g.Name)
				}).
				Tooltip(func() string {
					ts.revSig.Get()
					return g.Name
				})
			row.OnDropOperation(func(_ tabDrag, _ transfer.Offer) transfer.Operation {
				return transfer.Move
			})
			row.OnDragOver(func(_ tabDrag, over bool) { dragOver.Set(over) })
			row.OnDrop(func(d tabDrag, _ ui.Point) {
				dragOver.Set(false)
				c.Post(func() {
					if a.isWindowClosed() || !a.isLiveWindow() {
						return
					}
					src := d.from
					if src == nil && d.tab != nil {
						src = a.ownerWindowOfTab(d.tab)
					}
					if src != nil && src != a {
						moveOrFocusTabInWindow(src, a, d.tab, -1)
						if kept := a.findEquivalentTab(d.tab); kept != nil {
							d.tab = kept
						}
					}
					if d.tab != nil && !d.tab.pinned && a.tabIndex(d.tab) >= 0 {
						a.addTabToGroup(d.tab, g.ID)
					}
					a.invalidate()
				})
			})
			row.Style(
				s.Height(24), s.Padding(0, spaceTight), s.Gap(spaceTight), s.Radius(4), s.Align(s.Center),
				s.Dynamic(func() s.Attr {
					ts.revSig.Get()
					col := a.tabGroupColor(g)
					var extra s.Attr
					if g.Collapsed {
						extra = s.Opacity(0.9)
					}
					if dragOver.Get() {
						extra = s.Of(extra, s.BorderWidth(1), s.BorderColor(col))
					}
					return s.Of(s.Background(col.Alpha(0.14)), extra)
				}),
			)
			row.Children(func() {
				ui.Dynamic(func() {
					ts.revSig.Get()
					t := c.Theme()
					col := a.tabGroupColor(g)
					chevron := "chevron-down"
					chevronLabel := tr("收起标签组")
					if g.Collapsed {
						chevron = "chevron-right"
						chevronLabel = tr("展开标签组")
					}
					wp3bFlatIcon(chevron, chevronLabel).OnClick(func() {
						a.toggleTabGroup(g.ID)
						a.invalidate()
					})
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(col), s.NoShrink(true))
					ui.Text(g.Name).Style(
						s.FontSize(11), s.TextColor(col.Mix(t.Text, 0.55)),
						s.SingleLine(true), s.Grow(1), s.Shrink(1),
					)
					ui.Text(strconv.Itoa(len(a.tabGroupMembers(g.ID)))).Style(
						s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true),
					)
					wp3bFlatIcon("x", tr("关闭整组")).OnClick(func() {
						a.closeTabGroup(g.ID)
						a.invalidate()
					})
				})
			})
			row.ContextMenu(func(m *ui.Menu) { a.tabGroupMenu(m, g) })
		})
	})
}

func (a *App) tabGroupMenu(m *ui.Menu, g *tabGroup) {
	if g == nil {
		return
	}
	m.Item(tr("收起")).Disabled(g.Collapsed).OnClick(func() {
		a.toggleTabGroup(g.ID)
		a.invalidate()
	})
	m.Item(tr("展开")).Disabled(!g.Collapsed).OnClick(func() {
		a.toggleTabGroup(g.ID)
		a.invalidate()
	})
	m.Separator()
	m.Item(tr("重命名…")).OnClick(func() {
		ts := a.tabs()
		ts.initSigs()
		ts.groupEditing = g.ID
		ts.groupDraft = g.Name
		ts.groupDraftSig.Set(g.Name)
		a.bumpTabs()
		a.invalidate()
	})
	m.Item(tr("整组关闭")).OnClick(func() {
		a.closeTabGroup(g.ID)
		a.invalidate()
	})
}

func (a *App) tabGroupRenameRow(g *tabGroup) {
	ts := a.tabs()
	ts.initSigs()
	ui.Watch(ts.groupDraftSig.Get, func(v string, _ string) {
		ts.groupDraft = v
	})
	row := ui.Row().Style(s.Height(26), s.Padding(0, spaceTight), s.Gap(spaceTight), s.Align(s.Center))
	row.OnShortcut(0, ui.KeyEscape, func() {
		ts.groupEditing = ""
		a.bumpTabs()
		a.invalidate()
	})
	row.Children(func() {
		ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(a.tabGroupColor(g)), s.NoShrink(true))
		ui.TextInput(ts.groupDraftSig).
			OnSubmit(func() {
				a.renameTabGroup(g.ID, ts.groupDraftSig.Peek())
				ts.groupEditing = ""
				a.bumpTabs()
				a.invalidate()
			}).
			AutoFocus().
			Label(tr("标签组名称")).
			Style(s.FontSize(11), s.Grow(1))
	})
}
