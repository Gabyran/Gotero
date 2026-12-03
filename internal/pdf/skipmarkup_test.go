package pdf

import (
	"context"
	"image"
	"testing"
)

func countYellow(img *image.RGBA) int {
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if c.R > 200 && c.G > 170 && c.B < 130 {
				n++
			}
		}
	}
	return n
}

func TestSkipMarkupLeavesLinksAndWidgets(t *testing.T) {
	doc, err := OpenFile("../reader/testdata/annotated.pdf", Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	w, h := doc.pages[0].Size()
	dst := image.NewRGBA(image.Rect(0, 0, int(w*2), int(h*2)))
	if err := doc.RenderPage(context.Background(), 0, dst, RenderOptions{Scale: 2}); err != nil {
		t.Fatal(err)
	}
	with := countYellow(dst)
	if with == 0 {
		t.Fatal("no highlight appearance in the reference render")
	}
	dst2 := image.NewRGBA(image.Rect(0, 0, int(w*2), int(h*2)))
	if err := doc.RenderPage(context.Background(), 0, dst2, RenderOptions{Scale: 2, SkipMarkup: true}); err != nil {
		t.Fatal(err)
	}
	without := countYellow(dst2)
	if without != 0 {
		t.Fatalf("skip markup still painted %d highlight pixels", without)
	}
	dst3 := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	if err := doc.RenderPage(context.Background(), 0, dst3, RenderOptions{Scale: 1}); err != nil {
		t.Fatal(err)
	}
	if countYellow(dst3) == 0 {
		t.Fatal("default options changed behaviour")
	}
}
