package pdfreflow

import (
	"context"
	"os"
	"strings"
	"testing"

	"gotero/internal/flowdoc"
	"gotero/internal/pdf/pdfengine"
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
