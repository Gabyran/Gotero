//go:build mygo_v0_pending

package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
)

func outlineFilterTitles() []string {
	return []string{"绪论", "研究背景", "方法与实现", "实验", "结果与讨论", "局限", "附录 Appendix Notes"}
}

func outlineFilterReader(t *testing.T) (*nativeReader, *ui.Tester) {
	t.Helper()
	r, _ := demoNative(t, 30)
	r.outline = []pdfapi.OutlineItem{
		{Title: "绪论", Page: 0, Depth: 0},
		{Title: "研究背景", Page: 1, Depth: 1},
		{Title: "方法与实现", Page: 2, Depth: 1},
		{Title: "实验", Page: 3, Depth: 0},
		{Title: "结果与讨论", Page: 4, Depth: 1},
		{Title: "局限", Page: 5, Depth: 2},
		{Title: "附录 Appendix Notes", Page: 20, Depth: 0},
	}
	r.sideOpen, r.sideTab = true, 0
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 8)
	return r, tt
}

func outlineTitlesOf(items []pdfapi.OutlineItem) []string {
	var out []string
	for _, item := range items {
		out = append(out, item.Title)
	}
	return out
}

func outlineDepthsOf(items []pdfapi.OutlineItem) []int {
	var out []int
	for _, item := range items {
		out = append(out, item.Depth)
	}
	return out
}

func TestOutlineFilterKeepsParents(t *testing.T) {
	r, _ := outlineFilterReader(t)
	cases := []struct {
		query  string
		titles []string
		depths []int
	}{
		{"讨论", []string{"实验", "结果与讨论"}, []int{0, 1}},
		{"局限", []string{"实验", "结果与讨论", "局限"}, []int{0, 1, 2}},
		{"绪论", []string{"绪论"}, []int{0}},
		{"研究", []string{"绪论", "研究背景"}, []int{0, 1}},
		{"没有这一项", nil, nil},
	}
	for _, c := range cases {
		r.outlineQ = c.query
		got := r.visibleOutline()
		if !slices.Equal(outlineTitlesOf(got), c.titles) {
			t.Fatalf("%q shows %v, want %v", c.query, outlineTitlesOf(got), c.titles)
		}
		if !slices.Equal(outlineDepthsOf(got), c.depths) {
			t.Fatalf("%q depths %v, want %v", c.query, outlineDepthsOf(got), c.depths)
		}
	}
	r.outlineQ = ""
	if !slices.Equal(outlineTitlesOf(r.visibleOutline()), outlineFilterTitles()) {
		t.Fatalf("clear shows %v", outlineTitlesOf(r.visibleOutline()))
	}
	if !slices.Equal(outlineTitlesOf(r.outline), outlineFilterTitles()) {
		t.Fatalf("filter rewrote the outline: %v", outlineTitlesOf(r.outline))
	}
}

func TestOutlineSearchClickJumps(t *testing.T) {
	r, tt := outlineFilterReader(t)
	if err := tt.Click("搜索大纲"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 1)
	tt.Type("附录")
	settle(tt, 3)
	if got := r.currentPage(); got != 0 {
		t.Fatalf("start page %d", got)
	}
	if err := tt.Click("附录 Appendix Notes"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 6)
	if got := r.currentPage(); got != 20 {
		t.Fatalf("page %d after clicking a filtered outline entry", got)
	}
}
