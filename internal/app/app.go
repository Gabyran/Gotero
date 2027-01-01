package app

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/citations"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/control"
	"gotero/internal/datadir"
	"gotero/internal/findpdf"
	"gotero/internal/jrank"
	"gotero/internal/ops"
	"gotero/internal/platform"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/translate"
	"gotero/internal/xpi"
)

var start = time.Now()

type scope struct {
	kind string
	id   int64
	name string
}

type App struct {
	dir           string
	dirFixed      bool
	st            *store.Store
	autobib       *autobib.Runner
	jrank         *jrank.Service
	jrankSel      jrank.Selection
	jrankSortWait bool
	cited         *citations.Service
	citedSortWait bool

	win              *mygo.Window
	mwin             mainWin
	wcore            atomic.Pointer[windowCore]
	winID            string
	conf             map[string]string
	winClosed        atomic.Bool
	skipClosedRecord bool
	libDirty         bool
	panel            *mygo.Window
	tray             *mygo.Tray
	trayDetach       func()
	traySyncing      bool
	menuBar          *mygo.Menu
	menuOS           string
	setAppMenuFn     func(*mygo.Menu)
	setWinMenuFn     func(*mygo.Menu)
	winMenuOpen      []bool
	xpiBridge        xpiBridgeState
	xpiMenu          xpiMenuState
	xpiCols          xpiColumnState
	xpiInfo          xpiInfoState
	xpiViews         xpiViewsState

	all           []store.Row
	colOn         map[string]bool
	sortPrefSeen  string
	tblCols       []libColumn
	tblLayoutSeen string
	rowExtra      map[int64]store.RowExtra
	extraLoaded   extraLoadedState
	sortCache     sortKeyCache
	libCache      libScopeCache
	folders       *folderScope
	loadDone      chan struct{}
	startupLoading atomic.Bool
	prog          progressState
	heat          heatState
	ess           essState
	dupSeq        uint64
	dupFindFn     func(int) ([][]int64, error)
	dupOf         map[int64][]int64
	dupAdhoc      []int64
	merge         mergeState
	dupNoSelect   bool
	sort          string
	desc          bool
	subSort       string

	row        int
	sel        int
	selDirty   bool
	focusKid   int64
	ned        *noteEditor
	tabPainted bool
	nhub       *noteHub
	roots      []int64
	index      map[int64]int
	kids       map[int64][]int64
	kid        map[int64]store.ChildRow
	best       map[int64]string
	who        map[int64]string
	sortBy     ui.SortOrder
	sortSeen   ui.SortOrder
	shut       [9]bool
	ed         itemEdit
	rel        relatedState
	graph      graphState
	mencfg     itemMenuConfigState
	cpar       changeParentState
	att        attState
	pane       paneState
	bl         backlinksState
	pv         previewState
	hub        notesHubState
	mx         matrixState

	navRow     int
	navLib     []string
	navSubs    map[string][]string
	tagQuery   string
	tagsSorted []string
	fileMen    *fileMenuRefs
	editMen    *editMenuRefs

	layout layoutState
	vopts  viewOptions

	hits   []store.Hit
	hitSel int
	cmdSel int

	plugins   *plugin.Host
	xpi       *xpi.Manager
	plugXPI   pluginsPageState
	plugWin   *mygo.Window
	plugFlash string
	plugTry   plugTryState

	dbg      debugOutput
	dbgMenu  debugMenuRefs
	dbgWinMu sync.Mutex
	debugWin *mygo.Window
	aboutWin *mygo.Window

	stats        string
	painted      bool
	panelOpened  time.Time
	panelPainted bool
	inputFocused bool
	mu           sync.Mutex
	status       string
	liveCur      scope
	sigOnce      sync.Once
	sigs         *appSignals

	partsStarted    bool
	repoMu          sync.Mutex
	repo            *translate.Repo
	repoReady       chan struct{}
	transSvc        *translate.Service
	transMu         sync.Mutex
	readerTabsState readerTabs
	annotImport     pdfAnnotImportState
	openPath        func(string) error
	openWithApp     func(string, string) error
	parent          createParentState
	openURL         func(string) error
	openNative      func(int64)
	citeSvc         *cite.Service
	citeMu          sync.Mutex
	conn            *connector.Server
	opsReg          *ops.Registry
	ctrl            *control.Server
	word            wordHost
	settingsWin     *mygo.Window
	setStyle        string
	styles          []string
	styleIDs        map[string]string
	addWin          *mygo.Window
	addID           string
	addMsg          string
	addBusy         bool
	look            lookupState
	shotAttach      int64
	shotKey         string
	srch            searchState
	lib             libState
	imp             importState
	bib             createBibState
	ocrJobs         map[string]*ocrJob
	ocrDlg          ocrDialogState
	ocrSet          ocrSettingsState
	pdf2zhJobs      map[string]*pdf2zhJob
	pdf2zhDlg       pdf2zhDialogState
	pdf2zhSet       pdf2zhSettingsState
	rtf             rtfScanState
	set             settingsState
	webdavSync      webdavSyncState
	styleAsk        styleInstallAsk
	mig             migrateState

	findPDF   findPDFState
	findPDFFn func(context.Context, findpdf.Input, findpdf.Options) (findpdf.Result, error)
	cajCache  cajConvertCache
	expMD     exportMDState
	ft        fulltextState
	langtr    langtrState
	vocab     vocabState
	terms     termbaseState
	aiSet     aiSettingsState
	bi        biSettingsState
	ntpl      noteTemplatesState

	openSettingsFn func()
	nativeOnlyMenu []*mygo.MenuItem
	whatsNew       whatsNewState
	whatsNewOnce   sync.Once
	whatsNewSigs   *whatsNewSignals
	versionFn      func() string
	backupWg       sync.WaitGroup
}

func Run(dir string) {
	a := &App{dir: dir, dirFixed: datadir.FromEnvironment(), sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, ocrJobs: map[string]*ocrJob{}, pdf2zhJobs: map[string]*pdf2zhJob{}}
	a.openSettingsFn = a.openSettings
	if !a.dirFixed {
		a.set.dataDirPending = datadir.Pending(configDir())
		if lastErr := datadir.LastError(configDir()); lastErr != "" {
			a.set.dataDirMsg = lastErr
			_ = datadir.ClearLastError(configDir())
		}
	}
	if !a.acquireSingleInstance() {
		return
	}
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		log.Fatal("open store: ", err)
	}
	a.st = st
	a.startBackupCheck()
	a.useAIIconDir()
	a.applyLanguage()
	a.applySearchKeys()
	a.plugins, err = plugin.NewHost(filepath.Join(configDir(), "plugins.toml"), filepath.Join(dir, "plugins"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "plugins:", err)
	}
	tracef("store open")
	a.plugins.OnStatus(a.setStatus)
	a.applyColorScheme()
	a.loadDone = make(chan struct{})
	a.startupLoading.Store(true)
	go func() {
		defer func() {
			a.startupLoading.Store(false)
			close(a.loadDone)
		}()
		a.emptyExpiredTrash()
		a.startJournalRank()
		a.startCitationCounts()
		a.load()
		tracef("data loaded")
	}()

	tracef("before run")
	if os.Getenv("GOTERO_SHOT_LIGHT") != "" {
		mygo.Theme.SetSource(mygo.ThemeLight)
	}
	mygo.App.SetName("gotero")
	mygo.App.OnOpenFile(a.handleOpenFile)
	mygo.App.OnOpenURL(a.onOpenURL)
	if runtime.GOOS != "darwin" {
		_ = mygo.App.RegisterURLScheme("gotero")
	}
	mygo.App.WhenReady(a.ready)
	defer tracef("run returned")
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func configDir() string {
	return datadir.ConfigDir()
}

func tracef(format string, args ...any) {
	if os.Getenv("GOTERO_TRACE") != "" {
		fmt.Fprintf(os.Stderr, "[%s] "+format+"\n", append([]any{elapsed()}, args...)...)
	}
}

func (a *App) ready() {
	tracef("app ready")
	if a.loadDone != nil {
		<-a.loadDone
	}
	a.cleanPrintDir()
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         "Gotero",
		Width:         1240,
		Height:        780,
		MinWidth:      820,
		MinHeight:     480,
		StateKey:      "main",
		TitleBarStyle: mygo.TitleBarHidden,
		Content:       ui.View(a.rootView),
	})
	a.bindMainWindow(a.win)
	a.menu()
	tracef("window created")
	a.win.Show()
	a.win.Focus()
	a.mountPendingWindows()
	if a.set.dataDirMsg != "" {
		a.setStatus(a.set.dataDirMsg)
	}
	a.startSingleInstanceWatch()
	a.queueInitialZoteroArgs()
	a.flushPendingURLs()
	if os.Getenv("GOTERO_SHOTS") == "" && os.Getenv("GOTERO_SHOTS_PARTS") == "" {
		a.checkWhatsNewOnLaunch()
	}
	a.bg(func() {
		a.startXPI()
		a.startAutoBib()
		a.startParts()
		a.startWebDAVSync()
		a.startRetractionSync()
		if os.Getenv("GOTERO_SHOTS") == "" && os.Getenv("GOTERO_SHOTS_PARTS") == "" {
			a.startAutoUpdateCheck()
		}
		if st := a.currentStore(); st != nil {
			st.WarmFind()
		}
	})
	a.readyTray()
	tracef("tray ready")
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.saveWindowSession()
		a.windows().quitting = true
	})
	mygo.App.OnQuitCanceled(func() {
		a.windows().quitting = false
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		a.windows().quitting = true
		a.cancelMigrationAndWait()
		if a.tray != nil {
			a.tray.Destroy()
		}
		a.eachWindow(func(w *App) {
			if w != a {
				w.flushNote()
				w.closeAllTabs()
			}
		})
		a.closeAllTabs()
		a.stopAutoUpdateCheck()
		a.stopWebDAVSync()
		a.stopParts()
		a.cancelFindPDF()
		a.plugins.Close()
		a.stopAutoBib()
		a.stopJournalRank()
		a.stopCitationCounts()
		a.stopXPI()
		a.stopWord()
		a.releaseSingleInstance()
		a.flushNote()
		a.backupOnQuit()
		a.st.Close()
	})
	if dir := os.Getenv("GOTERO_SHOTS"); dir != "" {
		go a.shots(dir)
	}
	if dir := os.Getenv("GOTERO_SHOTS_PARTS"); dir != "" {
		go a.partsShots(dir)
	}
}

func (a *App) menuTargetOS() string {
	if a.menuOS != "" {
		return platform.Normalize(a.menuOS)
	}
	return platform.Normalize(runtime.GOOS)
}

func (a *App) triggerSettings() {
	if a.openSettingsFn != nil {
		a.openSettingsFn()
		return
	}
	a.openSettings()
}

func (a *App) menu() {
	a.nativeOnlyMenu = nil
	a.menuBar = mygo.NewMenu(a.menuBarItems())
	a.attachMenuBar()
	a.syncNativeMenus()
}

func (a *App) attachMenuBar() {
	if a.menuTargetOS() == platform.Darwin {
		if a.setAppMenuFn != nil {
			a.setAppMenuFn(a.menuBar)
			return
		}
		if a.activeApp() == a {
			mygo.App.SetMenu(a.menuBar)
		}
		return
	}

	if a.setWinMenuFn != nil {
		a.setWinMenuFn(a.menuBar)
		return
	}
	if a.win != nil {
		a.win.SetMenu(a.menuBar)
	}
}

func (a *App) syncNativeMenus() {
	on := a.activeReader() != nil
	for _, it := range a.nativeOnlyMenu {
		menuSetEnabled(it, on)
	}
}

func (a *App) menuBarItems() []*mygo.MenuItem {
	about := &mygo.MenuItem{Label: tr("关于 Gotero"), Click: func(*mygo.MenuItem, *mygo.Window) {
		a.openAbout()
	}}
	window := []*mygo.MenuItem{{Role: mygo.RoleMinimize}, {Role: mygo.RoleZoom}}
	file := a.fileMenuItems()
	help := a.helpMenuItems()
	var settings *mygo.MenuItem
	isMac := a.menuTargetOS() == platform.Darwin
	if isMac {
		file, settings = menuTakeItem(file, tr("设置…"))
		help = help[:len(help)-2]
		window = append(window, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleFront})
	}
	file = append(file, a.pluginBarItems("file")...)
	edit := append(a.editMenuItems(), a.pluginBarItems("edit")...)
	view := append(a.rearrangeViewMenu(a.viewMenu()), a.pluginBarItems("view")...)
	tools := append(a.rearrangeToolsMenu(a.toolsMenuItems()), a.pluginBarItems("tools")...)
	help = append(help, a.pluginBarItems("help")...)
	if !isMac {
		file = append(file, mygo.Separator(), &mygo.MenuItem{Role: mygo.RoleQuit})
		return []*mygo.MenuItem{
			{Label: tr("文件"), Submenu: file},
			{Label: tr("编辑"), Submenu: edit},
			{Label: tr("视图"), Submenu: view},
			{Label: tr("前往"), Submenu: a.goMenu()},
			{Label: tr("引用"), Submenu: a.citationMenuItems()},
			{Label: tr("工具"), Submenu: tools},
			{Label: tr("窗口"), Submenu: window},
			{Label: tr("帮助"), Submenu: help},
		}
	}
	app := []*mygo.MenuItem{about, mygo.Separator()}
	if settings != nil {
		app = append(app, settings, mygo.Separator())
	}
	app = append(app,
		&mygo.MenuItem{Role: mygo.RoleServices},
		mygo.Separator(),
		&mygo.MenuItem{Role: mygo.RoleHide},
		&mygo.MenuItem{Role: mygo.RoleHideOthers},
		&mygo.MenuItem{Role: mygo.RoleUnhide},
		mygo.Separator(),
		&mygo.MenuItem{Role: mygo.RoleQuit},
	)
	return []*mygo.MenuItem{
		{Label: "Gotero", Submenu: app},
		{Label: tr("文件"), Submenu: file},
		{Label: tr("编辑"), Submenu: edit},
		{Label: tr("视图"), Submenu: view},
		{Label: tr("前往"), Submenu: a.goMenu()},
		{Label: tr("引用"), Submenu: a.citationMenuItems()},
		{Label: tr("工具"), Submenu: tools},
		{Label: tr("窗口"), Submenu: window},
		{Label: tr("帮助"), Submenu: help},
	}
}

func menuTakeItem(items []*mygo.MenuItem, label string) ([]*mygo.MenuItem, *mygo.MenuItem) {
	for i, it := range items {
		if it.Label == label {
			return append(items[:i:i], items[i+1:]...), it
		}
	}
	return items, nil
}

func (a *App) statsLine() string {
	if a.stats != "" {
		return a.stats
	}
	items, notes, anns, atts, err := a.st.Stats()
	if err != nil {
		return err.Error()
	}
	a.stats = trf("%d 个条目 · %d 条笔记 · %d 条批注 · %d 个附件", items, notes, anns, atts)
	return a.stats
}

func (a *App) closeAllTabReaders() {
	for _, t := range a.tabs().list {
		if t != nil {
			t.closeReader()
		}
	}
	a.forceReleaseMemLimit()
}

func (a *App) load() {
	_ = a.windows()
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
	a.loadColumns()
	a.backfillProgress()
	if err := a.st.EnsureNoteLinks(); err != nil {
		a.logf("note links: %v", err)
	}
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
	a.closeAllTabReaders()
	a.restoreWindows()
	a.refreshDupCount()
}

func (a *App) setCurScope(cur scope) {
	a.mu.Lock()
	a.liveCur = cur
	a.mu.Unlock()
	a.sig().cur.Set(cur)
}

func (a *App) currentScope() scope {
	a.mu.Lock()
	cur := a.liveCur
	a.mu.Unlock()
	return cur
}

func (a *App) selectScope(kind string, id int64, name string) {
	a.setCurScope(scope{kind: kind, id: id, name: name})
	a.clearFilter()
	a.reload()
}

func (a *App) reload() {
	a.srch.scopeMatch = nil
	cur := a.sig().cur.Peek()
	a.pinChoice()
	a.folders = a.scopeFolders(cur)
	if a.tryReloadFromLibCache(cur) {
		return
	}
	var rows []store.Row
	var err error
	if cur.kind == "tag" {
		rows, err = a.st.ItemsByTag(cur.name, 0)
	} else if cur.kind == "search" {
		rows, err = a.savedSearchRows()
	} else if a.scopeCoversSubtree(cur) {
		rows, err = a.st.ListItemsRecursive(cur.id, a.sort, a.desc, 0)
	} else {
		rows, err = a.st.ListItems(cur.id, a.sort, a.desc, 0)
	}
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if a.folders != nil {
		inside, err := a.st.AllCollectionItems()
		if err != nil {
			a.setStatus(err.Error())
			return
		}
		live := make(map[int64]bool, len(rows))
		for _, r := range rows {
			live[r.ID] = true
		}
		a.fillFolderMembers(func(coll int64) []int64 {
			return slices.DeleteFunc(inside[coll], func(id int64) bool { return !live[id] })
		})
	}
	if cur.kind == "lib" && cur.id == store.CollAll {
		a.mig.totalItems = len(rows)
	} else {
		a.mig.totalItems = a.libraryItemCount()
	}
	if a.isDuplicates() {
		a.loadDupGroups()
	}
	if a.sort == "type" && !a.isDuplicates() {
		sortByType(rows, a.desc)
	}
	a.all = rows
	a.invalidateSortCache()
	a.loadRowExtras(rows)
	a.jrankAutoLookup(rows)
	a.citedAutoLookup(rows)
	if !a.sortRowsByPlugin(rows) {
		a.sortRows(rows)
	}
	if cur.kind == "lib" && cur.id == store.CollAll {
		a.saveLibCache(rows)
	}
	a.sig().query.Set("")
	a.clearSelection()
	if a.isDuplicates() {
		a.merge = mergeState{}
		a.setItems(rows)
		if len(rows) > 0 && !a.dupNoSelect {
			a.choose(rows[0].ID)
		}
		a.dupNoSelect = false
		a.runFilter()
		return
	}
	a.dupNoSelect = false
	if len(a.tagFilterGroups()) == 0 && len(store.QuickConditions(a.srch.mode, a.srch.text)) == 0 && a.ess.filter == 0 {
		a.srch.match = a.srch.scopeMatch
		a.setItems(rows)
		a.refreshTags()
		return
	}
	a.setItems(rows)
	a.runFilter()
}

func (a *App) setStatus(msg string) {
	a.mu.Lock()
	a.status = msg
	a.mu.Unlock()
	target := a
	if !a.isLiveWindow() {
		if act := a.activeApp(); act != nil {
			target = act
		}
	}
	if target != a {
		target.mu.Lock()
		target.status = msg
		target.mu.Unlock()
	}
	target.onUI(func() { target.sig().status.Set(msg) })
}

func (a *App) selectItem(idx int) {
	sg := a.sig()
	items := sg.items.Peek()
	if idx < 0 || idx >= len(items) {
		return
	}
	id := items[idx].ID
	a.sel = idx
	sg.selID.Set(id)
	a.selDirty = true
	a.previewWant(id)
	a.focusKid = 0
	if d := sg.detail.Peek(); d != nil && d.ID == id {
		return
	}
	d, err := a.st.Detail(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	sg.detail.Set(d)
	a.loadBacklinks(d.ID)
	if a.plugins != nil {
		a.plugins.Emit("itemSelected", map[string]any{"id": d.ID, "key": d.Key, "title": d.Title})
	}
}

func (a *App) itemAttachment(item int64) (int64, string, error) {
	att, err := a.st.FirstAttachment(item)
	if err != nil {
		return 0, "", err
	}
	if att == 0 {
		att = item
	}
	_, ct, err := a.st.AttachmentPath(att)
	if err != nil {
		return 0, "", fmt.Errorf("%s", tr("没有可打开的附件"))
	}
	return att, ct, nil
}

func (a *App) openFile(item int64) {
	att, ct, err := a.itemAttachment(item)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.openAttachment(att, ct)
}

func (a *App) openFileFind(item int64, find string) {
	att, ct, err := a.itemAttachment(item)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.openAttachmentFind(att, ct, find)
}

func (a *App) openFileExternal(item int64) {
	att, _, err := a.itemAttachment(item)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.openExternal(att)
}

func (a *App) openExternal(att int64) {
	if a.openLinkedURL(att) {
		return
	}
	path, err := a.filePathOf(att)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	open := mygo.Shell.OpenPath
	if a.openPath != nil {
		open = a.openPath
	}
	if err := open(path); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) shots(dir string) {
	os.MkdirAll(dir, 0o755)
	time.Sleep(2500 * time.Millisecond)
	a.paintShot(filepath.Join(dir, "main.png"))
	a.win.Update(func() {
		if len(a.sig().items.Peek()) > 1 {
			a.selectItem(1)
		}
	})
	time.Sleep(700 * time.Millisecond)
	a.paintShot(filepath.Join(dir, "detail.png"))
	a.win.Update(func() {
		a.togglePanel()
		a.sig().query.Set("a")
		a.runSearch()
	})
	time.Sleep(1500 * time.Millisecond)
	if a.panel != nil {
		if png, err := a.panel.CapturePage(); err == nil {
			os.WriteFile(filepath.Join(dir, "quicksearch.png"), png, 0o644)
		}
	}
	if a.panel != nil {
		a.panel.Close()
	}
	a.win.Update(func() { a.openCommands() })
	time.Sleep(1500 * time.Millisecond)
	if a.panel != nil {
		if png, err := a.panel.CapturePage(); err == nil {
			os.WriteFile(filepath.Join(dir, "palette.png"), png, 0o644)
		}
		a.panel.Close()
	}
	a.win.Update(func() { a.openPlugins() })
	time.Sleep(1500 * time.Millisecond)
	if a.plugWin != nil {
		if png, err := a.plugWin.CapturePage(); err == nil {
			os.WriteFile(filepath.Join(dir, "plugins.png"), png, 0o644)
		}
	}
	if os.Getenv("GOTERO_SHOT_STAY") == "" {
		mygo.App.Quit()
	}
}

func elapsed() string { return time.Since(start).Round(time.Millisecond).String() }

func (a *App) paintShot(path string) {
	if png, err := a.win.CapturePage(); err == nil {
		os.WriteFile(path, png, 0o644)
	}
}
