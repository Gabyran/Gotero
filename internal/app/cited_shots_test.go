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
	st := ui.NewTester(fx.a.settingsView, 880, 900)
	st.Frame()
	if !st.HasText("立即更新全部") {
		t.Fatalf("settings shot misses the button: %v", st.Texts())
	}
	trWriteShot(t, st, "cited-settings.png")

	fx.a.cited.StartBatch([]citations.Query{{DOI: "10.1000/arco"}, {DOI: "10.1000/niebla"}})
	st.Frame()
	trWriteShot(t, st, "cited-settings-busy.png")
}
