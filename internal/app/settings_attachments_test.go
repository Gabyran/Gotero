//go:build mygo_v0_pending

package app

import (
	"context"
	"path/filepath"
	"testing"

	"gotero/internal/store"
	"gotero/internal/translate"
)

func reopenSettingsApp(t *testing.T, a *App) *App {
	t.Helper()
	if err := a.st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(a.dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &App{dir: a.dir, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1}
}

func TestSaveTranslatedHonorsDownloadAssociatedFiles(t *testing.T) {
	a := prefsTestApp(t)
	ctx := context.Background()
	item := translate.Item{"itemType": "book", "title": "Un libro"}
	child := translate.Item{
		"itemType":    "attachment",
		"parentItem":  "PARENT01",
		"title":       "PDF",
		"linkMode":    "imported_url",
		"contentType": "application/pdf",
		"url":         "https://www.example.com/libro.pdf",
	}

	n, err := a.saveTranslated(ctx, []translate.Item{item, child})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("saved %d items with downloadAssociatedFiles on", n)
	}
	items, err := a.st.Items(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("stored %d items, want 2: %v", len(items), items)
	}

	if err := a.st.SetPref(prefAssociated, "false"); err != nil {
		t.Fatal(err)
	}
	n, err = a.saveTranslated(ctx, []translate.Item{item, child})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("saved %d items with downloadAssociatedFiles off", n)
	}
	items, err = a.st.Items(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("stored %d items, want 3: %v", len(items), items)
	}
	attachments := 0
	for _, it := range items {
		if it.Data.ItemType == "attachment" {
			attachments++
		}
	}
	if attachments != 1 {
		t.Fatalf("stored %d attachments, want only the one from when the pref was on", attachments)
	}
}
