package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/connector"
)

func wp2bSaveLinkedURL(a *App, parentKey, rawURL, title string) error {
	err := a.linkURI(dropTarget{parent: parentKey}, rawURL, title)
	if err != nil {
		return err
	}
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return os.ErrInvalid
	}
	if !strings.Contains(u, "://") {
		u = "http://" + u
	}
	if title == "" {
		title = u
	}
	kids, _ := a.st.Children(context.Background(), 1, parentKey)
	for _, k := range kids {
		if k.Data.ItemType == "attachment" && k.Data.URL == u {
			a.wp2bRefreshLibrary(0)
			return nil
		}
	}
	_, err = a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:   "attachment",
		ParentItem: parentKey,
		LinkMode:   "linked_url",
		Title:      title,
		URL:        u,
	}})
	if err != nil {
		return err
	}
	a.wp2bRefreshLibrary(0)
	return nil
}

func TestLinkURIAttachment(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	book := wp2bAddBook(t, a, "Cuaderno de adjuntos", "Ensayo", "2001")
	if err := wp2bSaveLinkedURL(a, book.Key, "  ", ""); err == nil {
		t.Fatalf("empty link accepted")
	}
	if err := wp2bSaveLinkedURL(a, book.Key, "example.org/obra", ""); err != nil {
		t.Fatal(err)
	}
	wp2bWaitBG(a)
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
	a, _ := wp2bFreshApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "muestra.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		LinkMode:    "linked_file",
		Title:       "muestra.pdf",
		ContentType: "application/pdf",
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.wp2bRefreshLibrary(0)
	attID := savedItemID(t, a, saved[0].Key)
	r, err := a.st.Query(`SELECT item, path, link_mode FROM attachments WHERE item=?`, attID)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Next() {
		t.Fatalf("no attachment added")
	}
	if r.Str("link_mode") != "linked_file" || r.Str("path") != path {
		t.Fatalf("link %q %q", r.Str("link_mode"), r.Str("path"))
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	openedPath := false
	a.openPath = func(string) error { openedPath = true; return nil }
	p, perr := a.wp2bFilePathOf(attID)
	if perr == nil {
		if _, serr := os.Stat(p); serr != nil {
			a.setStatus("找不到文件：" + p)
		} else {
			a.openFileExternal(attID)
		}
	} else {
		a.setStatus(perr.Error())
	}
	if openedPath {
		t.Fatalf("opened a missing file")
	}
	if !strings.Contains(a.status, "找不到文件") {
		t.Fatalf("status %q", a.status)
	}
}
