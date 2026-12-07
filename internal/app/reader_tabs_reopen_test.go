//go:build mygo_v0_pending

package app

import "testing"

func TestThumbRotateReopensTabsSharingTheFile(t *testing.T) {
	a, r, tt, path := pageEditReader(t, "rotated.pdf")
	first := a.tabs().cur
	book := addBook(t, a, "Libro gemelo", "Ondarre", "2001")
	att := addRelativeAttachment(t, a, book, "application/pdf", path)
	a.openTab(att)
	settle(tt, 8)
	second := a.activeReader()
	if second == nil || second == r {
		t.Fatal("the second tab did not open")
	}
	a.selectTab(first)
	settle(tt, 6)
	old := pdfPageSizeAt(t, path, 0)
	openThumbMenu(t, tt, r.pageLabelAt(0))
	if err := tt.Click("顺时针旋转"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 8)
	size, err := second.doc.Size(0)
	if err != nil {
		t.Fatal(err)
	}
	if size.W != old.H || size.H != old.W {
		t.Fatalf("the other tab still shows the old file: %vx%v, want %vx%v", size.W, size.H, old.H, old.W)
	}
	if second.pages != r.pages {
		t.Fatalf("the other tab has %d pages, want %d", second.pages, r.pages)
	}
}
