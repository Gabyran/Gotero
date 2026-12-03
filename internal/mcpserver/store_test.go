package mcpserver

import (
	"context"
	"path/filepath"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/store"
)

func TestSearchReturnsParentItemNotAttachment(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "gotero.sqlite"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()

	if _, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{Key: "PAPER001", ItemType: "journalArticle", Title: "Attention Is All You Need"},
		{Key: "ATTACH01", ItemType: "attachment", ParentItem: "PAPER001", Title: "Full Text PDF", ContentType: "application/pdf", LinkMode: "imported_url"},
	}); err != nil {
		t.Fatalf("save items: %v", err)
	}
	attachmentID, err := st.ItemIDByKey(1, "ATTACH01")
	if err != nil || attachmentID == 0 {
		t.Fatalf("attachment id = %d, err = %v", attachmentID, err)
	}
	if err := st.SetItemFullText(attachmentID, "the attention mechanism replaces recurrence"); err != nil {
		t.Fatalf("set fulltext: %v", err)
	}

	if _, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{Key: "TRASH001", ItemType: "journalArticle", Title: "Attention draft notes"},
	}); err != nil {
		t.Fatalf("save trashed item: %v", err)
	}
	trashID, err := st.ItemIDByKey(1, "TRASH001")
	if err != nil || trashID == 0 {
		t.Fatalf("trashed item id = %d, err = %v", trashID, err)
	}
	if err := st.TrashItems([]int64{trashID}); err != nil {
		t.Fatalf("trash item: %v", err)
	}

	backend := NewStoreBackend(st, 1)
	items, err := backend.SearchItems(ctx, "attention", 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("results = %+v", items)
	}
	paper := items[0]
	if paper.Key != "PAPER001" {
		t.Fatalf("result key = %q, results = %+v", paper.Key, items)
	}
	if paper.ItemType == "attachment" {
		t.Fatalf("result is an attachment: %+v", paper)
	}
}
