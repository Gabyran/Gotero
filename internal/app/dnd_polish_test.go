package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/store"
)

func dragItemWithModifiers(f *libFixture, mods ui.Modifiers, itemTitle, targetLabel string) {
	f.t.Helper()
	src := f.find(itemTitle)
	dst := f.find(targetLabel)
	sx, sy := src.X+src.W/2, src.Y+src.H/2
	tx, ty := dst.X+10, dst.Y+dst.H/2
	f.tt.Press(ui.Point{X: sx, Y: sy}, 0)
	f.tt.MoveTo(ui.Point{X: sx + 12, Y: sy})
	f.tt.HoldModifiers(mods)
	defer f.tt.HoldModifiers(0)
	for i := 1; i <= 6; i++ {
		f.tt.MoveTo(ui.Point{
			X: sx + (tx-sx)*float32(i)/6,
			Y: sy + (ty-sy)*float32(i)/6,
		})
	}
	f.tt.Release(ui.Point{X: tx, Y: ty})
	f.tt.Frame()
}

func TestDnDWithoutShiftKeepsSourceCollection(t *testing.T) {
	f := newLibFixture(t)
	f.click("Poesía")
	f.click("Cantos de la orilla")
	dragItemWithModifiers(f, 0, "Cantos de la orilla", "Novela")

	if !f.tt.HasText("Cantos de la orilla") {
		t.Fatalf("item should remain visible in source collection after non-Shift drag: %v", f.tt.Texts())
	}
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("source collection POESIA01 = %v, want [ITEMCCCC]", got)
	}
	if got := f.collItems("NOVELA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("target collection NOVELA01 = %v, want [ITEMCCCC]", got)
	}

	f.reopen()
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("after reopen POESIA01 = %v, want [ITEMCCCC]", got)
	}
	if got := f.collItems("NOVELA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("after reopen NOVELA01 = %v, want [ITEMCCCC]", got)
	}
}

func TestDnDShiftMovesBetweenCollections(t *testing.T) {
	f := newLibFixture(t)
	f.click("Poesía")
	f.click("Cantos de la orilla")
	dragItemWithModifiers(f, ui.Shift, "Cantos de la orilla", "Novela")

	if f.tt.HasText("Cantos de la orilla") {
		t.Fatalf("item should disappear from source collection list immediately after Shift-drag: %v", f.tt.Texts())
	}
	if got := f.collItems("POESIA01"); len(got) != 0 {
		t.Fatalf("source collection POESIA01 = %v, want empty", got)
	}
	if got := f.collItems("NOVELA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("target collection NOVELA01 = %v, want [ITEMCCCC]", got)
	}
	if got := f.deleted(); len(got) != 0 {
		t.Fatalf("Shift-drag must not trash items: %v", got)
	}

	f.reopen()
	if got := f.collItems("POESIA01"); len(got) != 0 {
		t.Fatalf("after reopen POESIA01 = %v, want empty", got)
	}
	if got := f.collItems("NOVELA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("after reopen NOVELA01 = %v, want [ITEMCCCC]", got)
	}
}

func TestDnDShiftFromRootLibraryNeverDeletesItem(t *testing.T) {
	f := newLibFixture(t)
	f.click("我的文库")
	f.click("Arco de la niebla")
	dragItemWithModifiers(f, ui.Shift, "Arco de la niebla", "Novela")

	if got := f.collItems("NOVELA01"); !slices.Equal(got, []string{"ITEMAAAA"}) {
		t.Fatalf("target collection NOVELA01 = %v, want [ITEMAAAA]", got)
	}
	if got := f.deleted(); len(got) != 0 {
		t.Fatalf("Shift-drag from My Library must not delete item: %v", got)
	}
	if !f.tt.HasText("Arco de la niebla") {
		t.Fatalf("item must remain in My Library view: %v", f.tt.Texts())
	}

	f.click("未分类条目")
	f.click("Bajo la niebla")
	dragItemWithModifiers(f, ui.Shift, "Bajo la niebla", "Novela")
	if got := f.collItems("NOVELA01"); !slices.Equal(got, []string{"ITEMAAAA", "ITEMBBBB"}) {
		t.Fatalf("after unfiled Shift-drag NOVELA01 = %v", got)
	}
	if got := f.deleted(); len(got) != 0 {
		t.Fatalf("Shift-drag from Unfiled must not delete item: %v", got)
	}
}

func TestDnDSameCollectionAndFailedAddGuards(t *testing.T) {
	f := newLibFixture(t)
	f.click("Poesía")
	itemID := f.item["ITEMCCCC"]

	if f.a.canDrop(navKey(f.coll["POESIA01"]), libItemsDrag{ids: []int64{itemID}}) {
		t.Fatal("canDrop must reject dropping items onto current collection")
	}

	f.a.dropItemsOnCollection([]int64{itemID}, f.coll["POESIA01"], true)
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("same-collection dropItemsOnCollection removed item: %v", got)
	}

	f.a.dropItemsOnCollection([]int64{itemID}, 999999, true)
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("failed AddToCollection must not remove item from source collection: %v", got)
	}
}

func TestDnDRejectsCollectionSelfAndDescendantDrop(t *testing.T) {
	f := newLibFixture(t)
	poesiaID := f.coll["POESIA01"]
	posguerraID := f.coll["POSGUE01"]
	grandChildID, err := f.a.st.CreateCollection("Generación 50", posguerraID)
	if err != nil {
		t.Fatal(err)
	}
	f.a.refreshLibrary(0)
	f.a.lv().navOpen.Add(navKey(poesiaID))
	f.a.lv().navOpen.Add(navKey(posguerraID))
	f.tt.Frame()

	if f.a.canDrop(navKey(poesiaID), libCollDrag{id: poesiaID}) {
		t.Fatal("canDrop must reject dragging collection onto itself")
	}
	if f.a.canDrop(navKey(posguerraID), libCollDrag{id: poesiaID}) {
		t.Fatal("canDrop must reject dragging collection onto direct child")
	}
	if f.a.canDrop(navKey(grandChildID), libCollDrag{id: poesiaID}) {
		t.Fatal("canDrop must reject dragging collection onto descendant")
	}
	if f.a.canDrop(navKey(poesiaID), libCollDrag{id: posguerraID}) {
		t.Fatal("canDrop must reject dragging collection onto its current parent")
	}
	if f.a.canDrop("lib", libCollDrag{id: poesiaID}) {
		t.Fatal("canDrop must reject dragging top-level collection onto root library")
	}

	f.drag("Poesía", "Posguerra")
	f.reopen()
	if got := f.query(`SELECT parent AS v FROM collections WHERE key='POESIA01'`); !slices.Equal(got, []string{"0"}) {
		t.Fatalf("POESIA01 parent changed after invalid drop: %v", got)
	}
	if got := f.query(`SELECT p.key AS v FROM collections c JOIN collections p ON p.id=c.parent WHERE c.key='POSGUE01'`); !slices.Equal(got, []string{"POESIA01"}) {
		t.Fatalf("POSGUE01 parent changed after invalid drop: %v", got)
	}
}

func TestDnDMultiItemBilingualStatusAndImmediateRefresh(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)

	f := newLibFixture(t)
	if _, err := f.a.st.AddToCollection(f.coll["POESIA01"], []int64{f.item["ITEMAAAA"], f.item["ITEMBBBB"]}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.st.CreateCollection("Ensayo", 0); err != nil {
		t.Fatal(err)
	}
	f.a.refreshLibrary(0)
	f.tt.Frame()

	i18n.SetLocale(i18n.ZhCN)
	f.click("Poesía")
	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	dragItemWithModifiers(f, 0, "Bajo la niebla", "Novela")

	zhAddStatus := f.a.sig().status.Peek()
	if !strings.Contains(zhAddStatus, "2") || !strings.Contains(zhAddStatus, "Novela") || !strings.Contains(zhAddStatus, "添加") {
		t.Fatalf("unexpected zh-CN add status: %q", zhAddStatus)
	}
	if !f.tt.HasText(zhAddStatus) {
		t.Fatalf("status bar missing zh-CN add status %q: %v", zhAddStatus, f.tt.Texts())
	}

	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	dragItemWithModifiers(f, ui.Shift, "Bajo la niebla", "Ensayo")

	zhMoveStatus := f.a.sig().status.Peek()
	if !strings.Contains(zhMoveStatus, "2") || !strings.Contains(zhMoveStatus, "Ensayo") || !strings.Contains(zhMoveStatus, "移动") {
		t.Fatalf("unexpected zh-CN move status: %q", zhMoveStatus)
	}
	if !f.tt.HasText(zhMoveStatus) {
		t.Fatalf("status bar missing zh-CN move status %q: %v", zhMoveStatus, f.tt.Texts())
	}
	if f.tt.HasText("Arco de la niebla") || f.tt.HasText("Bajo la niebla") {
		t.Fatalf("moved items still visible in source collection list: %v", f.tt.Texts())
	}

	i18n.SetLocale(i18n.EnUS)
	f.click("Ensayo")
	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	dragItemWithModifiers(f, 0, "Bajo la niebla", "Poesía")

	enAddStatus := f.a.sig().status.Peek()
	if !strings.Contains(enAddStatus, "2") || !strings.Contains(enAddStatus, "Poesía") || !strings.Contains(strings.ToLower(enAddStatus), "added") || strings.Contains(enAddStatus, "已") {
		t.Fatalf("unexpected en-US add status: %q", enAddStatus)
	}
	if !f.tt.HasText(enAddStatus) {
		t.Fatalf("status bar missing en-US add status %q: %v", enAddStatus, f.tt.Texts())
	}

	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	dragItemWithModifiers(f, ui.Shift, "Bajo la niebla", "Novela")

	enMoveStatus := f.a.sig().status.Peek()
	if !strings.Contains(enMoveStatus, "2") || !strings.Contains(enMoveStatus, "Novela") || !strings.Contains(strings.ToLower(enMoveStatus), "moved") || strings.Contains(enMoveStatus, "已") {
		t.Fatalf("unexpected en-US move status: %q", enMoveStatus)
	}
	if !f.tt.HasText(enMoveStatus) {
		t.Fatalf("status bar missing en-US move status %q: %v", enMoveStatus, f.tt.Texts())
	}
	if f.tt.HasText("Arco de la niebla") || f.tt.HasText("Bajo la niebla") {
		t.Fatalf("moved items still visible in en-US source collection list: %v", f.tt.Texts())
	}
}

func TestDnDExternalFileDropsIntoTargetCollection(t *testing.T) {
	a, _ := freshApp(t)
	poesiaID := addColl(t, a, "POESIA99", "Poesía")
	novelaID := addColl(t, a, "NOVELA99", "Novela")
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()

	if err := tt.Click("Poesía"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	pdfPath := copyFixture(t, "plain.pdf", filepath.Base("target-coll.pdf"))
	x, y := center(t, tt, "Novela")
	if !tt.DropFiles(ui.Point{X: x, Y: y}, pdfPath) {
		t.Fatal("target collection node did not accept dropped file")
	}
	a.settle()
	tt.Frame()

	for _, st := range []*store.Store{a.st, reopen(t, a)} {
		novelaTop, err := st.TopItemIDs(novelaID)
		if err != nil || len(novelaTop) != 1 {
			t.Fatalf("Novela items = %v, err = %v", novelaTop, err)
		}
		poesiaTop, err := st.TopItemIDs(poesiaID)
		if err != nil || len(poesiaTop) != 0 {
			t.Fatalf("Poesía items = %v, err = %v", poesiaTop, err)
		}
		att := itemByTitle(t, st, "target-coll.pdf")
		if !slices.Equal(att.Data.Collections, []string{"NOVELA99"}) {
			t.Fatalf("dropped attachment collections = %v, want [NOVELA99]", att.Data.Collections)
		}
	}
}
