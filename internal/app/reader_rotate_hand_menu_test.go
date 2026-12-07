//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"testing"

	"github.com/egoist/mygo"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

func appMenuItem(items []*mygo.MenuItem, label string) *mygo.MenuItem {
	for _, it := range items {
		if it.Label == label {
			return it
		}
	}
	return nil
}

func TestEditMenuRotatesCurrentPageInFile(t *testing.T) {
	a, r, tt, path := pageEditReader(t, "rotated.pdf")
	page0, err := r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(page0.Chars) < 12 {
		t.Skip("page 0 has too little text to follow")
	}
	rect := page0.Chars[0].Rect
	for _, c := range page0.Chars {
		if c.Line != page0.Chars[0].Line {
			continue
		}
		rect = rect.Union(c.Rect)
	}
	rects := []pdfapi.Rect{rect}
	addPageAnnot(t, r, "ROTMENU1", 0, rects)
	before := readFileBytes(t, path)
	total := pdfPagesAt(t, path)
	old := pdfPageSizeAt(t, path, 0)
	ccw := appMenuItem(a.editMenuItems(), "逆时针旋转")
	if ccw == nil || ccw.Click == nil {
		t.Fatal("编辑菜单 lacks 逆时针旋转")
	}
	ccw.Click(ccw, nil)
	settle(tt, 6)
	after := readFileBytes(t, path)
	if bytes.Equal(before, after) {
		t.Fatal("the pdf file was not rewritten")
	}
	if !bytes.HasPrefix(after, before) {
		t.Fatal("the original file bytes were not kept")
	}
	if got := pdfPageSizeAt(t, path, 0); got.W != old.H || got.H != old.W {
		t.Fatalf("page size = %vx%v, want %vx%v", got.W, got.H, old.H, old.W)
	}
	if r.pages != total {
		t.Fatalf("reader shows %d pages, want %d", r.pages, total)
	}
	want := nreader.RotatePageRect(old, 270, rect)
	list, err := r.opts.Store.Annotations(context.Background(), r.opts.Key)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("stored %d annotations", len(list))
	}
	page, got, err := nreader.ParsePosition(list[0].Data.AnnotationPosition, r.pageH(0))
	if err != nil {
		t.Fatal(err)
	}
	if page != 0 || len(got) != 1 {
		t.Fatalf("position = %s, page %d rects %d", list[0].Data.AnnotationPosition, page, len(got))
	}
	if d := rectDiff(got[0], want); d > 0.05 {
		t.Fatalf("annotation at %+v, want %+v (diff %v)", got[0], want, d)
	}
	cw := appMenuItem(a.editMenuItems(), "顺时针旋转")
	if cw == nil || cw.Click == nil {
		t.Fatal("编辑菜单 lacks 顺时针旋转")
	}
	cw.Click(cw, nil)
	settle(tt, 6)
	if got := pdfPageSizeAt(t, path, 0); got.W != old.W || got.H != old.H {
		t.Fatalf("page size back = %vx%v, want %vx%v", got.W, got.H, old.W, old.H)
	}
}

func chooseMenuItem(it *mygo.MenuItem) {
	it.Checked = !it.Checked
	if it.Click != nil {
		it.Click(it, nil)
	}
}
