package app

import (
	"context"
	"image"
	"strconv"
	"strings"
	"testing"

	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
	"gotero/internal/reader"
)

type mockTOCDoc struct {
	pages   [][]pdfapi.Quad
	outline []pdfapi.OutlineItem
}

func (m *mockTOCDoc) PageCount() int { return len(m.pages) }

func (m *mockTOCDoc) Size(page int) (pdfapi.Size, error) {
	if page < 0 || page >= len(m.pages) {
		return pdfapi.Size{}, pdfapi.ErrPageRange
	}
	return pdfapi.Size{W: 600, H: 800}, nil
}

func (m *mockTOCDoc) Label(page int) (string, error) {
	return strconv.Itoa(page + 1), nil
}

func (m *mockTOCDoc) Outline(ctx context.Context) ([]pdfapi.OutlineItem, error) {
	return append([]pdfapi.OutlineItem(nil), m.outline...), nil
}

func (m *mockTOCDoc) Render(ctx context.Context, req pdfapi.RenderRequest, dst *image.RGBA) error {
	return nil
}

func (m *mockTOCDoc) Text(ctx context.Context, page int) ([]pdfapi.Quad, error) {
	if page < 0 || page >= len(m.pages) {
		return nil, pdfapi.ErrPageRange
	}
	return append([]pdfapi.Quad(nil), m.pages[page]...), nil
}

func (m *mockTOCDoc) FileAnnotations(ctx context.Context) ([]pdfapi.FileAnnotation, error) {
	return nil, nil
}

func (m *mockTOCDoc) Close() error { return nil }

func mockQuad(x0, x1, y, size float32, text string, ocr bool) pdfapi.Quad {
	return pdfapi.Quad{
		Text:  text,
		Size:  size,
		OCR:   ocr,
		Rects: []pdfapi.Rect{{X0: x0, Y0: y, X1: x1, Y1: y + size}},
	}
}

func mockProseQuads(page int, heading string, ocr bool) []pdfapi.Quad {
	var out []pdfapi.Quad
	y := float32(90)
	if heading != "" {
		out = append(out, mockQuad(120, 360, y, 18, heading, ocr))
		y += 40
	}
	lines := []string{
		"Hold the deck squared in dealing grip while keeping the fingers",
		"relaxed along the outer right edge of the packet for natural cover.",
		"The spectator names a card and watches page " + strconv.Itoa(page+1) + " unfold cleanly.",
	}
	for i, s := range lines {
		x1 := float32(534)
		if i > 0 {
			x1 = 440
		}
		out = append(out, mockQuad(60, x1, y, 10.5, s, ocr))
		y += 16
	}
	return out
}

func setupMockBiDoc(t *testing.T, doc pdfapi.Document, startPage, endPage int) (*App, *biDoc) {
	t.Helper()
	a := prefsTestApp(t)
	st := reader.NewMemoryAnnotations()
	tab := &readerTab{key: "TOCTEST", title: "Manual.pdf"}
	tab.r = newNativeReader(doc, nativeOptions{
		Key:         tab.key,
		Title:       tab.title,
		Store:       st,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(tab.r.close)
	d := a.biDocFor(tab)
	t.Cleanup(d.close)

	pages, err := pdfreflow.ExtractRange(context.Background(), doc, startPage, endPage)
	if err != nil {
		t.Fatal(err)
	}
	res := pdfreflow.BuildRange(pages, startPage, doc.PageCount())
	fdoc := res.FlowDoc()
	labels := make([]string, doc.PageCount())
	for i, p := range pages {
		labels[startPage+i] = p.Label
	}
	d.mu.Lock()
	d.res = res
	d.flowDoc = fdoc
	d.labels = labels
	d.ready = true
	d.mu.Unlock()
	return a, d
}

func TestBilingualTOCTier1PrefersPDFOutline(t *testing.T) {
	pages := make([][]pdfapi.Quad, 6)
	for i := range pages {
		head := ""
		if i == 2 {
			head = "Ignored Body Heading"
		}
		pages[i] = mockProseQuads(i, head, false)
	}
	doc := &mockTOCDoc{
		pages: pages,
		outline: []pdfapi.OutlineItem{
			{Title: "Part One", Page: 0, Depth: 0},
			{Title: "Chapter One", Page: 1, Depth: 1},
			{Title: "Subtopic A", Page: 4, Depth: 2},
		},
	}
	_, d := setupMockBiDoc(t, doc, 0, len(pages))
	if !d.ensureFlow() {
		t.Fatal("ensureFlow returned false")
	}
	got := d.flow.toc
	if len(got) != 3 {
		t.Fatalf("toc = %+v, want 3 outline entries", got)
	}
	wantTitles := []string{"Part One", "Chapter One", "Subtopic A"}
	wantLevels := []int{0, 1, 2}
	wantPages := []int{0, 1, 4}
	for i := range wantTitles {
		if got[i].Title != wantTitles[i] || got[i].Level != wantLevels[i] {
			t.Errorf("toc[%d] = %+v, want title=%q level=%d", i, got[i], wantTitles[i], wantLevels[i])
		}
		if got[i].Block < 0 || got[i].Block >= len(d.blockPage) || d.blockPage[got[i].Block] != wantPages[i] {
			t.Errorf("toc[%d].Block = %d (page %v), want page %d", i, got[i].Block, d.blockPage, wantPages[i])
		}
	}
	d.flow.tocJump(2)
	if d.flow.jump == nil || d.blockPage[d.flow.jump.Block] != 4 {
		t.Fatalf("tocJump(2) jump = %+v, want block on page 4", d.flow.jump)
	}
}

func buildPrintedTOCMockDoc() *mockTOCDoc {
	pages := make([][]pdfapi.Quad, 16)
	pages[0] = []pdfapi.Quad{
		mockQuad(150, 420, 120, 22, "Card Technique Manual", true),
		mockQuad(180, 390, 660, 15, "The Best Magic Site", true),
	}
	pages[1] = []pdfapi.Quad{
		mockQuad(240, 350, 70, 16, "CONTENTS", true),
		mockQuad(80, 160, 110, 12, "PREFACE", true),
		mockQuad(460, 478, 111, 12, "\u0456x", true),
		mockQuad(80, 250, 140, 12, "PART ONE: BASICS", true),
		mockQuad(462, 474, 141, 12, "1", true),
		mockQuad(80, 210, 170, 12, "Basic Handling", true),
		mockQuad(462, 474, 171, 12, "2", true),
		mockQuad(112, 230, 200, 12, "Palm Variation", true),
		mockQuad(462, 474, 201, 12, "3", true),
		mockQuad(80, 260, 230, 12, "TOQUE: ADVANCED", true),
		mockQuad(80, 190, 260, 12, "Oil Strike", true),
		mockQuad(300, 478, 280, 12, "example.com 6", true),
		mockQuad(80, 230, 310, 12, "Traveling Together", true),
		mockQuad(180, 390, 330, 12, "The Best Magic Site", true),
		mockQuad(458, 480, 350, 12, "10", true),
	}
	chapterAt := map[int]string{
		4:  "PART ONE: BASICS",
		5:  "BASIC HANDLING",
		6:  "PALM VARIATION",
		9:  "OIL STRIKE",
		13: "TRAVELING TOGETHER",
	}
	for i := 2; i < len(pages); i++ {
		qs := mockProseQuads(i, chapterAt[i], true)
		qs = append(qs, mockQuad(180, 390, 660, 15, "The Best Magic Site", true))
		pages[i] = qs
	}
	return &mockTOCDoc{pages: pages}
}

func TestBilingualTOCTier2DetectsPrintedTOC(t *testing.T) {
	doc := buildPrintedTOCMockDoc()
	_, d := setupMockBiDoc(t, doc, 0, doc.PageCount())
	if !d.ensureFlow() {
		t.Fatal("ensureFlow returned false")
	}
	type wantEntry struct {
		title string
		level int
		page  int
	}
	want := []wantEntry{
		{"PREFACE", 0, 8},
		{"PART ONE: BASICS", 0, 4},
		{"Basic Handling", 1, 5},
		{"Palm Variation", 2, 6},
		{"TOQUE: ADVANCED", 0, 9},
		{"Oil Strike", 1, 9},
		{"Traveling Together", 1, 13},
	}
	got := d.flow.toc
	if len(got) != len(want) {
		t.Fatalf("toc = %+v, want %d entries", got, len(want))
	}
	for i, w := range want {
		if got[i].Title != w.title || got[i].Level != w.level {
			t.Errorf("toc[%d] = %+v, want title=%q level=%d", i, got[i], w.title, w.level)
		}
		if got[i].Block < 0 || got[i].Block >= len(d.blockPage) || d.blockPage[got[i].Block] != w.page {
			t.Errorf("toc[%d] (%q) Block=%d -> page %d, want page %d", i, got[i].Title, got[i].Block, d.blockPage[got[i].Block], w.page)
		}
	}
	for _, e := range got {
		low := strings.ToLower(e.Title)
		if strings.Contains(low, "magic site") || strings.Contains(low, "example.com") {
			t.Fatalf("watermark leaked into printed TOC: %+v", got)
		}
	}
}

func TestBilingualTOCTier3FallsBackToDenoisedHeadings(t *testing.T) {
	pages := make([][]pdfapi.Quad, 6)
	for i := range pages {
		head := ""
		if i == 0 {
			head = "Opening Notes"
		}
		if i == 3 {
			head = "Core Method"
		}
		qs := mockProseQuads(i, head, true)
		if i == 1 {
			qs = append(qs,
				mockQuad(200, 340, 350, 17, "example.com", true),
				mockQuad(60, 180, 390, 17, "82 TITLE", true),
				mockQuad(200, 250, 430, 17, "\u0639\u0631\u0628", true),
			)
		}
		pages[i] = qs
	}
	doc := &mockTOCDoc{pages: pages}
	_, d := setupMockBiDoc(t, doc, 0, len(pages))
	if !d.ensureFlow() {
		t.Fatal("ensureFlow returned false")
	}
	got := d.flow.toc
	if len(got) != 2 || got[0].Title != "Opening Notes" || got[1].Title != "Core Method" {
		t.Fatalf("fallback toc = %+v, want Opening Notes and Core Method only", got)
	}
	if d.blockPage[got[0].Block] != 0 || d.blockPage[got[1].Block] != 3 {
		t.Fatalf("fallback pages = [%d, %d], want [0, 3]", d.blockPage[got[0].Block], d.blockPage[got[1].Block])
	}
}

func TestBilingualTOCProgressiveWindowAndFullUpgrade(t *testing.T) {
	pages := make([][]pdfapi.Quad, 30)
	for i := range pages {
		pages[i] = mockProseQuads(i, "", false)
	}
	doc := &mockTOCDoc{
		pages: pages,
		outline: []pdfapi.OutlineItem{
			{Title: "Early Chapter", Page: 2, Depth: 0},
			{Title: "Middle Chapter", Page: 12, Depth: 0},
			{Title: "Late Chapter", Page: 27, Depth: 0},
		},
	}
	_, d := setupMockBiDoc(t, doc, 0, 20)
	if !d.ensureFlow() {
		t.Fatal("ensureFlow returned false")
	}
	if len(d.flow.toc) != 3 {
		t.Fatalf("window toc = %+v, want 3 entries", d.flow.toc)
	}
	if d.flow.toc[0].Block < 0 || d.blockPage[d.flow.toc[0].Block] != 2 {
		t.Fatalf("Early Chapter block = %d, want page 2", d.flow.toc[0].Block)
	}
	if d.flow.toc[1].Block < 0 || d.blockPage[d.flow.toc[1].Block] != 12 {
		t.Fatalf("Middle Chapter block = %d, want page 12", d.flow.toc[1].Block)
	}
	if d.flow.toc[2].Block != -1 {
		t.Fatalf("Late Chapter in 20-page window block = %d, want -1", d.flow.toc[2].Block)
	}

	allPages, err := pdfreflow.Extract(context.Background(), doc)
	if err != nil {
		t.Fatal(err)
	}
	fullRes := pdfreflow.Build(allPages)
	fullDoc := fullRes.FlowDoc()
	fullLabels := make([]string, len(allPages))
	for i, p := range allPages {
		fullLabels[i] = p.Label
	}
	d.mu.Lock()
	d.fullRes = fullRes
	d.fullDoc = fullDoc
	d.fullLabels = fullLabels
	d.fullReady = true
	d.mu.Unlock()

	d.applyFullUpgrade()
	if len(d.flow.toc) != 3 {
		t.Fatalf("upgraded toc = %+v, want 3 entries", d.flow.toc)
	}
	if d.flow.toc[2].Block < 0 || d.flow.toc[2].Block >= len(d.blockPage) || d.blockPage[d.flow.toc[2].Block] != 27 {
		t.Fatalf("Late Chapter after full upgrade block = %d, want page 27", d.flow.toc[2].Block)
	}
	d.flow.tocJump(2)
	if d.flow.jump == nil || d.blockPage[d.flow.jump.Block] != 27 {
		t.Fatalf("tocJump(2) after full upgrade = %+v, want page 27", d.flow.jump)
	}
}

func TestBilingualTOCSidebarRenderAndClick(t *testing.T) {
	doc := buildPrintedTOCMockDoc()
	_, d := setupMockBiDoc(t, doc, 0, doc.PageCount())
	if !d.ensureFlow() {
		t.Fatal("ensureFlow returned false")
	}
	d.flow.sideOpen = true
	d.flow.sideTab = 0
	tt := newV1Tester(t, d.flow.view, 1100, 760)
	flowSettle(tt, 6)
	if !tt.HasText("PART ONE: BASICS") || !tt.HasText("Oil Strike") {
		t.Fatalf("sidebar missing printed TOC entries: %q", tt.Texts())
	}
	if err := tt.Click("目录 Oil Strike"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	top, _, ok := d.flow.topBlock()
	if !ok || top < 0 || top >= len(d.blockPage) || d.blockPage[top] != 9 {
		if d.flow.jump == nil || d.blockPage[d.flow.jump.Block] != 9 {
			t.Fatalf("clicking Oil Strike did not jump to page 9: top=%d ok=%v jump=%+v", top, ok, d.flow.jump)
		}
	}
}

func makeMergedColumnQuad(parts []struct {
	text string
	x0   float32
	x1   float32
}, y0, size float32) pdfapi.Quad {
	var text strings.Builder
	var rects []pdfapi.Rect
	for i, part := range parts {
		if i > 0 {
			text.WriteByte(' ')
			prev := rects[len(rects)-1]
			rects = append(rects, pdfapi.Rect{X0: prev.X1, Y0: y0, X1: part.x0, Y1: y0 + size})
		}
		rs := []rune(part.text)
		step := (part.x1 - part.x0) / float32(max(len(rs), 1))
		for j, r := range rs {
			text.WriteRune(r)
			rx0 := part.x0 + float32(j)*step
			rects = append(rects, pdfapi.Rect{X0: rx0, Y0: y0, X1: rx0 + step, Y1: y0 + size})
		}
	}
	return pdfapi.Quad{Text: text.String(), Rects: rects, Size: size, OCR: true}
}

func TestBilingualTOCSingleQuadWithColumnGapAndWatermark(t *testing.T) {
	type colPart = struct {
		text string
		x0   float32
		x1   float32
	}
	pages := make([][]pdfapi.Quad, 16)
	for i := 0; i < 4; i++ {
		pages[i] = []pdfapi.Quad{
			mockQuad(240, 420, 440, 14, "The Best Site", true),
			mockQuad(90, 460, 200, 14, "Front matter filler text for scan page.", true),
		}
	}
	pages[4] = []pdfapi.Quad{
		mockQuad(240, 340, 72, 16, "CONTENTS", true),
		makeMergedColumnQuad([]colPart{{text: "Prologue", x0: 100, x1: 200}, {text: "vii", x0: 462, x1: 480}}, 108, 14),
		makeMergedColumnQuad([]colPart{{text: "Dance in Slow Time", x0: 100, x1: 230}, {text: "\u0456x", x0: 466, x1: 480}}, 126, 14),
		mockQuad(100, 340, 152, 16, "PART ONE: BASICS", true),
		makeMergedColumnQuad([]colPart{{text: "First Routine", x0: 100, x1: 220}, {text: "1", x0: 466, x1: 480}}, 174, 14),
		makeMergedColumnQuad([]colPart{{text: "Second Routine", x0: 112, x1: 240}, {text: "3", x0: 466, x1: 480}}, 194, 14),
		makeMergedColumnQuad([]colPart{{text: "Traveling Together", x0: 100, x1: 215}, {text: "The Best Site", x0: 250, x1: 410}, {text: "5", x0: 466, x1: 480}}, 214, 14),
		makeMergedColumnQuad([]colPart{{text: "Final Mystery", x0: 100, x1: 215}, {text: "7", x0: 466, x1: 480}}, 234, 14),
	}
	pages[6] = mockProseQuads(6, "First Routine", true)
	pages[8] = mockProseQuads(8, "Second Routine", true)
	pages[10] = append(mockProseQuads(10, "Traveling Together", true), mockQuad(240, 420, 440, 14, "The Best Site", true))
	pages[12] = mockProseQuads(12, "Final Mystery", true)
	doc := &mockTOCDoc{pages: pages}
	_, d := setupMockBiDoc(t, doc, 0, doc.PageCount())
	if !d.ensureFlow() {
		t.Fatal("ensureFlow returned false")
	}
	toc := d.buildFlowTOC()
	wantTitles := []string{
		"Prologue",
		"Dance in Slow Time",
		"PART ONE: BASICS",
		"First Routine",
		"Second Routine",
		"Traveling Together",
		"Final Mystery",
	}
	if len(toc) != len(wantTitles) {
		t.Fatalf("toc = %+v, want %d entries %v", toc, len(wantTitles), wantTitles)
	}
	for i, want := range wantTitles {
		if toc[i].Title != want {
			t.Fatalf("toc[%d].Title = %q, want %q (all=%+v)", i, toc[i].Title, want, toc)
		}
	}
	if toc[5].Block < 0 || d.blockPage[toc[5].Block] != 10 {
		t.Fatalf("Traveling Together mapped to block %d (page %d), want page 10", toc[5].Block, d.blockPage[toc[5].Block])
	}
	if toc[4].Level <= toc[3].Level {
		t.Fatalf("indented sub-entry Second Routine level=%d should be deeper than First Routine level=%d", toc[4].Level, toc[3].Level)
	}
}
