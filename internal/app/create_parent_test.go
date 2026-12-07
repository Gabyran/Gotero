//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/sync"
	"gotero/internal/translate"
)

func parentFixture(t *testing.T) (*libFixture, *fakeTranslator) {
	t.Helper()
	f := newLibFixture(t)
	fake := &fakeTranslator{found: map[string][]translate.Item{}}
	f.a.imp.translator = func(context.Context) (translate.Translator, func(), error) { return fake, func() {}, nil }
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := f.a.st.PutObject(context.Background(), testLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("TOPATT01", map[string]any{"itemType": "attachment", "linkMode": "imported_file", "contentType": "application/pdf",
		"title": "escaneo.pdf", "filename": "escaneo.pdf"})
	put("TOPATT02", map[string]any{"itemType": "attachment", "linkMode": "imported_file", "contentType": "application/pdf",
		"title": "Otro escaneo", "filename": "otro.pdf"})
	put("TOPNOTE1", map[string]any{"itemType": "note", "note": "<p>Nota suelta</p>"})
	f.a.refreshLibrary(0)
	f.tt.Frame()
	return f, fake
}

func (f *libFixture) itemIDByKey(key string) int64 {
	f.t.Helper()
	r, err := f.a.st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil || !r.Next() {
		f.t.Fatalf("item %s: %v", key, err)
	}
	return r.Int("id")
}

func (f *libFixture) itemParent(key string) int64 {
	f.t.Helper()
	r, err := f.a.st.Query(`SELECT parent AS p FROM items WHERE key=?`, key)
	if err != nil || !r.Next() {
		f.t.Fatalf("item %s: %v", key, err)
	}
	return r.Int("p")
}

func TestCreateParentManual(t *testing.T) {
	f, _ := parentFixture(t)
	f.click("escaneo.pdf")
	f.rightClick("escaneo.pdf")
	if !f.tt.HasText("创建上级条目…") {
		t.Fatalf("menu missing 创建上级条目…: %v", f.tt.Texts())
	}
	f.click("创建上级条目…")
	f.tt.Frame()
	if !f.tt.HasText("输入一个 DOI, ISBN, PMID, arXiv ID, 或 ADS Bibcode 来识别这个文件：") {
		t.Fatalf("dialog missing intro: %v", f.tt.Texts())
	}
	f.click("手动录入")
	f.a.settle()
	f.tt.Frame()
	parent := f.itemParent("TOPATT01")
	if parent == 0 {
		t.Fatal("attachment still top level")
	}
	r, err := f.a.st.Query(`SELECT type AS t, title AS ti FROM items WHERE id=?`, parent)
	if err != nil || !r.Next() {
		t.Fatalf("parent: %v", err)
	}
	if r.Str("t") != "document" || r.Str("ti") != "escaneo" {
		t.Fatalf("parent %q %q", r.Str("t"), r.Str("ti"))
	}
	if f.a.parent.open {
		t.Fatal("dialog left open")
	}
	if f.a.selID != parent || f.a.ed.key != "head" {
		t.Fatalf("selection %d edit %q", f.a.selID, f.a.ed.key)
	}
}

func TestCreateParentByIdentifier(t *testing.T) {
	f, fake := parentFixture(t)
	fake.found["10.5555/im2"] = []translate.Item{{"itemType": "book", "title": "Obra Inventada", "date": "2001"}}
	f.click("Otro escaneo")
	f.rightClick("Otro escaneo")
	f.click("创建上级条目…")
	f.tt.Frame()
	f.tt.Type("10.5555/im2")
	f.tt.Frame()
	f.click("确定")
	f.a.settle()
	f.tt.Frame()
	parent := f.itemParent("TOPATT02")
	if parent == 0 {
		t.Fatal("attachment still top level")
	}
	r, err := f.a.st.Query(`SELECT type AS t, title AS ti FROM items WHERE id=?`, parent)
	if err != nil || !r.Next() {
		t.Fatalf("parent: %v", err)
	}
	if r.Str("t") != "book" || r.Str("ti") != "Obra Inventada" {
		t.Fatalf("parent %q %q", r.Str("t"), r.Str("ti"))
	}
	if f.a.parent.open {
		t.Fatal("dialog left open")
	}
}

func TestCreateParentByIdentifierFails(t *testing.T) {
	f, _ := parentFixture(t)
	f.click("Otro escaneo")
	f.rightClick("Otro escaneo")
	f.click("创建上级条目…")
	f.tt.Frame()
	f.tt.Type("10.9999/nada")
	f.tt.Frame()
	f.click("确定")
	f.a.settle()
	f.tt.Frame()
	if !f.a.parent.open {
		t.Fatal("dialog closed on failure")
	}
	if f.a.parent.msg == "" || !f.tt.HasText(f.a.parent.msg) {
		t.Fatalf("no message: %q %v", f.a.parent.msg, f.tt.Texts())
	}
	if f.itemParent("TOPATT02") != 0 {
		t.Fatal("attachment reparented on failure")
	}
}

func TestCreateParentMultiple(t *testing.T) {
	f, _ := parentFixture(t)
	f.click("escaneo.pdf")
	f.clickWith(ui.Cmd, "Otro escaneo")
	f.rightClick("escaneo.pdf")
	if !f.tt.HasText("创建上级条目") {
		t.Fatalf("menu missing 创建上级条目: %v", f.tt.Texts())
	}
	f.click("创建上级条目")
	f.a.settle()
	f.tt.Frame()
	if f.a.parent.open {
		t.Fatal("dialog opened for multiple")
	}
	one, two := f.itemParent("TOPATT01"), f.itemParent("TOPATT02")
	if one == 0 || two == 0 || one == two {
		t.Fatalf("parents %d %d", one, two)
	}
	for _, id := range []int64{one, two} {
		r, err := f.a.st.Query(`SELECT type AS t FROM items WHERE id=?`, id)
		if err != nil || !r.Next() || r.Str("t") != "document" {
			t.Fatalf("parent %d not document", id)
		}
	}
}

func TestCreateParentKeepsCollections(t *testing.T) {
	f, fake := parentFixture(t)
	fake.found["10.5555/coll"] = []translate.Item{{"itemType": "book", "title": "Obra En Carpeta"}}
	coll, err := f.a.st.CreateCollection("Carpeta", 0)
	if err != nil {
		t.Fatal(err)
	}
	manual, lookup := f.itemIDByKey("TOPATT01"), f.itemIDByKey("TOPATT02")
	if _, err := f.a.st.AddToCollection(coll, []int64{manual, lookup}); err != nil {
		t.Fatal(err)
	}
	f.a.createManualParents([]int64{manual})
	if _, _, err := f.a.lookupParentItem(context.Background(), lookup, "10.5555/coll"); err != nil {
		t.Fatal(err)
	}
	f.a.settle()
	for _, key := range []string{"TOPATT01", "TOPATT02"} {
		parent := f.itemParent(key)
		if parent == 0 {
			t.Fatalf("%s still top level", key)
		}
		got, err := f.a.st.ItemCollections(parent)
		if err != nil || len(got) != 1 || got[0] != coll {
			t.Fatalf("%s parent collections %v %v", key, got, err)
		}
		got, err = f.a.st.ItemCollections(f.itemIDByKey(key))
		if err != nil || len(got) != 0 {
			t.Fatalf("%s child collections %v %v", key, got, err)
		}
	}
}
