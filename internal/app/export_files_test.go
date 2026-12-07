//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/translate/native"
)

func exportFormatByLabel(t *testing.T, a *App, label string) exportFormat {
	t.Helper()
	for _, f := range a.exportFormats() {
		if f.label == label {
			return f
		}
	}
	t.Fatalf("no %s translator", label)
	return exportFormat{}
}

func exportFilesFixture(t *testing.T) (*App, connector.Item, int64) {
	t.Helper()
	a, fake := freshApp(t)
	fake.bridge = native.NewService(nil)
	a.st.SetPref("autoRenameFiles", "false")
	cid := addColl(t, a, "COLL0001", "Poesía")
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "journalArticle", Title: "A Study of Things", Collections: []string{"COLL0001"},
		Extra: map[string]any{"date": "2020", "publicationTitle": "Journal of Testing"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.attachFile(context.Background(), dropTarget{lib: 1, parent: saved[0].Key}, copyFixture(t, "plain.pdf", "study.pdf"), false); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return a, saved[0], cid
}

func TestExportFilesBundle(t *testing.T) {
	a, item, cid := exportFilesFixture(t)
	linked := copyFixture(t, "plain.pdf", "enlazado.pdf")
	if _, err := a.attachFile(context.Background(), dropTarget{lib: 1, parent: item.Key}, linked, true); err != nil {
		t.Fatal(err)
	}
	ids, err := a.st.TopItemIDs(cid)
	if err != nil || len(ids) != 1 {
		t.Fatalf("collection ids %v %v", ids, err)
	}
	kids, err := a.st.Children(context.Background(), 1, item.Key)
	if err != nil {
		t.Fatal(err)
	}
	var storedKey, linkedKey string
	for _, k := range kids {
		switch k.Data.LinkMode {
		case "imported_file":
			storedKey = k.Key
		case "linked_file":
			linkedKey = k.Key
		}
	}
	if storedKey == "" || linkedKey == "" {
		t.Fatalf("attachments %+v", kids)
	}
	base := t.TempDir()
	out := filepath.Join(base, "Poesía.rdf")
	f := exportFormatByLabel(t, a, "Zotero RDF")
	n, err := a.runExport(context.Background(), ids, nil, f, false, false, true, out)
	if err != nil || n != 1 {
		t.Fatalf("export: %d %v", n, err)
	}
	dir := filepath.Join(base, "Poesía")
	data, err := os.ReadFile(filepath.Join(dir, "Poesía.rdf"))
	if err != nil {
		t.Fatalf("export file: %v", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("export wrote a single file next to the bundle")
	}
	want := `rdf:resource="files/` + storedKey + `/study.pdf"`
	if !strings.Contains(string(data), want) {
		t.Fatalf("relative path %q missing:\n%s", want, data)
	}
	if strings.Contains(string(data), a.dir) {
		t.Fatalf("absolute path in export:\n%s", data)
	}
	copied, err := os.ReadFile(filepath.Join(dir, "files", storedKey, "study.pdf"))
	if err != nil {
		t.Fatalf("copied file: %v", err)
	}
	orig, err := os.ReadFile(filepath.Join(a.dir, "storage", storedKey, "study.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(copied, orig) {
		t.Fatalf("copied %d bytes, want %d", len(copied), len(orig))
	}
	if _, err := os.Stat(filepath.Join(dir, "files", linkedKey)); !os.IsNotExist(err) {
		t.Fatal("linked attachment was copied")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "files"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != storedKey {
		t.Fatalf("files dir holds %v", entries)
	}
	bib := exportFormatByLabel(t, a, "BibTeX")
	bibOut := filepath.Join(t.TempDir(), "Poesía.bib")
	if _, err := a.runExport(context.Background(), ids, nil, bib, false, false, true, bibOut); err != nil {
		t.Fatal(err)
	}
	bibData, err := os.ReadFile(filepath.Join(filepath.Dir(bibOut), "Poesía", "Poesía.bib"))
	if err != nil {
		t.Fatalf("bib export: %v", err)
	}
	if !strings.Contains(string(bibData), "PDF:files/"+storedKey+"/study.pdf:application/pdf") {
		t.Fatalf("bib file field:\n%s", bibData)
	}
}
