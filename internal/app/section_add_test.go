package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func childNotes(t *testing.T, a *App, item int64) int {
	t.Helper()
	rows, err := a.st.ChildRows()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rows {
		if r.Parent == item && r.Note {
			n++
		}
	}
	return n
}

func countText(texts []string, s string) int {
	n := 0
	for _, t := range texts {
		if t == s {
			n++
		}
	}
	return n
}

func TestNoteSectionAddCreatesChildNote(t *testing.T) {
	f := newWP2BLibFixture(t)
	item := f.item["ITEMAAAA"]
	if got := childNotes(t, f.a, item); got != 1 {
		t.Fatalf("notes before %d", got)
	}
	f.a.wp2bSetPaneOpen(secNotes, false)
	f.a.paneOpenSig(secNotes).Set(false)
	f.click("Arco de la niebla")
	f.tt.Frame()
	if !f.a.shut[secNotes] {
		t.Fatalf("notes section not collapsed")
	}
	f.panelRow(t, "新建条目笔记")
	f.click("新建条目笔记")
	f.tt.Frame()
	if f.a.shut[secNotes] {
		t.Fatalf("+ did not expand the notes section")
	}
	if got := childNotes(t, f.a, item); got != 2 {
		t.Fatalf("notes after %d, want 2", got)
	}
}

func TestLibCollSectionAddMenu(t *testing.T) {
	f := newWP2BLibFixture(t)
	item := f.item["ITEMAAAA"]
	coll := f.coll["NOVELA01"]
	f.click("Arco de la niebla")
	f.tt.Frame()
	ids, err := f.a.st.ItemCollections(item)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(ids, coll) {
		t.Fatalf("item already in Novela: %v", ids)
	}
	before := countText(f.tt.Texts(), "Novela")
	f.panelRow(t, "将条目添加到分类")
	f.click("将条目添加到分类")
	f.tt.Frame()
	texts := f.tt.Texts()
	if got := countText(texts, "Novela"); got <= before {
		t.Fatalf("menu misses Novela: %v", texts)
	}
	if !slices.Contains(texts, "新建分类…") {
		t.Fatalf("menu lacks 新建分类…: %v", texts)
	}
	f.keys(ui.KeyDown, ui.KeyDown, ui.KeyEnter)
	ids, err = f.a.st.ItemCollections(item)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ids, coll) {
		t.Fatalf("item not added to Novela: %v", ids)
	}
	f.a.status = ""
	f.click("将条目添加到分类")
	f.tt.Frame()
	f.keys(ui.KeyDown, ui.KeyDown, ui.KeyEnter)
	if f.a.status != "" {
		t.Fatalf("chose a collection already holding the item: %q", f.a.status)
	}
}

func TestSectionAddHiddenInTrash(t *testing.T) {
	f := newWP2BLibFixture(t)
	item := f.item["ITEMAAAA"]
	if err := f.a.st.TrashItems([]int64{item}); err != nil {
		t.Fatal(err)
	}
	f.a.wp2bRefreshLibrary(0)
	f.tt.Frame()
	f.click(trashName)
	f.tt.Frame()
	f.click("Arco de la niebla")
	f.tt.Frame()
	d := f.a.sig().detail.Peek()
	inTrash := f.a.sig().cur.Peek().id == store.CollTrash
	if d == nil || d.ID != item || !inTrash {
		t.Fatalf("detail %+v in trash %v", d, inTrash)
	}
	for _, label := range []string{"为条目添加附件", "新建条目笔记", "将条目添加到分类"} {
		if f.tt.HasText(label) {
			t.Fatalf("%q shown for a trashed item", label)
		}
	}
	if !f.tt.HasText("附件") || !f.tt.HasText("文库和分类") {
		t.Fatalf("sections missing: %v", f.tt.Texts())
	}
}

func TestAttachmentSectionAddStoresChild(t *testing.T) {
	f := newWP2BLibFixture(t)
	item := f.item["ITEMBBBB"]
	src := filepath.Join(t.TempDir(), "anexo.pdf")
	if err := os.WriteFile(src, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{src}, nil
	}
	f.click("Bajo la niebla")
	f.tt.Frame()
	f.panelRow(t, "为条目添加附件")
	f.click("为条目添加附件")
	f.tt.Frame()
	if err := f.tt.Click("附加文件…"); err != nil {
		t.Fatal(err, f.tt.Texts())
	}
	wp2bSettle(f.a, f.tt, 2)
	got := f.query(`SELECT a.content_type AS v FROM attachments a JOIN items p ON p.id=a.parent WHERE p.key='ITEMBBBB'`)
	if !slices.Equal(got, []string{"application/pdf"}) {
		t.Fatalf("attachments %v", got)
	}
	f.a.wp2bRefreshLibrary(item)
	f.tt.Frame()
	d := f.a.sig().detail.Peek()
	if d == nil || d.ID != item || len(d.Attachments) != 1 {
		t.Fatalf("detail %+v", d)
	}
}
