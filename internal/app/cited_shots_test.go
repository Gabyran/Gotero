//go:build mygo_v0_pending

package app

import (
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
	"gotero/internal/store"
)

func TestCitedScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_CITED_SHOTS") == "" {
		t.Skip("set GOTERO_CITED_SHOTS=1 to write screenshots")
	}
	now := time.Now()
	rows := []store.CitedCountRow{
		citedCacheRow("doi:10.1000/arco", 128, now),
		citedCacheRow("doi:10.1000/niebla", 42, now),
		citedCacheRow("doi:10.1000/orilla", 7, now),
	}
	fx := newCitedApp(t, rows, &citedStub{})
	setDOI(t, fx.a, fx.item["ITEMAAAA"], "10.1000/arco")
	setDOI(t, fx.a, fx.item["ITEMBBBB"], "10.1000/niebla")
	setDOI(t, fx.a, fx.item["ITEMCCCC"], "10.1000/orilla")
	fx.a.reload()
	tt := ui.NewTester(fx.a.view, 1240, 1400)
	tt.Frame()
	if err := tt.Click("Arco de la niebla"); err != nil {
		t.Fatalf("select row: %v", err)
	}
	tt.Frame()
	if !tt.HasText("被引次数") {
		t.Fatalf("screenshot misses the column: %v", tt.Texts())
	}
	trWriteShot(t, tt, "cited-table.png")

	fx.a.set.pane = paneCited
	st := ui.NewTester(fx.a.settingsView, 760, 560)
	st.SetDark(false)
	st.Frame()
	if !st.HasText("立即更新全部") {
		t.Fatalf("settings shot misses the button: %v", st.Texts())
	}
	trWriteShot(t, st, "cited-settings-light.png")

	st.SetDark(true)
	st.Frame()
	trWriteShot(t, st, "cited-settings-dark.png")

	busyStub := &citedBlockingStub{
		citedStub: citedStub{works: map[string]citations.Work{"10.1000/arco": {Cited: 128}}},
		gate:      make(chan struct{}),
	}
	fxBusy := newCitedApp(t, nil, busyStub)
	fxBusy.a.set.pane = paneCited
	fxBusy.a.cited.StartBatch([]citations.Query{
		{DOI: "10.1000/arco", Title: "Deep Residual Learning for Image Recognition"},
		{Title: "Attention Is All You Need", Author: "Vaswani", Year: "2017"},
	})
	stBusy := ui.NewTester(fxBusy.a.settingsView, 760, 560)
	stBusy.SetDark(false)
	stBusy.Frame()
	trWriteShot(t, stBusy, "cited-settings-busy-light.png")

	stBusy.SetDark(true)
	stBusy.Frame()
	trWriteShot(t, stBusy, "cited-settings-busy-dark.png")
	close(busyStub.gate)
}
