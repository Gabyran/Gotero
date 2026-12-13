package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
	"gotero/internal/reader"
)

func TestBilingualModeHighlightSelectionPersistsAndSyncsToPDF(t *testing.T) {
	a, attID := biRootTestApp(t)
	tt := newV1Tester(t, a.rootView, 1240, 860)

	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur
	if tab == nil || tab.r == nil {
		t.Fatal("expected active PDF tab")
	}

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "bilingual mode ready", func() bool {
		return tab.bi != nil && tab.bi.flow != nil && tab.bi.flow.layoutReady() && tt.HasText("译文：The")
	})
	flowSettle(tt, 4)

	for _, want := range []string{"高亮", "下划线", "便签", "当前颜色"} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("bilingual toolbar missing annotation control %q", want)
		}
	}

	f := tab.bi.flow
	targetBlock := -1
	for i, blk := range f.blocks() {
		if strings.Contains(blockText(blk), "dominant sequence transduction") {
			targetBlock = i
			break
		}
	}
	if targetBlock < 0 {
		t.Fatalf("failed to find target paragraph block")
	}
	paraRect := f.frameParaRects[flowParaKey{Block: targetBlock}]
	if paraRect.W <= 0 || paraRect.H <= 0 {
		t.Fatalf("target paragraph rect empty: %+v", paraRect)
	}

	dragAcross(tt, paraRect, paraRect, 0.05, 0.45, 0.2, 0.2)
	flowSettle(tt, 4)

	if err := tt.Click("标记颜色 #ffd400"); err != nil {
		t.Fatalf("click highlight color in bilingual selection bar: %v", err)
	}
	flowSettle(tt, 4)

	if len(f.annots) != 1 {
		t.Fatalf("bilingual flow annots = %d, want 1", len(f.annots))
	}
	fa := f.annots[0]
	if fa.Type != "highlight" || fa.Color != "#ffd400" || strings.TrimSpace(fa.Text) == "" {
		t.Fatalf("unexpected flow annot: %+v", fa)
	}
	if !fa.ok || fa.block != targetBlock || len(f.marks[targetBlock]) == 0 {
		t.Fatalf("bilingual highlight not resolved or marked: ok=%v block=%d want=%d marks=%d", fa.ok, fa.block, targetBlock, len(f.marks[targetBlock]))
	}

	stored, err := a.st.Annotations(context.Background(), tab.key)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 {
		t.Fatalf("stored SQLite annotations under %q = %d, want 1", tab.key, len(stored))
	}
	sa := stored[0]
	if sa.Data.ParentItem != tab.key {
		t.Fatalf("stored ParentItem = %q, want %q", sa.Data.ParentItem, tab.key)
	}
	if sa.Data.AnnotationPageLabel != "1" {
		t.Fatalf("stored PageLabel = %q, want 1", sa.Data.AnnotationPageLabel)
	}
	if sa.Data.AnnotationSortIndex == "" {
		t.Fatal("stored SortIndex empty")
	}
	page, rects, err := nreader.ParsePosition(sa.Data.AnnotationPosition, tab.r.pageH(0))
	if err != nil {
		t.Fatalf("stored AnnotationPosition not valid PDF position: %v raw=%s", err, sa.Data.AnnotationPosition)
	}
	if page != 0 || len(rects) == 0 {
		t.Fatalf("parsed PDF position page=%d rects=%+v", page, rects)
	}

	if !f.setAnnotComment(fa.Key, "双语模式加的批注") {
		t.Fatal("setAnnotComment failed in bilingual mode")
	}
	flowSettle(tt, 2)

	if err := tt.Click("原版 PDF"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 6)

	if len(tab.r.annots) != 1 {
		t.Fatalf("native PDF reader annots after switching back = %d, want 1", len(tab.r.annots))
	}
	na := tab.r.annots[0]
	if na.Key != fa.Key || na.Comment != "双语模式加的批注" || len(na.Rects) == 0 {
		t.Fatalf("synced native annot = %+v", na)
	}
}

func TestBilingualModeUnderlineAndNoteTools(t *testing.T) {
	a, attID := biRootTestApp(t)
	tt := newV1Tester(t, a.rootView, 1240, 860)

	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "bilingual ready", func() bool {
		return tab.bi != nil && tab.bi.flow != nil && tab.bi.flow.layoutReady() && tt.HasText("译文：We")
	})
	flowSettle(tt, 4)

	f := tab.bi.flow
	targetBlock := -1
	for i, blk := range f.blocks() {
		if strings.Contains(blockText(blk), "simple network architecture") {
			targetBlock = i
			break
		}
	}
	if targetBlock < 0 {
		t.Fatal("missing second body paragraph")
	}
	paraRect := f.frameParaRects[flowParaKey{Block: targetBlock}]
	if paraRect.W <= 0 || paraRect.H <= 0 {
		t.Fatalf("empty paraRect: %+v", paraRect)
	}

	dragAcross(tt, paraRect, paraRect, 0.05, 0.45, 0.2, 0.2)
	flowSettle(tt, 4)
	if err := tt.Click("下划线"); err != nil {
		t.Fatalf("click underline tool: %v", err)
	}
	flowSettle(tt, 4)

	if len(f.annots) != 1 || f.annots[0].Type != "underline" || !f.annots[0].ok {
		t.Fatalf("underline annot = %+v", f.annots)
	}

	if err := tt.Click("便签"); err != nil {
		t.Fatalf("click note tool: %v", err)
	}
	flowSettle(tt, 2)
	tt.ClickAt(ui.Point{X: paraRect.X + paraRect.W*0.3, Y: paraRect.Y + paraRect.H*0.3})
	flowSettle(tt, 4)

	if len(f.annots) != 2 {
		t.Fatalf("after note click, annots = %d, want 2", len(f.annots))
	}
	var noteA *flowAnnot
	for i := range f.annots {
		if f.annots[i].Type == "note" {
			noteA = &f.annots[i]
		}
	}
	if noteA == nil || !noteA.ok {
		t.Fatalf("note annot missing or unresolved: %+v", f.annots)
	}
	if !f.setAnnotComment(noteA.Key, "便签内容") {
		t.Fatal("failed to save note comment")
	}

	stored, err := a.st.Annotations(context.Background(), tab.key)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 {
		t.Fatalf("stored annotations = %d, want 2", len(stored))
	}
	for _, sa := range stored {
		page, rects, err := nreader.ParsePosition(sa.Data.AnnotationPosition, tab.r.pageH(0))
		if err != nil || page != 0 || len(rects) == 0 {
			t.Fatalf("bad PDF position for %s: err=%v page=%d rects=%+v", sa.Data.AnnotationType, err, page, rects)
		}
	}
}

func TestBilingualModeShowsExistingPDFAnnotationsAndSyncsEdits(t *testing.T) {
	a, attID := biRootTestApp(t)
	tt := newV1Tester(t, a.rootView, 1240, 860)

	a.openTab(attID)
	wp3bSettle(tt, 6)
	tab := a.tabs().cur

	pg, err := tab.r.tl.Page(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	idx := strings.Index(pg.Text, "dominant sequence")
	if idx < 0 {
		t.Fatalf("phrase not found in PDF text layer: %q", pg.Text)
	}
	var rects []pdfapi.Rect
	for _, ch := range pg.Chars {
		if ch.Offset >= idx && ch.Offset < idx+len("dominant sequence") {
			if len(rects) == 0 {
				rects = append(rects, ch.Rect)
			} else {
				rects[0] = rects[0].Union(ch.Rect)
			}
		}
	}
	if len(rects) == 0 {
		t.Fatal("no char rects for phrase")
	}

	firstKey := reader.GenerateKey()
	firstAnnot := reader.Annotation{
		Key: firstKey,
		Data: reader.AnnotationData{
			Key:                 firstKey,
			ItemType:            "annotation",
			ParentItem:          tab.key,
			AnnotationType:      "highlight",
			AnnotationText:      "dominant sequence",
			AnnotationColor:     "#5fb236",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: nreader.SortIndex(0, idx, rects),
			AnnotationPosition:  string(nreader.PositionJSON(0, rects, tab.r.pageH(0))),
		},
	}
	if err := a.st.SaveAnnotation(context.Background(), firstAnnot); err != nil {
		t.Fatal(err)
	}
	tab.r.loadAnnotations()

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "bilingual ready with existing annot", func() bool {
		return tab.bi != nil && tab.bi.flow != nil && tab.bi.flow.layoutReady() && tt.HasText("译文：The")
	})
	flowSettle(tt, 4)

	f := tab.bi.flow
	if len(f.annots) != 1 || f.annots[0].Key != firstKey || !f.annots[0].ok {
		t.Fatalf("existing PDF annotation not resolved in bilingual mode: %+v", f.annots)
	}
	if len(f.marks[f.annots[0].block]) == 0 {
		t.Fatalf("existing PDF annotation has no flow mark on block %d", f.annots[0].block)
	}
	f.setSideTab(1)
	flowSettle(tt, 3)
	if !tt.HasText("dominant sequence") {
		t.Fatalf("sidebar annotation list missing existing PDF annotation: %q", tt.Texts())
	}

	if err := tt.Click("原版 PDF"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)

	secondKey := reader.GenerateKey()
	secondAnnot := firstAnnot
	secondAnnot.Key = secondKey
	secondAnnot.Data.Key = secondKey
	secondAnnot.Data.AnnotationColor = "#2ea8e5"
	secondAnnot.Data.AnnotationComment = "原版新加"
	if err := a.st.SaveAnnotation(context.Background(), secondAnnot); err != nil {
		t.Fatal(err)
	}
	tab.r.loadAnnotations()

	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if len(f.annots) != 2 {
		t.Fatalf("re-entering bilingual mode did not reload PDF annotations: got %d, want 2", len(f.annots))
	}
}

func TestBilingualModeRespectsReadOnlyPDF(t *testing.T) {
	a := prefsTestApp(t)
	biFakeTranslator(t)
	tab := biTestTab(t, a)
	tab.r.opts.ReadOnly = true
	d := a.biDocFor(tab)

	tt := newV1Tester(t, biModeView(a, tab), 1000, 860)
	if err := tt.Click("双语对照"); err != nil {
		t.Fatal(err)
	}
	biWait(t, a, tt, "readonly bilingual ready", func() bool {
		return d.flow != nil && d.flow.layoutReady() && tt.HasText("译文：The")
	})

	if d.flow.canWrite() {
		t.Fatal("read-only PDF should not be writable in bilingual mode")
	}
	blocks := d.flow.blocks()
	if d.flow.createAnnotation("highlight", "#ffd400", []flowSelPart{{Block: 0, Start: 0, End: 5, DocStart: blocks[0].Start, DocEnd: blocks[0].Start + 5}}, false) {
		t.Fatal("createAnnotation succeeded on read-only PDF")
	}
}

func TestBilingualFullUpgradeReResolvesAnnotations(t *testing.T) {
	a := prefsTestApp(t)
	tab := biOpenMultiTab(t, "BIANNUPG1", [][]string{
		{"Page 0", "", "Alpha zero.", "", "Beta zero."},
		{"Page 1", "", "Alpha one.", "", "Beta one."},
	})
	tab.r.opts.Store = reader.NewMemoryAnnotations()
	defer a.biDocFor(tab).close()

	makePage := func(p int, paras ...string) pdfreflow.Page {
		var lines []pdfreflow.Line
		y := float32(100)
		for _, txt := range paras {
			lines = append(lines, pdfreflow.Line{
				Text: txt,
				Size: 12,
				Rect: pdfapi.Rect{X0: 72, Y0: y, X1: 300, Y1: y + 14},
			})
			y += 36
		}
		return pdfreflow.Page{W: 612, H: 792, Label: fmt.Sprintf("%d", p+1), Lines: lines}
	}

	winPages := []pdfreflow.Page{
		makePage(1, "Page 1 Block 0.", "Page 1 Block 1."),
		makePage(2, "Page 2 Block 0.", "Page 2 Block 1."),
	}
	winRes := pdfreflow.BuildRange(winPages, 1, 4)
	winDoc := winRes.FlowDoc()

	fullPages := []pdfreflow.Page{
		makePage(0, "Page 0 Block 0.", "Page 0 Block 1."),
		makePage(1, "Page 1 Block 0.", "Page 1 Block 1."),
		makePage(2, "Page 2 Block 0.", "Page 2 Block 1."),
		makePage(3, "Page 3 Block 0.", "Page 3 Block 1."),
	}
	fullRes := pdfreflow.Build(fullPages)
	fullDoc := fullRes.FlowDoc()

	pageH := tab.r.pageH(0)
	annPage0 := reader.Annotation{
		Key: "UPGANN00",
		Data: reader.AnnotationData{
			Key:                 "UPGANN00",
			ItemType:            "annotation",
			ParentItem:          tab.key,
			AnnotationType:      "highlight",
			AnnotationText:      "Page 0 Block 1.",
			AnnotationColor:     "#ffd400",
			AnnotationPageLabel: "1",
			AnnotationSortIndex: "00000|000000|00136",
			AnnotationPosition:  string(nreader.PositionJSON(0, []pdfapi.Rect{{X0: 72, Y0: 136, X1: 220, Y1: 150}}, pageH)),
		},
	}
	annPage2 := reader.Annotation{
		Key: "UPGANN02",
		Data: reader.AnnotationData{
			Key:                 "UPGANN02",
			ItemType:            "annotation",
			ParentItem:          tab.key,
			AnnotationType:      "highlight",
			AnnotationText:      "Page 2 Block 0.",
			AnnotationColor:     "#5fb236",
			AnnotationPageLabel: "3",
			AnnotationSortIndex: "00002|000000|00100",
			AnnotationPosition:  string(nreader.PositionJSON(2, []pdfapi.Rect{{X0: 72, Y0: 100, X1: 220, Y1: 114}}, pageH)),
		},
	}
	if err := tab.r.opts.Store.SaveAnnotation(context.Background(), annPage0); err != nil {
		t.Fatal(err)
	}
	if err := tab.r.opts.Store.SaveAnnotation(context.Background(), annPage2); err != nil {
		t.Fatal(err)
	}

	d := a.biDocFor(tab)
	d.mu.Lock()
	d.started = true
	d.ready = true
	d.mode = biModeDual
	d.res = winRes
	d.flowDoc = winDoc
	d.labels = []string{"1", "2", "3", "4"}
	d.mu.Unlock()

	tt := newV1Tester(t, d.view, 900, 400)
	biWait(t, a, tt, "stage1 flow", func() bool { return d.flow != nil && d.flow.layoutReady() })
	flowSettle(tt, 3)

	a0, ok0 := d.flow.annotByKey("UPGANN00")
	a2, ok2 := d.flow.annotByKey("UPGANN02")
	if !ok0 || !ok2 {
		t.Fatalf("missing annots: ok0=%v ok2=%v", ok0, ok2)
	}
	if a0.ok {
		t.Fatal("page 0 annot should not resolve while window only covers pages 1..2")
	}
	if !a2.ok {
		t.Fatal("page 2 annot should resolve in initial window")
	}

	d.mu.Lock()
	d.fullRes = fullRes
	d.fullDoc = fullDoc
	d.fullLabels = []string{"1", "2", "3", "4"}
	d.fullReady = true
	d.mu.Unlock()
	d.sync()
	flowSettle(tt, 4)

	a0, _ = d.flow.annotByKey("UPGANN00")
	a2, _ = d.flow.annotByKey("UPGANN02")
	if !a0.ok || !a2.ok {
		t.Fatalf("after full upgrade: a0.ok=%v a2.ok=%v", a0.ok, a2.ok)
	}
	if !strings.Contains(blockText(d.flow.blocks()[a0.block]), "Page 0 Block 1.") {
		t.Fatalf("a0 resolved to wrong block %d: %q", a0.block, blockText(d.flow.blocks()[a0.block]))
	}
	if !strings.Contains(blockText(d.flow.blocks()[a2.block]), "Page 2 Block 0.") {
		t.Fatalf("a2 resolved to wrong block %d: %q", a2.block, blockText(d.flow.blocks()[a2.block]))
	}
}
