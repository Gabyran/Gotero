package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func tagsFixtureApp(t *testing.T) (*App, string) {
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
	put := func(key, title string, tags ...string) {
		t.Helper()
		list := make([]any, 0, len(tags))
		for _, tg := range tags {
			list = append(list, map[string]any{"tag": tg})
		}
		now := time.Now().UTC().Format("2006-01-02 15:04:05")
		data := map[string]any{"itemType": "book", "title": title, "date": "1967", "key": key,
			"tags": list, "dateAdded": now, "dateModified": now}
		if err := st.PutObject(ctx, wp2bTestLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMAAAA", "百年孤独", "小说/拉美/魔幻现实主义")
	put("ITEMBBBB", "活着", "小说/中国")
	put("ITEMCCCC", "诗选", "诗歌")
	put("ITEMDDDD", "南方", "小说/拉美")
	t.Cleanup(func() { st.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	wp2bInitApp(a)
	return a, path
}

func tagRowPaths(a *App) []string {
	var out []string
	for _, r := range a.srch.tp.tree {
		out = append(out, r.path)
	}
	return out
}

func TestTagTreeShowsHierarchyAndCounts(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if got := tagRowPaths(a); !slices.Equal(got, []string{"小说", "小说/中国", "小说/拉美", "小说/拉美/魔幻现实主义", "诗歌"}) {
		t.Fatalf("tree rows %v", got)
	}
	for _, name := range []string{"小说", "中国", "拉美", "魔幻现实主义", "诗歌"} {
		if !tt.HasText(name) {
			t.Fatalf("row %q not drawn: %v", name, tt.Texts())
		}
	}
	info := a.srch.tp.info
	if info["小说"].count != 3 || info["小说/拉美"].count != 2 || info["诗歌"].count != 1 {
		t.Fatalf("counts %+v", info)
	}
	if !tt.HasText("3") {
		t.Fatalf("count not drawn: %v", tt.Texts())
	}
}

func TestTagTreeParentFiltersSubtree(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if err := tt.Click("小说"); err != nil {
		t.Fatalf("click parent: %v", err)
	}
	tt.Frame()
	if got := wp2bShownTitles(a); !slices.Equal(got, []string{"南方", "活着", "百年孤独"}) {
		t.Fatalf("parent filter %v", got)
	}
	if !a.srch.tags["小说"] {
		t.Fatalf("parent not selected: %v", a.srch.tags)
	}
	if err := tt.Click("小说"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.sig().items.Peek()) != 4 {
		t.Fatalf("deselect parent: %v", wp2bShownTitles(a))
	}
}

func TestTagTreeSubtreeFilterIsUnion(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	a.srch.tags = map[string]bool{"小说/拉美": true}
	a.wp2bRunFilter()
	if got := wp2bShownTitles(a); !slices.Equal(got, []string{"南方", "百年孤独"}) {
		t.Fatalf("subtree union %v", got)
	}
	a.srch.tags["诗歌"] = true
	a.wp2bRunFilter()
	if len(a.sig().items.Peek()) != 0 {
		t.Fatalf("groups should intersect: %v", wp2bShownTitles(a))
	}
}

func TestTagTreeFoldTopplesChildren(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if err := tt.Click("折叠 小说"); err != nil {
		t.Fatalf("fold: %v", err)
	}
	tt.Frame()
	if got := tagRowPaths(a); !slices.Equal(got, []string{"小说", "诗歌"}) {
		t.Fatalf("folded rows %v", got)
	}
	if tt.HasText("中国") {
		t.Fatalf("children still drawn: %v", tt.Texts())
	}
	if err := tt.Click("展开 小说"); err != nil {
		t.Fatalf("unfold: %v", err)
	}
	tt.Frame()
	if got := tagRowPaths(a); len(got) != 5 {
		t.Fatalf("unfolded rows %v", got)
	}
}

func TestTagTreeRevealsAncestorsOfSelectedTag(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	a.srch.tp.folded = map[string]bool{"小说": true, "小说/拉美": true}
	a.tagPanelRefresh()
	if got := tagRowPaths(a); !slices.Equal(got, []string{"小说", "诗歌"}) {
		t.Fatalf("prefolded rows %v", got)
	}
	a.srch.tags = map[string]bool{"小说/拉美/魔幻现实主义": true}
	a.wp2bRunFilter()
	if got := tagRowPaths(a); !slices.Contains(got, "小说/拉美/魔幻现实主义") {
		t.Fatalf("selected leaf hidden: %v", got)
	}
}

func TestTagPanelPinsThroughMenu(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1240, 780)
	tt.Frame()
	if err := tt.RightClick("小说/中国"); err != nil {
		if err2 := tt.RightClick("中国"); err2 != nil {
			t.Fatalf("right click: %v", err)
		}
	}
	tt.Frame()
	if err := tt.Click("置顶"); err != nil {
		t.Fatalf("pin: %v", err)
	}
	tt.Frame()
	if !a.tagPinned("小说/中国") {
		t.Fatalf("not pinned: %v", a.srch.tp.pinned)
	}
	if got := tagRowPaths(a); got[0] != "小说/中国" {
		t.Fatalf("pinned tag not first: %v", got)
	}
	if !tt.HasText("置顶") {
		t.Fatalf("pin marker missing: %v", tt.Texts())
	}
	if err := tt.RightClick("小说/中国"); err != nil {
		t.Fatalf("right click pinned: %v", err)
	}
	tt.Frame()
	if err := tt.Click("取消置顶"); err != nil {
		t.Fatalf("unpin: %v", err)
	}
	tt.Frame()
	if a.tagPinned("小说/中国") || len(a.srch.tp.pinned) != 0 {
		t.Fatalf("still pinned: %v", a.srch.tp.pinned)
	}
}

func TestTagPanelSortModes(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	a.setTagOrder(tagSortCount)
	if got := tagRowPaths(a)[0]; got != "小说" {
		t.Fatalf("count order first %q", got)
	}
	if a.srch.tp.order != tagSortCount {
		t.Fatalf("order pref %q", a.srch.tp.order)
	}
	if got := a.st.Pref(prefTagSort, ""); got != tagSortCount {
		t.Fatalf("stored order %q", got)
	}
	a.setTagOrder(tagSortName)
	var flat []string
	for _, s := range a.srch.shown {
		flat = append(flat, s.name)
	}
	want := []string{"小说/中国", "小说/拉美", "小说/拉美/魔幻现实主义", "诗歌"}
	slices.SortFunc(want, func(x, y string) int { return strings.Compare(store.Fold(x), store.Fold(y)) })
	if !slices.Equal(flat, want) {
		t.Fatalf("flat chips not sorted: %v", flat)
	}
}

func TestTagPanelOnlyInListToggle(t *testing.T) {
	a, _ := tagsFixtureApp(t)
	a.srch.tags = map[string]bool{"诗歌": true}
	a.wp2bRunFilter()
	if got := tagRowPaths(a); len(got) != 1 || got[0] != "诗歌" {
		t.Fatalf("scope-only rows %v", got)
	}
	a.srch.allTags = true
	a.tagPanelRefresh()
	if got := tagRowPaths(a); len(got) != 5 {
		t.Fatalf("all tags rows %v", got)
	}
	if a.srch.tp.info["小说/中国"].count != 0 {
		t.Fatalf("out of scope count %+v", a.srch.tp.info["小说/中国"])
	}
}
