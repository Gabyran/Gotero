package pdf

import (
	"context"
	"math"
	"os"
	"testing"

	"gotero/internal/pdf/geom"
)

const textRes = "<< /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >>"

func textPageOf(t *testing.T, data []byte) *TextPage {
	t.Helper()
	doc, err := OpenBytes(data, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := p.TextPage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return tp
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestTextPageFixtures(t *testing.T) {
	for _, name := range []string{"en", "zh"} {
		path := testPath(name)
		if _, err := os.Stat(path); err != nil {
			t.Skip(err)
		}
		doc, err := OpenFile(path, Options{})
		if err != nil {
			t.Fatal(err)
		}
		p, _ := doc.Page(0)
		tp, err := p.TextPage(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(tp.Words) < 20 || len(tp.Lines) < 5 || len(tp.Blocks) < 1 {
			t.Fatalf("%s: %d words %d lines %d blocks", name, len(tp.Words), len(tp.Lines), len(tp.Blocks))
		}
		for _, w := range tp.Words {
			b := w.Bounds
			if b.X0 < -1 || b.Y0 < -1 || b.X1 > tp.Width+1 || b.Y1 > tp.Height+1 {
				t.Fatalf("%s: word %q out of page %v", name, w.Text, b)
			}
		}
		w := tp.Words[len(tp.Words)/2]
		found := false
		for _, m := range tp.Search(w.Text, SearchOptions{CaseSensitive: true, Diacritics: true}) {
			if m.Start <= w.Start && m.End >= w.End {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: search %q missed", name, w.Text)
		}
		c := tp.Chars[w.Start].Bounds
		if r := tp.SelectPoints(geom.Point{X: c.X0 + 0.1, Y: (c.Y0 + c.Y1) / 2}, geom.Point{X: c.X1 - 0.1, Y: (c.Y0 + c.Y1) / 2}); r.Len() > 1 {
			t.Fatalf("%s: point select %v", name, r)
		}
		doc.Close()
	}
}
