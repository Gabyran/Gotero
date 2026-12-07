package app

import (
	"slices"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

func tagsSettingsTester(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a, _ := tagsFixtureApp(t)
	a.set.pane = paneTags
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16)).Children(a.settingsTags)
		})
	}, 760, 760)
	tt.Frame()
	return a, tt
}

func TestSettingsTagsPaneTogglesPreferences(t *testing.T) {
	a, tt := tagsSettingsTester(t)
	for _, want := range []string{
		"标签",
		"只改标签栏怎么显示",
		"把带分隔符的标签显示成可折叠的树",
		"分隔符",
		"排序",
		"只显示当前列表里有的标签",
		"显示自动标签",
		"置顶的标签",
		"快捷打标签",
		"选中条目后按这组键",
	} {
		if !tt.HasText(want) {
			t.Fatalf("settings missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("把带分隔符的标签显示成可折叠的树"); err != nil {
		t.Fatalf("toggle nest: %v", err)
	}
	tt.Frame()
	if a.srch.tp.nest || a.st.Pref(prefTagNested, "") != "false" {
		t.Fatalf("nest %v pref %q", a.srch.tp.nest, a.st.Pref(prefTagNested, ""))
	}
	if got := tagRowPaths(a); slices.Contains(got, "小说") || !slices.Contains(got, "小说/中国") {
		t.Fatalf("flat panel rows %v", got)
	}
	for _, r := range a.srch.tp.tree {
		if r.depth != 0 || r.kids {
			t.Fatalf("flat panel keeps a tree: %+v", a.srch.tp.tree)
		}
	}
	if err := tt.Click("把带分隔符的标签显示成可折叠的树"); err != nil {
		t.Fatalf("toggle nest back: %v", err)
	}
	tt.Frame()
	if !a.srch.tp.nest || !slices.Contains(tagRowPaths(a), "小说") {
		t.Fatalf("tree not back: %v", tagRowPaths(a))
	}
	if err := tt.Click("斜杠 /"); err != nil {
		t.Fatalf("separator select: %v", err)
	}
	tt.Frame()
	if err := tt.Click("双冒号 ::"); err != nil {
		t.Fatalf("pick separator: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.srch.tp.sep != "::" || a.st.Pref(prefTagSeparator, "") != "::" {
		t.Fatalf("separator %q pref %q", a.srch.tp.sep, a.st.Pref(prefTagSeparator, ""))
	}
	if err := tt.Click("按名称"); err != nil {
		t.Fatalf("sort select: %v", err)
	}
	tt.Frame()
	if err := tt.Click("按条目数"); err != nil {
		t.Fatalf("pick sort: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	if a.srch.tp.order != tagSortCount || a.st.Pref(prefTagSort, "") != tagSortCount {
		t.Fatalf("order %q pref %q", a.srch.tp.order, a.st.Pref(prefTagSort, ""))
	}
	if err := tt.Click("只显示当前列表里有的标签"); err != nil {
		t.Fatalf("toggle all tags: %v", err)
	}
	tt.Frame()
	if !a.srch.allTags || a.st.Pref("tagSelector.displayAllTags", "") != "true" {
		t.Fatalf("all tags %v", a.srch.allTags)
	}
	if err := tt.Click("显示自动标签"); err != nil {
		t.Fatalf("toggle auto tags: %v", err)
	}
	tt.Frame()
	if a.srch.showAuto || a.st.Pref("tagSelector.showAutomatic", "") != "false" {
		t.Fatalf("showAuto %v", a.srch.showAuto)
	}
	if err := tt.Click("改…"); err != nil {
		t.Fatalf("jump shortcuts: %v", err)
	}
	tt.Frame()
	if a.set.pane != paneShortcuts {
		t.Fatalf("pane = %d, want paneShortcuts (%d)", a.set.pane, paneShortcuts)
	}
}

func TestSettingsTagsPaneUnpins(t *testing.T) {
	a, tt := tagsSettingsTester(t)
	a.toggleTagPin("诗歌")
	tt.Frame()
	if !tt.HasText("诗歌") {
		t.Fatalf("pinned chip missing: %v", tt.Texts())
	}
	if err := tt.Click("取消置顶 诗歌"); err != nil {
		t.Fatalf("unpin: %v", err)
	}
	tt.Frame()
	if a.tagPinned("诗歌") || a.st.Pref(prefTagPinned, "") != "[]" {
		t.Fatalf("still pinned %v pref %q", a.srch.tp.pinned, a.st.Pref(prefTagPinned, ""))
	}

	a.toggleTagPin("诗歌")
	a.toggleTagPin("小说")
	tt.Frame()
	if !tt.HasText("全部取消置顶") {
		t.Fatalf("unpin all missing: %v", tt.Texts())
	}
	if err := tt.Click("全部取消置顶"); err != nil {
		t.Fatalf("unpin all: %v", err)
	}
	tt.Frame()
	if len(a.srch.tp.pinned) != 0 || a.st.Pref(prefTagPinned, "") != "[]" {
		t.Fatalf("still pinned after unpin all: %v", a.srch.tp.pinned)
	}
}

func TestTagPanelPrefsSurviveReload(t *testing.T) {
	a, path := tagsFixtureApp(t)
	a.setTagNested(false)
	a.setTagSeparator(">")
	a.setTagOrder(tagSortRecent)
	a.toggleTagPin("诗歌")
	a.noteTagUse("诗歌")
	a.st.Close()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	again := &App{dir: a.dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: a.plugins}
	wp2bInitApp(again)
	if again.srch.tp.nest || again.srch.tp.sep != ">" || again.srch.tp.order != tagSortRecent {
		t.Fatalf("reloaded panel %+v", again.srch.tp)
	}
	if !again.tagPinned("诗歌") || again.srch.tp.recent["诗歌"] == 0 {
		t.Fatalf("reloaded pins %v recent %v", again.srch.tp.pinned, again.srch.tp.recent)
	}
}

func TestTagPinsFollowRenameMergeAndDelete(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	a.toggleTagPin("诗歌")
	a.toggleTagPin("小说/中国")
	a.tagselRename("诗歌", "诗集")
	if !a.tagPinned("诗集") || a.tagPinned("诗歌") {
		t.Fatalf("pin not renamed: %v", a.srch.tp.pinned)
	}
	a.tagMergeOpen("小说/中国")
	a.srch.tp.merge.text = "小说/拉美"
	a.srch.tp.merge.sig().text.Set("小说/拉美")
	a.tagMergeApply()
	if !a.tagPinned("小说/拉美") || a.tagPinned("小说/中国") {
		t.Fatalf("pin not merged: %v", a.srch.tp.pinned)
	}
	if got := a.st.Pref(prefTagPinned, ""); !strings.Contains(got, "小说/拉美") || strings.Contains(got, "小说/中国") {
		t.Fatalf("stored pins %q", got)
	}
	a.tagselDelete("诗集")
	if a.tagPinned("诗集") {
		t.Fatalf("deleted tag still pinned: %v", a.srch.tp.pinned)
	}
}
