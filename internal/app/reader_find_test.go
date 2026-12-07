//go:build mygo_v0_pending

package app

import (
	"fmt"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

func searchOverlayPixels(img *image.RGBA) int {
	if img == nil {
		return 0
	}
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R > 240 && c.G > 200 && c.B < 210 && c.B > 60 {
				n++
			}
		}
	}
	return n
}

func TestReaderFindOptionsChangeHits(t *testing.T) {
	r, _ := demoNative(t, 4)
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 10)
	if err := tt.Click("页内查找"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	for _, want := range []string{"全部高亮", "区分大小写", "整词", "完成"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
	r.query = "the"
	r.runSearch()
	settle(tt, 2)
	plain := len(r.hits)
	if plain == 0 {
		t.Fatal("no hits for the demo text")
	}
	wantCount := fmt.Sprintf("第 1 处，共 %d 处", plain)
	if !tt.HasText(wantCount) {
		t.Fatalf("missing hit counter %q in %v", wantCount, tt.Texts())
	}
	if err := tt.Click("整词"); err != nil {
		t.Fatalf("checkbox: %v", err)
	}
	settle(tt, 2)
	if !r.wholeWords || len(r.hits) >= plain {
		t.Fatalf("whole words kept %d of %d hits", len(r.hits), plain)
	}
	whole := len(r.hits)
	r.query = "THE"
	r.runSearch()
	settle(tt, 2)
	if len(r.hits) == 0 {
		t.Fatal("a case insensitive search found nothing")
	}
	if err := tt.Click("区分大小写"); err != nil {
		t.Fatalf("checkbox: %v", err)
	}
	settle(tt, 2)
	if !r.matchCase || len(r.hits) != 0 {
		t.Fatalf("case sensitive search found %d hits of THE", len(r.hits))
	}
	if !tt.HasText("没找到") {
		t.Fatalf("missing not-found label in %v", tt.Texts())
	}
	if err := tt.Click("区分大小写"); err != nil {
		t.Fatalf("checkbox: %v", err)
	}
	settle(tt, 2)
	if r.matchCase || len(r.hits) == 0 {
		t.Fatalf("case insensitive search found %d hits of THE", len(r.hits))
	}
	if whole == 0 || whole >= plain {
		t.Fatalf("whole word count %d of %d", whole, plain)
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.isFindOpen() {
		t.Fatal("find bar stayed open after clicking 完成")
	}
}
