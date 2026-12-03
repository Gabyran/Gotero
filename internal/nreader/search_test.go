package nreader

import (
	"context"
	"testing"

	"gotero/internal/pdfapi"
)

func searchPage(text string) *TextLayer {
	p := &PageText{Page: 0, Text: text}
	for _, r := range text {
		if r == '\n' {
			continue
		}
		x := float32(len(p.Chars) * 5)
		p.Chars = append(p.Chars, Char{
			R:      r,
			Page:   0,
			Offset: len(p.Chars),
			Line:   0,
			Rect:   pdfapi.Rect{X0: x, Y0: 10, X1: x + 5, Y1: 20},
		})
	}
	return &TextLayer{pages: map[int]*PageText{0: p}}
}

func searchCount(t *testing.T, tl *TextLayer, q string, opt SearchOptions) int {
	t.Helper()
	hits, err := tl.Search(context.Background(), q, []int{0}, 100, opt)
	if err != nil {
		t.Fatal(err)
	}
	return len(hits)
}

func TestSearchCountsFollowOptions(t *testing.T) {
	tl := searchPage("Go go GO Gopher 中文 中文测试")
	for _, tc := range []struct {
		q    string
		opt  SearchOptions
		want int
	}{
		{"go", SearchOptions{}, 4},
		{"go", SearchOptions{CaseSensitive: true}, 1},
		{"go", SearchOptions{WholeWord: true}, 3},
		{"go", SearchOptions{CaseSensitive: true, WholeWord: true}, 1},
		{"GO", SearchOptions{}, 4},
		{"GO", SearchOptions{CaseSensitive: true}, 1},
		{"gopher", SearchOptions{WholeWord: true}, 1},
		{"中文", SearchOptions{}, 2},
		{"中文", SearchOptions{WholeWord: true}, 1},
		{"中文测试", SearchOptions{WholeWord: true}, 1},
		{"中", SearchOptions{}, 2},
		{"中", SearchOptions{WholeWord: true}, 0},
	} {
		if got := searchCount(t, tl, tc.q, tc.opt); got != tc.want {
			t.Errorf("%q with %+v found %d hits, want %d", tc.q, tc.opt, got, tc.want)
		}
	}
}

func TestSearchWholeWordBreaksAtScriptChange(t *testing.T) {
	tl := searchPage("a中b 中 文")
	if got := searchCount(t, tl, "中", SearchOptions{WholeWord: true}); got != 2 {
		t.Fatalf("中 as a whole word found %d hits, want 2", got)
	}
	if got := searchCount(t, tl, "中文", SearchOptions{}); got != 0 {
		t.Fatalf("中文 spans a space, found %d hits", got)
	}
	if got := searchCount(t, tl, "文", SearchOptions{WholeWord: true}); got != 1 {
		t.Fatalf("文 as a whole word found %d hits, want 1", got)
	}
}
