package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/sync"
)

func viewMenuSub(t *testing.T, a *App, labels ...string) []*mygo.MenuItem {
	t.Helper()
	items := a.viewMenu()
	if len(items) == 0 {
		items = a.libraryViewMenu()
	}
	var found *mygo.MenuItem
	for _, label := range labels {
		found = nil
		for _, it := range items {
			if it.Label == label {
				found = it
				break
			}
		}
		if found == nil {
			t.Fatalf("view menu lacks %q, items: %v", label, menuLabels(items))
		}
		items = found.Submenu
	}
	return items
}

func viewMenuItem(t *testing.T, a *App, labels ...string) *mygo.MenuItem {
	t.Helper()
	if len(labels) == 0 {
		t.Fatal("no labels")
	}
	parent := viewMenuSub(t, a, labels[:len(labels)-1]...)
	want := labels[len(labels)-1]
	for _, it := range parent {
		if it.Label == want {
			return it
		}
	}
	t.Fatalf("view menu lacks %q, items: %v", want, menuLabels(parent))
	return nil
}

func chooseViewItem(t *testing.T, a *App, tt *ui.Tester, labels ...string) {
	t.Helper()
	it := viewMenuItem(t, a, labels...)
	it.Click(it, nil)
	tt.Frame()
}

func putTestBook(t *testing.T, a *App, key, title, date string, colls []any) {
	t.Helper()
	if colls == nil {
		colls = []any{}
	}
	data := map[string]any{"itemType": "book", "title": title, "date": date,
		"creators":    []any{map[string]any{"creatorType": "author", "lastName": "测试", "firstName": "X"}},
		"collections": colls, "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"}
	if err := a.st.PutObject(context.Background(), testLib, sync.TypeItem, &sync.Object{Key: key, Version: 3, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
}

func collIDByName(a *App, name string) int64 {
	for _, c := range a.sig().colls.Peek() {
		if c.Name == name {
			return c.ID
		}
	}
	return 0
}

func prefHasColumn(list, id string) bool {
	for _, v := range strings.Split(list, ",") {
		if strings.TrimSpace(v) == id {
			return true
		}
	}
	return false
}

func TestViewMenuSortBy(t *testing.T) {
	a := testApp(t)
	putTestBook(t, a, "ITEMOLD1", "早年的书", "1950", nil)
	putTestBook(t, a, "ITEMNEW1", "晚年的书", "1970", nil)
	a.reload()
	tt := newV1Tester(t, a.mainTestView, 1240, 780)

	if it := viewMenuItem(t, a, "排序方式", "标题"); !it.Checked {
		t.Error("标题 not checked by default")
	}
	for _, label := range []string{"创建者", "日期", "条目类型"} {
		if it := viewMenuItem(t, a, "排序方式", label); it.Checked {
			t.Errorf("%s checked, want only 标题", label)
		}
	}

	chooseViewItem(t, a, tt, "排序方式", "日期")
	if a.sort != "date" || a.desc {
		t.Fatalf("sort %q desc %v, want date ascending", a.sort, a.desc)
	}
	if got := a.st.Pref(sortPref, ""); got != "date:asc" {
		t.Errorf("pref %s = %q, want date:asc", sortPref, got)
	}
	if a.sig().items.Peek()[0].Title != "早年的书" {
		t.Errorf("first row %q, want the oldest", a.sig().items.Peek()[0].Title)
	}
	if it := viewMenuItem(t, a, "排序方式", "日期"); !it.Checked {
		t.Error("日期 not checked after sorting by it")
	}
	if it := viewMenuItem(t, a, "排序方式", "标题"); it.Checked {
		t.Error("标题 still checked")
	}

	chooseViewItem(t, a, tt, "排序方式", "日期")
	if !a.desc {
		t.Fatal("choosing the sorted column did not reverse it")
	}
	if got := a.st.Pref(sortPref, ""); got != "date:desc" {
		t.Errorf("pref %s = %q, want date:desc", sortPref, got)
	}
	if a.sig().items.Peek()[0].Title != "晚年的书" {
		t.Errorf("first row %q, want the newest", a.sig().items.Peek()[0].Title)
	}
	if it := viewMenuItem(t, a, "排序方式", "日期"); !it.Checked {
		t.Error("日期 unchecked after reversing")
	}
}

func TestViewMenuRecursiveCollections(t *testing.T) {
	a := testApp(t)
	parent := collIDByName(a, "诗歌")
	child, err := a.st.CreateCollection("现代诗", parent)
	if err != nil {
		t.Fatal(err)
	}
	putTestBook(t, a, "ITEMKID01", "子分类里的书", "1990", nil)
	a.load()
	kidID := int64(0)
	for _, r := range a.sig().items.Peek() {
		if r.Title == "子分类里的书" {
			kidID = r.ID
		}
	}
	if kidID == 0 {
		t.Fatal("added book not listed")
	}
	if _, err := a.st.AddToCollection(child, []int64{kidID}); err != nil {
		t.Fatal(err)
	}
	a.load()
	a.selectScope("coll", parent, "诗歌")
	tt := newV1Tester(t, a.mainTestView, 1240, 780)

	if it := viewMenuItem(t, a, "显示子分类中的条目"); it.Checked {
		t.Error("显示子分类中的条目 checked by default")
	}
	if len(a.sig().items.Peek()) != 1 || a.sig().items.Peek()[0].Title != "旧城的雨" {
		t.Fatalf("items %v, want only the collection's own", rowTitles(a))
	}
	if !tt.HasText("1 个条目") {
		t.Errorf("no count of 1, texts: %v", tt.Texts())
	}

	chooseViewItem(t, a, tt, "显示子分类中的条目")
	if !a.vopts.recursive {
		t.Fatal("recursive stayed off")
	}
	prefStubbed := boolPref(true) == ""
	if got := a.st.Pref(prefRecursiveCollections, ""); !prefStubbed && got != "true" {
		t.Errorf("pref %s = %q, want true", prefRecursiveCollections, got)
	}
	if len(a.sig().items.Peek()) != 2 {
		t.Fatalf("items %v, want both collections'", rowTitles(a))
	}
	if !tt.HasText("2 个条目") {
		t.Errorf("no count of 2, texts: %v", tt.Texts())
	}
	if !tt.HasText("旧城的雨") || !tt.HasText("子分类里的书") {
		t.Errorf("rows missing, texts: %v", tt.Texts())
	}
	if it := viewMenuItem(t, a, "显示子分类中的条目"); !it.Checked {
		t.Error("显示子分类中的条目 unchecked after turning it on")
	}

	chooseViewItem(t, a, tt, "显示子分类中的条目")
	if a.vopts.recursive {
		t.Fatal("recursive stayed on")
	}
	if got := a.st.Pref(prefRecursiveCollections, ""); !prefStubbed && got != "false" {
		t.Errorf("pref %s = %q, want false", prefRecursiveCollections, got)
	}
	if len(a.sig().items.Peek()) != 1 || a.sig().items.Peek()[0].Title != "旧城的雨" {
		t.Fatalf("items %v, want only the collection's own again", rowTitles(a))
	}
	if prefStubbed {
		needsWP(t, "WP-4b", "boolPref")
	}
}
