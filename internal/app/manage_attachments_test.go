//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func linkedFixture(t *testing.T) (*App, int64, string) {
	t.Helper()
	a, _ := freshApp(t)
	book := addBook(t, a, "Libro enlazado", "Autora", "1998")
	bookID, err := a.st.ItemIDByKey(1, book.Key)
	if err != nil || bookID == 0 {
		t.Fatalf("book id %d %v", bookID, err)
	}
	src := filepath.Join(t.TempDir(), "enlazado.pdf")
	if err := os.WriteFile(src, []byte("%PDF-1.4 linked attachment"), 0o644); err != nil {
		t.Fatal(err)
	}
	att, err := a.st.AddAttachment(bookID, src, true)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return a, att, src
}

func TestConvertLinkedFilesToStored(t *testing.T) {
	a, att, src := linkedFixture(t)
	ctx := context.Background()
	converted, skipped := a.convertLinkedFiles([]int64{att}, false)
	if converted != 1 || skipped != 0 {
		t.Fatalf("converted %d skipped %d", converted, skipped)
	}
	file, err := a.st.AttachmentFile(att)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(file, "/enlazado.pdf") || filepath.IsAbs(file) {
		t.Fatalf("attachment file %q", file)
	}
	lib, key, err := a.st.ItemLibrary(att)
	if err != nil {
		t.Fatal(err)
	}
	item, err := a.st.Item(ctx, lib, key)
	if err != nil {
		t.Fatal(err)
	}
	if item.Data.LinkMode != "imported_file" || item.Data.Filename != "enlazado.pdf" {
		t.Fatalf("data %+v", item.Data)
	}
	stored := filepath.Join(a.dir, "storage", key, "enlazado.pdf")
	if data, err := os.ReadFile(stored); err != nil || string(data) != "%PDF-1.4 linked attachment" {
		t.Fatalf("stored file %q %v", data, err)
	}
	opened, err := a.filePathOf(att)
	if err != nil || opened != stored {
		t.Fatalf("filePathOf = %q %v", opened, err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("source removed without asking: %v", err)
	}
	pending(t, a.st, key)
}

func TestConvertLinkedFilesSkipsMissingSource(t *testing.T) {
	a, att, src := linkedFixture(t)
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	converted, skipped := a.convertLinkedFiles([]int64{att}, false)
	if converted != 0 || skipped != 1 {
		t.Fatalf("converted %d skipped %d", converted, skipped)
	}
	path, _, err := a.st.AttachmentPath(att)
	if err != nil {
		t.Fatal(err)
	}
	if path != src {
		t.Fatalf("record changed to %q", path)
	}
	lib, key, err := a.st.ItemLibrary(att)
	if err != nil {
		t.Fatal(err)
	}
	item, err := a.st.Item(context.Background(), lib, key)
	if err != nil {
		t.Fatal(err)
	}
	if item.Data.LinkMode != "linked_file" {
		t.Fatalf("link mode changed to %q", item.Data.LinkMode)
	}
}
