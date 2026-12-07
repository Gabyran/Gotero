package app

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/xpi"
)

func xsetFlushUI(a *App) {
	a.imp.mu.Lock()
	q := a.imp.queue
	a.imp.queue = nil
	a.imp.mu.Unlock()
	for _, f := range q {
		f()
	}
}

func xsetWait(a *App, t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		xsetFlushUI(a)
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等待超时")
}

func xsetOpenedSections(a *App) int {
	n := 0
	for _, sv := range a.xpiViews.svies {
		sv.mu.Lock()
		if sv.opened {
			n++
		}
		sv.mu.Unlock()
	}
	return n
}

func TestXsetNoPanesHidesSettingsButton(t *testing.T) {
	a := testApp(t)
	p := xpi.PluginInfo{ID: "plain@test", Name: "Plain", State: xpiStateRunning}
	tt := newV1Tester(t, func() {
		ui.Row().Children(func() { a.pluginSettingsButton(p) })
	}, 320, 120)
	tt.Frame()
	if _, ok := tt.Find("插件设置…"); ok {
		t.Fatal("没 pane 时不该画插件设置按钮")
	}
	a.xpiViews.panes = map[string][]xpi.PrefPaneInfo{
		"plain@test": {{ID: "prefs", Label: "常规", PluginID: "plain@test", PluginName: "Plain"}},
	}
	a.xsetRepaint()
	tt.Frame()
	if _, ok := tt.Find("插件设置…"); !ok {
		t.Fatal("有 pane 时应该画插件设置按钮")
	}
}

func TestXsetRepeatedOpenSharesSectionHost(t *testing.T) {
	a := testApp(t)
	a.sig().detail.Set(&store.Detail{ID: 7})
	var calls atomic.Int32
	a.xpiViews.openSectionFn = func(ctx context.Context, pluginID, paneID string, itemID int64) (*xpi.View, error) {
		calls.Add(1)
		return &xpi.View{}, nil
	}
	sec := xpi.SectionInfo{PluginID: "p@test", PaneID: "panel", Label: "翻译"}
	sv1 := a.xsetSectionHost(sec)
	sv2 := a.xsetSectionHost(sec)
	if sv1 == nil || sv1 != sv2 {
		t.Fatalf("同一分区应该只有一个 host：%p %p", sv1, sv2)
	}
	xsetWait(a, t, func() bool { return xsetOpenedSections(a) == 1 })
	if got := calls.Load(); got != 1 {
		t.Fatalf("OpenSection 调用 %d 次，想要 1 次", got)
	}
	if len(a.xpiViews.svies) != 1 {
		t.Fatalf("分区缓存 %d 项，想要 1 项", len(a.xpiViews.svies))
	}
}

func TestXsetRepeatedPaneOpenSharesHost(t *testing.T) {
	a := testApp(t)
	var calls atomic.Int32
	a.xpiViews.openPaneFn = func(ctx context.Context, pluginID, paneID string) (*xpi.View, error) {
		calls.Add(1)
		return &xpi.View{}, nil
	}
	a.xpiViews.panes = map[string][]xpi.PrefPaneInfo{
		"p@test": {{ID: "prefs", Label: "常规", PluginID: "p@test"}},
	}
	pv1 := a.xsetPaneHost("p@test")
	pv2 := a.xsetPaneHost("p@test")
	if pv1 == nil || pv1 != pv2 {
		t.Fatalf("同一插件应该只有一个 pane host：%p %p", pv1, pv2)
	}
	xsetWait(a, t, func() bool { return pv1 != nil && !pv1.loading })
	if got := calls.Load(); got != 1 {
		t.Fatalf("OpenPane 调用 %d 次，想要 1 次", got)
	}
}

func TestXsetCollapsedSectionDoesNotOpen(t *testing.T) {
	a := testApp(t)
	a.sig().detail.Set(&store.Detail{ID: 7})
	var calls atomic.Int32
	a.xpiViews.openSectionFn = func(ctx context.Context, pluginID, paneID string, itemID int64) (*xpi.View, error) {
		calls.Add(1)
		return &xpi.View{}, nil
	}
	sec := xpi.SectionInfo{PluginID: "p@test", PaneID: "panel", Label: "翻译"}
	if sv := a.xsetSectionHostIf(sec, false); sv != nil {
		t.Fatal("折叠的分区不该建 host")
	}
	xsetFlushUI(a)
	time.Sleep(20 * time.Millisecond)
	xsetFlushUI(a)
	if got := calls.Load(); got != 0 {
		t.Fatalf("折叠的分区调了 %d 次 OpenSection", got)
	}
	if len(a.xpiViews.svies) != 0 {
		t.Fatalf("折叠的分区留了 %d 个 host", len(a.xpiViews.svies))
	}
}

func TestXsetItemSwitchKeepsOnlyLatest(t *testing.T) {
	a := testApp(t)
	got := make(chan int64, 8)
	release := make(chan struct{}, 8)
	a.xpiViews.setItemFn = func(ctx context.Context, v *xpi.View, itemID int64) error {
		got <- itemID
		<-release
		return nil
	}
	sv := &xpiSectionView{opened: true, view: &xpi.View{}, sent: 0}
	a.xpiViews.svies = map[string]*xpiSectionView{"p@test.panel": sv}
	a.xsetPushItem(sv, 1)
	select {
	case id := <-got:
		if id != 1 {
			t.Fatalf("第一次 SetItem = %d，想要 1", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("第一次 SetItem 没发出去")
	}
	a.xsetPushItem(sv, 2)
	a.xsetPushItem(sv, 3)
	release <- struct{}{}
	select {
	case id := <-got:
		if id != 3 {
			t.Fatalf("第二次 SetItem = %d，想要 3", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("最后的 SetItem 没发出去")
	}
	release <- struct{}{}
	xsetWait(a, t, func() bool {
		sv.mu.Lock()
		defer sv.mu.Unlock()
		return !sv.busy
	})
	select {
	case id := <-got:
		t.Fatalf("多发了 SetItem %d", id)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestXsetPluginVanishedClosesHosts(t *testing.T) {
	a := testApp(t)
	a.sig().detail.Set(&store.Detail{ID: 7})
	a.xpiViews.openSectionFn = func(ctx context.Context, pluginID, paneID string, itemID int64) (*xpi.View, error) {
		return &xpi.View{}, nil
	}
	a.xpiViews.openPaneFn = func(ctx context.Context, pluginID, paneID string) (*xpi.View, error) {
		return &xpi.View{}, nil
	}
	a.xpiViews.panes = map[string][]xpi.PrefPaneInfo{
		"p@test": {{ID: "prefs", Label: "常规", PluginID: "p@test"}},
	}
	sec := xpi.SectionInfo{PluginID: "p@test", PaneID: "panel", Label: "翻译"}
	sv := a.xsetSectionHost(sec)
	pv := a.xsetPaneHost("p@test")
	xsetWait(a, t, func() bool { return xsetOpenedSections(a) == 1 && pv != nil && !pv.loading })
	a.xsetApply(nil, nil)
	if !sv.closed {
		t.Fatal("插件消失后分区 host 没关")
	}
	if !pv.closed {
		t.Fatal("插件消失后 pane host 没关")
	}
	if len(a.xpiViews.svies) != 0 || len(a.xpiViews.pviews) != 0 {
		t.Fatalf("缓存没清干净：%d %d", len(a.xpiViews.svies), len(a.xpiViews.pviews))
	}
}

func TestXsetSectionOpenPrefPersists(t *testing.T) {
	a := testApp(t)
	key := "p@test.panel"
	if !a.xsetSectionOpen(key) {
		t.Fatal("默认应该展开")
	}
	if got := a.st.Pref(xsetSectionPref(key), "unset"); got != "unset" {
		t.Fatalf("读默认值时写了偏好：%q", got)
	}
	a.xsetSetSectionOpen(key, true)
	if got := a.st.Pref(xsetSectionPref(key), "unset"); got != "unset" {
		t.Fatalf("没变化时写了偏好：%q", got)
	}
	a.xsetSetSectionOpen(key, false)
	if got := a.st.Pref(xsetSectionPref(key), "unset"); got != "false" {
		t.Fatalf("偏好 = %q，想要 false", got)
	}
	if a.xsetSectionOpen(key) {
		t.Fatal("折叠后应该读到 false")
	}
	a.xpiViews.expanded = nil
	if a.xsetSectionOpen(key) {
		t.Fatal("缓存清掉后应从偏好读到 false")
	}
	a.xsetSetSectionOpen(key, true)
	a.xpiViews.expanded = nil
	if !a.xsetSectionOpen(key) {
		t.Fatal("重新展开后应从偏好读到 true")
	}
}

func TestXsetClosePluginViewsIdempotent(t *testing.T) {
	a := testApp(t)
	a.sig().detail.Set(&store.Detail{ID: 7})
	a.xpiViews.openSectionFn = func(ctx context.Context, pluginID, paneID string, itemID int64) (*xpi.View, error) {
		return &xpi.View{}, nil
	}
	sv := a.xsetSectionHost(xpi.SectionInfo{PluginID: "p@test", PaneID: "panel", Label: "翻译"})
	xsetWait(a, t, func() bool { return xsetOpenedSections(a) == 1 })
	a.closePluginViews()
	a.closePluginViews()
	if !sv.closed {
		t.Fatal("关闭后分区 host 没关")
	}
	if len(a.xpiViews.svies) != 0 || len(a.xpiViews.pviews) != 0 || len(a.xpiViews.wins) != 0 {
		t.Fatal("关闭后缓存没清干净")
	}
}

func xsetWriteXPI(t *testing.T, path, id, name, bootstrap string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"name":    name,
		"version": "1.0",
		"applications": map[string]any{
			"zotero": map[string]any{"id": id, "version": "1.0"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, entry := range []struct{ name, body string }{
		{"manifest.json", string(raw)},
		{"bootstrap.js", bootstrap},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestXsetRefreshLoadsPluginPanes(t *testing.T) {
	a := testApp(t)
	m, err := xpi.NewManager(t.TempDir(), xpi.NewStoreLibrary(a.st, 0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.Close(ctx)
	})
	a.xpi = m
	src := filepath.Join(t.TempDir(), "xset.xpi")
	xsetWriteXPI(t, src, "xset@test", "Xset 插件", `function startup() {
  Zotero.PreferencePanes.register({ pluginID: "xset@test", id: "prefs", src: "content/options.xhtml", label: "常规" });
  Zotero.ItemPaneManager.registerSection({ paneID: "panel", pluginID: "xset@test", header: { l10nID: "h" }, bodyXHTML: "<div id='root'>hi</div>" });
}
function shutdown() {}
`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := m.Install(ctx, src); err != nil {
		t.Fatal(err)
	}
	a.refreshPluginSections()
	xsetWait(a, t, func() bool {
		return len(a.xpiViews.sections) == 1 && len(a.xpiViews.panes["xset@test"]) == 1
	})
	sec := a.xpiViews.sections[0]
	if sec.PluginID != "xset@test" || sec.PaneID != "panel" {
		t.Fatalf("分区 = %+v", sec)
	}
	if pane := a.xpiViews.panes["xset@test"][0]; pane.ID != "prefs" || pane.PluginName != "Xset 插件" {
		t.Fatalf("pane = %+v", pane)
	}
	a.closePluginViews()
	a.xpi = nil
	a.refreshPluginSections()
	if len(a.xpiViews.sections) != 0 || len(a.xpiViews.panes) != 0 {
		t.Fatal("引擎没了应该清空缓存")
	}
}
