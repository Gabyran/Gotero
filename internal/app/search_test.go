package app

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

var fixtureLib = sync.Library{Type: sync.UserLibrary, ID: 1}

func searchApp(t *testing.T) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "gotero.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, fixtureLib, typ, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	tag := func(names ...string) []any {
		var out []any
		for _, n := range names {
			out = append(out, map[string]any{"tag": n})
		}
		return out
	}
	author := func(first, last string) []any {
		return []any{map[string]any{"creatorType": "author", "firstName": first, "lastName": last}}
	}
	put(sync.TypeCollection, "COLLPOES", map[string]any{"name": "Poesía"})
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	put(sync.TypeItem, "ITEMAAAA", map[string]any{"itemType": "book", "dateAdded": now, "title": "Geografía de la niebla", "date": "1992",
		"creators": author("Tomás", "Elguera"), "tags": tag("poesía", "/done"), "collections": []any{"COLLPOES"}})
	put(sync.TypeItem, "ATTAAAAA", map[string]any{"itemType": "attachment", "parentItem": "ITEMAAAA", "title": "Full Text PDF",
		"linkMode": "imported_file", "contentType": "application/pdf", "filename": "a.pdf"})
	put(sync.TypeItem, "NOTEAAAA", map[string]any{"itemType": "note", "parentItem": "ITEMAAAA", "note": "<p>Sobre la nieve</p>"})
	put(sync.TypeItem, "NOTEAAA2", map[string]any{"itemType": "note", "parentItem": "ITEMAAAA", "note": "<p>Otra nota</p>"})
	put(sync.TypeItem, "ITEMBBBB", map[string]any{"itemType": "journalArticle", "dateAdded": now, "title": "La sombra del relojero", "date": "1914",
		"creators": author("Miguel de", "Ondarre"), "tags": tag("novela", "/reading")})
	put(sync.TypeItem, "ITEMCCCC", map[string]any{"itemType": "book", "dateAdded": now, "title": "La casa de los espejos", "date": "1963",
		"creators": author("Bruno", "Queralt"), "collections": []any{"COLLPOES"},
		"tags": append(tag("novela", "poesía"), map[string]any{"tag": "importado", "type": 1})})
	att := itemID(t, st, "ATTAAAAA")
	if err := st.SetItemFullText(att, "实力文本\n摘 要：陆怀川在《雾港手记》中使用现实和虚幻交织的手法。"); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureFulltextIndex(); err != nil {
		t.Fatal(err)
	}
	if err := st.SetTagColors([]store.TagColor{{Name: "/done", Color: "#6d9b7e"}, {Name: "/reading", Color: "#c8963a"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveSearch("", "Novelas", []store.Condition{{Condition: "tag", Operator: "is", Value: "novela"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.load()
	return a, path
}

func itemID(t *testing.T, st *store.Store, key string) int64 {
	t.Helper()
	r, err := st.Query(`SELECT id FROM items WHERE key=?`, key)
	if err != nil || !r.Next() {
		t.Fatalf("item %s: %v", key, err)
	}
	return r.Int("id")
}

func shownTitles(a *App) []string {
	var out []string
	for _, r := range a.items {
		out = append(out, r.Title)
	}
	slices.Sort(out)
	return out
}

func quick(a *App, mode, q string) {
	a.srch.mode = mode
	a.srch.text = q
	a.runFilter()
}

func TestQuickSearchModesInMainList(t *testing.T) {
	a, _ := searchApp(t)
	tt := ui.NewTester(a.view, 1240, 780)
	cases := []struct {
		mode, q string
		want    []string
	}{
		{store.ModeTitleCreatorYear, "elguera", []string{"Geografía de la niebla"}},
		{store.ModeTitleCreatorYear, "1914", []string{"La sombra del relojero"}},
		{store.ModeTitleCreatorYear, "nieve", nil},
		{store.ModeFields, "novela", []string{"La casa de los espejos", "La sombra del relojero"}},
		{store.ModeFields, "nieve", []string{"Geografía de la niebla"}},
		{store.ModeFields, "陆怀川", nil},
		{store.ModeEverything, "陆怀川", []string{"Geografía de la niebla"}},
		{store.ModeEverything, "摘要", []string{"Geografía de la niebla"}},
		{store.ModeEverything, "", []string{"Geografía de la niebla", "La casa de los espejos", "La sombra del relojero"}},
	}
	for _, c := range cases {
		quick(a, c.mode, c.q)
		tt.Frame()
		if got := shownTitles(a); !slices.Equal(got, c.want) {
			t.Errorf("%s %q: got %v want %v", c.mode, c.q, got, c.want)
		}
	}
	parent, note, other := itemID(t, a.st, "ITEMAAAA"), itemID(t, a.st, "NOTEAAAA"), itemID(t, a.st, "NOTEAAA2")
	att := itemID(t, a.st, "ATTAAAAA")
	quick(a, store.ModeFields, "nieve")
	tt.Frame()
	if !a.rows.Open.Has(parent) {
		t.Fatal("parent of matching note not expanded")
	}
	if !tt.HasText("Sobre la nieve") || !tt.HasText("Otra nota") {
		t.Fatalf("children not shown: %v", tt.Texts())
	}
	if a.dimmed(note) || !a.dimmed(other) || !a.dimmed(parent) || !a.dimmed(att) {
		t.Errorf("dimming: note %v other %v parent %v att %v", a.dimmed(note), a.dimmed(other), a.dimmed(parent), a.dimmed(att))
	}
	quick(a, store.ModeEverything, "陆怀川")
	tt.Frame()
	if !a.rows.Open.Has(parent) || a.dimmed(att) || !a.dimmed(note) {
		t.Errorf("fulltext child: open %v att dim %v note dim %v", a.rows.Open.Has(parent), a.dimmed(att), a.dimmed(note))
	}
	quick(a, store.ModeEverything, "")
	tt.Frame()
	if a.rows.Open.Has(parent) || a.dimmed(parent) {
		t.Error("clearing the search should collapse and undim")
	}
	quick(a, store.ModeTitleCreatorYear, "elguera")
	a.sortBy = ui.SortOrder{Column: "date"}
	tt.Frame()
	tt.Frame()
	if got := shownTitles(a); !slices.Equal(got, []string{"Geografía de la niebla"}) || a.srch.text != "elguera" {
		t.Errorf("sorting dropped the search: %v %q", got, a.srch.text)
	}
}

func libraryRowAt(t *testing.T, tt *ui.Tester, a *App) (float32, float32) {
	t.Helper()
	find := func(s string) ui.Rect {
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("sidebar lacks %q", s)
		}
		return r
	}
	u, b := find("未分类条目"), find("回收站")
	rows := slices.Index(a.navKids("lib"), "unfiled") + 1
	if rows < 1 {
		t.Fatal("sidebar lacks unfiled")
	}
	rowH := b.Y - u.Y
	return u.X + 20, u.Y + u.H/2 - float32(rows)*rowH
}

func clickLibraryRow(t *testing.T, tt *ui.Tester, a *App) {
	t.Helper()
	tt.ClickAt(libraryRowAt(t, tt, a))
	tt.Frame()
}

func TestQuickSearchStaysInScope(t *testing.T) {
	a, _ := searchApp(t)
	tt := ui.NewTester(a.view, 1240, 780)
	if err := tt.Click("Poesía"); err != nil {
		t.Fatal(err)
	}
	if a.cur.kind != "coll" {
		t.Fatalf("scope %v", a.cur)
	}
	quick(a, store.ModeFields, "novela")
	tt.Frame()
	if got := shownTitles(a); !slices.Equal(got, []string{"La casa de los espejos"}) {
		t.Errorf("collection scope: %v", got)
	}
	clickLibraryRow(t, tt, a)
	if a.srch.text != "" || len(a.items) != 3 {
		t.Errorf("changing scope should clear the search: %q %d", a.srch.text, len(a.items))
	}
}

func TestAdvancedSearchCombinesAndSaves(t *testing.T) {
	a, path := searchApp(t)
	a.initAdvanced("")
	tt := ui.NewTester(a.advView, 720, 560)
	for _, want := range []string{"匹配", "条件：", "搜索子分类", "只显示根级条目", "包含匹配项的上级和子条目", "搜索", "保存搜索"} {
		if !tt.HasText(want) {
			t.Fatalf("advanced search missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("添加条件"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.srch.adv.conds) != 2 {
		t.Fatalf("conditions %d", len(a.srch.adv.conds))
	}
	a.srch.adv.conds[0] = advCond{cond: "tag", op: "is", val: "novela", unit: "days"}
	a.srch.adv.conds[1] = advCond{cond: "creator", op: "contains", val: "ondarre", unit: "days"}
	tt.Frame()
	if err := tt.Click("搜索"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.srch.adv.results) != 1 || a.srch.adv.results[0].Title != "La sombra del relojero" || !tt.HasText("La sombra del relojero") {
		t.Fatalf("match all: %+v", a.srch.adv.results)
	}
	a.srch.adv.any = true
	tt.Frame()
	tt.Click("搜索")
	tt.Frame()
	if len(a.srch.adv.results) != 2 {
		t.Fatalf("match any: %+v", a.srch.adv.results)
	}
	a.srch.adv.any = false
	a.srch.adv.conds[1] = advCond{cond: "creator", op: "doesNotContain", val: "ondarre", unit: "days"}
	a.srch.adv.noKids = true
	tt.Click("搜索")
	tt.Frame()
	if len(a.srch.adv.results) != 1 || a.srch.adv.results[0].Title != "La casa de los espejos" {
		t.Fatalf("doesNotContain: %+v", a.srch.adv.results)
	}
	if err := tt.Click("保存搜索…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.srch.adv.naming || !tt.HasText("输入搜索结果的名称：") {
		t.Fatal("name prompt not shown")
	}
	a.srch.adv.draft = "Novelas sin Ondarre"
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	key := a.srch.adv.key
	if key == "" || a.cur.kind != "search" || a.cur.name != "Novelas sin Ondarre" {
		t.Fatalf("saved search not opened: key %q scope %v", key, a.cur)
	}
	if got := shownTitles(a); !slices.Equal(got, []string{"La casa de los espejos"}) {
		t.Errorf("saved search rows %v", got)
	}
	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	ss, err := st2.SavedSearchByKey(key)
	if err != nil || ss == nil {
		t.Fatalf("saved search not stored: %v", err)
	}
	want := []store.Condition{
		{Condition: "tag", Operator: "is", Value: "novela"},
		{Condition: "creator", Operator: "doesNotContain", Value: "ondarre"},
		{Condition: "recursive", Operator: "false"},
		{Condition: "noChildren", Operator: "true"},
		{Condition: "includeParentsAndChildren", Operator: "false"},
	}
	if !slices.Equal(ss.Conditions, want) {
		t.Fatalf("stored conditions %+v", ss.Conditions)
	}
	unsynced, _ := st2.UnsyncedKeys(context.Background(), fixtureLib, sync.TypeSearch)
	if !slices.Contains(unsynced, key) {
		t.Fatalf("saved search not pending sync: %v", unsynced)
	}
	a.initAdvanced(key)
	if a.srch.adv.name != "Novelas sin Ondarre" || len(a.srch.adv.conds) != 2 || !a.srch.adv.noKids || a.srch.adv.any {
		t.Fatalf("edit state %+v", a.srch.adv)
	}
	a.srch.adv.conds[1].op = "contains"
	a.srch.adv.name = "Novelas de Ondarre"
	tt.Frame()
	if !tt.HasText("名称:") {
		t.Fatal("edit mode has no name field")
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := shownTitles(a); !slices.Equal(got, []string{"La sombra del relojero"}) || a.cur.name != "Novelas de Ondarre" {
		t.Errorf("edited search shows %v as %q", got, a.cur.name)
	}
	a.initAdvanced("")
	a.srch.adv.conds[0] = advCond{cond: "dateAdded", op: "isInTheLast", num: "7", unit: "days"}
	tt.Frame()
	tt.Click("搜索")
	tt.Frame()
	if len(a.srch.adv.results) != 3 {
		t.Errorf("dateAdded in the last 7 days: %d", len(a.srch.adv.results))
	}
	a.srch.adv.conds[0] = advCond{cond: "collection", op: "is", val: a.srch.adv.collKeys[a.colls[0].ID], unit: "days"}
	tt.Frame()
	tt.Click("搜索")
	tt.Frame()
	if len(a.srch.adv.results) != 2 {
		t.Errorf("collection: %+v", a.srch.adv.results)
	}
	if err := tt.Click("移除条件"); err == nil && len(a.srch.adv.conds) != 1 {
		t.Errorf("single condition removed")
	}
}

func TestSavedSearchesInTree(t *testing.T) {
	a, path := searchApp(t)
	tt := ui.NewTester(a.view, 1240, 780)
	if !tt.HasText("Novelas") {
		t.Fatalf("saved search not in tree: %v", tt.Texts())
	}
	kids := a.navKids("lib")
	if i := slices.Index(kids, "duplicates"); i < 1 || kids[i-1] != fmt.Sprintf("search:%d", a.srch.saved[0].ID) {
		t.Fatalf("saved search should sit between collections and duplicates: %v", kids)
	}
	if err := tt.Click("Novelas"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cur.kind != "search" {
		t.Fatalf("scope %v", a.cur)
	}
	if got := shownTitles(a); !slices.Equal(got, []string{"La casa de los espejos", "La sombra del relojero"}) {
		t.Fatalf("saved search rows %v", got)
	}
	quick(a, store.ModeTitleCreatorYear, "espejos")
	tt.Frame()
	if got := shownTitles(a); !slices.Equal(got, []string{"La casa de los espejos"}) {
		t.Fatalf("quick search inside saved search %v", got)
	}
	clickLibraryRow(t, tt, a)
	if err := tt.RightClick("Novelas"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"编辑搜索", "重命名…", "删除搜索…"} {
		if !tt.HasText(want) {
			t.Fatalf("context menu %v missing %q", tt.Texts(), want)
		}
	}
	if err := tt.Click("重命名…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.srch.renaming {
		t.Fatal("rename dialog not open")
	}
	a.srch.renameName = "Novelas leídas"
	if err := tt.Click("确定"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Novelas leídas") || a.srch.saved[0].Name != "Novelas leídas" {
		t.Fatalf("rename not shown: %v", tt.Texts())
	}
	key := a.srch.saved[0].Key
	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if ss, _ := st2.SavedSearchByKey(key); ss == nil || ss.Name != "Novelas leídas" {
		t.Fatalf("rename not stored: %+v", ss)
	}
	st2.Close()
	if err := tt.RightClick("Novelas leídas"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("删除搜索…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("删除搜索") {
		t.Fatal("delete confirmation not shown")
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Novelas leídas") || a.cur.kind == "search" || len(a.srch.saved) != 0 {
		t.Fatalf("saved search still shown: %v", a.cur)
	}
	if ss, _ := a.st.SavedSearchByKey(key); ss != nil {
		t.Fatal("saved search not deleted")
	}
}

func TestTagSelectorIntersectionAndColors(t *testing.T) {
	a, path := searchApp(t)
	tt := ui.NewTester(a.view, 1240, 780)
	var names []string
	for _, s := range a.srch.shown {
		names = append(names, s.name)
	}
	if len(names) < 2 || names[0] != "/done" || names[1] != "/reading" {
		t.Fatalf("colored tags should come first: %v", names)
	}
	if !slices.Contains(names, "importado") {
		t.Fatalf("automatic tag hidden by default: %v", names)
	}
	if err := tt.Click("novela"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := shownTitles(a); !slices.Equal(got, []string{"La casa de los espejos", "La sombra del relojero"}) {
		t.Fatalf("one tag: %v", got)
	}
	if err := tt.Click("poesía"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := shownTitles(a); !slices.Equal(got, []string{"La casa de los espejos"}) {
		t.Fatalf("two tags should intersect: %v", got)
	}
	quick(a, store.ModeTitleCreatorYear, "niebla")
	tt.Frame()
	if len(a.items) != 0 {
		t.Fatalf("tags and search should intersect: %v", shownTitles(a))
	}
	quick(a, store.ModeTitleCreatorYear, "")
	if err := tt.Click("标签选择器操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("取消全选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.srch.tags) != 0 || len(a.items) != 3 {
		t.Fatalf("deselect all: %v %d", a.srch.tags, len(a.items))
	}
	tt.Click("标签选择器操作")
	tt.Frame()
	if err := tt.Click("显示自动标签"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, s := range a.srch.shown {
		if s.name == "importado" {
			t.Fatal("automatic tag still shown")
		}
	}
	tt.Click("La sombra del relojero")
	tt.Frame()
	parent := itemID(t, a.st, "ITEMAAAA")
	if err := tt.Click("Geografía de la niebla"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.selID != parent {
		t.Fatalf("selected %d", a.selID)
	}
	tt.Key(0, ui.Key2)
	tt.Frame()
	has := func(id int64, name string) bool {
		for _, tg := range a.srch.itemTags[id] {
			if tg.Name == name {
				return true
			}
		}
		return false
	}
	if !has(parent, "/reading") {
		t.Fatalf("key 2 did not add /reading: %v", a.srch.itemTags[parent])
	}
	tt.Key(0, ui.Key1)
	tt.Frame()
	if has(parent, "/done") {
		t.Fatal("key 1 did not remove /done")
	}
	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	d, err := st2.Detail(parent)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(d.Tags, "/reading") || slices.Contains(d.Tags, "/done") || !slices.Contains(d.Tags, "poesía") {
		t.Fatalf("stored tags %v", d.Tags)
	}
	unsynced, _ := st2.UnsyncedKeys(context.Background(), fixtureLib, sync.TypeItem)
	if !slices.Contains(unsynced, "ITEMAAAA") {
		t.Fatalf("tag change not pending sync: %v", unsynced)
	}
	if st2.Pref("tagSelector.showAutomatic", "") != "false" {
		t.Fatal("automatic tag setting not saved")
	}
}

func TestMigratedSavedSearchesRun(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.view, 1240, 780)
	if len(a.srch.saved) == 0 {
		t.Skip("library has no saved searches")
	}
	for _, ss := range a.srch.saved {
		if !tt.HasText(ss.Name) {
			t.Fatalf("tree missing saved search %q", ss.Name)
		}
		a.goNav(fmt.Sprintf("search:%d", ss.ID))
		tt.Frame()
		if a.cur.kind != "search" || a.status != "" {
			t.Fatalf("saved search %q: scope %v status %q", ss.Name, a.cur, a.status)
		}
	}
	a.goNav("lib")
	start := time.Now()
	quick(a, store.ModeEverything, "poesía")
	t.Logf("everything search in %v: %d rows", time.Since(start), len(a.items))
	if len(a.items) == 0 {
		t.Error("no rows for poesía")
	}
}
