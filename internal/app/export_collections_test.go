//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/store"
	"gotero/internal/translate/native"
)

func exportCollFixture(t *testing.T) *App {
	t.Helper()
	a, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	a.st.SetPref("autoRenameFiles", "false")
	return a
}

func rdfBlock(t *testing.T, data, open, close string) string {
	t.Helper()
	i := strings.Index(data, open)
	if i < 0 {
		t.Fatalf("no %q in:\n%s", open, data)
	}
	j := strings.Index(data[i:], close)
	if j < 0 {
		t.Fatalf("unclosed %q in:\n%s", open, data)
	}
	return data[i : i+j]
}

func rdfItemResource(t *testing.T, block string) string {
	t.Helper()
	const marker = `rdf:resource="`
	i := strings.Index(block, marker+`#item_`)
	if i < 0 {
		t.Fatalf("no item in collection block:\n%s", block)
	}
	rest := block[i+len(marker):]
	return rest[:strings.Index(rest, `"`)]
}

func TestExportCollectionsWithSubcollections(t *testing.T) {
	a := exportCollFixture(t)
	top := addColl(t, a, "COLLTOP1", "Serie")
	sub, err := a.st.CreateCollection("Parte", top)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{
		{ItemType: "book", Title: "Primer tomo", Extra: map[string]any{"date": "2001"}},
		{ItemType: "book", Title: "Segundo tomo", Extra: map[string]any{"date": "2002"}},
		{ItemType: "book", Title: "Fuera de la serie", Extra: map[string]any{"date": "2003"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	idA, _ := a.st.ItemIDByKey(1, saved[0].Key)
	idB, _ := a.st.ItemIDByKey(1, saved[1].Key)
	if _, err := a.st.AddToCollection(top, []int64{idA}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.AddToCollection(sub, []int64{idB}); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)

	ids, err := a.st.TopItemIDs(top)
	if err != nil || len(ids) != 2 {
		t.Fatalf("collection items %v %v", ids, err)
	}
	colls, err := a.exportCollections(top)
	if err != nil {
		t.Fatal(err)
	}
	if len(colls) != 1 || colls[0].Name != "Serie" || len(colls[0].Children) != 1 || colls[0].Children[0].Name != "Parte" {
		t.Fatalf("collection tree %+v", colls)
	}

	out := filepath.Join(t.TempDir(), "serie.rdf")
	f := exportFormatByLabel(t, a, "Zotero RDF")
	if n, err := a.runExport(context.Background(), ids, colls, f, false, false, false, out); err != nil || n != 2 {
		t.Fatalf("export %d %v", n, err)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	data := string(raw)

	serie := rdfBlock(t, data, fmt.Sprintf(`rdf:about="#collection_%d">`, top), "</z:Collection>")
	parte := rdfBlock(t, data, fmt.Sprintf(`rdf:about="#collection_%d">`, sub), "</z:Collection>")
	for block, want := range map[string]string{serie: "Serie", parte: "Parte"} {
		if !strings.Contains(block, "<dc:title>"+want+"</dc:title>") {
			t.Errorf("collection %q title missing:\n%s", want, block)
		}
	}
	if !strings.Contains(serie, fmt.Sprintf(`<dcterms:hasPart rdf:resource="#collection_%d"/>`, sub)) {
		t.Errorf("parent collection does not link its subcollection:\n%s", serie)
	}
	itemA := rdfItemResource(t, serie)
	itemB := rdfItemResource(t, parte)
	if itemA == itemB {
		t.Fatalf("both collections link the same item %q", itemA)
	}
	if !strings.Contains(rdfBlock(t, data, fmt.Sprintf(`rdf:about="%s">`, itemA), "</bib:Book>"), "Primer tomo") {
		t.Errorf("top collection holds the wrong item %q:\n%s", itemA, data)
	}
	if !strings.Contains(rdfBlock(t, data, fmt.Sprintf(`rdf:about="%s">`, itemB), "</bib:Book>"), "Segundo tomo") {
		t.Errorf("subcollection holds the wrong item %q:\n%s", itemB, data)
	}
	if strings.Contains(data, "Fuera de la serie") {
		t.Errorf("exported an item outside the collection:\n%s", data)
	}

	if formatExportsCollections(exportFormatByLabel(t, a, "CSL JSON")) {
		t.Error("CSL JSON must not receive collections")
	}

	bib := exportFormatByLabel(t, a, "BibTeX")
	bibOut := filepath.Join(t.TempDir(), "serie.bib")
	if n, err := a.runExport(context.Background(), ids, colls, bib, false, false, false, bibOut); err != nil || n != 2 {
		t.Fatalf("bibtex export %d %v", n, err)
	}
	bibData, err := os.ReadFile(bibOut)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(bibData), "@book{"); got != 2 {
		t.Errorf("BibTeX has %d entries:\n%s", got, bibData)
	}
	if strings.Contains(strings.ToLower(string(bibData)), "collection") {
		t.Errorf("BibTeX export picked up collections:\n%s", bibData)
	}
}

func TestImportCollectionsFromRDF(t *testing.T) {
	a := exportCollFixture(t)
	top := addColl(t, a, "COLLTOP1", "Serie")
	sub, err := a.st.CreateCollection("Parte", top)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{
		{ItemType: "book", Title: "Primer tomo", Extra: map[string]any{"date": "2001"}},
		{ItemType: "book", Title: "Segundo tomo", Extra: map[string]any{"date": "2002"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	idA, _ := a.st.ItemIDByKey(1, saved[0].Key)
	idB, _ := a.st.ItemIDByKey(1, saved[1].Key)
	if _, err := a.st.AddToCollection(top, []int64{idA}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.AddToCollection(sub, []int64{idB}); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)

	ids, _ := a.st.TopItemIDs(top)
	colls, err := a.exportCollections(top)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "serie.rdf")
	f := exportFormatByLabel(t, a, "Zotero RDF")
	if _, err := a.runExport(context.Background(), ids, colls, f, false, false, false, out); err != nil {
		t.Fatal(err)
	}

	before := map[int64]bool{}
	list, err := a.st.ListCollections()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		before[c.ID] = true
	}

	a.importPath(out)
	a.settle()
	if !strings.Contains(a.status, "已导入 2 个条目") {
		t.Fatalf("import status %q", a.status)
	}

	list, err = a.st.ListCollections()
	if err != nil {
		t.Fatal(err)
	}
	var added []store.Collection
	for _, c := range list {
		if !before[c.ID] {
			added = append(added, c)
		}
	}
	if len(added) != 3 {
		t.Fatalf("imported collections %+v", added)
	}
	var file, serie, parte store.Collection
	for _, c := range added {
		switch c.Name {
		case "serie":
			file = c
		case "Serie":
			serie = c
		case "Parte":
			parte = c
		}
	}
	if file.ID == 0 || serie.ID == 0 || parte.ID == 0 || file.Parent != 0 || serie.Parent != file.ID || parte.Parent != serie.ID {
		t.Fatalf("imported tree %+v", added)
	}
	if file.Count != 0 || serie.Count != 1 || parte.Count != 1 {
		t.Fatalf("imported counts %+v", added)
	}
	st := reopen(t, a)
	rows, err := st.ListItems(serie.ID, "title", false, 0)
	if err != nil || len(rows) != 1 || rows[0].Title != "Primer tomo" {
		t.Fatalf("imported top collection rows %+v %v", rows, err)
	}
	rows, err = st.ListItems(parte.ID, "title", false, 0)
	if err != nil || len(rows) != 1 || rows[0].Title != "Segundo tomo" {
		t.Fatalf("imported subcollection rows %+v %v", rows, err)
	}
}
