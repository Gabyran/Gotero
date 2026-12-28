package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"gotero/internal/citations"
	"gotero/internal/jrank"
	"gotero/internal/platform"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

type z11WinLibEnv struct {
	dir     string
	a       *App
	created *[]*z11WinFakeMainWin
	hostWin *z11WinFakeMainWin
	colls   map[string]int64
	items   map[string]int64
	atts    []int64
}

func z11WinNewEnv(t *testing.T) *z11WinLibEnv {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 1)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := st.PutObject(ctx, testLib, typ, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put(sync.TypeCollection, "COLALPHA", map[string]any{"name": "Alpha", "parentCollection": false})
	put(sync.TypeCollection, "COLBETA1", map[string]any{"name": "Beta", "parentCollection": false})
	put(sync.TypeCollection, "COLGAMMA", map[string]any{"name": "Gamma", "parentCollection": false})

	seedBooks := []struct {
		key, title, last, date string
		colls                  []any
		tags                   []any
	}{
		{
			key: "BOOKAAA1", title: "Quantum Mechanics Primer", last: "Dirac", date: "1930",
			colls: []any{"COLALPHA"},
			tags:  []any{map[string]any{"tag": "physics"}, map[string]any{"tag": "classic"}},
		},
		{
			key: "BOOKAAA2", title: "Quantum Electrodynamics", last: "Feynman", date: "1965",
			colls: []any{"COLALPHA"},
			tags:  []any{map[string]any{"tag": "physics"}},
		},
		{
			key: "BOOKBBB1", title: "Statistical Thermodynamics", last: "Gibbs", date: "1902",
			colls: []any{"COLBETA1"},
			tags:  []any{map[string]any{"tag": "thermo"}},
		},
		{
			key: "BOOKCCC1", title: "General Relativity Notes", last: "Hilbert", date: "1915",
			colls: []any{"COLGAMMA"},
			tags:  []any{map[string]any{"tag": "gravity"}},
		},
	}
	for i, b := range seedBooks {
		put(sync.TypeItem, b.key, map[string]any{
			"itemType":     "book",
			"title":        b.title,
			"date":         b.date,
			"creators":     []any{map[string]any{"creatorType": "author", "lastName": b.last, "firstName": "A"}},
			"collections":  b.colls,
			"tags":         b.tags,
			"extra":        "fulltextonlytoken" + fmt.Sprint(i+1),
			"dateAdded":    "2025-01-01 00:00:00",
			"dateModified": "2025-01-01 00:00:00",
		})
		attKey := fmt.Sprintf("ATTZ110%d", i+1)
		fname := fmt.Sprintf("paper%d.pdf", i+1)
		put(sync.TypeItem, attKey, map[string]any{
			"itemType":    "attachment",
			"parentItem":  b.key,
			"linkMode":    "imported_file",
			"title":       fname,
			"contentType": "application/pdf",
			"filename":    fname,
		})
		attPath := filepath.Join(dir, "storage", attKey, fname)
		if err := os.MkdirAll(filepath.Dir(attPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(attPath, []byte("%PDF-1.4"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()

	env := &z11WinLibEnv{dir: dir}
	env.a, env.created, env.hostWin = z11WinOpenAppAt(t, dir)
	env.colls = map[string]int64{}
	env.items = map[string]int64{}
	r, err := env.a.st.Query(`SELECT id, key FROM collections`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		env.colls[r.Str("key")] = r.Int("id")
	}
	r, err = env.a.st.Query(`SELECT id, key FROM items`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		env.items[r.Str("key")] = r.Int("id")
	}
	for i := 1; i <= 4; i++ {
		env.atts = append(env.atts, env.items[fmt.Sprintf("ATTZ110%d", i)])
	}
	return env
}

func z11WinOpenAppAt(t *testing.T, dir string) (*App, *[]*z11WinFakeMainWin, *z11WinFakeMainWin) {
	t.Helper()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{
		dir:        dir,
		st:         st,
		sort:       "title",
		sel:        -1,
		row:        -1,
		hitSel:     -1,
		cmdSel:     -1,
		plugins:    host,
		ocrJobs:    map[string]*ocrJob{},
		pdf2zhJobs: map[string]*pdf2zhJob{},
	}
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return demoReaderFor(t, st, tab.key, 15, nil), nil
	}
	created := z11WinInstallFakeFactory(a)
	hostWin := &z11WinFakeMainWin{
		opts:  mygo.WindowOptions{Title: "Gotero", Width: 1240, Height: 780, StateKey: "main"},
		title: "Gotero",
	}
	hostWin.OnFocus(func() { a.windows().active.Store(a) })
	hostWin.OnClosed(func() { a.handleMainWindowClosed() })
	t.Cleanup(func() {
		a.windows().quitting = true
		a.eachWindow(func(w *App) {
			w.closeAllTabs()
		})
		if a.st != nil && a.st != st {
			_ = a.st.Close()
		}
	})
	a.load()
	return a, created, hostWin
}

func z11WinRowTitles(a *App) []string {
	rows := a.sig().items.Peek()
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Title)
	}
	return out
}

func TestZ11WinForkSharesServicesAndSignalsWithoutCopyingState(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	a.jrank = jrank.NewService(&rankStubCache{}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.cited = citations.NewService(a.st, &citedStub{}, nil)
	t.Cleanup(a.cited.Close)
	a.startAutoBib()
	t.Cleanup(a.stopAutoBib)
	a.startXPI()
	t.Cleanup(a.stopXPI)
	_ = a.noteHub()
	a.ocrJobs["k1"] = &ocrJob{key: "k1"}
	a.pdf2zhJobs["p1"] = &pdf2zhJob{key: "p1"}

	b := a.forkWindow("1")
	if b.hostApp() != a || a.hostApp() != a {
		t.Fatalf("hostApp mismatch: a=%p b=%p", a.hostApp(), b.hostApp())
	}
	if b.st != a.st || b.plugins != a.plugins || b.xpi != a.xpi || b.jrank != a.jrank || b.cited != a.cited || b.autobib != a.autobib || b.nhub != a.nhub {
		t.Fatal("shared service pointers not preserved on forked window")
	}
	if b.ocrJobs["k1"] == nil || b.pdf2zhJobs["p1"] == nil {
		t.Fatal("shared job maps not shared with forked window")
	}

	as, bs := a.sig(), b.sig()
	if as.langRev != bs.langRev || as.lookRev != bs.lookRev || as.prefsRev != bs.prefsRev || as.updateRev != bs.updateRev || as.connMsg != bs.connMsg {
		t.Fatal("shared signals must share exact Signal pointers")
	}
	if as.nav == bs.nav || as.cur == bs.cur || as.items == bs.items || as.selID == bs.selID || as.detail == bs.detail || as.status == bs.status {
		t.Fatal("per-window signals must be distinct pointers")
	}
	if a.lv() == b.lv() || a.tabs() == b.tabs() {
		t.Fatal("per-window libView and readerTabs must be distinct")
	}
}

func TestZ11WinInheritsConfigAndIsolatesCollectionSearchAndLiveRefresh(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a

	a.toggleColumn("DOI")
	a.setLayoutStacked(true)
	a.setQuickMode(store.ModeFields)
	alphaNav := fmt.Sprintf("coll:%d", env.colls["COLALPHA"])
	a.goNav(alphaNav)

	b := a.openMainWindow(newWindowOptions{})
	if len(a.windows().apps) != 2 {
		t.Fatalf("apps = %d, want 2", len(a.windows().apps))
	}
	if !b.columnVisible("DOI") || !b.layout.stacked || b.srch.mode != store.ModeFields {
		t.Fatalf("B did not inherit A config: DOI=%v stacked=%v mode=%q", b.columnVisible("DOI"), b.layout.stacked, b.srch.mode)
	}
	if b.sig().nav.Peek() != alphaNav {
		t.Fatalf("B initial nav = %q, want %q", b.sig().nav.Peek(), alphaNav)
	}

	globalColsBefore := a.st.Pref(colsPref, "")
	globalModeBefore := a.st.Pref("search.quicksearchMode", "")
	globalLayoutBefore := a.st.Pref(prefLayoutMode, "")

	b.toggleColumn("DOI")
	b.toggleColumn("publisher")
	b.setLayoutStacked(false)
	b.setQuickMode(store.ModeTitleCreatorYear)

	if !a.columnVisible("DOI") || a.columnVisible("publisher") || !a.layout.stacked || a.srch.mode != store.ModeFields {
		t.Fatalf("B mutated A state: DOI=%v pub=%v stacked=%v mode=%q", a.columnVisible("DOI"), a.columnVisible("publisher"), a.layout.stacked, a.srch.mode)
	}
	if a.st.Pref(colsPref, "") != globalColsBefore || a.st.Pref("search.quicksearchMode", "") != globalModeBefore || a.st.Pref(prefLayoutMode, "") != globalLayoutBefore {
		t.Fatalf("B mutated global prefs: cols=%q mode=%q layout=%q", a.st.Pref(colsPref, ""), a.st.Pref("search.quicksearchMode", ""), a.st.Pref(prefLayoutMode, ""))
	}

	betaNav := fmt.Sprintf("coll:%d", env.colls["COLBETA1"])
	b.goNav(betaNav)
	a.setQuickText("Feynman")
	a.runFilter()
	b.setQuickText("Gibbs")
	b.runFilter()

	if !slices.Equal(z11WinRowTitles(a), []string{"Quantum Electrodynamics"}) {
		t.Fatalf("A filtered rows = %v, want [Quantum Electrodynamics]", z11WinRowTitles(a))
	}
	if !slices.Equal(z11WinRowTitles(b), []string{"Statistical Thermodynamics"}) {
		t.Fatalf("B filtered rows = %v, want [Statistical Thermodynamics]", z11WinRowTitles(b))
	}

	a.goNav("lib")
	b.goNav("lib")
	c := a.openMainWindow(newWindowOptions{Library: &libTabState{Nav: "lib"}})
	c.openTab(env.atts[0])
	if c.libraryViewActive() {
		t.Fatal("C should not have libraryViewActive while viewing PDF reader tab")
	}
	cCountBefore := len(c.sig().items.Peek())

	a.newItem("book")
	if len(b.sig().items.Peek()) != cCountBefore+1 {
		t.Fatalf("B in library view did not immediately see new item: got %d, want %d", len(b.sig().items.Peek()), cCountBefore+1)
	}
	if len(c.sig().items.Peek()) != cCountBefore {
		t.Fatalf("C in reader view should defer library refresh until switching back: got %d, want %d", len(c.sig().items.Peek()), cCountBefore)
	}
	c.selectTab(nil)
	if len(c.sig().items.Peek()) != cCountBefore+1 {
		t.Fatalf("C switching back to library did not refresh: got %d, want %d", len(c.sig().items.Peek()), cCountBefore+1)
	}
}

func TestZ11WinHostSurvivalRoutesStatusAndURIToAliveWindow(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	b := a.openMainWindow(newWindowOptions{Library: &libTabState{Nav: "lib"}})
	if len(a.windows().apps) != 2 {
		t.Fatalf("apps = %d, want 2", len(a.windows().apps))
	}

	a.handleMainWindowClosed()
	if len(a.windows().apps) != 1 || a.windows().apps[0] != b {
		t.Fatalf("after closing first window, apps = %v, want [b]", a.windows().apps)
	}
	if a.hostApp() != a || b.hostApp() != a {
		t.Fatal("hostApp must remain original host without destroying shared services")
	}
	if a.activeApp() != b {
		t.Fatalf("activeApp = %p, want %p", a.activeApp(), b)
	}

	a.setStatus("同步已完成")
	drainV1UI(a)
	if got := b.sig().status.Peek(); got != "同步已完成" {
		t.Fatalf("surviving window status = %q, want 同步已完成", got)
	}

	if err := a.HandleURI("zotero://select/library/items/BOOKBBB1"); err != nil {
		t.Fatalf("HandleURI on closed host failed: %v", err)
	}
	if got := b.sig().selID.Peek(); got != env.items["BOOKBBB1"] {
		t.Fatalf("surviving window selID = %d, want %d", got, env.items["BOOKBBB1"])
	}
}

func TestZ11WinWordReaderTabPagesScansAllWindowsPreferringActiveCur(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	b := a.openMainWindow(newWindowOptions{})

	a.openTab(env.atts[0])
	a.tabs().cur.r.openPage = 3
	b.openTab(env.atts[1])
	b.tabs().cur.r.openPage = 8
	(*env.created)[0].Focus()

	all := a.allTabs()
	if len(all) != 2 {
		t.Fatalf("allTabs len = %d, want 2", len(all))
	}

	pages := a.wordReaderTabPages()
	if got := pages[env.items["BOOKAAA1"]]; got != "4" {
		t.Fatalf("page for BOOKAAA1 (window A) = %q, want 4", got)
	}
	if got := pages[env.items["BOOKAAA2"]]; got != "9" {
		t.Fatalf("page for BOOKAAA2 (window B) = %q, want 9", got)
	}
}

func TestZ11WinCollectionContextMenuOpensTabOrWindowWithoutChangingSelection(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	betaNav := fmt.Sprintf("coll:%d", env.colls["COLBETA1"])
	alphaNav := fmt.Sprintf("coll:%d", env.colls["COLALPHA"])
	a.goNav(betaNav)

	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 4)

	if err := tt.RightClick("Alpha"); err != nil {
		t.Fatalf("right click Alpha: %v", err)
	}
	wp3bSettle(tt, 2)
	if got := a.sig().nav.Peek(); got != betaNav {
		t.Fatalf("right click changed current nav to %q, want %q", got, betaNav)
	}
	if !tt.HasText("在新标签页中打开") || !tt.HasText("在新窗口中打开") {
		t.Fatalf("collection menu missing open entries: %v", tt.Texts())
	}

	if err := tt.Click("在新窗口中打开"); err != nil {
		t.Fatalf("click 在新窗口中打开: %v", err)
	}
	wp3bSettle(tt, 3)
	if len(a.windows().apps) != 2 {
		t.Fatalf("apps = %d, want 2", len(a.windows().apps))
	}
	b := a.windows().apps[1]
	if b.sig().nav.Peek() != alphaNav {
		t.Fatalf("new window nav = %q, want %q", b.sig().nav.Peek(), alphaNav)
	}
	if a.sig().nav.Peek() != betaNav {
		t.Fatalf("opening collection in new window changed source window nav to %q, want %q", a.sig().nav.Peek(), betaNav)
	}

	if err := tt.RightClick("Alpha"); err != nil {
		t.Fatalf("right click Alpha second time: %v", err)
	}
	wp3bSettle(tt, 2)
	if err := tt.Click("在新标签页中打开"); err != nil {
		t.Fatalf("click 在新标签页中打开: %v", err)
	}
	wp3bSettle(tt, 3)
	if len(a.tabs().list) != 1 || a.tabs().cur != a.tabs().list[0] || a.tabs().cur.kind != tabLibrary {
		t.Fatalf("expected active new library tab, got list=%d cur=%+v", len(a.tabs().list), a.tabs().cur)
	}
	if a.sig().nav.Peek() != alphaNav {
		t.Fatalf("new library tab nav = %q, want %q", a.sig().nav.Peek(), alphaNav)
	}

	a.selectTab(nil)
	wp3bSettle(tt, 2)
	if a.sig().nav.Peek() != betaNav {
		t.Fatalf("home library tab lost its original selection: got %q, want %q", a.sig().nav.Peek(), betaNav)
	}
}

func TestZ11WinFileMenuShortcutsAndMacFocusMenuBar(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	a.menuOS = platform.Darwin
	var macMenus []*mygo.Menu
	var macOwner []*App
	a.setAppMenuFn = func(m *mygo.Menu) {
		macMenus = append(macMenus, m)
		macOwner = append(macOwner, a)
	}

	items := a.fileMenuItems()
	newWin := menuByLabel(items, "新建窗口")
	newTab := menuByLabel(items, "新建文库标签页")
	if newWin == nil || newWin.Accelerator != "CmdOrCtrl+N" {
		t.Fatalf("新建窗口 menu item = %+v", newWin)
	}
	if newTab == nil || newTab.Accelerator != "CmdOrCtrl+T" {
		t.Fatalf("新建文库标签页 menu item = %+v", newTab)
	}

	b := a.openMainWindow(newWindowOptions{})
	var bMenus int
	b.setAppMenuFn = func(m *mygo.Menu) {
		bMenus++
		macMenus = append(macMenus, m)
		macOwner = append(macOwner, b)
	}
	(*env.created)[0].Focus()
	if a.activeApp() != b {
		t.Fatalf("activeApp after focusing B = %p, want %p", a.activeApp(), b)
	}
	if bMenus == 0 {
		t.Fatal("focusing B on macOS should rebuild and attach B's menu bar")
	}

	a.openTab(env.atts[0])
	a.setAppMenuFn = nil
	prevRebuild := rebuildAppMenuBarFn
	t.Cleanup(func() { rebuildAppMenuBarFn = prevRebuild })
	rebuiltFor := []*App{}
	rebuildAppMenuBarFn = func(x *App) {
		rebuiltFor = append(rebuiltFor, x)
	}
	a.windows().active.Store(b)
	a.menuBar = mygo.NewMenu(a.menuBarItems())
	z11ReaderSeedPDFAnnot(t, a.tabs().cur.r, "Z11WIN01", "#ff6666", "初始")
	a.syncEditMenu()
	if slices.Contains(rebuiltFor, a) {
		t.Fatal("inactive window syncEditMenu must not rebuild global macOS menuBar")
	}

	a.windows().active.Store(a)
	a.syncEditMenu()
	if !slices.Contains(rebuiltFor, a) {
		t.Fatal("active window syncEditMenu should rebuild macOS menuBar when undo mode changes")
	}
}
