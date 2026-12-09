package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

type hoverMockDoc struct {
	base        pdfapi.Document
	links       map[int][]pdfapi.Link
	mu          sync.Mutex
	renders     map[int]int
	areaHook    func(page int, area pdfapi.Rect)
	renderHook  func(ctx context.Context, req pdfapi.RenderRequest) (*image.RGBA, error, bool)
	canceledCnt atomic.Int32
}

func (m *hoverMockDoc) PageCount() int { return m.base.PageCount() }

func (m *hoverMockDoc) Size(page int) (pdfapi.Size, error) { return m.base.Size(page) }

func (m *hoverMockDoc) Label(page int) (string, error) { return m.base.Label(page) }

func (m *hoverMockDoc) Outline(ctx context.Context) ([]pdfapi.OutlineItem, error) {
	return m.base.Outline(ctx)
}

func (m *hoverMockDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) {
	return m.base.Text(ctx, page)
}

func (m *hoverMockDoc) FileAnnotations(ctx context.Context) ([]pdfapi.FileAnnotation, error) {
	return m.base.FileAnnotations(ctx)
}

func (m *hoverMockDoc) Close() error { return m.base.Close() }

func (m *hoverMockDoc) Links(ctx context.Context, page int) ([]pdfapi.Link, error) {
	if custom, ok := m.links[page]; ok {
		return custom, nil
	}
	if linker, ok := m.base.(pdfapi.Linker); ok {
		return linker.Links(ctx, page)
	}
	return nil, nil
}

func (m *hoverMockDoc) Render(ctx context.Context, req pdfapi.RenderRequest, dst *image.RGBA) error {
	if !req.Area.Empty() {
		m.mu.Lock()
		if m.renders == nil {
			m.renders = map[int]int{}
		}
		m.renders[req.Page]++
		hook := m.areaHook
		rh := m.renderHook
		m.mu.Unlock()
		if hook != nil {
			hook(req.Page, req.Area)
		}
		if rh != nil {
			img, err, handled := rh(ctx, req)
			if errors.Is(ctx.Err(), context.Canceled) {
				m.canceledCnt.Add(1)
			}
			if handled {
				if err != nil {
					return err
				}
				if img != nil {
					copy(dst.Pix, img.Pix)
				}
				return nil
			}
		}
	}
	err := m.base.Render(ctx, req, dst)
	if errors.Is(ctx.Err(), context.Canceled) {
		m.canceledCnt.Add(1)
	}
	return err
}

func (m *hoverMockDoc) areaRenders(page int) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.renders[page]
}

func newHoverMockReader(t *testing.T, customLinks map[int][]pdfapi.Link) (*nativeReader, *hoverMockDoc) {
	t.Helper()
	data := readerLinksPDF()
	base, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	mock := &hoverMockDoc{base: base, links: customLinks}
	r := newNativeReader(mock, nativeOptions{
		Key:         "ATT_HOVER",
		Title:       "hover.pdf",
		Store:       reader.NewMemoryAnnotations(),
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(r.close)
	return r, mock
}

func waitForPreviewImage(t *testing.T, tt *ui.Tester, timeout time.Duration) ui.Rect {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		settle(tt, 2)
		if rect, ok := tt.Find("链接目标预览图"); ok {
			return rect
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for preview image; texts=%v", tt.Texts())
	return ui.Rect{}
}

func TestReaderHoverPreviewShowsOnInternalLink(t *testing.T) {
	r, _ := linksReader(t)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)

	gotoLink := r.links.get(r, 0)[0]
	x, y := linkScreenPoint(r, 0, gotoLink)
	tt.MoveTo(ui.Point{X: x, Y: y})
	settle(tt, 5)

	cardRect, ok := tt.Find("链接预览")
	if !ok || cardRect.W <= 0 || cardRect.H <= 0 {
		t.Fatalf("expected hover preview card on internal link, got ok=%v rect=%+v", ok, cardRect)
	}
	if !tt.HasText("p. 2") {
		t.Fatalf("expected page label p. 2 in hover preview, texts=%v", tt.Texts())
	}
	imgRect := waitForPreviewImage(t, tt, 2*time.Second)
	if imgRect.W <= 0 || imgRect.H <= 0 {
		t.Fatalf("expected rendered preview bitmap bounds > 0, got %+v", imgRect)
	}

	namedLink := r.links.get(r, 0)[2]
	nx, ny := linkScreenPoint(r, 0, namedLink)
	tt.MoveTo(ui.Point{X: nx, Y: ny})
	settle(tt, 5)
	if !tt.HasText("p. 3") {
		t.Fatalf("expected page label p. 3 on named destination hover, texts=%v", tt.Texts())
	}
	waitForPreviewImage(t, tt, 2*time.Second)
}

func TestReaderHoverPreviewSkipsExternalURL(t *testing.T) {
	r, _ := linksReader(t)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)

	gotoLink := r.links.get(r, 0)[0]
	gx, gy := linkScreenPoint(r, 0, gotoLink)
	tt.MoveTo(ui.Point{X: gx, Y: gy})
	settle(tt, 5)
	if _, ok := tt.Find("链接预览"); !ok {
		t.Fatal("expected internal link preview before moving to external link")
	}

	uriLink := r.links.get(r, 0)[1]
	ux, uy := linkScreenPoint(r, 0, uriLink)
	tt.MoveTo(ui.Point{X: ux, Y: uy})
	settle(tt, 5)
	if _, ok := tt.Find("链接预览"); ok {
		t.Fatal("external URL link must not show hover preview card")
	}
}

func TestReaderHoverPreviewClosesOnLeaveEscScrollAndTabSwitch(t *testing.T) {
	r, _ := linksReader(t)
	activeTab := ui.NewSignal(0)
	tt := newV1Tester(t, func() {
		ui.DynamicOn(activeTab.Get, func(tab int) {
			if tab == 0 {
				r.view()
				return
			}
			ui.Box().Label("其他标签页")
		})
	}, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)

	gotoLink := r.links.get(r, 0)[0]
	lx, ly := linkScreenPoint(r, 0, gotoLink)

	tt.MoveTo(ui.Point{X: lx, Y: ly})
	settle(tt, 5)
	if _, ok := tt.Find("链接预览"); !ok {
		t.Fatal("expected hover preview card before leave")
	}
	tt.MoveTo(ui.Point{X: r.canvasX + 10, Y: r.canvasY + 10})
	settle(tt, 2)
	if _, ok := tt.Find("链接预览"); ok {
		t.Fatal("preview card remained visible after mouse left link and card")
	}

	tt.MoveTo(ui.Point{X: lx, Y: ly})
	settle(tt, 5)
	if _, ok := tt.Find("链接预览"); !ok {
		t.Fatal("expected hover preview card before Esc")
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt, 2)
	if _, ok := tt.Find("链接预览"); ok {
		t.Fatal("preview card remained visible after Esc")
	}

	tt.MoveTo(ui.Point{X: lx, Y: ly})
	settle(tt, 5)
	if _, ok := tt.Find("链接预览"); !ok {
		t.Fatal("expected hover preview card before wheel scroll")
	}
	tt.Wheel(ui.Point{X: lx, Y: ly}, 0, 120, false, 0)
	settle(tt, 2)
	if _, ok := tt.Find("链接预览"); ok {
		t.Fatal("preview card remained visible after wheel scroll")
	}

	r.scroll = 0
	r.clampScroll()
	tt.MoveTo(ui.Point{X: lx, Y: ly})
	settle(tt, 5)
	if _, ok := tt.Find("链接预览"); !ok {
		t.Fatal("expected hover preview card before tab switch")
	}
	activeTab.Set(1)
	r.suspend()
	settle(tt, 3)
	if _, ok := tt.Find("链接预览"); ok {
		t.Fatal("preview card remained visible after tab switch")
	}
}

func TestReaderHoverPreviewCardClickJumpsWithHistory(t *testing.T) {
	r, _ := linksReader(t)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)

	start := r.readerPosition()
	gotoLink := r.links.get(r, 0)[0]
	lx, ly := linkScreenPoint(r, 0, gotoLink)
	tt.MoveTo(ui.Point{X: lx, Y: ly})
	settle(tt, 5)
	waitForPreviewImage(t, tt, 2*time.Second)

	cardRect, ok := tt.Find("链接预览")
	if !ok {
		t.Fatal("missing preview card")
	}
	tt.MoveTo(ui.Point{X: cardRect.X + cardRect.W/2, Y: cardRect.Y + cardRect.H/2})
	settle(tt, 3)
	if _, ok := tt.Find("链接预览"); !ok {
		t.Fatal("preview card closed while pointer hovered over the card itself")
	}

	if err := tt.Click("链接预览"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)

	if _, ok := tt.Find("链接预览"); ok {
		t.Fatal("preview card should close after clicking to jump")
	}
	if !pageShown(r, 1) || !linkInView(r, 1, gotoLink) {
		t.Fatalf("clicking preview card did not jump to target: page=%d scroll=%v", r.readerPosition().page, r.scroll)
	}
	if !r.canNavigateBack() {
		t.Fatal("clicking preview card did not record reading history")
	}
	r.navigateBack()
	settle(tt, 3)
	if p := r.readerPosition(); p.page != start.page {
		t.Fatalf("back landed on page %d, want %d", p.page, start.page)
	}
}

func TestReaderHoverPreviewCancelsStaleRenderAndCaches(t *testing.T) {
	linkA := pdfapi.Link{Rect: pdfapi.Rect{X0: 50, Y0: 300, X1: 150, Y1: 320}, Page: 1, X: 100, Y: 150}
	linkB := pdfapi.Link{Rect: pdfapi.Rect{X0: 50, Y0: 250, X1: 150, Y1: 270}, Page: 2, X: 80, Y: 120}
	r, mock := newHoverMockReader(t, map[int][]pdfapi.Link{
		0: {linkA, linkB},
	})

	startedA := make(chan struct{})
	releaseA := make(chan struct{})
	var onceA sync.Once
	var croppedAreas []pdfapi.Rect
	mock.areaHook = func(page int, area pdfapi.Rect) {
		croppedAreas = append(croppedAreas, area)
	}
	mock.renderHook = func(ctx context.Context, req pdfapi.RenderRequest) (*image.RGBA, error, bool) {
		if req.Page == 1 {
			onceA.Do(func() { close(startedA) })
			select {
			case <-ctx.Done():
			case <-releaseA:
			}
			return image.NewRGBA(image.Rect(0, 0, 10, 10)), nil, true
		}
		return nil, nil, false
	}

	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)

	ax, ay := linkScreenPoint(r, 0, linkA)
	tt.MoveTo(ui.Point{X: ax, Y: ay})
	select {
	case <-startedA:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for async preview render of link A")
	}

	bx, by := linkScreenPoint(r, 0, linkB)
	tt.MoveTo(ui.Point{X: bx, Y: by})
	waitForPreviewImage(t, tt, 2*time.Second)
	if !tt.HasText("p. 3") {
		t.Fatalf("expected p. 3 for link B, texts=%v", tt.Texts())
	}

	close(releaseA)
	settle(tt, 6)
	if !tt.HasText("p. 3") || tt.HasText("p. 2") {
		t.Fatalf("stale render from link A overwrote link B: texts=%v", tt.Texts())
	}
	if mock.canceledCnt.Load() == 0 {
		t.Fatal("expected canceled render context when switching hover target")
	}
	if len(croppedAreas) == 0 {
		t.Fatal("expected cropped area render requests")
	}
	for _, a := range croppedAreas {
		if a.Empty() {
			t.Fatalf("expected non-empty cropped area, got %+v", a)
		}
	}

	rendersBefore := mock.areaRenders(2)
	tt.MoveTo(ui.Point{X: r.canvasX + 10, Y: r.canvasY + 10})
	settle(tt, 2)
	tt.MoveTo(ui.Point{X: bx, Y: by})
	waitForPreviewImage(t, tt, 2*time.Second)
	if got := mock.areaRenders(2); got != rendersBefore {
		t.Fatalf("expected cache hit on repeat hover, renders went from %d to %d", rendersBefore, got)
	}
}

func TestReaderHoverPreviewOutOfBoundsAndErrorDegradesSafely(t *testing.T) {
	oobNeg := pdfapi.Link{Rect: pdfapi.Rect{X0: 50, Y0: 300, X1: 150, Y1: 320}, Page: -1, X: 10, Y: 10}
	oobHigh := pdfapi.Link{Rect: pdfapi.Rect{X0: 50, Y0: 250, X1: 150, Y1: 270}, Page: 99, X: 10, Y: 10}
	errLink := pdfapi.Link{Rect: pdfapi.Rect{X0: 50, Y0: 200, X1: 150, Y1: 220}, Page: 1, X: 20, Y: 20}
	r, mock := newHoverMockReader(t, map[int][]pdfapi.Link{
		0: {oobNeg, oobHigh, errLink},
	})
	mock.renderHook = func(ctx context.Context, req pdfapi.RenderRequest) (*image.RGBA, error, bool) {
		if req.Page == 1 {
			return nil, errors.New("render boom"), true
		}
		return nil, nil, false
	}

	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)

	for _, bad := range []pdfapi.Link{oobNeg, oobHigh} {
		x, y := linkScreenPoint(r, 0, bad)
		tt.MoveTo(ui.Point{X: x, Y: y})
		settle(tt, 4)
		if _, ok := tt.Find("链接预览"); ok {
			t.Fatalf("out-of-bounds target page %d must not show preview card", bad.Page)
		}
	}

	ex, ey := linkScreenPoint(r, 0, errLink)
	tt.MoveTo(ui.Point{X: ex, Y: ey})
	settle(tt, 8)
	if _, ok := tt.Find("链接目标预览图"); ok {
		t.Fatal("failed render must not display a preview bitmap")
	}
}
