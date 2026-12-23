package app

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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

	rev *ui.Signal[int]
}

func (st *xpiViewsState) sig() *ui.Signal[int] {
	if st.rev == nil {
		st.rev = ui.NewSignal(0)
	}
	return st.rev
}

func (st *xpiViewsState) paneMap() map[string]*xpiPaneView {
	if st.pviews == nil {
		st.pviews = map[string]*xpiPaneView{}
	}
	return st.pviews
}

func (st *xpiViewsState) sectionMap() map[string]*xpiSectionView {
	if st.svies == nil {
		st.svies = map[string]*xpiSectionView{}
	}
	return st.svies
}

func (st *xpiViewsState) winMap() map[string]*mygo.Window {
	if st.wins == nil {
		st.wins = map[string]*mygo.Window{}
	}
	return st.wins
}

func (st *xpiViewsState) tabMap() map[string]int {
	if st.paneTab == nil {
		st.paneTab = map[string]int{}
	}
	return st.paneTab
}

func (st *xpiViewsState) expandMap() map[string]bool {
	if st.expanded == nil {
		st.expanded = map[string]bool{}
	}
	return st.expanded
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
	bumpRev(a.xpiViews.sig())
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

func (a *App) pluginSettingsButton(p xpi.PluginInfo) {
	rev := a.xpiViews.sig()
	ui.Show(func() bool {
		rev.Get()
		return len(a.xpiViews.panes[p.ID]) > 0
	}, func() {
		b := ui.Button(tr("插件设置…")).Disabled(p.State != xpiStateRunning).OnClick(func() {
			a.openPluginSettings(p)
		})
		if p.State != xpiStateRunning {
			b.Tooltip(tr("插件没在运行"))
		}
	})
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
		Content:   ui.View(func() { a.xpiSettingsView(id) }),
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

func (a *App) xpiSettingsView(pluginID string) {
	a.useTheme()
	a.langScope(func() {
		c := ui.Current()
		rev := a.xpiViews.sig()
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceEdge), s.Gap(spaceInset)).Children(func() {
				a.xsetPaneTabs(pluginID)
				ui.Dynamic(func() {
					rev.Get()
					pv := a.xsetPaneHost(pluginID)
					if pv != nil && pv.host != nil {
						if n := pv.host.Unsupported(); n > 0 {
							a.xsetUnsupportedBanner(c.Theme(), n)
						}
					}
					a.xsetPaneBodyContent(c.Theme(), pv)
				})
				ui.Spacer()
				ui.Text(tr("改了马上生效，不用保存")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

func (a *App) xsetPaneTabs(pluginID string) {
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
	tabSig := ui.NewSignal(tab)
	ui.Segmented(tabSig, labels...).Key("xpi-pane-tabs-" + pluginID).OnChange(func() {
		tabs[pluginID] = tabSig.Peek()
		if pv := a.xpiViews.pviews[pluginID]; pv != nil {
			a.xsetClosePane(pv)
			delete(a.xpiViews.pviews, pluginID)
		}
		a.xsetRepaint()
	})
}

func (a *App) xsetUnsupportedBanner(_ *ui.Theme, n int) {
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.Padding(spaceGroup, spacePair), s.Radius(6), s.Background(s.Palette.Surface)).Children(func() {
		ui.Icon(icons.Get("circle-alert")).Style(s.FontSize(14), s.TextColor(s.Palette.Warning))
		ui.Text(trf("这一页有 %d 处内容 Gotero 显示不了，其他设置都能正常改", n)).Style(s.FontSize(12), s.Grow(1))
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
				a.xsetRepaint()
				return
			}
			pv.host.Attach(v)
			a.xsetRepaint()
		})
	})
	return pv
}

func (a *App) xsetPaneBody(t *ui.Theme, pv *xpiPaneView) {
	rev := a.xpiViews.sig()
	pluginID := ""
	if pv != nil {
		pluginID = pv.pluginID
	}
	ui.Dynamic(func() {
		rev.Get()
		cur := pv
		if pluginID != "" {
			cur = a.xsetPaneHost(pluginID)
		}
		a.xsetPaneBodyContent(t, cur)
	})
}

func (a *App) xsetPaneBodyContent(t *ui.Theme, pv *xpiPaneView) {
	switch {
	case pv == nil:
		ui.Text(tr("这个插件的设置页是空的")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
	case pv.loading:
		ui.Text(tr("正在打开…")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
	case pv.err != nil:
		ui.Column().Style(s.Gap(spaceTight)).Children(func() {
			ui.Text(tr("这页打不开：")).Style(s.FontSize(12.5), s.TextColor(s.Palette.Danger))
			ui.Text(pv.err.Error()).Selectable().Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
		})
	case pv.host == nil || pv.host.Root() == nil:
		ui.Text(tr("这个插件的设置页是空的")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
	default:
		a.renderPluginView(t, pv.host)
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
	if d := a.sig().detail.Peek(); d != nil {
		itemID = d.ID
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
				a.xsetRepaint()
				return
			}
			sv.host.Attach(v)
			sv.mu.Lock()
			sv.view = v
			sv.opened = true
			sv.mu.Unlock()
			a.xsetKick(sv)
			a.xsetRepaint()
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
