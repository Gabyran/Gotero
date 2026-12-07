package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/connector"
)

func linkedAttachment(t *testing.T, a *App, name, ct string) (int64, string) {
	t.Helper()
	book := addBook(t, a, "Cuaderno de formatos", "Ensayo", "2001")
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  book.Key,
		Title:       name,
		LinkMode:    "linked_file",
		ContentType: ct,
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return savedItemID(t, a, saved[0].Key), path
}

func TestEPUBAndSnapshotOpenWithSystemHandler(t *testing.T) {
	a, _ := freshApp(t)
	var opened []string
	a.openPath = func(p string) error { opened = append(opened, p); return nil }

	epubID, epubPath := linkedAttachment(t, a, "libro.epub", "application/epub+zip")
	htmlID, htmlPath := linkedAttachment(t, a, "pagina.html", "text/html")
	xhtmlID, xhtmlPath := linkedAttachment(t, a, "pagina.xhtml", "application/xhtml+xml")

	if a.epubOpensInSystem() || a.snapshotOpensInSystem() {
		t.Fatal("EPUB and snapshot handlers must default to the reader")
	}

	if err := a.st.SetPref(prefEPUBHandler, "system"); err != nil {
		t.Fatal(err)
	}
	a.openAttachment(epubID, "application/epub+zip")
	if len(opened) == 0 {
		needsWP(t, "WP-3a", "openAttachment")
	}
	if len(opened) != 1 || opened[0] != epubPath {
		t.Fatalf("EPUB opened %v, want %q", opened, epubPath)
	}

	a.openAttachment(xhtmlID, "application/xhtml+xml")
	if len(opened) != 1 {
		t.Fatalf("snapshot opened externally without the pref: %v", opened)
	}
	if tab := a.tabs().cur; tab == nil || tab.flow == nil {
		if parseAIMarkdown("x") == nil {
			needsWP(t, "WP-3b", "openTab")
		}
		t.Fatalf("snapshot did not open in a flow tab: status %q", a.status)
	}
	a.closeAllTabs()

	if err := a.st.SetPref(prefSnapshotHandler, "system"); err != nil {
		t.Fatal(err)
	}
	a.openAttachment(htmlID, "text/html")
	a.openAttachment(xhtmlID, "application/xhtml+xml")
	if len(opened) != 3 || opened[1] != htmlPath || opened[2] != xhtmlPath {
		t.Fatalf("snapshots opened %v, want %q and %q", opened[1:], htmlPath, xhtmlPath)
	}
}
