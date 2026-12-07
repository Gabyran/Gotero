//go:build mygo_v0_pending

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
		t.r.close()
		t.r = nil
	}
	if t.flow != nil {
		t.flow.close()
		t.flow = nil
	}
}

type tabDrag struct{ tab *readerTab }

type closedTab struct {
	att        int64
	key        string
	page       int
	title      string
	author     string
	group      string
	groupName  string
	groupColor string
	index      int
}

type closedBatch struct {
	tabs []closedTab
	cur  int64
}

type readerTabs struct {
	list         []*readerTab
	groups       []*tabGroup
	closed       []closedBatch
	recent       []closedTab
	groupEditing string
	groupDraft   string
	midPressed   *readerTab
	mgr          tabManagerState
	cur          *readerTab
	seq          int64
	load         func(*readerTab) (*nativeReader, error)
	loadFlow     func(*readerTab) (*flowReader, error)
	prevLimit    int64
	limited      bool
	uri          string
	pool         *nreader.Pool
	libID        int
	libType      string
	freeMu       sync.Mutex
	freeTimer    *time.Timer
}

func (a *App) sharedReaderPool(poolMB int) *nreader.Pool {
	ts := a.tabs()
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
	if t := a.tabs().cur; t != nil {
		return t.r
	}
	return nil
}

func (a *App) activeFlow() *flowReader {
	if t := a.tabs().cur; t != nil {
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

func (a *App) rootView(c *ui.Context) {
	if a.st == nil {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, tr("正在迁移…")).TextColor(c.Theme().TextMuted)
		})
		return
	}
	a.tabShortcuts(c)
	tab := a.tabs().cur
	if tab != nil && !tab.loaded() {
		if a.tabPainted {
			a.selectTab(tab)
		} else {
			a.tabPainted = true
			a.invalidate()
			ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
				a.tabChrome(c, func() {
					ui.Box(c).Grow(1).Fill()
				})
			})
			return
		}
	}
	if tab == nil || !tab.loaded() {
		a.view(c)
		return
	}
	if tab.flow != nil {
		ui.Column(c).Fill().ObserveInput(a.heatTouch).Children(func() {
			a.tabChrome(c, func() {
				if a.tabs().cur != tab || tab.flow == nil {
					a.invalidate()
					return
				}
				ui.Column(c).Grow(1).Key(tab.key).Children(func() { tab.flow.view(c) })
				a.styleInstallDialog(c)
				a.heatTabTick(c, tab)
			})
			a.updateToast(c)
		})
		return
	}
	if tab.bi != nil && tab.bi.mode != biModePDF {
		ui.Column(c).Fill().ObserveInput(a.heatTouch).Children(func() {
			a.tabChrome(c, func() {
				if a.tabs().cur != tab || tab.bi == nil {
					a.invalidate()
					return
				}
				ui.Column(c).Grow(1).Key(tab.key + "#bi").Children(func() { tab.bi.view(c) })
				a.styleInstallDialog(c)
			})
			a.updateToast(c)
		})
		return
	}
	tab.r.shortcuts(c)
	ui.Column(c).Fill().ObserveInput(a.heatTouch).Children(func() {
		a.tabChrome(c, func() {
			if a.tabs().cur != tab || tab.r == nil {
				a.invalidate()
				return
			}
			ui.Column(c).Grow(1).Key(tab.key).Children(func() { tab.r.view(c) })
			a.styleInstallDialog(c)
			a.heatTabTick(c, tab)
		})
		a.updateToast(c)
	})
}

func (a *App) tabShortcuts(c *ui.Context) {
	ts := a.tabs()
	c.OnShortcut(ui.Cmd, ui.KeyComma, a.triggerSettings)
	c.OnShortcut(ui.Cmd, ui.KeyW, a.closeActiveTab)
	c.OnShortcut(ui.Cmd, ui.KeyP, a.printReader)
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyT, a.undoCloseTab)
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyM, a.openTabManager)
	if len(ts.list) == 0 {
		return
	}
	for i := 1; i <= 9; i++ {
		n := i
		c.OnShortcut(ui.Cmd, ui.Key1+ui.Key(i-1), func() {
			switch {
			case n == 1:
				a.selectTab(nil)
			case n == 9:
				a.selectTab(ts.list[len(ts.list)-1])
			case n-2 < len(ts.list):
				a.selectTab(ts.list[n-2])
			}
		})
	}
	c.OnShortcut(ui.Ctrl, ui.KeyTab, func() { a.cycleTab(1) })
	c.OnShortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() { a.cycleTab(-1) })
}

func (a *App) cycleTab(dir int) {
	ts := a.tabs()
	all := append([]*readerTab{nil}, ts.list...)
	i := 0
	for j, t := range all {
		if t == ts.cur {
			i = j
		}
	}
	a.selectTab(all[(i+dir+len(all))%len(all)])
}

func (a *App) tabStrip(c *ui.Context) {
	ts := a.tabs()
	t := c.Theme()
	bar := c.TitleBar()
	ui.Row(c).Height(max(bar.Height, 36)).Padding(0, bar.Right+8, 0, bar.Left+8).Gap(4).AlignItems(ui.Center).
		Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).DragWindow().Label(tr("标签栏")).Children(func() {
		a.tabButton(c, nil, -1)
		for i, tab := range ts.list {
			a.tabButton(c, tab, i)
		}
		ui.Spacer(c)
	})
}

func (a *App) tabButton(c *ui.Context, tab *readerTab, idx int) {
	t := c.Theme()
	icon, title := "library-big", tr(libName)
	if tab != nil {
		icon, title = "file-text", tab.title
	}
	el := ui.Row(c).Height(28).Padding(0, 4, 0, 10).Gap(6).Radius(6).AlignItems(ui.Center).Focusable().Label(title).Tooltip(title)
	if tab != nil {
		el.Key(tab.key).Width(210).Shrink(1)
		el.Drag(tabDrag{tab: tab})
	} else {
		el.Padding(0, 12, 0, 10)
	}
	switch {
	case a.tabs().cur == tab:
		el.Background(t.Background).Border(1, t.Border)
	case el.Hovered():
		el.Background(t.SurfaceHover)
	}
	if _, over := ui.DragOver[tabDrag](el); over {
		el.Border(2, t.Accent)
	}
	if d, ok := ui.Drop[tabDrag](el); ok {
		a.moveTab(d.tab, max(0, idx))
	}
	closed := false
	el.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(t.TextMuted)
		ui.Text(c, title).FontSize(12).SingleLine().Grow(1).Shrink(1)
		if tab != nil && flatIcon(c, "x", tr("关闭标签页")).Clicked() {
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

// openTabs opens multiple attachments in tabs efficiently:
// metadata for all attachments is loaded in a single batch query, non-active tabs
// are added lazily (loaded on demand when selected), and only the final active
// tab is eagerly opened and rendered.
func (a *App) openTabs(atts []int64) {
	if len(atts) == 0 {
		return
	}
	if len(atts) == 1 {
		a.openTab(atts[0])
		return
	}
	ts := a.tabs()
	existing := make(map[int64]*readerTab, len(ts.list))
	for _, t := range ts.list {
		existing[t.att] = t
	}
	needIDs := make([]int64, 0, len(atts))
	seen := make(map[int64]bool, len(atts))
	for _, att := range atts {
		if att == 0 || seen[att] {
			continue
		}
		seen[att] = true
		if existing[att] == nil {
			needIDs = append(needIDs, att)
		}
	}
	metas := a.tabMetaByIDs(needIDs)
	checkDisk := ts.load == nil && ts.loadFlow == nil

	var addedTabs []*readerTab
	var last *readerTab
	for _, att := range atts {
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
		ts.list = append(ts.list, tab)
		existing[att] = tab
		addedTabs = append(addedTabs, tab)
		last = tab
	}
	if last == nil {
		return
	}
	if !last.loaded() {
		if err := a.loadTab(last); err != nil {
			// Remove newly added broken tab instead of leaving a dangling entry.
			if idx := a.tabIndex(last); idx >= 0 && len(addedTabs) > 0 && addedTabs[len(addedTabs)-1] == last {
				ts.list = append(ts.list[:idx:idx], ts.list[idx+1:]...)
				addedTabs = addedTabs[:len(addedTabs)-1]
			}
			a.setStatus(tr("阅读器打不开：") + err.Error())
			if len(addedTabs) > 0 {
				a.selectTab(addedTabs[len(addedTabs)-1])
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
	ts := a.tabs()
	for _, t := range ts.list {
		if t.att == att {
			a.selectTab(t)
			a.findInTab(t, find)
			return
		}
	}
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
	if cur := ts.cur; cur != nil && a.st.Pref(prefOpenInTab, "true") == "false" {
		if i := a.tabIndex(cur); i >= 0 {
			ts.list[i] = tab
		} else {
			ts.list = append(ts.list, tab)
		}
		if cur.r != nil {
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
	ts.list = append(ts.list, tab)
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
		if !ts.limited {
			ts.limited = true
			ts.prevLimit = debug.SetMemoryLimit(readerMemLimit(a.st.PrefInt("reader.memLimitMB", 64)))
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
	r.embedded = true
	r.onResult = a.invalidate
	tab.r = r
	if !ts.limited {
		ts.limited = true
		ts.prevLimit = debug.SetMemoryLimit(readerMemLimit(a.st.PrefInt("reader.memLimitMB", 64)))
	}
	a.biRestore(tab)
	return nil
}

func (a *App) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *App) loadTabReader(tab *readerTab) (*nativeReader, error) {
	doc, dispose, err := a.openNativeDocument(tab.key)
	if err != nil {
		return nil, err
	}
	libID, libType := a.readerDefaultLibrary()
	poolMB := a.st.PrefInt("reader.poolMB", 32)
	w := a.win
	r := newNativeReader(doc, nativeOptions{
		Budget: nativeBudget{
			CacheMB:    a.st.PrefInt("reader.cacheMB", 32),
			PoolMB:     poolMB,
			Bitmaps:    a.st.PrefInt("reader.bitmapSlots", 14),
			BitmapsMB:  a.st.PrefInt("reader.bitmapMB", 48),
			MemLimitMB: a.st.PrefInt("reader.memLimitMB", 64),
		},
		Pool:               a.sharedReaderPool(poolMB),
		SkipFreeOS:         true,
		Key:                tab.key,
		Title:              tab.title,
		Author:             a.readerAuthor(),
		Find:               tab.find,
		Store:              a.st,
		ViewState:          a.st,
		LibraryID:          libID,
		LibraryType:        libType,
		Engine:             "native",
		SharedLimit:        true,
		Scale:              a.st.Pref(prefReaderScale, scalePageFit),
		DefaultZoom:        a.readerDefaultZoom(),
		HideSidebar:        !a.readerSidebarOpen(),
		Notes:              a.st,
		NoteDB:             a.st,
		NoteHub:            a.noteHub(),
		OnNoteSaved:        a.noteSaved,
		OnShowItem:         a.showItemInLibrary,
		App:                a,
		LibraryURI:         a.libraryURI(libType, libID),
		ThemePref:          a.st.Pref,
		ThemeSet:           a.st.SetPref,
		Pref:               a.st.Pref,
		PrefSet:            a.st.SetPref,
		EditColors:         a.openAnnotColorSettings,
		Translate:          a.trTranslateCards,
		Attachments:        a.readerAttachments(tab.key),
		OnSwitchAttachment: a.switchTabAttachment,
		CustomThemes: func() []reader.CustomTheme {
			list, _ := a.st.ReaderCustomThemes()
			return list
		},
		SetCustomThemes: a.st.SaveReaderCustomThemes,
		ToolbarExtra:    func(c *ui.Context) { a.biSegment(c, tab) },
		Wake: func() {
			if w != nil {
				w.Invalidate()
			}
		},
	})
	r.dispose = dispose
	return r, nil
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
	if prev := ts.cur; prev != nil && prev != tab {
		a.heatLeave()
		if prev.r != nil {
			prev.r.suspend()
			a.scheduleFreeOSMemory()
		}
		if prev.flow != nil {
			prev.flow.saveState()
		}
	}
	ts.cur = tab
	if tab != nil {
		ts.seq++
		tab.used = ts.seq
		if !tab.loaded() {
			if err := a.loadTab(tab); err != nil {
				ts.cur = nil
				a.setStatus(tr("阅读器打不开：") + err.Error())
				return
			}
			a.markTabOpened(tab)
		}
		if tab.r != nil {
			tab.r.focusCanvas = true
			if tab.page > 0 {
				tab.r.openPage = clampInt(tab.page, 0, max(0, tab.r.pages-1))
				tab.page = 0
			}
		} else {
			tab.page = 0
		}
	}
	a.syncFileMenu()
	a.unloadIdle()
	a.saveTabSession()
	if a.win != nil {
		title := "gotero"
		if tab != nil {
			title = tab.title
		}
		a.win.SetTitle(title)
	}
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

func (a *App) releaseLimit() {
	ts := a.tabs()
	for _, t := range ts.list {
		if t.loaded() {
			return
		}
	}
	if ts.pool != nil {
		ts.pool.Trim()
	}
	if !ts.limited {
		return
	}
	ts.limited = false
	if ts.prevLimit > 0 {
		debug.SetMemoryLimit(ts.prevLimit)
	}
	ts.prevLimit = 0
}

func (a *App) closeTab(tab *readerTab) {
	ts := a.tabs()
	i := a.tabIndex(tab)
	if i < 0 {
		return
	}
	if tab.openedOnce {
		a.pluginReaderChanged(tab.att, "close")
	}
	entry := a.closedEntry(tab)
	if ts.cur == tab {
		a.heatLeave()
	}
	a.pushClosedBatch(closedBatch{tabs: []closedTab{entry}, cur: a.currentTabAtt()})
	a.pushRecentClosed([]closedTab{entry})
	tab.closeReader()
	ts.list = append(ts.list[:i:i], ts.list[i+1:]...)
	if ts.cur == tab {
		ts.cur = nil
		var next *readerTab
		for _, t := range ts.list {
			if next == nil || t.used > next.used {
				next = t
			}
		}
		a.selectTab(next)
	}
	a.releaseLimit()
	a.saveTabSession()
	a.scheduleFreeOSMemory()
}

func (a *App) closeActiveTab() {
	if t := a.tabs().cur; t != nil {
		a.closeTab(t)
		a.invalidate()
	}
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
	to = clampInt(to, 0, len(list))
	list = append(list[:to], append([]*readerTab{tab}, list[to:]...)...)
	ts.list = list
	a.normalizeTabGroups()
	a.saveTabSession()
}

func (a *App) closeAllTabs() {
	ts := a.tabs()
	a.cancelFreeOSMemory()
	a.heatLeave()
	for _, t := range ts.list {
		t.closeReader()
	}
	ts.list = nil
	ts.cur = nil
	if ts.pool != nil {
		ts.pool.Trim()
	}
	a.releaseLimit()
}

func (a *App) readerCmd(fn func(*nativeReader)) {
	if r := a.activeReader(); r != nil {
		fn(r)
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
				a.invalidate()
				return
			}
			a.readerCmd(func(r *nativeReader) { r.sideOpen = !r.sideOpen })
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
	r.sched.Want(nil)
	r.drain()
	for k := range r.bmps {
		r.dropBitmap(k)
	}
	r.wants = nil
	r.thumbKeys = nil
	r.cache.Clear()
	r.freeRetired()
	if r.opts.Pool == nil {
		r.pool.Trim()
	}
	if p, ok := r.doc.(interface{ PurgeCache() }); ok {
		p.PurgeCache()
	}
	r.tl.Forget()
	r.suspended = true
}

func (r *nativeReader) drain() {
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
