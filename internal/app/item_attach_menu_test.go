//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"gotero/internal/connector"
)

func TestLinkURIAttachment(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Cuaderno de adjuntos", "Ensayo", "2001")
	target := dropTarget{lib: 1, parent: book.Key}
	if err := a.linkURI(target, "  ", ""); err == nil {
		t.Fatalf("empty link accepted")
	}
	if err := a.linkURI(target, "example.org/obra", ""); err != nil {
		t.Fatal(err)
	}
	a.settle()
	kids, err := a.st.Children(context.Background(), 1, book.Key)
	if err != nil {
		t.Fatal(err)
	}
	var att connector.Item
	for _, k := range kids {
		if k.Data.ItemType == "attachment" {
			att = k
		}
	}
	if att.Key == "" {
		t.Fatalf("no attachment: %+v", kids)
	}
	if att.Data.LinkMode != "linked_url" || att.Data.URL != "http://example.org/obra" || att.Data.Title != "http://example.org/obra" {
		t.Fatalf("attachment %+v", att.Data)
	}
	attID := savedItemID(t, a, att.Key)
	if _, ok := a.kid[attID]; !ok {
		t.Fatalf("link not shown in the table")
	}
	r, err := a.st.Query(`SELECT link_mode FROM attachments WHERE item=?`, attID)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() || r.Str("link_mode") != "linked_url" {
		t.Fatalf("link mode %q (Zotero 3 is linked_url)", r.Str("link_mode"))
	}
	var opened []string
	a.openURL = func(u string) error { opened = append(opened, u); return nil }
	openedPath := false
	a.openPath = func(string) error { openedPath = true; return nil }
	a.openExternal(attID)
	if len(opened) != 1 || opened[0] != "http://example.org/obra" {
		t.Fatalf("opened %v", opened)
	}
	if openedPath {
		t.Fatalf("opened a file instead of the link")
	}
}

func TestAddLinkedFileKeepsPath(t *testing.T) {
	a, _ := freshApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "muestra.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{path}, nil
	}
	a.addFiles(0, true)
	a.settle()
	r, err := a.st.Query(`SELECT item, path, link_mode FROM attachments`)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatalf("no attachment added")
	}
	attID := r.Int("item")
	if r.Str("link_mode") != "linked_file" || r.Str("path") != path {
		t.Fatalf("link %q %q", r.Str("link_mode"), r.Str("path"))
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	openedPath := false
	a.openPath = func(string) error { openedPath = true; return nil }
	a.openFileExternal(attID)
	if openedPath {
		t.Fatalf("opened a missing file")
	}
	if !strings.Contains(a.status, "找不到文件") {
		t.Fatalf("status %q", a.status)
	}
}
