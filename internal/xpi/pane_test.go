package xpi

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func writeXPIFiles(t *testing.T, path, id, name, bootstrap string, files map[string]string) {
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
		t.Fatalf("marshal manifest: %v", err)
	}
	entries := map[string]string{"manifest.json": string(raw), "bootstrap.js": bootstrap}
	for name, body := range files {
		entries[name] = body
	}
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create xpi: %v", err)
	}
	zw := zip.NewWriter(f)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(entries[name])); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
}

func newPaneManager(t *testing.T, items ...*ItemData) *Manager {
	t.Helper()
	m, err := NewManager(t.TempDir(), newMemLibrary(items...))
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		m.Close(ctx)
	})
	return m
}

func installTestPlugin(t *testing.T, m *Manager, id, name, bootstrap string, files map[string]string) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "p.xpi")
	if len(files) == 0 {
		writeXPI(t, src, id, name, bootstrap)
	} else {
		writeXPIFiles(t, src, id, name, bootstrap, files)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	info, err := m.Install(ctx, src)
	if err != nil {
		t.Fatalf("install %s: %v", id, err)
	}
	if info.State != stateRunning {
		t.Fatalf("plugin %s state = %+v", id, info)
	}
}

func waitEval(t *testing.T, p *Plugin, code, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	last := ""
	for time.Now().Before(deadline) {
		last = evalString(t, p, code)
		if last == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("%s = %q, want %q", code, last, want)
}

func waitLog(t *testing.T, p *Plugin, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	var logs []string
	for time.Now().Before(deadline) {
		logs = p.Logs()
		for _, line := range logs {
			if strings.Contains(line, want) {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("log %q not found in %v", want, logs)
}

func runningPlugin(t *testing.T, m *Manager, id string) *Plugin {
	t.Helper()
	p, ok := m.Plugin(id)
	if !ok || p == nil {
		t.Fatalf("plugin %s not running", id)
	}
	return p
}

func TestColumnsListFields(t *testing.T) {
	m := newPaneManager(t, &ItemData{
		ID: 1, Key: "AAAA0001", LibraryID: 1, ItemType: "journalArticle",
		Fields: map[string]string{"title": "One"},
	})
	installTestPlugin(t, m, "pane@test", "Pane Test", `
function startup() {
  Zotero.ItemTreeManager.registerColumn({
    dataKey: "score",
    label: "插件-分数",
    pluginID: "custom@test",
    width: 88,
    fixedWidth: true,
    noSort: true,
    zoteroPersist: ["width", "hidden"],
    dataProvider: function (item) { return "s" + item.id; }
  });
  Zotero.ItemTreeManager.registerColumns([
    { dataKey: "extra", label: { l10nID: "pane-extra" }, dataProvider: function (item) { return "x" + item.id; } }
  ]);
  Zotero.ItemTreeManager.registerColumn([
    { dataKey: "arr", label: "数组", dataProvider: function () { return "a"; } }
  ]);
  Zotero.ItemTreeManager.registerColumn({
    dataKey: "rendered",
    label: "渲染",
    renderCell: function (index, data, column, isFirstColumn, doc) {
      var span = doc.createElement("span");
      span.textContent = "R" + index;
      return span;
    }
  });
}
function shutdown() {}
`, map[string]string{"locale/zh-CN/pane.ftl": "pane-extra = 额外\n"})

	cols := m.Columns()
	if len(cols) != 4 {
		t.Fatalf("columns = %+v", cols)
	}
	first := cols[0]
	if first.DataKey != "score" || first.Label != "插件-分数" || first.PluginID != "custom@test" {
		t.Errorf("first = %+v", first)
	}
	if first.PluginName != "Pane Test" {
		t.Errorf("plugin name = %q", first.PluginName)
	}
	if first.Width != 88 || !first.FixedWidth || !first.NoSort {
		t.Errorf("first layout = %+v", first)
	}
	if strings.Join(first.ZoteroPersist, ",") != "width,hidden" {
		t.Errorf("zoteroPersist = %v", first.ZoteroPersist)
	}
	second := cols[1]
	if second.DataKey != "extra" || second.Label != "额外" {
		t.Errorf("second = %+v", second)
	}
	if second.PluginID != "pane@test" {
		t.Errorf("second plugin id = %q", second.PluginID)
	}
	if second.ZoteroPersist == nil || len(second.ZoteroPersist) != 0 {
		t.Errorf("second zoteroPersist = %v", second.ZoteroPersist)
	}
	if cols[2].DataKey != "arr" || cols[2].Label != "数组" {
		t.Errorf("array column = %+v", cols[2])
	}
	if cols[3].DataKey != "rendered" || cols[3].Label != "渲染" {
		t.Errorf("render column = %+v", cols[3])
	}
	p := runningPlugin(t, m, "pane@test")
	if got := evalString(t, p, `typeof Zotero.ItemTreeManager.refreshColumns`); got != "function" {
		t.Errorf("refreshColumns = %q", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	values, err := m.ColumnValues(ctx, "pane@test", "rendered", []int64{1})
	if err != nil {
		t.Fatalf("rendered column values: %v", err)
	}
	if values[1] != "R0" {
		t.Errorf("rendered value = %q", values[1])
	}
}

func TestColumnValuesBatchAndErrors(t *testing.T) {
	items := make([]*ItemData, 0, 600)
	ids := make([]int64, 0, 600)
	for i := 1; i <= 600; i++ {
		items = append(items, &ItemData{
			ID:        int64(i),
			Key:       fmt.Sprintf("K%07d", i),
			LibraryID: 1,
			ItemType:  "journalArticle",
			Fields:    map[string]string{"title": fmt.Sprintf("T%d", i)},
		})
		ids = append(ids, int64(i))
	}
	m := newPaneManager(t, items...)
	installTestPlugin(t, m, "pane@test", "Pane Test", `
function startup() {
  globalThis.calls = 0;
  Zotero.ItemTreeManager.registerColumn({
    dataKey: "many",
    label: "多个",
    dataProvider: function (item) {
      globalThis.calls++;
      if (item.id === 7) throw new Error("boom");
      return "v" + item.id;
    }
  });
}
function shutdown() {}
`, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	values, err := m.ColumnValues(ctx, "pane@test", "many", ids)
	if err != nil {
		t.Fatalf("column values: %v", err)
	}
	if len(values) != 600 {
		t.Fatalf("values = %d", len(values))
	}
	if values[1] != "v1" || values[599] != "v599" {
		t.Errorf("spot values = %q %q", values[1], values[599])
	}
	if values[7] != "" {
		t.Errorf("throwing provider value = %q", values[7])
	}
	p := runningPlugin(t, m, "pane@test")
	if got := evalString(t, p, "String(globalThis.calls)"); got != "600" {
		t.Errorf("dataProvider calls = %s", got)
	}
	single, err := m.ColumnValues(ctx, "pane@test", "many", []int64{7})
	if err != nil {
		t.Fatalf("single column value: %v", err)
	}
	if single[7] != "" || len(single) != 1 {
		t.Errorf("single = %+v", single)
	}
	if _, err := m.ColumnValues(ctx, "missing@test", "many", []int64{1}); err == nil {
		t.Error("missing plugin returned no error")
	}
}

func TestColumnUnregister(t *testing.T) {
	m := newPaneManager(t)
	installTestPlugin(t, m, "pane@test", "Pane Test", `
function startup() {
  globalThis.colId = Zotero.ItemTreeManager.registerColumn({
    dataKey: "a", label: "A", dataProvider: function () { return "1"; }
  });
  Zotero.ItemTreeManager.registerColumn({
    dataKey: "b", label: "B", dataProvider: function () { return "2"; }
  });
}
function shutdown() {}
`, nil)
	if cols := m.Columns(); len(cols) != 2 {
		t.Fatalf("columns = %+v", cols)
	}
	p := runningPlugin(t, m, "pane@test")
	evalString(t, p, `Zotero.ItemTreeManager.unregisterColumn(globalThis.colId); "ok"`)
	cols := m.Columns()
	if len(cols) != 1 || cols[0].DataKey != "b" {
		t.Fatalf("after id unregister = %+v", cols)
	}
	evalString(t, p, `Zotero.ItemTreeManager.unregisterColumn("b"); "ok"`)
	if cols := m.Columns(); len(cols) != 0 {
		t.Fatalf("after dataKey unregister = %+v", cols)
	}
	if reg := p.Registrations(); reg.Columns != 0 {
		t.Errorf("column registrations = %d", reg.Columns)
	}
}

func TestColumnDuplicateDataKey(t *testing.T) {
	m := newPaneManager(t)
	installTestPlugin(t, m, "pane@test", "Pane Test", `
function startup() {
  Zotero.ItemTreeManager.registerColumn({ dataKey: "dup", label: "旧", dataProvider: function () { return "old"; } });
  Zotero.ItemTreeManager.registerColumn({ dataKey: "dup", label: "新", dataProvider: function () { return "new"; } });
}
function shutdown() {}
`, nil)
	cols := m.Columns()
	if len(cols) != 1 {
		t.Fatalf("columns = %+v", cols)
	}
	if cols[0].Label != "新" {
		t.Errorf("label = %q", cols[0].Label)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	values, err := m.ColumnValues(ctx, "pane@test", "dup", []int64{1})
	if err != nil {
		t.Fatalf("column values: %v", err)
	}
	if values[0] != "" {
		t.Errorf("value for missing item = %q", values[0])
	}
}

func TestInfoRowsGetAndSet(t *testing.T) {
	m := newPaneManager(t, &ItemData{
		ID:        5,
		Key:       "AAAA5555",
		LibraryID: 1,
		ItemType:  "journalArticle",
		Fields:    map[string]string{"title": "Paper"},
	})
	installTestPlugin(t, m, "pane@test", "Pane Test", `
function startup() {
  globalThis.store = {};
  Zotero.ItemPaneManager.registerInfoRow({
    rowID: "translation",
    pluginID: "pane@test",
    label: { l10nID: "pane-row" },
    position: "start",
    multiline: true,
    editable: true,
    onGetData: function (opts) { return globalThis.store[opts.item.id] || ""; },
    onSetData: function (opts) { globalThis.store[opts.item.id] = opts.value; }
  });
}
function shutdown() {}
`, map[string]string{"locale/zh-CN/pane.ftl": "pane-row = 汉译\n"})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rows := m.InfoRows(ctx, 5)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	row := rows[0]
	if row.PluginID != "pane@test" || row.RowID != "translation" || row.Label != "汉译" {
		t.Errorf("row = %+v", row)
	}
	if row.Value != "" || !row.Multiline || !row.Editable || row.Position != "start" {
		t.Errorf("row fields = %+v", row)
	}
	if err := m.SetInfoRow(ctx, "pane@test", "translation", 5, "你好"); err != nil {
		t.Fatalf("set info row: %v", err)
	}
	rows = m.InfoRows(ctx, 5)
	if len(rows) != 1 || rows[0].Value != "你好" {
		t.Fatalf("rows after set = %+v", rows)
	}
	if err := m.SetInfoRow(ctx, "pane@test", "nope", 5, "x"); err == nil {
		t.Error("missing row returned no error")
	}
	if err := m.SetInfoRow(ctx, "missing@test", "translation", 5, "x"); err == nil {
		t.Error("missing plugin returned no error")
	}
	p := runningPlugin(t, m, "pane@test")
	if reg := p.Registrations(); reg.Sections != 1 {
		t.Errorf("section registrations = %d", reg.Sections)
	}
}

func TestNotifyFiltersAndAsync(t *testing.T) {
	m := newPaneManager(t)
	installTestPlugin(t, m, "pane@test", "Pane Test", `
function startup() {
  globalThis.seen = "";
  globalThis.collectionSeen = "";
  globalThis.asyncState = "pending";
  Zotero.Notifier.registerObserver({
    notify: function (event, type, ids, extra) {
      globalThis.seen = event + "|" + type + "|" + ids.join(",") + "|" + (extra[ids[0]] ? extra[ids[0]].x : "");
      return Promise.resolve().then(function () {
        globalThis.asyncState = "resolved";
        throw new Error("async-boom");
      });
    }
  }, ["item"]);
  Zotero.Notifier.registerObserver({
    notify: function () { globalThis.collectionSeen = "yes"; }
  }, ["collection"]);
  Zotero.Notifier.registerObserver({
    notify: function () { throw new Error("sync-boom"); }
  }, ["item"]);
}
function shutdown() {}
`, nil)
	p := runningPlugin(t, m, "pane@test")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.Notify(ctx, "modify", "item", []int64{3}, map[string]any{"3": map[string]any{"x": "y"}})
	waitEval(t, p, "String(globalThis.seen)", "modify|item|3|y")
	waitEval(t, p, "String(globalThis.asyncState)", "resolved")
	waitLog(t, p, "sync-boom")
	waitLog(t, p, "async-boom")
	if got := evalString(t, p, "String(globalThis.collectionSeen)"); got != "" {
		t.Errorf("collection observer ran for item event: %q", got)
	}

	m.Notify(ctx, "modify", "collection", []int64{4}, nil)
	waitEval(t, p, "String(globalThis.collectionSeen)", "yes")
	if got := evalString(t, p, "String(globalThis.seen)"); got != "modify|item|3|y" {
		t.Errorf("seen changed after collection event: %q", got)
	}
}

func TestSetSelectionAndCollection(t *testing.T) {
	items := []*ItemData{
		{ID: 1, Key: "AAAA0001", LibraryID: 1, ItemType: "journalArticle", Fields: map[string]string{"title": "One"}},
		{ID: 2, Key: "AAAA0002", LibraryID: 1, ItemType: "journalArticle", Fields: map[string]string{"title": "Two"}},
	}
	m := newPaneManager(t, items...)
	installTestPlugin(t, m, "pane@test", "Pane Test", `
function startup() {
  globalThis.listenerID = Zotero.Reader.registerEventListener("renderToolbar", function () {}, "pane@test");
}
function shutdown() {}
`, nil)
	p := runningPlugin(t, m, "pane@test")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m.SetSelection(ctx, Selection{ItemIDs: []int64{2, 1}, CollectionID: 9, LibraryID: 3})
	waitEval(t, p, `Zotero.getActiveZoteroPane().getSelectedItems(true).join(",")`, "2,1")
	checks := map[string]string{
		`Zotero.getActiveZoteroPane().getSelectedItems().map(function (i) { return i.id; }).join(",")`: "2,1",
		`String(Zotero.getActiveZoteroPane().getSelectedCollection(true))`:                             "9",
		`Zotero.getActiveZoteroPane().getSelectedCollection().name`:                                    "Collection 9",
		`String(Zotero.getActiveZoteroPane().getSelectedLibraryID())`:                                  "3",
		`String(Zotero.getActiveZoteroPane().getCollectionTreeRow().isCollection())`:                   "true",
		`String(Zotero.getActiveZoteroPane().getCollectionTreeRow().isLibrary())`:                      "false",
		`Zotero.getMainWindow().Zotero_Tabs.selectedType`:                                              "library",
		`String(Zotero.getActiveZoteroPane().itemsView.getSelectedItems().length)`:                     "2",
		`String(Zotero.getActiveZoteroPane().itemsView.selection.count)`:                               "2",
		`Zotero.getActiveZoteroPane().getSortedItems().map(function (i) { return i.id; }).join(",")`:   "1,2",
		`String(Zotero.getActiveZoteroPane().collectionsView.selectedTreeRow.ref.id)`:                  "9",
		`String(Zotero.getActiveZoteroPane() === ZoteroPane)`:                                          "true",
	}
	for code, want := range checks {
		if got := evalString(t, p, code); got != want {
			t.Errorf("%s = %q, want %q", code, got, want)
		}
	}

	m.SetSelection(ctx, Selection{LibraryID: 1})
	waitEval(t, p, `String(Zotero.getActiveZoteroPane().getSelectedCollection())`, "false")
	if got := evalString(t, p, `Zotero.getActiveZoteroPane().getSelectedItems(true).join(",")`); got != "" {
		t.Errorf("items after empty selection = %q", got)
	}

	m.SetSelection(ctx, Selection{LibraryID: 1, ReaderItemID: 5})
	waitEval(t, p, `Zotero.getMainWindow().Zotero_Tabs.selectedType`, "reader")
	if got := evalString(t, p, `Zotero.getMainWindow().Zotero_Tabs.selectedID`); got != "reader-5" {
		t.Errorf("tab id = %q", got)
	}
	m.NotifyReader(ctx, 5, "open")
	waitEval(t, p, `String(Zotero.Reader._readers.length)`, "1")
	waitEval(t, p, `String(Zotero.Reader.getByTabID("reader-5").itemID)`, "5")
	if got := evalString(t, p, `String(Zotero.Reader.getByTabID("reader-5")._iframeWindow.document === document)`); got != "true" {
		t.Errorf("reader iframe document = %q", got)
	}
	if got := evalString(t, p, `String(Zotero.Reader.getByTabID("reader-5").type)`); got != "pdf" {
		t.Errorf("reader type = %q", got)
	}
	if reg := p.Registrations(); reg.ReaderListeners != 1 {
		t.Errorf("reader listeners = %d", reg.ReaderListeners)
	}
	m.NotifyReader(ctx, 5, "close")
	waitEval(t, p, `String(Zotero.Reader._readers.length)`, "0")
	evalString(t, p, `(function () {
		globalThis.readerHandler = function () {};
		Zotero.Reader.registerEventListener("renderTextSelectionPopup", readerHandler, "pane@test");
		Zotero.Reader.registerEventListener("createViewContextMenu", readerHandler, "pane@test");
		return "";
	})()`)
	if reg := p.Registrations(); reg.ReaderListeners != 3 {
		t.Fatalf("reader listeners after register = %d", reg.ReaderListeners)
	}
	evalString(t, p, `String(Zotero.Reader.unregisterEventListener("renderTextSelectionPopup", readerHandler))`)
	if reg := p.Registrations(); reg.ReaderListeners != 2 {
		t.Fatalf("reader listeners after type+handler unregister = %d", reg.ReaderListeners)
	}
	evalString(t, p, `String(Zotero.Reader.unregisterEventListener(listenerID))`)
	if reg := p.Registrations(); reg.ReaderListeners != 1 {
		t.Fatalf("reader listeners after id unregister = %d", reg.ReaderListeners)
	}
	evalString(t, p, `String(Zotero.Reader._unregisterEventListenerByPluginID("pane@test"))`)
	if reg := p.Registrations(); reg.ReaderListeners != 0 {
		t.Fatalf("reader listeners after plugin unregister = %d", reg.ReaderListeners)
	}
}

func TestRealPluginColumns(t *testing.T) {
	dir := xpiDir(t)
	item := &ItemData{
		ID:        1,
		Key:       "AAAA1111",
		LibraryID: 1,
		ItemType:  "journalArticle",
		Fields: map[string]string{
			"title":               "A paper",
			"extra":               "Read_Status: To Read",
			"journalAbbreviation": "J. Test",
			"publicationTitle":    "Journal of Tests",
		},
	}
	for _, name := range []string{"reading-list", "greenfrog"} {
		src := filepath.Join(dir, name, "plugin.xpi")
		if _, err := os.Stat(src); err != nil {
			t.Skipf("%s 缺失：%v", src, err)
		}
		m := newPaneManager(t, item)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		info, err := m.Install(ctx, src)
		cancel()
		if err != nil {
			t.Fatalf("install %s: %v", name, err)
		}
		if info.State != stateRunning {
			t.Fatalf("%s state = %+v", name, info)
		}
		cols := m.Columns()
		if len(cols) == 0 {
			t.Fatalf("%s 没有注册列", name)
		}
		for _, c := range cols {
			t.Logf("%s 列：dataKey=%q label=%q pluginID=%q width=%d persist=%v", name, c.DataKey, c.Label, c.PluginID, c.Width, c.ZoteroPersist)
		}
		ctx, cancel = context.WithTimeout(context.Background(), 20*time.Second)
		for _, c := range cols {
			values, err := m.ColumnValues(ctx, info.ID, c.DataKey, []int64{1})
			if err != nil {
				cancel()
				t.Fatalf("%s 列 %q 取值失败：%v", name, c.DataKey, err)
			}
			t.Logf("%s 列 %q 条目 1 的值：%q", name, c.DataKey, values[1])
		}
		cancel()
		if name == "reading-list" {
			c := cols[0]
			ctx, cancel = context.WithTimeout(context.Background(), 20*time.Second)
			values, err := m.ColumnValues(ctx, info.ID, c.DataKey, []int64{1})
			cancel()
			if err != nil {
				t.Fatalf("reading-list 取值失败：%v", err)
			}
			if values[1] != "To Read" {
				t.Errorf("reading-list 值 = %q", values[1])
			}
		}
	}
}
