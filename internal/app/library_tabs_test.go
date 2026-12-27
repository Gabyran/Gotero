package app

import (
	"fmt"
	"slices"
	"testing"
)

func TestZ11WinMultipleLibraryTabsRoundTripWithoutRemountingLibraryView(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 4)

	initialTable := a.lv().table
	if initialTable == nil {
		t.Fatal("expected library table to be mounted")
	}

	alphaNav := fmt.Sprintf("coll:%d", env.colls["COLALPHA"])
	betaNav := fmt.Sprintf("coll:%d", env.colls["COLBETA1"])

	a.goNav(alphaNav)
	a.choose(env.items["BOOKAAA2"])
	a.setQuickText("Feynman")
	a.runFilter()
	wp3bSettle(tt, 2)

	t1 := a.openLibraryTab(libTabState{
		Nav:      betaNav,
		Query:    "Gibbs",
		Selected: env.items["BOOKBBB1"],
	})
	wp3bSettle(tt, 3)
	if a.lv().table != initialTable {
		t.Fatal("opening extra library tab remounted library table")
	}
	if a.tabs().cur != t1 || a.libraryTabTitle(t1) != "Beta" {
		t.Fatalf("t1 cur=%v title=%q, want Beta", a.tabs().cur, a.libraryTabTitle(t1))
	}
	if a.sig().nav.Peek() != betaNav || a.srch.text != "Gibbs" || a.sig().selID.Peek() != env.items["BOOKBBB1"] {
		t.Fatalf("t1 state mismatch: nav=%q query=%q sel=%d", a.sig().nav.Peek(), a.srch.text, a.sig().selID.Peek())
	}

	t2 := a.openLibraryTab(libTabState{
		Nav:      "lib",
		Tags:     []string{"physics"},
		Selected: env.items["BOOKAAA1"],
	})
	wp3bSettle(tt, 3)
	if a.lv().table != initialTable {
		t.Fatal("opening second library tab remounted library table")
	}
	if !slices.Equal(z11WinRowTitles(a), []string{"Quantum Electrodynamics", "Quantum Mechanics Primer"}) {
		t.Fatalf("t2 tag-filtered rows = %v", z11WinRowTitles(a))
	}
	if a.sig().selID.Peek() != env.items["BOOKAAA1"] {
		t.Fatalf("t2 selID = %d, want %d", a.sig().selID.Peek(), env.items["BOOKAAA1"])
	}

	a.selectTab(nil)
	wp3bSettle(tt, 3)
	if a.lv().table != initialTable {
		t.Fatal("switching back to home library tab remounted library table")
	}
	if a.sig().nav.Peek() != alphaNav || a.srch.text != "Feynman" || a.sig().selID.Peek() != env.items["BOOKAAA2"] {
		t.Fatalf("home state not restored: nav=%q query=%q sel=%d", a.sig().nav.Peek(), a.srch.text, a.sig().selID.Peek())
	}
	if !slices.Equal(z11WinRowTitles(a), []string{"Quantum Electrodynamics"}) {
		t.Fatalf("home filtered rows = %v", z11WinRowTitles(a))
	}

	a.selectTab(t1)
	wp3bSettle(tt, 3)
	if a.lv().table != initialTable {
		t.Fatal("switching to t1 remounted library table")
	}
	if a.sig().nav.Peek() != betaNav || a.srch.text != "Gibbs" || a.sig().selID.Peek() != env.items["BOOKBBB1"] {
		t.Fatalf("t1 roundtrip state mismatch: nav=%q query=%q sel=%d", a.sig().nav.Peek(), a.srch.text, a.sig().selID.Peek())
	}

	a.selectTab(t2)
	wp3bSettle(tt, 3)
	snap2 := a.captureLibrary()
	if snap2.Nav != "lib" || !slices.Equal(snap2.Tags, []string{"physics"}) || snap2.Selected != env.items["BOOKAAA1"] {
		t.Fatalf("t2 roundtrip capture = %+v", snap2)
	}
}

func TestZ11WinDuplicateLibraryTabIsIndependent(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	alphaNav := fmt.Sprintf("coll:%d", env.colls["COLALPHA"])
	gammaNav := fmt.Sprintf("coll:%d", env.colls["COLGAMMA"])

	orig := a.openLibraryTab(libTabState{
		Nav:      alphaNav,
		Query:    "Dirac",
		Tags:     []string{"classic"},
		Selected: env.items["BOOKAAA1"],
	})
	dup := a.duplicateLibraryTab(orig)
	if dup == nil || dup == orig || dup.kind != tabLibrary {
		t.Fatalf("unexpected duplicate tab: %+v", dup)
	}

	a.goNav(gammaNav)
	a.choose(env.items["BOOKCCC1"])
	a.setQuickText("Hilbert")
	a.srch.tags = map[string]bool{"gravity": true}
	a.runFilter()

	a.selectTab(orig)
	got := a.captureLibrary()
	if got.Nav != alphaNav || got.Query != "Dirac" || !slices.Equal(got.Tags, []string{"classic"}) || got.Selected != env.items["BOOKAAA1"] {
		t.Fatalf("modifying duplicate corrupted original tab: %+v", got)
	}
}

func TestZ11WinDeletedCollectionFallsBackToMyLibrary(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	gammaID := env.colls["COLGAMMA"]
	gammaNav := fmt.Sprintf("coll:%d", gammaID)

	libTab := a.openLibraryTab(libTabState{Nav: gammaNav, Selected: env.items["BOOKCCC1"]})
	if a.libraryTabTitle(libTab) != "Gamma" {
		t.Fatalf("initial libraryTabTitle = %q, want Gamma", a.libraryTabTitle(libTab))
	}

	a.selectTab(nil)
	if err := a.st.DeleteCollection(gammaID, false); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)

	a.selectTab(libTab)
	if a.sig().nav.Peek() != "lib" || a.sig().cur.Peek().name != tr(libName) {
		t.Fatalf("deleted collection did not fall back to My Library: nav=%q cur=%+v", a.sig().nav.Peek(), a.sig().cur.Peek())
	}
	if a.libraryTabTitle(libTab) != tr(libName) {
		t.Fatalf("libraryTabTitle after collection delete = %q, want %q", a.libraryTabTitle(libTab), tr(libName))
	}
}

func TestZ11WinShowItemInLibraryRebuildsClosedHomeTab(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a

	a.openTab(env.atts[0])
	a.setTabPinned(nil, false)
	a.requestCloseTab(nil, false)
	if !a.tabs().noHome {
		t.Fatal("expected home library tab to be closed (noHome=true)")
	}

	target := env.items["BOOKBBB1"]
	a.showItemInLibrary(target)
	if a.tabs().noHome {
		t.Fatal("showItemInLibrary should rebuild closed home library tab")
	}
	if a.tabs().cur != nil || !a.libraryViewActive() {
		t.Fatalf("expected active home library tab after showItemInLibrary: cur=%v active=%v", a.tabs().cur, a.libraryViewActive())
	}
	if got := a.sig().selID.Peek(); got != target {
		t.Fatalf("selected item = %d, want %d", got, target)
	}
}
