package pdf

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

type fixtureChar struct {
	C           string     `json:"c"`
	U           string     `json:"u"`
	Rect        [4]float64 `json:"rect"`
	FontSize    float64    `json:"fontSize"`
	FontName    string     `json:"fontName"`
	Bold        bool       `json:"bold"`
	Italic      bool       `json:"italic"`
	IsMonospace bool       `json:"isMonospace"`
	GlyphWidth  float64    `json:"glyphWidth"`
	Baseline    float64    `json:"baseline"`
	Rotation    int        `json:"rotation"`
}

type fixtureStructured struct {
	C                   string     `json:"c"`
	Offset              int        `json:"offset"`
	InlineRect          [4]float64 `json:"inlineRect"`
	SpaceAfter          bool       `json:"spaceAfter"`
	WordBreakAfter      bool       `json:"wordBreakAfter"`
	LineBreakAfter      bool       `json:"lineBreakAfter"`
	ParagraphBreakAfter bool       `json:"paragraphBreakAfter"`
	Ignorable           bool       `json:"ignorable"`
}

type fixturePage struct {
	PageIndex  int                 `json:"pageIndex"`
	View       [4]float64          `json:"view"`
	Raw        []fixtureChar       `json:"raw"`
	Structured []fixtureStructured `json:"structured"`
}

func loadCharFixture(t *testing.T, path string) []fixturePage {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var pages []fixturePage
	if err := json.NewDecoder(zr).Decode(&pages); err != nil {
		t.Fatal(err)
	}
	return pages
}

type charStats struct {
	total, text, rect, meta, structured, stotal int
}

func compareRawChars(t *testing.T, pdfPath, fixture string, verbose bool) charStats {
	doc, err := OpenFile(pdfPath, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	var st charStats
	for _, fp := range loadCharFixture(t, fixture) {
		pg, err := doc.Page(fp.PageIndex)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pg.RawChars(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		v := pg.View()
		for i := range v {
			if math.Abs(v[i]-fp.View[i]) > 1e-3 {
				t.Errorf("page %d view %v want %v", fp.PageIndex, v, fp.View)
				break
			}
		}
		st.total += len(fp.Raw)
		shown := 0
		for i, w := range fp.Raw {
			if i >= len(got) {
				break
			}
			g := got[i]
			if g.C == w.C && g.U == w.U {
				st.text++
			} else if verbose && shown < 5 {
				shown++
				t.Logf("p%d #%d text %q/%q want %q/%q font %s", fp.PageIndex, i, g.C, g.U, w.C, w.U, w.FontName)
			}
			ok := true
			for k := range 4 {
				if math.Abs(g.Rect[k]-w.Rect[k]) > 0.01 {
					ok = false
				}
			}
			if ok {
				st.rect++
			} else if verbose && shown < 10 {
				shown++
				t.Logf("p%d #%d %q rect %v want %v font %s", fp.PageIndex, i, w.C, g.Rect, w.Rect, w.FontName)
			}
			if g.FontName == w.FontName && g.Bold == w.Bold && g.Italic == w.Italic && g.IsMonospace == w.IsMonospace && g.Rotation == w.Rotation && math.Abs(g.FontSize-w.FontSize) < 1e-6 && math.Abs(g.GlyphWidth-w.GlyphWidth) < 1e-3 && math.Abs(g.Baseline-w.Baseline) < 1e-3 {
				st.meta++
			} else if verbose && shown < 15 {
				shown++
				t.Logf("p%d #%d %q meta got %+v want %+v", fp.PageIndex, i, w.C, g, w)
			}
		}
		sc, err := pg.Chars(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		st.stotal += len(fp.Structured)
		if len(sc) != len(fp.Structured) {
			t.Logf("p%d structured count %d want %d", fp.PageIndex, len(sc), len(fp.Structured))
		}
		for i, w := range fp.Structured {
			if i >= len(sc) {
				break
			}
			g := sc[i]
			ok := g.C == w.C && g.Offset == w.Offset && g.SpaceAfter == w.SpaceAfter && g.WordBreakAfter == w.WordBreakAfter && g.LineBreakAfter == w.LineBreakAfter && g.ParagraphBreakAfter == w.ParagraphBreakAfter && g.Ignorable == w.Ignorable
			for k := range 4 {
				if math.Abs(g.InlineRect[k]-w.InlineRect[k]) > 0.01 {
					ok = false
				}
			}
			if ok {
				st.structured++
			} else if verbose && shown < 20 {
				shown++
				t.Logf("p%d #%d structured got %+v want %+v", fp.PageIndex, i, g, w)
			}
		}
		if len(got) != len(fp.Raw) {
			t.Logf("p%d count %d want %d", fp.PageIndex, len(got), len(fp.Raw))
		}
	}
	return st
}

func TestRawCharsMatchPDFJS(t *testing.T) {
	cases := []struct{ pdf, fixture string }{
		{"zotero/testdata/annots.pdf", "text/testdata/annots.json.gz"},
		{testPath("en"), "text/testdata/en.json.gz"},
		{testPath("zh"), "text/testdata/zh.json.gz"},
		{testPath("big"), "text/testdata/big.json.gz"},
	}
	for _, c := range cases {
		st := compareRawChars(t, c.pdf, c.fixture, testing.Verbose())
		t.Logf("%s: %d chars, text %d, rect %d, meta %d, structured %d", filepath.Base(c.pdf), st.total, st.text, st.rect, st.meta, st.structured)
		if st.text != st.total || st.rect != st.total || st.meta != st.total || st.structured != st.stotal {
			t.Errorf("%s: mismatch with pdf.js", filepath.Base(c.pdf))
		}
	}
}
