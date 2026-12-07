//go:build mygo_v0_pending

package app

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
	"gotero/internal/store"
)

func heatTestApp(t *testing.T) (*App, int64, int64) {
	t.Helper()
	f := newLibFixture(t)
	a := f.a
	item := f.item["ITEMAAAA"]
	att := progressAttachment(t, a, item, "ATT00001", "application/pdf")
	return a, item, att
}

func heatPosFor(att int64, page, total int) heatPos {
	return heatPos{key: "ATT00001", item: att, kind: store.ReadTimeKindPDF, unit: page, total: total, sig: fmt.Sprint(page)}
}

func TestHeatTimerCountsTicksRatherThanWallGap(t *testing.T) {
	a := &App{}
	base := time.Date(2024, 5, 1, 10, 0, 0, 0, time.Local)
	a.heatEnter(base, heatPos{key: "K", item: 7, kind: store.ReadTimeKindPDF, unit: 3, total: 100, sig: "3"})
	a.heatAdvance(base.Add(time.Second), true)
	if got := a.heat.pend; got < 0.99 || got > 1.01 {
		t.Fatalf("one second counted as %v", got)
	}
	a.heatAdvance(base.Add(10*time.Second), true)
	if got := a.heat.pend; got > 4.1 {
		t.Fatalf("a long gap was counted: %v", got)
	}
	a.heatAdvance(base.Add(70*time.Second), false)
	if got := a.heat.pend; got > 4.1 {
		t.Fatalf("a paused gap was counted: %v", got)
	}
	a.heatAdvance(base.Add(71*time.Second), true)
	if got := a.heat.pend; got < 4.9 || got > 5.2 {
		t.Fatalf("counting did not resume: %v", got)
	}
}

func TestHeatTimerCapsOneStayOnAPage(t *testing.T) {
	a := &App{}
	at := time.Date(2024, 5, 1, 10, 0, 0, 0, time.Local)
	a.heatEnter(at, heatPos{key: "K", item: 7, kind: store.ReadTimeKindPDF, unit: 3, total: 100, sig: "3"})
	for i := 0; i < 2000; i++ {
		at = at.Add(time.Second)
		a.heatAdvance(at, true)
	}
	if a.heat.stay > heatStayLimit+0.01 {
		t.Fatalf("a stay grew to %v", a.heat.stay)
	}
	if a.heat.pend > heatStayLimit+0.01 {
		t.Fatalf("banked %v seconds on one page", a.heat.pend)
	}
	a.heatEnter(at.Add(time.Second), heatPos{key: "K", item: 7, kind: store.ReadTimeKindPDF, unit: 4, total: 100, sig: "4"})
	if a.heat.stay != 0 {
		t.Fatalf("turning the page kept the capped stay: %v", a.heat.stay)
	}
	a.heatAdvance(at.Add(2*time.Second), true)
	if a.heat.pend <= heatStayLimit {
		t.Fatal("a new page did not count again")
	}
}

func TestHeatTimerNewDocumentStartsFresh(t *testing.T) {
	a := &App{}
	at := time.Date(2024, 5, 1, 10, 0, 0, 0, time.Local)
	a.heatEnter(at, heatPos{key: "A", item: 1, kind: store.ReadTimeKindPDF, unit: 3, total: 100, sig: "3"})
	a.heatAdvance(at.Add(time.Second), true)
	before := a.heat.pend
	a.heatEnter(at.Add(time.Hour), heatPos{key: "B", item: 2, kind: store.ReadTimeKindPDF, unit: 9, total: 10, sig: "9"})
	if got := a.heat.pend; got != before {
		t.Fatalf("switching documents banked the gap: %v", got)
	}
	a.heatAdvance(at.Add(time.Hour+time.Second), true)
	if got := a.heat.pend; got < before+0.99 || got > before+1.01 {
		t.Fatalf("the new document did not count: %v", got)
	}
}

func TestHeatTickFlushesEveryFifteenSeconds(t *testing.T) {
	a, _, att := heatTestApp(t)
	tt := ui.NewTester(func(c *ui.Context) {
		a.heatTick(c, heatPosFor(att, 3, 100))
	}, 320, 200)
	tt.Frame()
	for i := 0; i < 40; i++ {
		tt.Advance(heatTickEvery)
	}
	d, ok := a.st.ReadTimeDetail(att)
	if !ok {
		t.Fatal("nothing was stored")
	}
	if d.Secs < 15 || d.Secs > 42 {
		t.Fatalf("stored %d seconds after 40 seconds of reading", d.Secs)
	}
	if d.Top != 3 || d.Total != 100 || d.Kind != store.ReadTimeKindPDF {
		t.Fatalf("stored %+v", d)
	}
	a.heatLeave()
	left := 0.0
	for _, v := range a.heat.pending {
		left += v
	}
	if left >= 1 {
		t.Fatalf("closing the reader left %v seconds unflushed", left)
	}
}

func heatCounted(a *App, att int64) int {
	d, _ := a.st.ReadTimeDetail(att)
	return d.Secs + int(a.heat.pend)
}

func TestHeatTickWaitsForForegroundInput(t *testing.T) {
	a, _, att := heatTestApp(t)
	tt := ui.NewTester(func(c *ui.Context) {
		a.heatTick(c, heatPosFor(att, 3, 100))
	}, 320, 200)
	tt.Frame()
	for i := 0; i < 20; i++ {
		tt.Advance(heatTickEvery)
	}
	first := heatCounted(a, att)
	if first < 15 {
		t.Fatalf("counted %d seconds in twenty", first)
	}
	tt.SetWindowActive(false)
	tt.Frame()
	for i := 0; i < 20; i++ {
		tt.Advance(heatTickEvery)
	}
	if got := heatCounted(a, att); got > first+1 {
		t.Fatalf("counted %d seconds in a background window", got-first)
	}
	tt.SetWindowActive(true)
	tt.Frame()
	for i := 0; i < 5; i++ {
		tt.Advance(heatTickEvery)
	}
	if got := heatCounted(a, att); got < first+4 {
		t.Fatalf("counted only %d seconds after the window came back", got-first)
	}
	tt.SetWindowHidden(true)
	tt.Frame()
	before := heatCounted(a, att)
	for i := 0; i < 20; i++ {
		tt.Advance(heatTickEvery)
	}
	if got := heatCounted(a, att); got > before+1 {
		t.Fatalf("counted %d seconds in a hidden window", got-before)
	}
}

func TestHeatTickStopsAfterAMinuteWithoutInput(t *testing.T) {
	a, _, att := heatTestApp(t)
	pos := heatPosFor(att, 3, 100)
	tt := ui.NewTester(func(c *ui.Context) {
		a.heatTick(c, pos)
	}, 320, 200)
	tt.Frame()
	tt.Advance(70 * time.Second)
	got := heatCounted(a, att)
	if got < 55 || got > 62 {
		t.Fatalf("counted %d seconds of a read that stopped after a minute", got)
	}
	tt.Advance(30 * time.Second)
	if again := heatCounted(a, att); again != got {
		t.Fatalf("counted %d more seconds with nobody there", again-got)
	}
	pos.unit, pos.sig = 4, "4"
	tt.Frame()
	tt.Advance(5 * time.Second)
	if again := heatCounted(a, att); again < got+4 {
		t.Fatalf("a scroll did not wake the timer: %+d", again-got)
	}
}

func TestHeatTouchMarksActivity(t *testing.T) {
	a := &App{}
	at := time.Date(2024, 5, 1, 10, 0, 0, 0, time.Local)
	a.heatTouch(ui.InputEvent{Kind: ui.InputKeyDown, Time: at})
	if !a.heat.act.Equal(at) {
		t.Fatalf("keyboard at %v", a.heat.act)
	}
	a.heatTouch(ui.InputEvent{Kind: ui.InputPointerMove, Time: at.Add(time.Minute)})
	if a.heat.act.Equal(at.Add(time.Minute)) {
		t.Fatal("moving the pointer counts as reading")
	}
}

func TestHeatSettingsToggleAndClear(t *testing.T) {
	a, item, att := heatTestApp(t)
	if !a.heatEnabled() {
		t.Fatal("reading time is off by default")
	}
	if err := a.st.AddReadTime(store.ReadTimeWrite{Item: att, Kind: store.ReadTimeKindPDF, Unit: 5, Total: 40, Day: "2024-05-01", Secs: 90}); err != nil {
		t.Fatal(err)
	}
	a.loadChildren()
	a.loadHeat(a.items)
	if h := a.heatOf(item); h.Secs != 90 {
		t.Fatalf("list heat %+v", h)
	}
	tt := ui.NewTester(a.view, 1240, 780)
	tt.Frame()
	a.heatClear([]int64{item})
	if _, ok := a.st.ReadTimeDetail(att); ok {
		t.Fatal("clearing left rows")
	}
	if a.heatOf(item).Secs != 0 {
		t.Fatalf("clearing left heat %+v", a.heatOf(item))
	}
	a.setHeatEnabled(false)
	if a.heatEnabled() || a.st.Pref(prefHeatOn, "") != "false" {
		t.Fatalf("switch did not persist")
	}
	if err := a.st.AddReadTime(store.ReadTimeWrite{Item: att, Kind: store.ReadTimeKindPDF, Unit: 5, Total: 40, Day: "2024-05-01", Secs: 30}); err != nil {
		t.Fatal(err)
	}
	a.heatClearAll()
	if items, _ := a.st.ReadTimeTotal(); items != 0 {
		t.Fatalf("%d items kept their reading time", items)
	}
	a.setHeatEnabled(true)
	if !a.heatEnabled() {
		t.Fatal("switch did not come back")
	}
}

func TestHeatSegmentsSpreadAcrossTheDocument(t *testing.T) {
	d := store.ReadTimeDetail{
		Kind:  store.ReadTimeKindPDF,
		Total: 100,
		Secs:  130,
		Top:   51,
		Units: []store.ReadTimeUnit{
			{Kind: store.ReadTimeKindPDF, Unit: 1, Secs: 10},
			{Kind: store.ReadTimeKindPDF, Unit: 51, Secs: 100},
			{Kind: store.ReadTimeKindPDF, Unit: 100, Secs: 20},
		},
	}
	segs := heatSegs(d, 10)
	if len(segs) != 10 {
		t.Fatalf("segments %d", len(segs))
	}
	if segs[0].from != 1 || segs[9].from != 91 {
		t.Fatalf("segments start at %d and %d", segs[0].from, segs[9].from)
	}
	if segs[0].secs != 10 || segs[5].secs != 100 || segs[9].secs != 20 {
		t.Fatalf("segments %+v", segs)
	}
	if got := heatPeak(segs); got != 100 {
		t.Fatalf("peak %d", got)
	}
	heat := heatFromDetail(3, d, 4)
	if heat.Secs != 130 || heat.Span != 100 || heat.Peak != 100 || heat.Buckets[0] != 10 || heat.Buckets[2] != 100 || heat.Buckets[3] != 20 {
		t.Fatalf("heat %+v", heat)
	}
	if heatHint(d) != "共读了 2 分钟，最久的是第 51 页" {
		t.Fatalf("hint %q", heatHint(d))
	}
}

func TestHeatSoftMaxAndCustomAppearance(t *testing.T) {
	// 1. Short skim (<60s) is floored at 60s so 10s never glows at 100%.
	skim := store.ReadTimeHeat{Secs: 10, Span: 100, Peak: 10, Buckets: []int{10}}
	if soft := heatSoftMax(skim); soft != 60 {
		t.Fatalf("skim softMax = %v, want 60", soft)
	}
	// 2. Outlier peak is soft-capped at mean + 0.5*(peak - mean) like Ethereal Style.
	deep := store.ReadTimeHeat{Secs: 21950, Span: 278, Peak: 1470, Buckets: []int{1470, 300}}
	soft := heatSoftMax(deep)
	if soft < 750 || soft > 800 {
		t.Fatalf("deep softMax = %v, want ~774", soft)
	}

	// 3. 默认朱砂，跟着明暗主题换 token；预设存 key，自定义存 hex。
	a := testApp(t)
	if a.heatColorSpec() != "mark" {
		t.Fatalf("default color = %q", a.heatColorSpec())
	}
	if got := colorHex(a.heatColor(&ui.Theme{})); got != "#c43c2b" {
		t.Fatalf("light mark = %s", got)
	}
	if got := colorHex(a.heatColor(&ui.Theme{Dark: true})); got != "#e2725f" {
		t.Fatalf("dark mark = %s", got)
	}
	if a.setHeatColor("not-a-color") {
		t.Fatal("invalid hex should fail")
	}
	if a.heat.colorErr == "" {
		t.Fatal("expected validation error message")
	}
	if !a.setHeatColor("#62B6B7") || a.heatColorSpec() != "#62b6b7" {
		t.Fatalf("custom color = %q", a.heatColorSpec())
	}
	a.setHeatStrength(2)
	a.heat.colorLoaded, a.heat.strengthLoaded = false, false
	if a.heatColorSpec() != "#62b6b7" || a.heatStrength() != 2 {
		t.Fatalf("reloaded = %q %d", a.heatColorSpec(), a.heatStrength())
	}
	if !a.setHeatColor("#FFC6D3") || a.heatColorSpec() != "ethereal" {
		t.Fatalf("ethereal hex should map to preset, got %q", a.heatColorSpec())
	}
	a.resetHeatAppearance()
	if a.heatColorSpec() != "mark" || a.heatStrength() != heatStrengthDefault {
		t.Fatalf("reset failed: %q %d", a.heatColorSpec(), a.heatStrength())
	}
}

func TestHeatStrengthEqualizesColors(t *testing.T) {
	paper := ui.Hex("#fbfbf9")
	drop := func(hex string) float64 {
		c := ui.Hex(hex)
		a := heatMaxAlpha(c, paper, heatStrengthDefault)
		mixed := colorMix(paper, c, a)
		return colorLuma(paper) - colorLuma(mixed)
	}
	mark, moss := drop("#c43c2b"), drop("#2f7a4b")
	if math.Abs(mark-moss) > 0.015 || math.Abs(mark-0.12) > 0.015 {
		t.Fatalf("同一档浓淡下朱砂和苔绿应该一样重：mark=%.3f moss=%.3f", mark, moss)
	}
	if a := heatMaxAlpha(ui.Hex("#c43c2b"), paper, 1); a < 0.15 || a > 0.25 {
		t.Fatalf("朱砂标准档 alpha = %.2f，应在 0.15~0.25 之间", a)
	}
	if a := heatMaxAlpha(ui.Hex("#ffc6d3"), paper, 1); a < 0.7 {
		t.Fatalf("柔粉标准档 alpha = %.2f，应接近 Ethereal 原来的 0.7", a)
	}
}

func TestHeatLegacyOpacityMapsToStrength(t *testing.T) {
	a := testApp(t)
	if err := a.st.SetPref(prefHeatColor, "#ffc6d3"); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefHeatOpacity, "0.7"); err != nil {
		t.Fatal(err)
	}
	if got := a.heatStrength(); got != 1 {
		t.Fatalf("Ethereal 默认 0.7 应落到标准档，得到 %d", got)
	}
	b := testApp(t)
	if err := b.st.SetPref(prefHeatOpacity, "0.7"); err != nil {
		t.Fatal(err)
	}
	if got := b.heatStrength(); got != 1 {
		t.Fatalf("只迁来透明度、没有颜色时应按 Ethereal 柔粉换算成标准档，得到 %d", got)
	}
	if got := heatLegacyStrength(0.4, "ethereal"); got != 0 {
		t.Fatalf("0.4 柔粉应落到淡档，得到 %d", got)
	}
	if got := heatLegacyStrength(1.0, "#c43c2b"); got != 2 {
		t.Fatalf("1.0 朱砂应落到浓档，得到 %d", got)
	}
}

func TestHeatUnitOfFlowReaders(t *testing.T) {
	epub := &flowReader{kind: flowEPUB, spine: []int{0, 1, 2}, docs: map[int]*flowChapter{}}
	if kind, unit, total := epub.heatUnit(flowPos{Chapter: 1}); kind != store.ReadTimeKindChapter || unit != 2 || total != 3 {
		t.Fatalf("epub unit %q %d/%d", kind, unit, total)
	}
	single := &flowReader{kind: flowMarkdown, snap: &flowChapter{doc: &flowdoc.Doc{Blocks: make([]flowdoc.Block, 10)}},
		docs: map[int]*flowChapter{0: {doc: &flowdoc.Doc{Blocks: make([]flowdoc.Block, 10)}}}}
	kind, unit, total := single.heatUnit(flowPos{Block: 5})
	if kind != store.ReadTimeKindSegment || unit != 7 || total != 10 {
		t.Fatalf("markdown unit %q %d/%d", kind, unit, total)
	}
}
