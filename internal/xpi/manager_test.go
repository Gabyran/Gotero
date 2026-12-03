package xpi

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"
)

func writeXPI(t *testing.T, path, id, name, bootstrap string) {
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
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create xpi: %v", err)
	}
	zw := zip.NewWriter(f)
	files := []struct{ name, body string }{
		{"manifest.json", string(raw)},
		{"bootstrap.js", bootstrap},
	}
	for _, entry := range files {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatalf("zip entry %s: %v", entry.name, err)
		}
		if _, err := w.Write([]byte(entry.body)); err != nil {
			t.Fatalf("zip write %s: %v", entry.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
}

func newTestManager(t *testing.T, dir string) *Manager {
	t.Helper()
	m, err := NewManager(dir, newMemLibrary())
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		m.Close(ctx)
	})
	return m
}

func waitSettled(t *testing.T, m *Manager) []PluginInfo {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		infos := m.Plugins()
		busy := false
		for _, info := range infos {
			if info.State == stateStarting {
				busy = true
			}
		}
		if !busy {
			return infos
		}
		if time.Now().After(deadline) {
			t.Fatalf("plugins still starting: %+v", infos)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func infoByID(infos []PluginInfo, id string) (PluginInfo, bool) {
	for _, info := range infos {
		if info.ID == id {
			return info, true
		}
	}
	return PluginInfo{}, false
}

func xpiFileName(dir, id string) string {
	return filepath.Join(dir, url.PathEscape(id)+".xpi")
}

const bootstrapNoop = `function startup() {}`

func TestManagerInstallRunning(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "my-plugin.xpi")
	writeXPI(t, src, "my-plugin@example.com", "My Plugin", `function startup() { Zotero.Prefs.set("enabled", true); }`)

	m := newTestManager(t, dir)
	info, err := m.Install(context.Background(), src)
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if info.State != stateRunning || !info.Enabled {
		t.Fatalf("info = %+v", info)
	}
	if info.ID != "my-plugin@example.com" || info.Name != "My Plugin" || info.Version != "1.0" {
		t.Errorf("info identity = %+v", info)
	}
	installed := xpiFileName(dir, "my-plugin@example.com")
	if _, err := os.Stat(installed); err != nil {
		t.Errorf("installed xpi missing: %v", err)
	}
	if p, ok := m.Plugin("my-plugin@example.com"); !ok || p == nil {
		t.Fatalf("plugin not running")
	}
	if infos := m.Plugins(); len(infos) != 1 || infos[0].State != stateRunning {
		t.Errorf("plugins = %+v", infos)
	}
}

func TestManagerReinstallKeepsSingleCopy(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(t.TempDir(), "a.xpi")
	second := filepath.Join(t.TempDir(), "b.xpi")
	writeXPI(t, first, "dup@example.com", "Dup One", bootstrapNoop)
	writeXPI(t, second, "dup@example.com", "Dup One", `function startup() { Zotero.Prefs.set("v", 2); }`)

	m := newTestManager(t, dir)
	if _, err := m.Install(context.Background(), first); err != nil {
		t.Fatalf("install first: %v", err)
	}
	info, err := m.Install(context.Background(), second)
	if err != nil {
		t.Fatalf("install second: %v", err)
	}
	if info.State != stateRunning {
		t.Errorf("state = %q", info.State)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	count := 0
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".xpi" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("xpi files = %d, want 1", count)
	}
	if infos := m.Plugins(); len(infos) != 1 {
		t.Errorf("plugins = %+v", infos)
	}
}

func TestManagerUninstallRemovesFiles(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "p.xpi")
	writeXPI(t, src, "gone@example.com", "Gone", `function startup() { Zotero.Prefs.set("kept", "yes"); }`)

	m := newTestManager(t, dir)
	if _, err := m.Install(context.Background(), src); err != nil {
		t.Fatalf("install: %v", err)
	}
	prefs := filepath.Join(dir, "prefs", url.PathEscape("gone@example.com")+".json")
	if _, err := os.Stat(prefs); err != nil {
		t.Fatalf("prefs missing: %v", err)
	}
	if err := m.Uninstall(context.Background(), "gone@example.com"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Stat(xpiFileName(dir, "gone@example.com")); !os.IsNotExist(err) {
		t.Errorf("xpi still present: %v", err)
	}
	if _, err := os.Stat(prefs); !os.IsNotExist(err) {
		t.Errorf("prefs still present: %v", err)
	}
	if infos := m.Plugins(); len(infos) != 0 {
		t.Errorf("plugins = %+v", infos)
	}
	if _, ok := m.Plugin("gone@example.com"); ok {
		t.Error("plugin still running")
	}
}

func TestManagerDisablePersists(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "p.xpi")
	writeXPI(t, src, "toggle@example.com", "Toggle", bootstrapNoop)

	m := newTestManager(t, dir)
	if _, err := m.Install(context.Background(), src); err != nil {
		t.Fatalf("install: %v", err)
	}
	if err := m.SetEnabled(context.Background(), "toggle@example.com", false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	info, _ := infoByID(m.Plugins(), "toggle@example.com")
	if info.State != stateOff || info.Enabled {
		t.Fatalf("after disable info = %+v", info)
	}
	if _, ok := m.Plugin("toggle@example.com"); ok {
		t.Error("disabled plugin still returned")
	}

	m2 := newTestManager(t, dir)
	m2.StartAll()
	infos := waitSettled(t, m2)
	info, ok := infoByID(infos, "toggle@example.com")
	if !ok {
		t.Fatalf("plugin missing after restart: %+v", infos)
	}
	if info.State != stateOff || info.Enabled {
		t.Fatalf("after restart info = %+v", info)
	}
	if err := m2.SetEnabled(context.Background(), "toggle@example.com", true); err != nil {
		t.Fatalf("enable: %v", err)
	}
	info, _ = infoByID(m2.Plugins(), "toggle@example.com")
	if info.State != stateRunning || !info.Enabled {
		t.Fatalf("after enable info = %+v", info)
	}
	if _, ok := m2.Plugin("toggle@example.com"); !ok {
		t.Error("enabled plugin not running")
	}
}

func TestManagerInstallRejectsBadZip(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(t.TempDir(), "bad.xpi")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newTestManager(t, dir)
	if _, err := m.Install(context.Background(), bad); err == nil || !strings.Contains(err.Error(), "这不是 Zotero 插件") {
		t.Fatalf("install bad zip error = %v", err)
	}
}

func TestManagerInstallRejectsTraversalID(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "evil.xpi")
	writeXPI(t, src, "../evil", "Evil", bootstrapNoop)
	m := newTestManager(t, dir)
	if _, err := m.Install(context.Background(), src); err == nil || !strings.Contains(err.Error(), "这不是 Zotero 插件") {
		t.Fatalf("install traversal id error = %v", err)
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if filepath.Ext(e.Name()) == ".xpi" {
				t.Errorf("file written for rejected plugin: %s", e.Name())
			}
		}
	}
}

func TestManagerStartupErrorKeepsOthersRunning(t *testing.T) {
	dir := t.TempDir()
	writeXPI(t, filepath.Join(dir, "a-broken.xpi"), "broken@example.com", "Broken",
		`function startup() { throw new Error("boom"); }`)
	writeXPI(t, filepath.Join(dir, "b-ok.xpi"), "ok@example.com", "Ok", bootstrapNoop)

	m := newTestManager(t, dir)
	m.StartAll()
	infos := waitSettled(t, m)
	broken, ok := infoByID(infos, "broken@example.com")
	if !ok {
		t.Fatalf("broken plugin missing: %+v", infos)
	}
	if broken.State != stateFailed || broken.Err == "" {
		t.Errorf("broken info = %+v", broken)
	}
	good, ok := infoByID(infos, "ok@example.com")
	if !ok || good.State != stateRunning {
		t.Errorf("ok info = %+v", good)
	}
	if _, ok := m.Plugin("ok@example.com"); !ok {
		t.Error("ok plugin not running")
	}
}

func TestManagerStartupTimeout(t *testing.T) {
	dir := t.TempDir()
	writeXPI(t, filepath.Join(dir, "hang.xpi"), "hang@example.com", "Hang",
		`function startup() { while (true) {} }`)

	old := managerStartTimeout
	managerStartTimeout = 300 * time.Millisecond
	defer func() { managerStartTimeout = old }()

	m := newTestManager(t, dir)
	m.StartAll()
	infos := waitSettled(t, m)
	info, ok := infoByID(infos, "hang@example.com")
	if !ok {
		t.Fatalf("plugin missing: %+v", infos)
	}
	if info.State != stateFailed || info.Err == "" {
		t.Fatalf("info = %+v", info)
	}
	if again := m.Plugins(); len(again) != 1 {
		t.Errorf("manager unusable after timeout: %+v", again)
	}
}

func TestManagerPluginPanicDoesNotCrash(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(t.TempDir(), "p.xpi")
	writeXPI(t, src, "panic@example.com", "Panic", bootstrapNoop)

	m := newTestManager(t, dir)
	if _, err := m.Install(context.Background(), src); err != nil {
		t.Fatalf("install: %v", err)
	}
	p, ok := m.Plugin("panic@example.com")
	if !ok {
		t.Fatal("plugin not running")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := p.postCtx(ctx, func() error { panic("boom") })
	if err == nil || !strings.Contains(err.Error(), "插件内部错误") {
		t.Fatalf("postCtx panic error = %v", err)
	}
	if _, err := p.postValue(ctx, func() (any, error) { panic("bang") }); err == nil || !strings.Contains(err.Error(), "插件内部错误") {
		t.Fatalf("postValue panic error = %v", err)
	}
	if err := p.postCtx(ctx, func() error { return nil }); err != nil {
		t.Fatalf("plugin stopped serving after panic: %v", err)
	}
}

func TestManagerStartAllConcurrentPlugins(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 6; i++ {
		writeXPI(t, filepath.Join(dir, fmt.Sprintf("p%d.xpi", i)), fmt.Sprintf("p%d@example.com", i),
			fmt.Sprintf("Plugin %d", i), bootstrapNoop)
	}
	m := newTestManager(t, dir)
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				m.Plugins()
			}
		}
	}()
	m.StartAll()
	infos := waitSettled(t, m)
	close(stop)
	wg.Wait()
	if len(infos) != 6 {
		t.Fatalf("plugins = %+v", infos)
	}
	for _, info := range infos {
		if info.State != stateRunning {
			t.Errorf("info = %+v", info)
		}
	}
}

func runHook(t *testing.T, p *Plugin, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := p.postValue(ctx, func() (any, error) {
		fn, ok := goja.AssertFunction(p.rt.Get(name))
		if !ok {
			return nil, fmt.Errorf("hook %s missing", name)
		}
		if _, err := fn(goja.Undefined()); err != nil {
			return nil, jsError(err)
		}
		return nil, nil
	})
	if err != nil {
		t.Fatalf("run %s: %v", name, err)
	}
}
