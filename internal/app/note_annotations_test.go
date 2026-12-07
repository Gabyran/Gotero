//go:build mygo_v0_pending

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
	a, ids := tabsApp(t, 1)
	st := a.st
	put := func(key, typ, text, comment, page, sort string) {
		t.Helper()
		a := reader.Annotation{
			Key: key,
			Data: reader.AnnotationData{
				Key:                  key,
				ItemType:             "annotation",
				ParentItem:           "ATT00001",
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
		if err := st.SaveAnnotation(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	put("ANN00001", "highlight", "primera luz", "", "1", "00001")
	put("ANN00002", "highlight", "segunda luz", "mi comentario", "2", "00002")
	put("ANN00003", "underline", "tercera luz", "", "3", "00003")
	ts := a.tabs()
	ts.load = func(tab *readerTab) (*nativeReader, error) {
		r := demoReaderFor(t, a.st, tab.key, 12, nil)
		r.opts.NoteDB = a.st
		r.opts.NoteHub = a.noteHub()
		r.opts.OnNoteSaved = a.noteSaved
		r.opts.OnShowItem = a.showItemInLibrary
		return r, nil
	}
	return a, ids
}

func TestAnnotationsNoteHTML(t *testing.T) {
	a, _ := annotationsFixture(t)
	citOf, err := a.citationForItem(itemIDByKey(t, a, "ITEM0001"))
	if err != nil {
		t.Fatal(err)
	}
	html, added, err := buildAnnotationsNoteHTML(a.st, []string{"ATT00001"}, citOf, time.Date(2024, 10, 1, 15, 11, 33, 0, time.UTC))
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
	if !ok || !strings.Contains(raw, "/items/ITEM0001") {
		t.Fatalf("citation items %q", raw)
	}
}
