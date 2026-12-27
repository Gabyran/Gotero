package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
)

func z11NotesSelectedTitles(a *App) []string {
	var out []string
	for _, r := range a.sig().items.Peek() {
		if a.lv().chosen.PeekHas(r.ID) {
			out = append(out, r.Title)
		}
	}
	return out
}

func TestZ11NotesRightClickUnselectedCollectionKeepsSelection(t *testing.T) {
	f := newLibFixture(t)
	f.click("Poesía")
	wantNav := f.a.sig().nav.Peek()
	wantItems := slices.Clone(f.a.sig().items.Peek())

	f.rightClick("Novela")
	f.click("重命名")
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("NovelaNueva")
	f.click("重命名")

	if f.a.sig().nav.Peek() != wantNav || f.a.lv().navSel.Peek() != wantNav {
		t.Fatalf("selection switched after right-click rename: nav=%q navSel=%q want=%q",
			f.a.sig().nav.Peek(), f.a.lv().navSel.Peek(), wantNav)
	}
	if len(f.a.sig().items.Peek()) != len(wantItems) || f.a.sig().items.Peek()[0].Title != wantItems[0].Title {
		t.Fatalf("items changed after right-click rename: %+v", f.a.sig().items.Peek())
	}
	if got := f.query(`SELECT name AS v FROM collections WHERE key='NOVELA01'`); !slices.Equal(got, []string{"NovelaNueva"}) {
		t.Fatalf("Novela not renamed: %v", got)
	}
}

func z11NotesSidebarNodeRect(f *libFixture, name string) ui.Rect {
	f.t.Helper()
	tree := f.find("分类")
	for _, n := range f.tt.AccessAll() {
		if (n.Name == name || strings.HasPrefix(n.Name, name+" ")) &&
			n.Bounds.X >= tree.X && n.Bounds.X < tree.X+tree.W &&
			n.Bounds.Y >= tree.Y && n.Bounds.Y+n.Bounds.H <= tree.Y+tree.H {
			return n.Bounds
		}
	}
	f.t.Fatalf("sidebar node %q not found in tree %+v", name, tree)
	return ui.Rect{}
}

func TestZ11NotesDragUnselectedCollectionKeepsSelection(t *testing.T) {
	f := newLibFixture(t)
	f.click("Poesía")
	wantNav := f.a.sig().nav.Peek()
	wantTitle := f.a.sig().items.Peek()[0].Title

	dst := z11NotesSidebarNodeRect(f, "Poesía")
	f.dragTo("Novela", dst.X+dst.W/2, dst.Y+dst.H/2)

	if f.a.sig().nav.Peek() != wantNav || f.a.lv().navSel.Peek() != wantNav {
		t.Fatalf("dragging unselected collection switched selection: nav=%q navSel=%q want=%q",
			f.a.sig().nav.Peek(), f.a.lv().navSel.Peek(), wantNav)
	}
	if items := f.a.sig().items.Peek(); len(items) == 0 || items[0].Title != wantTitle {
		t.Fatalf("items list changed after dragging unselected collection: %+v", items)
	}
	if got := f.query(`SELECT p.key AS v FROM collections c JOIN collections p ON p.id=c.parent WHERE c.key='NOVELA01'`); !slices.Equal(got, []string{"POESIA01"}) {
		t.Fatalf("Novela parent = %v, want [POESIA01]", got)
	}
}

func TestZ11NotesDragUnselectedItemKeepsSelection(t *testing.T) {
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	f.clickWith(ui.Cmd, "Bajo la niebla")
	wantSel := f.a.sig().selID.Peek()
	wantChosen := z11NotesSelectedTitles(f.a)
	if !slices.Equal(wantChosen, []string{"Arco de la niebla", "Bajo la niebla"}) {
		t.Fatalf("initial chosen = %v", wantChosen)
	}

	f.drag("Discurso de la lluvia", "Poesía")

	if f.a.sig().selID.Peek() != wantSel {
		t.Fatalf("selID changed after dragging unselected item: got %d want %d", f.a.sig().selID.Peek(), wantSel)
	}
	if gotChosen := z11NotesSelectedTitles(f.a); !slices.Equal(gotChosen, wantChosen) {
		t.Fatalf("chosen changed after dragging unselected item: got %v want %v", gotChosen, wantChosen)
	}
	if got := f.collItems("POESIA01"); !slices.Equal(got, []string{"ITEMCCCC", "ITEMDDDD"}) {
		t.Fatalf("POESIA01 = %v, want [ITEMCCCC ITEMDDDD]", got)
	}

	f.drag("Bajo la niebla", "Novela")
	if got := f.collItems("NOVELA01"); !slices.Equal(got, []string{"ITEMAAAA", "ITEMBBBB"}) {
		t.Fatalf("dragging multi-selected item should drag all selected: NOVELA01 = %v", got)
	}
}

func TestZ11NotesCollectionFilterShowsTrashAndSpecialCollections(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)

	f := newLibFixture(t)
	i18n.SetLocale(i18n.ZhCN)
	f.tt.Frame()

	if _, ok := f.tt.Find("筛选分类"); !ok {
		t.Fatalf("collection filter field missing: %v", f.tt.Texts())
	}

	type filterCase struct {
		query  string
		want   []string
		absent []string
	}
	cases := []filterCase{
		{query: "Trash", want: []string{"回收站"}, absent: []string{"Novela", "Poesía"}},
		{query: "回收站", want: []string{"回收站"}, absent: []string{"Novela", "Poesía"}},
		{query: "Unfiled", want: []string{"未分类条目"}, absent: []string{"Novela", "回收站"}},
		{query: "未分类", want: []string{"未分类条目"}, absent: []string{"Novela", "回收站"}},
		{query: "Duplicate", want: []string{"重复条目"}, absent: []string{"Novela", "回收站"}},
		{query: "重复", want: []string{"重复条目"}, absent: []string{"Novela", "回收站"}},
		{query: "My Library", want: []string{"我的文库"}, absent: []string{"Novela", "回收站"}},
		{query: "Posguerra", want: []string{"Poesía", "Posguerra"}, absent: []string{"Novela", "回收站"}},
	}
	for _, tc := range cases {
		if err := f.tt.Click("筛选分类"); err != nil {
			t.Fatalf("click filter for %q: %v", tc.query, err)
		}
		f.tt.Key(ui.Cmd, ui.KeyA)
		f.tt.Type(tc.query)
		f.tt.Frame()
		for _, w := range tc.want {
			if !f.tt.HasText(w) {
				t.Fatalf("query %q missing %q in %v", tc.query, w, f.tt.Texts())
			}
		}
		for _, ab := range tc.absent {
			if f.tt.HasText(ab) {
				t.Fatalf("query %q unexpectedly showed %q in %v", tc.query, ab, f.tt.Texts())
			}
		}
	}
}
