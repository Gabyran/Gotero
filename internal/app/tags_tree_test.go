//go:build mygo_v0_pending

package app

import (
	"slices"
	"testing"
)

func tagTreeNames(rows []tagRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.path)
	}
	return out
}

func TestTagPathSplits(t *testing.T) {
	if _, ok := tagParts("小说", "/"); ok {
		t.Fatal("a flat tag should not split")
	}
	if _, ok := tagParts("/done", "/"); ok {
		t.Fatal("a leading separator should not nest")
	}
	if _, ok := tagParts("拉美 / 魔幻", "/"); !ok {
		t.Fatal("spaces around the separator should split")
	}
	parts, _ := tagParts("拉美 / 魔幻", "/")
	if len(parts) != 2 || parts[0] != "拉美" || parts[1] != "魔幻" {
		t.Fatalf("parts %v", parts)
	}
	if p, ok := tagPath("拉美 / 魔幻", "/"); !ok || p != "拉美/魔幻" {
		t.Fatalf("path %q %v", p, ok)
	}
	if p, _ := tagPath("a::b", "::"); p != "a::b" {
		t.Fatalf("double colon path %q", p)
	}
	if _, ok := tagParts("a::b", "::"); !ok {
		t.Fatal("double colon should nest")
	}
}

func TestTagFilterNamesExpandsSubtree(t *testing.T) {
	names := []string{"小说", "小说/中国", "小说/拉美/魔幻现实主义", "诗歌"}
	got := tagFilterNames("小说", "/", names)
	if len(got) != 3 {
		t.Fatalf("subtree %v", got)
	}
	got = tagFilterNames("小说/拉美", "/", names)
	if len(got) != 1 || got[0] != "小说/拉美/魔幻现实主义" {
		t.Fatalf("leaf subtree %v", got)
	}
	got = tagFilterNames("诗歌", "/", names)
	if len(got) != 1 || got[0] != "诗歌" {
		t.Fatalf("flat %v", got)
	}
	got = tagFilterNames("小说", "", names)
	if len(got) != 1 || got[0] != "小说" {
		t.Fatalf("nesting off should match exactly: %v", got)
	}
}

func TestBuildTagTreeShapeAndCounts(t *testing.T) {
	names := []string{"小说", "小说/中国", "小说/拉美/魔幻现实主义", "诗歌"}
	info := map[string]tagInfo{
		"小说":           {isTag: true, count: 1},
		"小说/中国":        {isTag: true, count: 2},
		"小说/拉美":        {count: 4},
		"小说/拉美/魔幻现实主义": {isTag: true, count: 4, color: "#FF6666"},
		"诗歌":           {isTag: true, count: 3},
	}
	rows := buildTagTree(names, info, tagTreeOpts{sep: "/", order: tagSortName})
	want := []string{"小说", "小说/中国", "小说/拉美", "小说/拉美/魔幻现实主义", "诗歌"}
	got := tagTreeNames(rows)
	if len(got) != len(want) {
		t.Fatalf("rows %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %q, want %q (all %v)", i, got[i], want[i], got)
		}
	}
	if rows[0].depth != 0 || rows[1].depth != 1 || rows[2].depth != 1 || rows[3].depth != 2 {
		t.Fatalf("depths %+v", rows)
	}
	if !rows[0].kids || rows[1].kids || !rows[2].kids {
		t.Fatalf("branches %+v", rows)
	}
	if rows[0].label != "小说" || rows[3].label != "魔幻现实主义" {
		t.Fatalf("labels %q %q", rows[0].label, rows[3].label)
	}
	if rows[2].isTag {
		t.Fatal("a virtual parent is not a tag")
	}
	if rows[3].color != "#FF6666" || rows[3].count != 4 {
		t.Fatalf("leaf info %+v", rows[3])
	}
}

func TestBuildTagTreeFolded(t *testing.T) {
	names := []string{"小说/中国", "小说/拉美", "诗歌"}
	info := map[string]tagInfo{"小说/中国": {isTag: true}, "小说/拉美": {isTag: true}, "诗歌": {isTag: true}}
	rows := buildTagTree(names, info, tagTreeOpts{sep: "/", order: tagSortName, folded: map[string]bool{"小说": true}})
	got := tagTreeNames(rows)
	if len(got) != 2 || got[0] != "小说" || got[1] != "诗歌" {
		t.Fatalf("folded rows %v", got)
	}
	if rows[0].open {
		t.Fatal("fold not reported")
	}
}

func TestBuildTagTreeOrders(t *testing.T) {
	names := []string{"丙", "甲/乙", "甲", "丁"}
	info := map[string]tagInfo{
		"丙": {isTag: true, count: 5, recent: 10},
		"甲": {isTag: true, count: 1, recent: 30},
		"丁": {isTag: true, count: 3, recent: 20},
	}
	byName := tagTreeNames(buildTagTree(names, info, tagTreeOpts{sep: "/", order: tagSortName}))
	if want := []string{"丁", "丙", "甲", "甲/乙"}; !slices.Equal(byName, want) {
		t.Fatalf("name order %v", byName)
	}
	byCount := tagTreeNames(buildTagTree(names, info, tagTreeOpts{sep: "/", order: tagSortCount}))
	if byCount[0] != "丙" || byCount[1] != "丁" {
		t.Fatalf("count order %v", byCount)
	}
	byRecent := tagTreeNames(buildTagTree(names, info, tagTreeOpts{sep: "/", order: tagSortRecent}))
	if want := []string{"甲", "甲/乙", "丁", "丙"}; !slices.Equal(byRecent, want) {
		t.Fatalf("recent order %v", byRecent)
	}
}

func TestBuildTagTreePinnedPromotes(t *testing.T) {
	names := []string{"小说/中国", "小说/拉美", "诗歌"}
	info := map[string]tagInfo{
		"小说/中国": {isTag: true, count: 2},
		"小说/拉美": {isTag: true, count: 1},
		"诗歌":    {isTag: true, count: 1},
	}
	rows := buildTagTree(names, info, tagTreeOpts{sep: "/", order: tagSortName, pinned: []string{"小说/拉美"}})
	if len(rows) == 0 || rows[0].path != "小说/拉美" || !rows[0].pinned || rows[0].depth != 0 {
		t.Fatalf("pinned row %+v", rows)
	}
	if rows[0].label != "小说/拉美" {
		t.Fatalf("pinned label %q", rows[0].label)
	}
	seen := 0
	for _, r := range rows {
		if r.path == "小说/拉美" {
			seen++
		}
	}
	if seen != 1 {
		t.Fatalf("pinned row repeated: %v", tagTreeNames(rows))
	}
}

func TestBuildTagTreeFlatSeparator(t *testing.T) {
	names := []string{"小说/中国", "诗歌"}
	info := map[string]tagInfo{"小说/中国": {isTag: true}, "诗歌": {isTag: true}}
	rows := buildTagTree(names, info, tagTreeOpts{order: tagSortName})
	if len(rows) != 2 || rows[0].depth != 0 || rows[1].depth != 0 {
		t.Fatalf("flat rows %+v", rows)
	}
	for _, r := range rows {
		if r.kids {
			t.Fatalf("flat row with kids: %+v", r)
		}
	}
}
