package flowdoc

import (
	"encoding/json"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestUTF16AndRuneOffsets(t *testing.T) {
	d := mustParse(t, "<p>中文😀abc</p>", Options{})
	if d.Text() != "中文😀abc" {
		t.Fatalf("text = %q", d.Text())
	}
	tree := &d.Blocks[0].Spans[0]
	node := tree.Node
	if got := utf16Len(d.Text()); got != 7 {
		t.Fatalf("utf16 length = %d", got)
	}
	if got := d.UTF16Offset(3); got != 4 {
		t.Fatalf("UTF16Offset(3) = %d", got)
	}
	if got := d.RuneOffset(4); got != 3 {
		t.Fatalf("RuneOffset(4) = %d", got)
	}
	if got := d.UTF16Offset(6); got != 7 {
		t.Fatalf("UTF16Offset(6) = %d", got)
	}
	if got := d.RuneOffset(7); got != 6 {
		t.Fatalf("RuneOffset(7) = %d", got)
	}
	for u := 0; u <= 7; u++ {
		n, off, ok := d.NodeAt(u)
		if !ok || n != node {
			t.Fatalf("NodeAt(%d) = %v %d %v", u, n, off, ok)
		}
		back, ok := d.OffsetOf(n, off)
		if !ok || back != u {
			t.Fatalf("roundtrip %d -> %d", u, back)
		}
	}
	for r := 0; r <= 6; r++ {
		n, off, ok := d.NodeAtRune(r)
		if !ok || n != node {
			t.Fatalf("NodeAtRune(%d) = %v %d %v", r, n, off, ok)
		}
		back, ok := d.OffsetOfRune(n, off)
		if !ok || d.RuneOffset(back) != r {
			t.Fatalf("rune roundtrip %d -> %d", r, back)
		}
	}
}

func TestOffsetOfCollapsedWhitespace(t *testing.T) {
	d := mustParse(t, "<p>a   b</p>", Options{})
	if d.Text() != "a b" {
		t.Fatalf("text = %q", d.Text())
	}
	node := d.Blocks[0].Spans[0].Node
	texts := d.Blocks[0].Spans[0].Text
	if texts != "a b" {
		t.Fatalf("span = %q", texts)
	}
	want := map[int]int{0: 0, 1: 1, 2: 1, 3: 1, 4: 2, 5: 3}
	for raw, doc := range want {
		got, ok := d.OffsetOf(node, raw)
		if !ok || got != doc {
			t.Fatalf("OffsetOf(%d) = %d %v, want %d", raw, got, ok, doc)
		}
	}
	if got, ok := d.OffsetOf(node, 2); !ok || got != 1 {
		t.Fatalf("space mapping = %d %v", got, ok)
	}
	if n, off, ok := d.NodeAt(1); !ok || n != node || off != 1 {
		t.Fatalf("NodeAt(1) = %v %d %v", n, off, ok)
	}
}

func TestFind(t *testing.T) {
	d := mustParse(t, "<p>hello <b>world</b></p><p>Hello world</p>", Options{})
	got := d.Find("lo wo", false, false)
	if len(got) != 2 || got[0] != (Range{3, 8}) || got[1] != (Range{15, 20}) {
		t.Fatalf("find = %v", got)
	}
	got = d.Find("hello", true, false)
	if len(got) != 1 || got[0] != (Range{0, 5}) {
		t.Fatalf("case sensitive = %v", got)
	}
	got = d.Find("world", false, true)
	if len(got) != 2 {
		t.Fatalf("whole word = %v", got)
	}
	got = d.Find("worl", false, true)
	if len(got) != 0 {
		t.Fatalf("partial whole word = %v", got)
	}
	got = d.Find("文", false, false)
	if len(got) != 0 {
		t.Fatalf("cross block = %v", got)
	}
}

func TestFindCrossBlockRejected(t *testing.T) {
	d := mustParse(t, "<p>ab</p><p>cd</p>", Options{})
	if got := d.Find("abc", false, false); len(got) != 0 {
		t.Fatalf("find crossed blocks: %v", got)
	}
}

func TestBlockAt(t *testing.T) {
	d := mustParse(t, "<p>ab</p><p>cd</p>", Options{})
	if d.BlockAt(0) != 0 || d.BlockAt(1) != 0 || d.BlockAt(3) != 1 || d.BlockAt(4) != 1 {
		t.Fatalf("blocks: %+v", d.Blocks)
	}
	if d.BlockAt(100) != 1 {
		t.Fatalf("clamp = %d", d.BlockAt(100))
	}
}

func TestCaptionImageAndFindRanges(t *testing.T) {
	d := mustParse(t, "<p>中文😀</p>", Options{})
	got := d.Find("😀", false, false)
	if len(got) != 1 || got[0] != (Range{2, 4}) {
		t.Fatalf("emoji find = %v", got)
	}
}

func TestSnapshotSortIndexShape(t *testing.T) {
	d := mustParse(t, "<p>a</p><p>b</p>", Options{})
	body := rootOf(d)
	got := SnapshotSortIndex(body, d, 2)
	if got != "0000001" {
		t.Fatalf("sort index = %q", got)
	}
	got = SnapshotSortIndex(body, d, 0)
	if got != "0000000" {
		t.Fatalf("sort index zero = %q", got)
	}
}

func rootOf(d *Doc) *html.Node {
	return d.root
}

func TestRangeJSONShape(t *testing.T) {
	d := mustParse(t, "<p>abc</p>", Options{})
	body := rootOf(d)
	data, err := d.SelectorFromRange(body, Range{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"CssSelector","value":"p","refinedBy":{"type":"TextPositionSelector","start":1,"end":2}}`
	if string(data) != want {
		t.Fatalf("json = %s, want %s", data, want)
	}
	data, err = d.SelectorFromRange(body, Range{0, 3})
	if err != nil {
		t.Fatal(err)
	}
	want = `{"type":"CssSelector","value":"p"}`
	if string(data) != want {
		t.Fatalf("full json = %s, want %s", data, want)
	}
}

func TestAnnotationRoundtrip(t *testing.T) {
	src := `<html><body><div id="c"><p>Hello <b>world</b> again</p><p>Second</p></div></body></html>`
	d := mustParse(t, src, Options{})
	body := rootOf(d)
	for _, r := range []Range{{0, 5}, {6, 11}, {0, 16}, {18, 24}} {
		data, err := d.SelectorFromRange(body, r)
		if err != nil {
			t.Fatalf("range %v: %v", r, err)
		}
		got, err := d.RangeFromSelector(body, data)
		if err != nil {
			t.Fatalf("range %v json %s: %v", r, data, err)
		}
		if got != r {
			t.Fatalf("range %v -> %s -> %v", r, data, got)
		}
		var pos map[string]any
		if err := json.Unmarshal(data, &pos); err != nil {
			t.Fatalf("bad json %s", data)
		}
		if pos["type"] != "CssSelector" {
			t.Fatalf("type = %v", pos["type"])
		}
	}
}

func TestRangeFromBareTextPosition(t *testing.T) {
	d := mustParse(t, "<p>abc</p><p>def</p>", Options{})
	body := rootOf(d)
	got, err := d.RangeFromSelector(body, []byte(`{"type":"TextPositionSelector","start":3,"end":6}`))
	if err != nil {
		t.Fatal(err)
	}
	if d.slice(got.Start, got.End) != "def" {
		t.Fatalf("range = %v %q", got, d.slice(got.Start, got.End))
	}
}

func TestSelectorFromBodyLevelRangeUsesTextPosition(t *testing.T) {
	d := mustParse(t, "<p>a</p><p>b</p>", Options{})
	body := rootOf(d)
	data, err := d.SelectorFromRange(body, Range{0, 3})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"TextPositionSelector","start":0,"end":2}`
	if string(data) != want {
		t.Fatalf("json = %s, want %s", data, want)
	}
	got, err := d.RangeFromSelector(body, data)
	if err != nil || got != (Range{0, 3}) {
		t.Fatalf("range = %v %v", got, err)
	}
}

func TestSnapshotSortIndexPadsAndTruncates(t *testing.T) {
	d := mustParse(t, "<p>abc</p><p>def</p>", Options{})
	body := rootOf(d)
	if got := SnapshotSortIndex(body, d, 4); got != "0000003" {
		t.Fatalf("sort index = %q", got)
	}
	big := strings.Repeat("x", 12)
	d = mustParse(t, "<p>"+big+"</p><p>y</p>", Options{})
	body = rootOf(d)
	if got := SnapshotSortIndex(body, d, 13); got != "0000012" {
		t.Fatalf("sort index = %q", got)
	}
}
