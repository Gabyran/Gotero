package pdfreflow

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"gotero/internal/flowdoc"
	"gotero/internal/pdf"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
)

type pg struct {
	Page
	y float32
}

func newPage() *pg { return &pg{Page: Page{W: 600, H: 800}, y: 90} }

func (p *pg) at(x0, x1, y, size float32, text string) {
	p.Lines = append(p.Lines, Line{Text: text, Size: size, Rect: pdfapi.Rect{X0: x0, X1: x1, Y0: y, Y1: y + size}})
}

func (p *pg) line(x0, x1, size float32, text string) {
	p.at(x0, x1, p.y, size, text)
	p.y += size * 1.3
}

func (p *pg) gap(h float32) { p.y += h }

func body(p *pg, n int, prefix string) {
	for i := 0; i < n; i++ {
		x1 := float32(540)
		t := prefix + " line text that fills the column with some ordinary words"
		if i == n-1 {
			x1 = 300
			t += " end."
		}
		p.line(60, x1, 10, t)
	}
}

func kinds(r Result) []Kind {
	out := make([]Kind, len(r.Blocks))
	for i, b := range r.Blocks {
		out[i] = b.Kind
	}
	return out
}

func find(t *testing.T, r Result, prefix string) Block {
	t.Helper()
	for _, b := range r.Blocks {
		if strings.HasPrefix(b.Text, prefix) {
			return b
		}
	}
	t.Fatalf("no block starting with %q in %#v", prefix, r.Blocks)
	return Block{}
}

func TestBuildPaperStructure(t *testing.T) {
	p1 := newPage()
	p1.at(200, 400, 30, 8, "Journal of Tests 12 (2024)")
	p1.line(120, 480, 20, "Attention Is All You Need")
	p1.line(180, 420, 10, "Ashish Vaswani, Noam Shazeer")
	p1.line(220, 380, 10, "Google Brain")
	p1.gap(12)
	p1.line(60, 140, 12, "Abstract")
	p1.line(60, 540, 10, "The dominant sequence transduction models are based on com-")
	p1.line(60, 540, 10, "plex recurrent networks that include an encoder and a decoder")
	p1.line(60, 300, 10, "and we propose the Transformer.")
	p1.gap(12)
	p1.line(60, 200, 10, "1 Introduction")
	body(p1, 3, "Intro")
	p1.line(60, 540, 10, "This paragraph runs to the bottom of the page and keeps going")
	p1.at(295, 305, 770, 8, "1")

	p2 := newPage()
	p2.at(200, 400, 30, 8, "Journal of Tests 13 (2024)")
	p2.line(60, 300, 10, "onto the next page without a break.")
	p2.gap(12)
	p2.line(60, 160, 10, "References")
	p2.line(60, 540, 10, "[1] A. Author. A paper title. In Proc. Conf, 2017.")
	p2.line(60, 540, 10, "[2] B. Author. Another paper. Journal, 2018.")
	p2.at(295, 305, 770, 8, "2")

	p3 := newPage()
	p3.at(200, 400, 30, 8, "Journal of Tests 14 (2024)")
	p3.line(60, 300, 10, "Some trailing appendix-free words here.")
	p3.at(295, 305, 770, 8, "3")

	res := Build([]Page{p1.Page, p2.Page, p3.Page})
	if res.Title != "Attention Is All You Need" {
		t.Fatalf("title = %q", res.Title)
	}
	for _, b := range res.Blocks {
		if strings.Contains(b.Text, "Journal of Tests") {
			t.Fatalf("running header kept: %q", b.Text)
		}
		if b.Text == "1" || b.Text == "2" {
			t.Fatalf("page number kept: %q", b.Text)
		}
	}
	if b := find(t, res, "Ashish"); b.Kind != Meta {
		t.Fatalf("author line kind = %v", b.Kind)
	}
	if b := find(t, res, "Abstract"); b.Kind != Heading {
		t.Fatalf("Abstract kind = %v", b.Kind)
	}
	abs := find(t, res, "The dominant")
	if !strings.Contains(abs.Text, "based on complex recurrent") {
		t.Fatalf("hyphen join failed: %q", abs.Text)
	}
	if h := find(t, res, "1 Introduction"); h.Kind != Heading || h.Level != 2 {
		t.Fatalf("numbered heading = %+v", h)
	}
	cross := find(t, res, "This paragraph runs")
	if !strings.HasSuffix(cross.Text, "onto the next page without a break.") {
		t.Fatalf("paragraph did not continue across pages: %q", cross.Text)
	}
	ref := find(t, res, "References")
	if ref.Kind != Heading {
		t.Fatalf("references heading kind = %v", ref.Kind)
	}
	r1, r2 := find(t, res, "[1]"), find(t, res, "[2]")
	if !r1.Ref || !r2.Ref || r1.ID == r2.ID {
		t.Fatalf("reference entries not split/flagged: %+v %+v", r1, r2)
	}
	if b := find(t, res, "The dominant"); b.Ref {
		t.Fatal("body flagged as reference")
	}
}

func TestBuildTwoColumnOrder(t *testing.T) {
	p := newPage()
	for i := 0; i < 8; i++ {
		y := 100 + float32(i)*13
		x1 := float32(290)
		if i == 7 {
			x1 = 200
		}
		p.at(40, x1, y, 10, "left column words number "+string(rune('a'+i)))
		p.at(310, 560, y, 10, "right column words number "+string(rune('a'+i)))
	}
	res := Build([]Page{p.Page})
	if len(res.Blocks) != 2 {
		t.Fatalf("blocks = %d %#v", len(res.Blocks), res.Blocks)
	}
	if !strings.HasPrefix(res.Blocks[0].Text, "left") || strings.Contains(res.Blocks[0].Text, "right") {
		t.Fatalf("left column mixed: %q", res.Blocks[0].Text)
	}
	if !strings.HasPrefix(res.Blocks[1].Text, "right") {
		t.Fatalf("right column order: %q", res.Blocks[1].Text)
	}
}

func TestBuildTableWithCaption(t *testing.T) {
	p := newPage()
	body(p, 2, "Before")
	p.gap(10)
	p.line(60, 400, 10, "Table 2: BLEU scores on newstest2014.")
	y := p.y + 4
	rows := [][]string{{"Model", "EN-DE", "EN-FR"}, {"ConvS2S", "25.16", "40.46"}, {"Transformer", "28.4", "41.8"}}
	for _, row := range rows {
		p.at(60, 200, y, 9, row[0])
		p.at(260, 320, y, 9, row[1])
		p.at(400, 460, y, 9, row[2])
		y += 13
	}
	p.y = y + 12
	body(p, 2, "After")
	res := Build([]Page{p.Page})
	var tb, cap Block
	for _, b := range res.Blocks {
		switch b.Kind {
		case Table:
			tb = b
		case Caption:
			cap = b
		}
	}
	if len(tb.Rows) != 3 || tb.Rows[2][0] != "Transformer" || tb.Rows[1][2] != "40.46" {
		t.Fatalf("table rows = %#v", tb.Rows)
	}
	if !strings.HasPrefix(cap.Text, "Table 2") {
		t.Fatalf("caption = %q", cap.Text)
	}
	ks := kinds(res)
	ci, ti := -1, -1
	for i, k := range ks {
		if k == Caption {
			ci = i
		}
		if k == Table {
			ti = i
		}
	}
	if ci < 0 || ti != ci+1 {
		t.Fatalf("caption should precede table: %v", ks)
	}
	if tb.Rect.Empty() {
		t.Fatal("table crop empty")
	}
}

func TestBuildFigureDropsInnerText(t *testing.T) {
	p := newPage()
	body(p, 2, "Prose")
	top := p.y
	p.at(100, 130, top+40, 7, "0.5")
	p.at(300, 330, top+120, 7, "epoch")
	p.at(60, 400, top+200, 9, "Figure 1: Training loss over time.")
	p.y = top + 230
	body(p, 2, "Tail")
	res := Build([]Page{p.Page})
	var fig *Block
	for i := range res.Blocks {
		if res.Blocks[i].Text == "0.5" || res.Blocks[i].Text == "epoch" {
			t.Fatalf("figure inner text kept: %q", res.Blocks[i].Text)
		}
		if res.Blocks[i].Kind == Figure {
			fig = &res.Blocks[i]
		}
	}
	if fig == nil || fig.Rect.H() < 150 {
		t.Fatalf("figure = %+v", fig)
	}
	if c := find(t, res, "Figure 1"); c.Kind != Caption {
		t.Fatalf("figure caption kind = %v", c.Kind)
	}
}

func TestBuildTOCMergesPages(t *testing.T) {
	p1 := newPage()
	p1.line(60, 200, 16, "Contents")
	p1.line(60, 540, 10, "Website . . . . . . . . . . vii")
	p1.line(60, 540, 10, "Acknowledgments . . . . . . . viii")
	p1.line(60, 540, 10, "1 Introduction . . . . . . . . 1")
	p2 := newPage()
	p2.line(60, 540, 10, "1.1 Who Should Read This Book? . . . 8")
	p2.line(60, 540, 10, "1.2 Historical Trends in Deep Learning . . 11")
	p2.line(60, 540, 10, "2 Linear Algebra . . . . . . . 31")
	p3 := newPage()
	p3.line(60, 300, 18, "Chapter 1 Introduction")
	body(p3, 3, "Inventors")
	res := Build([]Page{p1.Page, p2.Page, p3.Page})
	var toc *Block
	for i := range res.Blocks {
		if res.Blocks[i].Kind == TOC {
			if toc != nil {
				t.Fatal("TOC not merged into one block")
			}
			toc = &res.Blocks[i]
		}
	}
	if toc == nil || len(toc.Rows) != 6 {
		t.Fatalf("toc = %+v", toc)
	}
	if toc.Rows[0][0] != "Website" || toc.Rows[0][1] != "vii" || toc.Rows[4][0] != "1.2 Historical Trends in Deep Learning" {
		t.Fatalf("toc rows = %#v", toc.Rows)
	}
	if toc.Pages != [2]int{0, 1} {
		t.Fatalf("toc pages = %v", toc.Pages)
	}
	if h := find(t, res, "Chapter 1"); h.Kind != Heading {
		t.Fatalf("chapter heading kind = %v", h.Kind)
	}
}

func TestJoinTextCJK(t *testing.T) {
	cases := [][3]string{
		{"注意力机制", "已经成为", "注意力机制已经成为"},
		{"state-of-", "the-art", "state-of-the-art"},
		{"trans-", "duction", "transduction"},
		{"hello", "world", "hello world"},
		{"模型 BERT", "is", "模型 BERT is"},
	}
	for _, c := range cases {
		if got := joinText(c[0], c[1]); got != c[2] {
			t.Errorf("joinText(%q,%q) = %q want %q", c[0], c[1], got, c[2])
		}
	}
}

func TestCropAndRows(t *testing.T) {
	src := CropSrc(3, pdfapi.Rect{X0: 10, Y0: 20.25, X1: 300, Y1: 400})
	pg, r, ok := ParseCrop(src)
	if !ok || pg != 3 || r.X1 != 300 || r.Y0 < 20.1 || r.Y0 > 20.4 {
		t.Fatalf("ParseCrop(%q) = %d %+v %v", src, pg, r, ok)
	}
	if _, _, ok := ParseCrop("pdfcrop:1/2/3"); ok {
		t.Fatal("bad crop accepted")
	}
	rows := [][]string{{"模型", "英译德"}, {"Transformer", "28.4"}}
	if got := ParseRows(RowsText(rows)); len(got) != 2 || got[1][1] != "28.4" {
		t.Fatalf("rows roundtrip = %#v", got)
	}
	md := ParseRows("| 模型 | BLEU |\n|---|---|\n| 大号 | 41.8 |")
	if len(md) != 2 || md[1][0] != "大号" {
		t.Fatalf("markdown rows = %#v", md)
	}
}

func TestHTMLParsesIntoFlowdoc(t *testing.T) {
	p := newPage()
	p.line(120, 480, 20, "A Title For The Doc")
	p.gap(10)
	body(p, 3, "Body")
	res := Build([]Page{p.Page})
	res.Blocks = append(res.Blocks, Block{ID: "bt", Kind: TOC, Rows: [][]string{{"One", "1"}, {"Two", "2"}}})
	doc, err := flowdoc.ParseHTML(strings.NewReader(res.HTML()), flowdoc.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Title != "A Title For The Doc" {
		t.Fatalf("doc title = %q", doc.Title)
	}
	for _, blk := range res.Blocks {
		if blk.Kind == TOC {
			i := doc.BlockByID("bt")
			if i < 0 || i+1 >= len(doc.Blocks) || doc.Blocks[i].Kind != flowdoc.KindTableRow || doc.Blocks[i+1].Kind != flowdoc.KindTableRow {
				t.Fatalf("toc table id lost: %d", i)
			}
			continue
		}
		if doc.BlockByID(blk.ID) < 0 {
			t.Fatalf("block %s lost in flowdoc", blk.ID)
		}
	}
}

func TestExtractRealPDF(t *testing.T) {
	f, err := os.Open("../reader/testdata/en.pdf")
	if err != nil {
		t.Skip(err)
	}
	defer f.Close()
	st, _ := f.Stat()
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	pages, err := Extract(context.Background(), doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != doc.PageCount() {
		t.Fatalf("pages = %d", len(pages))
	}
	res := Build(pages)
	text := 0
	for _, b := range res.Blocks {
		text += len(b.Text)
	}
	if len(res.Blocks) == 0 || text == 0 {
		t.Fatalf("no text reflowed from en.pdf: %+v", res)
	}
	if len(res.Units()) == 0 {
		t.Fatal("no translatable units")
	}
}

func TestExtractCancels(t *testing.T) {
	doc, _ := pdfapi.Demo{Pages: 3}.Open(context.Background(), nil, 0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Extract(ctx, doc); err == nil {
		t.Fatal("expected cancel error")
	}
	pages, err := Extract(context.Background(), doc)
	if err != nil || len(pages) != 3 || len(pages[0].Lines) == 0 {
		t.Fatalf("demo extract = %d %v", len(pages), err)
	}
}

func TestBuildOCRScannedBookSpanish(t *testing.T) {
	for _, flagOCR := range []bool{true, false} {
		name := "explicitOCR"
		if !flagOCR {
			name = "inferredJitterOCR"
		}
		t.Run(name, func(t *testing.T) {
			mkLine := func(p *pg, x0, x1, size float32, text string) {
				p.Lines = append(p.Lines, Line{
					Text: text,
					Size: size,
					OCR:  flagOCR,
					Rect: pdfapi.Rect{X0: x0, X1: x1, Y0: p.y, Y1: p.y + size},
				})
				p.y += 16
			}

			p1 := newPage()
			// Paragraph with wildly fluctuating OCR line sizes + slightly short wrap before "original"
			mkLine(p1, 60, 488, 9.8, "sino a modelarse conforme a lo más alto y, mejor, a lo más")
			mkLine(p1, 60, 535, 13.2, "original y auténtico. ¿Por qué en donde tantos han fracasado")
			mkLine(p1, 60, 530, 9.6, "no ha de acertar la poesía, develando el secreto de México,")
			mkLine(p1, 60, 410, 11.4, "mostrando la verdad de su destino y purificando ese destino?")
			p1.gap(18)
			// Footnote with ragged right wrap before "y mitología»,"
			mkLine(p1, 60, 482, 8.6, "«Poesía y mitología. Novela y mito» se publicó, con el título «Poesía")
			mkLine(p1, 60, 520, 9.8, "y mitología», en Letras de México, año 5, vol. 6, 15 de diciembre de")
			mkLine(p1, 60, 180, 9.0, "1942.")

			p2 := newPage()
			// Real essay heading
			mkLine(p2, 120, 460, 17.5, "Poesía de soledad y poesía de comunión")
			p2.gap(16)
			// Body paragraph with hyphenated wraps and OCR jitter
			mkLine(p2, 80, 528, 10.2, "En el mundo moderno, la poesía nos devora y simultá-")
			mkLine(p2, 60, 532, 13.0, "neamente nos alimenta con una realidad más viva, que todas")
			mkLine(p2, 60, 515, 10.4, "las ideas y sistemas que pretenden conte-")
			mkLine(p2, 60, 530, 12.6, "ner la rica y casi ofensiva espontaneidad mediante una con-")
			mkLine(p2, 60, 470, 11.0, "vención y un artificial acuerdo.")

			res := Build([]Page{p1.Page, p2.Page})

			// Page 1 has no real cover title -> must not hijack body text as Title
			if res.Title != "" {
				t.Fatalf("unexpected title hijacked from OCR body: %q", res.Title)
			}

			// Paragraph 1 must be merged into a single Para (not broken, not Heading)
			para1 := find(t, res, "sino a modelarse")
			if para1.Kind != Para {
				t.Fatalf("para1 kind = %v, want Para (%q)", para1.Kind, para1.Text)
			}
			for _, sub := range []string{"a lo más original y auténtico.", "no ha de acertar la poesía", "purificando ese destino?"} {
				if !strings.Contains(para1.Text, sub) {
					t.Fatalf("para1 missing %q: %q", sub, para1.Text)
				}
			}

			// Footnote must be merged into a single Para
			fn := find(t, res, "«Poesía y mitología.")
			if fn.Kind != Para {
				t.Fatalf("footnote kind = %v, want Para", fn.Kind)
			}
			if !strings.Contains(fn.Text, "con el título «Poesía y mitología», en Letras de México") {
				t.Fatalf("footnote broken across lines: %q", fn.Text)
			}

			// Real essay title must be detected as Heading
			h := find(t, res, "Poesía de soledad y poesía de comunión")
			if h.Kind != Heading {
				t.Fatalf("essay title kind = %v, want Heading", h.Kind)
			}

			// Hyphenated body paragraph must merge and de-hyphenate cleanly
			p2Body := find(t, res, "En el mundo moderno")
			if p2Body.Kind != Para {
				t.Fatalf("p2Body kind = %v, want Para", p2Body.Kind)
			}
			for _, sub := range []string{"simultáneamente nos alimenta", "pretenden contener la rica", "mediante una convención y un artificial acuerdo."} {
				if !strings.Contains(p2Body.Text, sub) {
					t.Fatalf("p2Body missing %q: %q", sub, p2Body.Text)
				}
			}

			// Only the real essay title should be a Heading (zero false TOC entries!)
			var headings []string
			for _, b := range res.Blocks {
				if b.Kind == Heading {
					headings = append(headings, b.Text)
				}
			}
			if len(headings) != 1 || headings[0] != "Poesía de soledad y poesía de comunión" {
				t.Fatalf("headings = %#v, want only essay title", headings)
			}
		})
	}
}

func TestBuildOCREndToEndLegacyTextLayer(t *testing.T) {
	// Simulate an already-OCR'd PDF on disk where each word was written with its
	// own tight pixel bounding-box height (old GoteroOCR / external OCR tools).
	doc, err := pdf.OpenFile("../reader/testdata/scanned.pdf", pdf.Options{})
	if err != nil {
		t.Skip(err)
	}
	defer doc.Close()

	// Build 4 lines of Spanish prose with per-word height jitter:
	// short x-height words ("sino", "a", "no") = 8pt; tall words ("original", "¿Por") = 14pt.
	type wspec struct {
		text string
		w, h float64
	}
	lines := [][]wspec{
		{{"sino", 32, 8.0}, {"a", 10, 7.5}, {"modelarse", 72, 11.5}, {"conforme", 68, 11.0}, {"a", 10, 7.5}, {"lo", 16, 10.5}, {"más", 30, 10.5}, {"alto", 28, 11.0}, {"y,", 14, 11.0}, {"mejor,", 48, 12.0}, {"a", 10, 7.5}, {"lo", 16, 10.5}, {"más", 30, 10.5}},
		{{"original", 62, 14.0}, {"y", 10, 10.5}, {"auténtico.", 72, 12.0}, {"¿Por", 34, 13.5}, {"qué", 28, 12.5}, {"en", 18, 8.0}, {"donde", 46, 11.0}, {"tantos", 48, 11.0}, {"han", 28, 11.0}, {"fracasado", 72, 11.5}},
		{{"no", 18, 8.0}, {"ha", 18, 11.0}, {"de", 18, 11.0}, {"acertar", 54, 10.5}, {"la", 14, 11.0}, {"poesía,", 52, 13.0}, {"que", 28, 11.0}, {"pretenden", 72, 11.5}, {"conte-", 48, 11.0}},
		{{"ner", 26, 8.5}, {"la", 14, 11.0}, {"verdad", 50, 11.0}, {"de", 18, 11.0}, {"su", 18, 8.0}, {"destino", 54, 11.0}, {"y", 10, 10.5}, {"purificando", 82, 13.5}, {"ese", 24, 8.0}, {"destino?", 60, 12.0}},
	}
	var words []zotero.OCRWord
	y := 680.0
	for _, ln := range lines {
		x := 72.0
		for _, w := range ln {
			words = append(words, zotero.OCRWord{
				Text: w.text,
				Rect: [4]float64{x, y, x + w.w, y + w.h},
			})
			x += w.w + 5
		}
		y -= 18
	}

	out, err := zotero.WriteTextLayer(context.Background(), doc, []zotero.OCRPage{{PageIndex: 0, Words: words}})
	if err != nil {
		t.Fatal(err)
	}
	apiDoc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	defer apiDoc.Close()

	pages, err := Extract(context.Background(), apiDoc)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) == 0 || len(pages[0].Lines) < 4 {
		t.Fatalf("extracted lines = %+v", pages)
	}
	for i, l := range pages[0].Lines {
		if !l.OCR {
			t.Fatalf("line %d %q: OCR flag not set", i, l.Text)
		}
	}
	res := Build(pages)
	if len(res.Blocks) != 1 || res.Blocks[0].Kind != Para {
		t.Fatalf("expected 1 merged Para block, got %#v", res.Blocks)
	}
	for _, sub := range []string{"sino a modelarse", "original y auténtico.", "no ha de acertar la poesía,", "pretenden contener la verdad", "purificando ese destino?"} {
		if !strings.Contains(res.Blocks[0].Text, sub) {
			t.Fatalf("merged text missing %q: %q", sub, res.Blocks[0].Text)
		}
	}
}

func TestBuildOCRAiryLeadingAndIndentedParagraphs(t *testing.T) {
	p := newPage()
	add := func(x0, x1, size float32, text string) {
		p.Lines = append(p.Lines, Line{
			Text: text,
			Size: size,
			OCR:  true,
			Rect: pdfapi.Rect{X0: x0, X1: x1, Y0: p.y, Y1: p.y + size},
		})
		p.y += 19 // airy leading ~1.9x body size
	}
	// Paragraph 1 (indented first line, airy leading)
	add(84, 535, 9.8, "First indented paragraph starts here and wraps cleanly onto the")
	add(60, 530, 10.6, "second line despite airy scanned leading that exceeds 1.75 times")
	add(60, 532, 9.5, "the tight OCR box height and ends right at the column margin.")
	// Paragraph 2 (indented new paragraph, no blank line)
	add(84, 530, 10.2, "Second paragraph begins indented right after a sentence end and")
	add(60, 340, 10.8, "finishes cleanly on a short line.")
	// Blank line gap -> Paragraph 3
	p.gap(16)
	add(60, 520, 10.0, "Third paragraph starts after a visible blank line gap.")

	res := Build([]Page{p.Page})
	if len(res.Blocks) != 3 {
		t.Fatalf("expected 3 paragraphs, got %d: %#v", len(res.Blocks), res.Blocks)
	}
	for i, b := range res.Blocks {
		if b.Kind != Para {
			t.Fatalf("block %d kind = %v, want Para", i, b.Kind)
		}
	}
	if !strings.Contains(res.Blocks[0].Text, "First indented paragraph") || !strings.Contains(res.Blocks[0].Text, "column margin.") {
		t.Fatalf("para 0 = %q", res.Blocks[0].Text)
	}
	if !strings.Contains(res.Blocks[1].Text, "Second paragraph begins") || !strings.Contains(res.Blocks[1].Text, "short line.") {
		t.Fatalf("para 1 = %q", res.Blocks[1].Text)
	}
}

func TestBuildOCRJustifiedNoFalseTable(t *testing.T) {
	p := newPage()
	for i := 0; i < 4; i++ {
		y := 100 + float32(i)*15
		// Simulate an OCR line split across a slightly wide justified space (15pt = 1.5*size)
		p.Lines = append(p.Lines,
			Line{Text: "Ordinary justified prose fragment", Size: 10, OCR: true, Rect: pdfapi.Rect{X0: 60, X1: 280, Y0: y, Y1: y + 10}},
			Line{Text: "continuing on the same line", Size: 10.4, OCR: true, Rect: pdfapi.Rect{X0: 295, X1: 530, Y0: y, Y1: y + 10.4}},
		)
	}
	res := Build([]Page{p.Page})
	for _, b := range res.Blocks {
		if b.Kind == Table {
			t.Fatalf("justified OCR prose misclassified as Table: %+v", b)
		}
	}
	if len(res.Blocks) != 1 || res.Blocks[0].Kind != Para {
		t.Fatalf("expected 1 Para block, got %#v", res.Blocks)
	}
}

func TestBuildOCRCJKScannedBook(t *testing.T) {
	p := newPage()
	add := func(x0, x1, size float32, text string) {
		p.Lines = append(p.Lines, Line{
			Text: text,
			Size: size,
			OCR:  true,
			Rect: pdfapi.Rect{X0: x0, X1: x1, Y0: p.y, Y1: p.y + size},
		})
		p.y += 18
	}
	add(160, 440, 18.0, "诗意与孤独")
	p.gap(16)
	add(60, 220, 11.5, "第一章 导论")
	p.gap(10)
	add(84, 530, 10.0, "扫描版图书经过光学字符识别之后，每一行的边框高度往往存在")
	add(60, 535, 11.8, "不同程度的抖动，如果重排算法直接按严格字号差切分段落就会")
	add(60, 320, 10.2, "把完整句子拆得支离破碎。")

	res := Build([]Page{p.Page})
	if res.Title != "诗意与孤独" {
		t.Fatalf("title = %q", res.Title)
	}
	h := find(t, res, "第一章 导论")
	if h.Kind != Heading {
		t.Fatalf("chapter kind = %v, want Heading", h.Kind)
	}
	body := find(t, res, "扫描版图书")
	if body.Kind != Para {
		t.Fatalf("body kind = %v, want Para", body.Kind)
	}
	want := "扫描版图书经过光学字符识别之后，每一行的边框高度往往存在不同程度的抖动，如果重排算法直接按严格字号差切分段落就会把完整句子拆得支离破碎。"
	if body.Text != want {
		t.Fatalf("body = %q, want %q", body.Text, want)
	}
}

func TestBuildOCRTwoColumnOffCenterAndContinuity(t *testing.T) {
	// Off-center scanned two-column paper: gutter sits at x=275 (25pt left of W/2=300),
	// with spanning title, OCR size jitter, short paragraph end, and a sentence continuing
	// from bottom of left column -> top of right column -> top of page 2 left column!
	p1 := &pg{Page: Page{W: 600, H: 800}}
	p1.Lines = append(p1.Lines, Line{
		Text: "Neural Reflow for Scanned Two-Column Papers",
		Size: 18,
		OCR:  true,
		Rect: pdfapi.Rect{X0: 70, X1: 490, Y0: 70, Y1: 88},
	})
	leftLines := []struct {
		x1   float32
		size float32
		text string
	}{
		{140, 10.2, "1 Introduction"},
		{264, 9.6, "Scanned academic papers frequently have"},
		{266, 11.8, "asymmetric margins because of physical"},
		{180, 10.4, "scanner alignment."},
		{262, 9.8, "When a paragraph runs to the bottom of"},
		{264, 11.4, "the left column it should continue seam-"},
	}
	rightLines := []struct {
		x1   float32
		size float32
		text string
	}{
		{522, 10.6, "lessly at the top of the right column with"},
		{430, 9.8, "zero artificial breaks."},
		{380, 10.4, "2 Methods"},
		{524, 11.2, "Our algorithm detects the real column"},
		{522, 9.5, "gutter dynamically instead of assuming"},
		{520, 11.0, "the page midpoint and keeps reading across"},
	}
	for i, l := range leftLines {
		y := 130 + float32(i)*16
		p1.Lines = append(p1.Lines, Line{
			Text: l.text,
			Size: l.size,
			OCR:  true,
			Rect: pdfapi.Rect{X0: 30, X1: l.x1, Y0: y, Y1: y + l.size},
		})
	}
	for i, l := range rightLines {
		y := 130 + float32(i)*16
		p1.Lines = append(p1.Lines, Line{
			Text: l.text,
			Size: l.size,
			OCR:  true,
			Rect: pdfapi.Rect{X0: 286, X1: l.x1, Y0: y, Y1: y + l.size},
		})
	}

	p2 := &pg{Page: Page{W: 600, H: 800}}
	p2Left := []string{
		"page boundaries smoothly.",
		"Additional left column text on page two",
		"continues normally without interleaving",
		"with the right column on the same page",
		"or triggering false table detection.",
	}
	p2Right := []string{
		"Meanwhile the right column on page two",
		"starts cleanly after the left column",
		"completes all of its paragraphs and",
		"preserves natural reading order from",
		"top to bottom.",
	}
	for i, txt := range p2Left {
		y := 100 + float32(i)*16
		x1 := float32(264)
		if i == 0 || i == len(p2Left)-1 {
			x1 = 190
		}
		p2.Lines = append(p2.Lines, Line{Text: txt, Size: 10 + float32(i%3)*0.7, OCR: true, Rect: pdfapi.Rect{X0: 30, X1: x1, Y0: y, Y1: y + 10}})
	}
	for i, txt := range p2Right {
		y := 100 + float32(i)*16
		x1 := float32(522)
		if i == len(p2Right)-1 {
			x1 = 380
		}
		p2.Lines = append(p2.Lines, Line{Text: txt, Size: 10.2 + float32(i%2)*0.8, OCR: true, Rect: pdfapi.Rect{X0: 286, X1: x1, Y0: y, Y1: y + 10}})
	}

	res := Build([]Page{p1.Page, p2.Page})
	if res.Title != "Neural Reflow for Scanned Two-Column Papers" {
		t.Fatalf("title = %q", res.Title)
	}
	for _, b := range res.Blocks {
		if b.Kind == Table {
			t.Fatalf("two-column prose misclassified as Table: %+v", b)
		}
	}
	// Check left-column -> right-column cross-column continuity & de-hyphenation!
	crossCol := find(t, res, "When a paragraph runs")
	if !strings.Contains(crossCol.Text, "continue seamlessly at the top of the right column with zero artificial breaks.") {
		t.Fatalf("left->right column continuity broken: %q", crossCol.Text)
	}
	// Check page 1 right-column -> page 2 left-column cross-page continuity!
	crossPage := find(t, res, "Our algorithm detects")
	if !strings.Contains(crossPage.Text, "keeps reading across page boundaries smoothly.") {
		t.Fatalf("p1 right -> p2 left cross-page continuity broken: %q", crossPage.Text)
	}
	// Check reading order: Intro < crossCol < Methods < crossPage < p2Left < p2Right
	idx := func(prefix string) int {
		for i, b := range res.Blocks {
			if strings.HasPrefix(b.Text, prefix) {
				return i
			}
		}
		t.Fatalf("missing block %q in %#v", prefix, res.Blocks)
		return -1
	}
	if !(idx("1 Introduction") < idx("Scanned academic") &&
		idx("Scanned academic") < idx("When a paragraph") &&
		idx("When a paragraph") < idx("2 Methods") &&
		idx("2 Methods") < idx("Our algorithm") &&
		idx("Our algorithm") < idx("Additional left") &&
		idx("Additional left") < idx("Meanwhile the right")) {
		t.Fatalf("wrong two-column reading order: %#v", res.Blocks)
	}
}

func TestBuildOCRTwoColumnGutterResplitAndMultiLineCrossPage(t *testing.T) {
	// Test that a merged line spanning across a detected two-column gutter (whose gap was
	// slightly narrower than splitQuad's standalone threshold) gets cleanly split at the gutter,
	// AND that a paragraph continuing from page 1 right column onto 2+ lines of page 2 left column
	// does not break after line 1 of page 2!
	mkSpanQuad := func(leftText, rightText string, y, size float32) Line {
		full := leftText + " " + rightText
		rs := []rune(full)
		crs := make([]pdfapi.Rect, len(rs))
		leftN := len([]rune(leftText))
		rightN := len([]rune(rightText))
		for i := 0; i < leftN; i++ {
			x0 := 24 + float32(i)*(253/float32(leftN))
			x1 := 24 + float32(i+1)*(253/float32(leftN))
			crs[i] = pdfapi.Rect{X0: x0, Y0: y, X1: x1, Y1: y + size}
		}
		// Gutter space: 16pt wide at [277..293]
		crs[leftN] = pdfapi.Rect{X0: 277, Y0: y, X1: 293, Y1: y + size}
		for j := 0; j < rightN; j++ {
			x0 := 293 + float32(j)*(253/float32(rightN))
			x1 := 293 + float32(j+1)*(253/float32(rightN))
			crs[leftN+1+j] = pdfapi.Rect{X0: x0, Y0: y, X1: x1, Y1: y + size}
		}
		return Line{
			Text:      full,
			Size:      size,
			OCR:       true,
			Rect:      pdfapi.Rect{X0: 24, Y0: y, X1: 546, Y1: y + size},
			charRects: crs,
		}
	}

	p1 := &pg{Page: Page{W: 612, H: 792}}
	leftTexts := []string{
		"Left column line one starts the opening",
		"paragraph cleanly and stays inside the",
		"left column even when a merged row has",
		"only a sixteen point gutter gap between",
		"the two columns on this scanned page.",
	}
	rightTexts := []string{
		"Right column begins a brand new section",
		"paragraph after the left column finishes",
		"and continues down to the bottom of page",
		"one where the sentence wraps onto page",
		"two left column for two whole lines",
	}
	for i := 0; i < len(leftTexts); i++ {
		y := 100 + float32(i)*16
		if i == 2 {
			// Merged across gutter [277..293] -> must be re-split by splitLinesAtGutter!
			p1.Lines = append(p1.Lines, mkSpanQuad(leftTexts[i], rightTexts[i], y, 13.5))
			continue
		}
		lx1 := float32(277)
		if i == len(leftTexts)-1 {
			lx1 = 230
		}
		p1.Lines = append(p1.Lines,
			Line{Text: leftTexts[i], Size: 12.5, OCR: true, Rect: pdfapi.Rect{X0: 24, X1: lx1, Y0: y, Y1: y + 12.5}},
			Line{Text: rightTexts[i], Size: 12.5, OCR: true, Rect: pdfapi.Rect{X0: 293, X1: 546, Y0: y, Y1: y + 12.5}},
		)
	}
	// Extra left/right lines so detectColumns has >= 5 per side even before re-split
	p1.Lines = append(p1.Lines,
		Line{Text: "Final left column note on page one.", Size: 12.5, OCR: true, Rect: pdfapi.Rect{X0: 24, X1: 220, Y0: 180, Y1: 192.5}},
		Line{Text: "before concluding smoothly on page", Size: 12.5, OCR: true, Rect: pdfapi.Rect{X0: 293, X1: 546, Y0: 180, Y1: 192.5}},
	)

	p2 := &pg{Page: Page{W: 612, H: 792}}
	p2Left := []string{
		"two without breaking after the first line",
		"of the newly entered left column.",
		"Next paragraph on page two left column",
		"has enough lines to confirm two-column",
		"detection on page two as well.",
	}
	p2Right := []string{
		"Right column on page two stays separate",
		"and follows after the left column",
		"finishes all of its paragraphs cleanly",
		"from top to bottom without any",
		"interleaving.",
	}
	for i := 0; i < len(p2Left); i++ {
		y := 80 + float32(i)*16
		lx1 := float32(277)
		if i == 1 || i == 4 {
			lx1 = 200
		}
		rx1 := float32(546)
		if i == 4 {
			rx1 = 360
		}
		p2.Lines = append(p2.Lines,
			Line{Text: p2Left[i], Size: 12.5, OCR: true, Rect: pdfapi.Rect{X0: 24, X1: lx1, Y0: y, Y1: y + 12.5}},
			Line{Text: p2Right[i], Size: 12.5, OCR: true, Rect: pdfapi.Rect{X0: 293, X1: rx1, Y0: y, Y1: y + 12.5}},
		)
	}

	res := Build([]Page{p1.Page, p2.Page})
	leftPara := find(t, res, "Left column line one")
	if strings.Contains(leftPara.Text, "Right column") || strings.Contains(leftPara.Text, "continues down") {
		t.Fatalf("left column interleaved with right column: %q", leftPara.Text)
	}
	if !strings.Contains(leftPara.Text, "only a sixteen point gutter gap between the two columns") {
		t.Fatalf("merged row not re-split into left column: %q", leftPara.Text)
	}
	cross := find(t, res, "Right column begins")
	wantTail := "before concluding smoothly on page two without breaking after the first line of the newly entered left column."
	if !strings.Contains(cross.Text, wantTail) {
		t.Fatalf("cross-page multi-line continuity broken: %q", cross.Text)
	}
}
