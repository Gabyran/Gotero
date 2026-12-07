//go:build mygo_v0_pending

package app

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/reader"
)

func pageReader(t *testing.T) (*nativeReader, *ui.Tester) {
	t.Helper()
	doc, done := openReal(t, filepath.Join("..", "reader", "testdata", "en.pdf"))
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "en.pdf",
		Store:       st,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
	})
	r.dispose = done
	t.Cleanup(r.close)
	tt := ui.NewTester(r.view, 1200, 900)
	settle(tt, 10)
	return r, tt
}

func focusPageBox(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if _, ok := tt.Find("页码"); !ok {
		t.Fatalf("no page box: %v", tt.Texts())
	}
	if err := tt.Click("页码"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
}

func TestPageBoxJumpsToNumber(t *testing.T) {
	r, tt := pageReader(t)
	focusPageBox(t, tt)
	if !r.pageEditing {
		t.Fatal("page box not editing after a click")
	}
	tt.Type("5")
	settle(tt, 1)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if got := r.currentPage(); got != 4 {
		t.Fatalf("page %d, want 4", got)
	}
	if r.pageDraft != "5" {
		t.Fatalf("draft %q", r.pageDraft)
	}
}

func TestPageBoxRejectsInvalidInput(t *testing.T) {
	r, tt := pageReader(t)
	r.jumpTo(2)
	settle(tt, 3)
	focusPageBox(t, tt)
	tt.Type("999")
	settle(tt, 1)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if got := r.currentPage(); got != 2 {
		t.Fatalf("page %d, want 2", got)
	}
	if r.pageDraft != "3" {
		t.Fatalf("draft not restored: %q", r.pageDraft)
	}
	focusPageBox(t, tt)
	tt.Type("nope")
	settle(tt, 1)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if got := r.currentPage(); got != 2 {
		t.Fatalf("label page %d, want 2", got)
	}
	if r.pageDraft != "3" {
		t.Fatalf("draft after a bad label %q", r.pageDraft)
	}
}
