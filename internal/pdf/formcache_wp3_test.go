package pdf

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/render"
)

type wp3CountingReaderAt struct {
	r      *bytes.Reader
	start  int64
	end    int64
	reads  atomic.Int64
	onRead func()
}

func (c *wp3CountingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if c.end > c.start && off == c.start && int64(len(p)) == c.end-c.start {
		c.reads.Add(1)
		if c.onRead != nil {
			c.onRead()
		}
	}
	return c.r.ReadAt(p, off)
}

func (c *wp3CountingReaderAt) Reset() {
	c.reads.Store(0)
}

type wp3FormSpec struct {
	dots        int
	compress    bool
	formBBox    [4]float64
	pageStream  string
	formExtra   string
	extGState   string
	softMaskObj string
	formGroup   string
}

type wp3BuiltPDF struct {
	data      []byte
	formStart int64
	formEnd   int64
}

func wp3Zlib(b []byte) []byte {
	var out bytes.Buffer
	w := zlib.NewWriter(&out)
	_, _ = w.Write(b)
	_ = w.Close()
	return out.Bytes()
}

func wp3BuildHeavyFormStream(dots int, extra string) []byte {
	var b strings.Builder
	b.Grow(dots * 48)
	b.WriteString(extra)
	for i := 0; i < dots; i++ {
		col := i % 40
		row := (i / 40) % 40
		x := 8.0 + float64(col)*4.5 + float64(i%3)*0.3
		y := 8.0 + float64(row)*4.5 + float64((i/3)%3)*0.3
		r := 1.4
		k := r * 0.55228475
		if i%2 == 0 {
			fmt.Fprintf(&b, "q 0.12 0.45 0.85 rg 0.05 0.15 0.4 RG 0.4 w ")
		} else {
			fmt.Fprintf(&b, "q 0.85 0.25 0.18 rg 0.4 0.1 0.05 RG 0.4 w ")
		}
		fmt.Fprintf(&b, "%.2f %.2f m %.2f %.2f %.2f %.2f %.2f %.2f c %.2f %.2f %.2f %.2f %.2f %.2f c %.2f %.2f %.2f %.2f %.2f %.2f c %.2f %.2f %.2f %.2f %.2f %.2f c h B Q\n",
			x+r, y,
			x+r, y+k, x+k, y+r, x, y+r,
			x-k, y+r, x-r, y+k, x-r, y,
			x-r, y-k, x-k, y-r, x, y-r,
			x+k, y-r, x+r, y-k, x+r, y,
		)
	}
	return []byte(b.String())
}

func wp3BuildVectorFormPDF(spec wp3FormSpec) wp3BuiltPDF {
	if spec.formBBox == [4]float64{} {
		spec.formBBox = [4]float64{0, 0, 200, 200}
	}
	if spec.pageStream == "" {
		spec.pageStream = "q 1 0 0 1 200 200 cm /Fm0 Do Q\n"
	}
	formPlain := wp3BuildHeavyFormStream(spec.dots, spec.formExtra)
	formBytes := formPlain
	filterEntry := ""
	if spec.compress {
		formBytes = wp3Zlib(formPlain)
		filterEntry = " /Filter /FlateDecode"
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offs := make([]int, 10)
	maxID := 5

	writeObj := func(id int, body []byte) {
		if id > maxID {
			maxID = id
		}
		offs[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n", id)
		buf.Write(body)
		buf.WriteString("\nendobj\n")
	}

	writeObj(1, []byte("<< /Type /Catalog /Pages 2 0 R >>"))
	writeObj(2, []byte("<< /Type /Pages /Kids [3 0 R] /Count 1 >>"))

	pageRes := "<< /XObject << /Fm0 5 0 R >>"
	if spec.extGState != "" {
		pageRes += " /ExtGState " + spec.extGState
	}
	pageRes += " >>"
	writeObj(3, []byte(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 600] /Resources %s /Contents 4 0 R >>", pageRes)))
	writeObj(4, []byte(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(spec.pageStream), spec.pageStream)))

	formRes := "<< >>"
	if spec.extGState != "" {
		formRes = "<< /ExtGState " + spec.extGState + " >>"
	}
	groupEntry := ""
	if spec.formGroup != "" {
		groupEntry = " /Group " + spec.formGroup
	}
	formHeader := fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [%.2f %.2f %.2f %.2f] /Resources %s%s%s /Length %d >>\nstream\n",
		spec.formBBox[0], spec.formBBox[1], spec.formBBox[2], spec.formBBox[3],
		formRes, groupEntry, filterEntry, len(formBytes))

	offs[5] = buf.Len()
	fmt.Fprintf(&buf, "5 0 obj\n%s", formHeader)
	formStart := int64(buf.Len())
	buf.Write(formBytes)
	formEnd := int64(buf.Len())
	buf.WriteString("\nendstream\nendobj\n")

	if spec.softMaskObj != "" {
		writeObj(6, []byte(spec.softMaskObj))
	}

	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", maxID+1)
	for i := 1; i <= maxID; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offs[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", maxID+1, xref)
	return wp3BuiltPDF{data: buf.Bytes(), formStart: formStart, formEnd: formEnd}
}

func wp3OpenCounting(t *testing.T, built wp3BuiltPDF, opt Options) (*Document, *wp3CountingReaderAt) {
	t.Helper()
	cr := &wp3CountingReaderAt{
		r:     bytes.NewReader(built.data),
		start: built.formStart,
		end:   built.formEnd,
	}
	doc, err := Open(cr, int64(len(built.data)), opt)
	if err != nil {
		t.Fatal(err)
	}
	cr.Reset()
	return doc, cr
}

func wp3DiffPixels(a, b *image.RGBA) (maxDiff, nonZero, total int) {
	r := a.Rect.Intersect(b.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			pa := a.Pix[a.PixOffset(x, y):][:4]
			pb := b.Pix[b.PixOffset(x, y):][:4]
			d := 0
			for c := range 4 {
				v := int(pa[c]) - int(pb[c])
				if v < 0 {
					v = -v
				}
				if v > d {
					d = v
				}
			}
			total++
			if d > 0 {
				nonZero++
			}
			if d > maxDiff {
				maxDiff = d
			}
		}
	}
	return maxDiff, nonZero, total
}

func wp3AssertImageClose(t *testing.T, label string, got, want *image.RGBA) {
	t.Helper()
	maxDiff, nonZero, total := wp3DiffPixels(got, want)
	if maxDiff > 2 || nonZero*100 > total {
		t.Fatalf("%s: maxDiff=%d nonZero=%d/%d", label, maxDiff, nonZero, total)
	}
}

func wp3HasNonBackground(img *image.RGBA, bg [4]uint8) bool {
	for i := 0; i+3 < len(img.Pix); i += 4 {
		if img.Pix[i] != bg[0] || img.Pix[i+1] != bg[1] || img.Pix[i+2] != bg[2] || img.Pix[i+3] != bg[3] {
			return true
		}
	}
	return false
}

func TestWP3FormBBoxCullSkipsDecompress(t *testing.T) {
	built := wp3BuildVectorFormPDF(wp3FormSpec{dots: 800, compress: true})
	doc, cr := wp3OpenCounting(t, built, Options{})
	defer doc.Close()

	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	dst := image.NewRGBA(image.Rect(0, 0, 200, 200))
	disjointArea := geom.Rect{X0: 0, Y0: 0, X1: 100, Y1: 100}
	if err := p.Render(context.Background(), dst, RenderOptions{Scale: 2, Area: disjointArea}); err != nil {
		t.Fatal(err)
	}
	if got := cr.reads.Load(); got != 0 {
		t.Fatalf("disjoint tile read form stream %d times, want 0", got)
	}
}

func TestWP3FormCacheReusesAcrossRerenderAndTiles(t *testing.T) {
	built := wp3BuildVectorFormPDF(wp3FormSpec{dots: 900, compress: true})
	doc, cr := wp3OpenCounting(t, built, Options{})
	defer doc.Close()

	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	scale := 1.0
	full1 := image.NewRGBA(image.Rect(0, 0, 600, 600))
	if err := p.Render(context.Background(), full1, RenderOptions{Scale: scale}); err != nil {
		t.Fatal(err)
	}
	if !wp3HasNonBackground(full1, [4]uint8{255, 255, 255, 255}) {
		t.Fatal("rendered form page is blank")
	}
	if got := cr.reads.Load(); got != 1 {
		t.Fatalf("first render read form %d times, want 1", got)
	}

	full2 := image.NewRGBA(image.Rect(0, 0, 600, 600))
	if err := p.Render(context.Background(), full2, RenderOptions{Scale: scale}); err != nil {
		t.Fatal(err)
	}
	if got := cr.reads.Load(); got != 1 {
		t.Fatalf("second render read form %d times, want 1", got)
	}
	wp3AssertImageClose(t, "second full render", full2, full1)

	stitched := image.NewRGBA(image.Rect(0, 0, 600, 600))
	tileSize := 150
	for y := 0; y < 600; y += tileSize {
		for x := 0; x < 600; x += tileSize {
			dst := image.NewRGBA(image.Rect(0, 0, tileSize, tileSize))
			area := geom.Rect{X0: float64(x), Y0: float64(y), X1: float64(x + tileSize), Y1: float64(y + tileSize)}
			if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Area: area}); err != nil {
				t.Fatal(err)
			}
			for ty := 0; ty < tileSize; ty++ {
				copy(stitched.Pix[stitched.PixOffset(x, y+ty):stitched.PixOffset(x+tileSize, y+ty)],
					dst.Pix[dst.PixOffset(0, ty):dst.PixOffset(tileSize, ty)])
			}
		}
	}
	if got := cr.reads.Load(); got != 1 {
		t.Fatalf("tiles after full render read form %d times, want 1", got)
	}
	wp3AssertImageClose(t, "stitched tiles vs full", stitched, full1)
}

func TestWP3FormCacheConcurrentSingleflight(t *testing.T) {
	built := wp3BuildVectorFormPDF(wp3FormSpec{dots: 1200, compress: true})
	refDoc, err := OpenBytes(built.data, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer refDoc.Close()
	refPage, _ := refDoc.Page(0)
	refFull := image.NewRGBA(image.Rect(0, 0, 600, 600))
	if err := refPage.Render(context.Background(), refFull, RenderOptions{Scale: 1}); err != nil {
		t.Fatal(err)
	}

	doc, cr := wp3OpenCounting(t, built, Options{})
	defer doc.Close()
	p, _ := doc.Page(0)

	const workers = 6
	areas := []geom.Rect{
		{X0: 200, Y0: 200, X1: 300, Y1: 300},
		{X0: 300, Y0: 200, X1: 400, Y1: 300},
		{X0: 200, Y0: 300, X1: 300, Y1: 400},
		{X0: 300, Y0: 300, X1: 400, Y1: 400},
		{X0: 250, Y0: 250, X1: 350, Y1: 350},
		{X0: 220, Y0: 220, X1: 320, Y1: 320},
	}

	start := make(chan struct{})
	var ready sync.WaitGroup
	var wg sync.WaitGroup
	ready.Add(workers)
	wg.Add(workers)
	errs := make([]error, workers)
	imgs := make([]*image.RGBA, workers)

	for i := range workers {
		go func(idx int) {
			defer wg.Done()
			dst := image.NewRGBA(image.Rect(0, 0, 100, 100))
			ready.Done()
			<-start
			errs[idx] = p.Render(context.Background(), dst, RenderOptions{Scale: 1, Area: areas[idx]})
			imgs[idx] = dst
		}(i)
	}
	ready.Wait()
	close(start)
	wg.Wait()

	for i, e := range errs {
		if e != nil {
			t.Fatalf("worker %d failed: %v", i, e)
		}
		x0, y0 := int(areas[i].X0), int(areas[i].Y0)
		want := image.NewRGBA(image.Rect(0, 0, 100, 100))
		for y := 0; y < 100; y++ {
			copy(want.Pix[want.PixOffset(0, y):want.PixOffset(100, y)],
				refFull.Pix[refFull.PixOffset(x0, y0+y):refFull.PixOffset(x0+100, y0+y)])
		}
		wp3AssertImageClose(t, fmt.Sprintf("worker %d tile", i), imgs[i], want)
	}
	if got := cr.reads.Load(); got != 1 {
		t.Fatalf("concurrent workers read form %d times, want 1", got)
	}
}

func TestWP3FormCacheCancelNoPoisonAndWaiterSucceeds(t *testing.T) {
	built := wp3BuildVectorFormPDF(wp3FormSpec{dots: 1200, compress: true})
	refDoc, err := OpenBytes(built.data, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer refDoc.Close()
	refPage, _ := refDoc.Page(0)
	refFull := image.NewRGBA(image.Rect(0, 0, 600, 600))
	if err := refPage.Render(context.Background(), refFull, RenderOptions{Scale: 1}); err != nil {
		t.Fatal(err)
	}

	t.Run("single_cancel_no_poison", func(t *testing.T) {
		doc, cr := wp3OpenCounting(t, built, Options{})
		defer doc.Close()
		p, _ := doc.Page(0)

		ctx, cancel := context.WithCancel(context.Background())
		var once sync.Once
		cr.onRead = func() {
			once.Do(cancel)
		}
		dst := image.NewRGBA(image.Rect(0, 0, 600, 600))
		err := p.Render(ctx, dst, RenderOptions{Scale: 1})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled render err=%v, want context.Canceled", err)
		}

		cr.onRead = nil
		good := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), good, RenderOptions{Scale: 1}); err != nil {
			t.Fatalf("subsequent render failed: %v", err)
		}
		wp3AssertImageClose(t, "render after cancel", good, refFull)
		if got := cr.reads.Load(); got < 2 {
			t.Fatalf("reads=%d, want >=2 so canceled render did not poison cache", got)
		}
	})

	t.Run("leader_cancel_waiter_completes", func(t *testing.T) {
		doc, cr := wp3OpenCounting(t, built, Options{})
		defer doc.Close()
		p, _ := doc.Page(0)

		entered := make(chan struct{})
		release := make(chan struct{})
		var enterOnce sync.Once
		cr.onRead = func() {
			enterOnce.Do(func() {
				close(entered)
				<-release
			})
		}

		ctx1, cancel1 := context.WithCancel(context.Background())
		defer cancel1()
		err1Ch := make(chan error, 1)
		go func() {
			dst := image.NewRGBA(image.Rect(0, 0, 100, 100))
			err1Ch <- p.Render(ctx1, dst, RenderOptions{Scale: 1, Area: geom.Rect{X0: 200, Y0: 200, X1: 300, Y1: 300}})
		}()

		<-entered

		dst2 := image.NewRGBA(image.Rect(0, 0, 100, 100))
		err2Ch := make(chan error, 1)
		go func() {
			err2Ch <- p.Render(context.Background(), dst2, RenderOptions{Scale: 1, Area: geom.Rect{X0: 250, Y0: 250, X1: 350, Y1: 350}})
		}()

		for range 10 {
			runtime.Gosched()
		}
		time.Sleep(15 * time.Millisecond)

		cancel1()
		select {
		case err1 := <-err1Ch:
			if !errors.Is(err1, context.Canceled) {
				close(release)
				t.Fatalf("leader err=%v, want context.Canceled", err1)
			}
		case <-time.After(2 * time.Second):
			close(release)
			t.Fatal("leader did not return promptly after cancellation")
		}

		close(release)
		if err2 := <-err2Ch; err2 != nil {
			t.Fatalf("waiter failed after leader canceled: %v", err2)
		}
		want2 := image.NewRGBA(image.Rect(0, 0, 100, 100))
		for y := 0; y < 100; y++ {
			copy(want2.Pix[want2.PixOffset(0, y):want2.PixOffset(100, y)],
				refFull.Pix[refFull.PixOffset(250, 250+y):refFull.PixOffset(350, 250+y)])
		}
		wp3AssertImageClose(t, "waiter tile", dst2, want2)

		readsAfterWaiter := cr.reads.Load()
		dst3 := image.NewRGBA(image.Rect(0, 0, 100, 100))
		if err := p.Render(context.Background(), dst3, RenderOptions{Scale: 1, Area: geom.Rect{X0: 220, Y0: 220, X1: 320, Y1: 320}}); err != nil {
			t.Fatal(err)
		}
		if got := cr.reads.Load(); got != readsAfterWaiter {
			t.Fatalf("third tile read form again: got %d want %d", got, readsAfterWaiter)
		}
	})
}

func TestWP3FormCacheUnsafeFallback(t *testing.T) {
	t.Run("blend_multiply_interacts_with_backdrop", func(t *testing.T) {
		page := "q 1 0 0 rg 50 200 200 200 re f 1 0 0 1 50 200 cm /Fm0 Do Q\n" +
			"q 0 0 1 rg 320 200 200 200 re f 1 0 0 1 320 200 cm /Fm0 Do Q\n"
		built := wp3BuildVectorFormPDF(wp3FormSpec{
			dots:       900,
			compress:   true,
			pageStream: page,
			formExtra:  "/GS0 gs 0 1 1 rg 0 0 200 200 re f\n",
			extGState:  "<< /GS0 << /Type /ExtGState /BM /Multiply >> >>",
		})
		doc, err := OpenBytes(built.data, Options{})
		if err != nil {
			t.Fatal(err)
		}
		defer doc.Close()
		p, _ := doc.Page(0)
		dst := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		left := dst.RGBAAt(52, 398)
		right := dst.RGBAAt(322, 398)
		if left.B > 10 || left.R > 10 {
			t.Fatalf("multiply on red backdrop unexpected color: %+v", left)
		}
		if right.B < 240 || right.R > 10 {
			t.Fatalf("multiply on blue backdrop unexpected color: %+v", right)
		}
	})

	t.Run("outer_alpha_uses_original_path", func(t *testing.T) {
		page := "q 0 0.8 0 rg 200 200 200 200 re f /GS0 gs 1 0 0 1 200 200 cm /Fm0 Do Q\n"
		built := wp3BuildVectorFormPDF(wp3FormSpec{
			dots:       900,
			compress:   true,
			pageStream: page,
			formExtra:  "1 0 0 rg 0 0 200 200 re f\n",
			extGState:  "<< /GS0 << /Type /ExtGState /ca 0.5 /CA 0.5 >> >>",
		})
		doc, cr := wp3OpenCounting(t, built, Options{})
		defer doc.Close()
		p, _ := doc.Page(0)
		dst := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		px := dst.RGBAAt(202, 398)
		if px.R < 115 || px.R > 140 || px.G < 90 || px.G > 115 {
			t.Fatalf("outer alpha blended color unexpected: %+v", px)
		}
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		if got := cr.reads.Load(); got != 2 {
			t.Fatalf("outer alpha form should bypass cache and read twice, got %d", got)
		}
	})

	t.Run("soft_mask_uses_original_path", func(t *testing.T) {
		smStream := "0.5 g 0 0 200 200 re f"
		smObj := fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 200 200] /Group << /S /Transparency /CS /DeviceGray >> /Length %d >>\nstream\n%s\nendstream", len(smStream), smStream)
		built := wp3BuildVectorFormPDF(wp3FormSpec{
			dots:        900,
			compress:    true,
			formExtra:   "/GS0 gs 1 0 0 rg 10 10 180 180 re f\n",
			extGState:   "<< /GS0 << /Type /ExtGState /SMask << /Type /Mask /S /Luminosity /G 6 0 R >> >> >>",
			softMaskObj: smObj,
		})
		doc, cr := wp3OpenCounting(t, built, Options{})
		defer doc.Close()
		p, _ := doc.Page(0)
		dst := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		if got := cr.reads.Load(); got != 2 {
			t.Fatalf("soft-masked form should bypass cache and read twice, got %d", got)
		}
	})
}

func TestWP3FormCacheKeyDimensions(t *testing.T) {
	built := wp3BuildVectorFormPDF(wp3FormSpec{dots: 900, compress: true})

	t.Run("theme_switch", func(t *testing.T) {
		doc, cr := wp3OpenCounting(t, built, Options{})
		defer doc.Close()
		p, _ := doc.Page(0)

		dark := &render.Theme{Background: [3]uint8{24, 24, 28}, Foreground: [3]uint8{230, 230, 235}}
		lightImg1 := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), lightImg1, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		darkImg := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), darkImg, RenderOptions{Scale: 1, Theme: dark}); err != nil {
			t.Fatal(err)
		}
		if got := cr.reads.Load(); got != 2 {
			t.Fatalf("light+dark reads=%d, want 2", got)
		}
		if d, _, _ := wp3DiffPixels(lightImg1, darkImg); d < 50 {
			t.Fatalf("dark theme render too close to light render: maxDiff=%d", d)
		}

		lightImg2 := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), lightImg2, RenderOptions{Scale: 1}); err != nil {
			t.Fatal(err)
		}
		if got := cr.reads.Load(); got != 2 {
			t.Fatalf("cached light re-render reads=%d, want 2", got)
		}
		wp3AssertImageClose(t, "cached light theme", lightImg2, lightImg1)
	})

	t.Run("rotate_switch", func(t *testing.T) {
		doc, cr := wp3OpenCounting(t, built, Options{})
		defer doc.Close()
		p, _ := doc.Page(0)

		r0 := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), r0, RenderOptions{Scale: 1, Rotate: 0}); err != nil {
			t.Fatal(err)
		}
		r90 := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), r90, RenderOptions{Scale: 1, Rotate: 90}); err != nil {
			t.Fatal(err)
		}
		if got := cr.reads.Load(); got != 2 {
			t.Fatalf("rotate 0+90 reads=%d, want 2", got)
		}
		r0Again := image.NewRGBA(image.Rect(0, 0, 600, 600))
		if err := p.Render(context.Background(), r0Again, RenderOptions{Scale: 1, Rotate: 0}); err != nil {
			t.Fatal(err)
		}
		if got := cr.reads.Load(); got != 2 {
			t.Fatalf("cached rotate 0 reads=%d, want 2", got)
		}
		wp3AssertImageClose(t, "cached rotate 0", r0Again, r0)
	})

	t.Run("subpixel_phase", func(t *testing.T) {
		doc, cr := wp3OpenCounting(t, built, Options{})
		defer doc.Close()
		p, _ := doc.Page(0)

		dstA := image.NewRGBA(image.Rect(0, 0, 128, 128))
		if err := p.Render(context.Background(), dstA, RenderOptions{Scale: 2, Area: geom.Rect{X0: 210, Y0: 210, X1: 274, Y1: 274}}); err != nil {
			t.Fatal(err)
		}
		dstB := image.NewRGBA(image.Rect(0, 0, 128, 128))
		if err := p.Render(context.Background(), dstB, RenderOptions{Scale: 2, Area: geom.Rect{X0: 220, Y0: 220, X1: 284, Y1: 284}}); err != nil {
			t.Fatal(err)
		}
		if got := cr.reads.Load(); got != 1 {
			t.Fatalf("integer-aligned tiles reads=%d, want 1", got)
		}
		dstHalf := image.NewRGBA(image.Rect(0, 0, 128, 128))
		if err := p.Render(context.Background(), dstHalf, RenderOptions{Scale: 2, Area: geom.Rect{X0: 210.25, Y0: 210.25, X1: 274.25, Y1: 274.25}}); err != nil {
			t.Fatal(err)
		}
		if got := cr.reads.Load(); got != 2 {
			t.Fatalf("half-pixel shifted tile should not reuse zero-phase entry: reads=%d, want 2", got)
		}
	})
}

func TestWP3FormCacheHighZoomTiledAndBudgetAndPurge(t *testing.T) {
	built := wp3BuildVectorFormPDF(wp3FormSpec{dots: 900, compress: true})
	doc, cr := wp3OpenCounting(t, built, Options{CacheBytes: 6 << 20})
	defer doc.Close()
	p, _ := doc.Page(0)

	scale := 8.0
	area := geom.Rect{X0: 240, Y0: 240, X1: 304, Y1: 304}
	tile1 := image.NewRGBA(image.Rect(0, 0, 512, 512))
	if err := p.Render(context.Background(), tile1, RenderOptions{Scale: scale, Area: area}); err != nil {
		t.Fatal(err)
	}
	if !wp3HasNonBackground(tile1, [4]uint8{255, 255, 255, 255}) {
		t.Fatal("high-zoom tile is blank")
	}
	readsFirst := cr.reads.Load()
	if readsFirst == 0 {
		t.Fatal("expected initial form read")
	}

	tile2 := image.NewRGBA(image.Rect(0, 0, 512, 512))
	if err := p.Render(context.Background(), tile2, RenderOptions{Scale: scale, Area: area}); err != nil {
		t.Fatal(err)
	}
	if got := cr.reads.Load(); got != readsFirst {
		t.Fatalf("high-zoom tiled cache missed on repeat tile: got %d want %d", got, readsFirst)
	}
	wp3AssertImageClose(t, "high-zoom repeat tile", tile2, tile1)

	refDoc, err := OpenBytes(built.data, Options{CacheBytes: 4 << 20})
	if err != nil {
		t.Fatal(err)
	}
	defer refDoc.Close()
	refPage, _ := refDoc.Page(0)
	subStitched := image.NewRGBA(image.Rect(0, 0, 512, 512))
	for ty := 0; ty < 512; ty += 256 {
		for tx := 0; tx < 512; tx += 256 {
			sub := image.NewRGBA(image.Rect(0, 0, 256, 256))
			subArea := geom.Rect{
				X0: area.X0 + float64(tx)/scale,
				Y0: area.Y0 + float64(ty)/scale,
				X1: area.X0 + float64(tx+256)/scale,
				Y1: area.Y0 + float64(ty+256)/scale,
			}
			if err := refPage.Render(context.Background(), sub, RenderOptions{Scale: scale, Area: subArea}); err != nil {
				t.Fatal(err)
			}
			for y := 0; y < 256; y++ {
				copy(subStitched.Pix[subStitched.PixOffset(tx, ty+y):subStitched.PixOffset(tx+256, ty+y)],
					sub.Pix[sub.PixOffset(0, y):sub.PixOffset(256, y)])
			}
		}
	}
	wp3AssertImageClose(t, "high-zoom tiled stitch seamless", subStitched, tile1)

	doc.PurgeCache()
	tile3 := image.NewRGBA(image.Rect(0, 0, 512, 512))
	if err := p.Render(context.Background(), tile3, RenderOptions{Scale: scale, Area: area}); err != nil {
		t.Fatal(err)
	}
	if got := cr.reads.Load(); got <= readsFirst {
		t.Fatalf("render after PurgeCache did not re-read form: got %d want > %d", got, readsFirst)
	}
	wp3AssertImageClose(t, "render after PurgeCache", tile3, tile1)
}

func TestWP3LightFormNotCached(t *testing.T) {
	built := wp3BuildVectorFormPDF(wp3FormSpec{dots: 10, compress: true})
	doc, cr := wp3OpenCounting(t, built, Options{})
	defer doc.Close()
	p, _ := doc.Page(0)

	dst := image.NewRGBA(image.Rect(0, 0, 600, 600))
	if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
		t.Fatal(err)
	}
	if err := p.Render(context.Background(), dst, RenderOptions{Scale: 1}); err != nil {
		t.Fatal(err)
	}
	if got := cr.reads.Load(); got != 2 {
		t.Fatalf("light form should not be cached: reads=%d, want 2", got)
	}
}

func wp3OpenVectorSample(b *testing.B) *Document {
	b.Helper()
	path := os.Getenv("GOTERO_VECTOR_SAMPLE")
	if path == "" {
		b.Skip("set GOTERO_VECTOR_SAMPLE")
	}
	doc, err := OpenFile(path, Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { doc.Close() })
	return doc
}

func wp3BenchPageRerender(b *testing.B, pageIdx int, scale float64) {
	doc := wp3OpenVectorSample(b)
	p, err := doc.Page(pageIdx)
	if err != nil {
		b.Fatal(err)
	}
	w, h := p.Size()
	dst := image.NewRGBA(image.Rect(0, 0, int(math.Ceil(w*scale)), int(math.Ceil(h*scale))))
	if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWP3VectorSampleP07Rerender(b *testing.B) {
	wp3BenchPageRerender(b, 6, 2)
}

func BenchmarkWP3VectorSampleP09Rerender(b *testing.B) {
	wp3BenchPageRerender(b, 8, 2)
}

func BenchmarkWP3VectorSampleP07TileDisjoint(b *testing.B) {
	doc := wp3OpenVectorSample(b)
	p, _ := doc.Page(6)
	scale := 6.0
	dst := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	area := geom.Rect{X0: 0, Y0: 500, X1: 1024 / scale, Y1: 500 + 1024/scale}
	b.ResetTimer()
	for range b.N {
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Area: area}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWP3VectorSampleP09TileDisjoint(b *testing.B) {
	doc := wp3OpenVectorSample(b)
	p, _ := doc.Page(8)
	scale := 6.0
	dst := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	area := geom.Rect{X0: 0, Y0: 500, X1: 1024 / scale, Y1: 500 + 1024/scale}
	b.ResetTimer()
	for range b.N {
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Area: area}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWP3VectorSampleP07TileIntersectCached(b *testing.B) {
	doc := wp3OpenVectorSample(b)
	p, _ := doc.Page(6)
	scale := 6.0
	dst := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	area := geom.Rect{X0: 100, Y0: 100, X1: 100 + 1024/scale, Y1: 100 + 1024/scale}
	if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Area: area}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Area: area}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWP3VectorSampleP09TileIntersectCached(b *testing.B) {
	doc := wp3OpenVectorSample(b)
	p, _ := doc.Page(8)
	scale := 6.0
	dst := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	area := geom.Rect{X0: 320, Y0: 320, X1: 320 + 1024/scale, Y1: 320 + 1024/scale}
	if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Area: area}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Area: area}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWP3VectorSampleNormalPageP02Rerender(b *testing.B) {
	wp3BenchPageRerender(b, 1, 2)
}
