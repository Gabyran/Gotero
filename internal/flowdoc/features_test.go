package flowdoc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

func TestParseHTMLRootEncodings(t *testing.T) {
	utf16le := func(s string) []byte {
		units := utf16.Encode([]rune(s))
		out := []byte{0xFF, 0xFE}
		for _, u := range units {
			var b [2]byte
			binary.LittleEndian.PutUint16(b[:], u)
			out = append(out, b[:]...)
		}
		return out
	}
	encode := func(enc encoding.Encoding, s string) []byte {
		out, err := enc.NewEncoder().Bytes([]byte(s))
		if err != nil {
			t.Fatalf("encode: %v", err)
		}
		return out
	}
	page := func(meta, body string) string {
		return `<html><head>` + meta + `</head><body><p>` + body + `</p></body></html>`
	}
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"utf8-bom", append([]byte{0xEF, 0xBB, 0xBF}, []byte(page("", "中文"))...), "中文"},
		{"utf8-no-meta", []byte(page("", "中文")), "中文"},
		{"utf16le-bom", utf16le(page("", "中文")), "中文"},
		{"gbk", encode(simplifiedchinese.GBK, page(`<meta charset="gbk">`, "汉语")), "汉语"},
		{"gb18030", encode(simplifiedchinese.GB18030, page(`<meta charset="gb18030">`, "汉字")), "汉字"},
		{"gb2312", encode(simplifiedchinese.GBK, page(`<meta charset="gb2312">`, "汉语")), "汉语"},
		{"http-equiv-gbk", encode(simplifiedchinese.GBK, page(`<meta http-equiv="Content-Type" content="text/html; charset=gbk">`, "汉语")), "汉语"},
		{"latin-1-no-meta", encode(charmap.ISO8859_1, page("", "café")), "café"},
		{"big5", encode(traditionalchinese.Big5, page(`<meta charset="big5">`, "漢語")), "漢語"},
		{"shift-jis", encode(japanese.ShiftJIS, page(`<meta charset="shift_jis">`, "日本語")), "日本語"},
		{"latin-1", encode(charmap.ISO8859_1, page(`<meta charset="iso-8859-1">`, "café")), "café"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, root, err := ParseHTMLRoot(bytes.NewReader(c.data), Options{})
			if err != nil {
				t.Fatal(err)
			}
			if root == nil || root.Type != html.DocumentNode {
				t.Fatalf("root = %v", root)
			}
			if got := d.Text(); got != c.want {
				t.Fatalf("text = %q, want %q", got, c.want)
			}
		})
	}
}

func TestBlockTextTable(t *testing.T) {
	d := mustParse(t, `<p>Hello <b>世界</b></p><table><tr><td>a</td><td>b</td></tr></table>`, Options{})
	cases := []struct {
		block int
		want  string
	}{
		{0, "Hello 世界"},
		{1, "a\tb"},
	}
	for _, c := range cases {
		if got := d.Blocks[c.block].Text(); got != c.want {
			t.Fatalf("block %d text = %q, want %q", c.block, got, c.want)
		}
	}
}

func TestOffsetOfElementBoundary(t *testing.T) {
	cases := []struct {
		name string
		html string
		idx  []int
		want []int
	}{
		{"text-span-text", `<div>a<span>b</span>c</div>`, []int{0, 1, 2, 3}, []int{0, 1, 2, 3}},
		{"two-spans", `<div><span>a</span><span>b</span></div>`, []int{0, 1, 2}, []int{0, 1, 2}},
		{"spaces", `<div>a b<span>c</span></div>`, []int{0, 1, 2}, []int{0, 3, 4}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := mustParse(t, c.html, Options{})
			div := findDescendant(rootOf(d), "div")
			if div == nil {
				t.Fatal("no div")
			}
			for i, childIdx := range c.idx {
				got, ok := d.OffsetOf(div, childIdx)
				if !ok || got != c.want[i] {
					t.Fatalf("OffsetOf(div,%d) = %d %v, want %d", childIdx, got, ok, c.want[i])
				}
			}
		})
	}
}

func TestReadablePositionParity(t *testing.T) {
	src := `<html><body><nav><p>导航文字</p><img class="share" src="nav.png"></nav><article><h1>标题</h1><p>正文内容</p><p><img class="share" src="ad.png"></p><p>第二段</p></article><footer><p>页脚文字</p></footer></body></html>`
	plain := mustParse(t, src, Options{})
	read := mustParse(t, src, Options{Readable: true})
	plainRoot := rootOf(plain)
	readRoot := rootOf(read)
	if plain.Text() != read.Text() {
		t.Fatalf("text differs:\nplain=%q\nread=%q", plain.Text(), read.Text())
	}
	plainHits := plain.Find("正文内容", true, false)
	readHits := read.Find("正文内容", true, false)
	if len(plainHits) != 1 || len(readHits) != 1 || plainHits[0] != readHits[0] {
		t.Fatalf("hits plain=%v read=%v", plainHits, readHits)
	}
	r := plainHits[0]
	plainJSON, err := plain.SelectorFromRange(plainRoot, r)
	if err != nil {
		t.Fatal(err)
	}
	readJSON, err := read.SelectorFromRange(readRoot, r)
	if err != nil {
		t.Fatal(err)
	}
	if string(plainJSON) != string(readJSON) {
		t.Fatalf("selector JSON differs:\n%s\n%s", plainJSON, readJSON)
	}
	plainRange, err := plain.RangeFromSelector(plainRoot, plainJSON)
	if err != nil || plainRange != r {
		t.Fatalf("plain range = %v %v", plainRange, err)
	}
	readRange, err := read.RangeFromSelector(readRoot, readJSON)
	if err != nil || readRange != r {
		t.Fatalf("read range = %v %v", readRange, err)
	}
	navHits := plain.Find("导航文字", true, false)
	if len(navHits) != 1 {
		t.Fatalf("nav hits = %v", navHits)
	}
	navJSON, err := plain.SelectorFromRange(plainRoot, navHits[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.RangeFromSelector(plainRoot, navJSON); err != nil {
		t.Fatalf("plain nav range: %v", err)
	}
	if _, err := read.RangeFromSelector(readRoot, navJSON); !errors.Is(err, ErrOutsideContent) {
		t.Fatalf("readable nav error = %v", err)
	}
	if a, b := SnapshotSortIndex(plainRoot, plain, r.Start), SnapshotSortIndex(readRoot, read, r.Start); a != b {
		t.Fatalf("sort index differs: %q %q", a, b)
	}
	second := plain.Find("第二段", true, false)
	if len(second) != 1 {
		t.Fatalf("second hits = %v", second)
	}
	span := Range{Start: r.Start, End: second[0].End}
	pj, err := plain.SelectorFromRange(plainRoot, span)
	if err != nil {
		t.Fatal(err)
	}
	rj, err := read.SelectorFromRange(readRoot, span)
	if err != nil {
		t.Fatal(err)
	}
	if string(pj) != string(rj) {
		t.Fatalf("cross-block JSON differs:\n%s\n%s", pj, rj)
	}
	if got, err := read.RangeFromSelector(readRoot, rj); err != nil || got != span {
		t.Fatalf("cross-block range = %v %v", got, err)
	}
	raw := rawTextOf(plainRoot)
	idx := strings.Index(raw, "正文内容")
	if idx < 0 {
		t.Fatalf("raw text = %q", raw)
	}
	startRaw := utf16Len(raw[:idx])
	endRaw := startRaw + utf16Len("正文内容")
	bare := []byte(`{"type":"TextPositionSelector","start":` + itoa(startRaw) + `,"end":` + itoa(endRaw) + `}`)
	if got, err := read.RangeFromSelector(readRoot, bare); err != nil || got != r {
		t.Fatalf("bare range = %v %v, want %v", got, err, r)
	}
}

func rawTextOf(n *html.Node) string {
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.TextNode {
			sb.WriteString(x.Data)
			return
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return sb.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestImageAnnotationSelector(t *testing.T) {
	src := `<html><body><p>before</p><figure><img id="pic" src="cover.jpg" alt="cover"></figure><p>after</p></body></html>`
	d := mustParse(t, src, Options{})
	root := rootOf(d)
	var imgBlock *Block
	for i := range d.Blocks {
		if d.Blocks[i].Kind == KindImage {
			imgBlock = &d.Blocks[i]
		}
	}
	if imgBlock == nil {
		t.Fatalf("no image block: %+v", d.Blocks)
	}
	data, err := d.SelectorFromRange(root, Range{Start: imgBlock.Start, End: imgBlock.Start})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"type":"CssSelector"`) || !strings.Contains(string(data), "#pic") {
		t.Fatalf("json = %s", data)
	}
	got, err := d.RangeFromSelector(root, data)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Range{Start: imgBlock.Start, End: imgBlock.Start}) {
		t.Fatalf("range = %v, want %d", got, imgBlock.Start)
	}
	img := findDescendant(root, "img")
	if QuerySelector(root, "#pic") != img {
		t.Fatal("selector did not resolve to the image")
	}
}

func TestImages(t *testing.T) {
	src := `<html><body>
<p>text <img src="a.png" alt="in"></p>
<img src="tiny.png" width="1" height="1">
<img data-src="c.png">
<img data-lazy-src="d.png">
<img data-original="e.png">
<img srcset="f1.png 1x, f2.png 3x">
<picture><source srcset="g1.png 1x, g2.png 2x"><img></picture>
<picture><source srcset="h.png"><img src="fallback.png"></picture>
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="i.png" width="10" height="20"/></svg>
</body></html>`
	d := mustParse(t, src, Options{})
	imgs := d.Images()
	want := []string{"a.png", "c.png", "d.png", "e.png", "f2.png", "g2.png", "h.png", "i.png"}
	if len(imgs) != len(want) {
		t.Fatalf("images = %d, want %d", len(imgs), len(want))
	}
	for i, src := range want {
		if imgs[i].Src != src {
			t.Fatalf("image %d src = %q, want %q", i, imgs[i].Src, src)
		}
		if imgs[i].Node == nil {
			t.Fatalf("image %d has no node", i)
		}
	}
	if !imgs[0].Inline {
		t.Fatal("inline image marked block")
	}
	if imgs[1].Inline {
		t.Fatal("standalone image marked inline")
	}
	if imgs[0].Alt != "in" {
		t.Fatalf("alt = %q", imgs[0].Alt)
	}
	if imgs[7].Width != 10 || imgs[7].Height != 20 {
		t.Fatalf("svg size = %v x %v", imgs[7].Width, imgs[7].Height)
	}
	for _, img := range imgs {
		if img.Src == "tiny.png" {
			t.Fatal("tracking image kept")
		}
	}
}

func TestTableExtras(t *testing.T) {
	src := `<table><caption>Cap</caption>
<thead><tr><th>H1</th><th colspan="2">H2</th></tr></thead>
<tbody>
<tr><td>a</td><td style="text-align:right">b</td><td>c</td></tr>
<tr><td colspan="2">d</td></tr>
</tbody></table>
<table role="presentation"><tr><td>one</td></tr><tr><td>two</td></tr></table>
<table><tr><td>only</td></tr></table>`
	d := mustParse(t, src, Options{})
	var rows []*Block
	var others []string
	for i := range d.Blocks {
		b := &d.Blocks[i]
		if b.Kind == KindTableRow {
			rows = append(rows, b)
			continue
		}
		others = append(others, b.Text())
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d: %+v", len(rows), d.Blocks)
	}
	if got := others; len(got) != 4 || got[0] != "Cap" || got[1] != "one" || got[2] != "two" || got[3] != "only" {
		t.Fatalf("other blocks = %v", others)
	}
	for i, row := range rows {
		if len(row.Cells) != 3 || len(row.CellAlign) != 3 {
			t.Fatalf("row %d cells=%d align=%d", i, len(row.Cells), len(row.CellAlign))
		}
	}
	if !rows[0].Header || rows[1].Header || rows[2].Header {
		t.Fatalf("header flags = %v %v %v", rows[0].Header, rows[1].Header, rows[2].Header)
	}
	if rows[1].CellAlign[1] != "right" {
		t.Fatalf("cell align = %q", rows[1].CellAlign[1])
	}
	if got := rows[0].Text(); got != "H1\tH2\t" {
		t.Fatalf("row0 text = %q", got)
	}
	if got := rows[1].Text(); got != "a\tb\tc" {
		t.Fatalf("row1 text = %q", got)
	}
	if got := rows[2].Text(); got != "d\t\t" {
		t.Fatalf("row2 text = %q", got)
	}
	if len(rows[0].Cells[2]) != 0 {
		t.Fatalf("row0 colspan placeholder not empty")
	}
	if len(rows[2].Cells[1]) != 0 || len(rows[2].Cells[2]) != 0 {
		t.Fatalf("row2 padding not empty")
	}
}

func TestFootnotes(t *testing.T) {
	src := `<html><body>
<p>text <a epub:type="noteref" href="#fn1"><sup>1</sup></a></p>
<p>plain <sup><a href="#fn2">2</a></sup></p>
<p>role <span role="doc-noteref">3</span></p>
<p>nolink <a href="#fn1">4</a></p>
<p id="fn1">note one</p>
<p id="fn2">note two</p>
</body></html>`
	d := mustParse(t, src, Options{})
	flags := map[string]bool{}
	for _, blk := range d.Blocks {
		for _, sp := range blk.Spans {
			if strings.TrimSpace(sp.Text) != "" {
				flags[strings.TrimSpace(sp.Text)] = sp.Footnote
			}
		}
	}
	for _, key := range []string{"1", "2", "3"} {
		if !flags[key] {
			t.Fatalf("%q not marked as footnote: %v", key, flags)
		}
	}
	if flags["4"] {
		t.Fatal("plain anchor marked as footnote")
	}
	if flags["text"] {
		t.Fatal("body text marked as footnote")
	}
	if got, ok := d.FootnoteText("#fn1"); !ok || got != "note one" {
		t.Fatalf("fn1 = %q %v", got, ok)
	}
	if got, ok := d.FootnoteText("fn2"); !ok || got != "note two" {
		t.Fatalf("fn2 = %q %v", got, ok)
	}
	if _, ok := d.FootnoteText("#missing"); ok {
		t.Fatal("missing footnote found")
	}
}

func TestCSSMediaDisplayAttrsBreak(t *testing.T) {
	t.Run("media", func(t *testing.T) {
		src := `<html><head><style>
@media screen { p { color: green } }
@media print { p { color: red } }
@media all { p { font-style: italic } }
@media screen and (min-width: 1px) { p { text-decoration: underline } }
@media only print { p { font-weight: bold } }
</style></head><body><p>x</p></body></html>`
		d := mustParse(t, src, Options{})
		sp := d.Blocks[0].Spans[0]
		if sp.Color != "green" || !sp.Italic || !sp.Underline || sp.Bold {
			t.Fatalf("span = %+v", sp)
		}
	})
	t.Run("display", func(t *testing.T) {
		d := mustParse(t, `<span style="display:block">A</span><span>B</span><div style="display:inline">C<p>D</p></div>`, Options{})
		var got []string
		for _, b := range d.Blocks {
			got = append(got, b.Text())
		}
		want := []string{"A", "BC", "D"}
		if len(got) != len(want) {
			t.Fatalf("blocks = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("blocks = %v, want %v", got, want)
			}
		}
	})
	t.Run("selectors", func(t *testing.T) {
		src := `<html><head><style>
p:first-child { color: red }
[data-x] { font-weight: bold }
[data-y="v"] { font-style: italic }
[data-z~=tag] { text-decoration: underline }
[epub|type~=noteref] { color: blue }
</style></head><body>
<p data-x>a</p><p data-y="v">b</p><p data-z="t tag u">c</p><p epub:type="noteref">d</p>
</body></html>`
		d := mustParse(t, src, Options{})
		if d.Blocks[0].Spans[0].Color != "red" {
			t.Fatalf("first-child color = %q", d.Blocks[0].Spans[0].Color)
		}
		if !d.Blocks[0].Spans[0].Bold {
			t.Fatal("[data-x] not applied")
		}
		if !d.Blocks[1].Spans[0].Italic {
			t.Fatal("[data-y=v] not applied")
		}
		if !d.Blocks[2].Spans[0].Underline {
			t.Fatal("[data-z~=tag] not applied")
		}
		if d.Blocks[3].Spans[0].Color != "blue" {
			t.Fatalf("[epub|type~=noteref] color = %q", d.Blocks[3].Spans[0].Color)
		}
	})
	t.Run("break", func(t *testing.T) {
		d := mustParse(t, `<p style="page-break-before: always">a</p><p style="break-before: page">b</p><p>c</p><div class="chapter"><p>d</p><p>e</p></div>`, Options{
			LoadResource: nil,
		})
		want := []bool{true, true, false, false, false}
		if len(d.Blocks) != len(want) {
			t.Fatalf("blocks = %d: %+v", len(d.Blocks), d.Blocks)
		}
		for i, w := range want {
			if d.Blocks[i].BreakBefore != w {
				t.Fatalf("block %d break = %v, want %v", i, d.Blocks[i].BreakBefore, w)
			}
		}
		d = mustParse(t, `<html><head><style>.chapter { break-before: page }</style></head><body><div class="chapter"><p>d</p><p>e</p></div></body></html>`, Options{})
		if !d.Blocks[0].BreakBefore || d.Blocks[1].BreakBefore {
			t.Fatalf("container break = %v %v", d.Blocks[0].BreakBefore, d.Blocks[1].BreakBefore)
		}
	})
}

func TestRTL(t *testing.T) {
	cases := []struct {
		name  string
		html  string
		doc   bool
		rtl   []bool
		texts []string
	}{
		{"html-dir", `<html dir="rtl"><body><p>a</p><div dir="ltr"><p>b</p></div></body></html>`, true, []bool{true, false}, []string{"a", "b"}},
		{"body-dir", `<html><body dir="rtl"><p>a</p></body></html>`, true, []bool{true}, []string{"a"}},
		{"lazy", `<html><body dir="rtl"><div dir="ltr"><p>a</p></div><div>text</div></body></html>`, true, []bool{false, true}, []string{"a", "text"}},
		{"none", `<html><body><p>a</p></body></html>`, false, []bool{false}, []string{"a"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := mustParse(t, c.html, Options{})
			if d.RTL != c.doc {
				t.Fatalf("doc RTL = %v, want %v", d.RTL, c.doc)
			}
			if len(d.Blocks) != len(c.rtl) {
				t.Fatalf("blocks = %d: %+v", len(d.Blocks), d.Blocks)
			}
			for i := range c.rtl {
				if d.Blocks[i].Text() != c.texts[i] || d.Blocks[i].RTL != c.rtl[i] {
					t.Fatalf("block %d = %q rtl=%v, want %q %v", i, d.Blocks[i].Text(), d.Blocks[i].RTL, c.texts[i], c.rtl[i])
				}
			}
		})
	}
}

func TestListItemInheritsAlign(t *testing.T) {
	d := mustParse(t, `<html><body style="text-align:justify"><ul><li>uno</li></ul></body></html>`, Options{})
	if len(d.Blocks) != 1 || d.Blocks[0].Kind != KindListItem || d.Blocks[0].Align != "justify" {
		t.Fatalf("blocks = %+v", d.Blocks)
	}
}

func TestSpanBackgroundColor(t *testing.T) {
	d := mustParse(t, `<p style="background-color:#ffee88">hola <span style="background-color:#112233">mundo</span></p>`, Options{})
	if len(d.Blocks) != 1 || len(d.Blocks[0].Spans) < 2 {
		t.Fatalf("blocks = %+v", d.Blocks)
	}
	if got := d.Blocks[0].Spans[0].Background; got != "#ffee88" {
		t.Fatalf("first background = %q", got)
	}
	if got := d.Blocks[0].Spans[len(d.Blocks[0].Spans)-1].Background; got != "#112233" {
		t.Fatalf("last background = %q", got)
	}
}

func TestTableRowspanCells(t *testing.T) {
	d := mustParse(t, `<table><tr><th rowspan="2">A</th><th>B</th></tr><tr><td>C</td></tr></table>`, Options{})
	var rows []Block
	for _, b := range d.Blocks {
		if b.Kind == KindTableRow {
			rows = append(rows, b)
		}
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	if len(rows[0].CellRowspan) != 2 || rows[0].CellRowspan[0] != 2 {
		t.Fatalf("first row spans = %v", rows[0].CellRowspan)
	}
	if len(rows[1].Cells) != 2 || rows[1].CellRowspan[0] != 0 {
		t.Fatalf("second row = %v %v", rows[1].Cells, rows[1].CellRowspan)
	}
	if got := textOfSpans(rows[1].Cells[1]); got != "C" {
		t.Fatalf("second row cell = %q", got)
	}
}

func TestTableVmergeCells(t *testing.T) {
	d := mustParse(t, `<table><tr><th>A</th><th>B</th></tr><tr><td class="vmerge"></td><td>C</td></tr></table>`, Options{})
	var rows []Block
	for _, b := range d.Blocks {
		if b.Kind == KindTableRow {
			rows = append(rows, b)
		}
	}
	if len(rows) != 2 || rows[1].CellRowspan[0] != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	if got := textOfSpans(rows[1].Cells[0]); got != "" {
		t.Fatalf("merged cell = %q", got)
	}
	if got := textOfSpans(rows[1].Cells[1]); got != "C" {
		t.Fatalf("next cell = %q", got)
	}
}
