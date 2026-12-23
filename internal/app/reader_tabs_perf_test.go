package app

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
	"gotero/internal/plugin"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func perfTabsStore(tb testing.TB, path string, n int) *store.Store {
	tb.Helper()
	st, err := store.Open(path)
	if err != nil {
		tb.Fatal(err)
	}
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		tb.Fatal(err)
	}
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	for i := 1; i <= n; i++ {
		parent := map[string]any{
			"itemType": "book",
			"title":    fmt.Sprintf("Libro %d", i),
			"date":     "2016",
			"creators": []any{map[string]any{"creatorType": "author", "firstName": "Ana", "lastName": "Ondarre"}},
		}
		pk := fmt.Sprintf("ITEM%04d", i)
		if err := st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: pk, Version: 1, Synced: true, Data: parent}); err != nil {
			tb.Fatal(err)
		}
		att := map[string]any{"itemType": "attachment", "parentItem": pk, "linkMode": "imported_file", "contentType": "application/pdf", "filename": fmt.Sprintf("libro%d.pdf", i)}
		if err := st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: fmt.Sprintf("ATT%05d", i), Version: 1, Synced: true, Data: att}); err != nil {
			tb.Fatal(err)
		}
	}
	return st
}

func perfTabsApp(tb testing.TB, n int) (*App, []int64) {
	tb.Helper()
	st := perfTabsStore(tb, filepath.Join(tb.TempDir(), "gotero.db"), n)
	tb.Cleanup(func() { st.Close() })
	cfg := tb.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(host.Close)
	a := &App{dir: cfg, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.sig().nav.Set("lib")
	a.sig().sideW.Set(220)
	a.load()
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		doc, err := pdfapi.Demo{Pages: 1, Title: "Native PDF rendering"}.Open(context.Background(), bytes.NewReader(nil), 0)
		if err != nil {
			return nil, err
		}
		r := newNativeReader(doc, nativeOptions{
			Key:         tab.key,
			Author:      "Gabi",
			Store:       reader.NewMemoryAnnotations(),
			LibraryID:   1,
			LibraryType: "user",
			Notes:       st,
			LibraryURI:  fixtureUserURI,
		})
		if r == nil {
			return nil, fmt.Errorf("newNativeReader returned nil for %s", tab.key)
		}
		return r, nil
	}
	tb.Cleanup(a.closeAllTabs)
	ids := make([]int64, 0, n)
	for i := 1; i <= n; i++ {
		ids = append(ids, perfItemID(tb, st, fmt.Sprintf("ATT%05d", i)))
	}
	return a, ids
}

func perfItemID(tb testing.TB, st *store.Store, key string) int64 {
	tb.Helper()
	r, err := st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil || !r.Next() {
		tb.Fatalf("item %s: %v", key, err)
	}
	return r.Int("id")
}

func BenchmarkReaderOpen100Tabs(b *testing.B) {
	a, ids := perfTabsApp(b, 100)
	ui.TakeTurn(b)
	tt := ui.NewTester(a.rootView, 1240, 800)
	b.Cleanup(func() {
		if v := tt.Untracked(); len(v) != 0 {
			b.Errorf("untracked reads: %v", v)
		}
		if v := tt.StaticEffects(); len(v) != 0 {
			b.Errorf("static effects: %v", v)
		}
		if v := tt.OwnedWrites(); len(v) != 0 {
			b.Errorf("owned writes: %v", v)
		}
		tt.Close()
	})
	tt.Frame()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		a.closeAllTabs()
		tt.Frame()
		b.StartTimer()
		for _, id := range ids {
			a.openTab(id)
			tt.Frame()
		}
	}
}
func TestReaderTabButtonFollowsCurrentAndTitle(t *testing.T) {
	a, ids := tabsApp(t, 3)
	ts := a.tabs()
	tt := newV1Tester(t, a.rootView, 1240, 800)
	tt.Frame()
	for _, id := range ids {
		a.openTab(id)
		wp3bSettle(tt, 8)
	}
	if len(ts.list) != 3 || ts.cur != ts.list[2] {
		t.Fatalf("opened %d tabs, cur=%v", len(ts.list), ts.cur)
	}
	tint := func(i int) color.RGBA {
		t.Helper()
		r, ok := tt.Find(tabName(i + 1))
		if !ok {
			t.Fatalf("tab %d not on screen", i+1)
		}
		return tt.Image().RGBAAt(int(r.X)+6, int(r.Y+r.H/2))
	}
	first, second, third := tint(0), tint(1), tint(2)
	if third == first || first != second {
		t.Fatalf("tab 3 (current) not the only highlighted one: %v %v %v", first, second, third)
	}
	if err := tt.Click(tabName(2)); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 8)
	if ts.cur != ts.list[1] {
		t.Fatalf("click did not switch the current tab")
	}
	first, second, third = tint(0), tint(1), tint(2)
	if second == first || first != third {
		t.Fatalf("tab 2 (current) not the only highlighted one: %v %v %v", first, second, third)
	}
	ts.list[1].title = "Titulo Cambiado"
	a.bumpTabs()
	wp3bSettle(tt, 4)
	if !tt.HasText("Titulo Cambiado") {
		t.Fatalf("tab title did not follow the updated tab, texts: %v", tt.Texts())
	}
}

