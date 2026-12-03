package store

import (
	"context"
	"testing"

	"gotero/internal/connector"
)

func TestItemParentFromParentID(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	if err := st.Exec(`INSERT INTO items(id, key, library, type, added, modified, title) VALUES(10, 'PARENT01', 1, 'book', '2024-01-01', '2024-01-01', 'Libro')`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO items(id, key, library, type, parent, added, modified) VALUES(11, 'NOTE0001', 1, 'note', 10, '2024-01-01', '2024-01-01')`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO notes(item, parent, title, html) VALUES(11, 10, 'vieja', '<p>vieja</p>')`); err != nil {
		t.Fatal(err)
	}
	note, err := st.Item(ctx, 1, "NOTE0001")
	if err != nil || note.Data.ParentItem != "PARENT01" {
		t.Fatalf("parent of imported note = %q %v", note.Data.ParentItem, err)
	}
	data := note.Data.Clone()
	data.Note = "<p>nueva</p>"
	if _, err := st.SaveItems(ctx, 1, []connector.ItemData{data}); err != nil {
		t.Fatal(err)
	}
	kids, err := st.Children(ctx, 1, "PARENT01")
	if err != nil || len(kids) != 1 || kids[0].Data.Note != "<p>nueva</p>" {
		t.Fatalf("children after save = %+v %v", kids, err)
	}
}
