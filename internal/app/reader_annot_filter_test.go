package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func annotFilterReader(t *testing.T) (*nativeReader, *ui.Tester) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	annots := reader.NewMemoryAnnotations()
	r := demoReaderFor(t, st, "ATT00001", 4, annots)
	t.Cleanup(r.close)
	seed := func(key, text, comment, color string, tags ...string) {
		t.Helper()
		a := nreader.Annotation{
			Key:          key,
			Type:         nreader.TypeHighlight,
			Text:         text,
			Comment:      comment,
			Color:        color,
			Page:         0,
			PageLabel:    "1",
			Rects:        []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 112}},
			DateAdded:    "2000-01-01T00:00:00Z",
			DateModified: "2000-01-01T00:00:00Z",
			Tags:         tags,
		}
		a.SortIndex = nreader.SortIndex(0, 0, a.Rects)
		if err := annots.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
			t.Fatal(err)
		}
	}
	seed("HLT00001", "la luz de la tarde", "", "#ffd400", "poesía")
	seed("HLT00002", "la sombra", "comentario", "#ff6666", "novela")
	seed("HLT00003", "el río", "", "#5fb236", "poesía")
	seed("HLT00004", "el mar", "", "#ffd400", "novela")
	r.loadAnnotations()
	r.sideOpen = true
	r.sideTab = 2
	tt := newV1Tester(t, wp3bSidebarHarness(r), 1400, 900)
	wp3bSettle(tt, 6)
	return r, tt
}

func shownCards(tt *ui.Tester, keys ...string) []string {
	var out []string
	for _, k := range keys {
		if _, ok := tt.Find("批注 " + k); ok {
			out = append(out, k)
		}
	}
	return out
}

func TestAnnotationFilterTextSearch(t *testing.T) {
	r, tt := annotFilterReader(t)
	r.annotQ = "comentario"
	r.wp3bBump()
	wp3bSettle(tt, 2)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004"); len(got) != 1 || got[0] != "HLT00002" {
		t.Fatalf("comment search shows %v", got)
	}
	r.clearAnnotFilters()
	wp3bSettle(tt, 2)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004"); len(got) != 4 {
		t.Fatalf("after clear shows %v", got)
	}
}
