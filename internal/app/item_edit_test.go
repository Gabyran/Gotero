//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	gsync "gotero/internal/sync"
)

var editLib = gsync.Library{Type: gsync.UserLibrary, ID: 1}

func editApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	items := map[string]map[string]any{
		"BOOK0001": {
			"itemType": "book", "title": "Geografía de la niebla", "date": "1992-05-00 May 1992", "publisher": "Vallmar", "numPages": "120",
			"series": "Libros del Tiempo",
			"creators": []any{
				map[string]any{"creatorType": "author", "lastName": "Elguera", "firstName": "Tomás"},
				map[string]any{"creatorType": "editor", "name": "Equipo Siruela"},
			},
			"tags":      []any{map[string]any{"tag": "poesía", "type": 1}, map[string]any{"tag": "frío"}},
			"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
		},
		"ART00001": {
			"itemType": "journalArticle", "title": "Selección de poemas", "date": "2001",
			"creators":  []any{map[string]any{"creatorType": "author", "lastName": "Fraguas", "firstName": "Elvira"}},
			"tags":      []any{map[string]any{"tag": "ensayo"}},
			"dateAdded": "2024-01-01T00:00:00Z", "dateModified": "2024-01-02T00:00:00Z",
		},
	}
	for key, data := range items {
		if err := st.PutObject(ctx, editLib, gsync.TypeItem, &gsync.Object{Key: key, Version: 5, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	host, err := plugin.NewHost(filepath.Join(dir, "plugins.toml"), filepath.Join(dir, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1, plugins: host}
	t.Cleanup(func() { a.st.Close() })
	a.load()
	return a, dir
}

func pickItem(t *testing.T, a *App, title string) {
	t.Helper()
	i := slices.IndexFunc(a.items, func(r store.Row) bool { return r.Title == title })
	if i < 0 {
		t.Fatalf("no row %q in %v", title, a.items)
	}
	a.selectItem(i)
}

func reloadApp(t *testing.T, a *App, dir string) *App {
	t.Helper()
	a.st.Close()
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	b := &App{dir: dir, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1, plugins: a.plugins}
	a.st = st
	b.load()
	return b
}

func itemData(t *testing.T, a *App, key string) (map[string]any, bool) {
	t.Helper()
	obj, _, err := a.st.GetObject(context.Background(), editLib, gsync.TypeItem, key)
	if err != nil {
		t.Fatal(err)
	}
	return obj.Data, obj.Synced
}

func editTester(a *App) *ui.Tester {
	tt := ui.NewTester(a.view, 1240, 1600)
	settle(tt, 6)
	return tt
}

func shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GOTERO_SHOTS")
	if dir == "" {
		return
	}
	tt.SetScale(2)
	settle(tt, 4)
	writeShot(t, tt, filepath.Join(dir, name))
	tt.SetScale(1)
	settle(tt, 2)
}

func click(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	if r, ok := tt.Find(s); ok {
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		settle(tt, 2)
	}
	if err := tt.Click(s); err != nil {
		t.Fatal(err, tt.Texts())
	}
	settle(tt, 3)
}

func hoverClick(t *testing.T, tt *ui.Tester, over, target string) {
	t.Helper()
	r, ok := tt.Find(over)
	if !ok {
		t.Fatalf("no %q in %v", over, tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	settle(tt, 3)
	click(t, tt, target)
}

func TestItemEditFieldEnterEscBlur(t *testing.T) {
	a, dir := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	tt := editTester(a)
	shot(t, tt, "edit-normal.png")
	for _, want := range []string{"出版社", "Vallmar", "系列编号", "添加摘要...", "添加日期", "修改日期"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}

	click(t, tt, "编辑出版社")
	if !tt.Focused("出版社") {
		t.Fatal("publisher input not focused")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Mirador")
	settle(tt, 2)
	shot(t, tt, "edit-field.png")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if v := fieldText(a.detail, "publisher"); v != "Mirador" {
		t.Fatalf("publisher = %q", v)
	}

	click(t, tt, "编辑出版社")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Quimera")
	tt.Key(0, ui.KeyEscape)
	settle(tt, 3)
	if v := fieldText(a.detail, "publisher"); v != "Mirador" {
		t.Fatalf("esc saved %q", v)
	}

	click(t, tt, "编辑系列编号")
	tt.Type("7")
	click(t, tt, "编辑总页数")
	if v := fieldText(a.detail, "seriesNumber"); v != "7" {
		t.Fatalf("blur did not save, seriesNumber = %q", v)
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt, 2)

	click(t, tt, "编辑日期")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("3 de marzo de 1993")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)

	click(t, tt, "编辑摘要")
	tt.Type("Primera línea")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("segunda")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)

	click(t, tt, "编辑条目标题")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Geografía de la niebla (1992)")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)

	data, synced := itemData(t, a, "BOOK0001")
	if synced {
		t.Fatal("edited item is still marked synced")
	}
	if data["dateModified"] == "2024-01-02T00:00:00Z" {
		t.Fatal("dateModified was not updated")
	}
	if data["date"] != "3 de marzo de 1993" {
		t.Fatalf("date stored as %q", data["date"])
	}
	if data["abstractNote"] != "Primera línea\nsegunda" {
		t.Fatalf("abstract = %q", data["abstractNote"])
	}

	b := reloadApp(t, a, dir)
	pickItem(t, b, "Geografía de la niebla (1992)")
	got := map[string]string{}
	for _, f := range []string{"publisher", "seriesNumber", "date", "abstractNote", "title"} {
		got[f] = fieldText(b.detail, f)
	}
	want := map[string]string{"publisher": "Mirador", "seriesNumber": "7", "date": "3 de marzo de 1993", "abstractNote": "Primera línea\nsegunda", "title": "Geografía de la niebla (1992)"}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("after reload %s = %q, want %q", k, got[k], v)
		}
	}
	if r := b.items[b.sel]; r.Date[:10] != "1993-03-03" {
		t.Fatalf("sort date %q", r.Date)
	}
}

func TestItemEditCreators(t *testing.T) {
	a, dir := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	tt := editTester(a)

	click(t, tt, "编辑第 1 个创建者名")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("A.")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if c := a.detail.Creators[0]; c.First != "A." || c.Last != "Elguera" {
		t.Fatalf("creator 1 = %+v", c)
	}

	hoverClick(t, tt, "编辑第 2 个创建者全称", "在第 2 个创建者后添加")
	if !tt.Focused("第 3 个创建者全称") {
		t.Fatal("new creator not focused")
	}
	tt.Type("Colectivo Ocnos")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if n := len(a.detail.Creators); n != 3 {
		t.Fatalf("creators = %+v", a.detail.Creators)
	}

	hoverClick(t, tt, "编辑第 3 个创建者全称", "第 3 个创建者显示两个输入框")
	if c := a.detail.Creators[2]; c.Mode != 0 || c.First != "Colectivo" || c.Last != "Ocnos" {
		t.Fatalf("mode switch = %+v", c)
	}

	hoverClick(t, tt, "编辑第 3 个创建者姓", "第 3 个创建者选项")
	shot(t, tt, "edit-creator-menu.png")
	click(t, tt, "移动到顶端")
	if a.detail.Creators[0].Last != "Ocnos" {
		t.Fatalf("top = %+v", a.detail.Creators)
	}

	hoverClick(t, tt, "编辑第 2 个创建者姓", "第 2 个创建者选项")
	click(t, tt, "下移")
	if a.detail.Creators[2].Last != "Elguera" {
		t.Fatalf("down = %+v", a.detail.Creators)
	}

	click(t, tt, "第 1 个创建者类型")
	click(t, tt, "译者")
	if a.detail.Creators[0].Role != "translator" {
		t.Fatalf("role = %+v", a.detail.Creators[0])
	}

	hoverClick(t, tt, "编辑第 2 个创建者全称", "移除第 2 个创建者")
	if n := len(a.detail.Creators); n != 2 {
		t.Fatalf("after remove %+v", a.detail.Creators)
	}
	if w := a.who[a.detail.ID]; w != "Ocnos 和 Elguera" && w == "" {
		t.Fatalf("list creator column = %q", w)
	}

	b := reloadApp(t, a, dir)
	pickItem(t, b, "Geografía de la niebla")
	cs := b.detail.Creators
	if len(cs) != 2 || cs[0].Last != "Ocnos" || cs[0].Role != "translator" || cs[1].Last != "Elguera" || cs[1].First != "A." {
		t.Fatalf("after reload %+v", cs)
	}
	if _, synced := itemData(t, b, "BOOK0001"); synced {
		t.Fatal("creator edit not pending sync")
	}
}

func TestItemEditTypeChange(t *testing.T) {
	a, dir := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	tt := editTester(a)

	a.ed.typeSel = "audioRecording"
	settle(tt, 4)
	if !a.ed.typeAsk || !tt.HasText("更改条目类型") {
		t.Fatalf("no loss prompt, texts %v", tt.Texts())
	}
	shot(t, tt, "edit-type-alert.png")
	click(t, tt, "取消")
	if a.detail.Type != "book" || a.ed.typeSel != "book" {
		t.Fatalf("cancel changed type to %s", a.detail.Type)
	}

	a.ed.typeSel = "case"
	settle(tt, 4)
	click(t, tt, "确定")
	if a.detail.Type != "case" {
		t.Fatalf("type = %s", a.detail.Type)
	}
	if v := fieldText(a.detail, "caseName"); v != "Geografía de la niebla" {
		t.Fatalf("caseName = %q", v)
	}
	if !tt.HasText("案例名") && !tt.HasText(fieldName("caseName")) {
		t.Fatalf("case fields not shown: %v", tt.Texts())
	}
	if i := a.index[a.detail.ID]; a.items[i].Title != "Geografía de la niebla" {
		t.Fatalf("list title = %q", a.items[i].Title)
	}

	b := reloadApp(t, a, dir)
	pickItem(t, b, "Geografía de la niebla")
	if b.detail.Type != "case" || fieldText(b.detail, "dateDecided") != "May 1992" {
		t.Fatalf("after reload %s %v", b.detail.Type, b.detail.Fields)
	}
	data, _ := itemData(t, b, "BOOK0001")
	if _, ok := data["publisher"]; ok {
		t.Fatal("publisher kept on case")
	}
	if err := gsync.MustSchema().ValidateItem(data); err != nil {
		t.Fatal(err)
	}
}

func TestItemEditTags(t *testing.T) {
	a, dir := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	tt := editTester(a)

	click(t, tt, "添加标签")
	tt.Type("lírica")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	if !slices.Contains(a.detail.Tags, "lírica") {
		t.Fatalf("tags = %v", a.detail.Tags)
	}
	if a.ed.key != "t:+" {
		t.Fatalf("enter did not open the next tag row, key %q", a.ed.key)
	}
	tt.Type("ens")
	settle(tt, 3)
	shot(t, tt, "edit-tags.png")
	tt.Key(0, ui.KeyEscape)
	settle(tt, 3)
	tt.Key(0, ui.KeyEscape)
	settle(tt, 3)
	if a.ed.key != "" {
		t.Fatalf("esc left %q editing", a.ed.key)
	}

	click(t, tt, "编辑标签 frío")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("invierno")
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)

	hoverClick(t, tt, "编辑标签 poesía", "移除标签 poesía")
	want := []string{"invierno", "lírica"}
	got := slices.Clone(a.detail.Tags)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("tags = %v", got)
	}
	if !slices.Contains(a.tags, "invierno") || slices.Contains(a.tags, "frío") {
		t.Fatalf("tag list not refreshed: %v", a.tags)
	}

	b := reloadApp(t, a, dir)
	pickItem(t, b, "Geografía de la niebla")
	got = slices.Clone(b.detail.Tags)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("after reload tags = %v", got)
	}
}
func TestItemEditReadOnlyInTrash(t *testing.T) {
	a, _ := editApp(t)
	pickItem(t, a, "Geografía de la niebla")
	a.cur.id = store.CollTrash
	tt := editTester(a)
	if _, ok := tt.Find("编辑出版社"); ok {
		t.Fatal("trash item is editable")
	}
}
