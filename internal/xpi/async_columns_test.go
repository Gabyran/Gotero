package xpi

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const xpiasyncBootstrap = `function install(){} function shutdown(){} function uninstall(){}
function startup(){
  Zotero.ItemTreeManager.registerColumn({
    dataKey: "score", label: "Score", pluginID: "async@test",
    dataProvider: function(item){
      var id = item.id;
      if (id === 1) return "sync";
      if (id === 2) return new Promise(function(resolve){ setTimeout(function(){ resolve("later"); }, 30); });
      if (id === 3) return Promise.reject(new Error("boom"));
      if (id === 4) return new Promise(function(){});
      return "";
    }
  });
  Zotero.ItemPaneManager.registerInfoRow({
    rowID: "info", label: "Info", pluginID: "async@test",
    onGetData: function(o){
      return new Promise(function(resolve){ setTimeout(function(){ resolve("row-" + o.item.id); }, 10); });
    }
  });
}`

func xpiasyncLibrary() Library {
	return newMemLibrary(
		&ItemData{ID: 1, Key: "AAAA1111", LibraryID: 1, ItemType: "book", Fields: map[string]string{"title": "one"}},
		&ItemData{ID: 2, Key: "BBBB2222", LibraryID: 1, ItemType: "book", Fields: map[string]string{"title": "two"}},
		&ItemData{ID: 3, Key: "CCCC3333", LibraryID: 1, ItemType: "book", Fields: map[string]string{"title": "three"}},
		&ItemData{ID: 4, Key: "DDDD4444", LibraryID: 1, ItemType: "book", Fields: map[string]string{"title": "four"}},
		&ItemData{ID: 5, Key: "EEEE5555", LibraryID: 1, ItemType: "book", Fields: map[string]string{"title": "five"}},
	)
}

func xpiasyncManager(t *testing.T) *Manager {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "async.xpi")
	writeXPI(t, src, "async@test", "Async", xpiasyncBootstrap)
	m, err := NewManager(dir, xpiasyncLibrary())
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.Close(ctx)
	})
	info, err := m.Install(context.Background(), src)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if info.State != stateRunning {
		t.Fatalf("plugin not running: %+v", info)
	}
	return m
}

func TestXPIAsyncColumnValues(t *testing.T) {
	m := xpiasyncManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	vals, err := m.ColumnValues(ctx, "async@test", "score", []int64{1, 2, 3, 5})
	if err != nil {
		t.Fatalf("column values: %v", err)
	}
	if vals[1] != "sync" {
		t.Errorf("sync value = %q", vals[1])
	}
	if vals[2] != "later" {
		t.Errorf("async value = %q", vals[2])
	}
	if vals[3] != "" {
		t.Errorf("rejected value = %q, want empty", vals[3])
	}
	if vals[5] != "" {
		t.Errorf("missing provider value = %q", vals[5])
	}
	logs := ""
	for _, p := range m.running() {
		logs = strings.Join(p.Logs(), ",")
	}
	if !strings.Contains(logs, "boom") {
		t.Errorf("rejection not logged: %v", logs)
	}
}

func TestXPIAsyncColumnValuesTimeout(t *testing.T) {
	m := xpiasyncManager(t)
	old := xpiAwaitTimeout
	xpiAwaitTimeout = 150 * time.Millisecond
	defer func() { xpiAwaitTimeout = old }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	_, err := m.ColumnValues(ctx, "async@test", "score", []int64{4})
	if err == nil {
		t.Fatal("hung promise must time out")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("timeout took %v", d)
	}
}

func TestXPIAsyncInfoRows(t *testing.T) {
	m := xpiasyncManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows := m.InfoRows(ctx, 2)
	if len(rows) != 1 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Value != "row-2" {
		t.Errorf("value = %q", rows[0].Value)
	}
}

func TestXPIAsyncSyncColumnValues(t *testing.T) {
	m := xpiasyncManager(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	vals, err := m.ColumnValues(ctx, "async@test", "score", []int64{1, 5})
	if err != nil {
		t.Fatalf("column values: %v", err)
	}
	if vals[1] != "sync" || vals[5] != "" {
		t.Errorf("values = %v", vals)
	}
}

func TestXPIAsyncCustomCellData(t *testing.T) {
	m := xpiasyncManager(t)
	p, ok := m.Plugin("async@test")
	if !ok || p == nil {
		t.Fatal("plugin not running")
	}
	evalString(t, p, `globalThis.ccd = [];
		Promise.resolve(Zotero.ItemTreeManager.getCustomCellData(Zotero.Items.get(1), "score"))
			.then(function (v) { globalThis.ccd.push("sync:" + v); });
		Promise.resolve(Zotero.ItemTreeManager.getCustomCellData(Zotero.Items.get(2), "score"))
			.then(function (v) { globalThis.ccd.push("async:" + v); });
		"ok"`)
	waitGlobal(t, p, "ccd.join(\",\")", "sync:sync,async:later")
}
