package app

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
	"gotero/internal/plugin"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/sync"
)

const fixtureUserURI = "http://zotero.org/users/7654321"

func tabName(i int) string { return fmt.Sprintf("Libro %d - Ondarre - 2016", i) }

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
	return newNativeReader(doc, nativeOptions{
		Key:         key,
		Title:       key,
		Author:      "Gabi",
		Store:       annots,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
		SharedLimit: true,
		Notes:       st,
		LibraryURI:  fixtureUserURI,
	})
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
	a := &App{dir: cfg, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1, plugins: host}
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
	tt := ui.NewTester(a.rootView, 1240, 800)
	tt.Frame()
	if _, ok := tt.Find("标签栏"); !ok {
		t.Fatal("tab bar hidden with no reader tabs")
	}
	if _, ok := tt.Find("我的文库"); !ok {
		t.Fatal("library tab missing")
	}
	a.openTab(ids[0])
	settle(tt, 20)
	for _, want := range []string{"我的文库", tabName(1), "关闭标签页"} {
		if !tt.HasText(want) {
			if _, ok := tt.Find(want); !ok {
				t.Fatalf("missing %q in %v", want, tt.Texts())
			}
		}
	}
	first := ts.list[0]
	if ts.cur != first || first.r == nil || len(first.r.bmps) == 0 {
		t.Fatalf("first tab not active/rendered: cur=%v", ts.cur)
	}
	a.openTab(ids[1])
	settle(tt, 10)
	if len(ts.list) != 2 || ts.cur != ts.list[1] {
		t.Fatalf("second tab: %d tabs", len(ts.list))
	}
	if !first.r.suspended || len(first.r.bmps) != 0 || first.r.bitmapBytes != 0 {
		t.Fatalf("inactive reader kept %d bitmaps", len(first.r.bmps))
	}
	a.openTab(ids[0])
	settle(tt, 10)
	if len(ts.list) != 2 || ts.cur != first {
		t.Fatalf("reopening the same attachment opened a new tab: %d", len(ts.list))
	}
	if first.r.suspended || len(first.r.bmps) == 0 {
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
	tt := ui.NewTester(a.rootView, 1240, 800)
	for _, id := range ids {
		a.openTab(id)
	}
	settle(tt, 5)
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
	tt.Press(x0, y0)
	for i := 1; i <= 8; i++ {
		f := float32(i) / 8
		tt.Move(x0+(x1-x0)*f, y0+(y1-y0)*f)
	}
	tt.Release(x1, y1)
	settle(tt, 3)
	if got := tabAtts(ts); got[0] != ids[2] || got[1] != ids[0] || got[2] != ids[1] {
		t.Fatalf("order after drag = %v", got)
	}
	a.moveTab(ts.list[0], 2)
	if got := tabAtts(ts); got[0] != ids[0] || got[1] != ids[1] || got[2] != ids[2] {
		t.Fatalf("order after move = %v", got)
	}
}

func TestReaderRestoresPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gotero.db")
	st := fixtureStore(t, path, 1)
	r := demoReaderFor(t, st, "ATT00001", 30, nil)
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 10)
	r.fit = false
	r.zoom = 1.5
	r.relayout(r.viewW)
	r.jumpTo(7)
	r.scroll += 123
	r.scrollX = 40
	r.clampScroll()
	tt.Frame()
	wantScroll, wantX := r.scroll, r.scrollX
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
	tt2 := ui.NewTester(r2.view, 1240, 900)
	settle(tt2, 10)
	if r2.currentPage() != 7 || r2.zoom != 1.5 || r2.fit {
		t.Fatalf("restored page %d zoom %v fit %v", r2.currentPage(), r2.zoom, r2.fit)
	}
	if absDiff(r2.scroll, wantScroll) > 1 || absDiff(r2.scrollX, wantX) > 1 {
		t.Fatalf("restored scroll %v,%v want %v,%v", r2.scroll, r2.scrollX, wantScroll, wantX)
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
	tt3 := ui.NewTester(r3.view, 1240, 900)
	settle(tt3, 10)
	if r3.scaleMode() != scalePageFit || r3.currentPage() != 4 {
		t.Fatalf("page-fit restore: mode %q page %d", r3.scaleMode(), r3.currentPage())
	}

	if err := st.SaveViewState(context.Background(), "ATT00001", []byte(`{"page":5,"zoom":1.25,"rotate":0}`)); err != nil {
		t.Fatal(err)
	}
	r4 := demoReaderFor(t, st, "ATT00001", 30, nil)
	defer r4.close()
	tt4 := ui.NewTester(r4.view, 1240, 900)
	settle(tt4, 10)
	if r4.currentPage() != 5 || r4.zoom != 1.25 {
		t.Fatalf("legacy state: page %d zoom %v", r4.currentPage(), r4.zoom)
	}
}

func TestNativeReaderKeyboard(t *testing.T) {
	r, _ := demoNative(t, 20)
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 10)
	step := r.viewH * 0.9
	tt.Key(0, ui.KeySpace)
	if absDiff(r.scroll, step) > 1 {
		t.Fatalf("space scrolled to %v, want %v", r.scroll, step)
	}
	tt.Key(ui.Shift, ui.KeySpace)
	if r.scroll > 1 {
		t.Fatalf("shift-space scrolled to %v", r.scroll)
	}
	tt.Key(0, ui.KeyPageDown)
	tt.Key(0, ui.KeyPageDown)
	if absDiff(r.scroll, 2*step) > 1 {
		t.Fatalf("page down scrolled to %v", r.scroll)
	}
	tt.Key(0, ui.KeyPageUp)
	if absDiff(r.scroll, step) > 1 {
		t.Fatalf("page up scrolled to %v", r.scroll)
	}
	tt.Key(0, ui.KeyEnd)
	if r.scroll != r.layout.MaxScroll(r.viewH) || r.currentPage() != 19 {
		t.Fatalf("end: scroll %v page %d", r.scroll, r.currentPage())
	}
	tt.Key(0, ui.KeyHome)
	if r.scroll != 0 {
		t.Fatalf("home: scroll %v", r.scroll)
	}

	zoom := r.zoom
	tt.Key(ui.Cmd, ui.KeyEqual)
	if r.fit || absDiff(r.zoom, zoom*1.1) > 0.01 {
		t.Fatalf("⌘+ zoom %v from %v", r.zoom, zoom)
	}
	tt.Key(ui.Cmd, ui.KeyMinus)
	tt.Key(ui.Cmd, ui.KeyMinus)
	if r.zoom >= zoom {
		t.Fatalf("⌘- zoom %v", r.zoom)
	}
	tt.Key(ui.Cmd, ui.Key0)
	if r.scaleMode() != scalePageWidth {
		t.Fatalf("⌘0 mode %q", r.scaleMode())
	}

	r.setScale(scalePageFit)
	settle(tt, 3)
	if b := r.layout.Pages[0]; b.H > r.viewH {
		t.Fatalf("page-fit page is %v tall in a %v view", b.H, r.viewH)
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
	settle(tt, 5)
	if r.query != "Native" {
		t.Fatalf("search query %q", r.query)
	}

	r.tool = toolInk
	r.focusCanvas = true
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if r.tool != toolSelect {
		t.Fatal("Esc did not cancel the tool")
	}
}

func selectDemoText(t *testing.T, r *nativeReader, tt *ui.Tester) {
	t.Helper()
	r.relayout(r.viewW)
	box := r.layout.Pages[0]
	originX := r.canvasX + box.X - r.scrollX
	originY := r.canvasY + box.Y - r.scroll
	x0 := originX + 74
	y0 := originY + box.Points.H*0.09*r.zoom
	tt.Press(x0, y0)
	tt.Move(x0+320, y0+40)
	tt.Release(x0+320, y0+40)
	settle(tt, 3)
	if r.sel.Empty() {
		t.Fatal("nothing selected")
	}
}

func TestNativeReaderSelectionPopup(t *testing.T) {
	r, st := demoNative(t, 6)
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 10)
	if _, ok := tt.Find("选区工具"); ok {
		t.Fatal("popup shown without selection")
	}
	selectDemoText(t, r, tt)
	pop, ok := tt.Find("选区工具")
	if !ok {
		t.Fatal("no popup after selecting text")
	}
	if pop.Y < r.canvasY || pop.X < r.canvasX {
		t.Fatalf("popup outside canvas: %+v", pop)
	}
	for _, col := range reader.DefaultAnnotColors[:annotToolbarShow] {
		if _, ok := tt.Find("选区颜色 " + col.Value); !ok {
			t.Fatalf("missing color %s", col.Value)
		}
	}
	if _, ok := tt.Find("更多颜色"); !ok {
		t.Fatal("missing the more colors arrow")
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
	if err := tt.Click("下划线文本"); err != nil {
		t.Fatal(err)
	}
	selectDemoText(t, r, tt)
	if err := tt.Click("选区颜色 #ff6666"); err != nil {
		t.Fatal(err)
	}
	selectDemoText(t, r, tt)
	if err := tt.Click("高亮文本"); err != nil {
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
	r.focusCanvas = true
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
