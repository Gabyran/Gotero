package zotero

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gotero/internal/pdf"
)

var fixtureNames = []string{"annotated", "annots", "big", "en", "rotated", "scanned", "zh"}

func fixturePDF(name string) string {
	if name == "annots" {
		return filepath.Join("testdata", "annots.pdf")
	}
	return filepath.Join("..", "..", "reader", "testdata", name+".pdf")
}

func loadFixture(t *testing.T, name string, v any) {
	t.Helper()
	path := filepath.Join("testdata", name)
	var r io.Reader
	if f, err := os.Open(path + ".gz"); err == nil {
		defer f.Close()
		zr, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		r = zr
	} else {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		r = f
	}
	if err := json.NewDecoder(r).Decode(v); err != nil {
		t.Fatal(err)
	}
}

func openFixture(t *testing.T, name string) *pdf.Document {
	t.Helper()
	doc, err := pdf.OpenFile(fixturePDF(name), pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func asJSON(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPageLabelsFixtures(t *testing.T) {
	for _, name := range fixtureNames {
		var want struct {
			PageLabels []string `json:"pageLabels"`
		}
		loadFixture(t, name+".labels.json", &want)
		got := PageLabels(openFixture(t, name))
		if !reflect.DeepEqual(got, want.PageLabels) {
			t.Errorf("%s: labels %v, want %v", name, got, want.PageLabels)
		}
	}
}

func TestOutlineFixtures(t *testing.T) {
	for _, name := range fixtureNames {
		var want struct {
			Zotero any `json:"zotero"`
		}
		loadFixture(t, name+".outline.json", &want)
		got := asJSON(t, Outline(openFixture(t, name)))
		if !reflect.DeepEqual(got, want.Zotero) {
			b, _ := json.Marshal(got)
			t.Errorf("%s: outline\n%s", name, b)
		}
	}
}

func TestFulltextFixtures(t *testing.T) {
	for _, name := range fixtureNames {
		var want FulltextResult
		loadFixture(t, name+".fulltext.json", &want)
		got, err := Fulltext(context.Background(), openFixture(t, name), nil)
		if err != nil {
			t.Fatal(err)
		}
		if got.TotalPages != want.TotalPages || got.ExtractedPages != want.ExtractedPages {
			t.Errorf("%s: pages %d/%d, want %d/%d", name, got.ExtractedPages, got.TotalPages, want.ExtractedPages, want.TotalPages)
		}
		if got.Text != want.Text {
			a, b := []rune(got.Text), []rune(want.Text)
			i := 0
			for i < len(a) && i < len(b) && a[i] == b[i] {
				i++
			}
			t.Errorf("%s: text differs at rune %d: got %q want %q", name, i, string(a[i:min(len(a), i+40)]), string(b[i:min(len(b), i+40)]))
		}
	}
}

func TestImportFixtures(t *testing.T) {
	nowFunc = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	defer func() { nowFunc = time.Now }()
	for _, name := range fixtureNames {
		var want struct {
			Imported []map[string]any `json:"imported"`
			Deleted  []string         `json:"deleted"`
		}
		loadFixture(t, name+".import.json", &want)
		imported, deleted, err := ImportAnnotations(context.Background(), openFixture(t, name), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(deleted) != len(want.Deleted) {
			t.Errorf("%s: deleted %v, want %v", name, deleted, want.Deleted)
		}
		got := asJSON(t, imported).([]any)
		if len(got) != len(want.Imported) {
			t.Errorf("%s: %d annotations, want %d", name, len(got), len(want.Imported))
			continue
		}
		for i, w := range want.Imported {
			if !reflect.DeepEqual(got[i], any(w)) {
				gb, _ := json.Marshal(got[i])
				wb, _ := json.Marshal(w)
				t.Errorf("%s[%d]:\n got %s\nwant %s", name, i, gb, wb)
			}
		}
	}
}

func TestImportExisting(t *testing.T) {
	doc := openFixture(t, "annots")
	all, _, err := ImportAnnotations(context.Background(), doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	existing := []Annotation{all[0], {ID: "GONE0001", Type: "highlight", Position: Position{Rects: [][]float64{{1, 2, 3, 4}}}}}
	existing[0].ID = "KEEP0001"
	existing[0].Comment = "Two line highlight"
	imported, deleted, err := ImportAnnotations(context.Background(), doc, existing)
	if err != nil {
		t.Fatal(err)
	}
	if len(imported) != len(all)-1 {
		t.Errorf("imported %d, want %d", len(imported), len(all)-1)
	}
	if !reflect.DeepEqual(deleted, []string{"GONE0001"}) {
		t.Errorf("deleted %v", deleted)
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	nowFunc = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	defer func() { nowFunc = time.Now }()
	ctx := context.Background()
	src, _, err := ImportAnnotations(ctx, openFixture(t, "annots"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := range src {
		src[i].ID = fmt.Sprintf("RT%06d", i)
	}
	out, err := WriteAnnotations(ctx, openFixture(t, "annots"), src)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdf.OpenBytes(out, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	got, _, err := ImportAnnotations(ctx, doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Annotation{}
	for _, a := range got {
		if a.ID != "" {
			byID[a.ID] = a
		}
	}
	for _, want := range src {
		a, ok := byID[want.ID]
		if !ok {
			t.Errorf("%s %s: not re-imported", want.ID, want.Type)
			continue
		}
		if want.Color == "" {
			a.Color = ""
		}
		if !reflect.DeepEqual(asJSON(t, a), asJSON(t, want)) {
			gb, _ := json.Marshal(a)
			wb, _ := json.Marshal(want)
			t.Errorf("round trip:\n got %s\nwant %s", gb, wb)
		}
	}
}
