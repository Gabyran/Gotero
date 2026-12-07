package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func previewAddHtml(t *testing.T, a *App, parentKey, name, body string) int64 {
	t.Helper()
	return attachTestFileWithMime(t, a, parentKey, name, []byte(`<html><head><title>快照</title></head><body>`+body+`</body></html>`), "text/html")
}

func TestPreviewLoadsPDFPage(t *testing.T) {
	f := newPreviewLib(t, 1240, 900, 1)
	a, tt := f.a, f.tt
	p := f.pdf[0]
	if !selectItemID(a, p.item) {
		t.Fatal("item not listed")
	}
	tt.Frame()
	a.setPreviewMode(1)
	a.pv.due = time.Now().Add(-time.Second)
	a.previewTick()
	wp2bSettle(a, tt, 3)
	if a.pv.loaded != p.item {
		t.Fatalf("preview loaded %d, want %d (%s)", a.pv.loaded, p.item, a.pv.err)
	}
	if a.pv.err != "" || a.pv.img == nil || a.pv.pages == 0 {
		t.Fatalf("preview state %+v err %q", a.pv, a.pv.err)
	}
	if !tt.HasText("在标签页打开") {
		t.Fatalf("open button missing: %v", tt.Texts())
	}
	if !tt.HasText("上一页") || !tt.HasText("下一页") {
		t.Fatalf("pager missing: %v", tt.Texts())
	}
	if !strings.Contains(strings.Join(tt.Texts(), " "), "只读预览") {
		t.Fatalf("read only hint missing: %v", tt.Texts())
	}
}

func TestPreviewDebouncesSelection(t *testing.T) {
	f := newPreviewLib(t, 1240, 900, 2)
	a, tt := f.a, f.tt
	first, second := f.pdf[0], f.pdf[1]
	if !selectItemID(a, first.item) {
		t.Fatal("first item not listed")
	}
	a.setPreviewMode(1)
	tt.Frame()
	if a.pv.busy || a.pv.loaded != 0 {
		t.Fatalf("preview loaded before the delay: %+v", a.pv)
	}
	if a.pv.want != first.item {
		t.Fatalf("want %d, want %d", a.pv.want, first.item)
	}
	if !selectItemID(a, second.item) {
		t.Fatal("second item not listed")
	}
	tt.Frame()
	a.pv.due = time.Now().Add(-time.Second)
	a.previewTick()
	wp2bSettle(a, tt, 2)
	if a.pv.loaded != second.item {
		t.Fatalf("preview loaded %d, want the second item %d", a.pv.loaded, second.item)
	}
	if a.pv.att != second.att {
		t.Fatalf("preview attachment %d, want %d", a.pv.att, second.att)
	}
}

func TestPreviewShowsStartOfSnapshot(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	book := wp2bAddBook(t, a, "网页合集", "Autora", "2001")
	att := previewAddHtml(t, a, book.Key, "nota.html", `<h1>开头标题</h1><p>这是网页快照的第一段。</p><p>第二段。</p>`+strings.Repeat("<p>填充</p>", 300))
	a.wp2bRefreshLibrary(0)
	if !selectItemID(a, savedItemID(t, a, book.Key)) {
		t.Fatal("book not listed")
	}
	a.setPreviewMode(1)
	a.pv.due = time.Now().Add(-time.Second)
	a.previewTick()
	wp2bWaitBG(a)
	if a.pv.att != att {
		t.Fatalf("preview attachment %d, want %d", a.pv.att, att)
	}
	text := strings.Join(a.pv.text, "\n")
	if !strings.Contains(text, "这是网页快照的第一段。") {
		t.Fatalf("snapshot text %q", text)
	}
	if len(a.pv.text) > previewMaxBlock {
		t.Fatalf("too many blocks: %d", len(a.pv.text))
	}
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 900)
	tt.Frame()
	if !tt.HasText("这是网页快照的第一段。") {
		t.Fatalf("snapshot text missing on screen: %v", tt.Texts())
	}
}

func TestPreviewShowsMarkdownStart(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	book := wp2bAddBook(t, a, "笔记合集", "Autora", "2001")
	att := attachTestFileWithMime(t, a, book.Key, "readme.md", []byte("# 标题一\n\n这是 Markdown 的开头。\n\n- 一条\n- 两条\n"), "text/markdown")
	a.wp2bRefreshLibrary(0)
	selectItemID(a, savedItemID(t, a, book.Key))
	a.setPreviewMode(1)
	a.pv.due = time.Now().Add(-time.Second)
	a.previewTick()
	wp2bWaitBG(a)
	if a.pv.att != att {
		t.Fatalf("preview attachment %d, want %d (%s)", a.pv.att, att, a.pv.err)
	}
	if !strings.Contains(strings.Join(a.pv.text, "\n"), "这是 Markdown 的开头。") {
		t.Fatalf("markdown text %v err %q", a.pv.text, a.pv.err)
	}
}

func TestPreviewOffShowsInfoPane(t *testing.T) {
	f := newPreviewLib(t, 1240, 900, 1)
	a, tt := f.a, f.tt
	if !selectItemID(a, f.pdf[0].item) {
		t.Fatal("item not listed")
	}
	a.setPreviewMode(1)
	a.setPreviewMode(0)
	tt.Frame()
	if tt.HasText("只读预览，点上面的按钮才在标签页里打开") {
		t.Fatal("preview still visible after switching back")
	}
	if !tt.HasText("信息") {
		t.Fatalf("info tab missing: %v", tt.Texts())
	}
}

func TestPreviewTurnsPDFPage(t *testing.T) {
	f := newPreviewLib(t, 1240, 900, 1)
	a, tt := f.a, f.tt
	if !selectItemID(a, f.pdf[0].item) {
		t.Fatal("item not listed")
	}
	a.setPreviewMode(1)
	a.pv.due = time.Now().Add(-time.Second)
	a.previewTick()
	wp2bSettle(a, tt, 2)
	if a.pv.pages < 2 {
		t.Skip("fixture pdf has a single page")
	}
	if err := tt.Click("下一页"); err != nil {
		t.Fatal(err)
	}
	wp2bSettle(a, tt, 2)
	if a.pv.page != 1 {
		t.Fatalf("page %d, want 1", a.pv.page)
	}
	if a.pv.img == nil {
		t.Fatalf("page image missing: %s", a.pv.err)
	}
	if err := tt.Click("上一页"); err != nil {
		t.Fatal(err)
	}
	wp2bSettle(a, tt, 2)
	if a.pv.page != 0 {
		t.Fatalf("page %d after going back", a.pv.page)
	}
}

func TestPreviewShowsStartOfEPUB(t *testing.T) {
	a, _ := wp2bFreshApp(t)
	book := wp2bAddBook(t, a, "电子书", "Autora", "2001")
	data, err := os.ReadFile(filepath.Join("..", "reader", "testdata", "zh.epub"))
	if err != nil {
		t.Fatal(err)
	}
	att := attachTestFileWithMime(t, a, book.Key, "zh.epub", data, "application/epub+zip")
	a.wp2bRefreshLibrary(0)
	selectItemID(a, savedItemID(t, a, book.Key))
	a.setPreviewMode(1)
	a.pv.due = time.Now().Add(-time.Second)
	a.previewTick()
	wp2bWaitBG(a)
	if a.pv.att != att {
		t.Fatalf("preview attachment %d, want %d (%s)", a.pv.att, att, a.pv.err)
	}
	if len(a.pv.text) == 0 {
		t.Fatalf("epub text empty: %s", a.pv.err)
	}
}
