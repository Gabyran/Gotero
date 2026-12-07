//go:build mygo_v0_pending

package app

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func hugeChapterEPUB(t *testing.T, blocks int) []byte {
	var body strings.Builder
	for i := 0; i < blocks; i++ {
		fmt.Fprintf(&body, "<p>Bloque %d con unas palabras de relleno para medir el rendimiento del lector nativo.</p>", i)
	}
	return buildFlowEPUB(t, []flowTestChapter{{title: "Largo", body: body.String()}})
}

func TestFlowLongChapterBuildsFewBlocks(t *testing.T) {
	r := flowReaderOpts(t, hugeChapterEPUB(t, 5000), "application/epub+zip", nil, nil)
	tt := ui.NewTester(r.view, 1100, 800)
	flowSettle(tt, 12)
	total := len(r.blocks())
	if total < 5000 {
		t.Fatalf("blocks = %d", total)
	}
	if r.layout == nil {
		t.Fatal("layout not measured")
	}
	if r.builtBlocks >= total/10 {
		t.Fatalf("built %d of %d blocks at rest", r.builtBlocks, total)
	}
	maxBuilt := 0
	frames := 40
	times := make([]time.Duration, 0, frames)
	for i := 0; i < frames; i++ {
		r.scroll.Y += 120
		start := time.Now()
		tt.Frame()
		times = append(times, time.Since(start))
		if r.builtBlocks > maxBuilt {
			maxBuilt = r.builtBlocks
		}
	}
	if maxBuilt >= total/4 {
		t.Fatalf("built up to %d of %d blocks while scrolling", maxBuilt, total)
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows 上帧耗时波动大，性能阈值只在 macOS 和 Linux 上卡")
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	per := times[len(times)/2]
	limit := 4 * time.Millisecond
	if os.Getenv("CI") != "" {
		limit = 16 * time.Millisecond
	}
	if per > limit {
		t.Fatalf("frame took %v, want under %v", per, limit)
	}
	t.Logf("per frame %v, built %d of %d", per, maxBuilt, total)
}
