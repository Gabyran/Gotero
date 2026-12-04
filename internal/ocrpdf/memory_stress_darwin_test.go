//go:build darwin

package ocrpdf

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gotero/internal/ocr"
)

func sampleChildRSSKB(rootPID int) (int64, int) {
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,rss=,comm=").Output()
	if err != nil {
		return 0, 0
	}
	var childKB int64
	childCount := 0
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		ppid, err1 := strconv.Atoi(f[1])
		rss, err2 := strconv.ParseInt(f[2], 10, 64)
		if err1 != nil || err2 != nil || ppid != rootPID {
			continue
		}
		// Exclude the ps command itself.
		if strings.HasSuffix(f[3], "ps") {
			continue
		}
		childKB += rss
		childCount++
	}
	return childKB, childCount
}

func TestMemoryPressureBoundedAndReclaimed(t *testing.T) {
	if !ocr.Available() {
		t.Skip("Vision unavailable")
	}
	doc := makeMultiPageScannedJPEGDoc(t, "zh", 12, 150)

	pid := os.Getpid()
	var stop atomic.Bool
	var peakChildKB atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			kb, _ := sampleChildRSSKB(pid)
			for {
				prev := peakChildKB.Load()
				if kb <= prev || peakChildKB.CompareAndSwap(prev, kb) {
					break
				}
			}
			time.Sleep(40 * time.Millisecond)
		}
	}()

	res, err := Run(context.Background(), doc, Options{})
	stop.Store(true)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if res.OCRPages != 12 {
		t.Fatalf("ocrPages = %d, want 12", res.OCRPages)
	}

	peakMB := float64(peakChildKB.Load()) / 1024
	// Default memory-aware worker budget should keep child RSS strictly bounded.
	const maxChildMB = 1300.0
	if peakMB > maxChildMB {
		t.Fatalf("peak child RSS = %.1f MB, exceeds %.0f MB safety ceiling", peakMB, maxChildMB)
	}
	t.Logf("12-page default pool (workers=%d): peak child RSS = %.1f MB", ocr.DefaultPoolWorkers(ocr.LevelAccurate), peakMB)

	// Verify all worker subprocesses are completely reaped after Run returns.
	deadline := time.Now().Add(2 * time.Second)
	for {
		endKB, endCount := sampleChildRSSKB(pid)
		if endCount == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("leaked %d OCR worker process(es) holding %.1f MB after Run", endCount, float64(endKB)/1024)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestMemoryPressureLongSoak(t *testing.T) {
	if os.Getenv("GOTERO_MEM_STRESS") != "1" {
		t.Skip("set GOTERO_MEM_STRESS=1 to run 100-page memory soak test")
	}
	if !ocr.Available() {
		t.Skip("Vision unavailable")
	}
	doc := makeMultiPageScannedJPEGDoc(t, "zh", 100, 150)
	runtime.GC()

	pid := os.Getpid()
	var stop atomic.Bool
	var peakChildKB atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			kb, _ := sampleChildRSSKB(pid)
			for {
				prev := peakChildKB.Load()
				if kb <= prev || peakChildKB.CompareAndSwap(prev, kb) {
					break
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()

	t0 := time.Now()
	res, err := Run(context.Background(), doc, Options{})
	el := time.Since(t0)
	stop.Store(true)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	if res.OCRPages != 100 {
		t.Fatalf("ocrPages = %d, want 100", res.OCRPages)
	}
	peakMB := float64(peakChildKB.Load()) / 1024
	t.Logf("100-page soak (workers=%d): wall=%v (%.1f ms/page), peak child RSS=%.1f MB",
		ocr.DefaultPoolWorkers(ocr.LevelAccurate), el.Round(time.Millisecond),
		float64(el.Milliseconds())/100, peakMB)
	if peakMB > 1400 {
		t.Fatalf("100-page soak peak child RSS = %.1f MB exceeds 1400 MB", peakMB)
	}
	if _, cnt := sampleChildRSSKB(pid); cnt != 0 {
		t.Fatalf("leaked %d worker processes after soak", cnt)
	}
}
