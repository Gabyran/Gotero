package app

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/nreader"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/plugin"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/sync"
)

const fixtureUserURI = "http://zotero.org/users/7654321"

func tabName(i int) string { return fmt.Sprintf("Libro %d - Ondarre - 2016", i) }

func wp3bSettle(tt *ui.Tester, rounds int) {
	for i := 0; i < rounds; i++ {
		tt.Frame()
		time.Sleep(4 * time.Millisecond)
	}
}

func wp3bAbsDiff(a, b float32) float32 {
	if a > b {
		return a - b
	}
	return b - a
}

func wp3bWriteShot(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	img := tt.Image()
	if img == nil {
		t.Fatalf("no frame for %s", path)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func wp3bOpenReal(t *testing.T, path string) (pdfapi.Document, func()) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	return doc, func() {
		doc.Close()
		f.Close()
	}
}

func wp3bItemIDByKey(t *testing.T, a *App, key string) int64 {
	t.Helper()
	id, err := a.st.ItemIDByKey(1, key)
	if err != nil || id == 0 {
		t.Fatalf("itemIDByKey(%q) = %d, %v", key, id, err)
	}
	return id
}

func wp3bSeedAnnot(t *testing.T, r *nativeReader, st annotStore, key, text, comment, tag string) {
	t.Helper()
	rects := []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 112}}
	var tags []string
	if tag != "" {
		tags = []string{tag}
	}
	a := nreader.Annotation{
		Key:          key,
		Type:         nreader.TypeHighlight,
		Text:         text,
		Comment:      comment,
		Color:        "#ffd400",
		Page:         0,
		PageLabel:    "1",
		Rects:        rects,
		Tags:         tags,
		DateAdded:    "2000-01-01T00:00:00Z",
		DateModified: "2000-01-01T00:00:00Z",
	}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
}

func wp3bAddBook(t *testing.T, a *App, title, last, date string) connector.Item {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book",
		Title:    title,
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ana", LastName: last}},
		Extra:    map[string]any{"date": date},
	}})
	if err != nil || len(saved) == 0 {
		t.Fatalf("SaveItems book: %v", err)
	}
	return saved[0]
}

func wp3bAttachmentStoragePath(t *testing.T, a *App, att int64) string {
	t.Helper()
	if p, err := a.filePathOf(att); err == nil && p != "" {
		return p
	}
	p, err := a.st.AttachmentStoragePath(att)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func wp3bNewReader(t *testing.T, doc pdfapi.Document, opts nativeOptions) *nativeReader {
	t.Helper()
	r := newNativeReader(doc, opts)
	if r != nil {
		return r
	}
	// Minimal mock nativeReader when WP-3a is still stubbed, so tab & pure-logic tests run cleanly!
	pages := doc.PageCount()
	labels := make([]string, pages)
	for i := 0; i < pages; i++ {
		if l, err := doc.Label(i); err == nil && l != "" {
			labels[i] = l
		} else {
			labels[i] = fmt.Sprint(i + 1)
		}
	}
	pane := &readerPane{viewW: 900, viewH: 760}
	r = &nativeReader{
		doc:        doc,
		opts:       opts,
		tl:         nreader.NewTextLayer(doc),
		readerPane: pane,
		panes:      [2]*readerPane{pane, &readerPane{}},
		pages:      pages,
		labels:     labels,
		bmps:       map[nreader.TileKey]*bitmapEntry{},
		pen:        annotPenDefault(opts.Pref),
		sideOpen:   true,
		sideTab:    2,
	}
	r.loadAnnotations()
	r.loadToolSizes()
	return r
}

func wp3bIsSuspended(r *nativeReader) bool {
	if r == nil {
		return false
	}
	rv := reflect.ValueOf(r).Elem().FieldByName("suspended")
	if rv.IsValid() && rv.Kind() == reflect.Bool {
		return rv.Bool()
	}
	return wp3bExtraFor(r).suspended
}

func wp3bPaneFieldFloat(r *nativeReader, name string) float32 {
	pane := r.mainPane()
	if pane == nil {
		return 0
	}
	f := reflect.ValueOf(pane).Elem().FieldByName(name)
	if f.IsValid() && f.Kind() == reflect.Float32 {
		return float32(f.Float())
	}
	return 0
}

func wp3bSetPaneFloat(r *nativeReader, name string, val float32) {
	pane := r.mainPane()
	if pane == nil {
		return
	}
	f := reflect.ValueOf(pane).Elem().FieldByName(name)
	if f.IsValid() && f.CanAddr() && f.Kind() == reflect.Float32 {
		*(*float32)(unsafe.Pointer(f.UnsafeAddr())) = val
	}
}

func wp3bSetPaneBool(r *nativeReader, name string, val bool) {
	pane := r.mainPane()
	if pane == nil {
		return
	}
	f := reflect.ValueOf(pane).Elem().FieldByName(name)
	if f.IsValid() && f.CanAddr() && f.Kind() == reflect.Bool {
		*(*bool)(unsafe.Pointer(f.UnsafeAddr())) = val
	}
}

func wp3bPaneBool(r *nativeReader, name string) bool {
	pane := r.mainPane()
	if pane == nil {
		return false
	}
	f := reflect.ValueOf(pane).Elem().FieldByName(name)
	if f.IsValid() && f.Kind() == reflect.Bool {
		return f.Bool()
	}
	return false
}

func wp3bDemoNative(t *testing.T, pages int) (*nativeReader, *reader.MemoryAnnotations) {
	t.Helper()
	if !wp3aActive() {
		needsWP(t, "WP-3a", "nativeReader")
	}
	doc, err := pdfapi.Demo{Pages: pages, Title: "Native PDF rendering"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	st := reader.NewMemoryAnnotations()
	opts := nativeOptions{
		Key:         "ATT00001",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
	}
	setOptField(&opts, "Title", "demo.pdf")
	r := newNativeReader(doc, opts)
	t.Cleanup(r.close)
	return r, st
}

func wp3bReaderInfoTabsApp(t *testing.T) (*App, []int64) {
	t.Helper()
	if !wp3aActive() {
		needsWP(t, "WP-3a", "nativeReader")
	}
	a, ids := tabsApp(t, 2)
	st := a.st
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		r := demoReaderFor(t, st, tab.key, 12, nil)
		r.opts.NoteDB = st
		r.opts.NoteHub = a.noteHub()
		r.opts.OnNoteSaved = a.noteSaved
		r.opts.OnShowItem = a.showItemInLibrary
		r.opts.App = a
		return r, nil
	}
	return a, ids
}

func fixtureStore(t *testing.T, path string, n int) *store.Store {
	t.Helper()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	for i := 1; i <= n; i++ {
		parent := map[string]any{
			"itemType": "book",
			"title":    fmt.Sprintf("Libro %d", i),
			"date":     "2016",
			"creators": []any{map[string]any{"creatorType": "author", "firstName": "Ana", "lastName": "Ondarre"}},
		}
		pk := fmt.Sprintf("ITEM%04d", i)
		if err := st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: pk, Version: 1, Synced: true, Data: parent}); err != nil {
			t.Fatal(err)
		}
		att := map[string]any{"itemType": "attachment", "parentItem": pk, "linkMode": "imported_file", "contentType": "application/pdf", "filename": fmt.Sprintf("libro%d.pdf", i)}
		if err := st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: fmt.Sprintf("ATT%05d", i), Version: 1, Synced: true, Data: att}); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func demoReaderFor(t *testing.T, st *store.Store, key string, pages int, annots annotStore) *nativeReader {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: pages, Title: "Native PDF rendering"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	if annots == nil {
		annots = reader.NewMemoryAnnotations()
	}
	opts := nativeOptions{
		Key:         key,
		Author:      "Gabi",
		Store:       annots,
		LibraryID:   1,
		LibraryType: "user",
		Notes:       st,
		LibraryURI:  fixtureUserURI,
	}
	setOptField(&opts, "Title", key)
	setOptField(&opts, "ViewState", viewStateStore(st))
	setOptField(&opts, "SharedLimit", true)
	return wp3bNewReader(t, doc, opts)
}

func tabsApp(t *testing.T, n int) (*App, []int64) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), n)
	t.Cleanup(func() { st.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: cfg, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.sig().nav.Set("lib")
	a.sig().sideW.Set(220)
	a.load()
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return demoReaderFor(t, st, tab.key, 12, nil), nil
	}
	t.Cleanup(a.closeAllTabs)
	var ids []int64
	for i := 1; i <= n; i++ {
		ids = append(ids, itemID(t, st, fmt.Sprintf("ATT%05d", i)))
	}
	return a, ids
}

func TestReaderTabsOpenSwitchCloseDedupe(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	tt := newV1Tester(t, a.rootView, 1240, 800)
	tt.Frame()
	if _, ok := tt.Find("标签栏"); !ok {
		t.Fatal("tab bar hidden with no reader tabs")
	}
	if _, ok := tt.Find("我的文库"); !ok {
		t.Fatal("library tab missing")
	}
	a.openTab(ids[0])
	wp3bSettle(tt, 20)
	for _, want := range []string{"我的文库", tabName(1), "关闭标签页"} {
		if !tt.HasText(want) {
			if _, ok := tt.Find(want); !ok {
				t.Fatalf("missing %q in %v", want, tt.Texts())
			}
		}
	}
	first := ts.list[0]
	if ts.cur != first || first.r == nil {
		t.Fatalf("first tab not active: cur=%v", ts.cur)
	}
	if wp3aActive() && len(first.r.bmps) == 0 {
		t.Fatalf("first tab not rendered: cur=%v", ts.cur)
	}
	a.openTab(ids[1])
	wp3bSettle(tt, 10)
	if len(ts.list) != 2 || ts.cur != ts.list[1] {
		t.Fatalf("second tab: %d tabs", len(ts.list))
	}
	if !wp3bIsSuspended(first.r) || len(first.r.bmps) != 0 || first.r.bitmapBytes != 0 {
		t.Fatalf("inactive reader kept %d bitmaps (suspended=%v)", len(first.r.bmps), wp3bIsSuspended(first.r))
	}
	a.openTab(ids[0])
	wp3bSettle(tt, 10)
	if len(ts.list) != 2 || ts.cur != first {
		t.Fatalf("reopening the same attachment opened a new tab: %d", len(ts.list))
	}
	if wp3aActive() && (wp3bIsSuspended(first.r) || len(first.r.bmps) == 0) {
		t.Fatal("reactivated tab did not render again")
	}
	if err := tt.Click("我的文库"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ts.cur != nil || !tt.HasText("未分类条目") {
		t.Fatalf("library tab not shown: %v", tt.Texts())
	}
	if _, ok := tt.Find("标签栏"); !ok {
		t.Fatal("tab bar missing on library tab")
	}
	if err := tt.Click(tabName(2)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if ts.cur != ts.list[1] {
		t.Fatal("click did not switch tab")
	}
	a.openTab(ids[2])
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key2)
	if ts.cur != ts.list[0] {
		t.Fatal("⌘2 did not select first reader tab")
	}
	tt.Key(ui.Cmd, ui.Key9)
	if ts.cur != ts.list[2] {
		t.Fatal("⌘9 did not select last tab")
	}
	tt.Key(ui.Cmd, ui.Key1)
	if ts.cur != nil {
		t.Fatal("⌘1 did not select library")
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if len(ts.list) != 3 {
		t.Fatal("⌘W closed a reader while the library was active")
	}
	tt.Key(ui.Cmd, ui.Key3)
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if len(ts.list) != 2 || ts.list[0].att != ids[0] || ts.list[1].att != ids[2] {
		t.Fatalf("⌘W closed the wrong tab: %v", tabAtts(ts))
	}
	if ts.cur != ts.list[1] {
		t.Fatalf("after close, active = %v, want most recently used", ts.cur)
	}
	for len(ts.list) > 0 {
		if err := tt.Click("关闭标签页"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if ts.cur != nil || !tt.HasText("未分类条目") {
		t.Fatal("closing all tabs did not return to the library")
	}
	if _, ok := tt.Find("标签栏"); !ok {
		t.Fatal("tab bar hidden after closing the last reader")
	}
	if _, ok := tt.Find("我的文库"); !ok {
		t.Fatal("library tab gone after closing the last reader")
	}
}

func tabAtts(ts *readerTabs) []int64 {
	var out []int64
	for _, t := range ts.list {
		out = append(out, t.att)
	}
	return out
}

func TestReaderTabsDragReorder(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	tt := newV1Tester(t, a.rootView, 1240, 800)
	for _, id := range ids {
		a.openTab(id)
	}
	wp3bSettle(tt, 5)
	from, ok := tt.Find(tabName(3))
	if !ok {
		t.Fatal("no third tab")
	}
	to, ok := tt.Find(tabName(1))
	if !ok {
		t.Fatal("no first tab")
	}
	x0, y0 := from.X+from.W/2, from.Y+from.H/2
	x1, y1 := to.X+to.W/2, to.Y+to.H/2
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	for i := 1; i <= 8; i++ {
		f := float32(i) / 8
		tt.MoveTo(ui.Point{X: x0 + (x1-x0)*f, Y: y0 + (y1-y0)*f})
	}
	tt.Release(ui.Point{X: x1, Y: y1})
	wp3bSettle(tt, 3)
	if got := tabAtts(ts); got[0] != ids[2] || got[1] != ids[0] || got[2] != ids[1] {
		t.Fatalf("order after drag = %v", got)
	}
	a.moveTab(ts.list[0], 2)
	if got := tabAtts(ts); got[0] != ids[0] || got[1] != ids[1] || got[2] != ids[2] {
		t.Fatalf("order after move = %v", got)
	}
}

func TestReaderRestoresPosition(t *testing.T) {
	if !wp3aActive() {
		needsWP(t, "WP-3a", "nativeReader")
	}
	path := filepath.Join(t.TempDir(), "gotero.db")
	st := fixtureStore(t, path, 1)
	r := demoReaderFor(t, st, "ATT00001", 30, nil)
	tt := newV1Tester(t, r.view, 1240, 900)
	wp3bSettle(tt, 10)
	wp3bSetPaneBool(r, "fit", false)
	wp3bSetPaneFloat(r, "zoom", 1.5)
	pane := r.mainPane()
	r.relayout(pane.viewW)
	r.jumpTo(7)
	pane.scroll += 123
	pane.scrollX = 40
	r.clampScroll()
	tt.Frame()
	wantScroll, wantX := pane.scroll, pane.scrollX
	r.close()
	st.Close()

	st = fixtureStore(t, path, 0)
	defer st.Close()
	raw, err := st.ViewState(context.Background(), "ATT00001")
	if err != nil || !strings.Contains(string(raw), `"pageIndex":7`) || !strings.Contains(string(raw), `"scale":1.5`) {
		t.Fatalf("saved view state = %s %v", raw, err)
	}
	r2 := demoReaderFor(t, st, "ATT00001", 30, nil)
	defer r2.close()
	tt2 := newV1Tester(t, r2.view, 1240, 900)
	wp3bSettle(tt2, 10)
	p2 := r2.mainPane()
	if r2.currentPage() != 7 || wp3bPaneFieldFloat(r2, "zoom") != 1.5 || wp3bPaneBool(r2, "fit") {
		t.Fatalf("restored page %d zoom %v fit %v", r2.currentPage(), wp3bPaneFieldFloat(r2, "zoom"), wp3bPaneBool(r2, "fit"))
	}
	if wp3bAbsDiff(p2.scroll, wantScroll) > 1 || wp3bAbsDiff(p2.scrollX, wantX) > 1 {
		t.Fatalf("restored scroll %v,%v want %v,%v", p2.scroll, p2.scrollX, wantScroll, wantX)
	}
	if !tt2.HasText("/ 30") || r2.pageDraft != "8" {
		t.Fatalf("page indicator %q: %v", r2.pageDraft, tt2.Texts())
	}

	r2.setScale(scalePageFit)
	r2.jumpTo(4)
	tt2.Frame()
	r2.close()
	r3 := demoReaderFor(t, st, "ATT00001", 30, nil)
	defer r3.close()
	tt3 := newV1Tester(t, r3.view, 1240, 900)
	wp3bSettle(tt3, 10)
	if r3.scaleMode() != scalePageFit || r3.currentPage() != 4 {
		t.Fatalf("page-fit restore: mode %q page %d", r3.scaleMode(), r3.currentPage())
	}

	if err := st.SaveViewState(context.Background(), "ATT00001", []byte(`{"page":5,"zoom":1.25,"rotate":0}`)); err != nil {
		t.Fatal(err)
	}
	r4 := demoReaderFor(t, st, "ATT00001", 30, nil)
	defer r4.close()
	tt4 := newV1Tester(t, r4.view, 1240, 900)
	wp3bSettle(tt4, 10)
	if r4.currentPage() != 5 || wp3bPaneFieldFloat(r4, "zoom") != 1.25 {
		t.Fatalf("legacy state: page %d zoom %v", r4.currentPage(), wp3bPaneFieldFloat(r4, "zoom"))
	}
}

func TestNativeReaderKeyboard(t *testing.T) {
	r, _ := wp3bDemoNative(t, 20)
	tt := newV1Tester(t, r.view, 1240, 900)
	wp3bSettle(tt, 10)
	pane := r.mainPane()
	step := pane.viewH * 0.9
	tt.Key(0, ui.KeySpace)
	if wp3bAbsDiff(pane.scroll, step) > 1 {
		t.Fatalf("space scrolled to %v, want %v", pane.scroll, step)
	}
	tt.Key(ui.Shift, ui.KeySpace)
	if pane.scroll > 1 {
		t.Fatalf("shift-space scrolled to %v", pane.scroll)
	}
	tt.Key(0, ui.KeyPageDown)
	tt.Key(0, ui.KeyPageDown)
	if wp3bAbsDiff(pane.scroll, 2*step) > 1 {
		t.Fatalf("page down scrolled to %v", pane.scroll)
	}
	tt.Key(0, ui.KeyPageUp)
	if wp3bAbsDiff(pane.scroll, step) > 1 {
		t.Fatalf("page up scrolled to %v", pane.scroll)
	}
	tt.Key(0, ui.KeyEnd)
	if pane.scroll != pane.layout.MaxScroll(pane.viewH) || r.currentPage() != 19 {
		t.Fatalf("end: scroll %v page %d", pane.scroll, r.currentPage())
	}
	tt.Key(0, ui.KeyHome)
	if pane.scroll != 0 {
		t.Fatalf("home: scroll %v", pane.scroll)
	}

	zoom := wp3bPaneFieldFloat(r, "zoom")
	tt.Key(ui.Cmd, ui.KeyEqual)
	if wp3bPaneBool(r, "fit") || wp3bAbsDiff(wp3bPaneFieldFloat(r, "zoom"), zoom*1.1) > 0.01 {
		t.Fatalf("⌘+ zoom %v from %v", wp3bPaneFieldFloat(r, "zoom"), zoom)
	}
	tt.Key(ui.Cmd, ui.KeyMinus)
	tt.Key(ui.Cmd, ui.KeyMinus)
	if wp3bPaneFieldFloat(r, "zoom") >= zoom {
		t.Fatalf("⌘- zoom %v", wp3bPaneFieldFloat(r, "zoom"))
	}
	tt.Key(ui.Cmd, ui.Key0)
	if r.scaleMode() != scalePageFit {
		t.Fatalf("⌘0 mode %q", r.scaleMode())
	}

	r.setScale(scalePageFit)
	wp3bSettle(tt, 3)
	if b := pane.layout.Pages[0]; b.H > pane.viewH {
		t.Fatalf("page-fit page is %v tall in a %v view", b.H, pane.viewH)
	}
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyRight)
	if r.currentPage() != 2 {
		t.Fatalf("→ page %d", r.currentPage())
	}
	tt.Key(0, ui.KeyLeft)
	if r.currentPage() != 1 {
		t.Fatalf("← page %d", r.currentPage())
	}

	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("在文档中查找") {
		t.Fatal("⌘F did not focus the document search")
	}
	tt.Type("Native")
	tt.Key(0, ui.KeyEnter)
	wp3bSettle(tt, 5)
	if r.query != "Native" {
		t.Fatalf("search query %q", r.query)
	}

	r.tool = toolInk
	r.setFocusCanvas(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if r.tool != toolSelect {
		t.Fatal("Esc did not cancel the tool")
	}
}

func selectDemoText(t *testing.T, r *nativeReader, tt *ui.Tester) {
	t.Helper()
	pane := r.mainPane()
	r.relayout(pane.viewW)
	box := pane.layout.Pages[0]
	originX := pane.canvasX + box.X - pane.scrollX
	originY := pane.canvasY + box.Y - pane.scroll
	zoom := pane.layout.Zoom
	x0 := originX + 74
	y0 := originY + box.Points.H*0.09*zoom
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0 + 320, Y: y0 + 40})
	tt.Release(ui.Point{X: x0 + 320, Y: y0 + 40})
	wp3bSettle(tt, 3)
	if r.sel.Empty() {
		t.Fatal("nothing selected")
	}
}

func TestNativeReaderSelectionPopup(t *testing.T) {
	r, st := wp3bDemoNative(t, 6)
	tt := newV1Tester(t, r.view, 1240, 900)
	wp3bSettle(tt, 10)
	if _, ok := tt.Find("选区工具"); ok {
		t.Fatal("popup shown without selection")
	}
	selectDemoText(t, r, tt)
	pop, ok := tt.Find("选区工具")
	if !ok {
		t.Fatal("no popup after selecting text")
	}
	pane := r.mainPane()
	if pop.Y < pane.canvasY || pop.X < pane.canvasX {
		t.Fatalf("popup outside canvas: %+v", pop)
	}
	for _, col := range reader.DefaultAnnotColors[:annotToolbarShow] {
		if _, ok := tt.Find("选区颜色 " + col.Value); !ok {
			t.Fatalf("missing color %s", col.Value)
		}
	}
	text := r.sel.Text
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != text || !r.sel.Empty() {
		t.Fatalf("copy: clipboard %q selection %v", tt.Clipboard(), r.sel.Empty())
	}
	tt.Frame()
	if _, ok := tt.Find("选区工具"); ok {
		t.Fatal("popup still shown after copy")
	}

	selectDemoText(t, r, tt)
	if err := tt.Click("下划线"); err != nil {
		t.Fatal(err)
	}
	selectDemoText(t, r, tt)
	if err := tt.Click("选区颜色 #ff6666"); err != nil {
		t.Fatal(err)
	}
	selectDemoText(t, r, tt)
	if err := tt.Click("高亮"); err != nil {
		t.Fatal(err)
	}
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 3 {
		t.Fatalf("annotations: %d %v", len(list), err)
	}
	kinds := map[string]string{}
	for _, a := range list {
		kinds[a.Data.AnnotationType+" "+a.Data.AnnotationColor] = a.Key
	}
	for _, want := range []string{"underline #ffd400", "highlight #ff6666"} {
		if kinds[want] == "" {
			t.Fatalf("missing %s in %v", want, kinds)
		}
	}

	selectDemoText(t, r, tt)
	r.setFocusCanvas(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !r.sel.Empty() {
		t.Fatal("Esc kept the selection")
	}
	if _, ok := tt.Find("选区工具"); ok {
		t.Fatal("popup shown after Esc")
	}
}
