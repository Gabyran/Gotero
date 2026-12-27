package app

import (
	"maps"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/platform"
	"gotero/internal/store"
)

type mainWin interface {
	Show()
	Focus()
	Close()
	SetTitle(string)
	OnClosed(func()) func()
	OnFocus(func()) func()
	Bounds() mygo.Rectangle
}

type windowCore struct {
	mu           sync.Mutex
	host         *App
	apps         []*App
	active       atomic.Pointer[App]
	closed       []closedWindow
	closeSeq     int64
	nextID       int
	quitting     bool
	restoring    bool
	migNeedHostW bool
	newWin       func(mygo.WindowOptions) mainWin
}

type newWindowOptions struct {
	Library *libTabState
	Tabs    []*readerTab
	NoHome  bool
	At      *mygo.Point
	Session *windowSession
}

func (a *App) windows() *windowCore {
	if a == nil {
		return &windowCore{}
	}
	if wc := a.wcore.Load(); wc != nil {
		return wc
	}
	a.mu.Lock()
	wc := a.wcore.Load()
	if wc == nil {
		wc = &windowCore{
			host: a,
			apps: []*App{a},
		}
		wc.active.Store(a)
		a.wcore.Store(wc)
	}
	a.mu.Unlock()
	return wc
}

func (a *App) hostApp() *App {
	if a == nil {
		return nil
	}
	wc := a.windows()
	if wc.host != nil {
		return wc.host
	}
	return a
}

func (a *App) isWindowClosed() bool {
	if a == nil {
		return true
	}
	return a.winClosed.Load()
}

func (a *App) isLiveWindow() bool {
	if a == nil {
		return false
	}
	wc := a.windows()
	wc.mu.Lock()
	defer wc.mu.Unlock()
	return slices.Contains(wc.apps, a)
}

func (a *App) liveTargetApp() *App {
	if a == nil {
		return nil
	}
	if a.isWindowClosed() || !a.isLiveWindow() {
		if act := a.activeApp(); act != nil && act != a && act.isLiveWindow() {
			return act
		}
	}
	return a
}

func (a *App) activeApp() *App {
	if a == nil {
		return nil
	}
	wc := a.windows()
	cur := wc.active.Load()
	wc.mu.Lock()
	defer wc.mu.Unlock()
	if cur != nil && slices.Contains(wc.apps, cur) {
		return cur
	}
	if len(wc.apps) > 0 {
		first := wc.apps[0]
		wc.active.Store(first)
		return first
	}
	if wc.host != nil {
		return wc.host
	}
	return a
}

func (a *App) eachWindow(fn func(*App)) {
	if a == nil || fn == nil {
		return
	}
	wc := a.windows()
	wc.mu.Lock()
	snap := slices.Clone(wc.apps)
	wc.mu.Unlock()
	for _, w := range snap {
		if w != nil {
			fn(w)
		}
	}
}

func (a *App) allTabs() []*readerTab {
	if a == nil {
		return nil
	}
	var out []*readerTab
	a.eachWindow(func(w *App) {
		out = append(out, w.tabs().list...)
	})
	return out
}

func (a *App) windowTitle() string {
	if a == nil {
		return "Gotero"
	}
	ts := a.tabs()
	if ts.cur != nil {
		if ts.cur.kind == tabLibrary {
			if t := a.libraryTabTitle(ts.cur); t != "" {
				return t
			}
		}
		if ts.cur.title != "" {
			return ts.cur.title
		}
	}
	return "Gotero"
}

func (a *App) windowPtr() *mygo.Window {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	w := a.win
	a.mu.Unlock()
	return w
}

func (a *App) mainWindowRef() (mainWin, *mygo.Window) {
	if a == nil {
		return nil, nil
	}
	a.mu.Lock()
	mw, w := a.mwin, a.win
	a.mu.Unlock()
	return mw, w
}

func (a *App) setWindowRefs(mw mainWin, w *mygo.Window) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.mwin = mw
	a.win = w
	a.mu.Unlock()
}

func (a *App) setMainWindowTitle(title string) {
	mw, w := a.mainWindowRef()
	if mw != nil {
		mw.SetTitle(title)
		return
	}
	if w != nil {
		w.SetTitle(title)
	}
}

func (a *App) focusMainWindow() {
	if a == nil {
		return
	}
	a.windows().active.Store(a)
	mw, w := a.mainWindowRef()
	if mw != nil {
		mw.Show()
		mw.Focus()
		return
	}
	if w != nil {
		w.Show()
		w.Focus()
	}
}

func (a *App) bindMainWindow(mw mainWin) {
	if a == nil || mw == nil {
		return
	}
	w := a.windowPtr()
	if realWin, ok := mw.(*mygo.Window); ok {
		w = realWin
	}
	a.setWindowRefs(mw, w)
	mw.OnFocus(func() {
		a.handleMainWindowFocused()
	})
	mw.OnClosed(func() {
		a.handleMainWindowClosed()
	})
	wc := a.windows()
	wc.mu.Lock()
	isHostReady := wc.host == a && !wc.restoring && len(wc.apps) > 1
	wc.mu.Unlock()
	if isHostReady {
		a.mountPendingWindows()
	}
}

func (a *App) mountMainWindow(at *mygo.Point) mainWin {
	if a == nil {
		return nil
	}
	if existingMW, existingW := a.mainWindowRef(); existingMW != nil || existingW != nil {
		return existingMW
	}
	wc := a.windows()
	wc.mu.Lock()
	newWin := wc.newWin
	id := a.winID
	isHost := wc.host == a
	wc.mu.Unlock()

	stateKey := "main"
	if id != "" {
		stateKey = "main-" + id
	} else if !isHost {
		stateKey = "main-secondary"
	}
	opts := mygo.WindowOptions{
		Title:         a.windowTitle(),
		Width:         1240,
		Height:        780,
		MinWidth:      820,
		MinHeight:     480,
		StateKey:      stateKey,
		TitleBarStyle: mygo.TitleBarHidden,
		Position:      at,
		Content:       ui.View(a.rootView),
	}
	var mw mainWin
	host := a.hostApp()
	if newWin != nil {
		mw = newWin(opts)
	} else if (host != nil && host.windowPtr() != nil) || mygo.App.IsReady() {
		mw = mygo.NewWindow(opts)
	}
	if mw != nil {
		a.bindMainWindow(mw)
		if a.windowPtr() != nil || a.setAppMenuFn != nil || a.setWinMenuFn != nil {
			a.menu()
		}
		mw.Show()
		mw.Focus()
	}
	return mw
}

func (a *App) mountPendingWindows() {
	if a == nil {
		return
	}
	mountedAny := false
	a.eachWindow(func(w *App) {
		if w == nil || w == a {
			return
		}
		mw, win := w.mainWindowRef()
		if mw == nil && win == nil {
			if w.mountMainWindow(nil) != nil {
				mountedAny = true
			}
		}
	})
	if mountedAny && a.isLiveWindow() {
		a.focusMainWindow()
	}
}

func (a *App) handleMainWindowFocused() {
	if a == nil {
		return
	}
	wc := a.windows()
	wc.active.Store(a)
	mw, w := a.mainWindowRef()
	if h := wc.host; h != nil && !h.isLiveWindow() && w != nil {
		h.setWindowRefs(mw, w)
	}
	if a.menuTargetOS() == platform.Darwin {
		if a.setAppMenuFn != nil || w != nil || mygo.App.IsReady() {
			a.menu()
		}
	}
}

func (a *App) closeWindowSelf() {
	if a == nil {
		return
	}
	mw, w := a.mainWindowRef()
	if mw != nil {
		mw.Close()
		if !a.winClosed.Load() {
			a.handleMainWindowClosed()
		}
		return
	}
	if w != nil {
		w.Close()
		return
	}
	a.handleMainWindowClosed()
}

func (a *App) loadSecondaryLibrary() {
	if a == nil || a.st == nil {
		return
	}
	colls, err := a.st.ListCollections()
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	sg := a.sig()
	sg.colls.Set(colls)
	tags, _ := a.st.ListTags()
	sg.tags.Set(tags)
	counts := sg.counts.Peek()
	counts.all, counts.trash, counts.unfiled, _ = a.st.Counts()
	sg.counts.Set(counts)
	a.refreshDupCount()
	a.loadColumns()
	a.loadTableLayout()
	a.loadViewGroups()
	a.loadLayout()
	a.loadViewOptions()
	a.loadPaneSections()
	a.loadSort()
	a.loadChildren()
	a.loadSearch()
	a.reloadTerms()
	a.selectScope("lib", store.CollAll, tr(libName))
}

func (a *App) forkWindow(id string) *App {
	wc := a.windows()
	host := wc.host
	if host == nil {
		host = a
	}
	nhub := host.noteHub()
	host.mu.Lock()
	if host.ocrJobs == nil {
		host.ocrJobs = map[string]*ocrJob{}
	}
	if host.pdf2zhJobs == nil {
		host.pdf2zhJobs = map[string]*pdf2zhJob{}
	}
	ocrMap := host.ocrJobs
	pdf2zhMap := host.pdf2zhJobs
	st := host.st
	host.mu.Unlock()

	b := &App{
		winID:          id,
		conf:           a.exportWinConf(),
		dir:            host.dir,
		dirFixed:       host.dirFixed,
		st:             st,
		plugins:        host.plugins,
		xpi:            host.xpi,
		jrank:          host.jrank,
		cited:          host.cited,
		autobib:        host.autobib,
		nhub:           nhub,
		ocrJobs:        ocrMap,
		pdf2zhJobs:     pdf2zhMap,
		sort:           "title",
		sel:            -1,
		row:            -1,
		hitSel:         -1,
		cmdSel:         -1,
		menuOS:         a.menuOS,
		setAppMenuFn:   a.setAppMenuFn,
		setWinMenuFn:   a.setWinMenuFn,
		openPath:       host.openPath,
		openWithApp:    host.openWithApp,
		openURL:        host.openURL,
		openNative:     a.openNative,
		findPDFFn:      host.findPDFFn,
		versionFn:      host.versionFn,
		dupFindFn:      host.dupFindFn,
		openSettingsFn: host.triggerSettings,
	}
	b.wcore.Store(wc)
	b.tabs().ensureDefaultHomePin(false)
	b.tabs().load = a.tabs().load
	b.tabs().loadFlow = a.tabs().loadFlow
	_ = b.sig()
	if b.st != nil {
		b.loadSecondaryLibrary()
	}
	return b
}

func (a *App) openMainWindow(o newWindowOptions) *App {
	wc := a.windows()
	wc.mu.Lock()
	var id string
	if o.Session != nil && o.Session.ID != "" {
		id = o.Session.ID
		if n, err := strconv.Atoi(id); err == nil && n > wc.nextID {
			wc.nextID = n
		}
	} else {
		wc.nextID++
		id = strconv.Itoa(wc.nextID)
	}
	wc.mu.Unlock()

	b := a.forkWindow(id)
	b.winClosed.Store(false)

	if o.Session != nil {
		b.conf = make(map[string]string, len(o.Session.Conf))
		maps.Copy(b.conf, o.Session.Conf)
		if b.st != nil {
			b.reloadWindowPrefs()
		}
		b.restoreTabSessionData(o.Session.Tabs, false)
	} else {
		b.tabs().noHome = o.NoHome
		b.tabs().homePinInit = true
		b.tabs().homePinned = false
		if !o.NoHome {
			initLib := libTabState{Nav: "lib"}
			if o.Library != nil {
				initLib = cloneLibTabState(*o.Library)
			} else if a != nil {
				cur := a.captureLibrary()
				if cur.Nav != "" {
					initLib.Nav = cur.Nav
				}
				initLib.Tag = cur.Tag
			}
			b.tabs().homeState = cloneLibTabState(initLib)
			b.applyLibrary(initLib)
		}
		for _, t := range o.Tabs {
			if t == nil {
				continue
			}
			b.attachTab(t, -1)
		}
		if len(o.Tabs) > 0 {
			b.selectTab(o.Tabs[len(o.Tabs)-1])
		}
	}

	wc.mu.Lock()
	if !slices.Contains(wc.apps, b) {
		wc.apps = append(wc.apps, b)
	}
	wc.mu.Unlock()

	b.mountMainWindow(o.At)
	wc.active.Store(b)
	if h := wc.host; h != nil && !h.isLiveWindow() {
		bmw, bw := b.mainWindowRef()
		if bw != nil {
			h.setWindowRefs(bmw, bw)
		}
	}
	b.saveWindowSession()
	return b
}

func (a *App) handleMainWindowClosed() {
	if a == nil {
		return
	}
	wc := a.windows()
	wc.mu.Lock()
	if a.winClosed.Load() {
		wc.mu.Unlock()
		return
	}
	idx := slices.Index(wc.apps, a)
	quitting := wc.quitting
	if quitting {
		a.winClosed.Store(true)
		wc.mu.Unlock()
		a.flushNote()
		a.closeAllTabReaders()
		return
	}
	if idx < 0 {
		wc.mu.Unlock()
		return
	}
	onlyWindow := len(wc.apps) == 1
	wc.mu.Unlock()

	a.flushNote()

	if onlyWindow {
		a.saveWindowSession()
		a.closeAllTabReaders()
		wc.mu.Lock()
		a.winClosed.Store(true)
		if i := slices.Index(wc.apps, a); i >= 0 {
			wc.apps = append(wc.apps[:i:i], wc.apps[i+1:]...)
		}
		if wc.host != nil && len(wc.apps) == 0 {
			wc.mu.Unlock()
			a.setWindowRefs(nil, nil)
			wc.host.setWindowRefs(nil, nil)
			return
		}
		wc.mu.Unlock()
		a.setWindowRefs(nil, nil)
		return
	}

	var ws windowSession
	hasContent := (!a.tabs().noHome || len(a.tabs().list) > 0) && !a.skipClosedRecord
	if hasContent {
		ws = a.buildWindowSession()
	}

	for _, t := range a.tabs().list {
		if t != nil {
			if t.openedOnce {
				a.pluginReaderChanged(t.att, "close")
			}
			t.closeReader()
		}
	}
	a.tabs().list = nil
	a.tabs().cur = nil
	a.tabs().liveLib = nil
	a.clearPopoutRefsForWindow()
	a.releaseLimit()

	wc.mu.Lock()
	a.winClosed.Store(true)
	if i := slices.Index(wc.apps, a); i >= 0 {
		wc.apps = append(wc.apps[:i:i], wc.apps[i+1:]...)
	}
	if hasContent {
		seq := atomic.AddInt64(&wc.closeSeq, 1)
		wc.closed = append(wc.closed, closedWindow{seq: seq, session: ws})
		if len(wc.closed) > maxClosedBatches {
			wc.closed = wc.closed[len(wc.closed)-maxClosedBatches:]
		}
	}
	var survivor *App
	if len(wc.apps) > 0 {
		curAct := wc.active.Load()
		if curAct != nil && curAct != a && slices.Contains(wc.apps, curAct) {
			survivor = curAct
		} else {
			survivor = wc.apps[len(wc.apps)-1]
			wc.active.Store(survivor)
		}
	}
	host := wc.host
	hostAlive := host != nil && slices.Contains(wc.apps, host)
	wc.mu.Unlock()

	if a != host {
		a.setWindowRefs(nil, nil)
	}
	if host != nil && !hostAlive {
		if survivor != nil {
			smw, sw := survivor.mainWindowRef()
			host.setWindowRefs(smw, sw)
		} else {
			host.setWindowRefs(nil, nil)
		}
	}

	a.saveWindowSession()
}

func (a *App) closeSecondaryWindowsForMigration() {
	wc := a.windows()
	host := wc.host
	if host == nil {
		return
	}
	wc.mu.Lock()
	hostWasInApps := slices.Contains(wc.apps, host)
	anyBoundWin := false
	others := make([]*App, 0, len(wc.apps))
	for _, w := range wc.apps {
		if w == nil {
			continue
		}
		mw, win := w.mainWindowRef()
		if mw != nil || win != nil {
			anyBoundWin = true
		}
		if w != host {
			others = append(others, w)
		}
	}
	if !hostWasInApps {
		wc.migNeedHostW = anyBoundWin || wc.newWin != nil || mygo.App.IsReady()
		host.winClosed.Store(false)
		host.setWindowRefs(nil, nil)
	}
	wc.apps = []*App{host}
	wc.active.Store(host)
	wc.mu.Unlock()

	for _, w := range others {
		w.winClosed.Store(true)
		w.flushNote()
		w.closeAllTabReaders()
		mw, win := w.mainWindowRef()
		if mw != nil {
			mw.Close()
		} else if win != nil {
			win.Close()
		}
		w.setWindowRefs(nil, nil)
	}
}
