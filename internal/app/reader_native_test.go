package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/plugin"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func demoNative(t *testing.T, pages int) (*nativeReader, *reader.MemoryAnnotations) {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: pages, Title: "Native PDF rendering"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	st := reader.NewMemoryAnnotations()
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "demo.pdf",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(r.close)
	return r, st
}

func settle(tt *ui.Tester, rounds int) {
	for i := 0; i < rounds; i++ {
		tt.Frame()
		time.Sleep(4 * time.Millisecond)
	}
}

func TestNativeReaderScrollsAndCancels(t *testing.T) {
	r, _ := demoNative(t, 100)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 10)
	first := r.currentPage()
	tt.Wheel(ui.Point{X: 600, Y: 400}, 0, 900, false, 0)
	settle(tt, 6)
	if r.currentPage() <= first {
		t.Fatalf("page did not advance: %d", r.currentPage())
	}
	r.zoom = 3
	r.relayout(r.viewW)
	settle(tt, 4)
	if len(r.bmps) > r.maxBitmaps {
		t.Fatalf("bitmaps %d over cap %d", len(r.bmps), r.maxBitmaps)
	}
	if r.sched.Stats().Canceled == 0 {
		t.Log("no cancellation observed, scheduler may have finished early")
	}
}

func TestNativeReaderSelectionAndHighlight(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNative(t, 12)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)
	box := r.layout.Pages[0]
	originX := r.canvasX + box.X - r.scrollX
	originY := r.canvasY + box.Y - r.scroll
	x0 := originX + 74
	y0 := originY + box.Points.H*0.09
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0 + 320, Y: y0 + 40})
	tt.Release(ui.Point{X: x0 + 320, Y: y0 + 40})
	settle(tt, 3)
	if r.sel.Empty() {
		t.Fatalf("nothing selected: %+v", r.sel)
	}
	if err := tt.Click("高亮"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("stored %d annotations", len(list))
	}
	a := list[0].Data
	if a.AnnotationType != "highlight" || a.AnnotationPageLabel != "1" {
		t.Fatalf("annotation = %+v", a)
	}
	if !regexp.MustCompile(`^\d{5}\|\d{6}\|\d{5}$`).MatchString(a.AnnotationSortIndex) {
		t.Fatalf("sort index = %q", a.AnnotationSortIndex)
	}
	var pos nreader.Position
	if err := json.Unmarshal([]byte(a.AnnotationPosition), &pos); err != nil {
		t.Fatal(err)
	}
	if pos.PageIndex != 0 || len(pos.Rects) == 0 {
		t.Fatalf("position = %+v", pos)
	}
	if len(a.Tags) != 0 {
		t.Fatalf("tags = %+v", a.Tags)
	}
	r.deleteAnnotation(list[0].Key)
	if rest, _ := st.Annotations(context.Background(), "ATT00001"); len(rest) != 0 {
		t.Fatalf("annotation not deleted: %d", len(rest))
	}
}

func TestNativeReaderAnnotationsRoundTrip(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNative(t, 6)
	rects := []pdfapi.Rect{{X0: 72, Y0: 200, X1: 400, Y1: 212}}
	a := nreader.Annotation{
		Key:       "ABCD1234",
		Type:      nreader.TypeUnderline,
		Text:      "a quoted line",
		Color:     "#5fb236",
		Page:      2,
		PageLabel: "3",
		Rects:     rects,
		DateAdded: isoNow(),
	}
	a.SortIndex = nreader.SortIndex(2, 120, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r2, _ := demoNative(t, 6)
	r2.opts.Store = st
	r2.opts.Key = r.opts.Key
	r2.loadAnnotations()
	if len(r2.annots) != 1 {
		t.Fatalf("loaded %d", len(r2.annots))
	}
	got := r2.annots[0]
	if got.Key != a.Key || got.Type != a.Type || got.Page != 2 || got.PageLabel != "3" {
		t.Fatalf("loaded %+v", got)
	}
	if absDiff(got.Rects[0].Y0, 200) > 0.02 || absDiff(got.Rects[0].Y1, 212) > 0.02 {
		t.Fatalf("rects came back as %+v", got.Rects[0])
	}
}

func absDiff(a, b float32) float32 {
	if a > b {
		return a - b
	}
	return b - a
}

func TestNativeReaderSearchAndJump(t *testing.T) {
	r, _ := demoNative(t, 10)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 12)
	r.query = "native"
	r.runSearch()
	if len(r.hits) == 0 {
		t.Fatal("search found nothing")
	}
	r.stepHit(1)
	settle(tt, 4)
	if !tt.HasText(fmt.Sprintf("第 1 处，共 %d 处", len(r.hits))) && len(r.hits) > 1 {
		t.Fatalf("hit counter missing: %v", tt.Texts())
	}
}

func TestNativeReaderMemoryBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("scrolls a hundred pages")
	}
	if raceEnabled {
		t.Skip("the race detector multiplies the heap")
	}
	if os.Getenv("GOTERO_PERF") != "" {
		t.Skip("这条按进程 RSS 断言，和同进程里跑的性能测试冲突")
	}
	r, _ := demoNative(t, 100)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	base := rssMB()
	peak := base
	for i := 0; i < 120; i++ {
		tt.Wheel(ui.Point{X: 600, Y: 400}, 0, 700, false, 0)
		tt.Frame()
		if m := rssMB(); m > peak {
			peak = m
		}
	}
	settle(tt, 10)
	if peak-base > 200 {
		t.Fatalf("peak RSS %dMB over budget (base %dMB)", peak, base)
	}
	if len(r.bmps) > r.maxBitmaps {
		t.Fatalf("bitmaps %d over cap", len(r.bmps))
	}
	t.Logf("rss base %dMB peak %dMB cache %.1fMB bitmaps %d renders %d canceled %d",
		base, peak, float64(r.cache.Bytes())/(1<<20), len(r.bmps), r.sched.Stats().Renders, r.sched.Stats().Canceled)
}

func TestNativeReaderInkAndImageRegion(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNative(t, 8)
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 20)
	r.relayout(r.viewW)
	box := r.layout.Pages[0]
	originX := r.canvasX + box.X - r.scrollX
	originY := r.canvasY + box.Y - r.scroll

	r.tool = toolInk
	x0 := originX + 120
	y0 := originY + 300
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0 + 60, Y: y0 + 30})
	tt.MoveTo(ui.Point{X: x0 + 120, Y: y0 + 10})
	tt.Release(ui.Point{X: x0 + 120, Y: y0 + 10})
	settle(tt, 3)
	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeInk {
		t.Fatalf("ink annotation missing: %+v", r.annots)
	}
	if len(r.annots[0].Paths) != 1 || len(r.annots[0].Paths[0]) < 3 {
		t.Fatalf("ink path = %+v", r.annots[0].Paths)
	}
	var ink nreader.InkPosition
	raw, _ := st.Annotations(context.Background(), "ATT00001")
	if err := json.Unmarshal([]byte(raw[0].Data.AnnotationPosition), &ink); err != nil {
		t.Fatal(err)
	}
	if ink.PageIndex != 0 || len(ink.Paths) != 1 || len(ink.Paths[0]) != len(r.annots[0].Paths[0])*2 {
		t.Fatalf("ink position = %+v", ink)
	}

	r.tool = toolImage
	x1 := originX + 100
	y1 := originY + 500
	tt.Press(ui.Point{X: x1, Y: y1}, 0)
	tt.MoveTo(ui.Point{X: x1 + 160, Y: y1 + 90})
	tt.Release(ui.Point{X: x1 + 160, Y: y1 + 90})
	settle(tt, 3)
	if len(r.annots) != 2 {
		t.Fatalf("image annotation missing: %+v", r.annots)
	}
	img := r.annots[1]
	if img.Type != nreader.TypeImage || img.Rects[0].W() < 100 {
		t.Fatalf("image region = %+v", img)
	}
	png, err := st.AnnotationImage(context.Background(), img.Key)
	if err != nil || len(png) < 200 {
		t.Fatalf("stored image %d bytes, err %v", len(png), err)
	}
}

func TestNativeReaderRecolorActiveAnnotation(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNative(t, 4)
	rects := []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 112}}
	a := nreader.Annotation{Key: "COLOR001", Type: nreader.TypeHighlight, Page: 0, PageLabel: "1", Rects: rects, Color: "#ffd400"}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.active = "COLOR001"
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 10)
	if err := tt.Click("当前颜色"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click(annotColorMenuLabel(r.annotColors(), "#5fb236", "绿色")); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	list, _ := st.Annotations(context.Background(), "ATT00001")
	if len(list) != 1 || list[0].Data.AnnotationColor != "#5fb236" {
		t.Fatalf("color = %+v", list)
	}
}

func TestNativeReaderKeepsForeignAnnotationFormats(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNative(t, 6)
	ctx := context.Background()
	foreign := []struct {
		key       string
		sortIndex string
		position  string
	}{
		{"EPUB0001", "00001|00001234", `{"cfi":"/6/2!/4/2/2","rects":[[10,10,50,20]]}`},
		{"SNAP0001", "00012345", `{"rects":[[0,0,10,10]],"pageIndex":0}`},
	}
	for _, f := range foreign {
		a := reader.Annotation{
			Key: f.key,
			Data: reader.AnnotationData{
				ParentItem:          "ATT00001",
				AnnotationType:      "highlight",
				AnnotationText:      f.key,
				AnnotationPageLabel: "1",
				AnnotationSortIndex: f.sortIndex,
				AnnotationPosition:  f.position,
			},
		}
		if err := st.SaveAnnotation(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	r.loadAnnotations()
	if len(r.annots) != 2 {
		t.Fatalf("loaded %d foreign annotations", len(r.annots))
	}
	for _, a := range r.annots {
		if a.SortIndex == "" || a.Position == "" {
			t.Fatalf("dropped %+v", a)
		}
	}
	r.setColor("EPUB0001", "#ff6666")
	r.setComment("SNAP0001", "note on a snapshot")
	list, err := st.Annotations(ctx, "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]reader.AnnotationData{}
	for _, a := range list {
		got[a.Key] = a.Data
	}
	if d := got["EPUB0001"]; d.AnnotationSortIndex != "00001|00001234" || d.AnnotationPosition != foreign[0].position || d.AnnotationColor != "#ff6666" {
		t.Fatalf("epub annotation = %+v", d)
	}
	if d := got["SNAP0001"]; d.AnnotationSortIndex != "00012345" || d.AnnotationPosition != foreign[1].position || d.AnnotationComment != "note on a snapshot" {
		t.Fatalf("snapshot annotation = %+v", d)
	}
}

type countingAnnots struct {
	*reader.MemoryAnnotations
	saves int
}

func (s *countingAnnots) SaveAnnotation(ctx context.Context, a reader.Annotation) error {
	s.saves++
	return s.MemoryAnnotations.SaveAnnotation(ctx, a)
}

func demoNativeCounting(t *testing.T, pages int) (*nativeReader, *countingAnnots) {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: pages, Title: "Native PDF rendering"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	st := &countingAnnots{MemoryAnnotations: reader.NewMemoryAnnotations()}
	r := newNativeReader(doc, nativeOptions{
		Key:         "ATT00001",
		Title:       "demo.pdf",
		Author:      "Gabi",
		Store:       st,
		LibraryID:   1,
		LibraryType: "user",
	})
	t.Cleanup(r.close)
	return r, st
}

func seedAnnot(t *testing.T, r *nativeReader, st annotStore, key, text, comment, tag string) {
	t.Helper()
	rects := []pdfapi.Rect{{X0: 72, Y0: 100, X1: 300, Y1: 112}}
	a := nreader.Annotation{
		Key:          key,
		Type:         nreader.TypeHighlight,
		Text:         text,
		Comment:      comment,
		Color:        nreader.DefaultColor,
		Page:         0,
		PageLabel:    "1",
		Rects:        rects,
		DateAdded:    "2000-01-01T00:00:00Z",
		DateModified: "2000-01-01T00:00:00Z",
	}
	if tag != "" {
		a.Tags = []string{tag}
	}
	a.SortIndex = nreader.SortIndex(0, 0, rects)
	if err := st.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		t.Fatal(err)
	}
}

func TestNativeReaderSetTagsCleansAndSaves(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNativeCounting(t, 4)
	seedAnnot(t, r, st, "TAG00001", "a quoted line", "", "")
	r.loadAnnotations()
	r.setTags("TAG00001", []string{" 诗 ", "诗", "", "   ", "caballo"})
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("stored %d annotations", len(list))
	}
	tags := list[0].Data.Tags
	if len(tags) != 2 || tags[0].Tag != "诗" || tags[1].Tag != "caballo" {
		t.Fatalf("tags = %+v", tags)
	}
	if list[0].Data.DateModified == "2000-01-01T00:00:00Z" {
		t.Fatal("date modified not updated")
	}
	if got := r.annots[0].Tags; len(got) != 2 || got[0] != "诗" || got[1] != "caballo" {
		t.Fatalf("in-memory tags = %+v", got)
	}
}

func TestNativeReaderReloadKeepsCommentAndTags(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNativeCounting(t, 4)
	seedAnnot(t, r, st, "KEEP0001", "a quoted line", "", "")
	r.loadAnnotations()
	r.setComment("KEEP0001", "记得这句")
	r.setTags("KEEP0001", []string{"memoria", " memoria ", "aire"})
	r2, _ := demoNative(t, 4)
	r2.opts.Store = st
	r2.opts.Key = r.opts.Key
	r2.loadAnnotations()
	if len(r2.annots) != 1 {
		t.Fatalf("loaded %d", len(r2.annots))
	}
	got := r2.annots[0]
	if got.Comment != "记得这句" {
		t.Fatalf("comment = %q", got.Comment)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "memoria" || got.Tags[1] != "aire" {
		t.Fatalf("tags = %+v", got.Tags)
	}
}

func TestNativeReaderAnnotationSearchMatchesTags(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNative(t, 4)
	seedAnnot(t, r, st, "SRCH0001", "alpha line", "", "novela")
	seedAnnot(t, r, st, "SRCH0002", "beta line", "", "poema")
	r.loadAnnotations()
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 10)
	r.annotQ = "novela"
	r.changed()
	settle(tt, 3)
	if !tt.HasText("alpha line") {
		t.Fatalf("tagged annotation filtered out: %v", tt.Texts())
	}
	if tt.HasText("beta line") {
		t.Fatalf("untagged annotation shown: %v", tt.Texts())
	}
}

func TestNativeReaderEditsCommentAndTagsInCard(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNativeCounting(t, 4)
	seedAnnot(t, r, st, "EDIT0001", "a quoted line", "旧评论", "")
	r.loadAnnotations()
	r.active = "EDIT0001"
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 10)
	if err := tt.Click("批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type(" 补一句")
	settle(tt, 2)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Data.AnnotationComment != "旧评论 补一句" {
		t.Fatalf("comment = %+v", list)
	}
	if err := tt.Click("添加标签"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type("poema")
	settle(tt, 2)
	tt.Key(0, ui.KeyEnter)
	settle(tt, 3)
	list, err = st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if tags := list[0].Data.Tags; len(tags) != 1 || tags[0].Tag != "poema" {
		t.Fatalf("tags = %+v", tags)
	}
	if err := tt.Click("移除标签 poema"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	list, err = st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if tags := list[0].Data.Tags; len(tags) != 0 {
		t.Fatalf("tags after removal = %+v", tags)
	}
}

func TestNativeReaderCommentCommitsOnBlur(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNativeCounting(t, 4)
	seedAnnot(t, r, st, "BLUR0001", "a quoted line", "", "")
	seedAnnot(t, r, st, "BLUR0002", "another line", "", "")
	r.loadAnnotations()
	r.active = "BLUR0001"
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 10)
	if err := tt.Click("批注评论"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type(" 走神写的")
	settle(tt, 2)
	if err := tt.Click("批注 BLUR0002"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.Key == "BLUR0001" {
			if a.Data.AnnotationComment != " 走神写的" {
				t.Fatalf("comment = %q", a.Data.AnnotationComment)
			}
			return
		}
	}
	t.Fatal("annotation BLUR0001 missing")
}

func TestNativeReaderCardEditingRespectsReadOnlyAndExternal(t *testing.T) {
	needsAnnotCore(t)
	r, st := demoNativeCounting(t, 4)
	seedAnnot(t, r, st, "EXT00001", "from the file", "", "")
	r.loadAnnotations()
	r.active = "EXT00001"
	r.annots[0].External = true
	tt := newV1Tester(t, r.view, 1240, 900)
	settle(tt, 10)
	if _, ok := tt.Find("批注评论"); ok {
		t.Fatal("external annotation shows a comment field")
	}
	r.annots[0].External = false
	r.opts.ReadOnly = true
	r.changed()
	settle(tt, 3)
	if _, ok := tt.Find("添加标签"); ok {
		t.Fatal("read-only reader shows a tag field")
	}
	r.opts.ReadOnly = false
	r.changed()
	settle(tt, 3)
	if _, ok := tt.Find("批注评论"); !ok {
		t.Fatal("editable annotation lacks a comment field")
	}
	saves := st.saves
	r.addTag("EXT00001", "  ")
	r.addTag("EXT00001", "poema")
	r.addTag("EXT00001", "poema")
	if st.saves != saves+1 {
		t.Fatalf("saves = %d, want %d", st.saves, saves+1)
	}
}

const rdUserURI = "http://zotero.org/users/7654321"

func needsAnnotCore(t *testing.T) {
	t.Helper()
	if kindName(nreader.TypeHighlight) == "" {
		needsWP(t, "WP-3b", "批注、笔记栏和标签页")
	}
}

func rdFixtureStore(t *testing.T, path string, n int) *store.Store {
	t.Helper()
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	for i := 1; i <= n; i++ {
		parent := map[string]any{
			"itemType": "book",
			"title":    fmt.Sprintf("Libro %d", i),
			"date":     "2016",
			"creators": []any{map[string]any{"creatorType": "author", "firstName": "Ana", "lastName": "Ondarre"}},
		}
		pk := fmt.Sprintf("ITEM%04d", i)
		if err := st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: pk, Version: 1, Synced: true, Data: parent}); err != nil {
			t.Fatal(err)
		}
		att := map[string]any{"itemType": "attachment", "parentItem": pk, "linkMode": "imported_file", "contentType": "application/pdf", "filename": fmt.Sprintf("libro%d.pdf", i)}
		if err := st.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: fmt.Sprintf("ATT%05d", i), Version: 1, Synced: true, Data: att}); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

func rdDemoReaderFor(t *testing.T, st *store.Store, key string, pages int, annots annotStore) *nativeReader {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: pages, Title: "Native PDF rendering"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	if annots == nil {
		annots = reader.NewMemoryAnnotations()
	}
	return newNativeReader(doc, nativeOptions{
		Key:         key,
		Title:       key,
		Author:      "Gabi",
		Store:       annots,
		ViewState:   st,
		LibraryID:   1,
		LibraryType: "user",
		SharedLimit: true,
		Notes:       st,
		LibraryURI:  rdUserURI,
	})
}

func rdTabsApp(t *testing.T, n int) (*App, []int64) {
	t.Helper()
	needsAnnotCore(t)
	st := rdFixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), n)
	t.Cleanup(func() { st.Close() })
	cfg := t.TempDir()
	host, err := plugin.NewHost(filepath.Join(cfg, "plugins.toml"), filepath.Join(cfg, "plugins"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	a := &App{dir: cfg, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1, plugins: host}
	a.load()
	a.tabs().load = func(tab *readerTab) (*nativeReader, error) {
		return rdDemoReaderFor(t, st, tab.key, 12, nil), nil
	}
	t.Cleanup(a.closeAllTabs)
	var ids []int64
	for i := 1; i <= n; i++ {
		ids = append(ids, itemID(t, st, fmt.Sprintf("ATT%05d", i)))
	}
	return a, ids
}

func rdSelectDemoText(t *testing.T, r *nativeReader, tt *ui.Tester) {
	t.Helper()
	r.relayout(r.viewW)
	box := r.layout.Pages[0]
	originX := r.canvasX + box.X - r.scrollX
	originY := r.canvasY + box.Y - r.scroll
	x0 := originX + 74
	y0 := originY + box.Points.H*0.09*r.zoom
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	tt.MoveTo(ui.Point{X: x0 + 320, Y: y0 + 40})
	tt.Release(ui.Point{X: x0 + 320, Y: y0 + 40})
	settle(tt, 3)
	if r.sel.Empty() {
		t.Fatal("nothing selected")
	}
}

func rdDragSelectFirstLine(t *testing.T, tt *ui.Tester, r *nativeReader) {
	t.Helper()
	page, err := r.tl.Page(context.Background(), 0)
	if err != nil || len(page.Chars) == 0 {
		t.Skipf("no text on page 0: %v", err)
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
	for _, f := range []float32{0.3, 0.6, 1} {
		tt.MoveTo(ui.Point{X: x0 + (x1-x0)*f, Y: y})
	}
	settle(tt, 2)
	tt.Release(ui.Point{X: x1, Y: y})
	settle(tt, 3)
	if r.sel.Empty() {
		t.Fatalf("the drag did not select text at %v,%v", x0, y)
	}
}

func rdWaitActivePage(tt *ui.Tester, a *App, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		tt.Frame()
		if r := a.activeReader(); r != nil && r.layout != nil && r.bmps[r.pageRequest(r.currentPage()).Key()] != nil {
			return true
		}
		time.Sleep(time.Millisecond)
	}
	return false
}

func rdDrawInk(t *testing.T, r *nativeReader, tt *ui.Tester, x0, y0 float32) {
	t.Helper()
	r.tool = toolInk
	r.changed()
	tt.Press(ui.Point{X: x0, Y: y0}, 0)
	for _, dx := range []float32{20, 40, 60, 80, 100, 120} {
		tt.MoveTo(ui.Point{X: x0 + dx, Y: y0})
	}
	tt.Release(ui.Point{X: x0 + 120, Y: y0})
	settle(tt, 2)
	if len(r.annots) != 1 || r.annots[0].Type != nreader.TypeInk {
		t.Fatalf("ink missing: %+v", r.annots)
	}
}

func rdLinkedAttachment(t *testing.T, a *App, parent connector.Item, ct, path string) int64 {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  parent.Key,
		Title:       "PDF",
		LinkMode:    "linked_file",
		ContentType: ct,
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	return savedItemID(t, a, saved[0].Key)
}

func rdNoteApp(t *testing.T) (*App, *nativeReader, *store.Store) {
	t.Helper()
	needsAnnotCore(t)
	st := rdFixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	a := &App{st: st}
	r := rdDemoReaderFor(t, st, "ATT00001", 4, nil)
	r.opts.NoteDB = st
	r.opts.NoteHub = a.noteHub()
	r.opts.OnNoteSaved = a.noteSaved
	t.Cleanup(r.close)
	r.notes.open = true
	r.setContextTab(paneNotes)
	return a, r, st
}

func rdOpenFreshNote(t *testing.T, r *nativeReader, tt *ui.Tester) {
	t.Helper()
	settle(tt, 3)
	if err := tt.Click("新建笔记"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("添加条目笔记"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.ned == nil {
		t.Fatalf("note not open: %s", r.status)
	}
}
