package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"testing"
	"time"

	"gotero/internal/plugin"
	"gotero/internal/store"
)

type perfLap struct {
	t    *testing.T
	last time.Time
	all  time.Time
}

func newPerfLap(t *testing.T) *perfLap {
	now := time.Now()
	return &perfLap{t: t, last: now, all: now}
}

func (l *perfLap) mark(name string) time.Duration {
	now := time.Now()
	d := now.Sub(l.last)
	l.last = now
	l.t.Logf("%-22s %8s  (累计 %s)", name, d.Round(10*time.Microsecond), now.Sub(l.all).Round(10*time.Microsecond))
	return d
}

func perfApp(t *testing.T, lap *perfLap) *App {
	dir := realLibraryDir(t)
	st, err := store.Open(filepath.Join(dir, "gotero.db"))
	if err != nil {
		t.Skip("no gotero library:", err)
	}
	t.Cleanup(func() { st.Close() })
	lap.mark("store.Open")
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	lap.mark("plugin.NewHost")
	a := &App{dir: dir, st: st, sort: "title", nav: "lib", sideW: 220, detailW: 380, sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	return a
}

func mb(n uint64) float64 { return float64(n) / (1 << 20) }

func writeHeapProfile(t *testing.T, path string) {
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	runtime.GC()
	if err := pprof.WriteHeapProfile(f); err != nil {
		t.Fatal(err)
	}
}

func footprintSummary(t *testing.T) string {
	if runtime.GOOS != "darwin" {
		return ""
	}
	out, err := exec.Command("footprint", "-p", strconv.Itoa(os.Getpid())).CombinedOutput()
	if err != nil {
		return err.Error()
	}
	var keep []string
	for _, line := range strings.Split(string(out), "\n") {
		for _, k := range []string{"Footprint:", "Malloc Small", "Malloc Large", "Malloc Tiny", "Malloc Medium", "Untagged", "IOSurface", "IOAccelerator", "TOTAL", "phys_footprint"} {
			if strings.Contains(line, k) {
				keep = append(keep, strings.TrimSpace(line))
				break
			}
		}
	}
	return strings.Join(keep, "\n")
}

func memLine(label string) string {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return fmt.Sprintf("%s: HeapAlloc=%.1fMB HeapInuse=%.1fMB HeapIdle-未归还=%.1fMB Sys=%.1fMB",
		label, mb(ms.HeapAlloc), mb(ms.HeapInuse), mb(ms.HeapIdle-ms.HeapReleased), mb(ms.Sys))
}
