package app

import (
	"context"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type flowBand struct {
	min, max int
}

func flowBands(tt *ui.Tester, row ui.Rect) []flowBand {
	img := tt.Image()
	if img == nil {
		return nil
	}
	var out []flowBand
	cur := flowBand{}
	in := false
	for y := int(row.Y); y < int(row.Y+row.H) && y < img.Bounds().Dy(); y++ {
		lo, hi := 1<<20, -1
		for x := int(row.X); x < int(row.X+row.W) && x < img.Bounds().Dx(); x++ {
			i := img.PixOffset(x, y)
			if img.Pix[i] < 160 && img.Pix[i+1] < 160 && img.Pix[i+2] < 160 {
				if x < lo {
					lo = x
				}
				if x > hi {
					hi = x
				}
			}
		}
		switch {
		case hi >= 0 && !in:
			cur, in = flowBand{min: lo, max: hi}, true
		case hi >= 0:
			if lo < cur.min {
				cur.min = lo
			}
			if hi > cur.max {
				cur.max = hi
			}
		case in:
			out = append(out, cur)
			in = false
		}
	}
	if in {
		out = append(out, cur)
	}
	return out
}

const flowJustifyLatin = `<p>El modernismo fue un movimiento literario que se desarrolló entre 1880 y 1920, sobre todo en el ámbito hispanoamericano, y que tuvo en Dario a su figura más visible. La prosa del período busca la armonía de la frase y el ritmo del párrafo largo.</p>`

const flowJustifyCJK = `<p>这是一个用来测量中文排版的段落，里面有一些汉字，也有 English words 混排，看看两端的空隙分配会不会好看，还要看看最后一行是不是不会被拉开。再来一些字，凑够三行，好比较右边。</p>`

func flowJustifyReader(t *testing.T, body string, on bool) (*flowReader, *ui.Tester) {
	t.Helper()
	store := newFlowTestStore()
	if !on {
		store.prefs[prefFlowJustify] = "0"
	}
	r := flowReaderOpts(t, buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: body}}), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	return r, tt
}

func TestFlowJustifyStretchesWrappedLines(t *testing.T) {
	for name, body := range map[string]string{"latin": flowJustifyLatin, "cjk": flowJustifyCJK} {
		on, ttOn := flowJustifyReader(t, body, true)
		off, ttOff := flowJustifyReader(t, body, false)
		if len(on.blocks()) < 2 || len(off.blocks()) < 2 {
			t.Fatalf("%s: blocks = %d", name, len(on.blocks()))
		}
		row := on.rowRects[2]
		if row.H <= 0 {
			t.Fatalf("%s: no row", name)
		}
		bOn := flowBands(ttOn, row)
		bOff := flowBands(ttOff, off.rowRects[2])
		if len(bOn) < 2 || len(bOn) != len(bOff) {
			t.Fatalf("%s: lines = %d vs %d", name, len(bOn), len(bOff))
		}
		right := int(row.X + row.W)
		last := len(bOn) - 1
		stretched := 0
		for i := 0; i < last; i++ {
			if bOn[i].min != bOff[i].min {
				t.Fatalf("%s line %d: line start moved, %d vs %d", name, i, bOn[i].min, bOff[i].min)
			}
			if bOn[i].max > right {
				t.Fatalf("%s line %d: overflows %d > %d", name, i, bOn[i].max, right)
			}
			if bOn[i].max < bOff[i].max {
				t.Fatalf("%s line %d: shrank from %d to %d", name, i, bOff[i].max, bOn[i].max)
			}
			if bOff[i].max >= right-8 {
				continue
			}
			if bOn[i].max < bOff[i].max+3 {
				t.Fatalf("%s line %d: right edge %d, not stretched from %d of %d", name, i, bOn[i].max, bOff[i].max, right)
			}
			stretched++
		}
		if stretched == 0 {
			t.Fatalf("%s: no wrapped line had stretchable slack (off=%+v on=%+v right=%d)", name, bOff, bOn, right)
		}
		if bOn[last].max != bOff[last].max || bOn[last].min != bOff[last].min {
			t.Fatalf("%s: last line stretched: %+v vs %+v", name, bOn[last], bOff[last])
		}
	}
}

func TestFlowJustifyKeepsHeights(t *testing.T) {
	on, _ := flowJustifyReader(t, flowJustifyLatin, true)
	off, _ := flowJustifyReader(t, flowJustifyLatin, false)
	n := min(len(on.blocks()), len(off.blocks()))
	if n == 0 {
		t.Fatal("no blocks")
	}
	for i := 1; i <= n; i++ {
		a, b := on.rowRects[i], off.rowRects[i]
		if a.H > 0 && a.H != b.H {
			t.Fatalf("block %d height %v, want %v", i-1, a.H, b.H)
		}
	}
}

func TestFlowJustifyKeepsSelection(t *testing.T) {
	texts := make([]string, 2)
	for i, on := range []bool{false, true} {
		store := newFlowTestStore()
		if !on {
			store.prefs[prefFlowJustify] = "0"
		}
		r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
		tt := newV1Tester(t, r.view, 1000, 700)
		flowSettle(tt, 10)
		dragAcross(tt, r.rowRects[2], r.rowRects[3], 0.01, 0.3, 0.35, 0.5)
		flowSettle(tt, 3)
		texts[i] = r.selectionPlainText()
		if texts[i] == "" {
			t.Fatalf("no selection with justify=%v", on)
		}
	}
	if texts[0] != texts[1] {
		t.Fatalf("selection changed with justification:\n%q\n%q", texts[0], texts[1])
	}
}

func TestFlowJustifyAppearanceToggle(t *testing.T) {
	r, tt := flowJustifyReader(t, flowJustifyLatin, true)
	row := r.rowRects[2]
	before := flowBands(tt, row)
	if err := tt.Click("外观"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 3)
	if err := tt.Click("两端对齐"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 8)
	if r.justify {
		t.Fatal("justify still on")
	}
	if got := r.pref(prefFlowJustify, ""); got != "0" {
		t.Fatalf("pref = %q", got)
	}
	if err := tt.Click("外观"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	row = r.rowRects[2]
	after := flowBands(tt, row)
	if len(after) < 2 || len(before) < 2 {
		t.Fatalf("no wrapped lines: %v vs %v", after, before)
	}
	n := min(len(before), len(after)) - 1
	narrowed := false
	for i := 0; i < n; i++ {
		if after[i].max > before[i].max {
			t.Fatalf("line %d widened after disabling justify: %d vs %d", i, after[i].max, before[i].max)
		}
		if after[i].max < before[i].max {
			narrowed = true
		}
	}
	if !narrowed {
		t.Fatalf("no wrapped line narrowed after disabling justify: after=%+v before=%+v", after, before)
	}
	if err := tt.Click("外观"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 3)
	if err := tt.Click("两端对齐"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 8)
	if !r.justify || r.pref(prefFlowJustify, "") != "1" {
		t.Fatalf("justify not restored: %v %q", r.justify, r.pref(prefFlowJustify, ""))
	}
}

func TestFlowToolCommitsOnRelease(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	if err := tt.Click("下划线"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 2)
	row := r.rowRects[2]
	tt.Press(ui.Point{X: row.X + row.W*0.05, Y: row.Y + row.H*0.4}, 0)
	tt.MoveTo(ui.Point{X: row.X + row.W*0.6, Y: row.Y + row.H*0.5})
	flowSettle(tt, 2)
	tt.Release(ui.Point{X: row.X + row.W*0.6, Y: row.Y + row.H*0.5})
	flowSettle(tt, 3)
	list, _ := store.annots.Annotations(context.Background(), "ATTFLOW1")
	if len(list) != 1 || list[0].Data.AnnotationType != "underline" {
		t.Fatalf("annotations after release = %+v", list)
	}
	if r.hasSelection() {
		t.Fatal("selection still painted after release")
	}
}

func TestFlowSelectionBarShowsAfterRelease(t *testing.T) {
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", nil, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	row := r.rowRects[2]
	tt.Press(ui.Point{X: row.X + row.W*0.05, Y: row.Y + row.H*0.4}, 0)
	tt.MoveTo(ui.Point{X: row.X + row.W*0.5, Y: row.Y + row.H*0.5})
	flowSettle(tt, 3)
	if tt.HasText("加笔记") {
		t.Fatal("selection bar showed while dragging")
	}
	tt.Release(ui.Point{X: row.X + row.W*0.5, Y: row.Y + row.H*0.5})
	flowSettle(tt, 3)
	if !r.hasSelection() {
		t.Fatal("no selection after release")
	}
	if !tt.HasText("加笔记") {
		t.Fatal("selection bar did not show on release")
	}
}

func TestFlowTableLinkClicks(t *testing.T) {
	var opened []string
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Tabla", body: `<table><tbody><tr><td><a href="https://example.com/x">la fuente larga</a></td><td>otra</td></tr></tbody></table>`}})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, func(o *flowOptions) {
		o.OpenURL = func(u string) { opened = append(opened, u) }
	})
	tt := newV1Tester(t, r.view, 1000, 800)
	flowSettle(tt, 10)
	row := r.rowRects[2]
	if row.W <= 0 {
		t.Fatalf("no table row: %+v", r.rowRects)
	}
	tt.ClickAt(ui.Point{X: row.X + 30, Y: row.Y + row.H/2})
	flowSettle(tt, 3)
	if len(opened) != 1 || opened[0] != "https://example.com/x" {
		t.Fatalf("links opened = %v", opened)
	}
}

func TestFlowJustifySigChangesOnUnderlineDecorationColor(t *testing.T) {
	r := &flowReader{cur: 0, fontSize: 16}
	piece := func(color string, thick float32) []flowPiece {
		meta := flowSpanMeta{
			font:         flowSerif,
			size:         16,
			underline:    true,
			decoColor:    s.Hex(color),
			hasDecoColor: true,
			decoThick:    thick,
		}
		return []flowPiece{{
			text:  "hola mundo",
			size:  16,
			spans: []ui.Span{meta.toSpan("hola mundo")},
			metas: []flowSpanMeta{meta},
		}}
	}
	sigY := r.justifySig(piece("#ffd400", 2), 400)
	sigR := r.justifySig(piece("#ff6666", 2), 400)
	sigT := r.justifySig(piece("#ffd400", 3), 400)
	if sigY == sigR {
		t.Fatalf("justifySig ignored DecorationColor change: both %x", sigY)
	}
	if sigY == sigT {
		t.Fatalf("justifySig ignored DecorationThickness change: both %x", sigY)
	}
}

func TestFlowLinkPreservesHighlightAndUnderlineDecoration(t *testing.T) {
	var opened []string
	data := buildFlowEPUB(t, []flowTestChapter{{
		title: "Enlace",
		body:  `<p>Antes <a href="https://example.com/doc">enlace anotado largo</a> despues.</p>`,
	}})
	store := newFlowTestStore()
	r := flowReaderOpts(t, data, "application/epub+zip", store, func(o *flowOptions) {
		o.OpenURL = func(u string) { opened = append(opened, u) }
	})
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	row := r.rowRects[2]
	if row.W <= 0 {
		t.Fatalf("missing paragraph row: %+v", r.rowRects)
	}
	tintedPixels := func() int {
		img := tt.Image()
		b := img.Bounds()
		n := 0
		for y := max(b.Min.Y, int(row.Y)); y < min(b.Max.Y, int(row.Y+row.H)); y++ {
			for x := max(b.Min.X, int(row.X)); x < min(b.Max.X, int(row.X+row.W)); x++ {
				c := img.RGBAAt(x, y)
				if int(c.R)-int(c.G) > 25 && int(c.R)-int(c.B) > 25 {
					n++
				}
			}
		}
		return n
	}
	// Baseline: no reddish tint pixels in the paragraph row.
	if base := tintedPixels(); base > 0 {
		t.Fatalf("unexpected tinted pixels before highlight: %d", base)
	}
	// Annotate the link text with a red highlight.
	blockIdx, linkStart, linkEnd := -1, 0, 0
	for bi, b := range r.blocks() {
		for _, sp := range b.Spans {
			if sp.Href != "" {
				blockIdx = bi
				linkStart = sp.Start
				linkEnd = sp.Start + utf16LenString(sp.Text)
				break
			}
		}
		if blockIdx >= 0 {
			break
		}
	}
	if blockIdx < 0 || linkEnd <= linkStart {
		t.Fatalf("link span not found in blocks")
	}
	if !r.createAnnotation("highlight", "#ff6666", []flowSelPart{{Block: blockIdx, DocStart: linkStart, DocEnd: linkEnd}}, false) {
		t.Fatal("createAnnotation failed")
	}
	flowSettle(tt, 6)
	after := tintedPixels()
	if after < 40 {
		t.Fatalf("highlighted link painted too few tinted pixels: %d", after)
	}
	// Also test colored underline on the same link text.
	if !r.createAnnotation("underline", "#ff6666", []flowSelPart{{Block: blockIdx, DocStart: linkStart, DocEnd: linkEnd}}, false) {
		t.Fatal("createAnnotation underline failed")
	}
	flowSettle(tt, 6)
	if uRed := redPixels(tt.Image(), int(row.X), int(row.Y), int(row.W), int(row.H)); uRed < 30 {
		t.Fatalf("underlined link painted too few red pixels: %d", uRed)
	}
	// Link must still be clickable in the body text.
	r.setActive("")
	r.setSideOpen(false)
	flowSettle(tt, 4)
	row = r.rowRects[2]
	tt.ClickAt(ui.Point{X: row.X + 90, Y: row.Y + row.H/2})
	flowSettle(tt, 3)
	if len(opened) != 1 || opened[0] != "https://example.com/doc" {
		t.Fatalf("opened URLs = %v", opened)
	}
}
