package app

import (
	"context"
	"path/filepath"
	"testing"

	"gotero/internal/store"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

func z11NotesCollectionCountByName(t *testing.T, a *App, name string) (store.Collection, bool) {
	t.Helper()
	list, err := a.st.ListCollections()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Name == name {
			return c, true
		}
	}
	return store.Collection{}, false
}

func TestZ11NotesImportRDFWithChildNoteDoesNotFlattenIntoWrapperCollection(t *testing.T) {
	a, _, cid := exportOptionFixture(t)
	sub, err := a.st.CreateCollection("Sonetos", cid)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := a.st.TopItemIDs(cid)
	if err != nil || len(ids) != 1 {
		t.Fatalf("top ids %v %v", ids, err)
	}
	if _, err := a.st.AddToCollection(sub, ids); err != nil {
		t.Fatal(err)
	}
	if err := a.st.RemoveFromCollection(cid, ids); err != nil {
		t.Fatal(err)
	}
	colls, err := a.exportCollections(cid)
	if err != nil {
		t.Fatal(err)
	}
	if len(colls) != 1 || colls[0].Name != "Poesía" || len(colls[0].Children) != 1 || colls[0].Children[0].Name != "Sonetos" {
		t.Fatalf("exported colls = %+v", colls)
	}

	out := filepath.Join(t.TempDir(), "Bundle.rdf")
	f := exportFormatByLabel(t, a, "Zotero RDF")
	if _, err := a.runExport(context.Background(), ids, colls, f, true, false, true, out); err != nil {
		t.Fatal(err)
	}
	dir, _ := exportBundle(out)

	b, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	if _, err := b.importOneFile(filepath.Join(dir, "Bundle.rdf"), 1, 0); err != nil {
		t.Fatal(err)
	}

	wrapper, ok := z11NotesCollectionCountByName(t, b, "Bundle")
	if !ok {
		t.Fatal("missing wrapper collection Bundle")
	}
	poesia, ok := z11NotesCollectionCountByName(t, b, "Poesía")
	if !ok {
		t.Fatal("missing Poesía collection")
	}
	sonetos, ok := z11NotesCollectionCountByName(t, b, "Sonetos")
	if !ok {
		t.Fatal("missing Sonetos subcollection")
	}

	if wrapper.Count != 0 {
		t.Fatalf("wrapper collection Bundle has %d items, want 0", wrapper.Count)
	}
	r, err := b.st.Query(`SELECT COUNT(*) AS n FROM collection_items WHERE coll=?`, wrapper.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Next() && r.Int("n") != 0 {
		t.Fatalf("wrapper collection Bundle has %d raw collection_items rows, want 0", r.Int("n"))
	}
	if poesia.Count != 0 {
		t.Fatalf("Poesía has %d direct items, want 0", poesia.Count)
	}
	if sonetos.Count != 1 {
		t.Fatalf("Sonetos has %d items, want 1", sonetos.Count)
	}
}

func TestZ11NotesImportTreeWithChildItemsDoesNotAddChildrenToWrapper(t *testing.T) {
	dir := t.TempDir()
	path := tempImportFile(t, dir, "nested-notes.rdf", "<rdf/>")
	res := &translate.ImportResult{
		Items: []translate.Item{
			{"key": "AAAAAAA1", "itemType": "book", "title": "Parent book"},
			{"key": "AAAAAAA2", "itemType": "book", "title": "Child coll book"},
			{"key": "NOTE0001", "itemType": "note", "parentItem": "AAAAAAA1", "note": "<p>Child note</p>"},
		},
		Collections: []translate.Collection{{
			Name:  "Serie",
			Items: []string{"AAAAAAA1"},
			Children: []translate.Collection{{
				Name:  "Parte",
				Items: []string{"AAAAAAA2"},
			}},
		}},
	}
	a := placementApp(t, res)
	importWithDialog(t, a, path)

	byName := collectionsByName(t, a, 1)
	wrapper := byName["nested-notes"]
	if wrapper.ID == 0 {
		t.Fatalf("missing wrapper collection in %+v", byName)
	}
	r, err := a.st.Query(`SELECT COUNT(*) AS n FROM collection_items WHERE coll=?`, wrapper.ID)
	if err != nil {
		t.Fatal(err)
	}
	if r.Next() && r.Int("n") != 0 {
		t.Fatalf("wrapper collection has %d collection_items rows (child note leaked into wrapper), want 0", r.Int("n"))
	}
}
