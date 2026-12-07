//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"

	"gotero/internal/store"
	"gotero/internal/translate"
)

type treeTranslator struct {
	res *translate.ImportResult
}

func (t *treeTranslator) Import(context.Context, []byte, translate.ImportOptions) (*translate.ImportResult, error) {
	if t.res == nil {
		return nil, translate.ErrNoTranslator
	}
	return t.res, nil
}

func (t *treeTranslator) Export(context.Context, []translate.Item, translate.ExportOptions) (*translate.ExportResult, error) {
	return nil, translate.ErrNoTranslator
}

func (t *treeTranslator) Lookup(context.Context, string) (*translate.LookupResult, error) {
	return nil, translate.ErrNoTranslator
}

func placementApp(t *testing.T, res *translate.ImportResult) *App {
	t.Helper()
	a, _ := freshApp(t)
	tree := &treeTranslator{res: res}
	a.imp.translator = func(context.Context) (translate.Translator, func(), error) { return tree, func() {}, nil }
	return a
}

func sampleTreeResult() *translate.ImportResult {
	return &translate.ImportResult{
		Items: []translate.Item{
			{"key": "AAAAAAA1", "itemType": "book", "title": "In series"},
			{"key": "AAAAAAA2", "itemType": "book", "title": "In part"},
			{"key": "AAAAAAA3", "itemType": "book", "title": "Loose"},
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
}

func collectionsByName(t *testing.T, a *App, lib int64) map[string]store.Collection {
	t.Helper()
	list, err := a.st.ListCollectionsIn(lib)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]store.Collection, len(list))
	for _, c := range list {
		out[c.Name] = c
	}
	return out
}

func itemCollectionsIn(t *testing.T, a *App, lib int, title string) []int64 {
	t.Helper()
	ctx := context.Background()
	items, err := a.st.Items(ctx, lib)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Data.Title != title {
			continue
		}
		id, err := a.st.ItemIDByKey(lib, it.Key)
		if err != nil {
			t.Fatal(err)
		}
		colls, err := a.st.ItemCollections(id)
		if err != nil {
			t.Fatal(err)
		}
		return colls
	}
	t.Fatalf("item %q not imported", title)
	return nil
}

func TestImportCollectionsGoUnderFileNameCollection(t *testing.T) {
	dir := t.TempDir()
	path := tempImportFile(t, dir, "reading-list.rdf", "<rdf/>")
	a := placementApp(t, sampleTreeResult())
	importWithDialog(t, a, path)

	byName := collectionsByName(t, a, 1)
	file, serie, parte := byName["reading-list"], byName["Serie"], byName["Parte"]
	if file.ID == 0 || serie.ID == 0 || parte.ID == 0 {
		t.Fatalf("collections %+v", byName)
	}
	if file.Parent != 0 || serie.Parent != file.ID || parte.Parent != serie.ID {
		t.Fatalf("imported tree %+v", byName)
	}
	if file.Count != 1 || serie.Count != 1 || parte.Count != 1 {
		t.Fatalf("imported counts file=%d serie=%d parte=%d", file.Count, serie.Count, parte.Count)
	}
	if got := itemCollectionsIn(t, a, 1, "In series"); len(got) != 1 || got[0] != serie.ID {
		t.Fatalf("serie item collections %v", got)
	}
	if got := itemCollectionsIn(t, a, 1, "In part"); len(got) != 1 || got[0] != parte.ID {
		t.Fatalf("parte item collections %v", got)
	}
	if got := itemCollectionsIn(t, a, 1, "Loose"); len(got) != 1 || got[0] != file.ID {
		t.Fatalf("loose item collections %v", got)
	}
}

func TestImportWithoutNewCollectionUsesSelectedCollection(t *testing.T) {
	dir := t.TempDir()
	path := tempImportFile(t, dir, "reading-list.rdf", "<rdf/>")
	a := placementApp(t, sampleTreeResult())
	target := addColl(t, a, "TARGET01", "目标分类")
	if err := a.st.SetPref(prefImportNewCollection, "false"); err != nil {
		t.Fatal(err)
	}
	a.cur = scope{kind: "coll", id: target, name: "目标分类"}
	importWithDialog(t, a, path)

	byName := collectionsByName(t, a, 1)
	if len(byName) != 3 {
		t.Fatalf("collections %+v", byName)
	}
	serie, parte := byName["Serie"], byName["Parte"]
	if serie.Parent != target || parte.Parent != serie.ID {
		t.Fatalf("imported tree %+v", byName)
	}
	if got := itemCollectionsIn(t, a, 1, "In series"); len(got) != 1 || got[0] != serie.ID {
		t.Fatalf("serie item collections %v", got)
	}
	if got := itemCollectionsIn(t, a, 1, "Loose"); len(got) != 1 || got[0] != target {
		t.Fatalf("loose item collections %v", got)
	}
}

func TestImportCollectionsStayInTargetLibrary(t *testing.T) {
	for _, newColl := range []bool{true, false} {
		a := placementApp(t, sampleTreeResult())
		if err := a.st.Exec(`INSERT INTO libraries(id, type, version) VALUES(2, 'group', 0)`); err != nil {
			t.Fatal(err)
		}
		groupColl, err := a.st.CreateCollectionIn(2, "群组分类", 0)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.st.SetPref(prefImportNewCollection, boolPref(newColl)); err != nil {
			t.Fatal(err)
		}
		a.cur = scope{kind: "coll", id: groupColl, name: "群组分类"}
		dir := t.TempDir()
		path := tempImportFile(t, dir, "reading-list.rdf", "<rdf/>")
		importWithDialog(t, a, path)

		group := collectionsByName(t, a, 2)
		user := collectionsByName(t, a, 1)
		if len(user) != 0 {
			t.Fatalf("newColl=%v user library collections %+v", newColl, user)
		}
		root := groupColl
		if newColl {
			if group["reading-list"].ID == 0 || group["reading-list"].Parent != 0 {
				t.Fatalf("file collection %+v", group)
			}
			root = group["reading-list"].ID
		}
		serie, parte := group["Serie"], group["Parte"]
		if serie.Parent != root || parte.Parent != serie.ID {
			t.Fatalf("newColl=%v imported tree %+v", newColl, group)
		}
		if got := itemCollectionsIn(t, a, 2, "Loose"); len(got) != 1 || got[0] != root {
			t.Fatalf("newColl=%v loose item collections %v", newColl, got)
		}
		list1, err := a.st.Items(context.Background(), 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(list1) != 0 {
			t.Fatalf("newColl=%v user library items %+v", newColl, list1)
		}
	}
}
