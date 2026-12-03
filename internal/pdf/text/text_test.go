package text

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type jsNum float64

func (n *jsNum) UnmarshalJSON(b []byte) error {
	switch string(b) {
	case "null", `"NaN"`:
		*n = jsNum(math.NaN())
		return nil
	case `"Infinity"`:
		*n = jsNum(math.Inf(1))
		return nil
	case `"-Infinity"`:
		*n = jsNum(math.Inf(-1))
		return nil
	}
	var f float64
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	*n = jsNum(f)
	return nil
}

type fixtureChar struct {
	C                   string   `json:"c"`
	U                   string   `json:"u"`
	Rect                [4]jsNum `json:"rect"`
	FontSize            jsNum    `json:"fontSize"`
	FontName            string   `json:"fontName"`
	Bold                bool     `json:"bold"`
	Italic              bool     `json:"italic"`
	IsMonospace         bool     `json:"isMonospace"`
	GlyphWidth          jsNum    `json:"glyphWidth"`
	Baseline            jsNum    `json:"baseline"`
	Rotation            int      `json:"rotation"`
	Diagonal            bool     `json:"diagonal"`
	InlineRect          [4]jsNum `json:"inlineRect"`
	Offset              int      `json:"offset"`
	Sup                 bool     `json:"sup"`
	Sub                 bool     `json:"sub"`
	SpaceAfter          bool     `json:"spaceAfter"`
	WordBreakAfter      bool     `json:"wordBreakAfter"`
	LineBreakAfter      bool     `json:"lineBreakAfter"`
	ParagraphBreakAfter bool     `json:"paragraphBreakAfter"`
	Ignorable           bool     `json:"ignorable"`
	Monospace           bool     `json:"monospace"`
}

type fixturePage struct {
	PageIndex  int           `json:"pageIndex"`
	View       [4]jsNum      `json:"view"`
	Raw        []fixtureChar `json:"raw"`
	Structured []fixtureChar `json:"structured"`
}

func rect4(r [4]jsNum) [4]float64 {
	return [4]float64{float64(r[0]), float64(r[1]), float64(r[2]), float64(r[3])}
}

func (f *fixtureChar) char() Char {
	return Char{
		C:           f.C,
		U:           f.U,
		Rect:        rect4(f.Rect),
		FontSize:    float64(f.FontSize),
		FontName:    f.FontName,
		Bold:        f.Bold,
		Italic:      f.Italic,
		IsMonospace: f.IsMonospace,
		GlyphWidth:  float64(f.GlyphWidth),
		Baseline:    float64(f.Baseline),
		Rotation:    f.Rotation,
		Diagonal:    f.Diagonal,
	}
}

func loadFixture(t *testing.T, path string) []fixturePage {
	t.Helper()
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
		t.Fatalf("%s: %v", path, err)
	}
	return pages
}

func sameFloat(a, b float64) bool {
	return a == b || a != a && b != b
}

func near(a, b float64) bool {
	return sameFloat(a, b) || math.Abs(a-b) <= 1e-6
}

func diffChar(got Char, want *fixtureChar) string {
	var d []string
	check := func(name string, ok bool, g, w any) {
		if !ok {
			d = append(d, fmt.Sprintf("%s got %v want %v", name, g, w))
		}
	}
	wr := rect4(want.Rect)
	check("c", got.C == want.C, got.C, want.C)
	check("rect", sameFloat(got.Rect[0], wr[0]) && sameFloat(got.Rect[1], wr[1]) && sameFloat(got.Rect[2], wr[2]) && sameFloat(got.Rect[3], wr[3]), got.Rect, wr)
	wi := rect4(want.InlineRect)
	check("inlineRect", near(got.InlineRect[0], wi[0]) && near(got.InlineRect[1], wi[1]) && near(got.InlineRect[2], wi[2]) && near(got.InlineRect[3], wi[3]), got.InlineRect, wi)
	check("offset", got.Offset == want.Offset, got.Offset, want.Offset)
	check("isMonospace", got.IsMonospace == want.IsMonospace, got.IsMonospace, want.IsMonospace)
	check("sup", got.Sup == want.Sup, got.Sup, want.Sup)
	check("sub", got.Sub == want.Sub, got.Sub, want.Sub)
	check("spaceAfter", got.SpaceAfter == want.SpaceAfter, got.SpaceAfter, want.SpaceAfter)
	check("wordBreakAfter", got.WordBreakAfter == want.WordBreakAfter, got.WordBreakAfter, want.WordBreakAfter)
	check("lineBreakAfter", got.LineBreakAfter == want.LineBreakAfter, got.LineBreakAfter, want.LineBreakAfter)
	check("paragraphBreakAfter", got.ParagraphBreakAfter == want.ParagraphBreakAfter, got.ParagraphBreakAfter, want.ParagraphBreakAfter)
	check("ignorable", got.Ignorable == want.Ignorable, got.Ignorable, want.Ignorable)
	check("monospace", got.Monospace == want.Monospace, got.Monospace, want.Monospace)
	return strings.Join(d, "; ")
}

type pageResult struct {
	chars, matched int
	lenOK          bool
	first          string
}

func comparePage(p *fixturePage) pageResult {
	raw := make([]Char, len(p.Raw))
	for i := range p.Raw {
		raw[i] = p.Raw[i].char()
	}
	got := Structure(raw, rect4(p.View))
	r := pageResult{chars: len(p.Structured), lenOK: len(got) == len(p.Structured)}
	if !r.lenOK {
		r.first = fmt.Sprintf("length got %d want %d", len(got), len(p.Structured))
	}
	for i := 0; i < min(len(got), len(p.Structured)); i++ {
		if d := diffChar(got[i], &p.Structured[i]); d != "" {
			if r.first == "" {
				r.first = fmt.Sprintf("char %d %q: %s", i, p.Structured[i].C, d)
			}
			continue
		}
		r.matched++
	}
	return r
}

func runFixture(t *testing.T, path string) (pages, okPages, chars, matched int) {
	for _, p := range loadFixture(t, path) {
		r := comparePage(&p)
		pages++
		chars += r.chars
		matched += r.matched
		if r.lenOK && r.matched == r.chars {
			okPages++
			continue
		}
		t.Errorf("%s page %d: %s", filepath.Base(path), p.PageIndex, r.first)
	}
	return
}

func TestFixtures(t *testing.T) {
	for _, name := range []string{"annots", "en", "zh", "big", "synth"} {
		t.Run(name, func(t *testing.T) {
			runFixture(t, filepath.Join("testdata", name+".json.gz"))
		})
	}
}

func mk(c string, x0, y0, x1, y1, fs, baseline float64) Char {
	return Char{C: c, U: c, Rect: [4]float64{x0, y0, x1, y1}, FontSize: fs, FontName: "F", Baseline: baseline}
}

func word(s string, x, y, fs float64) []Char {
	var out []Char
	for _, r := range s {
		w := fs * 0.5
		out = append(out, mk(string(r), x, y-fs*0.2, x+w, y+fs*0.8, fs, y))
		x += w
	}
	return out
}

func joinWords(chars []Char) string {
	var b strings.Builder
	for _, c := range chars {
		b.WriteString(c.C)
		if c.SpaceAfter {
			b.WriteByte(' ')
		}
		if c.LineBreakAfter {
			b.WriteByte('|')
		}
	}
	return b.String()
}

var page = [4]float64{0, 0, 612, 792}

func randomChars(rng *rand.Rand, n int) []Char {
	specials := []float64{math.NaN(), math.Inf(1), math.Inf(-1), 0, math.Copysign(0, -1), 1e308, -1e308}
	num := func(base, spread float64) float64 {
		if rng.Intn(50) == 0 {
			return specials[rng.Intn(len(specials))]
		}
		return base + rng.Float64()*spread
	}
	strs := []string{"a", "b", "-", ".", " ", "", "ש", "ل", "٣", "1", "$", "ؐ", "fi", "😀", "12", "‐", " "}
	rots := []int{0, 0, 0, 90, 180, 270, 45}
	out := make([]Char, n)
	y := 700.0
	x := 50.0
	for i := range out {
		if rng.Intn(15) == 0 {
			y -= 12
			x = 50
		}
		x += rng.Float64() * 8
		fs := num(10, 2)
		out[i] = Char{
			C:           strs[rng.Intn(len(strs))],
			Rect:        [4]float64{num(x, 1), num(y, 1), num(x+5, 1), num(y+10, 1)},
			FontSize:    fs,
			FontName:    []string{"A", "B", "0", "7"}[rng.Intn(4)],
			IsMonospace: rng.Intn(2) == 0,
			Baseline:    num(y+2, 0.5),
			Rotation:    rots[rng.Intn(len(rots))],
		}
		if rng.Intn(3) == 0 && i > 0 {
			out[i].Rotation = out[i-1].Rotation
		}
	}
	return out
}

func benchChars(n int) []Char {
	var in []Char
	y := 750.0
	for len(in) < n {
		x := 50.0
		for len(in) < n && x < 550 {
			w := 5.0
			if len(in)%6 == 5 {
				x += 3
			}
			in = append(in, mk(string(rune('a'+len(in)%26)), x, y-2, x+w, y+8, 10, y))
			x += w
		}
		y -= 12
		if y < 40 {
			y = 750
		}
	}
	return in
}
