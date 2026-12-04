//go:build darwin

package ocr

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os"
	"strings"
	"sync"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == WorkerArg {
		RunWorkerMain()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func useTestWorkerPool(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	SetWorkerCommand(exe, WorkerArg)
	t.Cleanup(func() { SetWorkerCommand("") })
}

func TestPoolMultiProcessChineseAndEnglish(t *testing.T) {
	if !Available() {
		t.Skip("Vision unavailable")
	}
	useTestWorkerPool(t)

	zhImg := renderPage(t, "zh.pdf")
	enImg := renderPage(t, "en.pdf")

	pool, err := NewPool(PoolOptions{Workers: 4})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if pool.Workers() < 2 {
		t.Fatalf("expected multi-process pool with >=2 workers, got %d", pool.Workers())
	}

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			lines, err := pool.Recognize(context.Background(), zhImg, Options{})
			if err != nil {
				errs <- err
				return
			}
			found := false
			for _, l := range lines {
				if strings.Contains(l.Text, "先秦典籍") {
					found = true
					break
				}
			}
			if !found {
				errs <- context.DeadlineExceeded
			}
		}()
		go func() {
			defer wg.Done()
			lines, err := pool.Recognize(context.Background(), enImg, Options{})
			if err != nil {
				errs <- err
				return
			}
			found := false
			for _, l := range lines {
				if strings.Contains(l.Text, "Attention Is All You Need") {
					found = true
					break
				}
			}
			if !found {
				errs <- context.DeadlineExceeded
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("worker failed: %v", err)
	}
}

func TestPoolRecognizeEncodedJPEGAndFastLevel(t *testing.T) {
	if !Available() {
		t.Skip("Vision unavailable")
	}
	useTestWorkerPool(t)

	enImg := renderPage(t, "en.pdf")
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, enImg, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}

	pool, err := NewPool(PoolOptions{Workers: 2, Level: LevelFast})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	lines, err := pool.RecognizeEncoded(context.Background(), jpg.Bytes(), enImg.Rect.Dx(), enImg.Rect.Dy(), Options{
		Languages: []string{"en-US"},
		Level:     LevelFast,
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range lines {
		if strings.Contains(l.Text, "Attention Is All You Need") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("fast encoded JPEG OCR missed title; got %d lines", len(lines))
	}
}

func TestPoolSubImageOffsetPreserved(t *testing.T) {
	if !Available() {
		t.Skip("Vision unavailable")
	}
	useTestWorkerPool(t)

	enImg := renderPage(t, "en.pdf")
	off := image.Pt(17, 29)
	shifted := &image.RGBA{
		Pix:    enImg.Pix,
		Stride: enImg.Stride,
		Rect:   enImg.Rect.Add(off),
	}

	pool, err := NewPool(PoolOptions{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	lines, err := pool.Recognize(context.Background(), shifted, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 {
		t.Fatal("no lines")
	}
	for _, l := range lines {
		if l.Bounds.Min.X < off.X-2 || l.Bounds.Min.Y < off.Y-2 {
			t.Fatalf("bounds %v did not preserve offset %v", l.Bounds, off)
		}
	}
}

func TestPoolCancellation(t *testing.T) {
	if !Available() {
		t.Skip("Vision unavailable")
	}
	useTestWorkerPool(t)

	pool, err := NewPool(PoolOptions{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	if _, err := pool.Recognize(ctx, img, Options{}); err != context.Canceled {
		t.Fatalf("got err %v, want context.Canceled", err)
	}
}
