package cite

import (
	"context"
	"fmt"
	"testing"
)

func TestBibliographyHTMLAndTextMatchesSeparate(t *testing.T) {
	ctx := context.Background()
	svc := newTestService(t)

	eng, err := svc.Acquire(ctx, "http://www.zotero.org/styles/apa", "en-US", "html")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := NewConverter("en-US")
	if err != nil {
		t.Fatal(err)
	}

	surnames := []string{"Smith", "García", "Müller", "Chen", "张", "李"}
	givens := []string{"Alice", "Alan", "Bob", "Carol", "三", "四"}
	var cslItems []map[string]any
	var ids []string
	for i := 0; i < 60; i++ {
		raw := map[string]any{
			"key": fmt.Sprintf("CIT%05d", i),
			"data": map[string]any{
				"itemType":         "journalArticle",
				"title":            fmt.Sprintf("Transformer Study %d for Medical Imaging", i),
				"publicationTitle": "Journal of Testing",
				"date":             fmt.Sprintf("%d", 2015+i%6),
				"creators": []any{
					map[string]any{"creatorType": "author", "firstName": givens[i%len(givens)], "lastName": surnames[i%len(surnames)]},
					map[string]any{"creatorType": "author", "firstName": givens[(i+2)%len(givens)], "lastName": surnames[(i+1)%len(surnames)]},
				},
			},
		}
		item, err := conv.ItemToCSL(raw)
		if err != nil {
			t.Fatal(err)
		}
		cslItems = append(cslItems, item)
		ids = append(ids, item["id"].(string))
	}

	if err := eng.Put(ctx, cslItems...); err != nil {
		t.Fatal(err)
	}
	htmlSep, err := eng.Bibliography(ctx, ids, "html")
	if err != nil {
		t.Fatal(err)
	}
	textSep, err := eng.Bibliography(ctx, ids, "text")
	if err != nil {
		t.Fatal(err)
	}
	dual, err := eng.BibliographyHTMLAndText(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if dual.HTML != htmlSep.Output {
		t.Fatalf("HTML mismatch between dual and separate")
	}
	if dual.Text != textSep.Output {
		t.Fatalf("Text mismatch between dual and separate")
	}
}
