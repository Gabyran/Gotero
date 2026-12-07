package app

import (
	"archive/zip"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gotero/internal/sync"
)

func xpiTestApp(t *testing.T) *App {
	t.Helper()
	a := emptyApp(t)
	a.startXPI()
	t.Cleanup(a.stopXPI)
	if a.xpi == nil {
		t.Fatal("xpi manager did not start")
	}
	return a
}

func writeAppXPI(t *testing.T, id, name, bootstrap string) string {
	t.Helper()
	mf := map[string]any{
		"name":    name,
		"version": "1.0",
		"applications": map[string]any{
			"zotero": map[string]any{"id": id, "version": "1.0"},
		},
	}
	raw, err := json.Marshal(mf)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "plugin.xpi")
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
	return path
}

func installedXPIPath(dir, id string) string {
	return filepath.Join(dir, "extensions", url.PathEscape(id)+".xpi")
}

func waitPluginState(t *testing.T, a *App, want string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		wp4aSettle(a)
		for _, p := range a.xpiPlugins() {
			if p.State == want {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("插件没有进入 %s：%+v", want, a.xpiPlugins())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestXPIInstallShowsInPluginsPage(t *testing.T) {
	a := xpiTestApp(t)
	const id = "app-plugin@example.com"
	src := writeAppXPI(t, id, "应用插件", `function startup() {}`)
	if _, err := a.xpi.Install(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	tt := newV1Tester(t, a.pluginsView, 760, 1100)
	st2cSettle(tt, 2)
	if !tt.HasText("应用插件") {
		t.Fatalf("列表里没有插件名：%v", tt.Texts())
	}
	a.set.plug = xpiPluginKey(id)
	a.invalidatePluginsUI()
	drainV1UI(a)
	st2cSettle(tt, 2)
	if !tt.HasText("运行中") {
		t.Fatalf("没有显示运行中：%v", tt.Texts())
	}
	file := installedXPIPath(a.dir, id)
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("插件文件不在：%v", err)
	}

	if err := tt.Click("卸载…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("卸载 应用插件？") {
		t.Fatalf("没有确认框：%v", tt.Texts())
	}
	if err := tt.Click("卸载"); err != nil {
		t.Fatal(err)
	}
	wp4aSettle(a)
	tt.Frame()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("卸载后文件还在：%v", err)
	}
	if a.set.plug != "" {
		t.Fatalf("卸载后应该回到插件总览，plug=%q", a.set.plug)
	}
	if tt.HasText("应用插件") {
		t.Fatalf("卸载后列表里还有：%v", tt.Texts())
	}
}

func TestXPIFailedPluginShowsReason(t *testing.T) {
	a := xpiTestApp(t)
	src := writeAppXPI(t, "broken-app@example.com", "坏插件", `function startup() { throw new Error("boom"); }`)
	info, err := a.xpi.Install(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	if info.State != xpiStateFailed {
		t.Fatalf("state = %q", info.State)
	}
	tt := newV1Tester(t, a.pluginsView, 760, 1100)
	st2cSettle(tt, 2)
	if !tt.HasText("启动失败") {
		t.Fatalf("列表没有启动失败：%v", tt.Texts())
	}
	a.set.plug = xpiPluginKey("broken-app@example.com")
	a.invalidatePluginsUI()
	drainV1UI(a)
	st2cSettle(tt, 2)
	if !tt.HasText("这个插件没能启动") {
		t.Fatalf("没有提示条：%v", tt.Texts())
	}
	if !tt.HasText("boom") {
		t.Fatalf("没有错误原文：%v", tt.Texts())
	}
}

func TestXPIDisableAndEnable(t *testing.T) {
	a := xpiTestApp(t)
	const id = "toggle-app@example.com"
	src := writeAppXPI(t, id, "开关插件", `function startup() {}`)
	if _, err := a.xpi.Install(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	a.set.plug = xpiPluginKey(id)
	a.invalidatePluginsUI()
	drainV1UI(a)
	tt := newV1Tester(t, a.pluginsView, 760, 900)
	st2cSettle(tt, 2)
	if err := tt.Click("启用 开关插件"); err != nil {
		t.Fatal(err)
	}
	waitPluginState(t, a, xpiStateOff)
	tt.Frame()
	if !tt.HasText("已关闭") {
		t.Fatalf("关闭后没有已关闭：%v", tt.Texts())
	}
	state, err := os.ReadFile(filepath.Join(a.dir, "extensions", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(state), id) {
		t.Fatalf("state.json 里没有插件：%s", state)
	}

	if err := tt.Click("开启"); err != nil {
		t.Fatal(err)
	}
	waitPluginState(t, a, xpiStateRunning)
	tt.Frame()
	if !tt.HasText("运行中") {
		t.Fatalf("打开后没有运行中：%v", tt.Texts())
	}
}

func TestXPIMissingAPIBanner(t *testing.T) {
	a := xpiTestApp(t)
	src := writeAppXPI(t, "missing-app@example.com", "缺功能插件", `function startup() { Zotero.PreferencePanes.notExist; }`)
	if _, err := a.xpi.Install(context.Background(), src); err != nil {
		t.Fatal(err)
	}
	a.set.plug = xpiPluginKey("missing-app@example.com")
	a.invalidatePluginsUI()
	drainV1UI(a)
	tt := newV1Tester(t, a.pluginsView, 760, 900)
	st2cSettle(tt, 2)
	if !tt.HasText("有 1 项功能") {
		t.Fatalf("没有缺功能提示：%v", tt.Texts())
	}
	if err := tt.Click("复制详情"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); !strings.Contains(got, "Zotero.PreferencePanes.notExist") {
		t.Fatalf("剪贴板 %q", got)
	}
}

func TestXPISaveRefreshesLibrary(t *testing.T) {
	a := xpiTestApp(t)
	ctx := context.Background()
	const key = "XPITITLE1"
	if err := a.st.PutObject(ctx, testLib, sync.TypeItem, &sync.Object{
		Key: key, Version: 3, Synced: true,
		Data: map[string]any{
			"itemType": "book", "title": "原来的标题", "date": "1966",
			"creators":    []any{},
			"collections": []any{},
			"dateAdded":   "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00",
		},
	}); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	id, err := a.st.ItemIDByKey(1, key)
	if err != nil || id == 0 {
		t.Fatalf("item id = %d, %v", id, err)
	}
	idx := -1
	for i, row := range a.sig().items.Peek() {
		if row.ID == id {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("列表里没有条目：%v", a.sig().items.Peek())
	}
	a.selectItem(idx)

	bootstrap := `function startup() { var item = Zotero.Items.get(` + strconv.Itoa(int(id)) + `); item.setField("title", "插件改过的标题"); item.saveTx(); }`
	src := writeAppXPI(t, "save-app@example.com", "保存插件", bootstrap)
	if _, err := a.xpi.Install(ctx, src); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		wp4aSettle(a)
		for _, row := range a.sig().items.Peek() {
			if row.ID == id && row.Title == "插件改过的标题" {
				if a.sig().selID.Peek() != id {
					t.Fatalf("选中项变成了 %d", a.sig().selID.Peek())
				}
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("列表没有刷新：%v", a.sig().items.Peek())
		}
		time.Sleep(5 * time.Millisecond)
	}
}
