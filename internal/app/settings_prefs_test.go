package app

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/plugin"
	"gotero/internal/store"
	stsync "gotero/internal/sync"
)

func st2cApp(t *testing.T) *App {
	t.Helper()
	a := newV1App(t)
	if err := a.st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a.plugins = host
	a.openSettingsFn = func() {}
	a.colOn = map[string]bool{}
	a.load()
	return a
}

func st2cSettle(tt *ui.Tester, n int) {
	for range n {
		tt.Frame()
		time.Sleep(4 * time.Millisecond)
	}
}

func st2cClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v; %v", label, err, tt.Texts())
	}
	st2cSettle(tt, 2)
}

func st2cCenter(t *testing.T, tt *ui.Tester, label string) ui.Point {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("%q not shown: %v", label, tt.Texts())
	}
	return ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}
}

func st2cAddBook(t *testing.T, a *App, title, last, date string) connector.Item {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book", Title: title,
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Tomás", LastName: last}},
		Extra:    map[string]any{"date": date},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return saved[0]
}

func st2cItemID(t *testing.T, a *App, key string) int64 {
	t.Helper()
	id, err := a.st.ItemIDByKey(1, key)
	if err != nil || id == 0 {
		t.Fatalf("item %s id = %d, %v", key, id, err)
	}
	return id
}

func st2cAttach(t *testing.T, a *App, parent connector.Item, ct, path string) int64 {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "attachment", ParentItem: parent.Key, Title: "PDF",
		LinkMode: "linked_file", ContentType: ct, Extra: map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return st2cItemID(t, a, saved[0].Key)
}

func st2cGoto(tt *ui.Tester, a *App, pane int, plug string) {
	a.set.pane, a.set.plug = pane, plug
	a.routeSettingsPane()
	bumpRev(a.setSig().route)
	st2cSettle(tt, 2)
}

func st2cPending(t *testing.T, st *store.Store, key string) {
	t.Helper()
	obj, ok, err := st.GetObject(context.Background(), stsync.Library{Type: stsync.UserLibrary, ID: 1}, stsync.TypeItem, key)
	if err != nil || !ok || obj.Synced {
		t.Fatalf("%s must be stored and pending sync: %+v %v %v", key, obj, ok, err)
	}
}

func st2cBaseDirFile(t *testing.T, base, rel string) string {
	t.Helper()
	path := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func st2cStyleID(t *testing.T, a *App, suffix string) string {
	t.Helper()
	styles, err := a.st.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range styles {
		if strings.HasSuffix(s.ID, suffix) {
			return s.ID
		}
	}
	t.Fatalf("no bundled style ending in %q", suffix)
	return ""
}

func st2cShot(t *testing.T, tt *ui.Tester, dir, name string) {
	t.Helper()
	st2cSettle(tt, 2)
	img := tt.Image()
	if img == nil {
		t.Fatalf("%s: nil image", name)
	}
	if !shouldWriteTestShots() && strings.Contains(filepath.ToSlash(dir), "/screenshots") {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if buf.Len() < 2000 {
		t.Fatalf("%s PNG suspiciously tiny (%d bytes)", name, buf.Len())
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func prefsTestApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &App{dir: dir, st: st, sort: "title", sel: -1, hitSel: -1, cmdSel: -1, openSettingsFn: func() {}}
}

func TestInstallBundledStylesKeepsDeletedStyle(t *testing.T) {
	a := prefsTestApp(t)
	ctx := context.Background()
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	first, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) == 0 {
		t.Fatal("no bundled styles installed")
	}
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	second, err := a.st.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != len(first) {
		t.Errorf("style count changed on second install: %d -> %d", len(first), len(second))
	}
	gone := first[0].ID
	if err := a.st.Delete(ctx, gone); err != nil {
		t.Fatal(err)
	}
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Get(ctx, gone); err == nil {
		t.Errorf("deleted style %q reinstalled", gone)
	}
}
