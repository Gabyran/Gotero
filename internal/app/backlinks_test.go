//go:build mygo_v0_pending

package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/sync"
)

func saveChildNote(t *testing.T, a *App, parent int64, html string) int64 {
	t.Helper()
	id, err := a.st.NewNote(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveNote(id, html); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return id
}

func TestBacklinksSectionShowsAndOpensNote(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "被引用的书", "Autora", "2001")
	source := addBook(t, a, "笔记所在的书", "Otro", "2002")
	parent := savedItemID(t, a, source.Key)
	note := saveChildNote(t, a, parent, `<div data-schema-version="9"><h1>引用笔记</h1><p>见 <a href="gotero://item/`+book.Key+`">这本书</a></p></div>`)
	target := savedItemID(t, a, book.Key)
	selectItemID(a, target)
	tt := ui.NewTester(a.view, 1240, 1600)
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("被谁引用") {
		t.Fatalf("backlinks section missing: %v", tt.Texts())
	}
	if !tt.HasText("引用笔记") {
		t.Fatalf("backlink note missing: %v", tt.Texts())
	}
	if err := tt.Click("引用笔记"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		tt.Frame()
	}
	if got := a.noteID(); got != note {
		t.Fatalf("opened note %d, want %d", got, note)
	}
}

func TestBacklinksFollowNoteEdits(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "会变的书", "Autora", "2001")
	source := addBook(t, a, "随手记", "Otro", "2002")
	note := saveChildNote(t, a, savedItemID(t, a, source.Key), `<div data-schema-version="9"><p>开头没有链接</p></div>`)
	target := savedItemID(t, a, book.Key)
	selectItemID(a, target)
	tt := ui.NewTester(a.view, 1240, 900)
	for range 2 {
		tt.Frame()
	}
	if tt.HasText("被谁引用") {
		t.Fatal("section shown without backlinks")
	}
	if err := a.st.SaveNote(note, `<div data-schema-version="9"><p>现在引用 <a href="zotero://select/library/items/`+book.Key+`">它</a></p></div>`); err != nil {
		t.Fatal(err)
	}
	a.bl = backlinksState{}
	a.loadBacklinks(target)
	for range 2 {
		tt.Frame()
	}
	if !tt.HasText("被谁引用") {
		t.Fatalf("section did not appear after save: %v", tt.Texts())
	}
}

func addAnnotationItem(t *testing.T, a *App, attKey, text, color string, typ int, page string) int64 {
	t.Helper()
	kind := map[int]string{1: "highlight", 2: "note", 5: "underline", 6: "text"}[typ]
	data := map[string]any{
		"itemType": "annotation", "parentItem": attKey, "annotationType": kind,
		"annotationText": text, "annotationColor": color, "annotationPageLabel": page,
		"dateAdded": "2024-05-01 00:00:00", "dateModified": "2024-05-01 00:00:00",
	}
	key := "ANNO" + strings.ToUpper(page+kind)
	if err := a.st.PutObject(context.Background(), sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem,
		&sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
	id, err := a.st.ItemIDByKey(1, key)
	if err != nil || id == 0 {
		t.Fatalf("annotation item: %d %v", id, err)
	}
	a.refreshLibrary(0)
	return id
}
