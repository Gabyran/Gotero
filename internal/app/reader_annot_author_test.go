//go:build mygo_v0_pending

package app

import (
	"context"
	"image"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func annotAuthorReader(t *testing.T, annots []nreader.Annotation) (*nativeReader, *ui.Tester) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	mem := reader.NewMemoryAnnotations()
	r := demoReaderFor(t, st, "ATT00001", 4, mem)
	t.Cleanup(r.close)
	for _, a := range annots {
		rects := []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 112}}
		a.Page = 0
		a.PageLabel = "1"
		a.Rects = rects
		a.DateAdded = "2000-01-01T00:00:00Z"
		a.DateModified = "2000-01-01T00:00:00Z"
		a.SortIndex = nreader.SortIndex(0, 0, rects)
		if err := mem.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
			t.Fatal(err)
		}
	}
	r.loadAnnotations()
	r.sideOpen = true
	r.sideTab = 2
	tt := ui.NewTester(r.view, 1400, 900)
	settle(tt, 6)
	return r, tt
}

func twoAuthorAnnots() []nreader.Annotation {
	hl := func(key, author, color string, tags ...string) nreader.Annotation {
		return nreader.Annotation{Key: key, Type: nreader.TypeHighlight, Text: key, Color: color, AuthorName: author, Tags: tags}
	}
	return []nreader.Annotation{
		hl("HLT00001", "nuria", "#ffd400", "poesía"),
		hl("HLT00002", "Gabi", "#ff6666", "novela"),
		hl("HLT00003", "nuria", "#ffd400", "novela"),
		hl("HLT00004", "Gabi", "#ffd400", "poesía"),
	}
}

func TestAnnotationFilterByAuthorAndColorAndTag(t *testing.T) {
	r, tt := annotAuthorReader(t, twoAuthorAnnots())
	if err := tt.Click("筛选批注"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("筛选作者 nuria"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("筛选颜色 #ffd400"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004"); len(got) != 2 {
		t.Fatalf("nuria and yellow show %v", got)
	}
	if err := tt.Click("筛选标签 novela"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004"); len(got) != 1 || got[0] != "HLT00003" {
		t.Fatalf("nuria, yellow and novela show %v", got)
	}
	if err := tt.Click("清除"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004"); len(got) != 4 {
		t.Fatalf("clear shows %v", got)
	}
	if r.annotFiltering() || len(r.annotSelAuthors) != 0 || len(r.annotSelColors) != 0 || len(r.annotSelTags) != 0 {
		t.Fatalf("filters left: %v %v %v", r.annotSelAuthors, r.annotSelColors, r.annotSelTags)
	}
}

func sameCanvasPixels(a, b *image.RGBA, x0 int) bool {
	ba, bb := a.Bounds(), b.Bounds()
	if ba != bb {
		return false
	}
	for y := ba.Min.Y; y < ba.Max.Y; y++ {
		for x := ba.Min.X + x0; x < ba.Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				return false
			}
		}
	}
	return true
}
