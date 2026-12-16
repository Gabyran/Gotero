package ocrpdf

import (
	"context"
	"fmt"
	"image"
	"math"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/ocr"
	"gotero/internal/pdf"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == ocr.WorkerArg {
		ocr.RunWorkerMain()
		os.Exit(0)
	}
	if exe, err := os.Executable(); err == nil {
		ocr.SetWorkerCommand(exe, ocr.WorkerArg)
	}
	code := m.Run()
	ocr.ShutdownWarmPools()
	os.Exit(code)
}

func makeMultiPageScannedJPEGDoc(t *testing.T, fixture string, pages int, dpi float64) *pdf.Document {
	t.Helper()
	srcDoc := openFixture(t, fixture)
	nSrc := srcDoc.NumPages()
	p0, err := srcDoc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	pw, ph := p0.Size()
	scale := dpi / 72.0
	rendered := make([]*image.RGBA, nSrc)
	for i := 0; i < nSrc; i++ {
		p, err := srcDoc.Page(i)
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, int(math.Ceil(pw*scale)), int(math.Ceil(ph*scale))))
		if err := p.Render(context.Background(), img, pdf.RenderOptions{Scale: scale, SkipMarkup: true}); err != nil {
			t.Fatal(err)
		}
		rendered[i] = img
	}
	imgs := make([]*image.RGBA, pages)
	for i := 0; i < pages; i++ {
		imgs[i] = rendered[i%nSrc]
	}
	pdfBytes := buildScannedJPEGPDF(t, imgs, pw, ph)
	doc, err := pdf.OpenBytes(pdfBytes, pdf.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc
}

func BenchmarkOCRPDFEndToEnd(b *testing.B) {
	if !ocr.Available() {
		b.Skip("native OCR unavailable")
	}

	t := &testing.T{}
	zhDoc := makeMultiPageScannedJPEGDoc(t, "zh", 30, 150)
	enDoc := makeMultiPageScannedJPEGDoc(t, "en", 30, 200)

	cases := []struct {
		name string
		doc  *pdf.Document
		opt  Options
	}{
		{"zh_30p_serial_300dpi_render", zhDoc, Options{DPI: 300, Workers: 1, Recognize: ocr.Recognize}},
		{"zh_30p_turbo_accurate", zhDoc, Options{}},
		{"en_30p_serial_300dpi_render", enDoc, Options{DPI: 300, Workers: 1, Recognize: ocr.Recognize}},
		{"en_30p_turbo_accurate", enDoc, Options{}},
		{"en_30p_turbo_fast", enDoc, Options{Fast: true, Languages: []string{"en-US"}}},
	}

	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				t0 := time.Now()
				res, err := Run(context.Background(), tc.doc, tc.opt)
				if err != nil {
					b.Fatal(err)
				}
				el := time.Since(t0)
				if res.OCRPages != tc.doc.NumPages() {
					b.Fatalf("ocrPages = %d, want %d", res.OCRPages, tc.doc.NumPages())
				}
				b.ReportMetric(float64(el.Milliseconds())/float64(res.OCRPages), "ms/page")
				b.ReportMetric(float64(res.OCRPages)/el.Seconds(), "pages/s")
				fmt.Printf("  %-30s %2d pages in %6dms => %5.1f ms/page (%5.1f pages/s)\n",
					tc.name, res.OCRPages, el.Milliseconds(),
					float64(el.Milliseconds())/float64(res.OCRPages),
					float64(res.OCRPages)/el.Seconds())
			}
		})
	}
}

func BenchmarkOCRPDFColdVsWarmTTFP(b *testing.B) {
	if !ocr.Available() {
		b.Skip("native OCR unavailable")
	}
	b.Cleanup(ocr.ShutdownWarmPools)

	t := &testing.T{}
	zhDoc := makeMultiPageScannedJPEGDoc(t, "zh", 12, 150)
	enDoc := makeMultiPageScannedJPEGDoc(t, "en", 12, 150)

	cases := []struct {
		name  string
		doc   *pdf.Document
		opt   Options
		level ocr.Level
	}{
		{"zh_12p_accurate", zhDoc, Options{}, ocr.LevelAccurate},
		{"en_12p_fast", enDoc, Options{Fast: true, Languages: []string{"en-US"}}, ocr.LevelFast},
	}

	for _, tc := range cases {
		b.Run(tc.name+"_cold", func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				ocr.ShutdownWarmPools()
				var zeroUs, firstUs atomic.Int64
				t0 := time.Now()
				opt := tc.opt
				opt.Progress = func(done, total int) {
					us := time.Since(t0).Microseconds()
					if done == 0 {
						zeroUs.CompareAndSwap(0, us)
					} else if done >= 1 {
						firstUs.CompareAndSwap(0, us)
					}
				}
				res, err := Run(context.Background(), tc.doc, opt)
				if err != nil {
					b.Fatal(err)
				}
				if res.OCRPages != tc.doc.NumPages() {
					b.Fatalf("ocrPages = %d, want %d", res.OCRPages, tc.doc.NumPages())
				}
				b.ReportMetric(float64(zeroUs.Load())/1000.0, "prog0_ms")
				b.ReportMetric(float64(firstUs.Load())/1000.0, "ttfp_ms")
				fmt.Printf("  %-24s prog0=%6.2fms  TTFP=%6.1fms  total=%6.1fms\n",
					tc.name+"_cold", float64(zeroUs.Load())/1000.0, float64(firstUs.Load())/1000.0, float64(time.Since(t0).Microseconds())/1000.0)
			}
		})

		b.Run(tc.name+"_warm", func(b *testing.B) {
			ocr.ShutdownWarmPools()
			if _, err := Run(context.Background(), tc.doc, tc.opt); err != nil {
				b.Fatal(err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var zeroUs, firstUs atomic.Int64
				t0 := time.Now()
				opt := tc.opt
				opt.Progress = func(done, total int) {
					us := time.Since(t0).Microseconds()
					if done == 0 {
						zeroUs.CompareAndSwap(0, us)
					} else if done >= 1 {
						firstUs.CompareAndSwap(0, us)
					}
				}
				res, err := Run(context.Background(), tc.doc, opt)
				if err != nil {
					b.Fatal(err)
				}
				if res.OCRPages != tc.doc.NumPages() {
					b.Fatalf("ocrPages = %d, want %d", res.OCRPages, tc.doc.NumPages())
				}
				b.ReportMetric(float64(zeroUs.Load())/1000.0, "prog0_ms")
				b.ReportMetric(float64(firstUs.Load())/1000.0, "ttfp_ms")
				fmt.Printf("  %-24s prog0=%6.2fms  TTFP=%6.1fms  total=%6.1fms\n",
					tc.name+"_warm", float64(zeroUs.Load())/1000.0, float64(firstUs.Load())/1000.0, float64(time.Since(t0).Microseconds())/1000.0)
			}
		})
	}
}
