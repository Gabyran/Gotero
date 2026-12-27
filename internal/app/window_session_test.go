package app

import (
	"fmt"
	"slices"
	"testing"

	"gotero/internal/store"
)

func TestZ11WinTabPinningOrderShortcutGuardAndRestartPersistence(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a

	if !a.tabPinned(nil) {
		t.Fatal("first window home tab must be pinned by default")
	}
	sec := a.openMainWindow(newWindowOptions{})
	if sec.tabPinned(nil) {
		t.Fatal("secondary window home tab must not be pinned by default")
	}
	(*env.created)[0].Close()

	a.openTab(env.atts[0])
	a.openTab(env.atts[1])
	a.openTab(env.atts[2])
	t1, t2, t3 := a.tabs().list[0], a.tabs().list[1], a.tabs().list[2]

	a.setTabPinned(t3, true)
	if !a.tabPinned(t3) {
		t.Fatal("t3 should be pinned")
	}
	if got := a.tabOrder(); !slices.Equal(got, []*readerTab{nil, t3, t1, t2}) {
		t.Fatalf("tabOrder after pinning t3 = %v, want [nil, t3, t1, t2]", got)
	}

	a.setTabPinned(nil, false)
	if a.tabPinned(nil) {
		t.Fatal("home tab should be unpinned")
	}
	if got := a.tabOrder(); !slices.Equal(got, []*readerTab{t3, nil, t1, t2}) {
		t.Fatalf("tabOrder after unpinning home = %v, want [t3, nil, t1, t2]", got)
	}

	a.requestCloseTab(t3, true)
	if a.tabIndex(t3) < 0 {
		t.Fatal("requestCloseTab(pinned, true) must not close pinned tab when tabs.closePinned is off")
	}

	if err := a.st.SetPref(prefTabsClosePinned, "true"); err != nil {
		t.Fatal(err)
	}
	a.requestCloseTab(t3, true)
	if a.tabIndex(t3) >= 0 {
		t.Fatal("requestCloseTab(pinned, true) should close pinned tab when tabs.closePinned is true")
	}

	a.setTabPinned(t2, true)
	a.saveWindowSession()

	rApp, _, _ := z11WinOpenAppAt(t, env.dir)
	if rApp.tabPinned(nil) {
		t.Fatal("unpinned home state did not persist across restart")
	}
	if len(rApp.tabs().list) != 2 || !rApp.tabPinned(rApp.tabs().list[0]) || rApp.tabPinned(rApp.tabs().list[1]) {
		t.Fatalf("restored pinned states mismatch: list=%d", len(rApp.tabs().list))
	}
	wantOrder := []*readerTab{rApp.tabs().list[0], nil, rApp.tabs().list[1]}
	if got := rApp.tabOrder(); !slices.Equal(got, wantOrder) {
		t.Fatalf("restored tabOrder = %v, want %v", got, wantOrder)
	}
}

func TestZ11WinMultiWindowSessionSaveRestoreQuittingLegacyAndRestoreOff(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	alphaNav := fmt.Sprintf("coll:%d", env.colls["COLALPHA"])
	betaNav := fmt.Sprintf("coll:%d", env.colls["COLBETA1"])
	gammaNav := fmt.Sprintf("coll:%d", env.colls["COLGAMMA"])

	a.goNav(alphaNav)
	a.choose(env.items["BOOKAAA1"])
	libTabA := a.openLibraryTab(libTabState{Nav: betaNav, Selected: env.items["BOOKBBB1"]})
	_ = libTabA
	a.openTab(env.atts[0])
	a.openTab(env.atts[1])

	b := a.openMainWindow(newWindowOptions{Library: &libTabState{Nav: gammaNav, Selected: env.items["BOOKCCC1"]}})
	b.toggleColumn("DOI")
	b.setQuickMode(store.ModeEverything)
	b.openTab(env.atts[2])
	libTabB := b.openLibraryTab(libTabState{Nav: "lib", Query: "Quantum", Selected: env.items["BOOKAAA2"]})
	_ = libTabB

	a.saveWindowSession()
	a.windows().quitting = true
	(*env.created)[0].Close()
	a.handleMainWindowClosed()

	r1, r1Created, _ := z11WinOpenAppAt(t, env.dir)
	if len(r1.windows().apps) != 2 {
		t.Fatalf("restored window count = %d, want 2", len(r1.windows().apps))
	}
	w1, w2 := r1.windows().apps[0], r1.windows().apps[1]
	if len(w1.tabs().list) != 3 || w1.tabs().cur == nil || w1.tabs().cur.att != env.atts[1] {
		t.Fatalf("w1 restored tabs=%d cur=%+v", len(w1.tabs().list), w1.tabs().cur)
	}
	if w1.tabs().list[0].kind != tabLibrary {
		t.Fatalf("w1 list[0].kind = %q, want lib", w1.tabs().list[0].kind)
	}
	w1.selectTab(w1.tabs().list[0])
	if w1.sig().nav.Peek() != betaNav || w1.sig().selID.Peek() != env.items["BOOKBBB1"] {
		t.Fatalf("w1 restored extra lib tab = nav:%q sel:%d", w1.sig().nav.Peek(), w1.sig().selID.Peek())
	}
	w1.selectTab(nil)
	if w1.sig().nav.Peek() != alphaNav || w1.sig().selID.Peek() != env.items["BOOKAAA1"] {
		t.Fatalf("w1 restored home tab = nav:%q sel:%d", w1.sig().nav.Peek(), w1.sig().selID.Peek())
	}

	if !w2.columnVisible("DOI") || w2.srch.mode != store.ModeEverything {
		t.Fatalf("w2 restored conf mismatch: DOI=%v mode=%q", w2.columnVisible("DOI"), w2.srch.mode)
	}
	if len(w2.tabs().list) != 2 || w2.tabs().cur == nil || w2.tabs().cur.kind != tabLibrary {
		t.Fatalf("w2 restored tabs=%d cur=%+v", len(w2.tabs().list), w2.tabs().cur)
	}
	if w2.sig().nav.Peek() != "lib" || w2.srch.text != "Quantum" || w2.sig().selID.Peek() != env.items["BOOKAAA2"] {
		t.Fatalf("w2 active lib tab state = nav:%q query:%q sel:%d", w2.sig().nav.Peek(), w2.srch.text, w2.sig().selID.Peek())
	}

	_ = r1.openMainWindow(newWindowOptions{})
	lastWin := (*r1Created)[len(*r1Created)-1]
	if lastWin.opts.StateKey != "main-2" {
		t.Fatalf("new window StateKey after restore = %q, want main-2 (never reuse main-1)", lastWin.opts.StateKey)
	}

	savedRaw := r1.st.Pref("windows.session", "")
	if savedRaw == "" {
		t.Fatal("expected non-empty windows.session")
	}
	if err := r1.st.SetPref(prefWindowsRestoreSession, "false"); err != nil {
		t.Fatal(err)
	}

	r2, _, _ := z11WinOpenAppAt(t, env.dir)
	if len(r2.windows().apps) != 1 || len(r2.tabs().list) != 0 || r2.tabs().cur != nil {
		t.Fatalf("restoreSession=false should open single clean library window: apps=%d tabs=%d cur=%v", len(r2.windows().apps), len(r2.tabs().list), r2.tabs().cur)
	}
	if got := r2.st.Pref("windows.session", ""); got != savedRaw {
		t.Fatalf("restoreSession=false must not delete saved windows.session: got %q, want %q", got, savedRaw)
	}

	if err := r2.st.SetPref(prefWindowsRestoreSession, "true"); err != nil {
		t.Fatal(err)
	}
	if err := r2.st.SetPref(tabSessionPref, `{"tabs":[{"key":"ATTZ1101"},{"key":"ATTZ1103"}],"cur":1}`); err != nil {
		t.Fatal(err)
	}
	if err := r2.st.SetPref("windows.session", ""); err != nil {
		t.Fatal(err)
	}

	r3, _, _ := z11WinOpenAppAt(t, env.dir)
	if len(r3.windows().apps) != 1 || len(r3.tabs().list) != 2 || r3.tabs().cur == nil || r3.tabs().cur.att != env.atts[2] {
		t.Fatalf("legacy reader.tabs restore failed: apps=%d tabs=%d cur=%+v", len(r3.windows().apps), len(r3.tabs().list), r3.tabs().cur)
	}
	if !r3.tabPinned(nil) {
		t.Fatal("legacy reader.tabs should default homePinned=true on first window")
	}

	secOnly := r3.openMainWindow(newWindowOptions{})
	secOnly.toggleColumn("ISSN")
	r3.handleMainWindowClosed()

	r4, _, _ := z11WinOpenAppAt(t, env.dir)
	if len(r4.windows().apps) != 1 || !r4.columnVisible("ISSN") {
		t.Fatalf("MainConf from surviving secondary window was not restored: apps=%d ISSN=%v", len(r4.windows().apps), r4.columnVisible("ISSN"))
	}
}

func TestZ11WinReopenLastClosedOrdersTabsAndWindowsBySeq(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a

	a.openTab(env.atts[0])
	a.openTab(env.atts[1])

	b := a.openMainWindow(newWindowOptions{})
	b.toggleColumn("ISSN")
	b.openTab(env.atts[2])

	a.closeTab(a.tabs().list[1])
	(*env.created)[0].Close()

	if len(a.windows().apps) != 1 || len(a.tabs().list) != 1 {
		t.Fatalf("pre-reopen state: apps=%d tabs=%d", len(a.windows().apps), len(a.tabs().list))
	}
	if a.lastClosedWindowSeq() <= a.tabs().closed[len(a.tabs().closed)-1].seq {
		t.Fatalf("expected closed window seq (%d) > closed tab seq (%d)", a.lastClosedWindowSeq(), a.tabs().closed[len(a.tabs().closed)-1].seq)
	}

	a.reopenLastClosed()
	if len(a.windows().apps) != 2 {
		t.Fatalf("first reopenLastClosed should restore later-closed window B: apps=%d", len(a.windows().apps))
	}
	bRestored := a.windows().apps[1]
	if !bRestored.columnVisible("ISSN") || len(bRestored.tabs().list) != 1 || bRestored.tabs().list[0].att != env.atts[2] {
		t.Fatalf("reopened window B mismatch: ISSN=%v tabs=%d", bRestored.columnVisible("ISSN"), len(bRestored.tabs().list))
	}
	if len(a.tabs().list) != 1 {
		t.Fatalf("first reopenLastClosed should not yet restore A's earlier-closed tab: tabs=%d", len(a.tabs().list))
	}

	a.reopenLastClosed()
	if len(a.tabs().list) != 2 || a.tabs().list[1].att != env.atts[1] {
		t.Fatalf("second reopenLastClosed should restore A's closed tab: tabs=%d", len(a.tabs().list))
	}

	(*env.created)[len(*env.created)-1].Close()
	a.closeTab(a.tabs().list[0])
	if len(a.windows().apps) != 1 || len(a.tabs().list) != 1 {
		t.Fatalf("reverse-order close setup failed: apps=%d tabs=%d", len(a.windows().apps), len(a.tabs().list))
	}

	a.reopenLastClosed()
	if len(a.windows().apps) != 1 || len(a.tabs().list) != 2 {
		t.Fatalf("reverse first reopenLastClosed should restore later-closed tab first: apps=%d tabs=%d", len(a.windows().apps), len(a.tabs().list))
	}

	a.reopenLastClosed()
	if len(a.windows().apps) != 2 {
		t.Fatalf("reverse second reopenLastClosed should restore earlier-closed window: apps=%d", len(a.windows().apps))
	}
}
