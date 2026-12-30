package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

const reflowRow = "工具栏显示「重排阅读」"

func reflowSwitchReader(t *testing.T) (*App, *readerTab, *ui.Tester, func()) {
	t.Helper()
	a, att := biRootTestApp(t)
	tt := newV1Tester(t, a.rootView, 1240, 860)
	a.openTab(att)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur
	if tab == nil || tab.r == nil {
		t.Fatal("reader tab did not open")
	}
	a.set.pane = paneReader
	st := newV1Tester(t, a.settingsView, 760, 1400)
	st.Frame()
	return a, tab, tt, func() {
		t.Helper()
		if err := st.Click(reflowRow); err != nil {
			t.Fatal(err)
		}
		st.Frame()
		wp3bSettle(tt, 4)
	}
}

func TestReflowSwitchHidesReflowAndReturnsToPDF(t *testing.T) {
	a, tab, tt, flip := reflowSwitchReader(t)
	if err := tt.Click("重排阅读"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "reflow mode", func() bool {
		_, body := tt.Find("正文")
		return body && tab.bi.mode == biModeRead
	})

	flip()
	biWait(t, a, tt, "back on the original PDF", func() bool {
		_, canvas := tt.Find("阅读区")
		return canvas && tab.bi.mode == biModePDF
	})
	if testerHasExact(tt, "重排阅读") {
		t.Fatalf("reflow still offered after switching it off: %v", tt.Texts())
	}
	if !testerHasExact(tt, "原版 PDF") || !testerHasExact(tt, "双语对照") {
		t.Fatalf("switching reflow off also removed the other modes: %v", tt.Texts())
	}

	flip()
	if !testerHasExact(tt, "重排阅读") {
		t.Fatalf("reflow missing after switching it back on: %v", tt.Texts())
	}
}

func TestReflowAndBilingualBothOffLeaveNoModeBar(t *testing.T) {
	a, tab, tt, flip := reflowSwitchReader(t)
	flip()
	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "bilingual mode", func() bool {
		_, body := tt.Find("正文")
		return body && tab.bi.mode == biModeDual
	})

	a.setBiEnabled(false)
	biWait(t, a, tt, "back on the original PDF", func() bool {
		_, canvas := tt.Find("阅读区")
		return canvas && tab.bi.mode == biModePDF
	})
	for _, label := range []string{"原版 PDF", "重排阅读", "双语对照"} {
		if testerHasExact(tt, label) {
			t.Fatalf("%q still shows with a single reading mode left: %v", label, tt.Texts())
		}
	}
}

func TestReopeningAReflowedPaperWithReflowOffShowsPDF(t *testing.T) {
	for _, mode := range []string{"read", "dual"} {
		t.Run(mode, func(t *testing.T) {
			a, att := biRootTestApp(t)
			key, err := a.st.ItemKey(att)
			if err != nil {
				t.Fatal(err)
			}
			if err := a.st.SetPref(biStatePrefix+key, `{"mode":"`+mode+`","block":0,"off":0}`); err != nil {
				t.Fatal(err)
			}
			a.setBoolPref("reader.reflow", false)
			a.setBoolPref(prefBiOn, false)
			tt := newV1Tester(t, a.rootView, 1240, 860)
			a.openTab(att)
			wp3bSettle(tt, 6)
			tab := a.tabs().cur
			if tab == nil || tab.r == nil {
				t.Fatal("reader tab did not open")
			}
			if tab.bi != nil && tab.bi.mode != biModePDF {
				t.Fatalf("reopened in mode %d with reflow and bilingual off, want the original PDF", tab.bi.mode)
			}
			if _, ok := tt.Find("阅读区"); !ok {
				t.Fatalf("PDF canvas missing: %v", tt.Texts())
			}
		})
	}
}
