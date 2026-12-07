//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gotero/internal/attachname"
	"gotero/internal/findpdf"
	stsync "gotero/internal/sync"
)

type fakeLookup struct {
	mu     sync.Mutex
	calls  []findpdf.Input
	dirs   []string
	files  map[string]fakePDF
	fail   map[string]bool
	gate   chan struct{}
	closed chan struct{}
}

type fakePDF struct {
	data   []byte
	method string
}

func (f *fakeLookup) find(ctx context.Context, in findpdf.Input, opt findpdf.Options) (findpdf.Result, error) {
	f.mu.Lock()
	f.calls = append(f.calls, in)
	f.dirs = append(f.dirs, opt.TempDir)
	gate := f.gate
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return findpdf.Result{}, ctx.Err()
		}
	}
	if f.fail[in.DOI] {
		return findpdf.Result{}, findpdf.ErrNotFound
	}
	pdf, ok := f.files[in.DOI]
	if !ok {
		return findpdf.Result{}, findpdf.ErrNotFound
	}
	path := filepath.Join(opt.TempDir, "paper.pdf")
	if err := os.WriteFile(path, pdf.data, 0o644); err != nil {
		return findpdf.Result{}, err
	}
	return findpdf.Result{Path: path, URL: "https://example.org/paper.pdf", Method: pdf.method}, nil
}

func (f *fakeLookup) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeLookup) tempDirs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.dirs))
	copy(out, f.dirs)
	return out
}

func findPDFBytes() []byte {
	return []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n")
}

func putFindItem(t *testing.T, a *App, key, title, doi, url string) int64 {
	t.Helper()
	data := map[string]any{"itemType": "book", "title": title}
	if doi != "" {
		data["DOI"] = doi
	}
	if url != "" {
		data["url"] = url
	}
	if err := a.st.PutObject(context.Background(), testLib, stsync.TypeItem, &stsync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	r, err := a.st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil || !r.Next() {
		t.Fatalf("item %s: %v", key, err)
	}
	return r.Int("id")
}

func statusOf(a *App) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.status
}

func waitFind(t *testing.T, a *App) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		a.findPDF.mu.Lock()
		running := a.findPDF.running
		a.findPDF.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("查找可用 PDF 没有结束")
}

func waitStatus(t *testing.T, a *App, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if got := statusOf(a); got == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("状态 = %q, 想要 %q", statusOf(a), want)
}

func attachPDF(t *testing.T, a *App, parent int64, name string) int64 {
	t.Helper()
	src := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(src, findPDFBytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := a.st.AddAttachment(parent, src, false)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return id
}

func TestFindAvailablePDFAddsChildAttachment(t *testing.T) {
	a, _ := freshApp(t)
	id := putFindItem(t, a, "FINDPDF1", "Con identificador", "10.1000/abc", "")
	lookup := &fakeLookup{files: map[string]fakePDF{"10.1000/abc": {data: findPDFBytes(), method: "doi"}}}
	a.findPDFFn = lookup.find

	a.findAvailableFiles([]int64{id})
	waitFind(t, a)
	waitStatus(t, a, "已添加 1 个文件")

	var parentKey string
	r, err := a.st.Query(`SELECT key FROM items WHERE id=?`, id)
	if err != nil || !r.Next() {
		t.Fatalf("parent key: %v", err)
	}
	parentKey = r.Str("key")
	kids, err := a.st.Children(context.Background(), 1, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	if len(kids) != 1 {
		t.Fatalf("子条目 %d 个，想要 1 个", len(kids))
	}
	att := kids[0]
	if att.Data.ParentItem != parentKey {
		t.Fatalf("parentItem = %q", att.Data.ParentItem)
	}
	if att.Data.ContentType != "application/pdf" {
		t.Fatalf("contentType = %q", att.Data.ContentType)
	}
	if att.Data.Title != "全文" {
		t.Fatalf("标题 = %q，想要 PDF", att.Data.Title)
	}
	parent, err := a.st.Item(context.Background(), 1, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	wantName := attachname.RenameWith(a.renameTemplate(), parent.Data, "download.pdf")
	if att.Data.Filename != wantName {
		t.Fatalf("文件名 = %q，想要 %q", att.Data.Filename, wantName)
	}
	stored := filepath.Join(a.dir, "storage", att.Key, wantName)
	data, err := os.ReadFile(stored)
	if err != nil || !strings.HasPrefix(string(data), "%PDF") {
		t.Fatalf("存储文件 %q %v", data, err)
	}
	for _, dir := range lookup.tempDirs() {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("临时目录没删：%s", dir)
		}
	}
}
