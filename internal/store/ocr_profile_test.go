package store

import (
	"context"
	"testing"

	"gotero/internal/sync"
)

func seedOCRProfileItem(t *testing.T, st *Store, key, title, language string) int64 {
	t.Helper()
	data := map[string]any{
		"itemType":     "journalArticle",
		"title":        title,
		"language":     language,
		"dateAdded":    "2026-01-01T00:00:00Z",
		"dateModified": "2026-01-02T00:00:00Z",
	}
	if err := st.PutObject(context.Background(), userLib, sync.TypeItem, &sync.Object{
		Key: key, Version: 1, Synced: true, Data: data,
	}); err != nil {
		t.Fatal(err)
	}
	id, err := st.itemID(userLib, key)
	if err != nil || id == 0 {
		t.Fatalf("itemID(%s) = %d, err=%v", key, id, err)
	}
	return id
}

func TestLibraryOCRProfileClassificationAndScannedPDFs(t *testing.T) {
	st := openTestStore(t)

	// Empty library produces zero profile.
	empty, err := st.LibraryOCRProfile()
	if err != nil {
		t.Fatal(err)
	}
	if empty.TotalItems != 0 || empty.PDFCount != 0 || empty.ScannedPDFCount != 0 {
		t.Fatalf("empty profile = %+v, want all zeros", empty)
	}

	// Seed mixed items: CJK via title, CJK via language tag, English, and accented Latin.
	seedOCRProfileItem(t, st, "CJK00001", "深度神经网络在古籍识别中的应用", "")
	seedOCRProfileItem(t, st, "CJK00002", "Survey on OCR", "zh-CN")
	seedOCRProfileItem(t, st, "ENG00001", "Attention Is All You Need", "en-US")
	seedOCRProfileItem(t, st, "ENG00002", "Deep Residual Learning for Image Recognition", "")
	seedOCRProfileItem(t, st, "LAT00001", "Analyse de la littérature française", "")
	seedOCRProfileItem(t, st, "LAT00002", "Einfuhrung in die Physik", "de-DE")

	// Seed two PDF attachments: one scanned (10 pages, 0 indexed chars), one text-native (10 pages, 12000 chars).
	if err := st.Exec(`INSERT INTO items(id, key, library, type, title, added, modified, listable, deleted) VALUES
		(901, 'ATT00001', 1, 'attachment', 'scan.pdf', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 0, 0),
		(902, 'ATT00002', 1, 'attachment', 'born-digital.pdf', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO attachments(item, parent, link_mode, content_type, path) VALUES
		(901, 0, 0, 'application/pdf', 'storage:scan.pdf'),
		(902, 0, 0, 'application/pdf', 'storage:born-digital.pdf')`); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO fulltext_doc(item, total_pages, indexed_pages, indexed_chars, total_chars) VALUES
		(901, 10, 10, 0, 0),
		(902, 10, 10, 12000, 12000)`); err != nil {
		t.Fatal(err)
	}

	p, err := st.LibraryOCRProfile()
	if err != nil {
		t.Fatal(err)
	}
	if p.TotalItems != 6 {
		t.Fatalf("TotalItems = %d, want 6", p.TotalItems)
	}
	if p.CJKItems != 2 {
		t.Fatalf("CJKItems = %d, want 2", p.CJKItems)
	}
	if p.EnglishItems != 2 {
		t.Fatalf("EnglishItems = %d, want 2", p.EnglishItems)
	}
	if p.AccentedLatin != 2 {
		t.Fatalf("AccentedLatin = %d, want 2", p.AccentedLatin)
	}
	if p.PDFCount != 2 || p.ScannedPDFCount != 1 {
		t.Fatalf("PDFCount=%d ScannedPDFCount=%d, want 2 / 1", p.PDFCount, p.ScannedPDFCount)
	}
}
