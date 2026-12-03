package flowdoc

import (
	"strings"
	"testing"
)

func mustParse(t *testing.T, src string, opts Options) *Doc {
	t.Helper()
	d, err := ParseHTML(strings.NewReader(src), opts)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return d
}

func blockText(d *Doc, i int) string {
	return textOfSpans(d.Blocks[i].Spans)
}

func TestWhitespaceCollapse(t *testing.T) {
	cases := []struct {
		name string
		html string
		text string
	}{
		{"collapse", "<p>  hello \n\t world  </p>", "hello world"},
		{"inline", "<p>a <b> b </b> c</p>", "a b c"},
		{"blocks", "<p>one</p><p>two</p>", "one\ntwo"},
		{"br", "<p>a<br>b</p>", "a\nb"},
		{"leading", "<p>   x   </p>", "x"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := mustParse(t, c.html, Options{})
			if got := d.Text(); got != c.text {
				t.Fatalf("text = %q, want %q", got, c.text)
			}
		})
	}
}

func TestInlineStyles(t *testing.T) {
	d := mustParse(t, `<p>a <b>b <i>bi</i></b> <code>c</code><sup>1</sup></p>`, Options{})
	if len(d.Blocks) != 1 {
		t.Fatalf("blocks = %d", len(d.Blocks))
	}
	want := []struct {
		text                    string
		bold, italic, code, sup bool
	}{
		{"a ", false, false, false, false},
		{"b ", true, false, false, false},
		{"bi", true, true, false, false},
		{" ", false, false, false, false},
		{"c", false, false, true, false},
		{"1", false, false, false, true},
	}
	spans := d.Blocks[0].Spans
	if len(spans) != len(want) {
		t.Fatalf("spans = %d (%q), want %d", len(spans), blockText(d, 0), len(want))
	}
	for i, w := range want {
		s := spans[i]
		if s.Text != w.text || s.Bold != w.bold || s.Italic != w.italic || s.Code != w.code || s.Sup != w.sup {
			t.Fatalf("span %d = %+v, want %+v", i, s, w)
		}
	}
}

func TestNestedLists(t *testing.T) {
	src := `<ul><li>a<ul><li>b<ol start="3"><li>c</li><li>d</li></ol></li></ul></li><li>e</li></ul>`
	d := mustParse(t, src, Options{})
	type check struct {
		text   string
		marker string
		depth  int
	}
	want := []check{
		{"a", "•", 0},
		{"b", "◦", 1},
		{"c", "3.", 2},
		{"d", "4.", 2},
		{"e", "•", 0},
	}
	if len(d.Blocks) != len(want) {
		t.Fatalf("blocks = %d, want %d: %+v", len(d.Blocks), len(want), d.Blocks)
	}
	for i, w := range want {
		blk := d.Blocks[i]
		if textOfSpans(blk.Spans) != w.text || blk.Marker != w.marker || blk.Depth != w.depth {
			t.Fatalf("block %d = %q %q depth %d, want %+v", i, textOfSpans(blk.Spans), blk.Marker, blk.Depth, w)
		}
		if blk.Kind != KindListItem {
			t.Fatalf("block %d kind = %v", i, blk.Kind)
		}
	}
}

func TestOrderedListAlphaRomanReversed(t *testing.T) {
	d := mustParse(t, `<ol type="a"><li>x</li><li>y</li></ol><ol type="I" reversed><li>p</li><li>q</li></ol>`, Options{})
	markers := []string{d.Blocks[0].Marker, d.Blocks[1].Marker, d.Blocks[2].Marker, d.Blocks[3].Marker}
	want := []string{"a.", "b.", "II.", "I."}
	for i := range want {
		if markers[i] != want[i] {
			t.Fatalf("markers = %v, want %v", markers, want)
		}
	}
}

func TestBlockquote(t *testing.T) {
	d := mustParse(t, `<blockquote><p>a</p><p>b</p></blockquote>`, Options{})
	if len(d.Blocks) != 2 {
		t.Fatalf("blocks = %d", len(d.Blocks))
	}
	for i, blk := range d.Blocks {
		if blk.Kind != KindQuote || blk.Depth != 1 {
			t.Fatalf("block %d = %v depth %d", i, blk.Kind, blk.Depth)
		}
	}
	if d.Text() != "a\nb" {
		t.Fatalf("text = %q", d.Text())
	}
}

func TestPre(t *testing.T) {
	d := mustParse(t, "<pre>  a\n    b</pre>", Options{})
	if len(d.Blocks) != 1 || d.Blocks[0].Kind != KindPre {
		t.Fatalf("blocks = %+v", d.Blocks)
	}
	if got := blockText(d, 0); got != "  a\n    b" {
		t.Fatalf("text = %q", got)
	}
	if !d.Blocks[0].Spans[0].Code {
		t.Fatal("pre span not code")
	}
}

func TestTable(t *testing.T) {
	d := mustParse(t, `<table><caption>Cap</caption><tr><th>h1</th><th>h2</th></tr><tr><td>a</td><td>b</td></tr></table>`, Options{})
	if len(d.Blocks) != 3 {
		t.Fatalf("blocks = %d: %+v", len(d.Blocks), d.Blocks)
	}
	if d.Blocks[0].Kind != KindCaption || textOfSpans(d.Blocks[0].Spans) != "Cap" {
		t.Fatalf("caption = %+v", d.Blocks[0])
	}
	row := d.Blocks[1]
	if row.Kind != KindTableRow || len(row.Cells) != 2 {
		t.Fatalf("row = %+v", row)
	}
	if textOfSpans(row.Cells[0]) != "h1" || textOfSpans(row.Cells[1]) != "h2" {
		t.Fatalf("cells = %q %q", textOfSpans(row.Cells[0]), textOfSpans(row.Cells[1]))
	}
	if !row.Cells[0][0].Bold {
		t.Fatal("th not bold")
	}
	if got := textOfSpans(d.Blocks[2].Spans); got != "a b" {
		t.Fatalf("row text = %q", got)
	}
}

func TestImagesBasic(t *testing.T) {
	d := mustParse(t, `<figure><img src="a.jpg" alt="A" width="100" height="50"></figure>`, Options{})
	if len(d.Blocks) != 1 || d.Blocks[0].Kind != KindImage {
		t.Fatalf("blocks = %+v", d.Blocks)
	}
	if img := d.Blocks[0].Image; img == nil || img.Src != "a.jpg" || img.Alt != "A" || img.Width != 100 || img.Height != 50 {
		t.Fatalf("image = %+v", d.Blocks[0].Image)
	}
	d = mustParse(t, `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 10 10"><image xlink:href="cover.png" width="60" height="90"/></svg>`, Options{})
	if len(d.Blocks) != 1 || d.Blocks[0].Kind != KindImage || d.Blocks[0].Image.Src != "cover.png" {
		t.Fatalf("svg blocks = %+v", d.Blocks)
	}
}

func TestCSS(t *testing.T) {
	src := `<html><head><style>
p { color: red; text-align: right }
.x { font-weight: bold; margin-left: 2em }
#i { font-style: italic }
div p { text-indent: 1.5em }
p.x { font-size: 150% }
.hide { display: none }
</style></head><body><p class="x" id="i">a</p><div><p>b</p></div><p style="color: blue">c</p><p class="hide">hidden</p></body></html>`
	d := mustParse(t, src, Options{})
	if len(d.Blocks) != 3 {
		t.Fatalf("blocks = %d: %+v", len(d.Blocks), d.Blocks)
	}
	b := d.Blocks[0]
	if !b.Spans[0].Bold || !b.Spans[0].Italic || b.Spans[0].Color != "red" || b.Align != "right" {
		t.Fatalf("block0 = %+v span %+v", b, b.Spans[0])
	}
	if b.Spans[0].Scale != 1.5 {
		t.Fatalf("scale = %v", b.Spans[0].Scale)
	}
	if b.Indent != 2 {
		t.Fatalf("indent = %v", b.Indent)
	}
	if d.Blocks[1].FirstLineIndent != 1.5 {
		t.Fatalf("first line indent = %v", d.Blocks[1].FirstLineIndent)
	}
	if d.Blocks[2].Spans[0].Color != "blue" {
		t.Fatalf("inline color = %q", d.Blocks[2].Spans[0].Color)
	}
}

func TestExternalStylesheet(t *testing.T) {
	var asked []string
	d := mustParse(t, `<html><head><link rel="stylesheet" href="book.css"></head><body><p class="c">x</p></body></html>`, Options{
		LoadResource: func(href string) ([]byte, error) {
			asked = append(asked, href)
			return []byte(".c { color: green; text-decoration: underline }"), nil
		},
	})
	if len(asked) != 1 || asked[0] != "book.css" {
		t.Fatalf("asked = %v", asked)
	}
	s := d.Blocks[0].Spans[0]
	if s.Color != "green" || !s.Underline {
		t.Fatalf("span = %+v", s)
	}
}

func TestAnchorAndHeadings(t *testing.T) {
	d := mustParse(t, `<h1 id="top">Title</h1><p><a name="n1"></a>body</p>`, Options{})
	if d.Title != "Title" {
		t.Fatalf("title = %q", d.Title)
	}
	if d.Blocks[0].Kind != KindHeading || d.Blocks[0].Level != 1 {
		t.Fatalf("heading = %+v", d.Blocks[0])
	}
	if d.BlockByID("top") != 0 || d.BlockByID("n1") != 1 {
		t.Fatalf("ids: top=%d n1=%d", d.BlockByID("top"), d.BlockByID("n1"))
	}
	if d.Blocks[1].Kind != KindParagraph || textOfSpans(d.Blocks[1].Spans) != "body" {
		t.Fatalf("para = %+v", d.Blocks[1])
	}
}

func TestRuby(t *testing.T) {
	d := mustParse(t, `<p><ruby>汉<rt>hàn</rt></ruby>字</p>`, Options{})
	if got := d.Text(); got != "汉(hàn)字" {
		t.Fatalf("text = %q", got)
	}
}

func TestDefinitionList(t *testing.T) {
	d := mustParse(t, `<dl><dt>term</dt><dd>definition</dd></dl>`, Options{})
	if len(d.Blocks) != 2 {
		t.Fatalf("blocks = %d: %+v", len(d.Blocks), d.Blocks)
	}
	if textOfSpans(d.Blocks[0].Spans) != "term" || textOfSpans(d.Blocks[1].Spans) != "definition" {
		t.Fatalf("blocks = %q %q", blockText(d, 0), blockText(d, 1))
	}
	if d.Blocks[1].Indent != 1 {
		t.Fatalf("dd indent = %v", d.Blocks[1].Indent)
	}
}

func TestLinksAndInlineImages(t *testing.T) {
	d := mustParse(t, `<p>see <a href="https://example.com">this</a> <img src="i.png" alt="i"> end</p>`, Options{})
	var link bool
	var img bool
	for _, s := range d.Blocks[0].Spans {
		if s.Text == "this" && s.Href == "https://example.com" {
			link = true
		}
		if s.Image != nil && s.Image.Src == "i.png" {
			img = true
		}
	}
	if !link || !img {
		t.Fatalf("link=%v img=%v spans=%+v", link, img, d.Blocks[0].Spans)
	}
	if d.Blocks[0].Kind != KindParagraph {
		t.Fatalf("kind = %v", d.Blocks[0].Kind)
	}
}

func TestCSSChildCommaAndOrder(t *testing.T) {
	src := `<html><head><style>
div p, span { color: red }
#x > p { color: green }
p { color: blue }
</style></head><body><div id="x"><p>a</p><span>b</span></div><div><p>c</p></div><p>d</p></body></html>`
	d := mustParse(t, src, Options{})
	if got := d.Blocks[0].Spans[0].Color; got != "green" {
		t.Fatalf("child combinator color = %q", got)
	}
	if got := d.Blocks[1].Spans[0].Color; got != "red" {
		t.Fatalf("comma selector color = %q", got)
	}
	if got := d.Blocks[2].Spans[0].Color; got != "red" {
		t.Fatalf("descendant color = %q", got)
	}
	if got := d.Blocks[3].Spans[0].Color; got != "blue" {
		t.Fatalf("order color = %q", got)
	}
}

func TestWhiteSpacePreAndHidden(t *testing.T) {
	d := mustParse(t, `<p style="white-space: pre">a  b</p><p hidden>x</p><p style="display:none">y</p>`, Options{})
	if len(d.Blocks) != 1 {
		t.Fatalf("blocks = %d", len(d.Blocks))
	}
	if got := blockText(d, 0); got != "a  b" {
		t.Fatalf("pre text = %q", got)
	}
}

func TestStylesheetAtRules(t *testing.T) {
	d := mustParse(t, `<html><head><link rel="stylesheet" href="x.css"></head><body><p class="c">x</p></body></html>`, Options{
		LoadResource: func(string) ([]byte, error) {
			return []byte(`@import url("a.css"); @media print { .c { color: black } } .c { color: teal }`), nil
		},
	})
	if got := d.Blocks[0].Spans[0].Color; got != "teal" {
		t.Fatalf("color = %q", got)
	}
}
