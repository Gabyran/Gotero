package zotero

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"gotero/internal/pdf/cos"
)

func TestWriteOutlineRoundTrip(t *testing.T) {
	ctx := context.Background()
	doc := openFixture(t, "zh")
	if doc.NumPages() < 3 {
		t.Fatalf("fixture has %d pages", doc.NumPages())
	}
	p1, _ := doc.Page(1)
	p2, _ := doc.Page(2)
	items := []OutlineItem{
		{Title: "第一章 引言", Location: &Location{Position: DestPosition{PageIndex: 0, Rect: [4]float64{50, 100, 400, 700}}}, Items: []OutlineItem{
			{Title: "1.1 背景", Location: &Location{Position: DestPosition{PageIndex: 1}}, Items: []OutlineItem{
				{Title: "1.1.1 细节", Location: &Location{Position: DestPosition{PageIndex: 2}}},
			}},
		}},
		{Title: "第二章 Method", Location: &Location{Position: DestPosition{PageIndex: 1, Rect: [4]float64{20, 30, 200, 420}}}, Items: []OutlineItem{}},
	}
	out, err := WriteOutline(ctx, doc, items)
	if err != nil {
		t.Fatal(err)
	}
	want := []OutlineItem{
		{Title: "第一章 引言", Items: []OutlineItem{
			{Title: "1.1 背景", Items: []OutlineItem{
				{Title: "1.1.1 细节", Items: []OutlineItem{}, Location: &Location{Position: DestPosition{PageIndex: 2, Rect: [4]float64{p2.CropBox.X0, p2.CropBox.Y1, p2.CropBox.X0, p2.CropBox.Y1}}}},
			}, Location: &Location{Position: DestPosition{PageIndex: 1, Rect: [4]float64{p1.CropBox.X0, p1.CropBox.Y1, p1.CropBox.X0, p1.CropBox.Y1}}}},
		}, Location: &Location{Position: DestPosition{PageIndex: 0, Rect: [4]float64{50, 700, 50, 700}}}},
		{Title: "第二章 Method", Items: []OutlineItem{}, Location: &Location{Position: DestPosition{PageIndex: 1, Rect: [4]float64{20, 420, 20, 420}}}},
	}
	got := Outline(wtOpen(t, out, ""))
	if !reflect.DeepEqual(asJSON(t, got), asJSON(t, want)) {
		t.Fatalf("outline = %s", mustJSON(t, got))
	}
}

func TestWriteOutlineEncrypted(t *testing.T) {
	ctx := context.Background()
	orig := wtFixture(t, "w_aes128.pdf")
	doc := wtOpen(t, orig, "")
	if !doc.COS().Encrypted() {
		t.Fatal("fixture is not encrypted")
	}
	items := []OutlineItem{
		{Title: "加密中文书签", Location: &Location{Position: DestPosition{PageIndex: 1, Rect: [4]float64{60, 60, 150, 120}}}, Items: []OutlineItem{
			{Title: "子节点", Location: &Location{Position: DestPosition{PageIndex: 1}}},
		}},
	}
	out, err := WriteOutline(ctx, doc, items)
	if err != nil {
		t.Fatal(err)
	}
	d := wtOpen(t, out, "")
	if !d.COS().Encrypted() || d.COS().Repaired() {
		t.Fatalf("encrypted=%v repaired=%v", d.COS().Encrypted(), d.COS().Repaired())
	}
	got := Outline(d)
	if len(got) != 1 || got[0].Title != "加密中文书签" || len(got[0].Items) != 1 || got[0].Items[0].Title != "子节点" {
		t.Fatalf("outline = %s", mustJSON(t, got))
	}
}

func TestWriteOutlineEmpty(t *testing.T) {
	ctx := context.Background()
	doc := openFixture(t, "en")
	if len(Outline(doc)) == 0 {
		t.Fatal("fixture has no outline")
	}
	before := doc.NumPages()
	out, err := WriteOutline(ctx, doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	d := wtOpen(t, out, "")
	if got := Outline(d); len(got) != 0 {
		t.Fatalf("outline = %s", mustJSON(t, got))
	}
	if d.NumPages() != before {
		t.Fatalf("pages = %d, want %d", d.NumPages(), before)
	}
}

func TestWriteOutlineURLUsesAction(t *testing.T) {
	ctx := context.Background()
	url := "https://example.com/paper"
	items := []OutlineItem{
		{Title: "在线资源", URL: url, Items: []OutlineItem{}},
	}
	out, err := WriteOutline(ctx, openFixture(t, "zh"), items)
	if err != nil {
		t.Fatal(err)
	}
	d := wtOpen(t, out, "")
	root, _ := d.COS().Trailer()["Root"].(cos.Ref)
	cat := wtDict(d, root)
	ol := wtDict(d, cat["Outlines"])
	first, ok := ol["First"].(cos.Ref)
	if !ok {
		t.Fatalf("no /First in %v", ol)
	}
	node := wtDict(d, first)
	if _, has := node["Dest"]; has {
		t.Fatalf("node has /Dest: %v", node)
	}
	action := wtDict(d, node["A"])
	if len(action) == 0 {
		t.Fatalf("node has no /A: %v", node)
	}
	if s, _ := cos.AsName(action["S"]); s != "URI" {
		t.Fatalf("/A /S = %q", s)
	}
	if u := wtStr(d, action["URI"]); u != url {
		t.Fatalf("/URI = %q, want %q", u, url)
	}
	got := Outline(d)
	if len(got) != 1 || got[0].URL != url {
		t.Fatalf("outline = %s", mustJSON(t, got))
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
