//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/internal/translate"
)

func addRefreshTestBook(t *testing.T, a *App, title string, collID int64) int64 {
	t.Helper()
	id, err := a.st.CreateItem("book", collID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetField(id, "title", title); err != nil {
		t.Fatal(err)
	}
	return id
}

func addRefreshTestPDFAttachment(t *testing.T, a *App, parentKey, attKey, filename string) int64 {
	t.Helper()
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	att := map[string]any{
		"itemType":    "attachment",
		"parentItem":  parentKey,
		"linkMode":    "imported_file",
		"title":       filename,
		"contentType": "application/pdf",
		"filename":    filename,
	}
	if err := a.st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: attKey, Version: 1, Synced: true, Data: att}); err != nil {
		t.Fatal(err)
	}
	attDir := filepath.Join(a.dir, "storage", attKey)
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, filename), testPDFBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := a.st.ItemIDByKey(1, attKey)
	if err != nil || id == 0 {
		t.Fatalf("attachment %s id=%d err=%v", attKey, id, err)
	}
	return id
}

func TestRefreshKeepViewAndTabsOnImport(t *testing.T) {
	a, _ := freshApp(t)
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return demoReaderFor(t, a.st, tab.key, 5, nil), nil
	}

	collX, err := a.st.CreateCollection("Collection X", 0)
	if err != nil {
		t.Fatal(err)
	}
	alphaID := addRefreshTestBook(t, a, "Quantum Alpha", collX)
	_ = addRefreshTestBook(t, a, "Quantum Beta", collX)
	otherID := addRefreshTestBook(t, a, "Other Paper", 0)

	_, otherKey, err := a.st.ItemLibrary(otherID)
	if err != nil {
		t.Fatal(err)
	}
	attID := addRefreshTestPDFAttachment(t, a, otherKey, "ATTKEEP1", "paper.pdf")
	a.openTab(attID)
	ts := a.tabs()
	if len(ts.list) != 1 || ts.list[0].r == nil {
		t.Fatalf("expected 1 loaded tab, got len=%d", len(ts.list))
	}
	origTab := ts.list[0]
	origReader := origTab.r

	a.refreshLibrary(0)
	a.selectScope("coll", collX, "Collection X")
	a.srch.text = "Alpha"
	a.runFilter()
	if len(a.items) != 1 || a.items[0].ID != alphaID {
		t.Fatalf("filtered items = %+v, want only alphaID=%d", a.items, alphaID)
	}
	a.selectItem(0)
	if a.selID != alphaID {
		t.Fatalf("selID = %d, want %d", a.selID, alphaID)
	}

	_, _, err = a.saveTranslatedImport(
		context.Background(),
		1,
		collX,
		translate.ImportResult{
			Items: []translate.Item{{"itemType": "book", "title": "Alpha Imported"}},
		},
		"",
		"",
		false,
	)
	if err != nil {
		t.Fatal(err)
	}
	a.settle()

	wantScope := scope{kind: "coll", id: collX, name: "Collection X"}
	if a.cur != wantScope {
		t.Fatalf("cur scope = %+v, want %+v", a.cur, wantScope)
	}
	if a.srch.text != "Alpha" {
		t.Fatalf("search text = %q, want %q", a.srch.text, "Alpha")
	}
	if a.selID != alphaID {
		t.Fatalf("selID = %d, want %d", a.selID, alphaID)
	}
	var sawImported bool
	for _, row := range a.items {
		if row.Title == "Alpha Imported" {
			sawImported = true
		}
	}
	if !sawImported {
		t.Fatalf("imported item not refreshed into filtered collection view: %+v", a.items)
	}
	if len(ts.list) != 1 || ts.list[0] != origTab {
		t.Fatalf("tab list replaced: len=%d tab=%v orig=%v", len(ts.list), ts.list, origTab)
	}
	if origTab.r == nil || origTab.r != origReader || origReader.closed {
		t.Fatalf("existing tab reader unexpectedly replaced/closed: r=%v orig=%v closed=%v", origTab.r, origReader, origReader.closed)
	}
}

func TestCloseAllTabReadersOnLoad(t *testing.T) {
	a, _ := freshApp(t)
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return demoReaderFor(t, a.st, tab.key, 4, nil), nil
	}
	bookID := addRefreshTestBook(t, a, "Reader Book", 0)
	_, bookKey, err := a.st.ItemLibrary(bookID)
	if err != nil {
		t.Fatal(err)
	}
	attID := addRefreshTestPDFAttachment(t, a, bookKey, "ATTCLOS1", "reader.pdf")

	a.openTab(attID)
	ts := a.tabs()
	if len(ts.list) != 1 || ts.list[0].r == nil {
		t.Fatalf("expected 1 loaded tab, got len=%d", len(ts.list))
	}
	r1 := ts.list[0].r
	a.closeAllTabReaders()
	if len(ts.list) != 1 {
		t.Fatalf("closeAllTabReaders mutated list len=%d, want 1", len(ts.list))
	}
	if !r1.closed {
		t.Fatal("closeAllTabReaders did not close tab reader")
	}

	// Re-open cleanly, then verify load() closes the old reader before restoreTabSession().
	a.closeAllTabs()
	a.openTab(attID)
	if len(ts.list) != 1 || ts.list[0].r == nil {
		t.Fatalf("expected reopened loaded tab, got len=%d", len(ts.list))
	}
	r2 := ts.list[0].r
	a.load()
	if !r2.closed {
		t.Fatal("load() did not close previous tab reader before restoreTabSession")
	}
}

func TestDeleteAndRestoreSelectsNeighbor(t *testing.T) {
	a, _ := freshApp(t)
	alpha := addRefreshTestBook(t, a, "01 Alpha", 0)
	beta := addRefreshTestBook(t, a, "02 Beta", 0)
	gamma := addRefreshTestBook(t, a, "03 Gamma", 0)
	delta := addRefreshTestBook(t, a, "04 Delta", 0)
	a.refreshLibrary(0)
	if len(a.items) != 4 {
		t.Fatalf("got %d items, want 4", len(a.items))
	}

	if got := a.neighborAfter([]int64{alpha, gamma}); got != delta {
		t.Fatalf("neighborAfter(alpha, gamma) = %d, want delta (%d)", got, delta)
	}
	if got := a.neighborAfter([]int64{beta, delta}); got != alpha {
		t.Fatalf("neighborAfter(beta, delta) = %d, want alpha (%d)", got, alpha)
	}
	if got := a.neighborAfter([]int64{alpha, beta, gamma, delta}); got != 0 {
		t.Fatalf("neighborAfter(all) = %d, want 0", got)
	}

	// Trash middle item -> selects next item (Gamma).
	a.selectItem(1)
	if a.selID != beta {
		t.Fatalf("selID = %d, want beta (%d)", a.selID, beta)
	}
	a.ask("trash", []int64{beta}, 0)
	a.doAsk()
	if a.selID != gamma {
		t.Fatalf("after trashing beta, selID = %d, want gamma (%d)", a.selID, gamma)
	}

	// Trash last item (Delta) -> selects previous item (Gamma).
	a.selectItem(2)
	if a.selID != delta {
		t.Fatalf("selID = %d, want delta (%d)", a.selID, delta)
	}
	a.ask("trash", []int64{delta}, 0)
	a.doAsk()
	if a.selID != gamma {
		t.Fatalf("after trashing last delta, selID = %d, want gamma (%d)", a.selID, gamma)
	}

	// Restore Beta in trash -> selects neighbor Delta.
	a.goNav("trash")
	if len(a.items) != 2 {
		t.Fatalf("trash items = %d, want 2", len(a.items))
	}
	a.restore([]int64{beta})
	if a.selID != delta {
		t.Fatalf("after restoring beta, selID = %d, want delta (%d)", a.selID, delta)
	}

	// Erase last remaining item in trash -> selID = 0.
	a.ask("erase", []int64{delta}, 0)
	a.doAsk()
	if a.selID != 0 {
		t.Fatalf("after erasing last trash item, selID = %d, want 0", a.selID)
	}

	// Trash Alpha and Gamma, then erase Alpha in trash -> selects Gamma.
	a.selectScope("lib", store.CollAll, tr(libName))
	a.ask("trash", []int64{alpha, gamma}, 0)
	a.doAsk()
	a.goNav("trash")
	a.ask("erase", []int64{alpha}, 0)
	a.doAsk()
	if a.selID != gamma {
		t.Fatalf("after erasing alpha in trash, selID = %d, want gamma (%d)", a.selID, gamma)
	}
}

func TestLoadListCollectionsErrorNoFatal(t *testing.T) {
	a, _ := freshApp(t)
	if err := a.st.Exec(`DROP TABLE collections`); err != nil {
		t.Fatal(err)
	}
	a.status = ""
	a.load()
	if a.status == "" {
		t.Fatal("expected error status when ListCollections fails")
	}
}
