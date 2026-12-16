package ocrpdf

import (
	"context"
	"errors"
	"image"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gotero/internal/ocr"
	"gotero/internal/pdf"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/zotero"
)

func openPDF(t *testing.T, path string) *pdf.Document {
	t.Helper()
	doc, err := pdf.OpenFile(path, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func openFixture(t *testing.T, name string) *pdf.Document {
	t.Helper()
	return openPDF(t, filepath.Join("..", "reader", "testdata", name+".pdf"))
}

func openZoteroFixture(t *testing.T, name string) *pdf.Document {
	t.Helper()
	return openPDF(t, filepath.Join("..", "pdf", "zotero", "testdata", name+".pdf"))
}

func reopen(t *testing.T, data []byte) *pdf.Document {
	t.Helper()
	if data == nil {
		t.Fatal("no output document")
	}
	doc, err := pdf.OpenBytes(data, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func rotated(t *testing.T, doc *pdf.Document, degrees int) *pdf.Document {
	t.Helper()
	data, err := zotero.RotatePages(context.Background(), doc, []int{0}, degrees)
	if err != nil {
		t.Fatal(err)
	}
	return reopen(t, data)
}

type fakeOCR struct {
	text  string
	where func(img *image.RGBA) image.Rectangle
	lines bool
	calls int
	err   error
}

func (f *fakeOCR) recognize(_ context.Context, img *image.RGBA, _ []string) ([]ocr.Line, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	b := f.where(img)
	if f.lines {
		return []ocr.Line{{Text: f.text, Bounds: b}}, nil
	}
	return []ocr.Line{{
		Text:   f.text,
		Bounds: b,
		Words:  []ocr.Word{{Text: f.text, Bounds: b}},
	}}, nil
}

func wordBox(img *image.RGBA) image.Rectangle {
	b := img.Bounds()
	return image.Rect(b.Min.X+b.Dx()/4, b.Min.Y+b.Dy()/3, b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/3+b.Dy()/120)
}

func pageGeometry(t *testing.T, doc *pdf.Document, dpi, maxSide int) (*image.RGBA, float64) {
	t.Helper()
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	w, h := p.Size()
	scale := float64(dpi) / 72
	if m := math.Max(w, h); m*scale > float64(maxSide) {
		scale = float64(maxSide) / m
	}
	return image.NewRGBA(image.Rect(0, 0, int(math.Ceil(w*scale)), int(math.Ceil(h*scale)))), scale
}

func findWord(t *testing.T, doc *pdf.Document, want string) (pdf.TextWord, *pdf.TextPage) {
	t.Helper()
	p, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	tp, err := p.TextPage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range tp.Words {
		if w.Text == want {
			return w, tp
		}
	}
	t.Fatalf("%q not found in text page, whole text %q", want, tp.String())
	return pdf.TextWord{}, nil
}

func checkDirection(t *testing.T, tp *pdf.TextPage, w pdf.TextWord) {
	t.Helper()
	prev := math.Inf(-1)
	for i := w.Start; i < w.End; i++ {
		c := tp.Chars[i]
		if c.Ignorable {
			continue
		}
		cx := (c.Bounds.X0 + c.Bounds.X1) / 2
		if cx < prev-0.5 {
			t.Fatalf("char %q at x %v follows x %v", c.Text, cx, prev)
		}
		prev = cx
	}
}

func checkNear(t *testing.T, got geom.Rect, want image.Rectangle, scale float64) {
	t.Helper()
	wx := (float64(want.Min.X) + float64(want.Max.X)) / 2 / scale
	wy := (float64(want.Min.Y) + float64(want.Max.Y)) / 2 / scale
	gx := (got.X0 + got.X1) / 2
	gy := (got.Y0 + got.Y1) / 2
	if math.Abs(gx-wx) > 2 || math.Abs(gy-wy) > 2 {
		t.Fatalf("word center (%v,%v) too far from (%v,%v) for box %v at scale %v", gx, gy, wx, wy, want, scale)
	}
}

func TestRunPlainPage(t *testing.T) {
	doc := openFixture(t, "scanned")
	fake := &fakeOCR{text: "Gotero", where: wordBox}
	res, err := Run(context.Background(), doc, Options{Recognize: fake.recognize})
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls != 1 || res.OCRPages != 1 || res.SkippedPages != 0 {
		t.Fatalf("calls %d ocr %d skipped %d", fake.calls, res.OCRPages, res.SkippedPages)
	}
	if res.Data == nil {
		t.Fatal("no data")
	}
	out := reopen(t, res.Data)
	got, tp := findWord(t, out, "Gotero")
	checkDirection(t, tp, got)
	img, scale := pageGeometry(t, doc, 300, 4000)
	checkNear(t, got.Bounds, wordBox(img), scale)
}

func TestRunLineWithoutWords(t *testing.T) {
	doc := openFixture(t, "scanned")
	fake := &fakeOCR{text: "LineOnly", where: wordBox, lines: true}
	res, err := Run(context.Background(), doc, Options{Recognize: fake.recognize})
	if err != nil {
		t.Fatal(err)
	}
	out := reopen(t, res.Data)
	got, _ := findWord(t, out, "LineOnly")
	if got.Text != "LineOnly" {
		t.Fatalf("got %q", got.Text)
	}
}

func TestRunRotatedPages(t *testing.T) {
	for _, deg := range []int{90, 180, 270} {
		base := openFixture(t, "scanned")
		doc := rotated(t, base, deg)
		p, err := doc.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		if p.Rotate != deg {
			t.Fatalf("rotate %d, want %d", p.Rotate, deg)
		}
		fake := &fakeOCR{text: "Rotated", where: wordBox}
		res, err := Run(context.Background(), doc, Options{Recognize: fake.recognize})
		if err != nil {
			t.Fatalf("%d: %v", deg, err)
		}
		if fake.calls != 1 || res.OCRPages != 1 {
			t.Fatalf("%d: calls %d ocr %d", deg, fake.calls, res.OCRPages)
		}
		out := reopen(t, res.Data)
		got, tp := findWord(t, out, "Rotated")
		checkDirection(t, tp, got)
		img, scale := pageGeometry(t, doc, 300, 4000)
		checkNear(t, got.Bounds, wordBox(img), scale)
	}
}

func TestRunAgainSkips(t *testing.T) {
	doc := openFixture(t, "scanned")
	fake := &fakeOCR{text: "Again", where: wordBox}
	res, err := Run(context.Background(), doc, Options{Recognize: fake.recognize})
	if err != nil {
		t.Fatal(err)
	}
	second := reopen(t, res.Data)
	again := &fakeOCR{text: "Again", where: wordBox}
	res2, err := Run(context.Background(), second, Options{Recognize: again.recognize})
	if err != nil {
		t.Fatal(err)
	}
	if res2.Data != nil {
		t.Fatal("second run produced data")
	}
	if again.calls != 0 {
		t.Fatalf("second run called recognize %d times", again.calls)
	}
	if res2.SkippedPages != second.NumPages() {
		t.Fatalf("skipped %d, want %d", res2.SkippedPages, second.NumPages())
	}
}

func TestRunSkipsExistingText(t *testing.T) {
	doc := openZoteroFixture(t, "annots")
	fake := &fakeOCR{text: "Never", where: wordBox}
	res, err := Run(context.Background(), doc, Options{Pages: []int{0}, Recognize: fake.recognize})
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls != 0 {
		t.Fatalf("recognize called %d times", fake.calls)
	}
	if res.SkippedPages != 1 || res.OCRPages != 0 || res.Data != nil {
		t.Fatalf("skipped %d ocr %d data %v", res.SkippedPages, res.OCRPages, res.Data)
	}
}

func TestRunPagesFilter(t *testing.T) {
	doc := openFixture(t, "scanned")
	var progress []int
	fake := &fakeOCR{text: "Filter", where: wordBox}
	res, err := Run(context.Background(), doc, Options{
		Pages:     []int{0, -1, 1000},
		Recognize: fake.recognize,
		Progress:  func(done, total int) { progress = append(progress, done, total) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(progress) != 4 || progress[0] != 0 || progress[1] != 1 || progress[2] != 1 || progress[3] != 1 {
		t.Fatalf("progress %v, want [0 1 1 1]", progress)
	}
	if res.OCRPages != 1 {
		t.Fatalf("ocr pages %d", res.OCRPages)
	}
}

func TestRunProgressTotal(t *testing.T) {
	doc := openFixture(t, "en")
	var last [2]int
	fake := &fakeOCR{text: "Progress", where: wordBox}
	_, err := Run(context.Background(), doc, Options{
		Pages:     []int{0, 1},
		Recognize: fake.recognize,
		Progress:  func(done, total int) { last = [2]int{done, total} },
	})
	if err != nil {
		t.Fatal(err)
	}
	if last != [2]int{2, 2} {
		t.Fatalf("last progress %v", last)
	}
}

func TestRunCanceled(t *testing.T) {
	doc := openFixture(t, "scanned")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fake := &fakeOCR{text: "Cancel", where: wordBox}
	_, err := Run(ctx, doc, Options{Recognize: fake.recognize})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
}

func TestRunRecognizeError(t *testing.T) {
	doc := openFixture(t, "scanned")
	fake := &fakeOCR{text: "Boom", where: wordBox, err: errors.New("boom")}
	_, err := Run(context.Background(), doc, Options{Recognize: fake.recognize})
	if err == nil || !strings.Contains(err.Error(), "page 0") {
		t.Fatalf("err %v", err)
	}
}

func TestLinesToOCRWordsNormalizesLineHeights(t *testing.T) {

	horiz := ocr.Line{
		Text:   "sino a original y",
		Bounds: image.Rect(100, 200, 500, 236),
		Words: []ocr.Word{
			{Text: "sino", Bounds: image.Rect(100, 210, 170, 230)},
			{Text: "a", Bounds: image.Rect(185, 214, 205, 230)},
			{Text: "original", Bounds: image.Rect(220, 200, 360, 236)},
			{Text: "y", Bounds: image.Rect(375, 210, 395, 236)},
		},
	}
	words := linesToOCRWords([]ocr.Line{horiz}, geom.Identity)
	if len(words) != 4 {
		t.Fatalf("words = %d", len(words))
	}
	for i, w := range words {
		if w.Rect[1] != 200 || w.Rect[3] != 236 {
			t.Fatalf("word %d %q vertical bounds = [%v,%v], want [200,236]", i, w.Text, w.Rect[1], w.Rect[3])
		}
	}

	skew := ocr.Line{
		Text:   "left mid right",
		Bounds: image.Rect(100, 300, 700, 380),
		Words: []ocr.Word{
			{Text: "left", Bounds: image.Rect(100, 300, 200, 326)},
			{Text: "mid", Bounds: image.Rect(320, 328, 420, 350)},
			{Text: "right", Bounds: image.Rect(580, 354, 700, 380)},
		},
	}
	skewWords := linesToOCRWords([]ocr.Line{skew}, geom.Identity)
	if len(skewWords) != 3 {
		t.Fatalf("skew words = %d", len(skewWords))
	}
	h0 := skewWords[0].Rect[3] - skewWords[0].Rect[1]
	for i, w := range skewWords {
		h := w.Rect[3] - w.Rect[1]
		if math.Abs(h-h0) > 0.01 {
			t.Fatalf("skew word %d height %v != %v", i, h, h0)
		}
		if h > 30 {
			t.Fatalf("skew word %d height %v inflated by tilt", i, h)
		}
	}
	if !(skewWords[0].Rect[1] < skewWords[1].Rect[1] && skewWords[1].Rect[1] < skewWords[2].Rect[1]) {
		t.Fatalf("skew word vertical positions did not track tilt: %+v", skewWords)
	}
}

func TestRunEmitsInitialZeroProgressBeforeRecognize(t *testing.T) {
	doc := openFixture(t, "scanned")
	var mu sync.Mutex
	var events [][2]int
	zeroSeen := make(chan struct{}, 1)
	_, err := Run(context.Background(), doc, Options{
		Progress: func(done, total int) {
			mu.Lock()
			events = append(events, [2]int{done, total})
			mu.Unlock()
			if done == 0 && total == 1 {
				select {
				case zeroSeen <- struct{}{}:
				default:
				}
			}
		},
		Recognize: func(ctx context.Context, img *image.RGBA, languages []string) ([]ocr.Line, error) {
			select {
			case <-zeroSeen:
			case <-time.After(2 * time.Second):
				return nil, errors.New("initial Progress(0, 1) was not emitted before Recognize")
			}
			b := wordBox(img)
			return []ocr.Line{{Text: "Ready", Bounds: b, Words: []ocr.Word{{Text: "Ready", Bounds: b}}}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := [][2]int{{0, 1}, {1, 1}}
	if !slices.Equal(events, want) {
		t.Fatalf("progress events = %v, want %v", events, want)
	}
}

func TestRunEmptyPagesNeverEmitsZeroZeroProgress(t *testing.T) {
	doc := openFixture(t, "scanned")
	called := false
	fake := &fakeOCR{text: "Unused", where: wordBox}
	res, err := Run(context.Background(), doc, Options{
		Pages:     []int{-1, 9999},
		Recognize: fake.recognize,
		Progress: func(done, total int) {
			called = true
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("Progress was called for empty page list")
	}
	if res.OCRPages != 0 || res.SkippedPages != 0 || res.Data != nil {
		t.Fatalf("res = %+v", res)
	}
}

func TestRunAllSkippedEmitsInitialAndFinalProgress(t *testing.T) {
	doc := openZoteroFixture(t, "annots")
	var mu sync.Mutex
	var events [][2]int
	fake := &fakeOCR{text: "Never", where: wordBox}
	res, err := Run(context.Background(), doc, Options{
		Pages:     []int{0},
		Recognize: fake.recognize,
		Progress: func(done, total int) {
			mu.Lock()
			events = append(events, [2]int{done, total})
			mu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if fake.calls != 0 || res.SkippedPages != 1 || res.OCRPages != 0 {
		t.Fatalf("calls=%d skipped=%d ocr=%d", fake.calls, res.SkippedPages, res.OCRPages)
	}
	want := [][2]int{{0, 1}, {1, 1}}
	if !slices.Equal(events, want) {
		t.Fatalf("progress events = %v, want %v", events, want)
	}
}
