package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
)

func seedMergedAnnot(t *testing.T, r *nativeReader, st *store.Store, key string, page int, label string, rect pdfapi.Rect, color, typ, text string) {
	t.Helper()
	a := nreader.Annotation{
		Key:          key,
		Type:         typ,
		Text:         text,
		Color:        color,
		Page:         page,
		PageLabel:    label,
		Rects:        []pdfapi.Rect{rect},
		DateAdded:    "2000-01-01T00:00:00Z",
		DateModified: "2000-01-01T00:00:00Z",
	}
	a.SortIndex = nreader.SortIndex(page, 0, a.Rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
}

func mergedFixtures(t *testing.T, firstPage, secondPage int, color string) (*nativeReader, *store.Store) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	r := demoReaderFor(t, st, "ATT00001", 6, st)
	t.Cleanup(r.close)
	h0 := r.pageH(firstPage)
	seedMergedAnnot(t, r, st, "MRG00001", firstPage, "1", pdfapi.Rect{X0: 72, Y0: h0 - 44, X1: 320, Y1: h0 - 24}, color, nreader.TypeHighlight, "a luz da tarde")
	seedMergedAnnot(t, r, st, "MRG00002", secondPage, "2", pdfapi.Rect{X0: 72, Y0: 28, X1: 320, Y1: 46}, color, nreader.TypeHighlight, "cae devagar")
	return r, st
}

func TestCrossPageAnnotationsMergeInSidebar(t *testing.T) {
	r, st := mergedFixtures(t, 0, 1, "#ffd400")
	r.loadAnnotations()
	if len(r.groups) != 1 || !r.groups[0].merged || len(r.groups[0].keys) != 2 {
		t.Fatalf("groups = %+v", r.groups)
	}
	if r.groups[0].pageLabel() != "1–2" {
		t.Fatalf("page label = %q", r.groups[0].pageLabel())
	}
	merges, err := st.AnnotationMerges(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if merges["MRG00001"] == "" || merges["MRG00001"] != merges["MRG00002"] {
		t.Fatalf("stored merges = %+v", merges)
	}
	if len(r.annots) != 2 {
		t.Fatalf("drawing annotations = %d", len(r.annots))
	}
	r.sideOpen, r.sideTab = true, 2
	tt := newV1Tester(t, wp3bSidebarHarness(r), 1400, 900)
	wp3bSettle(tt, 8)
	if !tt.HasText("第 1–2 页") {
		t.Fatalf("merged card missing: %v", tt.Texts())
	}
	if _, ok := tt.Find("批注 MRG00001"); !ok {
		t.Fatalf("merged card keyed by its first annotation missing: %v", tt.Texts())
	}
	if _, ok := tt.Find("批注 MRG00002"); ok {
		t.Fatal("second annotation still shows its own card")
	}
	if err := tt.Click("批注 MRG00001"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)
	if r.currentPage() != 0 || r.active != "MRG00001" {
		t.Fatalf("click went to page %d active %q", r.currentPage(), r.active)
	}
	quote := r.quoteGroup("MRG00001")
	if !strings.Contains(quote, "a luz da tarde") || !strings.Contains(quote, "cae devagar") || !strings.Contains(quote, "1–2") {
		t.Fatalf("quote = %q", quote)
	}
	shot(t, tt, "reader-merged-annotation.png")
}

func TestCrossPageMergeNeedsSameColorAndAdjacency(t *testing.T) {
	r, _ := mergedFixtures(t, 0, 1, "#ff6666")
	r.loadAnnotations()
	if len(r.groups) == 2 {
		return
	}
	if len(r.groups) != 1 || !r.groups[0].merged {
		t.Fatalf("same color groups = %+v", r.groups)
	}
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	r2 := demoReaderFor(t, st, "ATT00001", 6, st)
	t.Cleanup(r2.close)
	h0 := r2.pageH(0)
	seedMergedAnnot(t, r2, st, "COL00001", 0, "1", pdfapi.Rect{X0: 72, Y0: h0 - 40, X1: 300, Y1: h0 - 24}, "#ffd400", nreader.TypeHighlight, "uno")
	seedMergedAnnot(t, r2, st, "COL00002", 1, "2", pdfapi.Rect{X0: 72, Y0: 28, X1: 300, Y1: 46}, "#5fb236", nreader.TypeHighlight, "dos")
	r2.loadAnnotations()
	if len(r2.groups) != 2 {
		t.Fatalf("different colors merged: %+v", r2.groups)
	}
	seedMergedAnnot(t, r2, st, "FAR00001", 2, "3", pdfapi.Rect{X0: 72, Y0: 380, X1: 300, Y1: 396}, "#2ea8e5", nreader.TypeHighlight, "tres")
	seedMergedAnnot(t, r2, st, "FAR00002", 3, "4", pdfapi.Rect{X0: 72, Y0: 380, X1: 300, Y1: 396}, "#2ea8e5", nreader.TypeHighlight, "cuatro")
	r2.loadAnnotations()
	if len(r2.groups) != 4 {
		t.Fatalf("distant pages merged: %+v", r2.groups)
	}
}

func TestManualMergeAndSplit(t *testing.T) {
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	r := demoReaderFor(t, st, "ATT00001", 6, st)
	t.Cleanup(r.close)
	seedMergedAnnot(t, r, st, "MAN00001", 0, "1", pdfapi.Rect{X0: 72, Y0: 100, X1: 300, Y1: 118}, "#ffd400", nreader.TypeHighlight, "primera")
	seedMergedAnnot(t, r, st, "MAN00002", 0, "1", pdfapi.Rect{X0: 72, Y0: 140, X1: 300, Y1: 158}, "#ffd400", nreader.TypeHighlight, "segunda")
	r.loadAnnotations()
	if len(r.groups) != 2 {
		t.Fatalf("groups before merge = %+v", r.groups)
	}
	r.annotSel.keys = []string{"MAN00001", "MAN00002"}
	if !r.mergeSelected() {
		t.Fatalf("merge failed: %s", r.status)
	}
	if len(r.groups) != 1 || !r.groups[0].merged || r.groups[0].pageLabel() != "1" {
		t.Fatalf("groups after merge = %+v", r.groups)
	}
	merges, _ := st.AnnotationMerges(context.Background(), "ATT00001")
	if merges["MAN00001"] == "" || merges["MAN00001"] != merges["MAN00002"] {
		t.Fatalf("stored merge = %+v", merges)
	}
	if !r.splitGroup("MAN00001") {
		t.Fatalf("split failed: %s", r.status)
	}
	if len(r.groups) != 2 {
		t.Fatalf("groups after split = %+v", r.groups)
	}
	merges, _ = st.AnnotationMerges(context.Background(), "ATT00001")
	if merges["MAN00001"] != annotMergeSkip {
		t.Fatalf("split not remembered = %+v", merges)
	}
	r.loadAnnotations()
	if len(r.groups) != 2 {
		t.Fatalf("split lost after reload = %+v", r.groups)
	}
}

func TestManualMergeRejectsDifferentColors(t *testing.T) {
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	r := demoReaderFor(t, st, "ATT00001", 6, st)
	t.Cleanup(r.close)
	seedMergedAnnot(t, r, st, "REJ00001", 0, "1", pdfapi.Rect{X0: 72, Y0: 100, X1: 300, Y1: 118}, "#ffd400", nreader.TypeHighlight, "uno")
	seedMergedAnnot(t, r, st, "REJ00002", 0, "1", pdfapi.Rect{X0: 72, Y0: 140, X1: 300, Y1: 158}, "#ff6666", nreader.TypeHighlight, "dos")
	r.loadAnnotations()
	r.annotSel.keys = []string{"REJ00001", "REJ00002"}
	if r.mergeSelected() {
		t.Fatal("merged different colors")
	}
	if len(r.groups) != 2 || r.groups[0].merged {
		t.Fatalf("groups = %+v", r.groups)
	}
}

func TestMergedAnnotationsExportAsOneParagraph(t *testing.T) {
	if len(hubScopeOptions) == 0 {
		needsWP(t, "WP-4a", "buildAnnotationsNoteHTML")
	}
	r, st := mergedFixtures(t, 0, 1, "#ffd400")
	r.loadAnnotations()
	citOf := func(string) (*noteCitation, error) { return nil, nil }
	html, added, err := buildAnnotationsNoteHTML(st, []string{"ATT00001"}, citOf, time.Date(2024, 10, 1, 15, 11, 33, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if added != 1 {
		t.Fatalf("paragraphs = %d: %s", added, html)
	}
	if n := strings.Count(html, `class="highlight"`); n != 1 {
		t.Fatalf("highlights = %d: %s", n, html)
	}
	if !strings.Contains(html, "a luz da tarde") || !strings.Contains(html, "cae devagar") {
		t.Fatalf("merged text missing: %s", html)
	}
}

func TestMergedAnnotationsAddToNoteAsOneParagraph(t *testing.T) {
	r, _ := mergedFixtures(t, 0, 1, "#ffd400")
	r.loadAnnotations()
	g, ok := r.groupFor("MRG00002")
	if !ok || !g.merged {
		t.Fatalf("group = %+v", g)
	}
	if text := r.groupText(g); !strings.Contains(text, "a luz da tarde") || !strings.Contains(text, "cae devagar") {
		t.Fatalf("merged text = %q", text)
	}
	para := r.noteGroupParagraph(g, nil)
	if strings.Count(para, "<p>") != 1 || !strings.Contains(para, "a luz da tarde") || !strings.Contains(para, "cae devagar") {
		t.Fatalf("paragraph = %q", para)
	}
	dec, ok := uriDecode(para)
	if !ok || !strings.Contains(dec, "1–2") {
		t.Fatalf("paragraph lacks the page range: %q", para)
	}
}

func samePageFixtures(t *testing.T) (*nativeReader, *ui.Tester) {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	r := demoReaderFor(t, st, "ATT00001", 6, st)
	t.Cleanup(r.close)
	seedMergedAnnot(t, r, st, "UI000001", 0, "1", pdfapi.Rect{X0: 72, Y0: 100, X1: 300, Y1: 118}, "#ffd400", nreader.TypeHighlight, "primera luz")
	seedMergedAnnot(t, r, st, "UI000002", 0, "1", pdfapi.Rect{X0: 72, Y0: 140, X1: 300, Y1: 158}, "#ffd400", nreader.TypeHighlight, "segunda luz")
	r.loadAnnotations()
	r.sideOpen, r.sideTab = true, 2
	tt := newV1Tester(t, wp3bSidebarHarness(r), 1400, 900)
	wp3bSettle(tt, 8)
	return r, tt
}

func TestMergeAndSplitThroughCardMenu(t *testing.T) {
	r, tt := samePageFixtures(t)
	clickAnnotCard(t, tt, ui.Cmd, "UI000001")
	clickAnnotCard(t, tt, ui.Cmd, "UI000002")
	rightClickAnnotCard(t, tt, "UI000001")
	if !tt.HasText("合并选中的批注") {
		t.Fatalf("no merge item: %v", tt.Texts())
	}
	if err := tt.Click("合并选中的批注"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)
	if len(r.groups) != 1 || !r.groups[0].merged {
		t.Fatalf("groups after menu merge = %+v", r.groups)
	}
	if _, ok := tt.Find("批注 UI000002"); ok {
		t.Fatal("merged member still has its own card")
	}
	if text := r.groups[0]; text.pageLabel() != "1" {
		t.Fatalf("page label = %q", text.pageLabel())
	}
	shot(t, tt, "reader-annot-merged-menu.png")
	rightClickAnnotCard(t, tt, "UI000001")
	if !tt.HasText("拆开这条合并的批注") {
		t.Fatalf("no split item: %v", tt.Texts())
	}
	if err := tt.Click("拆开这条合并的批注"); err != nil {
		t.Fatal(err)
	}
	wp3bSettle(tt, 4)
	if len(r.groups) != 2 {
		t.Fatalf("groups after split = %+v", r.groups)
	}
	if _, ok := tt.Find("批注 UI000002"); !ok {
		t.Fatalf("split member card missing: %v", tt.Texts())
	}
}

func TestCrossPageMergeJoinText(t *testing.T) {
	if got := joinAnnotText([]string{"末尾的中文", "开头的中文"}); got != "末尾的中文开头的中文" {
		t.Fatalf("cjk join = %q", got)
	}
	if got := joinAnnotText([]string{"the end of", "the next page"}); got != "the end of the next page" {
		t.Fatalf("latin join = %q", got)
	}
	if got := joinAnnotText([]string{"  uno  ", "", "dos\n"}); got != "uno dos" {
		t.Fatalf("trim join = %q", got)
	}
}

func TestMergedGroupColorAppliesToAll(t *testing.T) {
	r, st := mergedFixtures(t, 0, 1, "#ffd400")
	r.loadAnnotations()
	r.setColor("MRG00001", "#ff6666")
	if len(r.annots) != 2 || nreader.ColorHex(r.annots[0].Color) != "#ff6666" || nreader.ColorHex(r.annots[1].Color) != "#ff6666" {
		t.Fatalf("colors = %+v", r.annots)
	}
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.Data.AnnotationColor != "#ff6666" {
			t.Fatalf("stored color = %+v", a.Data)
		}
	}
}
