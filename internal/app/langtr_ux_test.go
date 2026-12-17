package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func TestPDFAutoTranslateWaitsUntilDragRelease(t *testing.T) {
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	var calls []string
	r.opts.Translate = func(ctx context.Context, text string, next bool) (trResult, error) {
		calls = append(calls, text)
		return trResult{Text: "译文：" + text, Detected: "en", Service: "假服务"}, nil
	}
	r.opts.Pref = func(key, def string) string {
		if key == prefTrAuto {
			return "true"
		}
		return def
	}

	page, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(page.Chars) == 0 {
		t.Fatalf("no text on page 0: %v", err)
	}
	line := page.Chars[0].Line
	rect := page.Chars[0].Rect
	for _, ch := range page.Chars {
		if ch.Line == line {
			rect = rect.Union(ch.Rect)
		}
	}
	pane := r.panes[0]
	box := pane.layout.Pages[0]
	dr := pane.layout.DisplayRect(box, rect)
	y := pane.canvasY + box.Y - pane.scroll + dr.Y0 + dr.H()/2
	x0 := pane.canvasX + box.X - pane.scrollX + dr.X0 + 2
	x1 := x0 + dr.W() - 4

	tt.Press(ui.Point{X: x0, Y: y}, 0)
	settle(tt, 1)
	tt.MoveTo(ui.Point{X: x0 + (x1-x0)*0.4, Y: y})
	tt.Advance(trAutoDelay + 150*time.Millisecond)
	settle(tt, 2)
	if len(calls) != 0 {
		t.Fatalf("auto translate fired mid-drag before release: calls=%v", calls)
	}

	tt.MoveTo(ui.Point{X: x1, Y: y})
	tt.Release(ui.Point{X: x1, Y: y})
	settle(tt, 3)
	fullSel := strings.TrimSpace(r.sel.Text)
	if fullSel == "" {
		t.Fatal("selection empty after drag release")
	}
	tt.Advance(trAutoDelay + 100*time.Millisecond)
	want := "译文：" + fullSel
	trWaitText(t, tt, want)
	if len(calls) != 1 || calls[0] != fullSel {
		t.Fatalf("calls = %v, want single call with full selection %q", calls, fullSel)
	}
}

func TestPDFTranslationCardScalesWithDocumentZoom(t *testing.T) {
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.Translate = trFake()

	r.fit = false
	r.zoom = 1.0
	r.relayout(r.viewW)
	r.changed()
	settle(tt, 4)

	dragSelectFirstLine(t, tt, r)
	if err := tt.Click("翻译"); err != nil {
		t.Fatalf("translate button: %v", err)
	}
	trWaitText(t, tt, "译文："+strings.TrimSpace(r.sel.Text))
	font1x := r.trCardFontSize()
	if font1x < 14 {
		t.Fatalf("1x zoom font size = %.1f, want >= 14", font1x)
	}
	card1x, ok := tt.Find("翻译卡片")
	if !ok {
		t.Fatal("translation card not found at 1x zoom")
	}

	r.fit = false
	r.zoom = 2.0
	r.relayout(r.viewW)
	r.changed()
	settle(tt, 4)

	font2x := r.trCardFontSize()
	if font2x <= font1x+3 {
		t.Fatalf("2x zoom font size = %.1f did not scale proportionally from 1x %.1f", font2x, font1x)
	}
	if font2x > 26 {
		t.Fatalf("2x zoom font size = %.1f exceeded cap 26", font2x)
	}
	card2x, ok := tt.Find("翻译卡片")
	if !ok {
		t.Fatal("translation card not found at 2x zoom")
	}
	if card2x.W <= card1x.W {
		t.Fatalf("card width did not scale with zoom: 1x=%.1f 2x=%.1f", card1x.W, card2x.W)
	}
	if card2x.X+card2x.W > r.panes[0].canvasX+r.panes[0].viewW+2 {
		t.Fatalf("scaled card overflowed viewport: card=%+v paneW=%.1f", card2x, r.panes[0].viewW)
	}
}

func TestFlowTranslationCardMatchesDocumentFontSizeAndScalePref(t *testing.T) {
	prefs := map[string]string{}
	data := buildFlowEPUB(t, []flowTestChapter{{
		title: "Chapter 1",
		body:  "<p>The quick brown fox jumps over the lazy dog in a quiet library.</p>",
	}})
	fr := flowReaderOpts(t, data, "application/epub+zip", nil, func(o *flowOptions) {
		o.Translate = trFake()
		o.Pref = func(k, def string) string {
			if v, ok := prefs[k]; ok {
				return v
			}
			return def
		}
		o.PrefSet = func(k, v string) error {
			prefs[k] = v
			return nil
		}
	})
	fr.fontSize = 20
	if got := fr.trCardFontSize(); got != 20 {
		t.Fatalf("flow default scale fontSize = %.1f, want 20", got)
	}
	prefs[prefTrFontScale] = "large"
	if got := fr.trCardFontSize(); got <= 20 || got > 26 {
		t.Fatalf("flow large scale fontSize = %.1f, want > 20 and <= 26", got)
	}
	prefs[prefTrFontScale] = "small"
	if got := fr.trCardFontSize(); got >= 20 || got < 14 {
		t.Fatalf("flow small scale fontSize = %.1f, want in [14, 20)", got)
	}
	fr.fontSize = 12
	prefs[prefTrFontScale] = "small"
	if got := fr.trCardFontSize(); got != 14 {
		t.Fatalf("flow min clamped fontSize = %.1f, want 14", got)
	}
}

func TestAutoTranslateDiscoverableInReaderSettingsCardAndPopup(t *testing.T) {
	a := st2cApp(t)
	a.set.pane = paneReader
	stReader := newV1Tester(t, a.settingsView, 760, 1400)
	stReader.Frame()
	if !stReader.HasText("选中文字后自动翻译") {
		t.Fatalf("reader settings missing auto-translate switch: %v", stReader.Texts())
	}
	if err := stReader.Click("选中文字后自动翻译"); err != nil {
		t.Fatalf("click reader auto-translate switch: %v", err)
	}
	stReader.Frame()
	if !a.trAuto() {
		t.Fatal("reader settings auto-translate switch did not persist prefTrAuto=true")
	}

	a.set.pane = paneTranslate
	stTr := newV1Tester(t, a.settingsView, 760, 900)
	stTr.Frame()
	if !stTr.HasText("译文字号") || !stTr.HasText("跟随文献") {
		t.Fatalf("translate settings missing font scale controls: %v", stTr.Texts())
	}
	if err := stTr.Click("偏大"); err != nil {
		t.Fatalf("click 偏大 font scale: %v", err)
	}
	stTr.Frame()
	if got := a.st.Pref(prefTrFontScale, ""); got != "large" {
		t.Fatalf("prefTrFontScale = %q, want large", got)
	}

	prefs := map[string]string{prefTrAuto: "false"}
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.Translate = trFake()
	r.opts.Pref = func(k, def string) string {
		if v, ok := prefs[k]; ok {
			return v
		}
		return def
	}
	r.opts.PrefSet = func(k, v string) error {
		prefs[k] = v
		return nil
	}
	dragSelectFirstLine(t, tt, r)
	if err := tt.Click("翻译"); err != nil {
		t.Fatalf("translate button: %v", err)
	}
	trWaitText(t, tt, "译文："+strings.TrimSpace(r.sel.Text))
	if !tt.HasText("自动翻译") {
		t.Fatalf("translation card missing quick auto-translate toggle: %v", tt.Texts())
	}
	if err := tt.Click("选中文字后自动翻译"); err != nil {
		t.Fatalf("click card auto-translate toggle: %v", err)
	}
	tt.Frame()
	if prefs[prefTrAuto] != "true" {
		t.Fatalf("card auto-translate toggle did not set prefTrAuto=true, got %q", prefs[prefTrAuto])
	}
}

func TestBilingualFontSizeFollowsFlowFontSizeWhenUnset(t *testing.T) {
	a := testApp(t)
	tab := biTestTab(t, a)
	d := a.biDocFor(tab)
	d.flow = &flowReader{fontSize: 22}
	if got := d.effectiveFontSize(); got != 21 {
		t.Fatalf("unset bilingual fontSize at flow=22 = %.1f, want 21", got)
	}
	d.flow.fontSize = 14
	if got := d.effectiveFontSize(); got != 13 {
		t.Fatalf("unset bilingual fontSize at flow=14 = %.1f, want 13", got)
	}
	if err := a.st.SetPref(prefBiFontSize, "19"); err != nil {
		t.Fatal(err)
	}
	if got := d.effectiveFontSize(); got != 19 {
		t.Fatalf("explicit bilingual fontSize = %.1f, want 19", got)
	}
}

func TestPDFTranslationCardAndSelectionPopupFollowScroll(t *testing.T) {
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.Translate = trFake()
	settle(tt, 6)

	page, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(page.Chars) == 0 {
		t.Fatalf("no text on page 0: %v", err)
	}
	targetLine := page.Chars[len(page.Chars)/2].Line
	var rect pdfapi.Rect
	have := false
	for _, ch := range page.Chars {
		if ch.Line == targetLine {
			if !have {
				rect, have = ch.Rect, true
			} else {
				rect = rect.Union(ch.Rect)
			}
		}
	}
	pane := r.panes[0]
	box := pane.layout.Pages[0]
	dr := pane.layout.DisplayRect(box, rect)
	y := pane.canvasY + box.Y - pane.scroll + dr.Y0 + dr.H()/2
	x0 := pane.canvasX + box.X - pane.scrollX + dr.X0 + 2
	x1 := x0 + dr.W() - 4

	tt.Drag(ui.Point{X: x0, Y: y}, ui.Point{X: x1, Y: y})
	settle(tt, 4)
	if err := tt.Click("翻译"); err != nil {
		t.Fatalf("translate button: %v", err)
	}
	trWaitText(t, tt, "译文："+strings.TrimSpace(r.sel.Text))

	cardBefore, ok := tt.Find("翻译卡片")
	if !ok {
		t.Fatal("translation card not found before scroll")
	}
	popBefore, ok := tt.Find("选区工具")
	if !ok {
		t.Fatal("selection popup not found before scroll")
	}

	scrollPt := ui.Point{X: pane.canvasX + 20, Y: pane.canvasY + pane.viewH - 20}
	tt.Scroll(scrollPt, 0, 80)
	settle(tt, 3)

	cardAfter, ok := tt.Find("翻译卡片")
	if !ok {
		t.Fatal("translation card disappeared after small scroll")
	}
	popAfter, ok := tt.Find("选区工具")
	if !ok {
		t.Fatal("selection popup disappeared after small scroll")
	}
	if cardAfter.Y >= cardBefore.Y-20 {
		t.Fatalf("translation card did not follow scroll: beforeY=%.1f afterY=%.1f", cardBefore.Y, cardAfter.Y)
	}
	if popAfter.Y >= popBefore.Y-20 {
		t.Fatalf("selection popup did not follow scroll: beforeY=%.1f afterY=%.1f", popBefore.Y, popAfter.Y)
	}
}

func TestAutoTranslateCancelsPendingTimerWhenDisabled(t *testing.T) {
	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	autoOn := true
	var calls []string
	r.opts.Translate = func(ctx context.Context, text string, next bool) (trResult, error) {
		calls = append(calls, text)
		return trResult{Text: "译文：" + text, Detected: "en", Service: "假服务"}, nil
	}
	r.opts.Pref = func(key, def string) string {
		if key == prefTrAuto {
			if autoOn {
				return "true"
			}
			return "false"
		}
		return def
	}

	dragSelectFirstLine(t, tt, r)
	tt.Advance(trAutoDelay / 3)
	tt.Frame()
	autoOn = false
	r.trAutoTick()
	tt.Advance(trAutoDelay + 150*time.Millisecond)
	settle(tt, 3)
	if len(calls) != 0 {
		t.Fatalf("auto translate fired after being disabled before delay: calls=%v", calls)
	}
}

func TestTranslationCardAndPopupOpenTranslateSettings(t *testing.T) {
	a := st2cApp(t)
	opened := 0
	a.openSettingsFn = func() { opened++ }

	r, tt := splitReader(t, 8, reader.NewMemoryAnnotations())
	r.opts.App = a
	r.opts.Translate = trFake()
	r.opts.Pref = a.st.Pref
	r.opts.PrefSet = a.st.SetPref
	r.changed()
	settle(tt, 4)

	dragSelectFirstLine(t, tt, r)
	if err := tt.Click("翻译"); err != nil {
		t.Fatalf("click translate: %v", err)
	}
	trWaitText(t, tt, "译文："+strings.TrimSpace(r.sel.Text))
	if err := tt.Click("翻译设置"); err != nil {
		t.Fatalf("click translation card settings button: %v", err)
	}
	tt.Frame()
	if opened != 1 {
		t.Fatalf("card settings click opened count = %d, want 1", opened)
	}
	if a.set.pane != panePlugins || a.set.plug != builtinPluginKey("translate") {
		t.Fatalf("settings route = (pane=%v, plug=%q), want translate plugin page", a.set.pane, a.set.plug)
	}
	stView := newV1Tester(t, a.settingsView, 760, 900)
	stView.Frame()
	if !stView.HasText("译文字号") || !stView.HasText("选中文字后自动翻译") {
		t.Fatalf("settings view did not land on translate page: %v", stView.Texts())
	}

	a.set.pane = paneGeneral
	a.set.plug = ""
	if err := tt.Click("更多操作"); err != nil {
		t.Fatalf("click popup more menu: %v", err)
	}
	tt.Frame()
	if err := tt.Click("翻译设置…"); err != nil {
		t.Fatalf("click popup translate settings item: %v; texts=%v", err, tt.Texts())
	}
	tt.Frame()
	if opened != 2 {
		t.Fatalf("popup settings click opened count = %d, want 2", opened)
	}
	if a.set.pane != panePlugins || a.set.plug != builtinPluginKey("translate") {
		t.Fatalf("popup settings route = (pane=%v, plug=%q), want translate plugin page", a.set.pane, a.set.plug)
	}

	a.set.pane = paneGeneral
	a.set.plug = ""
	data := buildFlowEPUB(t, []flowTestChapter{{
		title: "Chapter 1",
		body:  "<p>Attention mechanisms connect encoder and decoder directly.</p>",
	}})
	fr := flowReaderOpts(t, data, "application/epub+zip", nil, func(o *flowOptions) {
		o.App = a
		o.Translate = trFake()
		o.Pref = a.st.Pref
		o.PrefSet = a.st.SetPref
	})
	ftt := newV1Tester(t, fr.view, 900, 680)
	flowSettle(ftt, 10)
	selectAllOfRow(ftt, fr, 2)
	flowSettle(ftt, 3)
	if err := ftt.Click("翻译"); err != nil {
		t.Fatalf("click flow translate: %v", err)
	}
	trWaitText(t, ftt, "译文：Attention mechanisms connect encoder and decoder directly.")
	if err := ftt.Click("翻译设置"); err != nil {
		t.Fatalf("click flow translation card settings button: %v", err)
	}
	ftt.Frame()
	if opened != 3 {
		t.Fatalf("flow card settings click opened count = %d, want 3", opened)
	}
	if a.set.pane != panePlugins || a.set.plug != builtinPluginKey("translate") {
		t.Fatalf("flow settings route = (pane=%v, plug=%q), want translate plugin page", a.set.pane, a.set.plug)
	}
}
