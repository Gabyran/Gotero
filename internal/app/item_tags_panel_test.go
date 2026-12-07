package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func TestItemPaneRemoveAllTags(t *testing.T) {
	a, path := wp2bSearchApp(t)
	a.toggleTagSelector()
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 2000)
	pickItem(t, a, "Geografía de la niebla")
	tt.Frame()

	tagselRight(t, tt, "编辑标签 /done")
	if !tt.HasText("移除所有标签…") {
		t.Fatalf("tags menu missing: %v", tt.Texts())
	}
	tagselClick(t, tt, "移除所有标签…")
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("从此条目移除所有标签吗？") {
		t.Fatalf("confirm missing: %v", tt.Texts())
	}
	tagselClick(t, tt, "确定")
	tt.Advance(time.Second)
	d := a.sig().detail.Peek()
	if len(d.Tags) != 0 || len(a.srch.itemTags[d.ID]) != 0 {
		t.Fatalf("tags left %v / %v", d.Tags, a.srch.itemTags[d.ID])
	}
	for _, tg := range a.sig().tags.Peek() {
		if tg == "/done" {
			t.Fatalf("library tags %v", a.sig().tags.Peek())
		}
	}

	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	ctx := context.Background()
	obj, _, err := st2.GetObject(ctx, wp2bTestLib, sync.TypeItem, "ITEMAAAA")
	if err != nil {
		t.Fatal(err)
	}
	if tags, _ := obj.Data["tags"].([]any); len(tags) != 0 {
		t.Fatalf("stored tags %v", obj.Data["tags"])
	}
	unsynced, _ := st2.UnsyncedKeys(ctx, wp2bTestLib, sync.TypeItem)
	if !slices.Contains(unsynced, "ITEMAAAA") {
		t.Fatalf("not pending: %v", unsynced)
	}
}

func TestTagSelectorSplitTag(t *testing.T) {
	a, path := wp2bSearchApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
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
	tt.Advance(time.Second)
	bb, cc := wp2bItemID(t, a.st, "ITEMBBBB"), wp2bItemID(t, a.st, "ITEMCCCC")
	for _, id := range []int64{bb, cc} {
		names := tagNames(a.srch.itemTags[id])
		if !slices.Contains(names, "la") || !slices.Contains(names, "nov") || slices.Contains(names, "novela") {
			t.Fatalf("item tags %v", names)
		}
	}
	libTags := a.sig().tags.Peek()
	if slices.Contains(libTags, "novela") || !slices.Contains(libTags, "la") || !slices.Contains(libTags, "nov") {
		t.Fatalf("library tags %v", libTags)
	}

	tagselRight(t, tt, "importado")
	tagselClick(t, tt, "分割")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("t")
	tt.Frame()
	tagselClick(t, tt, "保存标签")
	tt.Advance(time.Second)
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
	unsynced, _ := st2.UnsyncedKeys(context.Background(), wp2bTestLib, sync.TypeItem)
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
