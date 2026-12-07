package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/flowdoc"
)

func TestFlowToolModeSkipsBarAndCommitsOnce(t *testing.T) {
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
	if n, _ := store.annots.Annotations(context.Background(), "ATTFLOW1"); len(n) != 0 {
		t.Fatalf("draft wrote to the store during the drag: %d", len(n))
	}
	if len(r.annots) != 1 || !r.annots[0].draft {
		t.Fatalf("no draft preview: %+v", r.annots)
	}
	if tt.HasText("加笔记") {
		t.Fatal("selection bar showed with a tool active")
	}
	if from, to, ok := r.selectionDocRange(1, r.blocks()[1]); ok && to > from {
		t.Fatal("selection painted while a tool is active")
	}
	tt.Release(ui.Point{X: row.X + row.W*0.6, Y: row.Y + row.H*0.5})
	tt.MoveTo(ui.Point{X: row.X + row.W*0.6 + 1, Y: row.Y + row.H*0.5 + 1})
	flowSettle(tt, 4)
	list, _ := store.annots.Annotations(context.Background(), "ATTFLOW1")
	if len(list) != 1 || list[0].Data.AnnotationType != "underline" {
		t.Fatalf("annotations = %+v", list)
	}
	if len(r.annots) != 1 || r.annots[0].draft {
		t.Fatalf("draft not committed: %+v", r.annots)
	}
	if r.hasSelection() {
		t.Fatal("selection still painted after commit")
	}
	if len(r.hist.undo) != 1 {
		t.Fatalf("undo steps = %d, want 1", len(r.hist.undo))
	}
	r.undoAnnot()
	if len(r.annots) != 0 {
		t.Fatalf("undo did not remove the annotation: %+v", r.annots)
	}
}

func tableEPUB(t *testing.T) []byte {
	t.Helper()
	return buildFlowEPUB(t, []flowTestChapter{{title: "Tabla", body: `
<table><caption>Tabla 1</caption>
<thead><tr><th>Nombre</th><th>Precio</th></tr></thead>
<tbody><tr><td>Cuaderno azul</td><td style="text-align:right">1,20</td></tr>
<tr><td>Lápiz</td><td style="text-align:right">0,80</td></tr></tbody></table>
<p>Párrafo siguiente a la tabla.</p>`}})
}

func TestFlowTableSelectionAndMarks(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, tableEPUB(t), "application/epub+zip", store, nil)
	tt := newV1Tester(t, r.view, 1000, 800)
	flowSettle(tt, 10)
	var rowRect ui.Rect
	found := false
	for i, b := range r.blocks() {
		if b.Kind == flowdoc.KindTableRow && strings.Contains(blockText(b), "Cuaderno") {
			rowRect = r.rowRects[i+1]
			found = true
		}
	}
	if !found {
		t.Fatalf("table row missing: %+v", r.rowRects)
	}
	cellW := r.columnWidth() / 2
	tt.Press(ui.Point{X: rowRect.X + 4, Y: rowRect.Y + 8}, 0)
	tt.MoveTo(ui.Point{X: rowRect.X + cellW - 8, Y: rowRect.Y + 12})
	tt.Release(ui.Point{X: rowRect.X + cellW - 8, Y: rowRect.Y + 12})
	tt.MoveTo(ui.Point{X: rowRect.X + cellW - 7, Y: rowRect.Y + 13})
	flowSettle(tt, 4)
	parts := r.selectionParts()
	if len(parts) != 1 || parts[0].Cell == 0 {
		t.Fatalf("table cell selection = %+v", parts)
	}
	if !strings.Contains(r.selectionPlainText(), "Cuaderno") {
		t.Fatalf("selected text = %q", r.selectionPlainText())
	}
	if err := tt.Click("标记颜色 #ffd400"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if len(r.annots) != 1 || !r.annots[0].ok {
		t.Fatalf("table annotation = %+v", r.annots)
	}
	block := r.annots[0].block
	if len(r.marks[block]) == 0 {
		t.Fatalf("no mark on table block %d", block)
	}
	r.query = "Cuaderno"
	r.runSearch()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !r.searchDone() {
		time.Sleep(5 * time.Millisecond)
	}
	if n, _ := r.hitCount(); n != 1 {
		t.Fatalf("table search hits = %d", n)
	}
}

func TestFlowTableHeaderAlignAndSpacing(t *testing.T) {
	r := flowReaderOpts(t, tableEPUB(t), "application/epub+zip", nil, nil)
	tt := newV1Tester(t, r.view, 1000, 800)
	flowSettle(tt, 8)
	var header, body, last int = -1, -1, -1
	for i, b := range r.blocks() {
		if b.Kind == flowdoc.KindTableRow {
			if b.Header && header < 0 {
				header = i
			}
			if !b.Header && body < 0 {
				body = i
			}
			last = i
		}
	}
	if header < 0 || body < 0 {
		t.Fatalf("table rows = %v %v", header, body)
	}
	aligns := r.tableAligns(header, 2)
	if aligns[1] != s.End {
		t.Fatalf("price column align = %v", aligns[1])
	}
	if aligns[0] != s.Start {
		t.Fatalf("name column align = %v", aligns[0])
	}
	_, _, bottom, _ := r.blockPaddingAt(last, r.blocks()[last])
	if bottom < r.fontSize*0.5 {
		t.Fatalf("table bottom spacing = %v", bottom)
	}
	_, _, midBottom, _ := r.blockPaddingAt(header, r.blocks()[header])
	if midBottom != 0 {
		t.Fatalf("mid-table spacing = %v", midBottom)
	}
}

func TestFlowImageAsyncAndCache(t *testing.T) {
	png := tinyPNG(t)
	png2 := tinyPNGAlt(t)
	src := `<html><body><img src="data:image/png;base64,` + png + `" width="120" height="60"><img src="data:image/png;base64,` + png2 + `" width="90" height="45"></body></html>`
	store := newFlowTestStore()
	r := flowReaderOpts(t, []byte(src), "text/html", store, func(o *flowOptions) {
		o.Pref = func(key, def string) string {
			if key == "reader.imageCacheMB" {
				return "0"
			}
			return store.pref(key, def)
		}
	})
	var blockImgs []*flowdoc.Image
	for _, b := range r.blocks() {
		if b.Image != nil {
			blockImgs = append(blockImgs, b.Image)
		}
		for _, sp := range b.Spans {
			if sp.Image != nil {
				blockImgs = append(blockImgs, sp.Image)
			}
		}
	}
	if len(blockImgs) < 1 {
		t.Fatalf("no image block: %+v", r.blocks())
	}
	img := r.imageFor(r.snap, blockImgs[0].Src, "")
	if img == nil || img.w != 120 || img.h != 60 {
		t.Fatalf("placeholder box = %+v", img)
	}
	tt := newV1Tester(t, r.view, 1000, 700)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && img.bmp == nil {
		tt.Frame()
		img = r.imageFor(r.snap, blockImgs[0].Src, "")
	}
	if img.bmp == nil {
		t.Fatal("image not decoded")
	}
	if img.w != 120 || img.h != 60 {
		t.Fatalf("box changed after decode: %v x %v", img.w, img.h)
	}
	if len(blockImgs) > 1 {
		second := r.imageFor(r.snap, blockImgs[1].Src, "")
		if second == nil {
			t.Fatal("second image missing")
		}
	}
}

func TestFlowCoverPage(t *testing.T) {
	png := tinyPNG(t)
	data := buildFlowEPUB(t, []flowTestChapter{{title: "Portada", body: `<img src="data:image/png;base64,` + png + `" alt="Cubierta" width="600" height="900">`}})
	store := newFlowTestStore()
	r := flowReaderOpts(t, data, "application/epub+zip", store, nil)
	var coverImg *flowdoc.Image
	for _, b := range r.blocks() {
		if b.Image != nil {
			coverImg = b.Image
		}
	}
	if !r.isCoverBlock(0, coverImg) {
		t.Fatalf("cover not detected: %+v", r.blocks())
	}
	tt := newV1Tester(t, r.view, 900, 700)
	flowSettle(tt, 8)
	rect := r.rowRects[1]
	if rect.H > r.listRect.H {
		t.Fatalf("cover taller than the viewport: %v > %v", rect.H, r.listRect.H)
	}
}

func TestFlowImageZoom(t *testing.T) {
	png := tinyPNG(t)
	src := `<html><body><img src="data:image/png;base64,` + png + `" alt="Foto" width="80" height="60"></body></html>`
	r := flowReaderOpts(t, []byte(src), "text/html", nil, nil)
	tt := newV1Tester(t, r.view, 900, 700)
	flowSettle(tt, 10)
	if err := tt.Click("图片 Foto"); err != nil {
		t.Fatalf("image not clickable: %v", err)
	}
	flowSettle(tt, 4)
	if r.zoomSrc == "" {
		t.Fatal("zoom did not open")
	}
	tt.Key(0, ui.KeyEscape)
	flowSettle(tt, 3)
	if r.zoomSrc != "" {
		t.Fatal("escape did not close the zoom")
	}
}

func TestFlowLargeInlineImageBecomesBlock(t *testing.T) {
	png := tinyPNG(t)
	src := `<html><body><p>Texto antes <img src="data:image/png;base64,` + png + `" width="500" height="400" alt="grande"> texto después.</p></body></html>`
	r := flowReaderOpts(t, []byte(src), "text/html", nil, nil)
	if !r.hasLargeInlineImage(r.snap, r.blocks()[0]) {
		t.Fatalf("large inline image not detected: %+v", r.blocks()[0].Spans)
	}
}

func TestFlowKeyboardShortcuts(t *testing.T) {
	r := flowReaderOpts(t, tallParagraphEPUB(t, 900), "application/epub+zip", nil, nil)
	tt := newV1Tester(t, r.view, 1000, 700)
	flowSettle(tt, 10)
	before := r.fontSize
	tt.Key(ui.Cmd, ui.KeyEqual)
	flowSettle(tt, 2)
	if r.fontSize != before+1 {
		t.Fatalf("font after Cmd+= = %v", r.fontSize)
	}
	tt.Key(ui.Cmd, ui.KeyMinus)
	flowSettle(tt, 2)
	if r.fontSize != before {
		t.Fatalf("font after Cmd+- = %v", r.fontSize)
	}
	tt.Key(ui.Cmd, ui.Key0)
	flowSettle(tt, 2)
	if r.fontSize != flowFontDef {
		t.Fatalf("font after Cmd+0 = %v", r.fontSize)
	}
	row := r.rowRects[2]
	tt.Press(ui.Point{X: row.X + row.W*0.05, Y: row.Y + 40}, 0)
	tt.MoveTo(ui.Point{X: row.X + row.W*0.5, Y: row.Y + 80})
	tt.Release(ui.Point{X: row.X + row.W*0.5, Y: row.Y + 80})
	tt.MoveTo(ui.Point{X: row.X + row.W*0.5 + 1, Y: row.Y + 81})
	flowSettle(tt, 3)
	if !r.hasSelection() {
		t.Fatal("no selection")
	}
	tt.Key(0, ui.KeyEscape)
	flowSettle(tt, 3)
	if r.hasSelection() {
		t.Fatal("escape did not clear the selection")
	}
	tt.Key(0, ui.KeyEnd)
	flowSettle(tt, 4)
	if r.scrollState().Y() <= 0 {
		t.Fatalf("End did not scroll: %v", r.scrollState().Y())
	}
	tt.Key(0, ui.KeyHome)
	flowSettle(tt, 4)
	if r.scrollState().Y() != 0 {
		t.Fatalf("Home did not scroll to the top: %v", r.scrollState().Y())
	}
}

func TestFlowViewMenuDisabledForFlow(t *testing.T) {
	a := flowTestApp(t)
	store := newFlowTestStore()
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tab := &readerTab{att: 1, key: "ATTFLOW1", title: "Prueba", flow: r}
	a.tabs().list = append(a.tabs().list, tab)
	a.tabs().cur = tab
	items := a.viewMenu()
	if len(items) == 0 {
		needsWP(t, "WP-3b", "viewMenu")
	}
	disabled := map[string]bool{}
	for _, it := range items {
		if it.Label == "放大" || it.Label == "缩小" || it.Label == "拆分视图" || it.Label == "滚动" || it.Label == "手形工具" {
			disabled[it.Label] = it.Disabled
		}
	}
	for _, label := range []string{"放大", "缩小", "拆分视图", "滚动", "手形工具"} {
		if !disabled[label] {
			t.Fatalf("%q not disabled for a flow tab", label)
		}
	}
}

func TestFlowTabTitleAndSession(t *testing.T) {
	a := flowTestApp(t)
	book := putBook(t, a, "Libro EPUB", "Ensayo", "2010")
	dir := t.TempDir()
	path := dir + "/libro.epub"
	if err := os.WriteFile(path, buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<p>Texto uno.</p>"}}), 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  book.Key,
		Title:       "libro.epub",
		LinkMode:    "linked_file",
		ContentType: "application/epub+zip",
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := flowSavedItemID(t, a, saved[0].Key)
	a.openAttachment(id, "application/epub+zip")
	tab := a.tabs().cur
	if tab == nil {
		needsWP(t, "WP-3a", "openAttachment")
	}
	if tab.flow == nil {
		t.Fatalf("flow tab missing: %q", a.status)
	}
	if tab.title != "Prueba" {
		t.Fatalf("tab title = %q", tab.title)
	}
	a.saveTabSession()
	a.closeAllTabs()
	a.tabs().closed = nil
	a.restoreTabSession()
	if len(a.tabs().list) != 1 || a.tabs().list[0].key != tab.key {
		t.Fatalf("session tabs = %+v", a.tabs().list)
	}
	restored := a.tabs().list[0]
	a.selectTab(restored)
	if restored.flow == nil {
		t.Fatalf("restored flow tab did not load: %q", a.status)
	}
	if restored.title != "Prueba" {
		t.Fatalf("restored title = %q", restored.title)
	}
}

func TestFlowFriendlyErrors(t *testing.T) {
	dir := t.TempDir()
	missing := flowReaderOptsWithPath(t, dir+"/nope.epub", "application/epub+zip")
	if missing.failure == nil || missing.failure.Title != "打不开这个文件" {
		t.Fatalf("missing failure = %+v", missing.failure)
	}
	tt := newV1Tester(t, missing.view, 900, 600)
	flowSettle(tt, 4)
	for _, want := range []string{"打不开这个文件", "用系统默认应用打开", revealLabel()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	broken := flowReaderOpts(t, []byte("no soy un zip"), "application/epub+zip", nil, nil)
	if broken.failure == nil || !strings.Contains(broken.failure.Title, "EPUB") {
		t.Fatalf("broken epub failure = %+v", broken.failure)
	}
	empty := flowReaderOpts(t, []byte("   \n"), "text/html", nil, nil)
	if empty.failure == nil || empty.failure.Title != "这个网页是空的" {
		t.Fatalf("empty html failure = %+v", empty.failure)
	}
	all := flowReaderOpts(t, []byte(`<html><body><nav><p>solo navegación</p></nav></body></html>`), "text/html", nil, nil)
	if !all.fallbackAll {
		t.Fatalf("readable-empty snapshot did not fall back: %+v", all.failure)
	}
	ttAll := newV1Tester(t, all.view, 900, 600)
	flowSettle(ttAll, 4)
	if !ttAll.HasText("没找到正文，显示的是全部内容") {
		t.Fatalf("fallback banner missing: %v", ttAll.Texts())
	}
}

func flowReaderOptsWithPath(t *testing.T, path, ct string) *flowReader {
	t.Helper()
	store := newFlowTestStore()
	r, err := newFlowReader(flowOptions{
		Key:         "ATTFLOW1",
		Title:       "missing",
		ContentType: ct,
		Store:       store.annots,
		ViewState:   store.annots,
		Pref:        store.pref,
		PrefSet:     store.setPref,
		Open: func() (io.ReadSeekCloser, error) {
			return os.Open(path)
		},
		External: func() {},
		Reveal:   func() {},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.close)
	return r
}

func bigPNG(t *testing.T, seed uint8) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 700, 500))
	for x := 0; x < 700; x++ {
		for y := 0; y < 500; y++ {
			img.Set(x, y, color.RGBA{R: seed, G: uint8(x % 255), B: uint8(y % 255), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestFlowImageCacheEvicts(t *testing.T) {
	store := newFlowTestStore()
	srcs := []string{bigPNG(t, 10), bigPNG(t, 60), bigPNG(t, 120)}
	html := `<html><body><p>inicio</p>`
	for _, src := range srcs {
		html += `<img src="data:image/png;base64,` + src + `" width="700" height="500" alt="big">`
	}
	html += `</body></html>`
	r := flowReaderOpts(t, []byte(html), "text/html", store, func(o *flowOptions) {
		o.Pref = func(key, def string) string {
			if key == "reader.imageCacheMB" {
				return "2"
			}
			return store.pref(key, def)
		}
	})
	tt := newV1Tester(t, r.view, 1200, 800)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		r.imgsMu.Lock()
		ready := 0
		for _, img := range r.imgs {
			if img.bmp != nil {
				ready++
			}
		}
		b := r.imageBytes
		r.imgsMu.Unlock()
		if ready >= 3 || b > 2<<20 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.imgsMu.Lock()
	defer r.imgsMu.Unlock()
	if r.imageBytes > 2<<20 {
		t.Fatalf("image cache = %d bytes, over the 2MB limit", r.imageBytes)
	}
}

func TestFlowUndoCloseKeepsPosition(t *testing.T) {
	a := flowTestApp(t)
	book := putBook(t, a, "Libro", "Ensayo", "2010")
	dir := t.TempDir()
	path := dir + "/libro.epub"
	if err := os.WriteFile(path, buildFlowEPUB(t, []flowTestChapter{{title: "Uno", body: "<h1>Uno</h1><p>" + strings.Repeat("palabra ", 400) + "</p>"}}), 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  book.Key,
		Title:       "libro.epub",
		LinkMode:    "linked_file",
		ContentType: "application/epub+zip",
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	id := flowSavedItemID(t, a, saved[0].Key)
	a.openAttachment(id, "application/epub+zip")
	tab := a.tabs().cur
	if tab == nil {
		needsWP(t, "WP-3a", "openAttachment")
	}
	if tab.flow == nil {
		t.Fatalf("flow tab missing: %q", a.status)
	}
	tt := newV1Tester(t, a.rootView, 1200, 800)
	flowSettle(tt, 8)
	tab.flow.scrollState().ScrollTo(0, 700)
	flowSettle(tt, 4)
	tab.flow.saveState()
	pos := tab.flow.currentPos()
	a.closeActiveTab()
	a.undoCloseTab()
	restored := a.tabs().cur
	if restored == nil || restored.flow == nil {
		t.Fatalf("reopened tab missing: %q", a.status)
	}
	tt2 := newV1Tester(t, a.rootView, 1200, 800)
	flowSettle(tt2, 10)
	got := restored.flow.currentPos()
	if got.Block != pos.Block || got.Offset != pos.Offset {
		t.Fatalf("reopened at %+v, want %+v", got, pos)
	}
}
