package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

func nodeTranslate(t *testing.T) (*translate.Service, *translate.Repo) {
	t.Helper()
	return native.NewService(nil), nil
}

func exportFixture(t *testing.T) (*App, *fakeTranslator, connector.Item, int64) {
	t.Helper()
	a, fake := freshApp(t)
	svc, repo := nodeTranslate(t)
	fake.bridge = svc
	a.setTranslatorRepo(repo)
	a.st.SetPref("autoRenameFiles", "false")
	cid := addColl(t, a, "COLL0001", "Poesía")
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "journalArticle", Title: "A Study of Things", Collections: []string{"COLL0001"},
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Jane", LastName: "Doe"}},
		Tags:     []connector.Tag{{Tag: "poesía"}},
		Extra:    map[string]any{"date": "2020", "DOI": "10.1234/jt.2020.0042", "publicationTitle": "Journal of Testing", "volume": "12", "pages": "1-10"},
	}, {
		ItemType: "book", Title: "Fuera de la colección", Extra: map[string]any{"date": "1999"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.attachFile(context.Background(), dropTarget{lib: 1, parent: saved[0].Key}, copyFixture(t, "plain.pdf", "study.pdf"), false); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return a, fake, saved[0], cid
}

func TestExportFormats(t *testing.T) {
	a, _, item, cid := exportFixture(t)
	ids, err := a.st.TopItemIDs(cid)
	if err != nil || len(ids) != 1 {
		t.Fatalf("collection ids %v %v", ids, err)
	}
	formats := map[string]exportFormat{}
	for _, f := range a.exportFormats() {
		formats[f.label] = f
	}
	cases := map[string][]string{
		"BibTeX":     {"@article{", "title = {A {Study} of {Things}}", "author = {Doe, Jane}", "doi = {10.1234/jt.2020.0042}", "file = {PDF:", "study.pdf:application/pdf}", "keywords = {poesía}"},
		"RIS":        {"TY  - JOUR", "TI  - A Study of Things", "AU  - Doe, Jane", "DO  - 10.1234/jt.2020.0042", "SP  - 1", "EP  - 10", "KW  - poesía", "ER  - "},
		"CSL JSON":   {`"type": "article-journal"`, `"title": "A Study of Things"`, `"DOI": "10.1234/jt.2020.0042"`, `"family": "Doe"`},
		"Zotero RDF": {"<rdf:RDF", "<bib:Article", "<dc:title>A Study of Things</dc:title>", "<foaf:surname>Doe</foaf:surname>", "<z:Attachment rdf:about=\"#item_", "<dc:title>PDF</dc:title>", "study.pdf\"/>"},
	}
	for label, wants := range cases {
		f, ok := formats[label]
		if !ok {
			t.Fatalf("no %s translator among %d", label, len(formats))
		}
		out := filepath.Join(t.TempDir(), "out."+f.target)
		n, err := a.runExport(context.Background(), ids, nil, f, false, false, false, out)
		if err != nil || n != 1 {
			t.Fatalf("%s: %d %v", label, n, err)
		}
		data, _ := os.ReadFile(out)
		for _, w := range wants {
			if !strings.Contains(string(data), w) {
				t.Errorf("%s export missing %q:\n%s", label, w, data)
			}
		}
		if strings.Contains(string(data), "Fuera de la colección") {
			t.Errorf("%s exported an item outside the collection", label)
		}
		if label == "CSL JSON" {
			var arr []map[string]any
			if err := json.Unmarshal(data, &arr); err != nil || len(arr) != 1 {
				t.Errorf("CSL JSON is an array of one item: %v", err)
			}
		}
	}
	_ = item
}

func TestDropBibWithTranslators(t *testing.T) {
	a, _, _, cid := exportFixture(t)
	bib := filepath.Join(t.TempDir(), "refs.bib")
	os.WriteFile(bib, []byte("@book{elguera1977, title={Discurso de la lluvia}, author={Elguera, Tomás}, year={1977}, publisher={Tomás Machado}, note={Primera edición}}\n"), 0o644)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	x, y := center(t, tt, "Poesía")
	if !tt.DropFiles(ui.Point{X: x, Y: y}, bib) {
		t.Fatal("drop not taken")
	}
	a.settle()
	st := reopen(t, a)
	book := itemByTitle(t, st, "Discurso de la lluvia")
	if book.Data.ItemType != "book" || book.Data.Field("date") != "1977" || len(book.Data.Creators) != 1 || book.Data.Collections[0] != "COLL0001" {
		t.Fatalf("imported %+v", book.Data)
	}
	pending(t, st, book.Key)
	ids, _ := st.TopItemIDs(cid)
	if len(ids) != 2 {
		t.Fatalf("collection now holds %v", ids)
	}
}
