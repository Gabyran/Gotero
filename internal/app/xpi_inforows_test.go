package app

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

const xinfoPluginID = "info-rows@test"

const xinfoPluginJS = `
function startup() {
  globalThis.vals = globalThis.vals || {};
  Zotero.ItemPaneManager.registerInfoRow({
    rowID: "res",
    pluginID: "info-rows@test",
    label: "阅读状态",
    position: "b",
    editable: true,
    onGetData: function (opts) {
      if (!opts.item) return "";
      return globalThis.vals[opts.item.id] || "在读";
    },
    onSetData: function (opts) {
      globalThis.vals[opts.item.id] = opts.value;
    }
  });
  Zotero.ItemPaneManager.registerInfoRow({
    rowID: "jcr",
    pluginID: "info-rows@test",
    label: "JCR 分区",
    position: "a",
    onGetData: function (opts) {
      if (!opts.item) return "";
      globalThis.calls = (globalThis.calls || 0) + 1;
      return "JCR" + opts.item.id + "#" + globalThis.calls;
    }
  });
  Zotero.ItemPaneManager.registerInfoRow({
    rowID: "blank",
    pluginID: "info-rows@test",
    label: "空行",
    position: "a",
    onGetData: function () { return ""; }
  });
  Zotero.ItemPaneManager.registerInfoRow({
    rowID: "boom",
    pluginID: "info-rows@test",
    label: "会失败",
    position: "c",
    editable: true,
    onGetData: function () { return "原值"; },
    onSetData: function () { throw new Error("不许改"); }
  });
}
function shutdown() {}
`

func xinfoApp(t *testing.T) *App {
	t.Helper()
	a := testApp(t)
	a.startXPI()
	t.Cleanup(a.stopXPI)
	if a.xpi == nil {
		t.Fatal("xpi manager did not start")
	}
	src := writeAppXPI(t, xinfoPluginID, "信息行插件", xinfoPluginJS)
	if _, err := a.xpi.Install(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	waitPluginState(t, a, xpiStateRunning)
	return a
}

func xinfoDetail(t *testing.T, a *App, idx int) *store.Detail {
	t.Helper()
	items := a.sig().items.Peek()
	if idx >= len(items) {
		t.Fatalf("need %d items, have %d", idx+1, len(items))
	}
	d, err := a.st.Detail(items[idx].ID)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func xinfoView(a *App) func() {
	return func() {
		a.pluginInfoRows(themeSnap(ui.Current()))
	}
}

func xinfoRender(tt *ui.Tester, a *App) {
	tt.Frame()
	wp4aSettle(a)
	tt.Frame()
}

func xinfoID(id int64) string {
	return strconv.FormatInt(id, 10)
}

func xinfoIndex(texts []string, want string) int {
	for i, s := range texts {
		if s == want {
			return i
		}
	}
	return -1
}

func TestXInfoRowsRenderSortedAndFetchedOnce(t *testing.T) {
	a := xinfoApp(t)
	d := xinfoDetail(t, a, 0)
	a.sig().detail.Set(d)
	tt := newV1Tester(t, xinfoView(a), 480, 320)
	xinfoRender(tt, a)
	texts := tt.Texts()
	if !tt.HasText("JCR 分区") || !tt.HasText("JCR"+xinfoID(d.ID)+"#1") {
		t.Fatalf("没有 JCR 行：%v", texts)
	}
	if !tt.HasText("阅读状态") || !tt.HasText("会失败") {
		t.Fatalf("没有可编辑行：%v", texts)
	}
	if tt.HasText("空行") {
		t.Fatalf("空值只读行被画了出来：%v", texts)
	}
	jcr, res := xinfoIndex(texts, "JCR 分区"), xinfoIndex(texts, "阅读状态")
	if jcr < 0 || res < 0 || jcr > res {
		t.Fatalf("Position 排序不对：%v", texts)
	}
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	wp4aSettle(a)
	tt.Frame()
	if !tt.HasText("JCR"+xinfoID(d.ID)+"#1") || tt.HasText("JCR"+xinfoID(d.ID)+"#2") {
		t.Fatalf("同一条目被重复拉取：%v", tt.Texts())
	}
	if a.xpiInfo.loading[d.ID] {
		t.Fatal("拉取结束后还挂着拉取中")
	}
}

func TestXInfoRowsSwitchItemDoesNotLeak(t *testing.T) {
	a := xinfoApp(t)
	d1, d2 := xinfoDetail(t, a, 0), xinfoDetail(t, a, 1)
	a.sig().detail.Set(d1)
	tt := newV1Tester(t, xinfoView(a), 480, 320)
	xinfoRender(tt, a)
	if !tt.HasText("JCR" + xinfoID(d1.ID) + "#1") {
		t.Fatalf("第一个条目没有行：%v", tt.Texts())
	}
	a.sig().detail.Set(d2)
	tt.Frame()
	if tt.HasText("JCR" + xinfoID(d1.ID)) {
		t.Fatalf("旧条目的行还在：%v", tt.Texts())
	}
	wp4aSettle(a)
	tt.Frame()
	if !tt.HasText("JCR" + xinfoID(d2.ID) + "#2") {
		t.Fatalf("新条目没有行：%v", tt.Texts())
	}
	if tt.HasText("JCR" + xinfoID(d1.ID)) {
		t.Fatalf("旧条目的行串到新条目：%v", tt.Texts())
	}
}

func TestXInfoRowsInvalidateRefetches(t *testing.T) {
	a := xinfoApp(t)
	d := xinfoDetail(t, a, 0)
	a.sig().detail.Set(d)
	tt := newV1Tester(t, xinfoView(a), 480, 320)
	xinfoRender(tt, a)
	if !tt.HasText("JCR" + xinfoID(d.ID) + "#1") {
		t.Fatalf("第一次没有拉取：%v", tt.Texts())
	}
	a.invalidatePluginInfo([]int64{d.ID})
	if _, ok := a.xpiInfo.rows[d.ID]; ok {
		t.Fatal("失效后缓存还在")
	}
	xinfoRender(tt, a)
	if !tt.HasText("JCR" + xinfoID(d.ID) + "#2") {
		t.Fatalf("失效后没有重拉：%v", tt.Texts())
	}
}

func TestXInfoRowsUnchangedCommitSkipsSave(t *testing.T) {
	a := xinfoApp(t)
	d := xinfoDetail(t, a, 0)
	a.sig().detail.Set(d)
	tt := newV1Tester(t, xinfoView(a), 480, 320)
	xinfoRender(tt, a)
	key := xpiInfoKey(xinfoPluginID, "res", d.ID)
	if a.xpiInfo.edits[key] == nil {
		t.Fatal("可编辑行没有本地值")
	}
	a.pluginInfoCommit(key)
	wp4aSettle(a)
	if a.status != "" {
		t.Fatalf("值没变却调了 SetInfoRow：%q", a.status)
	}
}

func TestXInfoRowsCommitSavesAndRefetches(t *testing.T) {
	a := xinfoApp(t)
	d := xinfoDetail(t, a, 0)
	a.sig().detail.Set(d)
	tt := newV1Tester(t, xinfoView(a), 480, 320)
	xinfoRender(tt, a)
	key := xpiInfoKey(xinfoPluginID, "res", d.ID)
	a.xpiInfo.edits[key].Set("已读")
	a.pluginInfoCommit(key)
	wp4aSettle(a)
	if a.status != "" {
		t.Fatalf("保存成功却报了状态：%q", a.status)
	}
	xinfoRender(tt, a)
	got, ok := a.xpiInfo.edits[key]
	if !ok || got == nil || got.Peek() != "已读" {
		t.Fatalf("保存后没有重拉，本地值 = %v", got)
	}
}

func TestXInfoRowsSaveFailureRestoresValue(t *testing.T) {
	a := xinfoApp(t)
	d := xinfoDetail(t, a, 0)
	a.sig().detail.Set(d)
	tt := newV1Tester(t, xinfoView(a), 480, 320)
	xinfoRender(tt, a)
	key := xpiInfoKey(xinfoPluginID, "boom", d.ID)
	if a.xpiInfo.edits[key] == nil {
		t.Fatal("可编辑行没有本地值")
	}
	a.xpiInfo.edits[key].Set("改坏")
	a.pluginInfoCommit(key)
	wp4aSettle(a)
	if !strings.Contains(a.status, "插件保存失败：") {
		t.Fatalf("没有失败状态：%q", a.status)
	}
	if got := a.xpiInfo.edits[key].Peek(); got != "原值" {
		t.Fatalf("失败后本地值 = %q", got)
	}
	a.status = ""
	xinfoRender(tt, a)
	if got := a.xpiInfo.edits[key].Peek(); got != "原值" {
		t.Fatalf("重绘后本地值 = %q", got)
	}
	if !tt.HasText("会失败") {
		t.Fatalf("失败后行不见了：%v", tt.Texts())
	}
}
