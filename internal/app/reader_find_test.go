package app

import (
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
	if err := tt.Click("查找选项"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	for _, want := range []string{"高亮所有", "区分大小写", "整词"} {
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
	if err := tt.Click("整词"); err != nil {
		t.Fatalf("menu: %v", err)
	}
	settle(tt, 2)
	if !r.wholeWords || len(r.hits) >= plain {
		t.Fatalf("whole words kept %d of %d hits", len(r.hits), plain)
	}
	whole := len(r.hits)
	r.query = "THE"
	r.runSearch()
	if len(r.hits) == 0 {
		t.Fatal("a case insensitive search found nothing")
	}
	if err := tt.Click("查找选项"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("区分大小写"); err != nil {
		t.Fatalf("menu: %v", err)
	}
	settle(tt, 2)
	if !r.matchCase || len(r.hits) != 0 {
		t.Fatalf("case sensitive search found %d hits of THE", len(r.hits))
	}
	if err := tt.Click("查找选项"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("区分大小写"); err != nil {
		t.Fatalf("menu: %v", err)
	}
	settle(tt, 2)
	if r.matchCase || len(r.hits) == 0 {
		t.Fatalf("case insensitive search found %d hits of THE", len(r.hits))
	}
	if whole == 0 || whole >= plain {
		t.Fatalf("whole word count %d of %d", whole, plain)
	}
}
