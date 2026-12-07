package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
	"gotero/internal/store"
)

func citedWriteShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, tt.Image()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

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

	settingsView := func() {
		fx.a.useTheme()
		fx.a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(fx.a.settingsCited)
			})
		})
	}
	st := newV1Tester(t, settingsView, 760, 560)
	st.SetDark(false)
	st.Frame()
	if !st.HasText("立即更新全部") {
		t.Fatalf("settings shot misses the button: %v", st.Texts())
	}
	citedWriteShot(t, st, "cited-settings-light.png")

	st.SetDark(true)
	st.Frame()
	citedWriteShot(t, st, "cited-settings-dark.png")

	busyStub := &citedBlockingStub{
		citedStub: citedStub{works: map[string]citations.Work{"10.1000/arco": {Cited: 128}}},
		gate:      make(chan struct{}),
	}
	fxBusy := newCitedApp(t, nil, busyStub)
	fxBusy.a.cited.StartBatch([]citations.Query{
		{DOI: "10.1000/arco", Title: "Deep Residual Learning for Image Recognition"},
		{Title: "Attention Is All You Need", Author: "Vaswani", Year: "2017"},
	})
	stBusy := newV1Tester(t, func() {
		fxBusy.a.useTheme()
		fxBusy.a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(fxBusy.a.settingsCited)
			})
		})
	}, 760, 560)
	stBusy.SetDark(false)
	stBusy.Frame()
	citedWriteShot(t, stBusy, "cited-settings-busy-light.png")

	stBusy.SetDark(true)
	stBusy.Frame()
	citedWriteShot(t, stBusy, "cited-settings-busy-dark.png")
	close(busyStub.gate)
}
