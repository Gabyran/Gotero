//go:build mygo_v0_pending

package app

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"gotero/internal/reader"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/encoding/simplifiedchinese"
	"gotero/internal/epub"
	"gotero/internal/flowdoc"
)

func TestFlowSnapshotGBK(t *testing.T) {
	src := `<html><head><meta charset="gbk"><title>中文网页</title></head><body><article><h1>中文标题</h1><p>中文编码的网页内容。</p></article></body></html>`
	enc, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	r := flowReaderOpts(t, enc, "text/html", nil, nil)
	if !strings.Contains(r.snap.doc.Text(), "中文编码的网页内容") {
		t.Fatalf("text = %q", r.snap.doc.Text())
	}
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 6)
	if !tt.HasText("中文编码的网页内容。") {
		t.Fatalf("gbk text not rendered: %v", tt.Texts())
	}
}

func navSnapshotHTML() []byte {
	return []byte(`<html><body>
<nav><p>Solo navegación</p></nav>
<article><p>Contenido de verdad con palabras únicas.</p><p>Otra frase distinta.</p></article>
</body></html>`)
}

func TestFlowSnapshotOutsideContent(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, navSnapshotHTML(), "text/html", store, nil)
	r.annots = []flowAnnot{{
		Key: "ANNOTNAV1", Type: "highlight", Color: "#ffd400", Text: "Solo navegación",
		Raw: `{"type":"CssSelector","value":"nav > p"}`, chapter: -1,
	}}
	r.resolveAnnot(&r.annots[0])
	if !r.annots[0].outside {
		t.Fatalf("nav annotation not outside: %+v", r.annots[0])
	}
	r.sideTab = 1
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 6)
	if !tt.HasText("在正文以外的区域") {
		t.Fatalf("missing outside label: %v", tt.Texts())
	}
	if r.marks != nil && len(r.marks) > 0 {
		for b, marks := range r.marks {
			if len(marks) > 0 {
				t.Fatalf("outside annotation drew a mark on block %d", b)
			}
		}
	}
}

func TestFlowFindSkipsHiddenRegions(t *testing.T) {
	r := flowReaderOpts(t, navSnapshotHTML(), "text/html", nil, nil)
	r.query = "navegación"
	r.runSearch()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !r.searchDone() {
		time.Sleep(5 * time.Millisecond)
	}
	if n, _ := r.hitCount(); n != 0 {
		t.Fatalf("hits in hidden region = %d", n)
	}
	r.query = "palabras"
	r.runSearch()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !r.searchDone() {
		time.Sleep(5 * time.Millisecond)
	}
	if n, _ := r.hitCount(); n != 1 {
		t.Fatalf("visible hits = %d", n)
	}
}

func TestFlowEPUBSortIndexFromBodyStart(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: `<nav><p>Navegación</p></nav><p>Texto de verdad.</p>`}})
	store := newFlowTestStore()
	r := flowReaderOpts(t, data, "application/epub+zip", store, nil)
	ch := r.chapterAt(0)
	blocks := ch.doc.Blocks
	target := -1
	for i, b := range blocks {
		if strings.Contains(blockText(b), "Texto de verdad") {
			target = i
		}
	}
	if target < 0 {
		t.Fatalf("content block missing: %v", blocks)
	}
	node, off, ok := ch.doc.NodeAt(blocks[target].Start + 3)
	if !ok {
		t.Fatal("no node")
	}
	charOff, ok := bodyCharOffset(ch.node, node, off)
	if !ok {
		t.Fatal("no body offset")
	}
	body, err := r.book.Text(ch.spine)
	if err != nil {
		t.Fatal(err)
	}
	idx := strings.Index(body, "Texto de verdad.")
	if idx < 0 {
		t.Fatalf("body text = %q", body)
	}
	want := epub.SortIndex(ch.spine, utf16LenString(body[:idx])+3)
	got := epub.SortIndex(ch.spine, charOff)
	if got != want {
		t.Fatalf("sort index = %q, want %q (body %q)", got, want, body)
	}
	if !strings.Contains(body[:idx], "Navegación") {
		t.Fatalf("body prefix lost the nav text: %q", body[:idx])
	}
}

func TestFlowProgressByTextLength(t *testing.T) {
	data := buildFlowEPUB(t, []flowTestChapter{
		{title: "Uno", body: "<p>corto</p>"},
		{title: "Dos", body: "<p>" + strings.Repeat("palabra ", 200) + "</p>"},
	})
	r := flowReaderOpts(t, data, "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		flowSettle(tt, 2)
		if _, _, ok := r.chapterLength(0); ok {
			break
		}
	}
	first, total, ok := r.chapterLength(0)
	if !ok || total <= 0 {
		t.Fatal("text lengths not ready")
	}
	r.setChapter(1, "")
	flowSettle(tt, 4)
	pct := int(float32(first)/float32(total)*100 + 0.5)
	want := fmt.Sprintf("第 2 / 2 章 · 全书 %d%%", pct)
	if got := r.progressText(); got != want {
		t.Fatalf("progress = %q, want %q", got, want)
	}
}

func TestFlowEncryptedShowsMetadata(t *testing.T) {
	r := flowReaderOpts(t, buildFlowEncryptedEPUB(t), "application/epub+zip", nil, nil)
	if !r.encrypted || r.book == nil {
		t.Fatal("encrypted book lost its metadata")
	}
	if r.book.Metadata().Title != "Prueba" {
		t.Fatalf("title = %q", r.book.Metadata().Title)
	}
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 5)
	for _, want := range []string{"Prueba", "这本书有版权保护，打不开"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
}

func TestFlowTableHeaderAndAlign(t *testing.T) {
	body := `<table><thead><tr><th>Nombre</th><th style="text-align:right">Precio</th></tr></thead>
<tbody><tr><td>Uno</td><td style="text-align:right">1,00</td></tr><tr><td>Dos</td><td style="text-align:right">2,00</td></tr></tbody></table>
<p>Después de la tabla.</p>`
	r := flowReaderOpts(t, buildFlowEPUB(t, []flowTestChapter{{title: "Tabla", body: body}}), "application/epub+zip", nil, nil)
	var rows []flowdoc.Block
	for _, b := range r.blocks() {
		if b.Kind == flowdoc.KindTableRow {
			rows = append(rows, b)
		}
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	if !rows[0].Header || rows[1].Header {
		t.Fatalf("header flags = %v %v", rows[0].Header, rows[1].Header)
	}
	if rows[1].CellAlign[1] != "right" {
		t.Fatalf("cell align = %q", rows[1].CellAlign[1])
	}
	tt := ui.NewTester(r.view, 1000, 800)
	flowSettle(tt, 8)
	for _, label := range []string{"Nombre", "Precio", "Uno", "1,00", "Dos"} {
		if !tt.HasText(label) {
			t.Fatalf("table missing %q: %v", label, tt.Texts())
		}
	}
}

func TestFlowFootnoteHover(t *testing.T) {
	body := `<p>Texto con nota.<a epub:type="noteref" href="#fn1"><sup>1</sup></a></p><p id="fn1">Nota al pie uno con su explicación.</p>`
	r := flowReaderOpts(t, buildFlowEPUB(t, []flowTestChapter{{title: "Notas", body: body}}), "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 8)
	rect, ok := tt.Find("脚注 #fn1")
	if !ok {
		t.Fatalf("footnote link missing: %v", tt.Texts())
	}
	tt.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
	flowSettle(tt, 2)
	tt.Advance(400 * time.Millisecond)
	flowSettle(tt, 4)
	if !r.footOpen {
		t.Fatalf("footnote popover not open")
	}
	if !strings.Contains(r.footText, "Nota al pie uno") {
		t.Fatalf("footnote text = %q", r.footText)
	}
}

func TestFlowRTLAlignment(t *testing.T) {
	src := `<html><body><p dir="rtl">نص عربي للاختبار</p><p>texto normal</p></html>`
	r := flowReaderOpts(t, []byte(src), "text/html", nil, nil)
	blocks := r.blocks()
	if len(blocks) < 2 {
		t.Fatalf("blocks = %d", len(blocks))
	}
	if !blocks[0].RTL || blocks[1].RTL {
		t.Fatalf("rtl flags = %v %v", blocks[0].RTL, blocks[1].RTL)
	}
	if got := r.blockAlign(blocks[0]); got != ui.End {
		t.Fatalf("rtl align = %v", got)
	}
	if got := r.blockAlign(blocks[1]); got != ui.Start {
		t.Fatalf("ltr align = %v", got)
	}
}

func TestFlowImagesInlineAndBlock(t *testing.T) {
	png := tinyPNG(t)
	uri := "data:image/png;base64," + png
	src := `<html><body><p>Antes <img src="` + uri + `" alt="icono"> después.</p><img src="` + uri + `" alt="grande"></body></html>`
	r := flowReaderOpts(t, []byte(src), "text/html", nil, nil)
	imgs := r.snap.doc.Images()
	if len(imgs) != 2 {
		t.Fatalf("images = %d", len(imgs))
	}
	var inline, block int
	for _, img := range imgs {
		if img.Inline {
			inline++
		} else {
			block++
		}
	}
	if inline != 1 || block != 1 {
		t.Fatalf("inline=%d block=%d", inline, block)
	}
	if r.imageInfo(r.snap, imgs[0].Src) == nil {
		t.Fatal("image info missing")
	}
}

func TestFlowScrollbarAtRightAndColumnCentered(t *testing.T) {
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", nil, nil)
	r.sideOpen = false
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 8)
	if r.listRect.W < 990 {
		t.Fatalf("scroll area width = %v, want the reading area", r.listRect.W)
	}
	left := r.columnX() - r.listRect.X
	right := r.listRect.X + r.listRect.W - (r.columnX() + r.columnWidth())
	if left-right > 1 || right-left > 1 {
		t.Fatalf("column not centered: left %v right %v", left, right)
	}
}

func TestFlowSnapshotAnnotationTextKeepsBR(t *testing.T) {
	src := `<html><body><article><p>uno<br>dos</p><p>tres</p></article></body></html>`
	r := flowReaderOpts(t, []byte(src), "text/html", nil, nil)
	doc := r.snap.doc
	text := doc.Text()
	start := 0
	end := utf16LenString(text)
	parts := []flowSelPart{{Block: 0, Start: 0, End: 0, DocStart: start, DocEnd: end}}
	_ = parts
	blocks := doc.Blocks
	_ = blocks
	rng := flowdoc.Range{Start: 0, End: end}
	blocksAt := doc.BlockAt(0)
	_ = blocksAt
	p0 := flowdoc.Range{Start: doc.Blocks[0].Start, End: doc.Blocks[0].End}
	p1 := flowdoc.Range{Start: doc.Blocks[1].Start, End: doc.Blocks[1].End}
	got := r.annotatedText([]flowSelPart{
		{DocStart: p0.Start, DocEnd: p0.End},
		{DocStart: p1.Start, DocEnd: p1.End},
	})
	if got != "uno\ndos\ntres" {
		t.Fatalf("annotation text = %q", got)
	}
	_ = rng
}

func TestFlowDarkAnnotationContrast(t *testing.T) {
	store := newFlowTestStore()
	store.prefs[prefReaderDarkTheme] = "dark"
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	tt.SetDark(true)
	flowSettle(tt, 6)
	if !r.themeDark {
		t.Fatal("theme not dark")
	}
	fg := r.pageForeground()
	for _, c := range reader.DefaultAnnotColors {
		col := c.Value
		base := flowAnnotColor(col, true)
		bg := r.annotBackground(base)
		blend := blendColor(r.pageBackground(), base, float32(bg.A)/255)
		ratio := colorContrast(fg, blend)
		if ratio < 4.5 {
			t.Fatalf("color %s contrast %.2f", col, ratio)
		}
	}
}

func TestFlowPageLabelFromPageList(t *testing.T) {
	data := buildFlowEPUBPages(t)
	store := newFlowTestStore()
	r := flowReaderOpts(t, data, "application/epub+zip", store, nil)
	ch := r.chapterAt(0)
	if len(ch.doc.Blocks) < 3 {
		t.Fatalf("blocks = %d", len(ch.doc.Blocks))
	}
	first := r.pageLabelFor(ch, ch.doc.Blocks[1].Start)
	if first != "1" {
		t.Fatalf("first page label = %q", first)
	}
	later := r.pageLabelFor(ch, ch.doc.Blocks[len(ch.doc.Blocks)-1].Start)
	if later != "2" {
		t.Fatalf("later page label = %q", later)
	}
}

func tinyPNGAlt(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for x := 0; x < 64; x++ {
		for y := 0; y < 48; y++ {
			img.Set(x, y, color.RGBA{R: 30, G: 80, B: 160, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func tinyPNG(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for x := 0; x < 64; x++ {
		for y := 0; y < 48; y++ {
			img.Set(x, y, color.RGBA{R: 20, G: 120, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func buildFlowEPUBPages(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name, data string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	put("mimetype", "application/epub+zip")
	put("META-INF/container.xml", `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)
	put("OEBPS/ch1.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Uno</title></head>
<body><h1>Uno</h1><p id="p1">Primera página del capítulo.</p><p id="p2">Segunda página del capítulo.</p></body></html>`)
	put("OEBPS/nav.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>目录</title></head><body>
<nav epub:type="toc"><ol><li><a href="ch1.xhtml">Uno</a></li></ol></nav>
<nav epub:type="page-list"><ol><li><a href="ch1.xhtml#p1">1</a></li><li><a href="ch1.xhtml#p2">2</a></li></ol></nav>
</body></html>`)
	put("OEBPS/content.opf", `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="bookid">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="bookid">urn:test:pages</dc:identifier><dc:title>Páginas</dc:title><dc:language>es</dc:language></metadata>
<manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="ch1" href="ch1.xhtml" media-type="application/xhtml+xml"/></manifest>
<spine><itemref idref="ch1"/></spine></package>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFlowTableShrinks(t *testing.T) {
	wide := make([]float32, 8)
	for i := range wide {
		wide[i] = 120
	}
	if got := tableScale(8, wide, 620); got != 0.85 {
		t.Fatalf("wide table scale = %v", got)
	}
	if got := tableScale(2, []float32{40, 40}, 620); got != 1 {
		t.Fatalf("narrow table scale = %v", got)
	}
	if got := tableScale(3, []float32{300, 300, 300}, 620); got != 0.85 {
		t.Fatalf("overflowing table scale = %v", got)
	}
}

func TestFlowRTLListMarkerOnRight(t *testing.T) {
	src := `<html><body><ul dir="rtl"><li>عنصر أول</li></ul></body></html>`
	r := flowReaderOpts(t, []byte(src), "text/html", nil, nil)
	var item flowdoc.Block
	found := false
	for _, b := range r.blocks() {
		if b.Kind == flowdoc.KindListItem {
			item, found = b, true
		}
	}
	if !found {
		t.Fatalf("no list item: %v", r.blocks())
	}
	pieces, objs, docAt := r.blockPieces(r.snap, 0, item, r.pageForeground())
	if len(pieces) == 0 {
		t.Fatal("no pieces")
	}
	pieces, _ = r.applyMarker(item, pieces, docAt, objs, r.pageForeground())
	last := pieces[len(pieces)-1].text
	if !strings.Contains(last, item.Marker) {
		t.Fatalf("marker not at the end: pieces=%v marker=%q", last, item.Marker)
	}
}

func TestFlowSelectionContextMenu(t *testing.T) {
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 8)
	row := r.rowRects[2]
	tt.Press(row.X+20, row.Y+8)
	tt.Move(row.X+200, row.Y+12)
	tt.Release(row.X+200, row.Y+12)
	tt.Move(row.X+200, row.Y+12)
	flowSettle(tt, 3)
	tt.RightClickAt(row.X+200, row.Y+12)
	flowSettle(tt, 2)
	menu := tt.Menu()
	want := []string{"复制", "高亮", "下划线", "加笔记"}
	for _, w := range want {
		ok := false
		for _, item := range menu {
			if item == w {
				ok = true
			}
		}
		if !ok {
			t.Fatalf("menu missing %q: %v", w, menu)
		}
	}
	tt.CloseMenu()
}

func TestFlowSpanBackgroundRenders(t *testing.T) {
	r := flowReaderOpts(t, []byte(`<html><body><p style="background-color:#ffee88">hola mundo</p></body></html>`), "text/html", nil, nil)
	b := r.blocks()[0]
	pieces, _, _ := r.blockPieces(r.snap, 0, b, r.pageForeground())
	want := ui.RGB(255, 238, 136)
	found := false
	for _, p := range pieces {
		for _, sp := range p.spans {
			if sp.Background == want {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("no span painted with the source background: %+v", pieces)
	}
}

func TestFlowTableRowspanRenders(t *testing.T) {
	src := `<html><body><table><tr><th rowspan="2">Alto</th><th>B</th></tr><tr><td>C</td></tr></table></body></html>`
	r := flowReaderOpts(t, []byte(src), "text/html", nil, nil)
	var rows []flowdoc.Block
	for _, b := range r.blocks() {
		if b.Kind == flowdoc.KindTableRow {
			rows = append(rows, b)
		}
	}
	if len(rows) != 2 || len(rows[1].CellRowspan) < 1 || rows[1].CellRowspan[0] != 0 {
		t.Fatalf("rows = %+v", rows)
	}
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 6)
	for _, want := range []string{"Alto", "B", "C"} {
		if !tt.HasText(want) {
			t.Fatalf("table text %q missing: %v", want, tt.Texts())
		}
	}
}
