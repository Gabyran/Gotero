package app

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func readerLinksPDF() []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R /Names << /Dests << /Names [(chapter) [5 0 R /FitH 200]] >> >> >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R 5 0 R] /Count 3 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] /Annots [6 0 R 7 0 R 8 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 400] >>",
		"<< /Type /Annot /Subtype /Link /Rect [50 300 150 320] /A << /S /GoTo /D [4 0 R /XYZ 100 250 null] >> >>",
		"<< /Type /Annot /Subtype /Link /Rect [50 200 150 220] /A << /S /URI /URI (https://example.org/page) >> >>",
		"<< /Type /Annot /Subtype /Link /Rect [50 250 150 270] /Dest (chapter) >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

func linksReader(t *testing.T) (*nativeReader, *[]string) {
	t.Helper()
	data := readerLinksPDF()
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var opened []string
	a := &App{openURL: func(u string) error {
		opened = append(opened, u)
		return nil
	}}
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "links.pdf",
		Store:       reader.NewMemoryAnnotations(),
		LibraryID:   1,
		LibraryType: "user",
		App:         a,
	})
	t.Cleanup(r.close)
	return r, &opened
}

func linkScreenPoint(r *nativeReader, page int, link pdfapi.Link) (float32, float32) {
	box := r.layout.Pages[page]
	dr := r.layout.DisplayRect(box, link.Rect)
	return r.canvasX + box.X - r.scrollX + dr.X0 + dr.W()/2,
		r.canvasY + box.Y - r.scroll + dr.Y0 + dr.H()/2
}

func linkInView(r *nativeReader, page int, link pdfapi.Link) bool {
	box := r.layout.Pages[page]
	_, dy := r.layout.DisplayPoint(box, link.X, link.Y)
	y := box.Y + dy
	return y >= r.scroll && y <= r.scroll+r.viewH
}

func pageShown(r *nativeReader, page int) bool {
	for _, p := range r.visiblePages(r.viewH) {
		if p == page {
			return true
		}
	}
	return false
}

func readerLink(t *testing.T, r *nativeReader, x, y float32) pdfapi.Link {
	t.Helper()
	link, ok := r.linkAt(x-r.canvasX, y-r.canvasY)
	if !ok {
		t.Fatalf("no link under %v %v", x, y)
	}
	return link
}

func TestReaderLinkCursorAndURIOpen(t *testing.T) {
	r, opened := linksReader(t)
	if r.opts.App.openInBrowser("https://example.org/probe"); len(*opened) == 0 {
		needsWP(t, "WP-4b", "openInBrowser")
	}
	*opened = nil
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)
	uri := r.links.get(r, 0)[1]
	x, y := linkScreenPoint(r, 0, uri)
	tt.MoveTo(ui.Point{X: x, Y: y})
	settle(tt, 3)
	if tt.Cursor() != s.CursorPointer {
		t.Fatalf("cursor over a link is %v", tt.Cursor())
	}
	tt.ClickAt(ui.Point{X: x, Y: y})
	settle(tt, 3)
	if len(*opened) != 1 || (*opened)[0] != "https://example.org/page" {
		t.Fatalf("opened %v", *opened)
	}
	if r.readerPosition().page != 0 {
		t.Fatalf("URI link moved to page %d", r.readerPosition().page)
	}
	tt.MoveTo(ui.Point{X: r.canvasX + 10, Y: r.canvasY + 10})
	settle(tt, 3)
	if tt.Cursor() == s.CursorPointer {
		t.Fatal("pointer cursor kept away from the link")
	}
}

func TestReaderLinkFollowsGoToAndGoesBack(t *testing.T) {
	r, _ := linksReader(t)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)
	start := r.readerPosition()
	gotoLink := r.links.get(r, 0)[0]
	x, y := linkScreenPoint(r, 0, gotoLink)
	tt.ClickAt(ui.Point{X: x, Y: y})
	settle(tt, 3)
	if !pageShown(r, 1) || !linkInView(r, 1, gotoLink) {
		t.Fatalf("GoTo did not reveal its target: page %d scroll %v", r.readerPosition().page, r.scroll)
	}
	if r.scroll < 0 || r.scroll > r.layout.MaxScroll(r.viewH) {
		t.Fatalf("scroll out of range: %v", r.scroll)
	}
	if _, ok := r.linkAt(x-r.canvasX, y-r.canvasY); ok {
		t.Fatal("stale link still hit after the jump")
	}
	if !r.canNavigateBack() {
		t.Fatal("link jump did not enter the history")
	}
	r.navigateBack()
	settle(tt, 3)
	if p := r.readerPosition(); p.page != start.page {
		t.Fatalf("back landed on page %d, want %d", p.page, start.page)
	}
}

func TestReaderLinkNamedDestination(t *testing.T) {
	r, _ := linksReader(t)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)
	named := r.links.get(r, 0)[2]
	if named.Page != 2 {
		t.Fatalf("named destination page = %d", named.Page)
	}
	x, y := linkScreenPoint(r, 0, named)
	tt.ClickAt(ui.Point{X: x, Y: y})
	settle(tt, 3)
	if !pageShown(r, 2) || !linkInView(r, 2, named) {
		t.Fatalf("named destination did not reveal its target: page %d", r.readerPosition().page)
	}
}

func TestReaderLinkDragDoesNotOpen(t *testing.T) {
	r, opened := linksReader(t)
	if r.opts.App.openInBrowser("https://example.org/probe"); len(*opened) == 0 {
		needsWP(t, "WP-4b", "openInBrowser")
	}
	*opened = nil
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)
	uri := r.links.get(r, 0)[1]
	x, y := linkScreenPoint(r, 0, uri)
	tt.Press(ui.Point{X: x, Y: y}, 0)
	tt.MoveTo(ui.Point{X: x + 60, Y: y + 10})
	tt.Release(ui.Point{X: x + 60, Y: y + 10})
	settle(tt, 3)
	if len(*opened) != 0 {
		t.Fatalf("dragging a link opened %v", *opened)
	}
}
