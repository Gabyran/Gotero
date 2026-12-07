//go:build mygo_v0_pending

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
)

func addTextAttachment(t *testing.T, a *App, title string) (connector.Item, int64) {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		Title:       title,
		LinkMode:    "imported_file",
		ContentType: "text/plain",
		Filename:    title + ".txt",
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return saved[0], savedItemID(t, a, saved[0].Key)
}

func TestItemMenuAddNoteCreatesChildNote(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Cuaderno de notas", "Ensayo", "2001")
	tt := ui.NewTester(a.view, 1240, 780)
	if err := tt.Click("Cuaderno de notas"); err != nil {
		t.Fatal(err)
	}
	if err := tt.RightClick("Cuaderno de notas"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	texts := tt.Texts()
	if !slices.Contains(texts, "添加笔记") {
		t.Fatalf("menu lacks 添加笔记: %v", texts)
	}
	if slices.Contains(texts, "从批注添加笔记") {
		t.Fatalf("item without annotations shows 从批注添加笔记: %v", texts)
	}
	if slices.Contains(texts, "重建条目索引") {
		t.Fatalf("regular item shows 重建条目索引: %v", texts)
	}
	if err := tt.Click("添加笔记"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	kids, err := a.st.Children(context.Background(), 1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	for _, k := range kids {
		if k.Data.ItemType == "note" {
			notes = append(notes, k.Key)
		}
	}
	if len(notes) != 1 {
		t.Fatalf("child notes %v", notes)
	}
}
