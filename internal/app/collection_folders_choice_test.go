package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func (f *libFixture) collItemsByID(coll int64) []string {
	return f.query(`SELECT i.key AS v FROM collection_items ci JOIN items i ON i.id=ci.item WHERE ci.coll=? ORDER BY i.key`, coll)
}

func (f *libFixture) putInto(coll int64, keys ...string) {
	f.t.Helper()
	ids := make([]int64, 0, len(keys))
	for _, k := range keys {
		ids = append(ids, f.item[k])
	}
	if _, err := f.a.st.AddToCollection(coll, ids); err != nil {
		f.t.Fatal(err)
	}
	f.a.invalidateLibCache()
	f.a.reload()
	f.tt.Frame()
}

func (f *libFixture) rowPoint(name string, nth int) ui.Point {
	f.t.Helper()
	r := f.listedAt(name, nth)
	return ui.Point{X: r.X + 12, Y: r.Y + r.H/2}
}

func (f *libFixture) pressRow(mods ui.Modifiers, name string, nth int) {
	f.t.Helper()
	at := f.rowPoint(name, nth)
	f.tt.Press(at, mods)
	f.tt.Release(at)
	f.tt.Frame()
}

func (f *libFixture) dragRow(mods ui.Modifiers, name string, nth int, onto string) {
	f.t.Helper()
	from, to := f.rowPoint(name, nth), f.rowPoint(onto, 0)
	f.tt.Press(from, 0)
	f.tt.HoldModifiers(mods)
	for i := 1; i <= 6; i++ {
		f.tt.MoveTo(ui.Point{X: from.X, Y: from.Y + (to.Y-from.Y)*float32(i)/6})
	}
	f.tt.Release(to)
	f.tt.HoldModifiers(0)
	f.tt.Frame()
}

func (f *libFixture) removeChosen() {
	f.t.Helper()
	f.tt.Key(0, ui.KeyBackspace)
	f.tt.Frame()
	f.click("移除")
	f.tt.Frame()
}

func (f *libFixture) wantHeld(when string, coll int64, want ...string) {
	f.t.Helper()
	if got := f.collItemsByID(coll); !slices.Equal(got, want) {
		f.t.Errorf("%s: collection holds %v, want %v", when, got, want)
	}
}

func (f *libFixture) wantChosen(when string, want ...string) {
	f.t.Helper()
	if got := f.chosenKeys(); !slices.Equal(got, want) {
		f.t.Errorf("%s: chosen %v, want %v", when, got, want)
	}
}

func TestRemovingARangeInsideAFolderStaysInThatFolder(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	f.clickRow(arco, 0)
	f.pressRow(ui.Shift, cantos, 0)
	f.wantChosen("range", "ITEMAAAA", "ITEMCCCC")
	f.removeChosen()
	f.wantHeld("Posguerra", f.coll["POSGUE01"])
	f.wantHeld("Poesía", f.coll["POESIA01"], "ITEMCCCC")
}

func TestRemovingARangeOutsideAFolderLeavesTheFolderAlone(t *testing.T) {
	f := newFolderFixture(t)
	f.putInto(f.coll["POESIA01"], "ITEMDDDD")
	f.toggleFolder("Posguerra")
	f.wantListed("start", "Exilio", "Posguerra", "Generación 50", arco, cantos, cantos, discurso)
	f.clickRow(cantos, 0)
	f.clickRow(discurso, 0)
	f.pressRow(ui.Shift, cantos, 1)
	f.wantChosen("range", "ITEMCCCC", "ITEMDDDD")
	f.removeChosen()
	f.wantHeld("Posguerra", f.coll["POSGUE01"], "ITEMAAAA", "ITEMCCCC")
	f.wantHeld("Poesía", f.coll["POESIA01"])
	f.wantHeld("Exilio", f.coll["EXILIO"], "ITEMDDDD")
}

func TestRemovingAKeyboardRangeInsideAFolderStaysInThatFolder(t *testing.T) {
	f := newFolderFixture(t)
	f.putInto(f.coll["POSGUE01"], "ITEMDDDD")
	f.toggleFolder("Posguerra")
	f.wantListed("start", "Exilio", "Posguerra", "Generación 50", arco, cantos, discurso, cantos)
	f.clickRow(discurso, 0)
	f.keys(ui.KeyDown)
	f.keys(ui.KeyUp)
	f.wantChosen("before the range", "ITEMDDDD")
	f.tt.Key(ui.Shift, ui.KeyHome)
	f.tt.Frame()
	f.wantChosen("range", "ITEMAAAA", "ITEMCCCC", "ITEMDDDD")
	f.removeChosen()
	f.wantHeld("Posguerra", f.coll["POSGUE01"])
	f.wantHeld("Poesía", f.coll["POESIA01"], "ITEMCCCC")
}

func TestOpeningAnotherFolderKeepsWhichRowsAreChosen(t *testing.T) {
	f := newFolderFixture(t)
	f.putInto(f.coll["POSGUE01"], "ITEMDDDD")
	f.toggleFolder("Posguerra")
	f.clickRow(arco, 0)
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Frame()
	f.toggleFolder("Exilio")
	f.wantListed("both open", "Exilio", discurso, "Posguerra", "Generación 50", arco, cantos, discurso, cantos)
	f.removeChosen()
	f.wantHeld("Exilio", f.coll["EXILIO"], "ITEMDDDD")
	f.wantHeld("Posguerra", f.coll["POSGUE01"], "ITEMCCCC")
	f.wantHeld("Poesía", f.coll["POESIA01"])
}

func TestMovingARangeTakesItOutOfTheFolderItWasChosenIn(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	f.clickRow(arco, 0)
	f.pressRow(ui.Shift, cantos, 0)
	f.dragRow(ui.Shift, arco, 0, "Exilio")
	f.wantHeld("Exilio", f.coll["EXILIO"], "ITEMAAAA", "ITEMCCCC", "ITEMDDDD")
	f.wantHeld("Posguerra", f.coll["POSGUE01"])
	f.wantHeld("Poesía", f.coll["POESIA01"], "ITEMCCCC")
}

func TestMovingOntoAFolderThatAlreadyHasTheItem(t *testing.T) {
	f := newFolderFixture(t)
	f.putInto(f.coll["EXILIO"], "ITEMCCCC")
	f.toggleFolder("Posguerra")
	f.dragRow(0, cantos, 0, "Exilio")
	f.wantHeld("plain drag leaves Posguerra", f.coll["POSGUE01"], "ITEMAAAA", "ITEMCCCC")
	f.dragRow(ui.Shift, cantos, 0, "Exilio")
	f.wantHeld("Posguerra", f.coll["POSGUE01"], "ITEMAAAA")
	f.wantHeld("Exilio", f.coll["EXILIO"], "ITEMCCCC", "ITEMDDDD")
	f.wantHeld("Poesía", f.coll["POESIA01"], "ITEMCCCC")
}

func TestClearingASearchForgetsWhatTheFoldersHide(t *testing.T) {
	f := newFolderFixture(t)
	f.search("niebla")
	f.wantListed("searching", "Posguerra", "Generación 50", bajo, arco)
	f.clickRow(bajo, 0)
	f.pressRow(ui.Shift, arco, 0)
	f.wantChosen("range", "ITEMAAAA", "ITEMBBBB")
	f.search("")
	f.wantListed("cleared", "Exilio", "Posguerra", "Generación 50", arco, cantos, cantos)
	f.wantChosen("cleared", "ITEMAAAA")
}

func TestClearingASearchShowsTheRowThatWasChosen(t *testing.T) {
	f := newFolderFixture(t)
	f.search("Cantos")
	f.wantListed("searching", "Posguerra", cantos, cantos)
	f.clickRow(cantos, 0)
	f.search("")
	f.wantListed("cleared", "Exilio", "Posguerra", "Generación 50", arco, cantos, cantos)
	f.removeChosen()
	f.wantHeld("Posguerra", f.coll["POSGUE01"], "ITEMAAAA")
	f.wantHeld("Poesía", f.coll["POESIA01"], "ITEMCCCC")
}

func TestFoldingAwayAChosenCopyForgetsIt(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	f.clickRow(cantos, 0)
	f.toggleFolder("Posguerra")
	f.wantListed("folded", "Exilio", "Posguerra", cantos)
	f.wantChosen("folded")
}

func TestFirstDoubleClickOpensAnItemUnderFolders(t *testing.T) {
	for _, c := range []struct {
		name string
		nth  int
	}{{"only row", 0}, {"copy inside a folder", 0}, {"own row beside a copy", 1}} {
		t.Run(c.name, func(t *testing.T) {
			f := newFolderFixture(t)
			if c.name != "only row" {
				f.putInto(f.coll["POESIA01"], "ITEMAAAA")
			}
			f.toggleFolder("Posguerra")
			var opened []int64
			f.a.openNative = func(att int64) { opened = append(opened, att) }
			at := f.rowPoint(arco, c.nth)
			f.tt.ClickCount(at, 1)
			f.tt.ClickCount(at, 2)
			f.tt.Frame()
			if want := []int64{f.item["ATTAAAAA"]}; !slices.Equal(opened, want) {
				t.Errorf("opened %v, want %v", opened, want)
			}
		})
	}
}

func TestSeparateClicksOnACopyDoNotOpenIt(t *testing.T) {
	f := newFolderFixture(t)
	f.putInto(f.coll["POESIA01"], "ITEMAAAA")
	f.toggleFolder("Posguerra")
	opened := 0
	f.a.openNative = func(int64) { opened++ }
	at := f.rowPoint(arco, 0)
	f.tt.ClickCount(at, 1)
	f.tt.Advance(600 * time.Millisecond)
	f.tt.ClickCount(at, 1)
	if opened != 0 {
		t.Errorf("two separate clicks opened the item %d times", opened)
	}
}

func TestRightClickOnAFolderKeepsTheChoice(t *testing.T) {
	f := newFolderFixture(t)
	f.putInto(f.coll["POESIA01"], "ITEMDDDD")
	f.wantListed("start", "Exilio", "Posguerra", cantos, discurso)
	f.clickRow(discurso, 0)
	f.tt.RightClickAt(f.rowPoint("Posguerra", 0))
	f.tt.Frame()
	f.wantChosen("one chosen", "ITEMDDDD")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.pressRow(ui.Shift, cantos, 0)
	f.tt.RightClickAt(f.rowPoint("Exilio", 0))
	f.tt.Frame()
	f.wantChosen("two chosen", "ITEMCCCC", "ITEMDDDD")
}

func TestRightClickOnAnItemChoosesItUnlessItIsChosen(t *testing.T) {
	f := newFolderFixture(t)
	f.putInto(f.coll["POESIA01"], "ITEMAAAA", "ITEMDDDD")
	f.wantListed("start", "Exilio", "Posguerra", arco, cantos, discurso)
	f.clickRow(arco, 0)
	f.pressRow(ui.Shift, cantos, 0)
	f.tt.RightClickAt(f.rowPoint(arco, 0))
	f.tt.Frame()
	f.wantChosen("on a chosen row", "ITEMAAAA", "ITEMCCCC")
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.tt.RightClickAt(f.rowPoint(discurso, 0))
	f.tt.Frame()
	f.wantChosen("on another row", "ITEMDDDD")
}

func TestDraggingAFolderKeepsTheChoice(t *testing.T) {
	f := newFolderFixture(t)
	f.putInto(f.coll["POESIA01"], "ITEMDDDD")
	f.clickRow(discurso, 0)
	f.dragRow(0, "Exilio", 0, "Posguerra")
	if got := f.a.collParent(f.coll["EXILIO"]); got != f.coll["POSGUE01"] {
		t.Fatalf("Exilio sits under %d, want Posguerra", got)
	}
	f.wantChosen("after the drag", "ITEMDDDD")
}

func TestHomeSkipsAFolderToTheFirstItem(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Exilio")
	f.wantListed("start", "Exilio", discurso, "Posguerra", cantos)
	f.clickRow(cantos, 0)
	f.keys(ui.KeyHome)
	f.wantChosen("home", "ITEMDDDD")
}

func TestCollapsingAllFallsBackFromAnAttachmentToItsItem(t *testing.T) {
	f := newFolderFixture(t)
	f.putInto(f.coll["POESIA01"], "ITEMAAAA")
	f.a.expandAll()
	f.a.choose(f.item["ATTAAAAA"])
	f.tt.Frame()
	f.wantChosen("attachment", "ATTAAAAA")
	f.a.collapseAll()
	f.tt.Frame()
	f.wantListed("collapsed", "Exilio", "Posguerra", arco, cantos)
	f.wantChosen("collapsed", "ITEMAAAA")
}

func TestCollapsingAllWhileSearchingOnlyFoldsTheResults(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Exilio")
	f.search("niebla")
	f.wantListed("searching", "Posguerra", "Generación 50", bajo, arco)
	f.a.collapseAll()
	f.tt.Frame()
	f.wantListed("collapsed", "Posguerra")
	f.a.expandAll()
	f.tt.Frame()
	f.wantListed("expanded", "Posguerra", "Generación 50", bajo, arco)
	f.a.collapseAll()
	f.search("")
	f.wantListed("cleared", "Exilio", discurso, "Posguerra", cantos)
}

func TestListingASubtreeNamesEachItemOnce(t *testing.T) {
	f := newFolderFixture(t)
	rows, err := f.a.st.ListItemsRecursive(f.coll["POESIA01"], "title", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Title)
	}
	if want := []string{arco, bajo, cantos, discurso}; !slices.Equal(got, want) {
		t.Errorf("subtree lists %s, want %s", fmt.Sprint(got), fmt.Sprint(want))
	}
}
