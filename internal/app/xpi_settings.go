//go:build mygo_v0_pending

package app

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/xpi"
)

const xsetTimeout = 10 * time.Second

type xpiPaneView struct {
	pluginID string
	paneID   string
	host     *pluginViewHost
	loading  bool
	err      error
	closed   bool
}

type xpiSectionView struct {
	host    *pluginViewHost
	loading bool
	err     error
	closed  bool

	mu     sync.Mutex
	view   *xpi.View
	opened bool
	want   int64
	sent   int64
	busy   bool
}

type xpiViewsState struct {
	panes    map[string][]xpi.PrefPaneInfo
	sections []xpi.SectionInfo
	wins     map[string]*mygo.Window
	paneTab  map[string]int
	pviews   map[string]*xpiPaneView
	svies    map[string]*xpiSectionView
	expanded map[string]bool

	openPaneFn    func(ctx context.Context, pluginID, paneID string) (*xpi.View, error)
	openSectionFn func(ctx context.Context, pluginID, paneID string, itemID int64) (*xpi.View, error)
	setItemFn     func(ctx context.Context, v *xpi.View, itemID int64) error
}

func (s *xpiViewsState) paneMap() map[string]*xpiPaneView {
	if s.pviews == nil {
		s.pviews = map[string]*xpiPaneView{}
	}
	return s.pviews
}

func (s *xpiViewsState) sectionMap() map[string]*xpiSectionView {
	if s.svies == nil {
		s.svies = map[string]*xpiSectionView{}
	}
	return s.svies
}

func (s *xpiViewsState) winMap() map[string]*mygo.Window {
	if s.wins == nil {
		s.wins = map[string]*mygo.Window{}
	}
	return s.wins
}

func (s *xpiViewsState) tabMap() map[string]int {
	if s.paneTab == nil {
		s.paneTab = map[string]int{}
	}
	return s.paneTab
}

func (s *xpiViewsState) expandMap() map[string]bool {
	if s.expanded == nil {
		s.expanded = map[string]bool{}
	}
	return s.expanded
}

func xsetSectionKey(sec xpi.SectionInfo) string {
	return sec.PluginID + "." + sec.PaneID
}

func (a *App) xsetOpenPane(ctx context.Context, pluginID, paneID string) (*xpi.View, error) {
	if fn := a.xpiViews.openPaneFn; fn != nil {
		return fn(ctx, pluginID, paneID)
	}
	if a.xpi == nil {
		return nil, errors.New(tr("插件没在运行"))
	}
	return a.xpi.OpenPane(ctx, pluginID, paneID)
}

func (a *App) xsetOpenSection(ctx context.Context, pluginID, paneID string, itemID int64) (*xpi.View, error) {
	if fn := a.xpiViews.openSectionFn; fn != nil {
		return fn(ctx, pluginID, paneID, itemID)
	}
	if a.xpi == nil {
		return nil, errors.New(tr("插件没在运行"))
	}
	return a.xpi.OpenSection(ctx, pluginID, paneID, itemID)
}

func (a *App) xsetSetItem(ctx context.Context, v *xpi.View, itemID int64) error {
	if fn := a.xpiViews.setItemFn; fn != nil {
		return fn(ctx, v, itemID)
	}
	if v == nil {
		return errors.New(tr("视图不存在"))
	}
	return v.SetItem(ctx, itemID)
}

func (a *App) xsetRepaint() {
	if a.win != nil {
		a.win.Update(func() {})
	}
	if a.settingsWin != nil {
		a.settingsWin.Update(func() {})
	}
	if a.plugWin != nil {
		a.plugWin.Update(func() {})
	}
	for _, w := range a.xpiViews.wins {
		if w != nil {
			w.Update(func() {})
		}
	}
}

func (a *App) xsetCloseView(v *xpi.View) {
	if v == nil {
		return
	}
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xsetTimeout)
		defer cancel()
		v.Close(ctx)
	})
}

func (a *App) refreshPluginSections() {
	if a.xpi == nil {
		a.xsetApply(nil, nil)
		a.xsetRepaint()
		return
	}
	a.bg(func() {
		secs := a.xpi.Sections()
		panes := map[string][]xpi.PrefPaneInfo{}
		for _, p := range a.xpi.Plugins() {
			if p.State != xpiStateRunning {
				continue
			}
			if list := a.xpi.PrefPanes(p.ID); len(list) > 0 {
				panes[p.ID] = list
			}
		}
		a.onUI(func() { a.xsetApply(secs, panes) })
	})
}

func (a *App) xsetApply(secs []xpi.SectionInfo, panes map[string][]xpi.PrefPaneInfo) {
	state := &a.xpiViews
	state.sections = append([]xpi.SectionInfo(nil), secs...)
	state.panes = panes
	if state.panes == nil {
		state.panes = map[string][]xpi.PrefPaneInfo{}
	}
	live := make(map[string]bool, len(secs))
	for _, sec := range secs {
		live[xsetSectionKey(sec)] = true
	}
	for key, sv := range state.svies {
		if live[key] {
			continue
		}
		a.xsetCloseSection(sv)
		delete(state.svies, key)
	}
	for id, pv := range state.pviews {
		if len(state.panes[id]) > 0 {
			continue
		}
		a.xsetClosePane(pv)
		delete(state.pviews, id)
	}
	for id, w := range state.wins {
		if len(state.panes[id]) > 0 {
			continue
		}
		delete(state.wins, id)
		if w != nil {
			w.Close()
		}
	}
	a.xsetRepaint()
}

func (a *App) pluginSettingsButton(c *ui.Context, p xpi.PluginInfo) {
	if len(a.xpiViews.panes[p.ID]) == 0 {
		return
	}
	b := ui.Button(c, tr("插件设置…"))
	if p.State != xpiStateRunning {
		b.Disabled(true).Tooltip(tr("插件没在运行"))
	}
	if b.Clicked() {
		a.openPluginSettings(p)
	}
}

func (a *App) openPluginSettings(p xpi.PluginInfo) {
	wins := a.xpiViews.winMap()
	if w := wins[p.ID]; w != nil {
		w.Show()
		w.Focus()
		w.Update(func() {})
		return
	}
	id := p.ID
	title := p.Name
	if title == "" {
		title = p.ID
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     trf("%s 设置", title),
		Width:     640,
		Height:    540,
		MinWidth:  480,
		MinHeight: 360,
		Content:   ui.View(func(c *ui.Context) { a.xpiSettingsView(c, id) }),
	})
	wins[id] = w
	w.OnClosed(func() {
		if wins[id] != w {
			return
		}
		delete(wins, id)
		if pv := a.xpiViews.pviews[id]; pv != nil {
			a.xsetClosePane(pv)
			delete(a.xpiViews.pviews, id)
		}
	})
	w.Show()
	w.Focus()
}

func (a *App) xpiSettingsView(c *ui.Context, pluginID string) {
	t := c.Theme()
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Fill().Padding(16, 20).Gap(16).Children(func() {
			a.xsetPaneTabs(c, pluginID)
			pv := a.xsetPaneHost(pluginID)
			if pv != nil && pv.host != nil {
				if n := pv.host.Unsupported(); n > 0 {
					a.xsetUnsupportedBanner(c, t, n)
				}
			}
			a.xsetPaneBody(c, t, pv)
			ui.Spacer(c)
			ui.Text(c, tr("改了马上生效，不用保存")).FontSize(11).TextColor(t.TextMuted)
		})
	})
}

func (a *App) xsetPaneTabs(c *ui.Context, pluginID string) {
	list := a.xpiViews.panes[pluginID]
	if len(list) < 2 {
		return
	}
	tabs := a.xpiViews.tabMap()
	tab := tabs[pluginID]
	if tab < 0 || tab >= len(list) {
		tab = 0
	}
	labels := make([]string, len(list))
	for i, pane := range list {
		labels[i] = pane.Label
	}
	if !ui.Segmented(c.Key("xpi-pane-tabs-"+pluginID), &tab, labels...).Changed() {
		return
	}
	tabs[pluginID] = tab
	if pv := a.xpiViews.pviews[pluginID]; pv != nil {
		a.xsetClosePane(pv)
		delete(a.xpiViews.pviews, pluginID)
	}
}

func (a *App) xsetUnsupportedBanner(c *ui.Context, t *ui.Theme, n int) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 10).Radius(6).Background(t.Surface).Children(func() {
		ui.Icon(c, icons.Get("circle-alert")).FontSize(14).TextColor(t.Warning)
		ui.Text(c, trf("这一页有 %d 处内容 Gotero 显示不了，其他设置都能正常改", n)).FontSize(12).Grow(1)
	})
}

func (a *App) xsetPaneHost(pluginID string) *xpiPaneView {
	list := a.xpiViews.panes[pluginID]
	if len(list) == 0 {
		return nil
	}
	tab := a.xpiViews.paneTab[pluginID]
	if tab < 0 || tab >= len(list) {
		tab = 0
	}
	pane := list[tab]
	pviews := a.xpiViews.paneMap()
	if pv := pviews[pluginID]; pv != nil && pv.paneID == pane.ID {
		return pv
	}
	if pv := pviews[pluginID]; pv != nil {
		a.xsetClosePane(pv)
		delete(pviews, pluginID)
	}
	pv := &xpiPaneView{pluginID: pluginID, paneID: pane.ID, loading: true}
	pv.host = newPluginViewHost(a, func() { a.onUI(func() { a.xsetRepaint() }) })
	pviews[pluginID] = pv
	pid, paneID := pluginID, pane.ID
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xsetTimeout)
		defer cancel()
		v, err := a.xsetOpenPane(ctx, pid, paneID)
		a.onUI(func() {
			if a.xpiViews.pviews[pid] != pv {
				a.xsetCloseView(v)
				return
			}
			pv.loading = false
			if err != nil {
				pv.err = err
				return
			}
			pv.host.Attach(v)
		})
	})
	return pv
}

func (a *App) xsetPaneBody(c *ui.Context, t *ui.Theme, pv *xpiPaneView) {
	switch {
	case pv == nil:
		ui.Text(c, tr("这个插件的设置页是空的")).FontSize(12.5).TextColor(t.TextMuted)
	case pv.loading:
		ui.Text(c, tr("正在打开…")).FontSize(12.5).TextColor(t.TextMuted)
	case pv.err != nil:
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, tr("这页打不开：")).FontSize(12.5).TextColor(t.Danger)
			ui.Text(c, pv.err.Error()).FontSize(11.5).TextColor(t.Danger).Selectable()
		})
	case pv.host == nil || pv.host.Root() == nil:
		ui.Text(c, tr("这个插件的设置页是空的")).FontSize(12.5).TextColor(t.TextMuted)
	default:
		a.renderPluginView(c, t, pv.host)
	}
}

func (a *App) xsetClosePane(pv *xpiPaneView) {
	if pv == nil || pv.closed {
		return
	}
	pv.closed = true
	if pv.host != nil {
		pv.host.Close()
	}
}

func xsetSectionPref(key string) string {
	return "panes.xpi." + key + ".open"
}

func (a *App) xsetSectionOpen(key string) bool {
	expanded := a.xpiViews.expandMap()
	if v, ok := expanded[key]; ok {
		return v
	}
	open := true
	if a.st != nil {
		open = a.st.Pref(xsetSectionPref(key), "true") != "false"
	}
	expanded[key] = open
	return open
}

func (a *App) xsetSetSectionOpen(key string, open bool) {
	expanded := a.xpiViews.expandMap()
	if v, ok := expanded[key]; ok && v == open {
		return
	}
	expanded[key] = open
	if a.st == nil {
		return
	}
	if err := a.st.SetPref(xsetSectionPref(key), strconv.FormatBool(open)); err != nil {
		a.logf("pane pref: %v", err)
	}
}

func (a *App) xsetPushItem(sv *xpiSectionView, itemID int64) {
	sv.mu.Lock()
	sv.want = itemID
	sv.mu.Unlock()
	a.xsetKick(sv)
}

func (a *App) xsetKick(sv *xpiSectionView) {
	sv.mu.Lock()
	if !sv.opened || sv.busy || sv.view == nil || sv.want == sv.sent {
		sv.mu.Unlock()
		return
	}
	sv.busy = true
	sv.mu.Unlock()
	a.bg(func() { a.xsetPumpItems(sv) })
}

func (a *App) xsetPumpItems(sv *xpiSectionView) {
	for {
		sv.mu.Lock()
		if sv.view == nil || sv.want == sv.sent {
			sv.busy = false
			sv.mu.Unlock()
			return
		}
		id := sv.want
		v := sv.view
		sv.sent = id
		sv.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), xsetTimeout)
		err := a.xsetSetItem(ctx, v, id)
		cancel()
		if err != nil {
			sv.mu.Lock()
			sv.busy = false
			sv.mu.Unlock()
			return
		}
	}
}

func (a *App) xsetSectionHostIf(sec xpi.SectionInfo, open bool) *xpiSectionView {
	if !open {
		return nil
	}
	return a.xsetSectionHost(sec)
}

func (a *App) xsetSectionHost(sec xpi.SectionInfo) *xpiSectionView {
	key := xsetSectionKey(sec)
	svies := a.xpiViews.sectionMap()
	itemID := int64(0)
	if a.detail != nil {
		itemID = a.detail.ID
	}
	if sv := svies[key]; sv != nil {
		a.xsetPushItem(sv, itemID)
		return sv
	}
	sv := &xpiSectionView{loading: true, want: itemID, sent: itemID}
	sv.host = newPluginViewHost(a, func() { a.onUI(func() { a.xsetRepaint() }) })
	svies[key] = sv
	pid, paneID := sec.PluginID, sec.PaneID
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), xsetTimeout)
		defer cancel()
		v, err := a.xsetOpenSection(ctx, pid, paneID, itemID)
		a.onUI(func() {
			if a.xpiViews.svies[key] != sv {
				a.xsetCloseView(v)
				return
			}
			sv.loading = false
			if err != nil {
				sv.err = err
				return
			}
			sv.host.Attach(v)
			sv.mu.Lock()
			sv.view = v
			sv.opened = true
			sv.mu.Unlock()
			a.xsetKick(sv)
		})
	})
	return sv
}

func (a *App) xsetCloseSection(sv *xpiSectionView) {
	if sv == nil || sv.closed {
		return
	}
	sv.closed = true
	sv.mu.Lock()
	sv.view = nil
	sv.opened = false
	sv.mu.Unlock()
	if sv.host != nil {
		sv.host.Close()
	}
}

func (a *App) closePluginViews() {
	state := &a.xpiViews
	for key, sv := range state.svies {
		a.xsetCloseSection(sv)
		delete(state.svies, key)
	}
	for id, pv := range state.pviews {
		a.xsetClosePane(pv)
		delete(state.pviews, id)
	}
	for id, w := range state.wins {
		delete(state.wins, id)
		if w != nil {
			w.Close()
		}
	}
}
