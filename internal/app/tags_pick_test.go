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

func tagsPickItem(t *testing.T, a *App, title string) int64 {
	t.Helper()
	for _, r := range a.all {
		if r.Title == title {
			return r.ID
		}
	}
	t.Fatalf("item %q not in the list: %v", title, wp2bShownTitles(a))
	return 0
}

func tagsPickHas(a *App, id int64, name string) bool {
	for _, tg := range a.srch.itemTags[id] {
		if tg.Name == name {
			return true
		}
	}
	return false
}

func TestQuickTagShortcutAndSuggestions(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	norte := tagsPickItem(t, a, "百年孤独")
	if err := tt.Click("百年孤独"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	drainV1UI(a)
	tt.Frame()
	if !a.srch.tp.qt.open {
		t.Fatalf("shortcut did not open the picker: %v", tt.Texts())
	}
	tt.Type("xs")
	tt.Frame()
	if len(a.srch.tp.qt.items) < 2 || a.srch.tp.qt.items[0] != "小说/中国" {
		t.Fatalf("pinyin suggestions %v", a.srch.tp.qt.items)
	}
	if err := tt.Click("选 小说/中国"); err != nil {
		t.Fatalf("pick suggestion: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if !tagsPickHas(a, norte, "小说/中国") {
		t.Fatalf("tag not added: %v", a.srch.itemTags[norte])
	}
	if a.srch.tp.recent["小说/中国"] == 0 {
		t.Fatalf("usage not recorded: %v", a.srch.tp.recent)
	}
	tt.Type("xs")
	tt.Frame()
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tagsPickHas(a, norte, "小说/中国") {
		t.Fatalf("second enter should remove: %v", a.srch.itemTags[norte])
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.srch.tp.qt.open {
		t.Fatal("escape did not close the picker")
	}
}

func TestQuickTagTypesANewTag(t *testing.T) {
	a, path := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	id := tagsPickItem(t, a, "诗选")
	if err := tt.Click("诗选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("给选中的条目打标签"); err != nil {
		t.Fatalf("toolbar button: %v", err)
	}
	tt.Frame()
	if !a.srch.tp.qt.open {
		t.Fatal("toolbar did not open the picker")
	}
	tt.Type("新买的书")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tagsPickHas(a, id, "新买的书") {
		t.Fatalf("new tag not stored: %v", a.srch.itemTags[id])
	}
	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	pending, _ := st2.UnsyncedKeys(context.Background(), wp2bTestLib, sync.TypeItem)
	if len(pending) != 1 {
		t.Fatalf("pending keys %v", pending)
	}
}

func TestQuickTagBatchOverSelection(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	uno, dos := tagsPickItem(t, a, "活着"), tagsPickItem(t, a, "诗选")
	set := a.wp2bChosenSet(true)
	set.Clear()
	set.Add(uno)
	set.Add(dos)
	if len(a.wp2bChosenIDs()) != 2 {
		t.Fatalf("chosen %v", a.wp2bChosenIDs())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	drainV1UI(a)
	tt.Frame()
	tt.Type("待读")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tagsPickHas(a, uno, "待读") || !tagsPickHas(a, dos, "待读") {
		t.Fatalf("batch tag: %v / %v", a.srch.itemTags[uno], a.srch.itemTags[dos])
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	drainV1UI(a)
	tt.Frame()
	tt.Type("待读")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tagsPickHas(a, uno, "待读") || tagsPickHas(a, dos, "待读") {
		t.Fatal("batch untag failed")
	}
}

func TestQuickTagNeedsSelection(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	a.clearSelection()
	if set := a.wp2bChosenSet(false); set != nil {
		set.Clear()
	}
	a.sig().selID.Set(0)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	drainV1UI(a)
	tt.Frame()
	if a.srch.tp.qt.open {
		t.Fatal("picker opened without a selection")
	}
	if !tt.HasText("先在列表里选中条目") {
		t.Fatalf("no hint: %v", tt.Texts())
	}
}

func TestTagMergeThroughMenu(t *testing.T) {
	a, path := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	china := tagsPickItem(t, a, "活着")
	if err := tt.RightClick("小说/中国"); err != nil {
		if err2 := tt.RightClick("中国"); err2 != nil {
			t.Fatal(err)
		}
	}
	tt.Frame()
	if err := tt.Click("合并到另一个标签…"); err != nil {
		t.Fatalf("merge item: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if !a.srch.tp.merge.open || a.srch.tp.merge.from != "小说/中国" {
		t.Fatalf("merge dialog %+v", a.srch.tp.merge)
	}
	if err := tt.Click("目标标签"); err != nil {
		t.Fatalf("target field: %v", err)
	}
	tt.Type("lm")
	tt.Frame()
	if len(a.srch.tp.merge.items) == 0 || a.srch.tp.merge.items[0] != "小说/拉美" {
		t.Fatalf("merge suggestions %v", a.srch.tp.merge.items)
	}
	if err := tt.Click("选 小说/拉美"); err != nil {
		t.Fatalf("pick target: %v", err)
	}
	tt.Frame()
	if err := tt.Click("合并"); err != nil {
		t.Fatalf("merge button: %v", err)
	}
	tt.Frame()
	if a.srch.tp.merge.open {
		t.Fatal("merge dialog stayed open")
	}
	if !tagsPickHas(a, china, "小说/拉美") || tagsPickHas(a, china, "小说/中国") {
		t.Fatalf("merged tags: %v", a.srch.itemTags[china])
	}
	if slices.Contains(a.sig().tags.Peek(), "小说/中国") {
		t.Fatalf("old tag still listed: %v", a.sig().tags.Peek())
	}
	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	pending, _ := st2.UnsyncedKeys(context.Background(), wp2bTestLib, sync.TypeItem)
	if !slices.Contains(pending, "ITEMBBBB") {
		t.Fatalf("merge not queued for sync: %v", pending)
	}
	names, _ := st2.ListTags()
	if slices.Contains(names, "小说/中国") || !slices.Contains(names, "小说/拉美") {
		t.Fatalf("stored tags %v", names)
	}
}

func TestTagRenameThroughMenuQueuesSync(t *testing.T) {
	a, path := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("诗歌"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("重命名标签…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	a.srch.tagOp.newName = "诗集"
	if err := tt.Click("确定"); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	tt.Frame()
	libTags := a.sig().tags.Peek()
	if slices.Contains(libTags, "诗歌") || !slices.Contains(libTags, "诗集") {
		t.Fatalf("renamed tags %v", libTags)
	}
	st2, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	pending, _ := st2.UnsyncedKeys(context.Background(), wp2bTestLib, sync.TypeItem)
	if !slices.Contains(pending, "ITEMCCCC") {
		t.Fatalf("rename not queued for sync: %v", pending)
	}
}

func TestQuickTagResolvesPinyinInitialsOnEnter(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	id := tagsPickItem(t, a, "活着")
	if err := tt.Click("活着"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyB)
	drainV1UI(a)
	tt.Frame()
	tt.Type("mhx")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tagsPickHas(a, id, "小说/拉美/魔幻现实主义") {
		t.Fatalf("initials did not resolve to a tag: %v", a.srch.itemTags[id])
	}
	tt.Type("新标签")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tagsPickHas(a, id, "新标签") {
		t.Fatalf("literal text not added: %v", a.srch.itemTags[id])
	}
}
