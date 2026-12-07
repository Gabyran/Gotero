package app

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/xpi"
)

type xmenusCall struct {
	target string
	sel    xpi.Selection
}

type xmenusInvoke struct {
	pluginID string
	nodeID   string
	sel      xpi.Selection
}

type xmenusEngine struct {
	mu      sync.Mutex
	menus   map[string][]xpi.PluginMenu
	calls   []xmenusCall
	invoked []xmenusInvoke
	block   chan struct{}
	err     error
}

func (e *xmenusEngine) Menus(ctx context.Context, target string, sel xpi.Selection) []xpi.PluginMenu {
	e.mu.Lock()
	e.calls = append(e.calls, xmenusCall{target: target, sel: sel})
	menus := e.menus[target]
	block := e.block
	e.mu.Unlock()
	if block != nil {
		<-block
	}
	return menus
}

func (e *xmenusEngine) InvokeMenu(ctx context.Context, pluginID, nodeID string, sel xpi.Selection) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.invoked = append(e.invoked, xmenusInvoke{pluginID: pluginID, nodeID: nodeID, sel: sel})
	return e.err
}

func (e *xmenusEngine) callCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.calls)
}

func (e *xmenusEngine) callsByKey() map[string]int {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]int{}
	for _, c := range e.calls {
		out[xpiMenuKey(c.target, c.sel)]++
	}
	return out
}

func (e *xmenusEngine) callsByKeyFor(target string) map[string]int {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]int{}
	for _, c := range e.calls {
		if c.target == target {
			out[xpiMenuKey(c.target, c.sel)]++
		}
	}
	return out
}

func (e *xmenusEngine) targetCalls(target string) int {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := 0
	for _, c := range e.calls {
		if c.target == target {
			n++
		}
	}
	return n
}

func (e *xmenusEngine) invocations() []xmenusInvoke {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]xmenusInvoke(nil), e.invoked...)
}

func (e *xmenusEngine) setMenus(menus map[string][]xpi.PluginMenu) {
	e.mu.Lock()
	e.menus = menus
	e.mu.Unlock()
}

func (e *xmenusEngine) setBlock(block chan struct{}) {
	e.mu.Lock()
	e.block = block
	e.mu.Unlock()
}

func xmenusApp(t *testing.T, engine xpiMenuEngine) *App {
	t.Helper()
	a := testApp(t)
	m, err := xpi.NewManager(filepath.Join(t.TempDir(), "extensions"), nil)
	if err != nil {
		t.Fatal(err)
	}
	a.xpi = m
	a.xpiMenu.engine = engine
	t.Cleanup(a.stopPluginBarTimer)
	return a
}

func xmenusPlugMenus(nodes ...xpi.MenuNode) []xpi.PluginMenu {
	return []xpi.PluginMenu{{PluginID: "plug@test", PluginName: "Plug", Nodes: nodes}}
}

func xmenusItem(label, id string) xpi.MenuNode {
	return xpi.MenuNode{ID: id, Type: "item", Label: label}
}

func xmenusWait(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("等待超时")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func xmenusWaitCalls(t *testing.T, engine *xmenusEngine, want int) {
	t.Helper()
	xmenusWait(t, func() bool { return engine.callCount() >= want })
	if got := engine.callCount(); got != want {
		t.Fatalf("请求了 %d 次，想要 %d 次", got, want)
	}
}

func xmenusWaitTargetCalls(t *testing.T, engine *xmenusEngine, target string, want int) {
	t.Helper()
	xmenusWait(t, func() bool { return engine.targetCalls(target) >= want })
	if got := engine.targetCalls(target); got != want {
		t.Fatalf("目标 %s 请求了 %d 次，想要 %d 次", target, got, want)
	}
}

func TestXmenusItemMenuRequestsOncePerKey(t *testing.T) {
	engine := &xmenusEngine{menus: map[string][]xpi.PluginMenu{"item": xmenusPlugMenus(xmenusItem("插件甲", "n1"))}}
	a := xmenusApp(t, engine)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1240, 780)
	tt.Frame()
	row := a.sig().items.Peek()[0]
	if err := tt.RightClick(row.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	xmenusWaitTargetCalls(t, engine, "item", 1)
	before := engine.callsByKeyFor("item")
	if len(before) == 0 {
		t.Fatal("菜单没有请求插件项")
	}
	for key, n := range before {
		if n != 1 {
			t.Fatalf("同一个键请求了 %d 次，想要 1 次：%s", n, key)
		}
	}
	wp4aSettle(a)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.RightClick(row.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("插件甲") {
		t.Fatalf("菜单里没有插件项：%v", tt.Texts())
	}
	tt.Frame()
	tt.Frame()
	for key, n := range engine.callsByKeyFor("item") {
		if n != before[key] {
			t.Fatalf("拿到结果后又请求了 %d 次（之前 %d 次）：%s", n, before[key], key)
		}
	}
}

func TestXmenusStaleResultStaysUntilRefresh(t *testing.T) {
	engine := &xmenusEngine{menus: map[string][]xpi.PluginMenu{"item": xmenusPlugMenus(xmenusItem("新插件项", "n2"))}}
	a := xmenusApp(t, engine)
	row := a.sig().items.Peek()[0]
	sel := xpi.Selection{ItemIDs: a.targetIDs(row.ID), LibraryID: 1}
	a.xpiMenu.mu.Lock()
	a.xpiMenu.entries = map[string]*xpiMenuEntry{xpiMenuKey("item", sel): {
		menus: xmenusPlugMenus(xmenusItem("旧插件项", "n1")),
		at:    time.Now().Add(-3 * time.Second),
	}}
	a.xpiMenu.mu.Unlock()
	engine.setBlock(make(chan struct{}))
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick(row.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("旧插件项") {
		t.Fatalf("过期结果没有继续显示：%v", tt.Texts())
	}
	if tt.HasText("新插件项") {
		t.Fatal("新结果提前出现")
	}
	xmenusWaitTargetCalls(t, engine, "item", 1)
	tt.Frame()
	tt.Frame()
	if got := engine.targetCalls("item"); got != 1 {
		t.Fatalf("过期后重复请求了 %d 次", got)
	}
	close(engine.block)
	wp4aSettle(a)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.RightClick(row.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("新插件项") {
		t.Fatalf("新结果没有替换旧结果：%v", tt.Texts())
	}
}

func xmenusLabels(items []*mygo.MenuItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		if it.Type == mygo.MenuItemSeparator {
			out = append(out, "-")
			continue
		}
		out = append(out, it.Label)
	}
	return out
}

func TestXmenusBarNodesCleanUp(t *testing.T) {
	nodes := []xpi.MenuNode{
		{Type: "separator"},
		xmenusItem("甲", "a"),
		{Type: "separator"},
		{Type: "separator"},
		{ID: "h", Type: "item", Label: "隐藏", Hidden: true},
		{ID: "e", Type: "item", Label: ""},
		{ID: "s0", Type: "submenu", Label: "空子菜单", Children: []xpi.MenuNode{
			{ID: "x", Type: "item", Label: "子", Hidden: true},
		}},
		{ID: "b", Type: "item", Label: "乙", Disabled: true, Checked: true},
		{ID: "s1", Type: "submenu", Label: "更多", Children: []xpi.MenuNode{
			{Type: "separator"},
			xmenusItem("子项", "c"),
		}},
		{Type: "separator"},
	}
	engine := &xmenusEngine{menus: map[string][]xpi.PluginMenu{"file": xmenusPlugMenus(nodes...)}}
	a := xmenusApp(t, engine)
	a.refreshPluginBar()
	xmenusWaitCalls(t, engine, len(xpiBarTargets))
	wp4aSettle(a)
	items := a.pluginBarItems("file")
	if got, want := xmenusLabels(items), []string{"-", "甲", "-", "乙", "更多"}; !slices.Equal(got, want) {
		t.Fatalf("菜单栏项 %v，想要 %v", got, want)
	}
	if !items[3].Disabled || items[3].Type != mygo.MenuItemCheckbox || !items[3].Checked {
		t.Fatalf("乙 的禁用和勾选不对：%+v", items[3])
	}
	if got, want := xmenusLabels(items[4].Submenu), []string{"子项"}; !slices.Equal(got, want) {
		t.Fatalf("子菜单 %v，想要 %v", got, want)
	}
	if got := xmenusLabels(a.pluginBarItems("tools")); len(got) != 0 {
		t.Fatalf("没有节点的工具菜单栏给出了 %v", got)
	}
}

func TestXmenusItemMenuClickInvokesSelection(t *testing.T) {
	engine := &xmenusEngine{menus: map[string][]xpi.PluginMenu{"item": xmenusPlugMenus(xmenusItem("插件甲", "n1"))}}
	a := xmenusApp(t, engine)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1240, 780)
	tt.Frame()
	row := a.sig().items.Peek()[0]
	if err := tt.RightClick(row.Title); err != nil {
		t.Fatal(err)
	}
	wp4aSettle(a)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.RightClick(row.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("插件甲") {
		t.Fatalf("菜单里没有插件项：%v", tt.Texts())
	}
	if err := tt.Click("插件甲"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	wp4aSettle(a)
	tt.Frame()
	got := engine.invocations()
	if len(got) != 1 {
		t.Fatalf("调用了 %d 次，想要 1 次", len(got))
	}
	if got[0].pluginID != "plug@test" || got[0].nodeID != "n1" {
		t.Fatalf("调用参数 %+v", got[0])
	}
	if !slices.Equal(got[0].sel.ItemIDs, []int64{row.ID}) || got[0].sel.LibraryID != 1 {
		t.Fatalf("选中项 %+v", got[0].sel)
	}
}

func TestXmenusBarRebuildsOnlyOnChange(t *testing.T) {
	if len(testApp(t).helpMenuItems()) < 2 {
		needsWP(t, "WP-4b", "helpMenuItems")
	}
	engine := &xmenusEngine{menus: map[string][]xpi.PluginMenu{"file": xmenusPlugMenus(xmenusItem("插件文件", "f1"))}}
	a := xmenusApp(t, engine)
	a.refreshPluginBar()
	a.refreshPluginBar()
	xmenusWaitCalls(t, engine, len(xpiBarTargets))
	wp4aSettle(a)
	first := a.menuBar
	if first == nil {
		t.Fatal("菜单栏没有重建")
	}
	var file *mygo.MenuItem
	for _, it := range first.Items() {
		if it.Label == "文件" {
			file = it
		}
	}
	if file == nil {
		t.Fatal("菜单栏里没有文件菜单")
	}
	if !slices.Contains(xmenusLabels(file.Submenu), "插件文件") {
		t.Fatalf("文件菜单 %v", xmenusLabels(file.Submenu))
	}
	a.refreshPluginBar()
	xmenusWaitCalls(t, engine, 2*len(xpiBarTargets))
	wp4aSettle(a)
	if a.menuBar != first {
		t.Fatal("没有变化却重建了菜单栏")
	}
	engine.setMenus(map[string][]xpi.PluginMenu{"file": xmenusPlugMenus(xmenusItem("另一个", "f2"))})
	a.refreshPluginBar()
	xmenusWaitCalls(t, engine, 3*len(xpiBarTargets))
	wp4aSettle(a)
	if a.menuBar == first {
		t.Fatal("插件菜单变了却没有重建菜单栏")
	}
}

func TestXmenusNilManagerSkips(t *testing.T) {
	a := testApp(t)
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick(a.sig().items.Peek()[0].Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.pluginBarItems("file"); got != nil {
		t.Fatalf("没有插件管理器却给出菜单栏项 %v", xmenusLabels(got))
	}
	a.refreshPluginBar()
	a.xpiMenu.mu.Lock()
	timer := a.xpiMenu.barTimer
	a.xpiMenu.mu.Unlock()
	if timer != nil {
		t.Fatal("没有插件管理器却安排了刷新")
	}
}

const xmenusBootstrap = `function install(){} function shutdown(){} function uninstall(){}
function startup() {
  Zotero.MenuManager.registerMenu({
    menuID: "xmenus-item",
    pluginID: "xmenus@test",
    target: "main/library/item",
    menus: [
      { menuType: "menuitem", label: "插件记一" },
      { menuType: "menuitem", label: "插件藏", onShowing: function (event, context) { context.setVisible(false); } },
      { menuType: "submenu", label: "插件子菜单", menus: [ { menuType: "menuitem", label: "插件子项" } ] }
    ]
  });
}`

func TestXmenusItemMenuFromPlugin(t *testing.T) {
	a := xpiTestApp(t)
	src := writeAppXPI(t, "xmenus@test", "菜单插件", xmenusBootstrap)
	if _, err := a.xpi.Install(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	waitPluginState(t, a, xpiStateRunning)
	putBook(t, a, "插件菜单的书", "艾柯", "1999")
	tt := newV1Tester(t, func() { a.bindKeyShortcuts(); a.mainTestView() }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("插件菜单的书"); err != nil {
		t.Fatal(err)
	}
	wp4aSettle(a)
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.RightClick("插件菜单的书"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("插件记一") {
		t.Fatalf("菜单里没有插件项：%v", tt.Texts())
	}
	if tt.HasText("插件藏") {
		t.Fatal("隐藏的插件项出现了")
	}
	if err := tt.Click("插件子菜单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("插件子项") {
		t.Fatalf("插件子菜单没有展开：%v", tt.Texts())
	}
}
