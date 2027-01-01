package app

import (
	"fmt"
	"slices"
	"sort"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

const (
	arco     = "Arco de la niebla"
	bajo     = "Bajo la niebla"
	cantos   = "Cantos de la orilla"
	discurso = "Discurso de la lluvia"
)

type listedRow struct {
	name string
	at   ui.Rect
}

func newFolderFixture(t *testing.T) *libFixture {
	t.Helper()
	f := newLibFixture(t)
	add := func(coll int64, keys ...string) {
		t.Helper()
		ids := make([]int64, 0, len(keys))
		for _, k := range keys {
			ids = append(ids, f.item[k])
		}
		if _, err := f.a.st.AddToCollection(coll, ids); err != nil {
			t.Fatal(err)
		}
	}
	exilio, err := f.a.st.CreateCollection("Exilio", f.coll["POESIA01"])
	if err != nil {
		t.Fatal(err)
	}
	gen, err := f.a.st.CreateCollection("Generación 50", f.coll["POSGUE01"])
	if err != nil {
		t.Fatal(err)
	}
	add(exilio, "ITEMDDDD")
	add(f.coll["POSGUE01"], "ITEMAAAA", "ITEMCCCC")
	add(gen, "ITEMBBBB")
	f.reopen()
	f.coll["EXILIO"], f.coll["GEN"] = exilio, gen
	f.click("Poesía")
	f.tt.Frame()
	return f
}

func (f *libFixture) listed() []listedRow {
	f.t.Helper()
	known := []string{arco, bajo, cantos, discurso, "Poesía", "Exilio", "Posguerra", "Generación 50", "Novela"}
	byY := map[int]listedRow{}
	for _, in := range f.tt.AccessAll() {
		b := in.Bounds
		if b.H <= 0 || b.X < 230 || b.X > 560 || b.Y < 74 || !slices.Contains(known, in.Name) {
			continue
		}
		y := int(b.Y+b.H/2) / 8
		if had, ok := byY[y]; !ok || b.X > had.at.X {
			byY[y] = listedRow{name: in.Name, at: b}
		}
	}
	out := make([]listedRow, 0, len(byY))
	for _, r := range byY {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].at.Y < out[j].at.Y })
	return out
}

func (f *libFixture) listedNames() []string {
	f.t.Helper()
	var out []string
	for _, r := range f.listed() {
		out = append(out, r.name)
	}
	return out
}

func (f *libFixture) wantListed(when string, want ...string) {
	f.t.Helper()
	if got := f.listedNames(); !slices.Equal(got, want) {
		f.t.Fatalf("%s: rows %q, want %q", when, got, want)
	}
}

func (f *libFixture) listedAt(name string, nth int) ui.Rect {
	f.t.Helper()
	for _, r := range f.listed() {
		if r.name != name {
			continue
		}
		if nth == 0 {
			return r.at
		}
		nth--
	}
	f.t.Fatalf("no row %q in %q", name, f.listedNames())
	return ui.Rect{}
}

func (f *libFixture) clickRow(name string, nth int) {
	f.t.Helper()
	r := f.listedAt(name, nth)
	f.tt.ClickAt(ui.Point{X: r.X + 12, Y: r.Y + r.H/2})
	f.tt.Frame()
}

func (f *libFixture) toggleFolder(name string) {
	f.t.Helper()
	r := f.listedAt(name, 0)
	f.tt.ClickAt(ui.Point{X: r.X - 30, Y: r.Y + r.H/2})
	f.tt.Frame()
}

func (f *libFixture) chosenKeys() []string {
	f.t.Helper()
	var out []string
	for key, id := range f.item {
		if slices.Contains(f.a.chosenIDs(), id) {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func (f *libFixture) search(text string) {
	f.a.srch.text = text
	f.a.runFilter()
	f.tt.Frame()
}

func TestSubcollectionsShowAsFoldersAboveItems(t *testing.T) {
	f := newFolderFixture(t)
	f.wantListed("collapsed", "Exilio", "Posguerra", cantos)
	if !f.tt.HasText("1 个条目") {
		t.Errorf("count should only cover the collection itself, texts %v", f.tt.Texts())
	}

	f.toggleFolder("Posguerra")
	f.wantListed("expanded", "Exilio", "Posguerra", "Generación 50", arco, cantos, cantos)
	outer, inner := f.listedAt("Posguerra", 0), f.listedAt("Generación 50", 0)
	if got := inner.X - outer.X; got != 16 {
		t.Errorf("nested folder indented by %v, want 16", got)
	}
	nested, own := f.listedAt(cantos, 0), f.listedAt(cantos, 1)
	if got := nested.X - own.X; got != 16 {
		t.Errorf("item inside a folder indented by %v, want 16", got)
	}
	if f.a.sig().cur.Peek().id != f.coll["POESIA01"] {
		t.Error("the arrow left the collection")
	}
	saveTestShot(t, f.tt, "collection-folders.png")

	f.toggleFolder("Generación 50")
	f.wantListed("both expanded", "Exilio", "Posguerra", "Generación 50", bajo, arco, cantos, cantos)
	f.toggleFolder("Posguerra")
	f.wantListed("collapsed again", "Exilio", "Posguerra", cantos)
}

func TestFolderNameEntersTheCollection(t *testing.T) {
	f := newFolderFixture(t)
	f.clickRow("Posguerra", 0)
	if cur := f.a.sig().cur.Peek(); cur.kind != "coll" || cur.id != f.coll["POSGUE01"] {
		t.Fatalf("current %+v, want Posguerra", cur)
	}
	f.wantListed("inside", "Generación 50", arco, cantos)
	if got := f.a.sig().nav.Peek(); got != navKey(f.coll["POSGUE01"]) {
		t.Errorf("sidebar on %q", got)
	}
	f.clickRow("Generación 50", 0)
	f.wantListed("leaf", bajo)
}

func TestFolderRowsAreNeverChosen(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Exilio")
	f.wantListed("start", "Exilio", discurso, "Posguerra", cantos)
	f.clickRow(discurso, 0)
	f.keys(ui.KeyDown)
	if got := f.chosenKeys(); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Fatalf("down from the last item of a folder chose %v, want the next item", got)
	}
	f.keys(ui.KeyUp)
	if got := f.chosenKeys(); !slices.Equal(got, []string{"ITEMDDDD"}) {
		t.Fatalf("up chose %v, want the item above the folder", got)
	}
	f.keys(ui.KeyUp)
	if got := f.chosenKeys(); !slices.Equal(got, []string{"ITEMDDDD"}) {
		t.Fatalf("up at the top chose %v, want it to stay", got)
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Frame()
	if got := f.a.lv().chosen.Len(); got != 2 {
		t.Errorf("select all counts %d, want the 2 items shown", got)
	}
	if got := f.chosenKeys(); !slices.Equal(got, []string{"ITEMCCCC", "ITEMDDDD"}) {
		t.Errorf("select all chose %v", got)
	}
	f.toggleFolder("Posguerra")
	if got := f.chosenKeys(); !slices.Equal(got, []string{"ITEMCCCC", "ITEMDDDD"}) {
		t.Errorf("opening a folder changed the choice to %v", got)
	}
}

func TestShiftRangeSkipsFolders(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Exilio")
	f.clickRow(discurso, 0)
	r := f.listedAt(cantos, 0)
	f.tt.Press(ui.Point{X: r.X + 12, Y: r.Y + r.H/2}, ui.Shift)
	f.tt.Release(ui.Point{X: r.X + 12, Y: r.Y + r.H/2})
	f.tt.Frame()
	if got := f.a.lv().chosen.Len(); got != 2 {
		t.Errorf("range counts %d, want 2", got)
	}
	if got := f.chosenKeys(); !slices.Equal(got, []string{"ITEMCCCC", "ITEMDDDD"}) {
		t.Errorf("range chose %v", got)
	}
}

func TestRemovingAnItemInsideAFolderLeavesItsOtherCollections(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	f.clickRow(cantos, 0)
	f.tt.Key(0, ui.KeyBackspace)
	f.tt.Frame()
	f.click("移除")
	f.tt.Frame()
	if got := f.collItems("POSGUE01"); !slices.Equal(got, []string{"ITEMAAAA"}) {
		t.Errorf("Posguerra keeps %v, want only ITEMAAAA", got)
	}
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Errorf("Poesía keeps %v, want ITEMCCCC untouched", got)
	}
}

func TestCollapsingAFolderForgetsTheChoiceInsideIt(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	f.clickRow(arco, 0)
	if got := f.chosenKeys(); !slices.Equal(got, []string{"ITEMAAAA"}) {
		t.Fatalf("chose %v", got)
	}
	f.toggleFolder("Posguerra")
	if got := f.chosenKeys(); len(got) != 0 {
		t.Errorf("hidden item still chosen: %v", got)
	}
}

func TestRevealingAnItemOpensItsFolder(t *testing.T) {
	f := newFolderFixture(t)
	f.a.choose(f.item["ITEMBBBB"])
	f.a.revealRow()
	f.tt.Frame()
	f.tt.Frame()
	f.wantListed("revealed", "Exilio", "Posguerra", "Generación 50", bajo, arco, cantos, cantos)
}

func TestSearchReachesIntoFolders(t *testing.T) {
	f := newFolderFixture(t)
	f.search("Bajo")
	f.wantListed("searching", "Posguerra", "Generación 50", bajo)
	if !f.tt.HasText("1 个条目") {
		t.Errorf("found count missing, texts %v", f.tt.Texts())
	}
	f.search("zzzz")
	f.wantListed("nothing found")
	if !f.tt.HasText("没有匹配的条目") {
		t.Errorf("no empty hint, texts %v", f.tt.Texts())
	}
	f.search("")
	f.wantListed("cleared", "Exilio", "Posguerra", cantos)
}

func TestFolderOnlyCollectionIsNotEmpty(t *testing.T) {
	f := newFolderFixture(t)
	if err := f.a.st.RemoveFromCollection(f.coll["POESIA01"], []int64{f.item["ITEMCCCC"]}); err != nil {
		t.Fatal(err)
	}
	f.a.refreshLibrary(0)
	f.tt.Frame()
	f.wantListed("folders only", "Exilio", "Posguerra")
	if !f.tt.HasText("0 个条目") {
		t.Errorf("count missing, texts %v", f.tt.Texts())
	}
	if f.tt.HasText("该分类还没有条目") {
		t.Errorf("empty hint covers the folders, texts %v", f.tt.Texts())
	}
}

func TestDropOnAFolderRowAddsToIt(t *testing.T) {
	f := newFolderFixture(t)
	src, dst := f.listedAt(cantos, 0), f.listedAt("Exilio", 0)
	from, to := ui.Point{X: src.X + 12, Y: src.Y + src.H/2}, ui.Point{X: dst.X + 12, Y: dst.Y + dst.H/2}
	f.tt.Press(from, 0)
	for i := 1; i <= 6; i++ {
		f.tt.MoveTo(ui.Point{X: from.X, Y: from.Y + (to.Y-from.Y)*float32(i)/6})
	}
	f.tt.Release(to)
	f.tt.Frame()
	got := f.query(`SELECT i.key AS v FROM collection_items ci JOIN items i ON i.id=ci.item WHERE ci.coll=? ORDER BY i.key`, f.coll["EXILIO"])
	if !slices.Equal(got, []string{"ITEMCCCC", "ITEMDDDD"}) {
		t.Errorf("Exilio holds %v", got)
	}
}

func TestSubcollectionMenuSwitchesAndRemembers(t *testing.T) {
	f := newFolderFixture(t)
	checked := func(want string) {
		t.Helper()
		for _, label := range []string{"显示为文件夹", "和条目混在一起", "不显示"} {
			if it := viewMenuItem(t, f.a, "子分类", label); it.Checked != (label == want) {
				t.Errorf("%s checked=%v, want only %s", label, it.Checked, want)
			}
		}
	}
	checked("显示为文件夹")
	chooseViewItem(t, f.a, f.tt, "子分类", "和条目混在一起")
	checked("和条目混在一起")
	f.wantListed("mixed", arco, bajo, cantos, discurso)
	f.reopen()
	f.click("Poesía")
	f.tt.Frame()
	checked("和条目混在一起")
	f.wantListed("mixed after reopening", arco, bajo, cantos, discurso)
	chooseViewItem(t, f.a, f.tt, "子分类", "不显示")
	checked("不显示")
	f.wantListed("hidden", cantos)
	chooseViewItem(t, f.a, f.tt, "子分类", "显示为文件夹")
	checked("显示为文件夹")
	f.wantListed("folders", "Exilio", "Posguerra", cantos)
}

func TestEarlierRecursiveChoiceStaysMixed(t *testing.T) {
	f := newFolderFixture(t)
	if err := f.a.st.SetPref("recursiveCollections", "true"); err != nil {
		t.Fatal(err)
	}
	f.reopen()
	f.click("Poesía")
	f.tt.Frame()
	if it := viewMenuItem(t, f.a, "子分类", "和条目混在一起"); !it.Checked {
		t.Error("an earlier choice to list subcollection items was lost")
	}
	f.wantListed("kept", arco, bajo, cantos, discurso)
}

func TestFoldersMatchAfterSwitchingAndReloading(t *testing.T) {
	f := newFolderFixture(t)
	f.a.goNav("lib")
	f.tt.Frame()
	f.a.goNav(navKey(f.coll["POESIA01"]))
	f.tt.Frame()
	f.toggleFolder("Posguerra")
	cached := f.listedNames()
	f.a.invalidateLibCache()
	f.a.reload()
	f.tt.Frame()
	if fresh := f.listedNames(); !slices.Equal(cached, fresh) {
		t.Fatalf("switching shows %q, reloading shows %q", cached, fresh)
	}
	f.a.goNav("lib")
	f.tt.Frame()
	if got := len(f.a.sig().items.Peek()); got != 4 {
		t.Fatalf("library lists %d items", got)
	}
	if got := fmt.Sprint(f.a.sig().cur.Peek().id); got != fmt.Sprint(store.CollAll) {
		t.Fatalf("current %s", got)
	}
}

func TestMenuOnACopyInsideAFolderRemovesItFromThatFolder(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	r := f.listedAt(cantos, 0)
	f.tt.RightClickAt(ui.Point{X: r.X + 12, Y: r.Y + r.H/2})
	f.tt.Frame()
	f.click("从分类中移除条目…")
	f.tt.Frame()
	f.click("移除")
	f.tt.Frame()
	if got := f.collItems("POSGUE01"); !slices.Equal(got, []string{"ITEMAAAA"}) {
		t.Errorf("Posguerra keeps %v, want only ITEMAAAA", got)
	}
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Errorf("Poesía keeps %v, want ITEMCCCC untouched", got)
	}
}

func TestMovingACopyInsideAFolderTakesItOutOfThatFolder(t *testing.T) {
	f := newFolderFixture(t)
	f.toggleFolder("Posguerra")
	src, dst := f.listedAt(cantos, 0), f.listedAt("Exilio", 0)
	from, to := ui.Point{X: src.X + 12, Y: src.Y + src.H/2}, ui.Point{X: dst.X + 12, Y: dst.Y + dst.H/2}

	f.tt.Press(from, 0)
	f.tt.HoldModifiers(ui.Shift)
	for i := 1; i <= 6; i++ {
		f.tt.MoveTo(ui.Point{X: from.X, Y: from.Y + (to.Y-from.Y)*float32(i)/6})
	}
	f.tt.Release(to)
	f.tt.HoldModifiers(0)
	f.tt.Frame()
	if got := f.collItems("POSGUE01"); !slices.Equal(got, []string{"ITEMAAAA"}) {
		t.Errorf("Posguerra keeps %v, want only ITEMAAAA", got)
	}
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC"}) {
		t.Errorf("Poesía keeps %v, want ITEMCCCC untouched", got)
	}
}

func TestFoldingASearchResultLastsOnlyForThatSearch(t *testing.T) {
	f := newFolderFixture(t)
	f.search("niebla")
	f.wantListed("searching", "Posguerra", "Generación 50", bajo, arco)
	f.toggleFolder("Generación 50")
	f.wantListed("folded", "Posguerra", "Generación 50", arco)
	f.search("Bajo")
	f.wantListed("next search", "Posguerra", "Generación 50", bajo)
}
