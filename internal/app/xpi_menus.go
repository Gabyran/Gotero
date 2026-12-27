package app

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/xpi"
)

const (
	xpiMenuTTL           = 2 * time.Second
	xpiMenuFetchTimeout  = 10 * time.Second
	xpiMenuInvokeTimeout = 30 * time.Second
	xpiBarDelay          = 150 * time.Millisecond
)

var xpiBarTargets = []string{"file", "edit", "view", "tools", "help"}

type xpiMenuEntry struct {
	menus []xpi.PluginMenu
	at    time.Time
	busy  bool
}

type xpiBarEntry struct {
	menus []xpi.PluginMenu
	sel   xpi.Selection
}

type xpiMenuEngine interface {
	Menus(ctx context.Context, target string, sel xpi.Selection) []xpi.PluginMenu
	InvokeMenu(ctx context.Context, pluginID, nodeID string, sel xpi.Selection) error
}

type xpiMenuState struct {
	mu       sync.Mutex
	entries  map[string]*xpiMenuEntry
	bar      map[string]xpiBarEntry
	barTimer *time.Timer
	barSel   xpi.Selection
	engine   xpiMenuEngine
}

type xpiMenuGroup struct {
	pluginID string
	nodes    []xpi.MenuNode
}

func (a *App) xpiMenuSource() xpiMenuEngine {
	if a.xpiMenu.engine != nil {
		return a.xpiMenu.engine
	}
	return a.xpi
}

func xpiMenuKey(target string, sel xpi.Selection) string {
	raw, err := json.Marshal(sel)
	if err != nil {
		return target
	}
	return target + "|" + string(raw)
}

func (a *App) xpiMenus(target string, sel xpi.Selection) []xpi.PluginMenu {
	if a.xpi == nil {
		return nil
	}
	st := &a.xpiMenu
	key := xpiMenuKey(target, sel)
	st.mu.Lock()
	if st.entries == nil {
		st.entries = map[string]*xpiMenuEntry{}
	}
	e := st.entries[key]
	if e == nil {
		e = &xpiMenuEntry{}
		st.entries[key] = e
	}
	menus := e.menus
	fetch := false
	if !e.busy && (e.at.IsZero() || time.Since(e.at) > xpiMenuTTL) {
		e.busy = true
		fetch = true
	}
	st.mu.Unlock()
	if fetch {
		a.xpiMenuRequest(key, target, sel)
	}
	return menus
}

func (a *App) xpiMenuRequest(key, target string, sel xpi.Selection) {
	src := a.xpiMenuSource()
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xpiMenuFetchTimeout)
		defer cancel()
		menus := src.Menus(ctx, target, sel)
		a.onUI(func() {
			st := &a.xpiMenu
			st.mu.Lock()
			if e, ok := st.entries[key]; ok {
				e.menus, e.at, e.busy = menus, time.Now(), false
			}
			st.mu.Unlock()
		})
	})
}

func (a *App) xpiMenuInvoke(pluginID, nodeID string, sel xpi.Selection) {
	if a.xpi == nil {
		return
	}
	src := a.xpiMenuSource()
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xpiMenuInvokeTimeout)
		defer cancel()
		if err := src.InvokeMenu(ctx, pluginID, nodeID, sel); err != nil {
			a.onUI(func() { a.setStatus("插件操作失败：" + err.Error()) })
		}
	})
}

func xpiCleanNodes(nodes []xpi.MenuNode) []xpi.MenuNode {
	out := make([]xpi.MenuNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Hidden {
			continue
		}
		switch n.Type {
		case "separator":
			if len(out) == 0 || out[len(out)-1].Type == "separator" {
				continue
			}
			out = append(out, xpi.MenuNode{ID: n.ID, Type: "separator"})
		case "submenu":
			kids := xpiCleanNodes(n.Children)
			if len(kids) == 0 {
				continue
			}
			n.Children = kids
			out = append(out, n)
		default:
			if n.Label == "" {
				continue
			}
			n.Children = nil
			out = append(out, n)
		}
	}
	for len(out) > 0 && out[len(out)-1].Type == "separator" {
		out = out[:len(out)-1]
	}
	return out
}

func xpiMenuGroups(menus []xpi.PluginMenu) []xpiMenuGroup {
	out := make([]xpiMenuGroup, 0, len(menus))
	for _, pm := range menus {
		nodes := xpiCleanNodes(pm.Nodes)
		if len(nodes) == 0 {
			continue
		}
		out = append(out, xpiMenuGroup{pluginID: pm.PluginID, nodes: nodes})
	}
	return out
}

func (a *App) xpiMenuDraw(m *ui.Menu, menus []xpi.PluginMenu, sel xpi.Selection, run func(func())) {
	groups := xpiMenuGroups(menus)
	for _, g := range groups {
		m.Separator()
		a.xpiMenuNodes(m, g.nodes, g.pluginID, sel, run)
	}
}

func (a *App) xpiMenuNodes(m *ui.Menu, nodes []xpi.MenuNode, pluginID string, sel xpi.Selection, run func(func())) {
	for _, n := range nodes {
		switch n.Type {
		case "separator":
			m.Separator()
		case "submenu":
			kids := n.Children
			m.Submenu(n.Label, func(s *ui.Menu) {
				a.xpiMenuNodes(s, kids, pluginID, sel, run)
			})
		default:
			pid, nid := pluginID, n.ID
			m.Item(n.Label).Disabled(n.Disabled).Checked(n.Checked).OnClick(func() {
				run(func() { a.xpiMenuInvoke(pid, nid, sel) })
			})
		}
	}
}

func (a *App) pluginItemMenu(m *ui.Menu, id int64) {
	if a.xpi == nil || a.inTrash() {
		return
	}
	sel := xpi.Selection{ItemIDs: a.targetIDs(id), LibraryID: 1}
	a.xpiMenuDraw(m, a.xpiMenus("item", sel), sel, a.afterBuild)
}

func (a *App) pluginCollMenu(m *ui.Menu, k string) {
	if a.xpi == nil || !strings.HasPrefix(k, "coll:") {
		return
	}
	id := navColl(k)
	if id == 0 || !a.hasColl(id) {
		return
	}
	sel := xpi.Selection{CollectionID: id, LibraryID: 1}
	a.xpiMenuDraw(m, a.xpiMenus("collection", sel), sel, a.afterBuild)
}

func (r *nativeReader) pluginReaderMenu(m *ui.Menu) {
	a := r.opts.App
	if a == nil || a.xpi == nil {
		return
	}
	sel := xpi.Selection{ReaderItemID: a.xpiReaderAtt(r), LibraryID: 1}
	a.xpiMenuDraw(m, a.xpiMenus("reader", sel), sel, func(f func()) { f() })
}

func (a *App) xpiReaderAtt(r *nativeReader) int64 {
	for _, tab := range a.allTabs() {
		if tab != nil && tab.r == r {
			return tab.att
		}
	}
	if tab := a.tabs().cur; tab != nil && tab.kind == tabReader {
		return tab.att
	}
	return 0
}

func (a *App) pluginBarItems(target string) []*mygo.MenuItem {
	if a.xpi == nil {
		return nil
	}
	st := &a.xpiMenu
	st.mu.Lock()
	entry := st.bar[target]
	st.mu.Unlock()
	var out []*mygo.MenuItem
	for _, g := range xpiMenuGroups(entry.menus) {
		out = append(out, mygo.Separator())
		out = append(out, a.xpiBarNodes(g.nodes, g.pluginID, entry.sel)...)
	}
	return out
}

func (a *App) xpiBarNodes(nodes []xpi.MenuNode, pluginID string, sel xpi.Selection) []*mygo.MenuItem {
	out := make([]*mygo.MenuItem, 0, len(nodes))
	for _, n := range nodes {
		switch n.Type {
		case "separator":
			out = append(out, mygo.Separator())
		case "submenu":
			out = append(out, &mygo.MenuItem{Label: n.Label, Submenu: a.xpiBarNodes(n.Children, pluginID, sel)})
		default:
			pid, nid := pluginID, n.ID
			it := &mygo.MenuItem{Label: n.Label, Disabled: n.Disabled,
				Click: func(*mygo.MenuItem, *mygo.Window) { a.xpiMenuInvoke(pid, nid, sel) }}
			if n.Checked {
				it.Type = mygo.MenuItemCheckbox
				it.Checked = true
			}
			out = append(out, it)
		}
	}
	return out
}

func (a *App) stopPluginBarTimer() {
	if a == nil {
		return
	}
	st := &a.xpiMenu
	st.mu.Lock()
	t := st.barTimer
	st.barTimer = nil
	st.mu.Unlock()
	if t != nil {
		t.Stop()
	}
}

func (a *App) refreshPluginBar() {
	if a.xpi == nil {
		return
	}
	sel := a.xpiBarSelection()
	st := &a.xpiMenu
	st.mu.Lock()
	st.barSel = sel
	if st.barTimer != nil {
		st.mu.Unlock()
		return
	}
	st.barTimer = time.AfterFunc(xpiBarDelay, a.xpiBarFlush)
	st.mu.Unlock()
}

func (a *App) xpiBarFlush() {
	st := &a.xpiMenu
	st.mu.Lock()
	st.barTimer = nil
	sel := st.barSel
	st.mu.Unlock()
	a.xpiBarRequest(sel)
}

func (a *App) xpiBarRequest(sel xpi.Selection) {
	src := a.xpiMenuSource()
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xpiMenuFetchTimeout)
		defer cancel()
		got := make(map[string][]xpi.PluginMenu, len(xpiBarTargets))
		for _, target := range xpiBarTargets {
			got[target] = src.Menus(ctx, target, sel)
		}
		a.onUI(func() { a.xpiBarApply(got, sel) })
	})
}

func (a *App) xpiBarApply(got map[string][]xpi.PluginMenu, sel xpi.Selection) {
	st := &a.xpiMenu
	st.mu.Lock()
	if st.bar == nil {
		st.bar = map[string]xpiBarEntry{}
	}
	changed := false
	for target, menus := range got {
		if !xpiSameMenus(st.bar[target].menus, menus) {
			changed = true
		}
		st.bar[target] = xpiBarEntry{menus: menus, sel: sel}
	}
	st.mu.Unlock()
	if changed {
		if runtime.GOOS != "darwin" || a.menuOS != "" || len(a.helpMenuItems()) >= 2 {
			a.menu()
		}
	}
}

func xpiSameMenus(x, y []xpi.PluginMenu) bool {
	if len(x) == 0 && len(y) == 0 {
		return true
	}
	one, err := json.Marshal(x)
	if err != nil {
		return false
	}
	two, err := json.Marshal(y)
	if err != nil {
		return false
	}
	return string(one) == string(two)
}

func (a *App) xpiBarSelection() xpi.Selection {
	sel := xpi.Selection{LibraryID: 1}
	if ids := a.chosenIDs(); len(ids) > 0 {
		sel.ItemIDs = ids
	}
	cur := a.sig().cur.Peek()
	if cur.kind == "coll" {
		sel.CollectionID = cur.id
	}
	if tab := a.tabs().cur; tab != nil && tab.kind == tabReader {
		sel.ReaderItemID = tab.att
	}
	return sel
}
