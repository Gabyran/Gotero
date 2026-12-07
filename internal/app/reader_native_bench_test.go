//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"sort"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
)

func demoDoc(pages int) (pdfapi.Document, error) {
	return pdfapi.Demo{Pages: pages, Title: "Native PDF rendering"}.Open(context.Background(), bytes.NewReader(nil), 0)
}

func frameTimes(t *testing.T, tt *ui.Tester, n int) []time.Duration {
	t.Helper()
	out := make([]time.Duration, 0, n)
	for i := 0; i < n; i++ {
		start := time.Now()
		tt.Frame()
		out = append(out, time.Since(start))
	}
	return out
}

func percentiles(d []time.Duration, ps ...float64) []time.Duration {
	sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
	out := make([]time.Duration, 0, len(ps))
	for _, p := range ps {
		idx := int(float64(len(d)-1) * p)
		out = append(out, d[idx])
	}
	return out
}

func TestNativeReaderFirstScreenTime(t *testing.T) {
	start := time.Now()
	r, _ := demoNative(t, 100)
	tt := ui.NewTester(r.view, 1400, 900)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if len(r.bmps) > 0 {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if len(r.bmps) == 0 {
		t.Fatal("first screen never rendered")
	}
	t.Logf("first screen %s", time.Since(start).Round(time.Millisecond))
}
