package app

import (
	"context"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/icons"
	"gotero/internal/nreader"
	"gotero/internal/reader"
)

type readerTab struct {
	att        int64
	key        string
	title      string
	author     string
	group      string
	kind       tabKind
	pinned     bool
	lib        *libTabState
	adv        *advTabSnapshot
	item       int64
	page       int
	find       string
	r          *nativeReader
	flow       *flowReader
	bi         *biDoc
	used       int64
	openedOnce bool
}

func (t *readerTab) loaded() bool { return t.r != nil || t.flow != nil }

func (t *readerTab) closeReader() {
	if t.bi != nil {
		t.bi.close()
		t.bi = nil
	}
	if t.r != nil {
		wp3bDropExtra(t.r)
		t.r.close()
		t.r = nil
	}
	if t.flow != nil {
		t.flow.close()
		t.flow = nil
	}
}

type tabDrag struct {
	tab  *readerTab
	from *App
}

type closedTab struct {
	att        int64
	key        string
	kind       tabKind
	pinned     bool
	lib        *libTabState
	item       int64
	noHome     bool
	page       int
	title      string
	author     string
	group      string
	groupName  string
	groupColor string
	index      int
}

type closedBatch struct {
	tabs   []closedTab
	cur    int64
	curKey string
	seq    int64
}

type readerTabs struct {
	list            []*readerTab
	groups          []*tabGroup
	closed          []closedBatch
	recent          []closedTab
	homePinned      bool
	homePinInit     bool
	noHome          bool
	homePending     bool
	homeState       libTabState
	liveLib         *readerTab
	groupEditing    string
	groupDraft      string
	midPressed      *readerTab
	mgr             tabManagerState
	cur             *readerTab
	seq             int64
	load            func(*readerTab) (*nativeReader, error)
	loadFlow        func(*readerTab) (*flowReader, error)
	releaseMemLimit func()
	uri             string
	pool            *nreader.Pool
	lastViewW       float32
	lastViewH       float32
	lastRatio       float32
	libID           int
	libType         string
	freeMu          sync.Mutex
	freeTimer       *time.Timer
	popouts         map[int64]*popoutWindow
	newPopoutWin    func(mygo.WindowOptions) popoutWin

	sigOnce       sync.Once
	revSig        *ui.Signal[int]
	groupDraftSig *ui.Signal[string]
	stripScroll   *ui.ScrollState
	stripSlotW    *ui.Signal[float32]
}

func (ts *readerTabs) initSigs() {
	ts.sigOnce.Do(func() {
		ts.revSig = ui.NewSignal(0)
		ts.groupDraftSig = ui.NewSignal(ts.groupDraft)
		ts.stripScroll = ui.NewScrollState()
		ts.stripSlotW = ui.NewSignal[float32](0)
	})
}

func (ts *readerTabs) bump() {
	if ts.revSig != nil {
		bumpRev(ts.revSig)
	}
}

func (a *App) bumpTabs() {
	a.tabs().bump()
	if a.tabs().mgr.revSig != nil {
		bumpRev(a.tabs().mgr.revSig)
	}
}

func (a *App) sharedReaderPool(poolMB int) *nreader.Pool {
	ts := a.hostApp().tabs()
	if ts.pool == nil {
		if poolMB <= 0 {
			poolMB = 32
		}
		ts.pool = nreader.NewPool(2, int64(poolMB)<<20)
	}
	return ts.pool
}

func (a *App) readerDefaultLibrary() (int, string) {
	ts := a.tabs()
	if ts.libID != 0 {
		return ts.libID, ts.libType
	}
	libID := 1
	libType := connector.LibraryTypeUser
	if libs, err := a.st.Libraries(context.Background()); err == nil && len(libs) > 0 {
		libID = libs[0].ID
		libType = string(libs[0].Type)
	}
	ts.libID = libID
	ts.libType = libType
	return libID, libType
}

func (a *App) scheduleFreeOSMemory() {
	ts := a.tabs()
	ts.freeMu.Lock()
	if ts.freeTimer != nil {
		ts.freeTimer.Reset(250 * time.Millisecond)
		ts.freeMu.Unlock()
		return
	}
	ts.freeTimer = time.AfterFunc(250*time.Millisecond, func() {
		ts.freeMu.Lock()
		ts.freeTimer = nil
		pool := ts.pool
		ts.freeMu.Unlock()
		if pool != nil {
			pool.Trim()
		}
		debug.FreeOSMemory()
	})
	ts.freeMu.Unlock()
}

func (a *App) cancelFreeOSMemory() {
	ts := a.tabs()
	ts.freeMu.Lock()
	if ts.freeTimer != nil {
		ts.freeTimer.Stop()
		ts.freeTimer = nil
	}
	ts.freeMu.Unlock()
}

func (a *App) tabs() *readerTabs { return &a.readerTabsState }

func (a *App) activeReader() *nativeReader {
	if t := a.tabs().cur; t != nil && t.kind == tabReader {
		return t.r
	}
	return nil
}

func (a *App) activeFlow() *flowReader {
	if t := a.tabs().cur; t != nil && t.kind == tabReader {
		return t.flow
	}
	return nil
}

func (a *App) tabIndex(tab *readerTab) int {
	for i, t := range a.tabs().list {
		if t == tab {
			return i
		}
	}
	return -1
}

type rootBodyMode struct {
	migrating bool
	kind      string
	key       string
}

func (a *App) currentRootMode() rootBodyMode {
	if a.st == nil {
		return rootBodyMode{migrating: true}
	}
	tab := a.tabs().cur
	if tab == nil || tab.kind == tabLibrary {
		return rootBodyMode{kind: "lib"}
	}
	if tab.kind != tabReader {
		if tabBodies[tab.kind] != nil {
			return rootBodyMode{kind: string(tab.kind), key: tab.key}
		}
		return rootBodyMode{kind: "lib"}
	}
	if !tab.loaded() {
		return rootBodyMode{kind: "placeholder", key: tab.key}
	}
	if tab.flow != nil {
		return rootBodyMode{kind: "flow", key: tab.key}
	}
	if tab.r != nil {
		return rootBodyMode{kind: "pdf", key: tab.key}
	}
	if tab.bi != nil && tab.bi.mode != biModePDF {
		return rootBodyMode{kind: "bi", key: tab.key}
	}
	return rootBodyMode{kind: "lib"}
}

func (a *App) readerDialogs() {
	a.createBibDialog()
	a.rtfScanDialog()
	a.updateToast()
}

func (a *App) readerView(tab *readerTab) {
	if tab == nil {
		return
	}
	if tab.kind != tabReader && tab.kind != tabLibrary {
		if fn := tabBodies[tab.kind]; fn != nil {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				a.tabChrome(func() {
					ui.Column().Key(tab.key).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
						fn(a, tab)
					})
				})
				a.readerDialogs()
			})
		}
		return
	}
	if tab.flow != nil {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).ObserveInput(a.heatTouch).Children(func() {
			a.tabChrome(func() {
				ui.Column().Key(tab.key).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
					tab.flow.view()
				})
				a.styleInstallDialog()
				a.heatTabTick(tab)
			})
			a.readerDialogs()
		})
		return
	}
	if tab.bi != nil && tab.r == nil {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).ObserveInput(a.heatTouch).Children(func() {
			a.tabChrome(func() {
				ui.Column().Key(tab.key+"#bi").Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0)).Children(func() {
					tab.bi.view()
				})
				a.styleInstallDialog()
			})
			a.readerDialogs()
		})
		return
	}
	if tab.r != nil {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).ObserveInput(a.heatTouch).Children(func() {
			a.tabChrome(func() {
				a.pdfTabContent(tab, true)
				a.styleInstallDialog()
			})
			a.readerDialogs()
		})
	}
}

func (a *App) rootView() {
	ts := a.tabs()
	ts.initSigs()
	c := ui.Current()
	a.useTheme()
	a.langScope(func() {
		a.tabShortcuts()
		ui.DynamicOn(func() rootBodyMode {
			ts.revSig.Get()
			a.sig().prefsRev.Get()
			a.biRev().Get()
			return a.currentRootMode()
		}, func(mode rootBodyMode) {
			if mode.migrating {
				ui.Column().Style(
					s.Width(s.Fill), s.Height(s.Fill),
					s.Align(s.Center), s.Justify(s.Center),
				).Children(func() {
					ui.Text(tr("正在迁移…")).Style(s.TextColor(s.Palette.TextMuted))
				})
				return
			}
			tab := ts.cur
			if mode.kind == "placeholder" && tab != nil && tab.kind == tabReader && !tab.loaded() {
				a.tabPainted = true
				c.Post(func() {
					if ts.cur == tab && !tab.loaded() {
						a.selectTab(tab)
					}
				})
				ui.Column().Style(
					s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background),
				).Children(func() {
					a.tabChrome(func() {
						ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
					})
				})
				return
			}
			if mode.kind == "lib" || tab == nil || tab.kind == tabLibrary {
				a.rootLibraryView()
				return
			}
			if tab.kind == tabReader && !tab.loaded() {
				a.rootLibraryView()
				return
			}
			a.readerView(tab)
		})
	})
}

func (a *App) pdfTabContent(tab *readerTab, trackHeat bool) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Background(s.Palette.Background)).Children(func() {
		ui.DynamicOn(func() bool {
			a.biRev().Get()
			return tab.bi != nil && tab.bi.mode != biModePDF
		}, func(biActive bool) {
			if biActive && tab.bi != nil {
				tab.bi.toolbarView()
				return
			}
			tab.r.toolbarOnlyView()
		})
		ui.Divider()
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
			ui.DynamicOn(func() bool {
				a.biRev().Get()
				return tab.bi != nil && tab.bi.mode != biModePDF
			}, func(biActive bool) {
				if biActive && tab.bi != nil {
					ui.Column().Key(tab.key+"#bi").Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), biReflowZoomTransition).Children(func() {
						tab.bi.bodyView()
					})
					return
				}
				tab.r.setSuspended(false)
				tab.r.shortcuts()
				ui.Column().Key(tab.key).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), biPDFZoomTransition).Children(func() {
					tab.r.bodyOnlyView()
				})
				if trackHeat {
					a.heatTabTick(tab)
				}
			})
		})
	})
}

func (a *App) rootLibraryView() {
	if !a.painted {
		a.painted = true
		tracef("first frame")
	}
	ui.Shortcut(ui.Cmd, ui.KeyK, a.openCommands)
	ui.Shortcut(ui.Cmd, ui.KeyF, a.focusSearch)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyF, func() { a.openAdvanced("") })
	ui.Shortcut(ui.Cmd|ui.Alt, ui.KeyF, a.togglePanel)
	ui.Shortcut(ui.Cmd, ui.KeyO, a.openSelected)
	a.bindKeyShortcuts()
	a.xpiFrame()
	a.tabChrome(a.mainBody)
	a.searchModals()
	a.trEditDialog()
	a.updateToast()
}

func (a *App) tabShortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.triggerSettings)
	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.openMainWindow(newWindowOptions{}) })
	ui.Shortcut(ui.Cmd, ui.KeyT, func() {
		st := libTabState{Nav: "lib"}
		if a.libraryViewActive() {
			cur := a.captureLibrary()
			st.Nav, st.Tag = cur.Nav, cur.Tag
		}
		a.openLibraryTab(st)
	})
	ui.Shortcut(ui.Cmd, ui.KeyW, a.closeActiveTab)
	ui.Shortcut(ui.Cmd, ui.KeyP, a.printReader)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyT, a.reopenLastClosed)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyM, a.openTabManager)
	for i := 1; i <= 9; i++ {
		n := i
		ui.Shortcut(ui.Cmd, ui.Key1+ui.Key(i-1), func() {
			order := a.tabOrder()
			if len(order) <= 1 && (len(order) == 0 || order[0] == nil) {
				return
			}
			switch {
			case n == 9:
				a.selectTab(order[len(order)-1])
			case n-1 < len(order):
				a.selectTab(order[n-1])
			}
		})
	}
	ui.Shortcut(ui.Ctrl, ui.KeyTab, func() {
		if len(a.tabOrder()) > 1 {
			a.cycleTab(1)
		}
	})
	ui.Shortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() {
		if len(a.tabOrder()) > 1 {
			a.cycleTab(-1)
		}
	})
}

func (a *App) cycleTab(dir int) {
	ts := a.tabs()
	all := a.tabOrder()
	if len(all) == 0 {
		return
	}
	i := 0
	for j, t := range all {
		if t == ts.cur {
			i = j
		}
	}
	a.selectTab(all[(i+dir+len(all))%len(all)])
}

func (a *App) tabStrip() {
	ts := a.tabs()
	ts.initSigs()
	c := ui.Current()
	bar := c.TitleBar()
	ui.Row().Label(tr("标签栏")).DragWindow().Style(
		s.Gap(spaceTight), s.Align(s.Center),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		s.Dynamic(func() s.Attr {
			b := bar.Get()
			return s.Of(s.Height(max(b.Height, 36)), s.Padding(0, b.Right+spaceGroup, 0, b.Left+spaceGroup))
		}),
	).Children(func() {
		a.tabButton(nil)
		tabsMemo := ui.NewMemoFunc(func() []*readerTab {
			ts.revSig.Get()
			return append([]*readerTab(nil), ts.list...)
		}, nil)
		ui.For(tabsMemo, func(tab *readerTab) string { return tab.key }, func(tab *readerTab) {
			a.tabButton(tab)
		})
		ui.Spacer()
	})
}

type tabProgressKey struct {
	ok      bool
	pct     int
	accent  s.Color
	success s.Color
}

func (a *App) tabButton(tab *readerTab) {
	ts := a.tabs()
	c := ui.Current()
	icon, title := "library-big", tr(libName)
	if tab != nil {
		icon, title = "file-text", tab.title
	}
	isCur := ui.NewMemo(func() bool {
		ts.revSig.Get()
		return ts.cur == tab
	})
	titleMemo := ui.NewMemo(func() string {
		ts.revSig.Get()
		if tab != nil {
			return tab.title
		}
		return title
	})
	dragOver := ui.NewSignal(false)
	closed := false
	midDown := false
	hovered := false

	el := ui.Row().Focusable().Label(title).Tooltip(title)
	if tab != nil {
		el.Key(tab.key).Drag(tabDrag{tab: tab})
	}
	el.OnDragOver(func(_ tabDrag, over bool) { dragOver.Set(over) })
	el.OnDrop(func(d tabDrag, _ ui.Point) {
		dragOver.Set(false)
		idx := 0
		if tab != nil {
			idx = max(0, a.tabIndex(tab))
		}
		a.moveTab(d.tab, idx)
	})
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
				if wasDown && inside {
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
	el.PopoverMenu(func(m *ui.Menu) {
		idx := -1
		if tab != nil {
			idx = a.tabIndex(tab)
		}
		a.tabMenu(m, tab, idx)
	})

	padAttr := s.Padding(0, spacePair, 0, spacePair)
	var sizeAttr s.Attr
	if tab != nil {
		padAttr = s.Padding(0, spaceTight, 0, spacePair)
		sizeAttr = s.Of(s.Width(210), s.Shrink(1))
	}
	el.Style(
		s.Height(28), padAttr, sizeAttr, s.Gap(spaceGroup), s.Radius(6), s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			if dragOver.Get() {
				return s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
			}
			if isCur.Get() {
				return s.Of(s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			}
			return s.Hover(s.Background(s.Palette.SurfaceHover))
		}),
	)
	el.Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Text(titleMemo.Get).Style(s.FontSize(12), s.SingleLine(true), s.Grow(1), s.Shrink(1))
		if tab != nil {
			wp3bFlatIcon("x", tr("关闭标签页")).OnClick(func() {
				closed = true
				a.closeTab(tab)
			})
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

func (a *App) openTab(att int64) {
	a.openTabFind(att, "")
}

func (a *App) markTabOpened(tab *readerTab) {
	if tab == nil || tab.openedOnce {
		return
	}
	tab.openedOnce = true
	a.startPDFAnnotationImport(tab.att)
	a.pluginReaderChanged(tab.att, "open")
}

func (a *App) openTabs(atts []int64) {
	if len(atts) == 0 {
		return
	}
	if target := a.liveTargetApp(); target != nil && target != a {
		target.openTabs(atts)
		target.focusMainWindow()
		return
	}
	if len(atts) == 1 {
		a.openTab(atts[0])
		return
	}
	ts := a.tabs()
	existing := make(map[int64]*readerTab, len(ts.list))
	for _, t := range ts.list {
		if t != nil && t.kind == tabReader && t.att != 0 {
			existing[t.att] = t
		}
	}
	needIDs := make([]int64, 0, len(atts))
	seen := make(map[int64]bool, len(atts))
	for _, att := range atts {
		if att == 0 || seen[att] {
			continue
		}
		seen[att] = true
		if existing[att] == nil {
			if owner, _ := a.findAttachmentTab(att); owner == nil {
				needIDs = append(needIDs, att)
			}
		}
	}
	metas := a.tabMetaByIDs(needIDs)
	checkDisk := ts.load == nil && ts.loadFlow == nil

	var addedTabs []*readerTab
	var last *readerTab
	var remoteOwner *App
	var remoteTab *readerTab
	for _, att := range atts {
		if owner, existingTab := a.findAttachmentTab(att); owner != nil && owner != a {
			remoteOwner = owner
			remoteTab = existingTab
			continue
		}
		if t := existing[att]; t != nil {
			last = t
			continue
		}
		m, ok := metas[att]
		if !ok || m.key == "" {
			continue
		}
		if checkDisk && !a.tabMetaUsable(m) {
			continue
		}
		tab := &readerTab{
			att:    att,
			key:    m.key,
			title:  a.formatTabMetaTitle(m),
			author: m.author,
		}
		a.insertNewTab(tab)
		existing[att] = tab
		addedTabs = append(addedTabs, tab)
		last = tab
	}
	if last == nil {
		if remoteOwner != nil && remoteTab != nil {
			remoteOwner.selectTab(remoteTab)
			remoteOwner.focusMainWindow()
		}
		return
	}
	if !last.loaded() {
		if err := a.loadTab(last); err != nil {

			if idx := a.tabIndex(last); idx >= 0 && len(addedTabs) > 0 && addedTabs[len(addedTabs)-1] == last {
				ts.list = append(ts.list[:idx:idx], ts.list[idx+1:]...)
				addedTabs = addedTabs[:len(addedTabs)-1]
			}
			a.setStatus(tr("阅读器打不开：") + err.Error())
			if len(addedTabs) > 0 {
				a.selectTab(addedTabs[len(addedTabs)-1])
			} else {
				a.bumpTabs()
			}
			return
		}
		a.markTabOpened(last)
	}
	a.selectTab(last)
	if len(addedTabs) > 1 {
		a.setStatus(trf("已打开 %d 个标签页", len(addedTabs)))
	} else {
		a.setStatus("已打开 " + last.title)
	}
}

func (a *App) openTabFind(att int64, find string) {
	if target := a.liveTargetApp(); target != nil && target != a {
		target.openTabFind(att, find)
		target.focusMainWindow()
		return
	}
	if owner, existing := a.findAttachmentTab(att); owner != nil && existing != nil {
		owner.selectTab(existing)
		owner.findInTab(existing, find)
		owner.focusMainWindow()
		return
	}
	ts := a.tabs()
	metas := a.tabMetaByIDs([]int64{att})
	m, ok := metas[att]
	var key, title, author string
	if ok && m.key != "" {
		key = m.key
		title = a.formatTabMetaTitle(m)
		author = m.author
	} else {
		var err error
		key, err = a.st.ItemKey(att)
		if err != nil {
			a.setStatus(err.Error())
			return
		}
		title = a.tabTitle(att, key)
		author = a.tabAuthor(att)
	}
	tab := &readerTab{att: att, key: key, title: title, author: author, find: find}
	if err := a.loadTab(tab); err != nil {
		a.setStatus(tr("阅读器打不开：") + err.Error())
		return
	}
	a.markTabOpened(tab)
	if cur := ts.cur; cur != nil && cur.kind == tabReader && !cur.pinned && a.st.Pref(prefOpenInTab, "true") == "false" {
		if i := a.tabIndex(cur); i >= 0 {
			ts.list[i] = tab
		} else {
			a.insertNewTab(tab)
		}
		if cur.r != nil {
			wp3bDropExtra(cur.r)
			cur.r.close()
			cur.r = nil
		}
		if cur.att != att {
			a.pluginReaderChanged(cur.att, "close")
		}
		a.selectTab(tab)
		a.setStatus("已打开 " + tab.title)
		return
	}
	a.insertNewTab(tab)
	a.selectTab(tab)
	a.setStatus("已打开 " + tab.title)
}

func (a *App) findInTab(tab *readerTab, find string) {
	if tab == nil || strings.TrimSpace(find) == "" {
		return
	}
	if !tab.loaded() {
		tab.find = find
		return
	}
	if tab.flow != nil {
		tab.flow.startFind(find)
		return
	}
	if tab.r != nil {
		tab.r.startFind(find)
	}
}

func (a *App) tabTitle(att int64, key string) string {
	path, _, _ := a.st.AttachmentPath(att)
	name := attachmentBaseName(path)
	if name == "." {
		name = ""
	}
	return a.tabReaderTitle(name, key)
}

func (a *App) loadTab(tab *readerTab) error {
	ts := a.tabs()
	if a.tabIsFlow(tab) {
		if ts.loadFlow != nil {
			f, err := ts.loadFlow(tab)
			if err != nil {
				return err
			}
			tab.flow = f
		} else {
			f, err := a.loadFlowTab(tab)
			if err != nil {
				return err
			}
			tab.flow = f
			if title := f.displayTitle(); title != "" {
				tab.title = title
				if a.win != nil && a.tabs().cur == tab {
					a.win.SetTitle(title)
				}
			}
		}
		if ts.releaseMemLimit == nil {
			ts.releaseMemLimit = acquireReaderMemLimit(readerMemLimit(a.st.PrefInt("reader.memLimitMB", 96)))
		}
		return nil
	}
	load := ts.load
	if load == nil {
		load = a.loadTabReader
	}
	r, err := load(tab)
	if err != nil {
		return err
	}
	if r != nil {
		r.setEmbedded(true)
		r.onResult = func() {
			a.onUI(func() {
				r.wp3bBump()
			})
		}
		if ts.lastViewW > 0 && ts.lastViewH > 0 && ts.lastRatio > 0 {
			r.prewarmInitialPage(ts.lastViewW, ts.lastViewH, ts.lastRatio)
		}
	}
	tab.r = r
	if ts.releaseMemLimit == nil {
		ts.releaseMemLimit = acquireReaderMemLimit(readerMemLimit(a.st.PrefInt("reader.memLimitMB", 96)))
	}
	a.biRestore(tab)
	return nil
}

func (a *App) invalidate() {
	a.syncUI(func() {
		a.bumpTabs()
		if r := a.activeReader(); r != nil {
			r.wp3bBump()
		}
	})
}

func (a *App) loadTabReader(tab *readerTab) (*nativeReader, error) {
	doc, dispose, err := a.openNativeDocument(tab.key)
	if err != nil {
		return nil, err
	}
	libID, libType := a.readerDefaultLibrary()
	poolMB := a.st.PrefInt("reader.poolMB", 32)
	var r *nativeReader
	opts := nativeOptions{
		Key:         tab.key,
		Author:      a.readerAuthor(),
		Store:       a.st,
		LibraryID:   libID,
		LibraryType: libType,
		Notes:       a.st,
		NoteDB:      a.st,
		NoteHub:     a.noteHub(),
		OnNoteSaved: a.noteSaved,
		OnShowItem:  a.showItemInLibrary,
		App:         a,
		LibraryURI:  a.libraryURI(libType, libID),
		ThemePref:   a.st.Pref,
		ThemeSet:    a.st.SetPref,
		Pref:        a.st.Pref,
		PrefSet:     a.st.SetPref,
		EditColors:  a.openAnnotColorSettings,
		Translate:   a.trTranslateForDoc(tab.key),
		Pool:        a.sharedReaderPool(poolMB),
		Wake: func() {
			a.onUI(func() {
				if r != nil {
					r.wp3bBump()
				}
			})
		},
	}
	setOptionalReaderOptions(&opts, tab, a, poolMB)
	r = newNativeReader(doc, opts)
	if r != nil {
		r.dispose = dispose
	}
	return r, nil
}

func setOptionalReaderOptions(opts *nativeOptions, tab *readerTab, a *App, poolMB int) {
	setOptField(opts, "SkipFreeOS", true)
	setOptField(opts, "Title", tab.title)
	setOptField(opts, "Find", tab.find)
	setOptField(opts, "ViewState", viewStateStore(a.st))
	setOptField(opts, "Engine", "native")
	setOptField(opts, "SharedLimit", true)
	setOptField(opts, "Scale", a.st.Pref(prefReaderScale, scalePageFit))
	setOptField(opts, "DefaultZoom", a.readerDefaultZoom())
	setOptField(opts, "HideSidebar", !a.readerSidebarOpen())
	setOptField(opts, "Attachments", a.readerAttachments(tab.key))
	setOptField(opts, "OnSwitchAttachment", a.switchTabAttachment)
	setOptField(opts, "CustomThemes", func() []reader.CustomTheme {
		list, _ := a.st.ReaderCustomThemes()
		return list
	})
	setOptField(opts, "SetCustomThemes", a.st.SaveReaderCustomThemes)
	setOptField(opts, "ToolbarExtra", func() { a.biSegment(tab) })
	setOptBudget(opts, a.st, poolMB)
}

var zoteroUserURI = regexp.MustCompile(`http://zotero\.org/users/(\d+)/`)

func (a *App) libraryURI(libType string, libID int) string {
	ts := a.tabs()
	if libType == string(connector.LibraryTypeGroup) {
		return "http://zotero.org/groups/" + strconv.Itoa(libID)
	}
	if ts.uri != "" {
		return ts.uri
	}
	if id := a.st.Pref("sync.userID", ""); id != "" {
		ts.uri = "http://zotero.org/users/" + id
		return ts.uri
	}
	for _, q := range []string{
		`SELECT object AS v FROM relations WHERE object LIKE 'http://zotero.org/users/%' LIMIT 1`,
		`SELECT html AS v FROM notes WHERE html LIKE '%zotero.org%2Fusers%2F%' OR html LIKE '%zotero.org/users/%' LIMIT 1`,
	} {
		rows, err := a.st.Query(q)
		if err != nil {
			continue
		}
		for rows.Next() {
			v := rows.Str("v")
			if dec, ok := uriDecode(v); ok {
				v = dec
			}
			if m := zoteroUserURI.FindStringSubmatch(v); m != nil {
				ts.uri = "http://zotero.org/users/" + m[1]
				return ts.uri
			}
		}
	}
	local := a.st.Pref("reader.localUserKey", "")
	if local == "" {
		local = reader.GenerateKey()
		_ = a.st.SetPref("reader.localUserKey", local)
	}
	ts.uri = "http://zotero.org/users/local/" + local
	return ts.uri
}

func (a *App) selectTab(tab *readerTab) {
	ts := a.tabs()
	if tab != nil && a.tabIndex(tab) < 0 {
		return
	}
	prev := ts.cur
	rebuildingHome := tab == nil && ts.noHome
	if rebuildingHome {
		ts.noHome = false
	}
	if prev != tab || rebuildingHome {
		if prev == nil && !rebuildingHome && a.colOn != nil && ts.liveLib == nil {
			a.flushNote()
			ts.homeState = a.captureLiveLibrary()
		} else if prev != nil && prev.kind == tabLibrary && a.colOn != nil {
			a.flushNote()
			snap := a.captureLiveLibrary()
			if prev.lib == nil {
				prev.lib = &snap
			} else {
				*prev.lib = snap
			}
			prev.title = a.libStateTitle(snap)
		} else if prev != nil && prev.kind == tabReader {
			a.heatLeave()
			if prev.r != nil {
				prev.r.suspend()
				a.scheduleFreeOSMemory()
			}
			if prev.flow != nil {
				prev.flow.saveState()
			}
		} else if prev != nil && prev.kind == tabAdvanced {
			prev.adv = a.captureAdvTab()
		}
	}
	ts.cur = tab
	if tab == nil {
		if ts.liveLib != nil || rebuildingHome || ts.homePending {
			target := cloneLibTabState(ts.homeState)
			if a.libDirty {
				a.libDirty = false
				a.refreshLibraryCollectionsAndCounts()
			}
			ts.liveLib = nil
			ts.homePending = false
			if !isDefaultLibTabState(target) {
				a.applyLibrary(target)
			} else {
				a.applyLibrary(libTabState{Nav: "lib"})
			}
		} else if a.libDirty {
			a.libDirty = false
			keep := a.sig().selID.Peek()
			if keep == 0 {
				keep = ts.homeState.Selected
			}
			a.refreshLibraryLocal(keep)
		}
	} else {
		ts.seq++
		tab.used = ts.seq
		switch tab.kind {
		case tabLibrary:
			if ts.liveLib != tab {
				st := libTabState{Nav: "lib"}
				if tab.lib != nil {
					st = cloneLibTabState(*tab.lib)
				}
				if a.libDirty {
					a.libDirty = false
					a.refreshLibraryCollectionsAndCounts()
				}
				ts.liveLib = tab
				a.applyLibrary(st)
			} else if a.libDirty {
				a.libDirty = false
				keep := a.sig().selID.Peek()
				if keep == 0 && tab.lib != nil {
					keep = tab.lib.Selected
				}
				a.refreshLibraryLocal(keep)
			}
			tab.title = a.libraryTabTitle(tab)
		case tabReader:
			if !tab.loaded() {
				if err := a.loadTab(tab); err != nil {
					ts.cur = nil
					a.setStatus(tr("阅读器打不开：") + err.Error())
					a.bumpTabs()
					return
				}
				a.markTabOpened(tab)
			}
			if tab.r != nil {
				tab.r.setFocusCanvas(true)
				if tab.page > 0 {
					tab.r.openPage = clampInt(tab.page, 0, max(0, tab.r.pages-1))
					tab.page = 0
				}
			} else {
				tab.page = 0
			}
		case tabAdvanced:
			a.mergeExtraAdvTabs(tab)
			if tab.adv != nil {
				if !advTabSnapshotsEqual(a.captureAdvTab(), tab.adv) || (!a.srch.adv.ran && len(tab.adv.Conds) > 0) {
					a.applyAdvTabSnapshot(tab.adv)
				}
			} else {
				tab.adv = a.captureAdvTab()
			}
			tab.title = tr("高级搜索")
		}
	}
	a.syncFileMenu()
	a.unloadIdle()
	a.saveTabSession()
	title := "gotero"
	if tab != nil {
		if tab.kind == tabLibrary {
			title = a.libraryTabTitle(tab)
		} else if tab.title != "" {
			title = tab.title
		}
	}
	a.setMainWindowTitle(title)
	a.bumpTabs()
}

func (a *App) unloadIdle() {
	ts := a.tabs()
	keep := max(1, a.st.PrefInt("reader.loadedTabs", 2))
	var loaded []*readerTab
	for _, t := range ts.list {
		if t.r != nil && t != ts.cur {
			if t.r.aiKeepLoaded() {
				continue
			}
			loaded = append(loaded, t)
		}
	}
	if ts.cur != nil {
		keep--
	}
	sort.Slice(loaded, func(i, j int) bool { return loaded[i].used > loaded[j].used })
	for i, t := range loaded {
		if i >= keep {
			t.closeReader()
		}
	}
	a.releaseLimit()
}

func (a *App) forceReleaseMemLimit() {
	ts := a.tabs()
	if ts.pool != nil {
		ts.pool.Trim()
	}
	if ts.releaseMemLimit != nil {
		ts.releaseMemLimit()
		ts.releaseMemLimit = nil
	}
}

func (a *App) releaseLimit() {
	ts := a.tabs()
	for _, t := range ts.list {
		if t != nil && t.loaded() {
			return
		}
	}
	a.forceReleaseMemLimit()
}

func (a *App) closeTab(tab *readerTab) {
	if tab == nil {
		a.closeHomeLibraryTab()
		return
	}
	ts := a.tabs()
	i := a.tabIndex(tab)
	if i < 0 {
		return
	}
	isLastInWindow := ts.noHome && len(ts.list) == 1
	wc := a.windows()
	wc.mu.Lock()
	multiWin := len(wc.apps) > 1
	wc.mu.Unlock()
	if isLastInWindow && multiWin {
		ws := a.buildWindowSession()
		seq := a.nextCloseSeq()
		wc.mu.Lock()
		wc.closed = append(wc.closed, closedWindow{seq: seq, session: ws})
		if len(wc.closed) > maxClosedBatches {
			wc.closed = wc.closed[len(wc.closed)-maxClosedBatches:]
		}
		wc.mu.Unlock()
		a.skipClosedRecord = true
	}
	if tab.kind == tabLibrary && ts.cur == tab && a.colOn != nil {
		a.flushNote()
		snap := a.captureLiveLibrary()
		if tab.lib == nil {
			tab.lib = &snap
		} else {
			*tab.lib = snap
		}
		tab.title = a.libStateTitle(snap)
	}
	if tab.openedOnce {
		a.pluginReaderChanged(tab.att, "close")
	}
	entry := a.closedEntry(tab)
	entry.kind = tab.kind
	entry.pinned = tab.pinned
	entry.item = tab.item
	if tab.lib != nil {
		cp := cloneLibTabState(*tab.lib)
		entry.lib = &cp
	}
	if ts.cur == tab {
		a.heatLeave()
	}
	if !(isLastInWindow && multiWin) {
		a.pushClosedBatch(closedBatch{tabs: []closedTab{entry}, cur: a.currentTabAtt(), curKey: a.currentTabKey(), seq: a.nextCloseSeq()})
		a.pushRecentClosed([]closedTab{entry})
	}
	tab.closeReader()
	if ts.liveLib == tab {
		ts.liveLib = nil
	}
	a.clearPopoutRefForAtt(tab.att)
	ts.list = append(ts.list[:i:i], ts.list[i+1:]...)
	if ts.noHome && len(ts.list) == 0 {
		ts.cur = nil
		a.releaseLimit()
		a.closeWindowSelf()
		return
	}
	if ts.cur == tab {
		ts.cur = nil
		a.selectTab(a.nextMRUTab(ts))
	}
	a.releaseLimit()
	a.saveTabSession()
	a.scheduleFreeOSMemory()
	a.bumpTabs()
}

func (a *App) closeActiveTab() {
	a.requestCloseTab(a.tabs().cur, true)
}

func (a *App) menuCloseTab(w *mygo.Window) {
	if w != nil && w != a.win {
		w.Close()
		return
	}
	a.closeActiveTab()
}

func (a *App) moveTab(tab *readerTab, to int) {
	ts := a.tabs()
	from := a.tabIndex(tab)
	if from < 0 || from == to {
		return
	}
	list := append(ts.list[:from:from], ts.list[from+1:]...)
	pCount := 0
	for _, t := range list {
		if t != nil && t.pinned {
			pCount++
		}
	}
	if tab.pinned {
		to = clampInt(to, 0, pCount)
	} else {
		to = clampInt(to, pCount, len(list))
	}
	list = append(list[:to], append([]*readerTab{tab}, list[to:]...)...)
	ts.list = list
	a.normalizeTabGroups()
	a.sortPinnedTabsFirst()
	a.saveTabSession()
	a.bumpTabs()
}

func (a *App) closeAllTabsSelf() {
	ts := a.tabs()
	a.cancelFreeOSMemory()
	a.heatLeave()
	for _, t := range ts.list {
		if t != nil {
			t.closeReader()
		}
	}
	ts.list = nil
	ts.cur = nil
	ts.liveLib = nil
	a.forceReleaseMemLimit()
	a.bumpTabs()
}

func (a *App) closeAllTabs() {
	if a == nil {
		return
	}
	a.closeAllPopouts()
	if a == a.hostApp() {
		a.eachWindow(func(w *App) {
			if w != nil && w != a {
				w.closeAllTabsSelf()
			}
		})
	}
	a.closeAllTabsSelf()
}

func (a *App) readerCmd(fn func(*nativeReader)) {
	if r := a.activeReader(); r != nil {
		fn(r)
		r.wp3bBump()
		a.invalidate()
	}
}

func (a *App) handToolOn() bool {
	r := a.activeReader()
	return r != nil && r.hand
}

func (a *App) syncHandMenuItem() {
	if a.menuBar == nil {
		return
	}
	if it := a.menuBar.ItemByID("view-menu-hand-tool"); it != nil {
		it.SetChecked(a.handToolOn())
	}
}

func (a *App) viewMenu() []*mygo.MenuItem {
	cmd := func(fn func(*nativeReader)) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { a.readerCmd(fn) }
	}
	handOn := a.handToolOn()
	items := []*mygo.MenuItem{
		{Label: tr("适应页面高度"), Click: cmd(func(r *nativeReader) { r.setScale(scalePageFit) })},
		{Label: tr("适应页面宽度"), Click: cmd(func(r *nativeReader) { r.setScale(scalePageWidth) })},
		{Label: tr("自动调整大小"), Click: cmd(func(r *nativeReader) { r.setScale(scaleAuto) })},
		mygo.Separator(),
		{Label: tr("放大"), Accelerator: "CmdOrCtrl+Plus", Click: cmd((*nativeReader).zoomIn)},
		{Label: tr("缩小"), Accelerator: "CmdOrCtrl+-", Click: cmd((*nativeReader).zoomOut)},
		{Label: tr("重置缩放"), Accelerator: "CmdOrCtrl+0", Click: cmd((*nativeReader).zoomReset)},
		mygo.Separator(),
		{ID: "view-menu-hand-tool", Label: tr("手形工具"), Type: mygo.MenuItemCheckbox, Checked: handOn,
			Click: func(it *mygo.MenuItem, _ *mygo.Window) {
				a.readerCmd(func(r *nativeReader) { r.setHand(it.IsChecked()) })
			}},
		{Label: tr("滚动"), Submenu: []*mygo.MenuItem{
			{Label: tr("竖向"), Type: mygo.MenuItemRadio, Click: cmd(func(r *nativeReader) { r.setScroll(nreader.ScrollVertical) })},
			{Label: tr("横向"), Type: mygo.MenuItemRadio, Click: cmd(func(r *nativeReader) { r.setScroll(nreader.ScrollHorizontal) })},
			{Label: tr("多页"), Type: mygo.MenuItemRadio, Click: cmd(func(r *nativeReader) { r.setScroll(nreader.ScrollWrapped) })},
		}},
		{Label: tr("拆分视图"), Submenu: []*mygo.MenuItem{
			{Label: tr("无"), Type: mygo.MenuItemRadio, Click: cmd(func(r *nativeReader) { r.setSplitType(splitNone) })},
			{Label: tr("竖向拆分"), Type: mygo.MenuItemRadio, Click: cmd(func(r *nativeReader) { r.setSplitType(splitVertical) })},
			{Label: tr("横向拆分"), Type: mygo.MenuItemRadio, Click: cmd(func(r *nativeReader) { r.setSplitType(splitHorizontal) })},
		}},
		mygo.Separator(),
		{Label: tr("展开/折叠侧边栏"), Click: func(*mygo.MenuItem, *mygo.Window) {
			if f := a.activeFlow(); f != nil {
				f.sideOpen = !f.sideOpen
				rememberOpen(f.opts.PrefSet, prefReaderSidebar, f.sideOpen)
				f.wake()
				a.invalidate()
				return
			}
			a.readerCmd((*nativeReader).toggleSidebar)
		}},
		{Label: tr("开/合内容窗格"), Click: cmd((*nativeReader).toggleNotes)},
		mygo.Separator(),
		{Label: tr("布局"), Submenu: a.layoutMenu()},
		{ID: "view-density", Label: tr("密度"), Submenu: a.densityMenu()},
		{ID: "view-font-size", Label: tr("字体大小"), Submenu: a.fontSizeMenu()},
		{ID: "view-note-font-size", Label: tr("笔记字体大小"), Submenu: a.noteFontSizeMenu()},
	}
	for _, it := range append(items[:11:11], items[13]) {
		if it.Type != mygo.MenuItemSeparator {
			it.Disabled = a.activeReader() == nil
			a.nativeOnlyMenu = append(a.nativeOnlyMenu, it)
		}
	}
	return append(items, a.libraryViewMenu()...)
}

func (r *nativeReader) suspend() {
	if r.closed {
		return
	}
	r.saveState()
	if r.sched != nil {
		r.sched.Want(nil)
		r.drain()
	}
	for k := range r.bmps {
		r.dropBitmap(k)
	}
	r.wants = nil
	r.thumbKeys = nil
	if r.cache != nil {
		r.cache.Clear()
	}
	r.freeRetired()
	if r.opts.Pool == nil && r.pool != nil {
		r.pool.Trim()
	}
	if p, ok := r.doc.(interface{ PurgeCache() }); ok {
		p.PurgeCache()
	}
	if r.tl != nil {
		r.tl.Forget()
	}
	r.hideHoverPreview()
	r.setSuspended(true)
}

func (r *nativeReader) drain() {
	if r.sched == nil {
		return
	}
	for {
		select {
		case res, ok := <-r.sched.Results():
			if !ok {
				return
			}
			if res.Img == nil {
				continue
			}
			if res.Cached {
				r.pool.Put(r.cache.Take(res.Req.Key()))
				continue
			}
			r.pool.Put(res.Img)
		default:
			return
		}
	}
}
