package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"gotero/internal/i18n"
)

type fakePopoutWin struct {
	opts       mygo.WindowOptions
	title      string
	showCount  int
	focusCount int
	closed     bool
	onClosed   []func()
}

func (w *fakePopoutWin) Show() {
	w.showCount++
}

func (w *fakePopoutWin) Focus() {
	w.focusCount++
}

func (w *fakePopoutWin) Close() {
	if w.closed {
		return
	}
	w.closed = true
	cbs := append([]func(){}, w.onClosed...)
	for _, fn := range cbs {
		if fn != nil {
			fn()
		}
	}
}

func (w *fakePopoutWin) SetTitle(title string) {
	w.title = title
}

func (w *fakePopoutWin) OnClosed(fn func()) func() {
	idx := len(w.onClosed)
	w.onClosed = append(w.onClosed, fn)
	return func() {
		w.onClosed[idx] = nil
	}
}

func installFakePopoutFactory(a *App) *[]*fakePopoutWin {
	var created []*fakePopoutWin
	a.tabs().newPopoutWin = func(opts mygo.WindowOptions) popoutWin {
		w := &fakePopoutWin{
			opts:  opts,
			title: opts.Title,
		}
		created = append(created, w)
		return w
	}
	return &created
}

func TestPopoutTabMovesOutOfMainStripAndFocusesExisting(t *testing.T) {
	a, ids := tabsApp(t, 2)
	created := installFakePopoutFactory(a)
	ts := a.tabs()
	tt := newV1Tester(t, a.rootView, 1240, 800)

	a.openTab(ids[0])
	a.openTab(ids[1])
	wp3bSettle(tt, 6)
	if len(ts.list) != 2 || ts.cur != ts.list[1] {
		t.Fatalf("unexpected initial tabs: len=%d cur=%v", len(ts.list), ts.cur)
	}

	second := ts.list[1]
	a.popoutTab(second)
	wp3bSettle(tt, 4)

	if len(ts.list) != 1 || ts.list[0].att != ids[0] {
		t.Fatalf("main tab strip after popout = %v, want [%d]", tabAtts(ts), ids[0])
	}
	if ts.cur != ts.list[0] {
		t.Fatalf("main active tab = %v, want %v", ts.cur, ts.list[0])
	}
	if a.popoutCount() != 1 {
		t.Fatalf("popoutCount = %d, want 1", a.popoutCount())
	}
	if len(*created) != 1 {
		t.Fatalf("created windows = %d, want 1", len(*created))
	}
	w0 := (*created)[0]
	if w0.title != tabName(2) {
		t.Fatalf("popout title = %q, want %q", w0.title, tabName(2))
	}
	if w0.showCount != 1 || w0.focusCount != 1 || w0.closed {
		t.Fatalf("popout window state show=%d focus=%d closed=%v", w0.showCount, w0.focusCount, w0.closed)
	}
	if w0.opts.URL != "" || w0.opts.Hidden {
		t.Fatalf("popout window options violated native rule: %+v", w0.opts)
	}

	a.openTab(ids[1])
	wp3bSettle(tt, 3)
	if len(ts.list) != 1 {
		t.Fatalf("reopening popped-out attachment duplicated main tab: %v", tabAtts(ts))
	}
	if len(*created) != 1 || a.popoutCount() != 1 {
		t.Fatalf("reopening popped-out attachment created duplicate window: created=%d count=%d", len(*created), a.popoutCount())
	}
	if w0.focusCount != 2 {
		t.Fatalf("reopening popped-out attachment focusCount = %d, want 2", w0.focusCount)
	}

	a.popoutTab(second)
	if len(*created) != 1 || w0.focusCount != 3 {
		t.Fatalf("popoutTab on already popped-out tab focusCount = %d, created = %d", w0.focusCount, len(*created))
	}

	first := ts.list[0]
	a.popoutTab(first)
	wp3bSettle(tt, 4)
	if len(ts.list) != 0 || ts.cur != nil {
		t.Fatalf("popping out last tab left list=%v cur=%v", tabAtts(ts), ts.cur)
	}
	if a.popoutCount() != 2 || len(*created) != 2 {
		t.Fatalf("popoutCount=%d created=%d, want 2", a.popoutCount(), len(*created))
	}
}

func TestPopoutWindowViewAndDockRestoresTabAndState(t *testing.T) {
	prev := i18n.Current()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	a, ids := tabsApp(t, 2)
	created := installFakePopoutFactory(a)
	ts := a.tabs()
	ttMain := newV1Tester(t, a.rootView, 1240, 800)

	a.openTab(ids[0])
	wp3bSettle(ttMain, 6)
	ts.list[0].r.jumpTo(4)
	wp3bSettle(ttMain, 4)
	if got := ts.list[0].r.currentPage(); got != 4 {
		t.Fatalf("page before popout = %d, want 4", got)
	}

	a.popoutTab(ts.list[0])
	wp3bSettle(ttMain, 4)
	if len(ts.list) != 0 || a.popoutCount() != 1 {
		t.Fatalf("after popout list=%v popouts=%d", tabAtts(ts), a.popoutCount())
	}

	pw := a.popoutWindow(ids[0])
	if pw == nil {
		t.Fatal("popoutWindow returned nil")
	}
	ttPop := newV1Tester(t, func() { a.popoutView(pw) }, 1040, 760)
	wp3bSettle(ttPop, 6)

	if !ttPop.HasText("移回主窗口") {
		t.Fatalf("popout view missing dock button: %v", ttPop.Texts())
	}
	if !ttPop.HasText("/ 12") || pw.tab.r.currentPage() != 4 {
		t.Fatalf("popout reader page=%d texts=%v", pw.tab.r.currentPage(), ttPop.Texts())
	}

	pw.tab.r.jumpTo(7)
	wp3bSettle(ttPop, 4)
	if got := pw.tab.r.currentPage(); got != 7 {
		t.Fatalf("popout page after jump = %d, want 7", got)
	}

	if err := ttPop.Click("移回主窗口"); err != nil {
		t.Fatalf("click dock button: %v", err)
	}
	wp3bSettle(ttMain, 5)

	if a.popoutCount() != 0 {
		t.Fatalf("popoutCount after dock = %d, want 0", a.popoutCount())
	}
	if !(*created)[0].closed {
		t.Fatal("popout window not closed after docking")
	}
	if len(ts.list) != 1 || ts.cur != ts.list[0] || ts.list[0].att != ids[0] {
		t.Fatalf("docked tab state list=%v cur=%v", tabAtts(ts), ts.cur)
	}
	if got := ts.list[0].r.currentPage(); got != 7 {
		t.Fatalf("docked reader page = %d, want 7", got)
	}
	if !ttMain.HasText(tabName(1)) {
		t.Fatalf("main window missing docked tab title %q: %v", tabName(1), ttMain.Texts())
	}
}

func TestPopoutCloseSavesViewStateAndCleansRegistry(t *testing.T) {
	a, ids := tabsApp(t, 1)
	created := installFakePopoutFactory(a)
	ts := a.tabs()
	ttMain := newV1Tester(t, a.rootView, 1240, 800)

	a.openTab(ids[0])
	wp3bSettle(ttMain, 6)
	ts.list[0].r.jumpTo(6)
	wp3bSettle(ttMain, 4)

	a.popoutTab(ts.list[0])
	wp3bSettle(ttMain, 4)

	pw := a.popoutWindow(ids[0])
	if pw == nil {
		t.Fatal("missing popoutWindow")
	}
	ttPop := newV1Tester(t, func() { a.popoutView(pw) }, 1040, 760)
	wp3bSettle(ttPop, 6)
	pw.tab.r.jumpTo(9)
	wp3bSettle(ttPop, 4)

	(*created)[0].Close()
	wp3bSettle(ttMain, 3)

	if a.popoutCount() != 0 || a.popoutWindow(ids[0]) != nil || len(a.popoutWindows()) != 0 {
		t.Fatalf("popout registry not cleaned: count=%d map=%v", a.popoutCount(), a.popoutWindows())
	}
	if len(ts.list) != 0 {
		t.Fatalf("closing popout unexpectedly restored main tab: %v", tabAtts(ts))
	}

	raw, err := a.st.ViewState(context.Background(), "ATT00001")
	if err != nil || !strings.Contains(string(raw), `"pageIndex":9`) {
		t.Fatalf("saved view_state = %s, err = %v", raw, err)
	}

	a.openTab(ids[0])
	wp3bSettle(ttMain, 6)
	if len(ts.list) != 1 || ts.list[0].r.currentPage() != 9 {
		t.Fatalf("reopened tab page = %v, want 9", ts.list)
	}
}

func TestPopoutCloseAllTabsCleansAllPopouts(t *testing.T) {
	a, ids := tabsApp(t, 2)
	created := installFakePopoutFactory(a)
	ts := a.tabs()

	a.openTab(ids[0])
	a.openTab(ids[1])
	a.popoutTab(ts.list[0])
	a.popoutTab(ts.list[0])

	if a.popoutCount() != 2 || len(*created) != 2 {
		t.Fatalf("popoutCount=%d created=%d, want 2", a.popoutCount(), len(*created))
	}

	a.closeAllTabs()
	if a.popoutCount() != 0 || len(a.popoutWindows()) != 0 {
		t.Fatalf("closeAllTabs left popouts: count=%d", a.popoutCount())
	}
	for i, w := range *created {
		if !w.closed {
			t.Fatalf("popout window %d was not closed on closeAllTabs", i)
		}
	}
}

func TestTabMenuIncludesPopoutEntryAndBilingualLabel(t *testing.T) {
	prev := i18n.Current()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	a, ids := tabsApp(t, 2)
	created := installFakePopoutFactory(a)
	ts := a.tabs()
	for _, id := range ids {
		a.openTab(id)
	}
	tt := newV1Tester(t, a.rootView, 1240, 800)
	wp3bSettle(tt, 4)

	tabMenuOpen(t, tt, tabName(2))
	if !menuHas(t, tt, "在新窗口中打开") {
		t.Fatalf("zh tabMenu missing pop-out item: %v", tt.Texts())
	}
	if err := tt.Click("在新窗口中打开"); err != nil {
		t.Fatalf("click pop-out menu item: %v", err)
	}
	wp3bSettle(tt, 4)
	if a.popoutCount() != 1 || len(*created) != 1 || len(ts.list) != 1 {
		t.Fatalf("menu pop-out failed: count=%d created=%d list=%v", a.popoutCount(), len(*created), tabAtts(ts))
	}

	if err := a.setUILanguage(i18n.EnUS); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)

	tabMenuOpen(t, tt, tabName(1))
	if !menuHas(t, tt, "Open in New Window") {
		t.Fatalf("en tabMenu missing pop-out item: %v", tt.Texts())
	}

	pw := a.popoutWindow(ids[1])
	ttPop := newV1Tester(t, func() { a.popoutView(pw) }, 1040, 760)
	wp3bSettle(ttPop, 4)
	if !ttPop.HasText("Dock to Main Window") {
		t.Fatalf("en popout view missing dock button: %v", ttPop.Texts())
	}
}
