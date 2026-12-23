package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/importer"
	"gotero/internal/plugin"
	"gotero/internal/store"
	stsync "gotero/internal/sync"
	"gotero/internal/translate"
)

type fakeTranslator struct {
	mu      sync.Mutex
	lookups []string
	imports []string
	found   map[string][]translate.Item
	parsed  []translate.Item
	bridge  *translate.Service
}

func (f *fakeTranslator) Import(ctx context.Context, data []byte, opts translate.ImportOptions) (*translate.ImportResult, error) {
	f.mu.Lock()
	f.imports = append(f.imports, opts.Filename)
	f.mu.Unlock()
	if f.bridge != nil {
		return f.bridge.Import(ctx, data, opts)
	}
	return &translate.ImportResult{Items: f.parsed}, nil
}

func (f *fakeTranslator) Export(ctx context.Context, items []translate.Item, opts translate.ExportOptions) (*translate.ExportResult, error) {
	if f.bridge == nil {
		return nil, errors.New("no export")
	}
	return f.bridge.Export(ctx, items, opts)
}

func (f *fakeTranslator) Lookup(ctx context.Context, id string) (*translate.LookupResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lookups = append(f.lookups, id)
	items, ok := f.found[id]
	if !ok {
		return nil, translate.ErrNoTranslator
	}
	return &translate.LookupResult{Items: items}, nil
}

func freshApp(t *testing.T) (*App, *fakeTranslator) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.sig().nav.Set("lib")
	a.sig().sideW.Set(220)
	t.Cleanup(a.closeAllTabs)
	a.ft.src = func(context.Context, importer.TextRequest) (string, int, error) { return "", 0, importer.ErrNoText }
	fake := &fakeTranslator{found: map[string][]translate.Item{}}
	a.imp.translator = func(context.Context) (translate.Translator, func(), error) { return fake, func() {}, nil }
	a.load()
	return a, fake
}

func reopen(t *testing.T, a *App) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(a.dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func copyFixture(t *testing.T, fixture, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "recognize", "testdata", fixture))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func itemByTitle(t *testing.T, st *store.Store, title string) connector.Item {
	t.Helper()
	items, err := st.Items(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Data.Title == title {
			return it
		}
	}
	t.Fatalf("no item titled %q", title)
	return connector.Item{}
}

func pending(t *testing.T, st *store.Store, key string) {
	t.Helper()
	obj, ok, err := st.GetObject(context.Background(), stsync.Library{Type: stsync.UserLibrary, ID: 1}, stsync.TypeItem, key)
	if err != nil || !ok || obj.Synced {
		t.Fatalf("%s must be stored and pending sync: %+v %v %v", key, obj, ok, err)
	}
}

func addColl(t *testing.T, a *App, key, name string) int64 {
	t.Helper()
	lib := stsync.Library{Type: stsync.UserLibrary, ID: 1}
	if err := a.st.PutObject(context.Background(), lib, stsync.TypeCollection, &stsync.Object{Key: key, Version: 1, Data: map[string]any{"key": key, "name": name}}); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	for _, c := range a.sig().colls.Peek() {
		if c.Name == name {
			return c.ID
		}
	}
	t.Fatalf("collection %q not loaded", name)
	return 0
}

func addBook(t *testing.T, a *App, title, last, date string) connector.Item {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book", Title: title,
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Tomás", LastName: last}},
		Extra:    map[string]any{"date": date},
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return saved[0]
}

func center(t *testing.T, tt *ui.Tester, str string) (float32, float32) {
	t.Helper()
	r, ok := tt.Find(str)
	if !ok {
		t.Fatalf("%q not shown: %v", str, tt.Texts())
	}
	return r.X + r.W/2, r.Y + r.H/2
}

func TestDropFilesImportsStandaloneAttachments(t *testing.T) {
	a, fake := freshApp(t)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	pdf := copyFixture(t, "plain.pdf", "notas.pdf")
	txt := filepath.Join(t.TempDir(), "leeme.txt")
	os.WriteFile(txt, []byte("hola"), 0o644)
	if !tt.DropFiles(ui.Point{X: 400, Y: 500}, pdf, txt) {
		t.Fatal("the item list did not take the files")
	}
	a.settle()
	tt.Frame()
	if len(fake.lookups) != 0 {
		t.Fatalf("plain.pdf has no identifier on pages 1-2, lookups %v", fake.lookups)
	}
	if !strings.Contains(a.status, "未找到匹配的参考文献") {
		t.Fatalf("status %q", a.status)
	}
	for _, st := range []*store.Store{a.st, reopen(t, a)} {
		att := itemByTitle(t, st, "notas.pdf")
		if att.Data.LinkMode != "imported_file" || att.Data.ContentType != "application/pdf" || att.Data.Filename != "notas.pdf" || att.Data.ParentItem != "" {
			t.Fatalf("pdf attachment %+v", att.Data)
		}
		pending(t, st, att.Key)
		got, err := os.ReadFile(filepath.Join(a.dir, "storage", att.Key, "notas.pdf"))
		want, _ := os.ReadFile(pdf)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("stored file: %v", err)
		}
		txtAtt := itemByTitle(t, st, "leeme.txt")
		if txtAtt.Data.ContentType != "text/plain" {
			t.Fatalf("txt content type %q", txtAtt.Data.ContentType)
		}
		rows, _ := st.ListItems(store.CollAll, "title", false, 0)
		if len(rows) != 2 {
			t.Fatalf("standalone attachments listed: %+v", rows)
		}
	}
	if !tt.HasText("notas.pdf") || !tt.HasText("leeme.txt") {
		t.Fatalf("list shows the new attachments: %v", tt.Texts())
	}
}

func TestDropOnItemAddsRenamedChild(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Discurso de la lluvia", "Elguera", "1977")
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	x, y := center(t, tt, "Discurso de la lluvia")
	if !tt.DropFiles(ui.Point{X: x, Y: y}, copyFixture(t, "plain.pdf", "scan 01.pdf")) {
		t.Fatal("row did not take the file")
	}
	a.settle()
	tt.Frame()
	for _, st := range []*store.Store{a.st, reopen(t, a)} {
		kids, err := st.Children(context.Background(), 1, book.Key)
		if err != nil || len(kids) != 1 {
			t.Fatalf("children %v %v", kids, err)
		}
		att := kids[0].Data
		want := "Elguera - 1977 - Discurso de la lluvia.pdf"
		if att.Title != "PDF" || att.Filename != want || att.Collections != nil {
			t.Fatalf("child attachment %+v", att)
		}
		if _, err := os.Stat(filepath.Join(a.dir, "storage", kids[0].Key, want)); err != nil {
			t.Fatal("renamed file missing:", err)
		}
		if _, err := os.Stat(filepath.Join(a.dir, "storage", kids[0].Key, "scan 01.pdf")); err == nil {
			t.Fatal("old file name still on disk")
		}
		pending(t, st, kids[0].Key)
		if rows, _ := st.ListItems(store.CollAll, "title", false, 0); len(rows) != 1 {
			t.Fatalf("child is not a list row: %+v", rows)
		}
	}
	if a.st.Pref("autoRenameFiles", "true") != "true" {
		t.Fatal("pref changed")
	}
	if !strings.Contains(a.status, "文件已重命名为") {
		t.Fatalf("status %q", a.status)
	}
}

func TestDropOnCollectionImportsIntoIt(t *testing.T) {
	a, fake := freshApp(t)
	cid := addColl(t, a, "COLL0001", "Poesía")
	fake.parsed = []translate.Item{
		{"itemType": "book", "title": "Libro importado", "key": "AAAA1111"},
		{"itemType": "note", "note": "<p>nota</p>", "parentItem": "AAAA1111"},
	}
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	x, y := center(t, tt, "Poesía")
	bib := filepath.Join(t.TempDir(), "refs.bib")
	os.WriteFile(bib, []byte("@book{a, title={Libro importado}}"), 0o644)
	if !tt.DropFiles(ui.Point{X: x, Y: y}, copyFixture(t, "plain.pdf", "suelto.pdf"), bib) {
		t.Fatal("collection did not take the files")
	}
	a.settle()
	if len(fake.imports) != 1 || fake.imports[0] != "refs.bib" {
		t.Fatalf(".bib goes through the import translators: %v", fake.imports)
	}
	for _, st := range []*store.Store{a.st, reopen(t, a)} {
		ids, err := st.TopItemIDs(cid)
		if err != nil || len(ids) != 2 {
			t.Fatalf("collection items %v %v", ids, err)
		}
		book := itemByTitle(t, st, "Libro importado")
		if len(book.Data.Collections) != 1 || book.Data.Collections[0] != "COLL0001" {
			t.Fatalf("imported book collections %v", book.Data.Collections)
		}
		if kids, _ := st.Children(context.Background(), 1, book.Key); len(kids) != 1 || kids[0].Data.ItemType != "note" {
			t.Fatalf("imported note %+v", kids)
		}
		att := itemByTitle(t, st, "suelto.pdf")
		if len(att.Data.Collections) != 1 {
			t.Fatalf("attachment collections %v", att.Data.Collections)
		}
	}
	x, y = center(t, tt, "回收站")
	if tt.DropFiles(ui.Point{X: x, Y: y}, copyFixture(t, "plain.pdf", "basura.pdf")) {
		t.Fatal("trash takes no files")
	}
}

func lookupItem() translate.Item {
	return translate.Item{
		"itemType": "journalArticle", "title": "A Study of Things", "date": "2020-03",
		"DOI": "10.1234/jt.2020.0042", "publicationTitle": "Journal of Testing",
		"creators":    []any{map[string]any{"creatorType": "author", "firstName": "Jane", "lastName": "Doe"}, map[string]any{"creatorType": "author", "firstName": "Li", "lastName": "Wang"}},
		"attachments": []any{map[string]any{"title": "Full Text", "url": "https://example.org/x.pdf"}},
	}
}

func TestDroppedPDFGetsMetadata(t *testing.T) {
	a, fake := freshApp(t)
	addColl(t, a, "COLL0001", "Poesía")
	fake.found["10.1234/jt.2020.0042"] = []translate.Item{lookupItem()}
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	x, y := center(t, tt, "Poesía")
	if !tt.DropFiles(ui.Point{X: x, Y: y}, copyFixture(t, "doi.pdf", "download.pdf")) {
		t.Fatal("drop not taken")
	}
	a.settle()
	tt.Frame()
	if len(fake.lookups) != 1 || fake.lookups[0] != "10.1234/jt.2020.0042" {
		t.Fatalf("lookups %v", fake.lookups)
	}
	for _, st := range []*store.Store{a.st, reopen(t, a)} {
		parent := itemByTitle(t, st, "A Study of Things")
		if parent.Data.ItemType != "journalArticle" || parent.Data.Field("DOI") != "10.1234/jt.2020.0042" || len(parent.Data.Collections) != 1 {
			t.Fatalf("parent %+v", parent.Data)
		}
		if _, ok := parent.Data.Extra["attachments"]; ok {
			t.Fatal("lookup attachments must not be stored as a field")
		}
		pending(t, st, parent.Key)
		kids, _ := st.Children(context.Background(), 1, parent.Key)
		if len(kids) != 1 {
			t.Fatalf("children %+v", kids)
		}
		att := kids[0].Data
		want := "Doe 和 Wang - 2020 - A Study of Things.pdf"
		if att.Title != "PDF" || att.Filename != want || len(att.Collections) != 0 {
			t.Fatalf("attachment %+v", att)
		}
		if _, err := os.Stat(filepath.Join(a.dir, "storage", kids[0].Key, want)); err != nil {
			t.Fatal(err)
		}
		pending(t, st, kids[0].Key)
		rows, _ := st.ListItems(store.CollAll, "title", false, 0)
		if len(rows) != 1 || rows[0].Title != "A Study of Things" {
			t.Fatalf("list after recognition %+v", rows)
		}
	}
	if !strings.Contains(a.status, "元数据抓取完成") {
		t.Fatalf("status %q", a.status)
	}
	if !tt.HasText("A Study of Things") {
		t.Fatalf("list shows the new parent: %v", tt.Texts())
	}
}

func TestRecognizeFromContextMenu(t *testing.T) {
	a, fake := freshApp(t)
	a.st.SetPref("autoRecognizeFiles", "false")
	fake.found["ISBN 9788437624129"] = []translate.Item{{"itemType": "book", "title": "Poesía completa", "date": "1999", "ISBN": "9788437624129",
		"creators": []any{map[string]any{"creatorType": "editor", "lastName": "Ibarra"}}}}
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	tt.DropFiles(ui.Point{X: 400, Y: 500}, copyFixture(t, "isbn.pdf", "libro.pdf"))
	a.settle()
	tt.Frame()
	if len(fake.lookups) != 0 {
		t.Fatal("auto recognition is off")
	}
	if err := tt.RightClick("libro.pdf"); err != nil {
		t.Fatal(err)
	}
	if err := choosePopover(tt, "检索元数据"); err != nil {
		t.Fatalf("%v, menu %v", err, tt.Texts())
	}
	a.settle()
	tt.Frame()
	st := reopen(t, a)
	parent := itemByTitle(t, st, "Poesía completa")
	kids, _ := st.Children(context.Background(), 1, parent.Key)
	if len(kids) != 1 || kids[0].Data.Filename != "Ibarra - 1999 - Poesía completa.pdf" {
		t.Fatalf("children %+v", kids)
	}
}

func TestRenameFromContextMenu(t *testing.T) {
	a, _ := freshApp(t)
	a.st.SetPref("autoRenameFiles", "false")
	book := addBook(t, a, "Geografía de la niebla", "Elguera", "1992")
	ctx := context.Background()
	lib := dropTarget{lib: 1, parent: book.Key}
	att, err := a.attachFile(ctx, lib, copyFixture(t, "plain.pdf", "frio.pdf"), false)
	if err != nil {
		t.Fatal(err)
	}
	linkedPath := copyFixture(t, "plain.pdf", "enlazado.pdf")
	linked, err := a.attachFile(ctx, lib, linkedPath, true)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	pid, _ := a.st.ItemIDByKey(1, book.Key)
	a.lv().open.Add(pid)
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	_, py := center(t, tt, "Geografía de la niebla")
	_, ly := center(t, tt, "enlazado.pdf")
	aid, _ := a.st.ItemIDByKey(1, att.Key)
	lid, _ := a.st.ItemIDByKey(1, linked.Key)
	pitch := (ly - py) / float32(a.rowOf(lid)-a.rowOf(pid))
	tt.RightClickAt(ui.Point{X: 300, Y: py + pitch*float32(a.rowOf(aid)-a.rowOf(pid))})
	if err := choosePopover(tt, "按上级元数据重命名文件"); err != nil {
		t.Fatalf("%v, menu %v", err, tt.Texts())
	}
	a.settle()
	tt.Frame()
	if err := tt.RightClick("enlazado.pdf"); err != nil {
		t.Fatalf("%v %v", err, tt.Texts())
	}
	if err := choosePopover(tt, "按上级元数据重命名文件"); err != nil {
		t.Fatal(err)
	}
	a.settle()
	want := "Elguera - 1992 - Geografía de la niebla.pdf"
	st := reopen(t, a)
	got, _ := st.Item(ctx, 1, att.Key)
	if got.Data.Filename != want {
		t.Fatalf("stored filename %q", got.Data.Filename)
	}
	if _, err := os.Stat(filepath.Join(a.dir, "storage", att.Key, want)); err != nil {
		t.Fatal(err)
	}
	pending(t, st, att.Key)
	gotLinked, _ := st.Item(ctx, 1, linked.Key)
	if p, _ := gotLinked.Data.Extra["path"].(string); p != filepath.Join(filepath.Dir(linkedPath), want) {
		t.Fatalf("linked path %q", p)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(linkedPath), want)); err != nil {
		t.Fatal(err)
	}
}

func TestAddAttachmentsFromItemMenu(t *testing.T) {
	a, _ := freshApp(t)
	book := addBook(t, a, "Aguas del invierno", "Elguera", "2003")
	file := copyFixture(t, "plain.pdf", "arden.pdf")
	var asked []mygo.OpenDialogOptions
	a.imp.openDlg = func(o mygo.OpenDialogOptions) ([]string, error) {
		asked = append(asked, o)
		return []string{file}, nil
	}
	var revealed []string
	a.imp.reveal = func(p string) { revealed = append(revealed, p) }
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.Frame()
	for _, item := range []string{"附加文件…", "附加文件链接…"} {
		if err := tt.RightClick("Aguas del invierno"); err != nil {
			t.Fatal(err)
		}
		if err := choosePopover(tt, "添加附件", item); err != nil {
			t.Fatalf("%v, menu %v", err, tt.Texts())
		}
		a.settle()
		tt.Frame()
	}
	if len(asked) != 2 || asked[0].Title != "附加文件" || asked[1].Title != "附加文件链接" {
		t.Fatalf("dialogs %+v", asked)
	}
	if err := tt.RightClick("Aguas del invierno"); err != nil {
		t.Fatal(err)
	}
	if err := choosePopover(tt, "添加附件", "添加网页链接…"); err != nil {
		t.Fatal(err)
	}
	if a.imp.uri == nil {
		t.Fatal("link dialog not opened")
	}
	ut := newV1Tester(t, a.uriView, 460, 170)
	a.imp.uri.url = "example.org/elguera"
	a.imp.uri.title = "Entrevista"
	bumpRev(a.imp.sig(a).uriRev)
	ut.Frame()
	if !ut.HasText("链接:") || !ut.HasText("标题:") {
		t.Fatalf("uri dialog %v", ut.Texts())
	}
	if err := ut.Click("确定"); err != nil {
		t.Fatal(err)
	}
	if a.imp.uri != nil {
		t.Fatalf("dialog still open: %q", a.imp.uri.msg)
	}
	ctx := context.Background()
	for _, st := range []*store.Store{a.st, reopen(t, a)} {
		kids, _ := st.Children(ctx, 1, book.Key)
		modes := map[string]connector.ItemData{}
		for _, k := range kids {
			modes[k.Data.LinkMode] = k.Data
			pending(t, st, k.Key)
		}
		if len(kids) != 3 || modes["imported_file"].Title != "PDF" || modes["linked_url"].URL != "http://example.org/elguera" || modes["linked_url"].Title != "Entrevista" {
			t.Fatalf("children %+v", modes)
		}
		if p, _ := modes["linked_file"].Extra["path"].(string); p != file && !strings.HasPrefix(filepath.Base(p), "Elguera") {
			t.Fatalf("linked file path %q", p)
		}
		if modes["linked_file"].Title != "arden.pdf" {
			t.Fatalf("second PDF keeps the file name as title: %+v", modes["linked_file"])
		}
	}
	if err := tt.RightClick("Aguas del invierno"); err != nil {
		t.Fatal(err)
	}
	if err := choosePopover(tt, revealLabel()); err != nil {
		t.Fatalf("%v %v", err, tt.Texts())
	}
	if len(revealed) != 1 || !strings.HasPrefix(revealed[0], filepath.Join(a.dir, "storage")) || filepath.Ext(revealed[0]) != ".pdf" {
		t.Fatalf("revealed %v", revealed)
	}
}

func TestQuickCopyShortcuts(t *testing.T) {
	a, _ := freshApp(t)
	addBook(t, a, "Lienzos de sombra", "Elguera", "1986")
	var mu sync.Mutex
	var asked []bool
	var got []map[string]any
	a.imp.quote = func(ctx context.Context, items []map[string]any, citation bool) (*cite.Content, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, citation)
		got = items
		if citation {
			return &cite.Content{Text: "(Elguera 1986)", HTML: "(Elguera 1986)"}, nil
		}
		return &cite.Content{Text: "Elguera, A. (1986). Lápidas.", HTML: "<div class=\"csl-entry\">Elguera, A. (1986). <i>Lápidas</i>.</div>"}, nil
	}
	var clip []cite.Content
	a.imp.clip = func(c cite.Content) error { clip = append(clip, c); return nil }
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			a.bindKeyShortcuts()
			a.mainTestView()
		})
	}, 1240, 780)
	tt.Frame()
	if err := tt.Click("Lienzos de sombra"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	a.settle()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyA)
	a.settle()
	if len(asked) != 2 || asked[0] || !asked[1] {
		t.Fatalf("⌘⇧C copies the bibliography, ⌘⇧A the citation: %v", asked)
	}
	if len(clip) != 2 || !strings.Contains(clip[0].HTML, "<i>Lápidas</i>") || clip[1].Text != "(Elguera 1986)" {
		t.Fatalf("clipboard %+v", clip)
	}
	data, _ := got[0]["data"].(map[string]any)
	if data["title"] != "Lienzos de sombra" || data["date"] != "1986" || data["itemType"] != "book" {
		t.Fatalf("item data %+v", got[0])
	}
	if !strings.Contains(a.status, "已复制引注") {
		t.Fatalf("status %q", a.status)
	}
	a.copyCitation(true)
	a.settle()
	if len(asked) != 3 || asked[2] {
		t.Fatalf("menu bibliography %v", asked)
	}
}

func (a *App) settle() {
	for {
		a.imp.wg.Wait()
		a.imp.mu.Lock()
		q := a.imp.queue
		a.imp.queue = nil
		a.imp.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, f := range q {
			f()
		}
	}
}

func choosePopover(tt *ui.Tester, path ...string) error {
	tt.Frame()
	for _, p := range path {
		if err := tt.Click(p); err != nil {
			return err
		}
		tt.Frame()
	}
	return nil
}

func TestDropOnStatusAndRatingCellsAddsChild(t *testing.T) {
	for i, col := range []struct{ kind, head string }{{essStatusKind, "状态"}, {essRatingKind, "评级"}} {
		a, _ := freshApp(t)
		book := addBook(t, a, "Discurso de la lluvia", "Elguera", "1977")
		a.colOn = map[string]bool{"title": true, "creators": true, essStatusKind: true, essRatingKind: true}
		a.tblCols = a.visibleColumns()
		tt := newV1Tester(t, a.mainTestView, 1240, 780)
		tt.Frame()
		head, ok := tt.Find(col.head)
		if !ok {
			t.Fatalf("missing %s header: %v", col.head, tt.Texts())
		}
		_, y := center(t, tt, "Discurso de la lluvia")
		if !tt.DropFiles(ui.Point{X: head.X + head.W/2, Y: y}, copyFixture(t, "plain.pdf", "scan 0"+string(rune('1'+i))+".pdf")) {
			t.Fatalf("%s cell did not take the file", col.head)
		}
		a.settle()
		tt.Frame()
		kids, err := a.st.Children(context.Background(), 1, book.Key)
		if err != nil || len(kids) != 1 {
			t.Fatalf("drop on %s cell: children %v %v", col.head, kids, err)
		}
	}
}

func TestRenameItemWaitsForInFlightFullTextExtraction(t *testing.T) {
	a, _ := freshApp(t)
	a.st.SetPref("autoRenameFiles", "false")
	started := make(chan struct{})
	release := make(chan struct{})
	var startOnce sync.Once
	a.ft.src = func(ctx context.Context, req importer.TextRequest) (string, int, error) {
		startOnce.Do(func() { close(started) })
		<-release
		return "indexed body text", 1, nil
	}
	book := addBook(t, a, "Geografía de la niebla", "Elguera", "1992")
	ctx := context.Background()
	att, err := a.attachFile(ctx, dropTarget{lib: 1, parent: book.Key}, copyFixture(t, "plain.pdf", "frio.pdf"), false)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("fulltext extraction did not start")
	}

	type renameRes struct {
		name string
		err  error
	}
	renameDone := make(chan renameRes, 1)
	go func() {
		name, err := a.renameItem(ctx, 1, att.Key)
		renameDone <- renameRes{name: name, err: err}
	}()

	select {
	case res := <-renameDone:
		close(release)
		a.settle()
		t.Fatalf("renameItem completed while fulltext extraction was still in flight: name=%q err=%v", res.name, res.err)
	case <-time.After(50 * time.Millisecond):
	}

	oldPath := filepath.Join(a.dir, "storage", att.Key, "frio.pdf")
	if _, err := os.Stat(oldPath); err != nil {
		close(release)
		a.settle()
		t.Fatalf("source file moved during in-flight fulltext extraction: %v", err)
	}

	close(release)
	var res renameRes
	select {
	case res = <-renameDone:
	case <-time.After(3 * time.Second):
		t.Fatal("renameItem did not finish after fulltext extraction released")
	}
	a.settle()

	want := "Elguera - 1992 - Geografía de la niebla.pdf"
	if res.err != nil {
		t.Fatalf("renameItem error: %v", res.err)
	}
	if res.name != want {
		t.Fatalf("renameItem name = %q, want %q", res.name, want)
	}
	if _, err := os.Stat(filepath.Join(a.dir, "storage", att.Key, want)); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}
	aid, _ := a.st.ItemIDByKey(1, att.Key)
	if ok, err := a.st.HasFullText(aid); err != nil || !ok {
		t.Fatalf("expected fulltext indexed after serialized rename: ok=%v err=%v", ok, err)
	}
}

func TestRenameItemRetriesTransientOSLock(t *testing.T) {
	a, _ := freshApp(t)
	a.st.SetPref("autoRenameFiles", "false")
	book := addBook(t, a, "Geografía de la niebla", "Elguera", "1992")
	ctx := context.Background()
	att, err := a.attachFile(ctx, dropTarget{lib: 1, parent: book.Key}, copyFixture(t, "plain.pdf", "frio.pdf"), false)
	if err != nil {
		t.Fatal(err)
	}
	a.settle()

	oldPath := filepath.Join(a.dir, "storage", att.Key, "frio.pdf")
	dir := filepath.Dir(oldPath)
	unlocked := make(chan struct{})
	if runtime.GOOS == "windows" {
		f, err := os.Open(oldPath)
		if err != nil {
			t.Fatal(err)
		}
		var closeOnce sync.Once
		release := func() { closeOnce.Do(func() { _ = f.Close() }) }
		t.Cleanup(release)
		go func() {
			time.Sleep(50 * time.Millisecond)
			release()
			close(unlocked)
		}()
	} else {
		if os.Geteuid() == 0 {
			t.Skip("root ignores directory permission lock")
		}
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		go func() {
			time.Sleep(50 * time.Millisecond)
			_ = os.Chmod(dir, 0o755)
			close(unlocked)
		}()
	}
	defer func() { <-unlocked }()

	want := "Elguera - 1992 - Geografía de la niebla.pdf"
	name, err := a.renameItem(ctx, 1, att.Key)
	if err != nil {
		t.Fatalf("renameItem failed under transient OS lock: %v", err)
	}
	if name != want {
		t.Fatalf("renameItem name = %q, want %q", name, want)
	}
	if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}
}
