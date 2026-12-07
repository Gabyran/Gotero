//go:build mygo_v0_pending

package app

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func itemTagRect(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no %q in %v", label, tt.Texts())
	}
	return r
}

func TestItemPaneRemoveAllTags(t *testing.T) {
	a, path := searchApp(t)
	a.toggleTagSelector()
	tt := ui.NewTester(a.view, 1240, 2000)
	pickItem(t, a, "Geografía de la niebla")
	tt.Frame()

	tagselRight(t, tt, "/done")
	if !tt.HasText("移除所有标签…") {
		t.Fatalf("tags menu missing: %v", tt.Texts())
	}
	tagselClick(t, tt, "移除所有标签…")
	if !tt.HasText("从此条目移除所有标签吗？") {
		t.Fatalf("confirm missing: %v", tt.Texts())
	}
	tagselClick(t, tt, "确定")
	if len(a.detail.Tags) != 0 || len(a.srch.itemTags[a.detail.ID]) != 0 {
		t.Fatalf("tags left %v / %v", a.detail.Tags, a.srch.itemTags[a.detail.ID])
	}
	for _, tg := range a.tags {
		if tg == "/done" {
			t.Fatalf("library tags %v", a.tags)
		}
	}

	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	ctx := context.Background()
	obj, _, err := st2.GetObject(ctx, fixtureLib, sync.TypeItem, "ITEMAAAA")
	if err != nil {
		t.Fatal(err)
	}
	if tags, _ := obj.Data["tags"].([]any); len(tags) != 0 {
		t.Fatalf("stored tags %v", obj.Data["tags"])
	}
	unsynced, _ := st2.UnsyncedKeys(ctx, fixtureLib, sync.TypeItem)
	if !slices.Contains(unsynced, "ITEMAAAA") {
		t.Fatalf("not pending: %v", unsynced)
	}
}

func TestTagSelectorSplitTag(t *testing.T) {
	a, path := searchApp(t)
	tt := ui.NewTester(a.view, 1240, 780)
	tagselRight(t, tt, "novela")
	if !tt.HasText("分割") {
		t.Fatalf("split item missing: %v", tt.Texts())
	}
	tagselClick(t, tt, "分割")
	if !tt.HasText("拆分标签") || !tt.HasText("未勾选的标签不会被保存.") {
		t.Fatalf("split dialog %v", tt.Texts())
	}
	tt.Type("e")
	tt.Frame()
	tagselClick(t, tt, "保存标签")
	bb, cc := itemID(t, a.st, "ITEMBBBB"), itemID(t, a.st, "ITEMCCCC")
	for _, id := range []int64{bb, cc} {
		names := tagNames(a.srch.itemTags[id])
		if !slices.Contains(names, "la") || !slices.Contains(names, "nov") || slices.Contains(names, "novela") {
			t.Fatalf("item tags %v", names)
		}
	}
	if slices.Contains(a.tags, "novela") || !slices.Contains(a.tags, "la") || !slices.Contains(a.tags, "nov") {
		t.Fatalf("library tags %v", a.tags)
	}

	tagselRight(t, tt, "importado")
	tagselClick(t, tt, "分割")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("t")
	tt.Frame()
	tagselClick(t, tt, "保存标签")
	types := map[string]int{}
	for _, tg := range a.srch.itemTags[cc] {
		types[tg.Name] = tg.Type
	}
	if types["impor"] != 1 || types["ado"] != 1 {
		t.Fatalf("split types %v", types)
	}
	if _, ok := types["importado"]; ok {
		t.Fatalf("old tag left %v", types)
	}

	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	unsynced, _ := st2.UnsyncedKeys(context.Background(), fixtureLib, sync.TypeItem)
	for _, k := range []string{"ITEMBBBB", "ITEMCCCC"} {
		if !slices.Contains(unsynced, k) {
			t.Fatalf("%s not pending: %v", k, unsynced)
		}
	}
}

func tagNames(tags []store.ItemTag) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		out = append(out, t.Name)
	}
	return out
}
