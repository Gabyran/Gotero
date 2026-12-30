package store_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"gotero/internal/store"
	"gotero/internal/sync"
)

func seedPublicationSortStore(t *testing.T) (*store.Store, map[string]int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 1)`); err != nil {
		t.Fatal(err)
	}
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	ctx := context.Background()
	items := []map[string]any{
		{"key": "PUBJRNL1", "itemType": "journalArticle", "title": "Journal", "publicationTitle": "Nature"},
		{"key": "PUBCONF1", "itemType": "conferencePaper", "title": "Conf Proc", "proceedingsTitle": "CVPR 2024", "conferenceName": "CVPR"},
		{"key": "PUBCONF2", "itemType": "conferencePaper", "title": "Conf Name", "conferenceName": "NeurIPS 2024"},
		{"key": "PUBTHES1", "itemType": "thesis", "title": "Thesis", "university": "Tsinghua University"},
		{"key": "PUBBKSC1", "itemType": "bookSection", "title": "Chapter", "bookTitle": "Handbook of AI"},
		{"key": "PUBPREP1", "itemType": "preprint", "title": "Preprint", "repository": "arXiv"},
		{"key": "PUBWEBP1", "itemType": "webpage", "title": "Web", "websiteTitle": "Zotero Docs"},
		{"key": "PUBREPT1", "itemType": "report", "title": "Report", "institution": "MIT CSAIL"},
		{"key": "PUBEMPT1", "itemType": "journalArticle", "title": "Empty Journal", "publisher": "Elsevier"},
	}
	for _, d := range items {
		if err := st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: d["key"].(string), Version: 1, Synced: true, Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	ids := map[string]int64{}
	r, err := st.Query(`SELECT id, key FROM items WHERE deleted=0`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		ids[r.Str("key")] = r.Int("id")
	}
	return st, ids
}

func TestListItemsSortPublicationTitleAcrossItemTypes(t *testing.T) {
	st, ids := seedPublicationSortStore(t)
	keyByID := make(map[int64]string, len(ids))
	for k, id := range ids {
		keyByID[id] = k
	}

	asc, err := st.ListItems(store.CollAll, "publicationTitle", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	gotAsc := make([]string, len(asc))
	for i, row := range asc {
		gotAsc[i] = keyByID[row.ID]
	}
	wantAsc := []string{
		"PUBCONF1",
		"PUBBKSC1",
		"PUBREPT1",
		"PUBJRNL1",
		"PUBCONF2",
		"PUBTHES1",
		"PUBWEBP1",
		"PUBPREP1",
		"PUBEMPT1",
	}
	if !slices.Equal(gotAsc, wantAsc) {
		t.Fatalf("asc order = %v, want %v", gotAsc, wantAsc)
	}

	desc, err := st.ListItems(store.CollAll, "publicationTitle", true, 0)
	if err != nil {
		t.Fatal(err)
	}
	gotDesc := make([]string, len(desc))
	for i, row := range desc {
		gotDesc[i] = keyByID[row.ID]
	}
	wantDesc := []string{
		"PUBEMPT1",
		"PUBPREP1",
		"PUBWEBP1",
		"PUBTHES1",
		"PUBCONF2",
		"PUBJRNL1",
		"PUBREPT1",
		"PUBBKSC1",
		"PUBCONF1",
	}
	if !slices.Equal(gotDesc, wantDesc) {
		t.Fatalf("desc order = %v, want %v", gotDesc, wantDesc)
	}
}

func TestListItemsSortPublisherUsesBaseMappedFields(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 1)`); err != nil {
		t.Fatal(err)
	}
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	ctx := context.Background()
	items := []map[string]any{
		{"key": "PBLBOOK1", "itemType": "book", "title": "Book", "publisher": "MIT Press"},
		{"key": "PBLTHES1", "itemType": "thesis", "title": "Thesis", "university": "Stanford"},
		{"key": "PBLREPT1", "itemType": "report", "title": "Report", "institution": "RAND"},
		{"key": "PBLPREP1", "itemType": "preprint", "title": "Preprint", "repository": "arXiv"},
		{"key": "PBLEMPT1", "itemType": "book", "title": "No Pub"},
	}
	for _, d := range items {
		if err := st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: d["key"].(string), Version: 1, Synced: true, Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	keyByID := map[int64]string{}
	r, err := st.Query(`SELECT id, key FROM items WHERE deleted=0`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		keyByID[r.Int("id")] = r.Str("key")
	}

	rows, err := st.ListItems(store.CollAll, "publisher", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(rows))
	for i, row := range rows {
		got[i] = keyByID[row.ID]
	}
	want := []string{"PBLBOOK1", "PBLREPT1", "PBLTHES1", "PBLPREP1", "PBLEMPT1"}
	if !slices.Equal(got, want) {
		t.Fatalf("publisher asc order = %v, want %v", got, want)
	}
}
