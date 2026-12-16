//go:build darwin

package ocr

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func childWorkerPIDs(t *testing.T) []int {
	t.Helper()
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,comm=").Output()
	if err != nil {
		t.Fatalf("ps failed: %v", err)
	}
	root := os.Getpid()
	var pids []int
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, err1 := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil || ppid != root {
			continue
		}
		if strings.HasSuffix(f[2], "ps") {
			continue
		}
		pids = append(pids, pid)
	}
	slices.Sort(pids)
	return pids
}

func waitNoChildWorkers(t *testing.T, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		pids := childWorkerPIDs(t)
		if len(pids) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected 0 child OCR workers, still alive: %v", pids)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestWarmPoolReuseAcrossOpenBackend(t *testing.T) {
	if !Available() {
		t.Skip("Vision unavailable")
	}
	useTestWorkerPool(t)
	t.Cleanup(ShutdownWarmPools)
	ShutdownWarmPools()

	enImg := renderPage(t, "en.pdf")

	b1, err := OpenBackend(EngineSystem, "", nil, PoolOptions{Level: LevelAccurate})
	if err != nil {
		t.Fatal(err)
	}
	if b1.Workers() < 2 {
		b1.Close()
		t.Fatalf("expected multi-process warm pool, got %d workers", b1.Workers())
	}
	lines1, err := b1.Recognize(context.Background(), enImg, Options{Level: LevelAccurate})
	if err != nil {
		b1.Close()
		t.Fatal(err)
	}
	if !hasText(lines1, "Attention Is All You Need") {
		b1.Close()
		t.Fatalf("first recognize missed expected title")
	}
	pids1 := childWorkerPIDs(t)
	if len(pids1) == 0 {
		b1.Close()
		t.Fatal("expected active child worker processes")
	}

	if err := b1.Close(); err != nil {
		t.Fatal(err)
	}
	if err := b1.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
	if _, err := b1.Recognize(context.Background(), enImg, Options{Level: LevelAccurate}); err == nil {
		t.Fatal("expected error calling Recognize on closed backend lease")
	}

	pidsAfterClose := childWorkerPIDs(t)
	if !slices.Equal(pids1, pidsAfterClose) {
		t.Fatalf("warm pool did not retain workers after Close: before=%v after=%v", pids1, pidsAfterClose)
	}

	tOpen := time.Now()
	b2, err := OpenBackend(EngineSystem, "", nil, PoolOptions{Level: LevelAccurate})
	openDur := time.Since(tOpen)
	if err != nil {
		t.Fatal(err)
	}
	defer b2.Close()

	pids2 := childWorkerPIDs(t)
	if !slices.Equal(pids1, pids2) {
		t.Fatalf("second OpenBackend spawned different workers: first=%v second=%v", pids1, pids2)
	}
	if openDur > 100*time.Millisecond {
		t.Fatalf("warm OpenBackend took %v, want <100ms", openDur)
	}

	lines2, err := b2.Recognize(context.Background(), enImg, Options{Level: LevelAccurate})
	if err != nil {
		t.Fatal(err)
	}
	if !hasText(lines2, "Attention Is All You Need") {
		t.Fatal("second recognize missed expected title")
	}
	if err := b2.Close(); err != nil {
		t.Fatal(err)
	}

	ShutdownWarmPools()
	waitNoChildWorkers(t, 2*time.Second)
}

func TestWarmPoolPrewarmNonBlockingAndReusable(t *testing.T) {
	if !Available() {
		t.Skip("Vision unavailable")
	}
	useTestWorkerPool(t)
	t.Cleanup(ShutdownWarmPools)
	ShutdownWarmPools()

	enImg := renderPage(t, "en.pdf")

	t0 := time.Now()
	Prewarm(LevelFast)
	if el := time.Since(t0); el > 100*time.Millisecond {
		t.Fatalf("Prewarm blocked for %v", el)
	}

	wantWorkers := DefaultPoolWorkers(LevelFast)
	deadline := time.Now().Add(5 * time.Second)
	for len(childWorkerPIDs(t)) < wantWorkers {
		if time.Now().After(deadline) {
			t.Fatalf("Prewarm spawned %d workers, want %d", len(childWorkerPIDs(t)), wantWorkers)
		}
		time.Sleep(20 * time.Millisecond)
	}
	prewarmPIDs := childWorkerPIDs(t)

	b, err := OpenBackend(EngineSystem, "", nil, PoolOptions{Level: LevelFast})
	if err != nil {
		t.Fatal(err)
	}
	gotPIDs := childWorkerPIDs(t)
	if !slices.Equal(prewarmPIDs, gotPIDs) {
		b.Close()
		t.Fatalf("OpenBackend did not reuse prewarmed workers: prewarm=%v got=%v", prewarmPIDs, gotPIDs)
	}

	lines, err := b.Recognize(context.Background(), enImg, Options{Level: LevelFast, Languages: []string{"en-US"}})
	if err != nil {
		b.Close()
		t.Fatal(err)
	}
	if !hasText(lines, "Attention Is All You Need") {
		b.Close()
		t.Fatal("prewarmed fast pool missed expected title")
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}

	ShutdownWarmPools()
	waitNoChildWorkers(t, 2*time.Second)
}

func TestWarmPoolIdleAutoReclaim(t *testing.T) {
	if !Available() {
		t.Skip("Vision unavailable")
	}
	useTestWorkerPool(t)
	prev := setWarmPoolIdleTimeout(150 * time.Millisecond)
	t.Cleanup(func() {
		setWarmPoolIdleTimeout(prev)
		ShutdownWarmPools()
	})
	ShutdownWarmPools()

	enImg := renderPage(t, "en.pdf")
	b, err := OpenBackend(EngineSystem, "", nil, PoolOptions{Level: LevelFast})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Recognize(context.Background(), enImg, Options{Level: LevelFast, Languages: []string{"en-US"}}); err != nil {
		b.Close()
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if len(childWorkerPIDs(t)) == 0 {
		t.Fatal("expected warm pool workers to stay alive immediately after Close")
	}

	waitNoChildWorkers(t, 3*time.Second)
}

func TestWarmPoolConcurrentLeasesAndShutdownWhileInUse(t *testing.T) {
	if !Available() {
		t.Skip("Vision unavailable")
	}
	useTestWorkerPool(t)
	t.Cleanup(ShutdownWarmPools)
	ShutdownWarmPools()

	enImg := renderPage(t, "en.pdf")
	b1, err := OpenBackend(EngineSystem, "", nil, PoolOptions{Level: LevelFast})
	if err != nil {
		t.Fatal(err)
	}
	b2, err := OpenBackend(EngineSystem, "", nil, PoolOptions{Level: LevelFast})
	if err != nil {
		b1.Close()
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, b := range []Backend{b1, b2} {
		wg.Add(1)
		go func(be Backend) {
			defer wg.Done()
			lines, rerr := be.Recognize(context.Background(), enImg, Options{Level: LevelFast, Languages: []string{"en-US"}})
			if rerr != nil {
				errs <- rerr
				return
			}
			if !hasText(lines, "Attention Is All You Need") {
				errs <- context.DeadlineExceeded
			}
		}(b)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		b1.Close()
		b2.Close()
		t.Fatalf("concurrent lease failed: %v", e)
	}

	if err := b1.Close(); err != nil {
		t.Fatal(err)
	}
	ShutdownWarmPools()

	lines, err := b2.Recognize(context.Background(), enImg, Options{Level: LevelFast, Languages: []string{"en-US"}})
	if err != nil {
		b2.Close()
		t.Fatalf("in-use lease failed after ShutdownWarmPools: %v", err)
	}
	if !hasText(lines, "Attention Is All You Need") {
		b2.Close()
		t.Fatal("in-use lease missed text after ShutdownWarmPools")
	}
	if err := b2.Close(); err != nil {
		t.Fatal(err)
	}

	waitNoChildWorkers(t, 2*time.Second)
}

func hasText(lines []Line, sub string) bool {
	for _, l := range lines {
		if strings.Contains(l.Text, sub) {
			return true
		}
	}
	return false
}

func BenchmarkWarmPoolColdVsHotTTFP(b *testing.B) {
	if !Available() {
		b.Skip("Vision unavailable")
	}
	exe, err := os.Executable()
	if err != nil {
		b.Fatal(err)
	}
	SetWorkerCommand(exe, WorkerArg)
	b.Cleanup(func() {
		ShutdownWarmPools()
		SetWorkerCommand("")
	})

	enImg := renderPage(&testing.T{}, "en.pdf")

	b.Run("cold_open_plus_first_page_accurate", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			ShutdownWarmPools()
			t0 := time.Now()
			be, err := OpenBackend(EngineSystem, "", nil, PoolOptions{Level: LevelAccurate})
			openEl := time.Since(t0)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := be.Recognize(context.Background(), enImg, Options{Level: LevelAccurate}); err != nil {
				be.Close()
				b.Fatal(err)
			}
			ttfp := time.Since(t0)
			be.Close()
			b.ReportMetric(float64(openEl.Microseconds())/1000.0, "open_ms")
			b.ReportMetric(float64(ttfp.Microseconds())/1000.0, "ttfp_ms")
		}
	})

	b.Run("warm_open_plus_first_page_accurate", func(b *testing.B) {
		ShutdownWarmPools()
		Prewarm(LevelAccurate)
		be0, err := OpenBackend(EngineSystem, "", nil, PoolOptions{Level: LevelAccurate})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := be0.Recognize(context.Background(), enImg, Options{Level: LevelAccurate}); err != nil {
			be0.Close()
			b.Fatal(err)
		}
		be0.Close()

		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			t0 := time.Now()
			be, err := OpenBackend(EngineSystem, "", nil, PoolOptions{Level: LevelAccurate})
			openEl := time.Since(t0)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := be.Recognize(context.Background(), enImg, Options{Level: LevelAccurate}); err != nil {
				be.Close()
				b.Fatal(err)
			}
			ttfp := time.Since(t0)
			be.Close()
			b.ReportMetric(float64(openEl.Microseconds())/1000.0, "open_ms")
			b.ReportMetric(float64(ttfp.Microseconds())/1000.0, "ttfp_ms")
		}
	})
}
