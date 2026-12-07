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

func tagselClick(t *testing.T, tt *ui.Tester, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if err := tt.Click(l); err != nil {
			t.Fatalf("click %q: %v; texts %v", l, err, tt.Texts())
		}
		tt.Frame()
	}
}

func tagselRight(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.RightClick(label); err != nil {
		t.Fatalf("right click %q: %v", label, err)
	}
	tt.Frame()
}

func tagselHas(a *App, id int64, name string) bool {
	for _, tg := range a.srch.itemTags[id] {
		if tg.Name == name {
			return true
		}
	}
	return false
}

func TestTagSelectorContextMenu(t *testing.T) {
	a, path := searchApp(t)
	tt := ui.NewTester(a.view, 1240, 780)
	tagselRight(t, tt, "novela")
	for _, want := range []string{"分配颜色…", "重命名标签…", "删除标签…"} {
		if !tt.HasText(want) {
			t.Fatalf("tag menu missing %q: %v", want, tt.Texts())
		}
	}
	tagselClick(t, tt, "分配颜色…")
	if !a.srch.tagOp.coloring || !tt.HasText("选择标签颜色及位置") || a.srch.tagOp.pos != "3" {
		t.Fatalf("color dialog %+v %v", a.srch.tagOp, tt.Texts())
	}
	a.srch.tagOp.pos = "1"
	tagselClick(t, tt, "#5FB236", "设置颜色")
	if len(a.srch.colors) != 3 || a.srch.colors[0].Name != "novela" || a.srch.colors[0].Color != "#5FB236" {
		t.Fatalf("colors %v", a.srch.colors)
	}
	if a.srch.shown[0].name != "novela" || a.srch.shown[0].color == "" {
		t.Fatalf("colored tag not first: %v", a.srch.shown[0])
	}

	tagselRight(t, tt, "novela")
	tagselClick(t, tt, "重命名标签…")
	if !a.srch.tagOp.renaming {
		t.Fatal("rename dialog not open")
	}
	a.srch.tagOp.newName = "narrativa"
	tagselClick(t, tt, "确定")
	niebla, rayuela := itemID(t, a.st, "ITEMBBBB"), itemID(t, a.st, "ITEMCCCC")
	if !tagselHas(a, niebla, "narrativa") || tagselHas(a, rayuela, "novela") || a.srch.colors[0].Name != "narrativa" {
		t.Fatalf("rename: %v %v", a.srch.itemTags[niebla], a.srch.colors)
	}
	if !tt.HasText("narrativa") || tt.HasText("novela") {
		t.Fatalf("tag selector not refreshed: %v", tt.Texts())
	}

	tagselClick(t, tt, "poesía")
	if len(a.items) != 2 {
		t.Fatalf("filter by poesía: %v", shownTitles(a))
	}
	tagselRight(t, tt, "poesía")
	tagselClick(t, tt, "删除标签…")
	if !tt.HasText("删除标签") {
		t.Fatalf("delete alert missing: %v", tt.Texts())
	}
	tagselClick(t, tt, "确定")
	if a.srch.tags["poesía"] || len(a.items) != 3 || tagselHas(a, rayuela, "poesía") {
		t.Fatalf("delete: filter %v items %v tags %v", a.srch.tags, shownTitles(a), a.srch.itemTags[rayuela])
	}

	tagselClick(t, tt, "标签选择器操作")
	for _, want := range []string{"取消全选", "显示自动标签", "显示文库中的所有标签", "删除此文库中的自动标签…"} {
		if !tt.HasText(want) {
			t.Fatalf("selector menu missing %q: %v", want, tt.Texts())
		}
	}
	tagselClick(t, tt, "删除此文库中的自动标签…")
	if !tt.HasText("您确定要删除此文库中的 1 个自动标签吗？") {
		t.Fatalf("automatic alert: %v", tt.Texts())
	}
	tagselClick(t, tt, "确定")
	if tagselHas(a, rayuela, "importado") {
		t.Fatal("automatic tag left")
	}

	libro := itemID(t, a.st, "ITEMAAAA")
	tagselClick(t, tt, "Geografía de la niebla")
	a.lib.chosen.Add(niebla)
	tt.Frame()
	tt.Key(0, ui.Key1)
	tt.Frame()
	if !tagselHas(a, libro, "narrativa") || !tagselHas(a, niebla, "narrativa") {
		t.Fatalf("key 1 on two items: %v / %v", a.srch.itemTags[libro], a.srch.itemTags[niebla])
	}
	tt.Key(0, ui.Key1)
	tt.Frame()
	if tagselHas(a, libro, "narrativa") || tagselHas(a, niebla, "narrativa") {
		t.Fatal("key 1 again should remove from both")
	}

	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	colors, _ := st2.TagColors()
	if len(colors) != 3 || colors[0].Name != "narrativa" {
		t.Fatalf("stored colors %v", colors)
	}
	tags, _ := st2.ListTags()
	if slices.Contains(tags, "novela") || slices.Contains(tags, "poesía") || slices.Contains(tags, "importado") || !slices.Contains(tags, "narrativa") {
		t.Fatalf("stored tags %v", tags)
	}
	unsynced, _ := st2.UnsyncedKeys(context.Background(), fixtureLib, sync.TypeItem)
	for _, k := range []string{"ITEMAAAA", "ITEMBBBB", "ITEMCCCC"} {
		if !slices.Contains(unsynced, k) {
			t.Fatalf("%s not pending: %v", k, unsynced)
		}
	}
	set, _, _ := st2.GetSetting(context.Background(), fixtureLib, "tagColors")
	if set.Synced {
		t.Fatal("tagColors not pending")
	}
}
