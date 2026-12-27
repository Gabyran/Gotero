package app

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"gotero/internal/i18n"
)

type z11WinFakeMainWin struct {
	opts       mygo.WindowOptions
	title      string
	showCount  int
	focusCount int
	closed     bool
	bounds     mygo.Rectangle
	onClosed   []func()
	onFocus    []func()
}

func (w *z11WinFakeMainWin) Show() {
	w.showCount++
}

func (w *z11WinFakeMainWin) Focus() {
	w.focusCount++
	cbs := append([]func(){}, w.onFocus...)
	for _, fn := range cbs {
		if fn != nil {
			fn()
		}
	}
}

func (w *z11WinFakeMainWin) Close() {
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

func (w *z11WinFakeMainWin) SetTitle(title string) {
	w.title = title
}

func (w *z11WinFakeMainWin) OnClosed(fn func()) func() {
	idx := len(w.onClosed)
	w.onClosed = append(w.onClosed, fn)
	return func() {
		w.onClosed[idx] = nil
	}
}

func (w *z11WinFakeMainWin) OnFocus(fn func()) func() {
	idx := len(w.onFocus)
	w.onFocus = append(w.onFocus, fn)
	return func() {
		w.onFocus[idx] = nil
	}
}

func (w *z11WinFakeMainWin) Bounds() mygo.Rectangle {
	if w.bounds.Width == 0 && w.bounds.Height == 0 {
		return mygo.Rectangle{X: 100, Y: 80, Width: max(w.opts.Width, 1240), Height: max(w.opts.Height, 780)}
	}
	return w.bounds
}

func z11WinInstallFakeFactory(a *App) *[]*z11WinFakeMainWin {
	var created []*z11WinFakeMainWin
	a.windows().newWin = func(opts mygo.WindowOptions) mainWin {
		w := &z11WinFakeMainWin{
			opts:  opts,
			title: opts.Title,
		}
		if opts.Position != nil {
			w.bounds = mygo.Rectangle{X: opts.Position.X, Y: opts.Position.Y, Width: opts.Width, Height: opts.Height}
		}
		created = append(created, w)
		return w
	}
	return &created
}

func installFakePopoutFactory(a *App) *[]*z11WinFakeMainWin {
	return z11WinInstallFakeFactory(a)
}

func TestPopoutTabOpensFullMainWindowWithTabStripAndDeduplicates(t *testing.T) {
	a, ids := tabsApp(t, 2)
	created := z11WinInstallFakeFactory(a)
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
	if len(a.windows().apps) != 2 || len(*created) != 1 {
		t.Fatalf("apps=%d created=%d, want 2 and 1", len(a.windows().apps), len(*created))
	}
	dst := a.windows().apps[1]
	w0 := (*created)[0]
	if w0.opts.StateKey != "main-1" {
		t.Fatalf("secondary window StateKey = %q, want main-1", w0.opts.StateKey)
	}
	if w0.opts.URL != "" || w0.opts.Hidden {
		t.Fatalf("window options violated native rule: %+v", w0.opts)
	}
	if w0.showCount != 1 || w0.focusCount != 1 || w0.closed {
		t.Fatalf("secondary window state show=%d focus=%d closed=%v", w0.showCount, w0.focusCount, w0.closed)
	}
	if !dst.tabs().noHome || len(dst.tabs().list) != 1 || dst.tabs().cur != second {
		t.Fatalf("dst tabs noHome=%v list=%d cur=%v", dst.tabs().noHome, len(dst.tabs().list), dst.tabs().cur)
	}

	ttDst := newV1Tester(t, dst.rootView, 1240, 800)
	wp3bSettle(ttDst, 6)
	if _, ok := ttDst.Find("标签栏"); !ok {
		t.Fatalf("popped-out full window missing 标签栏: %v", ttDst.Texts())
	}
	if !ttDst.HasText(tabName(2)) {
		t.Fatalf("popped-out full window missing tab title %q: %v", tabName(2), ttDst.Texts())
	}

	prevFocus := w0.focusCount
	a.openTab(ids[1])
	wp3bSettle(tt, 3)
	if len(ts.list) != 1 {
		t.Fatalf("reopening attachment open in secondary window duplicated main tab: %v", tabAtts(ts))
	}
	if len(a.windows().apps) != 2 || len(*created) != 1 {
		t.Fatalf("reopening attachment created duplicate window: apps=%d created=%d", len(a.windows().apps), len(*created))
	}
	if w0.focusCount <= prevFocus || a.activeApp() != dst {
		t.Fatalf("reopening attachment did not focus existing window: focus=%d->%d active=%p want=%p", prevFocus, w0.focusCount, a.activeApp(), dst)
	}

	prevFocus = w0.focusCount
	dst.popoutTab(second)
	if len(*created) != 1 || w0.focusCount <= prevFocus {
		t.Fatalf("popoutTab on sole tab in window created=%d focus=%d->%d", len(*created), prevFocus, w0.focusCount)
	}
}

func TestCrossWindowTabMovePreservesPageAndSuppressesPluginEvents(t *testing.T) {
	a, ids := tabsApp(t, 2)
	a.startXPI()
	t.Cleanup(a.stopXPI)
	const plugID = "z11-win-events@example.com"
	boot := `
var z11ObsID = null;
var z11Events = [];
function startup() {
	z11ObsID = Zotero.Notifier.registerObserver({
		notify: function (event, type, ids) {
			if (type === "tab" || type === "file") {
				z11Events.push(event + ":" + type);
				Zotero.Prefs.set("readerEvents", z11Events.join(","));
			}
		}
	}, ["tab", "file"]);
}
function shutdown() {
	if (z11ObsID) Zotero.Notifier.unregisterObserver(z11ObsID);
}
`
	src := writeAppXPI(t, plugID, "Z11 Reader Events", boot)
	if _, err := a.xpi.Install(context.Background(), src); err != nil {
		t.Fatal(err)
	}

	created := z11WinInstallFakeFactory(a)
	ts := a.tabs()
	ttMain := newV1Tester(t, a.rootView, 1240, 800)

	a.openTab(ids[0])
	wp3bSettle(ttMain, 6)
	beforeEvents := z11WinWaitXPIPref(t, a, plugID, "readerEvents", "open:file")

	ts.list[0].r.jumpTo(4)
	wp3bSettle(ttMain, 4)
	if got := ts.list[0].r.currentPage(); got != 4 {
		t.Fatalf("page before cross-window move = %d, want 4", got)
	}

	moved := ts.list[0]
	pt := mygo.Point{X: 240, Y: 180}
	dst := a.moveTabToNewWindow(moved, &pt)
	wp3bSettle(ttMain, 4)
	if dst == nil || len(a.windows().apps) != 2 {
		t.Fatalf("moveTabToNewWindow failed: dst=%v apps=%d", dst, len(a.windows().apps))
	}
	if (*created)[0].opts.Position == nil || *(*created)[0].opts.Position != pt {
		t.Fatalf("window position = %+v, want %+v", (*created)[0].opts.Position, pt)
	}

	ttDst := newV1Tester(t, dst.rootView, 1240, 800)
	wp3bSettle(ttDst, 6)
	if got := moved.r.currentPage(); got != 4 {
		t.Fatalf("page in new window = %d, want 4", got)
	}
	moved.r.jumpTo(7)
	wp3bSettle(ttDst, 4)

	dst.moveTabToWindow(moved, a, 0)
	wp3bSettle(ttMain, 6)
	if !(*created)[0].closed || len(a.windows().apps) != 1 {
		t.Fatalf("empty secondary window should close: closed=%v apps=%d", (*created)[0].closed, len(a.windows().apps))
	}
	if len(ts.list) != 1 || ts.cur != moved || moved.r == nil || moved.r.currentPage() != 7 {
		t.Fatalf("returned tab state: list=%d cur=%v page=%v", len(ts.list), ts.cur, moved.r)
	}

	wp4aSettle(a)
	time.Sleep(80 * time.Millisecond)
	afterMoveEvents := z11WinReadXPIPref(a, plugID, "readerEvents")
	if afterMoveEvents != beforeEvents {
		t.Fatalf("cross-window move emitted plugin reader events: before=%q after=%q", beforeEvents, afterMoveEvents)
	}

	a.closeTab(moved)
	z11WinWaitXPIPref(t, a, plugID, "readerEvents", "close:tab")
}

func z11WinReadXPIPref(a *App, plugID, key string) string {
	path := filepath.Join(a.dir, "extensions", "prefs", url.PathEscape(plugID)+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	if v, ok := m["extensions.zotero."+key].(string); ok {
		return v
	}
	v, _ := m[key].(string)
	return v
}

func z11WinWaitXPIPref(t *testing.T, a *App, plugID, key, wantSub string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		wp4aSettle(a)
		if got := z11WinReadXPIPref(a, plugID, key); strings.Contains(got, wantSub) {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("xpi pref %q did not contain %q (got %q)", key, wantSub, z11WinReadXPIPref(a, plugID, key))
	return ""
}

func TestClosingPopoutWindowSavesViewStateAndClosesLastTabWindow(t *testing.T) {
	a, ids := tabsApp(t, 1)
	created := z11WinInstallFakeFactory(a)
	ts := a.tabs()
	ttMain := newV1Tester(t, a.rootView, 1240, 800)

	a.openTab(ids[0])
	wp3bSettle(ttMain, 6)
	ts.list[0].r.jumpTo(6)
	wp3bSettle(ttMain, 4)

	a.popoutTab(ts.list[0])
	wp3bSettle(ttMain, 4)
	if len(a.windows().apps) != 2 {
		t.Fatalf("apps = %d, want 2", len(a.windows().apps))
	}
	dst := a.windows().apps[1]
	ttDst := newV1Tester(t, dst.rootView, 1240, 800)
	wp3bSettle(ttDst, 6)
	dst.tabs().list[0].r.jumpTo(9)
	wp3bSettle(ttDst, 4)

	dst.requestCloseTab(dst.tabs().list[0], false)
	wp3bSettle(ttMain, 3)

	if !(*created)[0].closed || len(a.windows().apps) != 1 {
		t.Fatalf("closing last tab did not close secondary window: closed=%v apps=%d", (*created)[0].closed, len(a.windows().apps))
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

func TestTabMenuPopoutOpensFullWindowInBothLocales(t *testing.T) {
	prev := i18n.Current()
	i18n.SetLocale(i18n.ZhCN)
	t.Cleanup(func() { i18n.SetLocale(prev) })

	a, ids := tabsApp(t, 2)
	created := z11WinInstallFakeFactory(a)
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
	if len(*created) != 1 || len(a.windows().apps) != 2 || !slices.Equal(tabAtts(ts), []int64{ids[0]}) {
		t.Fatalf("menu pop-out failed: created=%d apps=%d list=%v", len(*created), len(a.windows().apps), tabAtts(ts))
	}

	if err := a.setUILanguage(i18n.EnUS); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 3)

	tabMenuOpen(t, tt, tabName(1))
	if !menuHas(t, tt, "Open in New Window") {
		t.Fatalf("en tabMenu missing pop-out item: %v", tt.Texts())
	}
	dst := a.windows().apps[1]
	ttDst := newV1Tester(t, dst.rootView, 1240, 800)
	wp3bSettle(ttDst, 4)
	if _, ok := ttDst.Find("Tab Bar"); !ok {
		t.Fatalf("en popped-out full window missing Tab Bar: %v", ttDst.Texts())
	}
}
