//go:build mygo_v0_pending

package app

import (
	"context"
	"testing"

	"gotero/internal/translate"
)

func taggedItems() []translate.Item {
	return []translate.Item{{
		"itemType": "journalArticle",
		"title":    "Item from bib file",
		"tags":     []any{map[string]any{"tag": "etiqueta", "type": 1}},
	}}
}

func tagTypes(t *testing.T, a *App) map[string]int64 {
	t.Helper()
	r, err := a.st.Query(`SELECT name, type FROM tags`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for r.Next() {
		out[r.Str("name")] = r.Int("type")
	}
	return out
}

func TestImportFilesTagsStayManualWhenAutomaticTagsOn(t *testing.T) {
	dir := t.TempDir()
	bib := tempImportFile(t, dir, "sample-bib.bib", sampleBibTex)
	tr := &fileTranslator{items: map[string][]translate.Item{"sample-bib.bib": taggedItems()}}
	a := importTestApp(t, tr)
	importWithDialog(t, a, bib)
	if got := tagTypes(t, a); got["etiqueta"] != 0 || len(got) != 1 {
		t.Fatalf("tags %v, want one manual tag", got)
	}
}

func TestLookupKeepsAutomaticTagsWhenOn(t *testing.T) {
	f, fake := lookupFixture(t)
	fake.found["10.5555/dos"] = []translate.Item{{
		"itemType": "book",
		"title":    "Obra de consulta",
		"tags":     []any{map[string]any{"tag": "etiqueta", "type": 0}},
	}}
	f.a.look.text = "10.5555/dos"
	f.a.addByIdentifiers()
	f.a.settle()
	items, err := f.a.st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Data.Title != "Obra de consulta" {
			continue
		}
		if len(it.Data.Tags) != 1 || it.Data.Tags[0].Tag != "etiqueta" || it.Data.Tags[0].Type != 1 {
			t.Fatalf("tags %v, want one automatic tag", it.Data.Tags)
		}
		return
	}
	t.Fatalf("lookup item not saved: %+v", items)
}
