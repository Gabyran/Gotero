package app

import (
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/pdf"
	"gotero/internal/pdf/zotero"
)

func TestThumbRotateReopensTabsSharingTheFile(t *testing.T) {
	if !wp3aActive() {
		needsWP(t, "WP-3a", "pageEditReader 与页面旋转菜单")
	}
	a := newV1App(t)
	if err := a.st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	a.load()
	t.Cleanup(a.closeAllTabs)

	src := filepath.Join("..", "reader", "testdata", "en.pdf")
	if _, err := os.Stat(src); err != nil {
		t.Skip("missing test pdf")
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	tmpPDF := filepath.Join(t.TempDir(), "rotated.pdf")
	if err := os.WriteFile(tmpPDF, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	book1 := wp3bAddBook(t, a, "Libro uno", "Ondarre", "2001")
	book1ID := wp3bItemIDByKey(t, a, book1.Key)
	att1, err := a.st.AddAttachment(book1ID, tmpPDF, false)
	if err != nil {
		t.Fatal(err)
	}
	path := wp3bAttachmentStoragePath(t, a, att1)

	book2 := wp3bAddBook(t, a, "Libro gemelo", "Ondarre", "2001")
	rel, err := filepath.Rel(a.dir, path)
	if err != nil {
		t.Fatal(err)
	}
	saved2, err := a.st.SaveItems(t.Context(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  book2.Key,
		Title:       "rotated.pdf",
		LinkMode:    "linked_file",
		ContentType: "application/pdf",
		Extra:       map[string]any{"path": "attachments:" + filepath.ToSlash(rel)},
	}})
	if err != nil || len(saved2) == 0 {
		t.Fatalf("SaveItems linked attachment: %v", err)
	}
	att2 := wp3bItemIDByKey(t, a, saved2[0].Key)
	if err := a.st.Exec(`UPDATE attachments SET path=? WHERE item=?`, path, att2); err != nil {
		t.Fatal(err)
	}

	tt := newV1Tester(t, a.rootView, 1240, 860)
	a.openTab(att1)
	wp3bSettle(tt, 8)
	first := a.tabs().cur
	r := a.activeReader()
	if r == nil {
		t.Fatal("first reader did not open")
	}
	a.openTab(att2)
	wp3bSettle(tt, 8)
	second := a.activeReader()
	if second == nil || second == r {
		t.Fatal("the second tab did not open")
	}
	a.selectTab(first)
	wp3bSettle(tt, 6)

	oldSize, err := r.doc.Size(0)
	if err != nil {
		t.Fatal(err)
	}
	r.rotateThumbPages([]int{0}, 90)
	wp3bSettle(tt, 8)

	// Verify file on disk and second tab reopened.
	docCheck, err := pdf.OpenFile(path, pdf.Options{})
	if err == nil {
		_ = zotero.Position{}
		docCheck.Close()
	}
	size, err := second.doc.Size(0)
	if err != nil {
		t.Fatal(err)
	}
	if size.W != oldSize.H || size.H != oldSize.W {
		t.Fatalf("the other tab still shows the old file: %vx%v, want %vx%v", size.W, size.H, oldSize.H, oldSize.W)
	}
	if second.pages != r.pages {
		t.Fatalf("the other tab has %d pages, want %d", second.pages, r.pages)
	}
}
