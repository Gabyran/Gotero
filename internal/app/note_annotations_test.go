package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"gotero/internal/reader"
)

func annotationsFixture(t *testing.T) (*App, []int64) {
	t.Helper()
	a := emptyApp(t)
	book := putBook(t, a, "Annotation Book", "Author", "2024")
	parentID := savedItemID(t, a, book.Key)
	attID := attachTestFile(t, a, book.Key, "paper.pdf", testPDFBytes(t))
	attKey, err := a.st.ItemKey(attID)
	if err != nil {
		t.Fatal(err)
	}
	put := func(key, typ, text, comment, page, sort string) {
		t.Helper()
		an := reader.Annotation{
			Key: key,
			Data: reader.AnnotationData{
				Key:                  key,
				ItemType:             "annotation",
				ParentItem:           attKey,
				AnnotationType:       typ,
				AnnotationText:       text,
				AnnotationComment:    comment,
				AnnotationColor:      "#ffd400",
				AnnotationPageLabel:  page,
				AnnotationSortIndex:  sort,
				AnnotationPosition:   `{"pageIndex":0,"rects":[]}`,
				AnnotationAuthorName: "Gabi",
			},
		}
		if err := a.st.SaveAnnotation(context.Background(), an); err != nil {
			t.Fatal(err)
		}
	}
	put("ANN00001", "highlight", "primera luz", "", "1", "00001")
	put("ANN00002", "highlight", "segunda luz", "mi comentario", "2", "00002")
	put("ANN00003", "underline", "tercera luz", "", "3", "00003")
	return a, []int64{parentID, attID}
}

func TestAnnotationsNoteHTML(t *testing.T) {
	if newNoteHTML("<p>x</p>", nil) == "" {
		t.Skip("WP-3b: reader_notehtml/reader_annot_merge 还没迁")
	}
	a, ids := annotationsFixture(t)
	attKey, err := a.st.ItemKey(ids[1])
	if err != nil {
		t.Fatal(err)
	}
	citOf, err := a.citationForItem(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	html, added, err := buildAnnotationsNoteHTML(a.st, []string{attKey}, citOf, time.Date(2024, 10, 1, 15, 11, 33, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if added != 3 {
		t.Fatalf("paragraphs %d", added)
	}
	for _, want := range []string{
		`<div data-citation-items="`,
		`data-schema-version="9"`,
		`<h1>批注<br>(2024/10/1 15:11:33)</h1>`,
		`class="highlight"`,
		`class="underline"`,
		`class="citation"`,
		`mi comentario`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("note lacks %s:\n%s", want, html)
		}
	}
	first, second, third := strings.Index(html, "primera luz"), strings.Index(html, "segunda luz"), strings.Index(html, "tercera luz")
	comment := strings.Index(html, "mi comentario")
	if first < 0 || second < 0 || third < 0 || !(first < second && second < comment && comment < third) {
		t.Fatalf("paragraphs out of order:\n%s", html)
	}
	raw, ok := uriDecode(html[strings.Index(html, `data-citation-items="`)+len(`data-citation-items="`):])
	if !ok || !strings.Contains(raw, "/items/") {
		t.Fatalf("citation items %q", raw)
	}
}
