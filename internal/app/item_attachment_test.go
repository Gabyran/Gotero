package app

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/model"
)

type attFixture struct {
	dir string
	a   *App
	tt  *ui.Tester
	id  int64
	key string
}

func newAttFixture(t *testing.T, w, h float32) *attFixture {
	t.Helper()
	data := testPDFBytes(t)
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
	put := func(key string, data map[string]any) {
		t.Helper()
		if err := st.PutObject(ctx, wp2bTestLib, sync.TypeItem, &sync.Object{Key: key, Version: 3, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMAAAA", map[string]any{"itemType": "book", "title": "雾中的拱门", "date": "2020",
		"creators":    []any{map[string]any{"creatorType": "author", "lastName": "Elguera", "firstName": "X"}},
		"collections": []any{}, "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"})
	put("ATTAAAAA", map[string]any{"itemType": "attachment", "linkMode": "imported_file",
		"title": "paper.pdf", "contentType": "application/pdf", "filename": "paper.pdf"})
	put("ATTBBBBB", map[string]any{"itemType": "attachment", "linkMode": "linked_file",
		"title": "missing.pdf", "contentType": "application/pdf", "path": "/nowhere/missing.pdf"})
	attDir := filepath.Join(dir, "storage", "ATTAAAAA")
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "paper.pdf"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	key := "ATTAAAAA"
	var id int64
	if r, err := st.Query(`SELECT id FROM items WHERE key=?`, key); err != nil {
		t.Fatal(err)
	} else if r.Next() {
		id = r.Int("id")
	}
	if id == 0 {
		t.Fatalf("attachment %s not stored", key)
	}
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.imp.reveal = func(string) {}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) { return nil, nil }
	wp2bInitApp(a)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, w, h)
	return &attFixture{dir: dir, a: a, tt: tt, id: id, key: key}
}

func (f *attFixture) selectID(t *testing.T, id int64) {
	t.Helper()
	for i, r := range f.a.sig().items.Peek() {
		if r.ID == id {
			f.a.selectItem(i)
			f.tt.Frame()
			return
		}
	}
	t.Fatalf("item %d not in the list", id)
}

func (f *attFixture) attachPath(t *testing.T) string {
	t.Helper()
	path, _, err := f.a.st.AttachmentPath(f.id)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAttachmentPane(t *testing.T) {
	f := newAttFixture(t, 1240, 800)
	f.tt.Frame()
	f.selectID(t, f.id)
	f.tt.Frame()

	path, _, err := f.a.st.AttachmentPath(f.id)
	if err != nil {
		t.Fatal(err)
	}
	name := attachmentBaseName(path)
	if !f.tt.HasText(name) {
		t.Fatalf("no file name %q; texts %v", name, f.tt.Texts())
	}
	if !f.tt.HasText("文件名") || !f.tt.HasText("文件大小") || !f.tt.HasText("页数") {
		t.Fatalf("missing rows; texts %v", f.tt.Texts())
	}
	wp2bSettle(f.a, f.tt, 3)
	pages := f.a.attPages(f.id, fileMTime(t, filepath.Join(f.dir, "storage", f.key, name)))
	if pages <= 0 {
		t.Fatalf("pages %d", pages)
	}
	if !f.tt.HasText(strconv.Itoa(pages)) {
		t.Fatalf("no page count %d; texts %v", pages, f.tt.Texts())
	}
	file := filepath.Join(f.dir, "storage", f.key, name)
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if !f.tt.HasText(byteSize(st.Size())) {
		t.Fatalf("no file size %s; texts %v", byteSize(st.Size()), f.tt.Texts())
	}
	f.a.att.mu.Lock()
	th := f.a.att.items[f.id]
	f.a.att.mu.Unlock()
	if th == nil || (th.img == nil && th.bmp == nil) {
		t.Fatalf("no thumbnail: %+v", th)
	}
	other := int64(0)
	for _, r := range f.a.sig().items.Peek() {
		if r.ID != f.id {
			other = r.ID
			break
		}
	}
	f.selectID(t, other)
	f.tt.Frame()
	f.selectID(t, f.id)
	f.tt.Frame()
	f.a.att.mu.Lock()
	again := f.a.att.items[f.id]
	f.a.att.mu.Unlock()
	if again != th {
		t.Fatal("thumbnail rendered again after coming back")
	}

	if err := f.tt.Click("编辑文件名"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("新名字")
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	newFile := filepath.Join(f.dir, "storage", f.key, "新名字.pdf")
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatalf("old file still there: %s", file)
	}
	if got := f.attachPath(t); got != "storage:新名字.pdf" {
		t.Fatalf("path %q", got)
	}
	r, err := f.a.st.Query(`SELECT synced FROM items WHERE id=?`, f.id)
	if err != nil || !r.Next() || r.Int("synced") != 0 {
		t.Fatalf("item not marked unsynced: %v", err)
	}

	if err := f.tt.Click("编辑文件名"); err != nil {
		t.Fatal(err)
	}
	f.tt.Key(ui.Cmd, ui.KeyA)
	f.tt.Type("bad/name")
	f.tt.Key(0, ui.KeyEnter)
	f.tt.Frame()
	if !strings.Contains(f.a.status, "不能包含") {
		t.Fatalf("status %q", f.a.status)
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("file changed on error: %v", err)
	}
	if got := f.attachPath(t); got != "storage:新名字.pdf" {
		t.Fatalf("path after error %q", got)
	}
}

func fileMTime(t *testing.T, path string) int64 {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.ModTime().UnixNano()
}

func TestAttachmentNoteEdit(t *testing.T) {
	f := newAttFixture(t, 1240, 900)
	f.tt.Frame()
	f.selectID(t, f.id)
	f.tt.Frame()

	if !f.tt.HasText("添加笔记…") {
		t.Fatalf("no note placeholder; texts %v", f.tt.Texts())
	}
	if err := f.tt.Click("编辑附件笔记"); err != nil {
		t.Fatalf("click note: %v", err)
	}
	f.tt.Frame()
	f.tt.Type("Primera nota")
	f.tt.Frame()
	if err := f.tt.Click("编辑文件名"); err != nil {
		t.Fatalf("blur: %v", err)
	}
	f.tt.Frame()

	data, err := f.a.st.ItemData(f.id)
	if err != nil {
		t.Fatal(err)
	}
	note, _ := data["note"].(string)
	if got := strings.TrimSpace(model.StripHTML(note)); got != "Primera nota" {
		t.Fatalf("saved note %q", got)
	}
	if !f.tt.HasText("Primera nota") {
		t.Fatalf("note not shown; texts %v", f.tt.Texts())
	}
	f.selectID(t, f.id)
	f.tt.Frame()
	data, err = f.a.st.ItemData(f.id)
	if err != nil {
		t.Fatal(err)
	}
	note, _ = data["note"].(string)
	if got := strings.TrimSpace(model.StripHTML(note)); got != "Primera nota" {
		t.Fatalf("note after reload %q", got)
	}

	f.a.saveAttachmentNote(f.id, "  ")
	data, err = f.a.st.ItemData(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if note, _ = data["note"].(string); note != "" {
		t.Fatalf("note not cleared: %q", note)
	}
}
