//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

type previewAtt struct {
	item int64
	att  int64
	key  string
}

type previewLib struct {
	a     *App
	tt    *ui.Tester
	pdf   []previewAtt
	plain int64
}

func newPreviewLib(t *testing.T, w, h, pdfs int) *previewLib {
	t.Helper()
	pdfBytes := testPDFBytes(t)
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 10)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := st.PutObject(ctx, testLib, typ, &sync.Object{Key: key, Version: 3, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	book := func(title string) map[string]any {
		return map[string]any{"itemType": "book", "title": title, "date": "2020",
			"creators":    []any{map[string]any{"creatorType": "author", "lastName": "Elguera", "firstName": "X"}},
			"collections": []any{}, "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"}
	}
	out := &previewLib{}
	for i := 0; i < pdfs; i++ {
		itemKey := fmt.Sprintf("ITEM%04d", i)
		attKey := fmt.Sprintf("ATTA%04d", i)
		title := fmt.Sprintf("第 %d 卷", i+1)
		put(sync.TypeItem, itemKey, book(title))
		put(sync.TypeItem, attKey, map[string]any{"itemType": "attachment", "parentItem": itemKey, "linkMode": "imported_file",
			"title": title + ".pdf", "contentType": "application/pdf", "filename": "paper.pdf"})
		attDir := filepath.Join(dir, "storage", attKey)
		if err := os.MkdirAll(attDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(attDir, "paper.pdf"), pdfBytes, 0o644); err != nil {
			t.Fatal(err)
		}
		out.pdf = append(out.pdf, previewAtt{key: attKey})
	}
	put(sync.TypeItem, "ITEMPLAIN", book("无附件的书"))
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.load()
	a.imp.reveal = func(string) {}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return nil, nil }
	out.a, out.tt = a, ui.NewTester(a.view, w, h)
	ids := map[string]int64{}
	r, err := st.Query(`SELECT id, key FROM items`)
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		ids[r.Str("key")] = r.Int("id")
	}
	for i := range out.pdf {
		out.pdf[i].item = ids[fmt.Sprintf("ITEM%04d", i)]
		out.pdf[i].att = ids[out.pdf[i].key]
	}
	out.plain = ids["ITEMPLAIN"]
	return out
}

func selectItemID(a *App, id int64) bool {
	for i, row := range a.items {
		if row.ID == id {
			a.selectItem(i)
			return true
		}
	}
	return false
}

func TestAttachmentPreviewShownAndOpened(t *testing.T) {
	f := newPreviewLib(t, 1240, 900, 1)
	a, tt := f.a, f.tt
	p := f.pdf[0]
	var opened int64
	a.openNative = func(id int64) { opened = id }
	for range 3 {
		tt.Frame()
	}
	if !selectItemID(a, p.item) {
		t.Fatalf("item %d not in the list", p.item)
	}
	for range 3 {
		tt.Frame()
	}
	if best, ct := a.bestAttachment(a.detail); best != p.att || ct != "application/pdf" {
		t.Fatalf("best %d %q, want %d pdf", best, ct, p.att)
	}
	if r, ok := tt.Find("跳到附件"); ok && r.W > 0 {
		if err := tt.Click("跳到附件"); err != nil {
			t.Fatal(err)
		}
	}
	a.settle()
	for range 3 {
		tt.Frame()
	}
	a.att.mu.Lock()
	drawn := a.att.drawn
	a.att.mu.Unlock()
	if drawn != p.att {
		t.Fatalf("drawn %d, want %d", drawn, p.att)
	}
	pv, ok := tt.Find("附件预览")
	if !ok || pv.W == 0 {
		t.Fatalf("preview not shown: %+v %v", pv, ok)
	}
	if pv.H > attSectionPreviewH+1 {
		t.Fatalf("preview height %+v over %d", pv, attSectionPreviewH)
	}
	if err := tt.Click("附件预览"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("附件预览"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if opened != p.att {
		t.Fatalf("opened %d, want %d", opened, p.att)
	}
}

func TestAttachmentPreviewHeap(t *testing.T) {
	t.Cleanup(func() {
		runtime.GC()
		debug.FreeOSMemory()
	})
	var ms runtime.MemStats
	measure := func(f *previewLib, preview bool) uint64 {
		a, tt := f.a, f.tt
		atts := f.pdf
		a.shut[secAttachments] = !preview
		for range 3 {
			tt.Frame()
		}
		for i, att := range atts {
			if i%4 == 0 {
				runtime.GC()
				debug.FreeOSMemory()
			}
			if !selectItemID(a, att.item) {
				t.Fatalf("item %d not in the list", att.item)
			}
			for range 2 {
				tt.Frame()
			}
			if preview {
				if err := tt.Click("跳到附件"); err != nil {
					t.Fatalf("nav: %v", err)
				}
			}
			for range 2 {
				tt.Frame()
			}
		}
		a.settle()
		for range 3 {
			tt.Frame()
		}
		runtime.GC()
		debug.FreeOSMemory()
		runtime.ReadMemStats(&ms)
		if preview {
			a.att.mu.Lock()
			kept := len(a.att.items)
			drawn := a.att.drawn
			a.att.mu.Unlock()
			t.Logf("previews cached: %d, last drawn %d", kept, drawn)
		}
		return ms.HeapInuse
	}
	withPreview := measure(newPreviewLib(t, 1240, 900, 20), true)
	without := measure(newPreviewLib(t, 1240, 900, 20), false)
	delta := float64(withPreview) - float64(without)
	t.Logf("HeapInuse with preview = %d bytes (%.1f MB)", withPreview, float64(withPreview)/(1<<20))
	t.Logf("HeapInuse without preview = %d bytes (%.1f MB)", without, float64(without)/(1<<20))
	t.Logf("delta = %.1f MB", delta/(1<<20))
	if delta > 10<<20 {
		t.Fatalf("previews add %.1f MB, want at most 10 MB", delta/(1<<20))
	}
}
