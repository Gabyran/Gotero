package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"
	"gotero/internal/jrank"
	"gotero/internal/plugin"
	"gotero/internal/store"
)

const (
	z11WinApptestModeEnv = "GOTERO_Z11_APPTEST_MODE"
	z11WinApptestDirEnv  = "GOTERO_Z11_APPTEST_DIR"
)

func TestZ11WinReviewApptestHelper(t *testing.T) {
	mode := os.Getenv(z11WinApptestModeEnv)
	if mode == "" {
		return
	}
	dir := os.Getenv(z11WinApptestDirEnv)
	apptest.Install()

	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	cfg := filepath.Join(dir, "cfg")
	_ = os.MkdirAll(cfg, 0o755)
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatalf("plugin host: %v", err)
	}

	a := &App{
		dir:        dir,
		dirFixed:   true,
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
	a.openSettingsFn = a.openSettings
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return demoReaderFor(t, st, tab.key, 10, nil), nil
	}
	a.load()

	var helperErr error
	workerDone := make(chan struct{})
	mygo.App.SetName("gotero-z11-test")
	mygo.App.WhenReady(func() {
		mainGID := z11WinGoroutineID()
		a.ready()
		go func() {
			defer close(workerDone)
			defer mygo.App.Quit()
			time.Sleep(40 * time.Millisecond)

			switch mode {
			case "ready_restore":
				done := make(chan error, 1)
				mygo.RunOnMain(func() {
					apps := a.windows().apps
					if len(apps) != 2 {
						done <- fmt.Errorf("apps len = %d, want 2", len(apps))
						return
					}
					if apps[0].windowPtr() == nil || apps[1].windowPtr() == nil {
						done <- fmt.Errorf("real windows not mounted: w0=%v w1=%v", apps[0].windowPtr(), apps[1].windowPtr())
						return
					}
					apps[0].win.Close()
					done <- nil
				})
				if err := <-done; err != nil {
					helperErr = err
					return
				}
				time.Sleep(40 * time.Millisecond)

			case "search_close_crash":
				started := make(chan struct{})
				unblock := make(chan struct{})
				var sec *App
				readyCh := make(chan struct{})
				mygo.RunOnMain(func() {
					sec = a.openMainWindow(newWindowOptions{})
					sec.srch.findFn = func([]store.Condition, store.FindOptions) (*store.Result, error) {
						close(started)
						<-unblock
						return &store.Result{}, nil
					}
					sec.setQuickText("Dirac")
					sec.runFilter()
					close(readyCh)
				})
				<-readyCh
				<-started
				mygo.RunOnMain(func() {
					sec.win.Close()
				})
				close(unblock)
				time.Sleep(80 * time.Millisecond)

			case "closed_window_onui":
				var sec *App
				mygo.RunOnMain(func() {
					sec = a.openMainWindow(newWindowOptions{})
				})
				time.Sleep(20 * time.Millisecond)
				mygo.RunOnMain(func() {
					sec.win.Close()
				})
				ran := make(chan struct{})
				sec.onUI(func() {
					close(ran)
				})
				select {
				case <-ran:
				case <-time.After(800 * time.Millisecond):
					helperErr = fmt.Errorf("onUI callback from closed secondary window never ran on active window")
				}

			case "migrate_after_host_close":
				var sec *App
				mygo.RunOnMain(func() {
					a.startXPI()
					sec = a.openMainWindow(newWindowOptions{})
					sec.toggleColumn("ISSN")
					a.win.Close()
				})
				time.Sleep(30 * time.Millisecond)
				mygo.RunOnMain(func() {
					sec.openMigration()
				})
				time.Sleep(20 * time.Millisecond)
				if err := sec.detachForMigration(); err != nil {
					helperErr = fmt.Errorf("detachForMigration: %w", err)
					return
				}
				var detachedRunGID string
				a.runOnMain(func() {
					detachedRunGID = z11WinGoroutineID()
				})
				if err := sec.reopenAfterMigration(); err != nil {
					helperErr = fmt.Errorf("reopenAfterMigration: %w", err)
					return
				}
				done := make(chan error, 1)
				mygo.RunOnMain(func() {
					defer a.closeMigration()
					if detachedRunGID != mainGID {
						done <- fmt.Errorf("runOnMain while windows closed ran off main thread: got %s, want %s", detachedRunGID, mainGID)
						return
					}
					if a.windowPtr() == nil {
						done <- fmt.Errorf("expected reopened host windowPtr != nil")
						return
					}
					if a.conn == nil || a.ctrl == nil || a.xpi == nil {
						done <- fmt.Errorf("host services not restarted after migration: conn=%v ctrl=%v xpi=%v", a.conn != nil, a.ctrl != nil, a.xpi != nil)
						return
					}
					if !a.columnVisible("ISSN") {
						done <- fmt.Errorf("surviving secondary window conf ISSN lost after migration")
						return
					}
					done <- nil
				})
				if err := <-done; err != nil {
					helperErr = err
					return
				}
				time.Sleep(30 * time.Millisecond)
			}
		}()
	})
	if err := mygo.App.Run(); err != nil {
		t.Fatalf("App.Run: %v", err)
	}
	<-workerDone
	if helperErr != nil {
		t.Fatal(helperErr)
	}
}

func z11WinRunApptestSubprocess(t *testing.T, mode, dir string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestZ11WinReviewApptestHelper$", "-test.v")
	cmd.Env = append(os.Environ(),
		z11WinApptestModeEnv+"="+mode,
		z11WinApptestDirEnv+"="+dir,
		"GOTERO_SHOT_LIGHT=1",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("apptest subprocess (%s) failed: %v\noutput:\n%s", mode, err, string(out))
	}
}

func TestZ11WinReviewApptestReadyRestoreSearchCloseAndOnUI(t *testing.T) {
	t.Run("ready_restores_secondary_real_windows_and_keeps_tabs_on_host_close", func(t *testing.T) {
		env := z11WinNewEnv(t)
		a := env.a
		a.openTab(env.atts[0])
		b := a.openMainWindow(newWindowOptions{})
		b.toggleColumn("DOI")
		b.openTab(env.atts[1])
		a.saveWindowSession()
		a.windows().quitting = true
		a.eachWindow(func(w *App) { w.closeAllTabs() })
		_ = a.st.Close()

		z11WinRunApptestSubprocess(t, "ready_restore", env.dir)

		rApp, _, _ := z11WinOpenAppAt(t, env.dir)
		if len(rApp.tabs().list) != 1 || rApp.tabs().list[0].att != env.atts[1] || !rApp.columnVisible("DOI") {
			t.Fatalf("after closing first window in apptest, surviving secondary tabs/conf lost: tabs=%d DOI=%v", len(rApp.tabs().list), rApp.columnVisible("DOI"))
		}
	})

	t.Run("closing_secondary_window_during_inflight_search_does_not_crash", func(t *testing.T) {
		env := z11WinNewEnv(t)
		a := env.a
		a.windows().quitting = true
		a.closeAllTabs()
		_ = a.st.Close()

		z11WinRunApptestSubprocess(t, "search_close_crash", env.dir)
	})

	t.Run("closed_secondary_window_onui_dispatches_to_active_window", func(t *testing.T) {
		env := z11WinNewEnv(t)
		a := env.a
		a.windows().quitting = true
		a.closeAllTabs()
		_ = a.st.Close()

		z11WinRunApptestSubprocess(t, "closed_window_onui", env.dir)
	})

	t.Run("migrate_after_host_close_restarts_services_on_main_thread", func(t *testing.T) {
		env := z11WinNewEnv(t)
		a := env.a
		a.windows().quitting = true
		a.closeAllTabs()
		_ = a.st.Close()

		z11WinRunApptestSubprocess(t, "migrate_after_host_close", env.dir)
	})
}

func z11WinGoroutineID() string {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	fields := strings.Fields(string(buf[:n]))
	if len(fields) >= 2 {
		return fields[1]
	}
	return ""
}

func TestZ11WinReviewDirtySwitchPreservesLibraryTabSnapshots(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	b := a.openMainWindow(newWindowOptions{})

	alphaNav := fmt.Sprintf("coll:%d", env.colls["COLALPHA"])
	betaID := env.colls["COLBETA1"]
	betaNav := fmt.Sprintf("coll:%d", betaID)

	b.goNav(alphaNav)
	b.choose(env.items["BOOKAAA1"])
	b.setQuickText("Dirac")
	b.runFilter()

	t1 := b.openLibraryTab(libTabState{
		Nav:      betaNav,
		Query:    "Gibbs",
		Selected: env.items["BOOKBBB1"],
	})
	b.openTab(env.atts[0])

	b.selectTab(nil)
	b.selectTab(b.tabs().list[1])

	newID, err := a.st.CreateItem("book", betaID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetField(newID, "title", "Gibbs Modern Ensembles"); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(newID)

	b.selectTab(t1)
	if b.sig().nav.Peek() != betaNav || b.srch.text != "Gibbs" || b.sig().selID.Peek() != env.items["BOOKBBB1"] {
		t.Fatalf("dirty switch to extra lib tab clobbered snapshot: nav=%q query=%q sel=%d (want %q, Gibbs, %d)",
			b.sig().nav.Peek(), b.srch.text, b.sig().selID.Peek(), betaNav, env.items["BOOKBBB1"])
	}
	if len(b.sig().items.Peek()) != 2 {
		t.Fatalf("extra lib tab should also see newly added matching item: got %v", z11WinRowTitles(b))
	}

	b.selectTab(b.tabs().list[1])
	extraID, err := a.st.CreateItem("book", betaID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetField(extraID, "title", "Gibbs Chemical Potentials"); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(extraID)

	b.selectTab(t1)
	if b.sig().nav.Peek() != betaNav || b.srch.text != "Gibbs" || b.sig().selID.Peek() != env.items["BOOKBBB1"] {
		t.Fatalf("dirty switch back to same lib tab lost selection/filter: nav=%q query=%q sel=%d",
			b.sig().nav.Peek(), b.srch.text, b.sig().selID.Peek())
	}
	if len(b.sig().items.Peek()) != 3 {
		t.Fatalf("same lib tab should see 3 Gibbs items after refresh: got %v", z11WinRowTitles(b))
	}
}

func TestZ11WinReviewClosedHostForwardsOpenTabAndShowItemToActiveWindow(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	b := a.openMainWindow(newWindowOptions{Library: &libTabState{Nav: "lib"}})
	a.handleMainWindowClosed()

	a.openTabFind(env.atts[0], "")
	if len(a.tabs().list) != 0 {
		t.Fatalf("closed host must not open tabs onto itself: %d", len(a.tabs().list))
	}
	if len(b.tabs().list) != 1 || b.tabs().cur == nil || b.tabs().cur.att != env.atts[0] {
		t.Fatalf("openTabFind on closed host did not open in surviving window B: list=%d cur=%+v", len(b.tabs().list), b.tabs().cur)
	}

	a.openTabs([]int64{env.atts[1], env.atts[2]})
	if len(b.tabs().list) != 3 || len(a.tabs().list) != 0 {
		t.Fatalf("openTabs on closed host did not forward to surviving window B: b=%d a=%d", len(b.tabs().list), len(a.tabs().list))
	}

	a.showItemInLibrary(env.items["BOOKCCC1"])
	if b.tabs().cur != nil || b.sig().selID.Peek() != env.items["BOOKCCC1"] {
		t.Fatalf("showItemInLibrary on closed host did not show in surviving window B: cur=%v sel=%d", b.tabs().cur, b.sig().selID.Peek())
	}
}

func TestZ11WinReviewClosingLastTabOfNoHomeOnlyWindowClearsNoHomeInSession(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a

	a.openTab(env.atts[0])
	b := a.moveTabToNewWindow(a.tabs().list[0], nil)
	if !b.tabs().noHome {
		t.Fatal("expected popped-out window B to have noHome=true")
	}
	a.handleMainWindowClosed()
	b.closeTab(b.tabs().list[0])

	rApp, _, _ := z11WinOpenAppAt(t, env.dir)
	if rApp.tabs().noHome || !rApp.libraryViewActive() {
		t.Fatalf("restarted empty session must not keep noHome=true: noHome=%v active=%v", rApp.tabs().noHome, rApp.libraryViewActive())
	}

	rSec := rApp.openMainWindow(newWindowOptions{Library: &libTabState{Nav: "lib"}})
	before := len(rApp.sig().items.Peek())
	rSec.newItem("book")
	if got := len(rApp.sig().items.Peek()); got != before+1 {
		t.Fatalf("restarted main window did not receive cross-window refresh: got %d, want %d", got, before+1)
	}
}

func TestZ11WinReviewBatchCloseSeqNonReaderReopenAndCloseOthersFromExtraLib(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	alphaNav := fmt.Sprintf("coll:%d", env.colls["COLALPHA"])
	betaNav := fmt.Sprintf("coll:%d", env.colls["COLBETA1"])

	a.goNav(alphaNav)
	a.choose(env.items["BOOKAAA1"])

	libTab := a.openLibraryTab(libTabState{
		Nav:      betaNav,
		Query:    "Gibbs",
		Selected: env.items["BOOKBBB1"],
	})
	noteTab := &readerTab{
		key:   "note:77",
		title: "Note 77",
		kind:  tabNote,
		item:  77,
	}
	a.attachTab(noteTab, -1)
	a.selectTab(libTab)

	b := a.openMainWindow(newWindowOptions{})
	b.openTab(env.atts[2])
	(*env.created)[0].Close()

	a.closeOtherTabs(nil)
	if a.tabs().cur != nil || a.sig().nav.Peek() != alphaNav || a.sig().selID.Peek() != env.items["BOOKAAA1"] {
		t.Fatalf("closeOtherTabs(nil) while on extra lib tab failed to restore home snapshot: cur=%v nav=%q sel=%d",
			a.tabs().cur, a.sig().nav.Peek(), a.sig().selID.Peek())
	}

	a.reopenLastClosed()
	if len(a.windows().apps) != 1 {
		t.Fatalf("reopenLastClosed should restore later closeOtherTabs batch before earlier closed window: apps=%d", len(a.windows().apps))
	}
	if len(a.tabs().list) != 2 || a.tabs().list[0].kind != tabLibrary || a.tabs().list[1].kind != tabNote || a.tabs().list[1].item != 77 {
		t.Fatalf("undoing closeOtherTabs did not restore library and note tabs: list=%+v", a.tabs().list)
	}
	a.selectTab(a.tabs().list[0])
	if a.sig().nav.Peek() != betaNav || a.srch.text != "Gibbs" || a.sig().selID.Peek() != env.items["BOOKBBB1"] {
		t.Fatalf("restored extra library tab lost state: nav=%q query=%q sel=%d", a.sig().nav.Peek(), a.srch.text, a.sig().selID.Peek())
	}

	a.reopenLastClosed()
	if len(a.windows().apps) != 2 {
		t.Fatalf("second reopenLastClosed should restore closed window B: apps=%d", len(a.windows().apps))
	}
}

func TestZ11WinReviewNoMemLimitLeaseLeakAcrossPopoutAndWindowClose(t *testing.T) {
	orig := debug.SetMemoryLimit(-1)
	t.Cleanup(func() { debug.SetMemoryLimit(orig) })

	a, ids := tabsApp(t, 2)
	created := z11WinInstallFakeFactory(a)
	tt := newV1Tester(t, a.rootView, 1240, 800)
	a.openTab(ids[0])
	a.openTab(ids[1])
	wp3bSettle(tt, 4)

	a.popoutTab(a.tabs().list[1])
	wp3bSettle(tt, 4)
	if len(*created) != 1 {
		t.Fatalf("created = %d, want 1", len(*created))
	}
	a.closeAllTabs()

	if got := debug.SetMemoryLimit(-1); got != orig {
		t.Fatalf("memory limit leaked after popout and closeAllTabs: got %d, want %d", got, orig)
	}
}

func TestZ11WinReviewMigrationAfterHostCloseAndJRankBroadcast(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	a.jrank = jrank.NewService(&rankStubCache{}, rankStubLookup{}, nil)
	t.Cleanup(func() {
		if a.jrank != nil {
			a.jrank.Close()
		}
	})

	b := a.openMainWindow(newWindowOptions{})
	b.toggleColumn("journalRank")
	b.sort = "journalRank"
	b.jrankSortWait = true

	a.jrankChanged(true)
	if b.jrankSortWait {
		t.Fatal("jrankChanged(true) did not broadcast to secondary window B")
	}

	b.toggleColumn("ISSN")
	b.openTab(env.atts[0])
	a.handleMainWindowClosed()
	prevCreated := len(*env.created)

	if err := b.detachForMigration(); err != nil {
		t.Fatalf("detachForMigration from secondary window failed: %v", err)
	}
	if err := b.reopenAfterMigration(); err != nil {
		t.Fatalf("reopenAfterMigration from secondary window failed: %v", err)
	}

	if len(a.windows().apps) < 1 {
		t.Fatal("expected at least 1 live window after migration reopen")
	}
	live := a.activeApp()
	mw, w := live.mainWindowRef()
	if mw == nil && w == nil {
		t.Fatalf("reopened window after host-closed migration has no bound window (created=%d->%d)", prevCreated, len(*env.created))
	}
	if !live.columnVisible("ISSN") || len(live.tabs().list) != 1 || live.tabs().list[0].att != env.atts[0] {
		t.Fatalf("migration reopen lost surviving window conf/tabs: ISSN=%v tabs=%d", live.columnVisible("ISSN"), len(live.tabs().list))
	}
}
