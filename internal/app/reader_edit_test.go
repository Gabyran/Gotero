package app

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func openReaderInfo(t *testing.T, a *App, ids []int64, height float32) *ui.Tester {
	t.Helper()
	tt := newV1Tester(t, a.rootView, 1400, height)
	a.openTab(ids[0])
	wp3bSettle(tt, 6)
	if err := tt.Click("开/合内容窗格"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)
	if _, ok := tt.Find("条目信息"); !ok {
		t.Fatalf("info pane not shown: %v", tt.Texts())
	}
	return tt
}

func editField(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	click(t, tt, label)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(value)
	wp3bSettle(tt, 1)
	tt.Key(0, ui.KeyEnter)
	wp3bSettle(tt, 3)
}

func TestReaderInfoEditsWriteToTheLibrary(t *testing.T) {
	a, ids := wp3bReaderInfoTabsApp(t)
	parent := wp3bItemIDByKey(t, a, "ITEM0001")
	tt := openReaderInfo(t, a, ids, 1500)
	editField(t, tt, "编辑条目标题", "La casa de los espejos editada")
	editField(t, tt, "编辑第 1 个创建者姓", "Queralt")
	editField(t, tt, "编辑日期", "1963")
	editField(t, tt, "编辑摘要", "Una novela del lado de allá.")

	d, err := a.st.Detail(parent)
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "La casa de los espejos editada" {
		t.Errorf("title %q", d.Title)
	}
	if len(d.Creators) == 0 || d.Creators[0].Last != "Queralt" {
		t.Errorf("creators %+v", d.Creators)
	}
	if !strings.HasPrefix(d.Date, "1963") {
		t.Errorf("date %q", d.Date)
	}
	if got := fieldText(d, "abstractNote"); !strings.Contains(got, "lado de allá") {
		t.Errorf("abstract %q", got)
	}

	if err := tt.Click("添加标签"); err != nil {
		t.Fatalf("add tag: %v", err)
	}
	wp3bSettle(tt, 2)
	tt.Type("novela")
	wp3bSettle(tt, 1)
	tt.Key(0, ui.KeyEnter)
	wp3bSettle(tt, 3)
	d, err = a.st.Detail(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Tags) != 1 || d.Tags[0] != "novela" {
		t.Fatalf("tags %+v", d.Tags)
	}

	row, err := a.st.ItemRow(parent)
	if err != nil {
		t.Fatal(err)
	}
	if row.Title != "La casa de los espejos editada" {
		t.Errorf("library row %q", row.Title)
	}
	items := a.sig().items.Peek()
	if i, ok := a.index[parent]; !ok || i >= len(items) || items[i].Title != "La casa de los espejos editada" {
		t.Errorf("main list %+v", items)
	}
}

func TestReaderInfoReadOnlyInTrash(t *testing.T) {
	a, ids := wp3bReaderInfoTabsApp(t)
	if err := a.st.TrashItems([]int64{wp3bItemIDByKey(t, a, "ITEM0001")}); err != nil {
		t.Fatal(err)
	}
	tt := openReaderInfo(t, a, ids, 1200)
	if _, ok := tt.Find("编辑条目标题"); ok {
		t.Fatal("editable in the trash")
	}
	if _, ok := tt.Find("添加标签"); ok {
		t.Fatal("tags editable in the trash")
	}
	if _, ok := tt.Find("Libro 1"); !ok {
		t.Fatalf("read-only pane lacks the title: %v", tt.Texts())
	}
}
