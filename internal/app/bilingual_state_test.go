package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
)

func buildMultiPageBiPDF(t *testing.T, pages [][]string) []byte {
	t.Helper()
	var kids []string
	// Obj 1: Catalog, Obj 2: Pages, Obj 3: Font, then 2 objs per page (Page, Content)
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+i*2))
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}
	for i, lines := range pages {
		var content bytes.Buffer
		content.WriteString("BT\n/F1 13 Tf\n")
		y := 720
		for _, ln := range lines {
			fmt.Fprintf(&content, "1 0 0 1 72 %d Tm\n", y)
			var enc bytes.Buffer
			for _, r := range ln {
				b := byte(r)
				if b == '(' || b == ')' || b == '\\' {
					enc.WriteByte('\\')
				}
				enc.WriteByte(b)
			}
			content.WriteByte('(')
			content.Write(enc.Bytes())
			content.WriteString(") Tj\n")
			y -= 22
		}
		content.WriteString("ET\n")
		pageObjNum := 4 + i*2
		contentObjNum := pageObjNum + 1
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentObjNum),
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", content.Len(), content.String()),
		)
	}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs)+1)
	for i, o := range objs {
		offsets[i+1] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return buf.Bytes()
}

func biOpenMultiTab(t *testing.T, key string, pages [][]string) *readerTab {
	t.Helper()
	data := buildMultiPageBiPDF(t, pages)
	doc, err := pdfengine.Engine{}.Open(context.Background(), bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = doc.Close() })
	tab := &readerTab{key: key, title: key + ".pdf"}
	tab.r = &nativeReader{doc: doc, readerPane: newReaderPane()}
	return tab
}

func TestBilingualStateRoundTrip(t *testing.T) {
	a := prefsTestApp(t)
	if _, ok := a.biLoadSaved("MISSING"); ok {
		t.Fatal("expected missing key to return false")
	}
	_ = a.st.SetPref(biStatePrefix+"BADJSON", "{not-json")
	if _, ok := a.biLoadSaved("BADJSON"); ok {
		t.Fatal("expected invalid json to return false")
	}
	_ = a.st.SetPref(biStatePrefix+"BADMODE", `{"mode":"invalid","block":2,"off":5}`)
	if _, ok := a.biLoadSaved("BADMODE"); ok {
		t.Fatal("expected invalid mode to return false")
	}

	tab := biOpenMultiTab(t, "BISTATE01", [][]string{
		{"Page Zero Title", "", "First paragraph on page zero.", "", "Second paragraph on page zero."},
		{"Page One Title", "", "First paragraph on page one.", "", "Second paragraph on page one."},
	})
	defer a.biDocFor(tab).close()

	d := a.biDocFor(tab)
	d.setMode(biModeRead)
	got, ok := a.biLoadSaved(tab.key)
	if !ok || got.Mode != "read" {
		t.Fatalf("after setMode(read): got=%+v ok=%v", got, ok)
	}
	raw := a.st.Pref(biStatePrefix+tab.key, "")
	var parsed biSaved
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || parsed.Mode != "read" {
		t.Fatalf("pref %q unmarshal failed: %v %+v", raw, err, parsed)
	}

	d.setMode(biModeDual)
	got, ok = a.biLoadSaved(tab.key)
	if !ok || got.Mode != "dual" {
		t.Fatalf("after setMode(dual): got=%+v ok=%v", got, ok)
	}

	d.setMode(biModePDF)
	got, ok = a.biLoadSaved(tab.key)
	if !ok || got.Mode != "pdf" {
		t.Fatalf("after setMode(pdf): got=%+v ok=%v", got, ok)
	}
}

func TestBilingualStateScrollCloseAndRestore(t *testing.T) {
	a := prefsTestApp(t)
	var pages [][]string
	for p := 0; p < 5; p++ {
		var lines []string
		lines = append(lines, fmt.Sprintf("Heading Page %d", p), "")
		for b := 0; b < 5; b++ {
			lines = append(lines,
				fmt.Sprintf("Paragraph %d-%d alpha beta gamma delta epsilon zeta eta theta iota kappa.", p, b),
				fmt.Sprintf("Continuation %d-%d lambda mu nu xi omicron pi rho sigma tau upsilon.", p, b),
				"",
			)
		}
		pages = append(pages, lines)
	}

	tab1 := biOpenMultiTab(t, "BIRESTORE1", pages)
	d1 := a.biDocFor(tab1)
	tt1 := newV1Tester(t, biModeView(a, tab1), 900, 420)
	tt1.Frame()

	d1.setMode(biModeRead)
	biWait(t, a, tt1, "flow ready", func() bool { return d1.flow != nil && d1.flow.layoutReady() })
	flowSettle(tt1, 4)

	blocks := d1.flow.blocks()
	if len(blocks) < 10 {
		t.Fatalf("expected >= 10 blocks, got %d", len(blocks))
	}
	wantBlock := len(blocks) / 2
	wantOff := 12
	d1.flow.scrollState().ScrollTo(0, d1.flow.blockTop(wantBlock)+float32(wantOff))
	flowSettle(tt1, 3)

	gotBlock, gotOff, ok := d1.flow.topBlockOffset()
	if !ok || gotBlock == 0 {
		t.Fatalf("topBlockOffset failed: block=%d off=%d ok=%v", gotBlock, gotOff, ok)
	}
	wantPage := d1.blockPage[gotBlock]

	// Close reader: must persist reading state AND sync underlying PDF reader page.
	d1.close()

	saved, ok := a.biLoadSaved("BIRESTORE1")
	if !ok {
		t.Fatal("expected saved state after close")
	}
	if saved.Mode != "read" || saved.Block != gotBlock || saved.Off != gotOff {
		t.Fatalf("saved = %+v, want mode=read block=%d off=%d", saved, gotBlock, gotOff)
	}

	// Verify the PDF reader is told to open on the reflow top block's page.
	if tab1.r.openPage != wantPage {
		t.Fatalf("PDF open page = %d, want %d", tab1.r.openPage, wantPage)
	}

	// Reopen in a fresh tab and invoke biRestore.
	tab2 := biOpenMultiTab(t, "BIRESTORE1", pages)
	defer a.biDocFor(tab2).close()
	a.biRestore(tab2)
	if tab2.bi == nil || tab2.bi.mode != biModeRead {
		t.Fatalf("biRestore did not restore read mode: bi=%v", tab2.bi)
	}

	tt2 := newV1Tester(t, tab2.bi.view, 900, 420)
	biWait(t, a, tt2, "restored flow", func() bool {
		return tab2.bi.flow != nil && tab2.bi.flow.layoutReady() && tab2.bi.flow.jump == nil
	})
	flowSettle(tt2, 3)

	restoredBlock, restoredOff, ok := tab2.bi.flow.topBlockOffset()
	if !ok || restoredBlock != gotBlock {
		t.Fatalf("restored topBlockOffset = (%d, %d, %v), want block=%d off=%d (scrollY=%v maxY=%v topsGot=%v topsRest=%v len=%d)",
			restoredBlock, restoredOff, ok, gotBlock, gotOff,
			tab2.bi.flow.scrollState().Y(), tab2.bi.flow.scrollState().MaxY(),
			tab2.bi.flow.layout.tops[gotBlock], tab2.bi.flow.layout.tops[restoredBlock], len(tab2.bi.flow.blocks()))
	}

	// When saved mode is dual and bilingual is disabled, biRestore degrades to read.
	_ = a.st.SetPref(prefBiOn, "0")
	_ = a.st.SetPref(biStatePrefix+"BIRESTORE2", `{"mode":"dual","block":4,"off":6}`)
	tab3 := biOpenMultiTab(t, "BIRESTORE2", pages)
	defer a.biDocFor(tab3).close()
	a.biRestore(tab3)
	if tab3.bi == nil || tab3.bi.mode != biModeRead {
		t.Fatalf("expected dual to degrade to read when biEnabled=false, got %v", tab3.bi)
	}
}

func TestBilingualLoadTabTriggersRestore(t *testing.T) {
	a, ids := tabsApp(t, 1)
	tab := &readerTab{att: ids[0], key: "ATT00001", title: "Libro 1"}
	if err := a.st.SetPref(biStatePrefix+tab.key, `{"mode":"read","block":3,"off":8}`); err != nil {
		t.Fatal(err)
	}
	if err := a.loadTab(tab); err != nil {
		t.Fatal(err)
	}
	defer tab.closeReader()
	if tab.bi == nil || tab.bi.mode != biModeRead {
		t.Fatalf("loadTab did not trigger biRestore: bi=%v", tab.bi)
	}
	got, ok := a.biLoadSaved(tab.key)
	if !ok || got.Block != 3 || got.Off != 8 {
		t.Fatalf("pending restore clobbered: %+v ok=%v", got, ok)
	}
}

func TestBilingualPendingRestoreAndViewportThrottle(t *testing.T) {
	a := prefsTestApp(t)
	tab := biOpenMultiTab(t, "ATT00001", [][]string{{"Libro", "", "Uno dos tres."}})
	if err := a.st.SetPref(biStatePrefix+tab.key, `{"mode":"read","block":3,"off":8}`); err != nil {
		t.Fatal(err)
	}
	a.biRestore(tab)
	defer a.biDocFor(tab).close()
	if tab.bi == nil || tab.bi.mode != biModeRead {
		t.Fatalf("biRestore did not restore read mode: bi=%v", tab.bi)
	}
	// saveState during setMode must not clobber the pending restore Block/Off before flow exists.
	got, ok := a.biLoadSaved(tab.key)
	if !ok || got.Block != 3 || got.Off != 8 {
		t.Fatalf("pending restore clobbered: %+v ok=%v", got, ok)
	}

	// Check onViewport 2-second throttle on a fresh tab with completed reflow.
	tabVP := biOpenMultiTab(t, "BIVP01", [][]string{
		{"One", "", "Two alpha beta.", "", "Three gamma delta.", "", "Four epsilon zeta.", "", "Five eta theta."},
		{"Six", "", "Seven iota kappa.", "", "Eight lambda mu.", "", "Nine nu xi.", "", "Ten omicron pi."},
	})
	defer a.biDocFor(tabVP).close()
	d := a.biDocFor(tabVP)
	d.setMode(biModeRead)

	tt := newV1Tester(t, d.view, 900, 180)
	biWait(t, a, tt, "flow ready", func() bool { return d.flow != nil && d.flow.layoutReady() })
	flowSettle(tt, 2)

	// Scroll to block 1 right after savedAt=now -> should NOT write yet within 2s.
	d.savedAt = time.Now()
	d.flow.scrollState().ScrollTo(0, d.flow.blockTop(1)+4)
	tt.Frame()
	if s, _ := a.biLoadSaved(tabVP.key); s.Block == 1 && s.Off == 4 {
		t.Fatalf("onViewport saved before 2s throttle elapsed: %+v", s)
	}

	// Simulate >= 2s elapsed -> next scroll should save.
	d.savedAt = time.Now().Add(-3 * time.Second)
	d.flow.scrollState().ScrollTo(0, d.flow.blockTop(1)+6)
	flowSettle(tt, 2)
	if s, ok := a.biLoadSaved(tabVP.key); !ok || s.Block != 1 {
		t.Fatalf("onViewport did not save after 2s: %+v ok=%v (scrollY=%v maxY=%v blockTop1=%v blocks=%d)",
			s, ok, d.flow.scrollState().Y(), d.flow.scrollState().MaxY(), d.flow.blockTop(1), len(d.flow.blocks()))
	}
}

func TestBilingualFullUpgradePreservesPageAndBlock(t *testing.T) {
	a := prefsTestApp(t)
	tab := biOpenMultiTab(t, "BIUPG01", [][]string{
		{"Page 0", "", "Alpha zero.", "", "Beta zero."},
		{"Page 1", "", "Alpha one.", "", "Beta one.", "", "Gamma one."},
	})
	defer a.biDocFor(tab).close()

	makePage := func(p int, paras ...string) pdfreflow.Page {
		var lines []pdfreflow.Line
		y := float32(760)
		for _, txt := range paras {
			lines = append(lines, pdfreflow.Line{
				Text: txt,
				Size: 12,
				Rect: pdfapi.Rect{X0: 72, Y0: y - 14, X1: 500, Y1: y},
			})
			y -= 36
		}
		return pdfreflow.Page{W: 612, H: 792, Label: fmt.Sprintf("%d", p+1), Lines: lines}
	}

	// Stage 1: window pages [1, 2] (page 1 has 4 blocks, page 2 has 4 blocks).
	winPages := []pdfreflow.Page{
		makePage(1, "Page 1 Block 0.", "Page 1 Block 1.", "Page 1 Block 2.", "Page 1 Block 3."),
		makePage(2, "Page 2 Block 0.", "Page 2 Block 1.", "Page 2 Block 2.", "Page 2 Block 3."),
	}
	winRes := pdfreflow.BuildRange(winPages, 1, 4)
	winDoc := winRes.FlowDoc()

	// Stage 2: full pages [0, 3] (prepends page 0 with 3 blocks, shifting block indices!).
	fullPages := []pdfreflow.Page{
		makePage(0, "Page 0 Block 0.", "Page 0 Block 1.", "Page 0 Block 2."),
		makePage(1, "Page 1 Block 0.", "Page 1 Block 1.", "Page 1 Block 2.", "Page 1 Block 3."),
		makePage(2, "Page 2 Block 0.", "Page 2 Block 1.", "Page 2 Block 2.", "Page 2 Block 3."),
		makePage(3, "Page 3 Block 0.", "Page 3 Block 1.", "Page 3 Block 2."),
	}
	fullRes := pdfreflow.Build(fullPages)
	fullDoc := fullRes.FlowDoc()

	d := a.biDocFor(tab)
	d.mu.Lock()
	d.started = true
	d.ready = true
	d.mode = biModeRead
	d.res = winRes
	d.flowDoc = winDoc
	d.labels = []string{"1", "2", "3", "4"}
	d.mu.Unlock()

	tt := newV1Tester(t, d.view, 900, 180)
	biWait(t, a, tt, "stage1 flow", func() bool { return d.flow != nil && d.flow.layoutReady() })
	flowSettle(tt, 3)

	// Scroll to the 3rd block on page 1 (ordinal 2 on page 1) with an offset.
	targetIdx := -1
	ord := 0
	for i, p := range d.blockPage {
		if p == 1 {
			if ord == 2 {
				targetIdx = i
				break
			}
			ord++
		}
	}
	if targetIdx <= 0 {
		t.Fatalf("failed to find 3rd block on page 1: blockPage=%v", d.blockPage)
	}
	d.flow.scrollState().ScrollTo(0, d.flow.blockTop(targetIdx)+8)
	flowSettle(tt, 2)

	beforeIdx, beforeOff, ok := d.flow.topBlockOffset()
	if !ok || beforeIdx != targetIdx {
		t.Fatalf("before topBlockOffset = (%d, %d, %v), want %d", beforeIdx, beforeOff, ok, targetIdx)
	}

	// Trigger full upgrade.
	d.mu.Lock()
	d.fullReady = true
	d.fullRes = fullRes
	d.fullDoc = fullDoc
	d.fullLabels = []string{"1", "2", "3", "4"}
	d.mu.Unlock()
	d.sync()

	tt.Frame()
	flowSettle(tt, 3)

	afterIdx, afterOff, ok := d.flow.topBlockOffset()
	if !ok {
		t.Fatal("after topBlockOffset not ok")
	}
	if d.blockPage[afterIdx] != 1 {
		t.Fatalf("after upgrade page = %d, want 1 (block=%d, blockPage=%v)", d.blockPage[afterIdx], afterIdx, d.blockPage)
	}
	// Verify it stayed on the 3rd block (ordinal 2) of page 1, NOT jumped back to ordinal 0!
	afterOrd := 0
	for j := 0; j < afterIdx; j++ {
		if d.blockPage[j] == 1 {
			afterOrd++
		}
	}
	if afterOrd != 2 {
		t.Fatalf("after upgrade jumped to ordinal %d on page 1, want 2 (block %d, off %d)", afterOrd, afterIdx, afterOff)
	}

	// Edge case: if upgraded page P has fewer blocks than ordinal, clamp to last block of page P.
	shorterFullPages := []pdfreflow.Page{
		makePage(0, "Intro alpha.", "Intro beta."),
		{W: 612, H: 792, Label: "2", Lines: []pdfreflow.Line{
			{Text: "Unique single block on page one first line", Size: 12, Rect: pdfapi.Rect{X0: 72, Y0: 746, X1: 500, Y1: 760}},
			{Text: "continues on the second line without gap.", Size: 12, Rect: pdfapi.Rect{X0: 72, Y0: 730, X1: 500, Y1: 744}},
		}},
		makePage(2, "Page 2 Block 0.", "Page 2 Block 1.", "Page 2 Block 2.", "Page 2 Block 3.", "Page 2 Block 4."),
	}
	shorterRes := pdfreflow.Build(shorterFullPages)
	d.mu.Lock()
	d.fullReady = true
	d.fullRes = shorterRes
	d.fullDoc = shorterRes.FlowDoc()
	d.fullLabels = []string{"1", "2", "3"}
	d.mu.Unlock()
	d.sync()

	tt.Frame()
	flowSettle(tt, 2)
	clampedIdx, clampedOff, ok := d.flow.topBlockOffset()
	if !ok || d.blockPage[clampedIdx] != 1 {
		t.Fatalf("clamped upgrade page = %d (block=%d off=%d ok=%v), want 1 (afterOff=%d blockPage=%v heights=%v scrollY=%v)",
			d.blockPage[clampedIdx], clampedIdx, clampedOff, ok, afterOff, d.blockPage, d.flow.layout.heights, d.flow.scrollState().Y())
	}

	// Edge case: if upgraded page P has no blocks (empty page 1), pick first block with page >= P.
	emptyP1Pages := []pdfreflow.Page{
		makePage(0, "Page 0 Block 0.", "Page 0 Block 1."),
		{W: 612, H: 792, Label: "2"},
		makePage(2, "Page 2 Block 0.", "Page 2 Block 1.", "Page 2 Block 2.", "Page 2 Block 3.", "Page 2 Block 4."),
	}
	emptyP1Res := pdfreflow.Build(emptyP1Pages)
	d.mu.Lock()
	d.fullReady = true
	d.fullRes = emptyP1Res
	d.fullDoc = emptyP1Res.FlowDoc()
	d.fullLabels = []string{"1", "2", "3"}
	d.mu.Unlock()
	d.sync()

	tt.Frame()
	flowSettle(tt, 2)
	fallbackIdx, _, ok := d.flow.topBlockOffset()
	if !ok || d.blockPage[fallbackIdx] < 1 {
		t.Fatalf("fallback upgrade page = %d (ok=%v), want >= 1", d.blockPage[fallbackIdx], ok)
	}
}

func TestBilingualFlowPDFFontSizeKeepsPosition(t *testing.T) {
	a := prefsTestApp(t)
	tab := biOpenMultiTab(t, "BIFONT01", [][]string{
		{"Heading", "", "Short intro."},
	})
	defer a.biDocFor(tab).close()

	var paraLines []pdfreflow.Line
	y := float32(720)
	for line := 0; line < 15; line++ {
		var sb strings.Builder
		for w := 0; w < 10; w++ {
			fmt.Fprintf(&sb, "word%02d_%02d ", line, w)
		}
		paraLines = append(paraLines, pdfreflow.Line{
			Text: strings.TrimSpace(sb.String()),
			Size: 12,
			Rect: pdfapi.Rect{X0: 72, Y0: y - 12, X1: 520, Y1: y},
		})
		y -= 15
	}
	res := pdfreflow.Build([]pdfreflow.Page{
		{
			W: 612, H: 792, Label: "1",
			Lines: append([]pdfreflow.Line{
				{Text: "Section Title", Size: 16, Rect: pdfapi.Rect{X0: 72, Y0: 745, X1: 400, Y1: 765}},
			}, paraLines...),
		},
		{
			W: 612, H: 792, Label: "2",
			Lines: []pdfreflow.Line{
				{Text: "Following paragraph on page two for scroll headroom.", Size: 12, Rect: pdfapi.Rect{X0: 72, Y0: 700, X1: 500, Y1: 720}},
				{Text: "Another trailing paragraph on page two.", Size: 12, Rect: pdfapi.Rect{X0: 72, Y0: 650, X1: 500, Y1: 670}},
				{Text: "Third trailing paragraph on page two.", Size: 12, Rect: pdfapi.Rect{X0: 72, Y0: 600, X1: 500, Y1: 620}},
			},
		},
	})

	d := a.biDocFor(tab)
	d.mu.Lock()
	d.started = true
	d.ready = true
	d.mode = biModeRead
	d.res = res
	d.flowDoc = res.FlowDoc()
	d.labels = []string{"1", "2"}
	d.mu.Unlock()

	tt := newV1Tester(t, d.view, 760, 240)
	biWait(t, a, tt, "flowPDF ready", func() bool { return d.flow != nil && d.flow.layoutReady() })
	flowSettle(tt, 3)

	longBlock := -1
	totalRunes := 0
	for i := range d.flow.blocks() {
		if n := d.flow.blockRunes(i); n > totalRunes {
			longBlock, totalRunes = i, n
		}
	}
	if longBlock < 0 || totalRunes < 500 {
		t.Fatalf("expected long block >= 500 runes, got block=%d runes=%d", longBlock, totalRunes)
	}
	d.flow.scrollState().ScrollTo(0, d.flow.blockTop(longBlock)+d.flow.blockHeight(longBlock)/2)
	flowSettle(tt, 3)

	beforeBlock, beforeOff, ok := d.flow.topBlockOffset()
	if !ok || beforeBlock != longBlock || beforeOff <= 0 {
		t.Fatalf("before topBlockOffset = (%d, %d, %v), want block=%d off>0", beforeBlock, beforeOff, ok, longBlock)
	}

	// Change font size via setFontSize -> changeAppearance() -> currentPos() -> jumpTarget().
	d.flow.setFontSize(d.flow.fontSize - 3)
	flowSettle(tt, 6)

	afterBlock, afterOff, ok := d.flow.topBlockOffset()
	if !ok || afterBlock != longBlock {
		t.Fatalf("after setFontSize topBlockOffset = (%d, %d, %v), want block=%d (beforeOff=%d)", afterBlock, afterOff, ok, longBlock, beforeOff)
	}
	tol := totalRunes / 8
	if diff := afterOff - beforeOff; diff > tol || diff < -tol {
		t.Fatalf("after setFontSize rune offset = %d, want %d ±%d (totalRunes=%d)", afterOff, beforeOff, tol, totalRunes)
	}
}

func TestAIKeepLoadedPreventsUnloadIdle(t *testing.T) {
	a, ids := tabsApp(t, 4)
	if err := a.st.SetPref("reader.loadedTabs", "2"); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		a.openTab(id)
	}
	ts := a.tabs()
	if len(ts.list) != 4 {
		t.Fatalf("tabs = %d, want 4", len(ts.list))
	}

	tab0, tab1, tab2, tab3 := ts.list[0], ts.list[1], ts.list[2], ts.list[3]
	a.selectTab(tab0)
	tab0.r.aiState().run = &aiRun{done: false, cancel: func() {}}
	if !tab0.r.aiKeepLoaded() {
		t.Fatal("expected streaming AI tab to report aiKeepLoaded=true")
	}

	a.selectTab(tab1)
	tab1.r.aiState().input = "  未发送的提问草稿  "
	if !tab1.r.aiKeepLoaded() {
		t.Fatal("expected draft AI tab to report aiKeepLoaded=true")
	}

	a.selectTab(tab2)
	a.selectTab(tab3)

	if !tab0.loaded() {
		t.Fatal("streaming AI tab was unloaded by unloadIdle")
	}
	if !tab1.loaded() {
		t.Fatal("draft AI tab was unloaded by unloadIdle")
	}
	if !tab2.loaded() {
		t.Fatal("recent idle tab2 lost its keep slot to aiKeepLoaded tabs")
	}

	tab0.r.ai.run.done = true
	if tab0.r.aiKeepLoaded() {
		t.Fatal("finished AI with empty input should report aiKeepLoaded=false")
	}
	a.selectTab(tab2)
	a.selectTab(tab3)
	if tab0.loaded() {
		t.Fatal("finished AI tab should be unloaded when keep slots are full")
	}
}
