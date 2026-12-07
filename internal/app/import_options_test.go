package app

import (
	"context"
	"testing"

	"gotero/internal/translate"
)

func TestImportOptionsViewUncheckedKeepsFlat(t *testing.T) {
	dir := t.TempDir()
	bib := tempImportFile(t, dir, "sample-bib.bib", sampleBibTex)
	tr := &fileTranslator{items: map[string][]translate.Item{
		"sample-bib.bib": {{"itemType": "journalArticle", "title": "Item from bib file"}},
	}}
	a := importTestApp(t, tr)
	a.imp.impOpts = &importOptionsDialog{paths: []string{bib}, newColl: false}
	tt := newV1Tester(t, a.importOptionsView, 420, 160)
	tt.Frame()
	if err := tt.Click("继续"); err != nil {
		t.Fatal(err)
	}
	a.imp.wg.Wait()
	colls, err := a.st.Collections(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(colls) != 0 {
		t.Fatalf("collections %+v", colls)
	}
	items, err := a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items %+v", items)
	}
}
