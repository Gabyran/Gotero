package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func (f *libFixture) wantLit(when, name string, nth int) {
	f.t.Helper()
	at := f.rowPoint(name, nth)
	lit := 0
	on := false
	for _, in := range f.tt.AccessAll() {
		b := in.Bounds
		if !in.Selected || b.X < 200 || b.Y < 74 || b.H <= 0 || b.H > 40 {
			continue
		}
		lit++
		on = on || b.Y <= at.Y && at.Y < b.Y+b.H
	}
	if lit != 1 || !on {
		f.t.Errorf("%s: %d rows lit, %s #%d lit=%v; want only that row", when, lit, name, nth, on)
	}
}

func (f *libFixture) rightClickRow(name string, nth int) {
	f.t.Helper()
	f.tt.RightClickAt(f.rowPoint(name, nth))
	f.tt.Frame()
}

func (f *libFixture) dragRowNowhere(name string, nth int) {
	f.t.Helper()
	rows := f.listed()
	from, last := f.rowPoint(name, nth), rows[len(rows)-1].at
	f.tt.Press(from, 0)
	for i := 1; i <= 6; i++ {
		f.tt.MoveTo(ui.Point{X: from.X, Y: from.Y + (last.Y+120-from.Y)*float32(i)/6})
	}
	f.tt.Release(ui.Point{X: from.X, Y: last.Y + 120})
	f.tt.Frame()
}

func TestRightClickOnACopyLightsTheRowItActsOn(t *testing.T) {
	for _, first := range []string{"nothing chosen", "own row chosen"} {
		t.Run(first, func(t *testing.T) {
			f := newFolderFixture(t)
			f.toggleFolder("Posguerra")
			f.wantListed("start", "Exilio", "Posguerra", "Generación 50", arco, cantos, cantos)
			if first == "own row chosen" {
				f.clickRow(cantos, 1)
				f.wantLit("clicked", cantos, 1)
			}
			f.rightClickRow(cantos, 0)
			if _, ok := f.tt.Find("从分类中移除条目…"); !ok {
				t.Error("the menu did not stay open")
			}
			f.wantLit("menu open", cantos, 0)
			f.tt.Key(0, ui.KeyEscape)
			f.tt.Frame()
			f.wantLit("menu closed", cantos, 0)
			f.removeChosen()
			f.wantHeld("Posguerra", f.coll["POSGUE01"], "ITEMAAAA")
			f.wantHeld("Poesía", f.coll["POESIA01"], "ITEMCCCC")
		})
	}
}

func TestRightClickOnTheOwnRowAfterACopyActsOnTheOwnRow(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	f.rightClickRow(cantos, 0)
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	f.rightClickRow(cantos, 1)
	f.wantLit("menu open", cantos, 1)
	f.click("从分类中移除条目…")
	f.tt.Frame()
	f.click("移除")
	f.tt.Frame()
	f.wantHeld("Posguerra", f.coll["POSGUE01"], "ITEMAAAA", "ITEMCCCC")
	f.wantHeld("Poesía", f.coll["POESIA01"])
}

func TestDraggingACopyNowhereLightsTheRowThatWasDragged(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	f.clickRow(cantos, 1)
	f.dragRowNowhere(cantos, 0)
	f.wantLit("after the drag", cantos, 0)
	f.removeChosen()
	f.wantHeld("Posguerra", f.coll["POSGUE01"], "ITEMAAAA")
	f.wantHeld("Poesía", f.coll["POESIA01"], "ITEMCCCC")
}

func TestClickingACopyAfterDraggingItNowhereChoosesIt(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	f.clickRow(cantos, 1)
	f.dragRowNowhere(cantos, 0)
	f.clickRow(cantos, 0)
	f.wantLit("copy clicked", cantos, 0)
	f.clickRow(cantos, 1)
	f.wantLit("own row clicked", cantos, 1)
	f.removeChosen()
	f.wantHeld("Posguerra", f.coll["POSGUE01"], "ITEMAAAA", "ITEMCCCC")
	f.wantHeld("Poesía", f.coll["POESIA01"])
}

func TestRightClickBelowTheRowsOpensNoItemMenu(t *testing.T) {
	f := newFolderFixture(t)
	f.rightClickRow(cantos, 0)
	f.tt.Key(0, ui.KeyEscape)
	f.tt.Frame()
	rows := f.listed()
	last := rows[len(rows)-1].at
	f.tt.RightClickAt(ui.Point{X: last.X + 12, Y: last.Y + 120})
	f.tt.Frame()
	if _, ok := f.tt.Find("从分类中移除条目…"); ok {
		t.Error("a right-click below the rows opened the menu of an item")
	}
}

func TestSwitchingToFoldersShowsTheChosenItem(t *testing.T) {
	f := newFolderFixture(t)
	f.a.setSubcollections(subcollMixed)
	f.tt.Frame()
	f.wantListed("mixed", arco, bajo, cantos, discurso)
	f.clickRow(bajo, 0)
	f.a.setSubcollections(subcollFolders)
	f.tt.Frame()
	f.wantListed("folders", "Exilio", "Posguerra", "Generación 50", bajo, arco, cantos, cantos)
	f.wantLit("folders", bajo, 0)
	f.wantChosen("folders", "ITEMBBBB")
}

func TestMenuKeyOpensTheMenuOfTheChosenRow(t *testing.T) {
	for _, c := range []struct {
		name, nav, row string
		nth            int
	}{
		{"plain list", "我的文库", bajo, 0},
		{"own row beside a copy", "Poesía", cantos, 1},
		{"copy inside a folder", "Poesía", cantos, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFolderFixture(t)
			if c.nav == "Poesía" {
				f.toggleFolder("Posguerra")
			} else {
				f.click(c.nav)
				f.tt.Frame()
			}
			f.clickRow(c.row, c.nth)
			f.tt.Key(ui.Shift, ui.KeyF10)
			f.tt.Frame()
			item, ok := f.tt.Find("移到回收站…")
			if !ok {
				t.Fatal("Shift+F10 opened no item menu")
			}
			if r := f.listedAt(c.row, c.nth); item.Y <= r.Y {
				t.Errorf("menu item at %v, want it below the row at %v", item, r)
			}
			f.wantLit("menu open", c.row, c.nth)
			if c.nav != "Poesía" {
				return
			}
			f.click("从分类中移除条目…")
			f.tt.Frame()
			f.click("移除")
			f.tt.Frame()
			held := map[int][2][]string{0: {{"ITEMAAAA"}, {"ITEMCCCC"}}, 1: {{"ITEMAAAA", "ITEMCCCC"}, nil}}[c.nth]
			f.wantHeld("Posguerra", f.coll["POSGUE01"], held[0]...)
			f.wantHeld("Poesía", f.coll["POESIA01"], held[1]...)
		})
	}
}
