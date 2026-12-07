//go:build mygo_v0_pending

package app

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
	"gotero/internal/sync"
)

func colorsTestApp(t *testing.T) *App {
	t.Helper()
	st := fixtureStore(t, filepath.Join(t.TempDir(), "gotero.db"), 1)
	t.Cleanup(func() { st.Close() })
	return &App{dir: t.TempDir(), st: st, sort: "title", nav: "lib", sideW: 220, sel: -1, hitSel: -1, cmdSel: -1}
}

func TestAnnotColorPalettePref(t *testing.T) {
	a := colorsTestApp(t)
	if got := a.annotColors(); !reader.IsDefaultAnnotColors(got) {
		t.Fatalf("defaults = %+v", got)
	}
	custom := []reader.AnnotColor{
		{Value: "#ffd400", Name: "重点"},
		{Value: "#ff6666", Name: "疑问"},
	}
	if err := a.saveAnnotColors(custom); err != nil {
		t.Fatal(err)
	}
	got := a.annotColors()
	if len(got) != 2 || got[0].Name != "重点" || got[1].Value != "#ff6666" {
		t.Fatalf("saved = %+v", got)
	}
	other := &App{dir: a.dir, st: a.st}
	if again := other.annotColors(); len(again) != 2 || again[1].Name != "疑问" {
		t.Fatalf("a new app reads %+v", again)
	}
	if err := a.saveAnnotColors([]reader.AnnotColor{{Value: "amarillo", Name: "坏"}}); err == nil {
		t.Fatal("an illegal color value was saved")
	}
	if len(a.annotColors()) != 2 {
		t.Fatalf("the illegal value replaced the palette: %+v", a.annotColors())
	}
	if err := a.saveAnnotColors([]reader.AnnotColor{{Value: "#ffd400", Name: "一"}, {Value: "#ffd400", Name: "二"}}); err == nil {
		t.Fatal("duplicate colors were saved")
	}
	if err := a.resetAnnotColors(); err != nil {
		t.Fatal(err)
	}
	if got := a.annotColors(); !reader.IsDefaultAnnotColors(got) {
		t.Fatalf("after reset = %+v", got)
	}
}

func TestAnnotColorsStoredPaletteWinsOverBrokenPref(t *testing.T) {
	a := colorsTestApp(t)
	if err := a.st.SetPref(prefAnnotColors, "{broken"); err != nil {
		t.Fatal(err)
	}
	if got := a.annotColors(); !reader.IsDefaultAnnotColors(got) {
		t.Fatalf("broken pref = %+v", got)
	}
}

func TestAnnotColorToolbarFold(t *testing.T) {
	list := reader.DefaultAnnotColorsCopy()
	head, rest := annotColorsFold(list)
	if len(head) != annotToolbarShow || len(rest) != len(list)-annotToolbarShow {
		t.Fatalf("eight colors fold to %d + %d", len(head), len(rest))
	}
	six := list[:annotToolbarMax]
	head, rest = annotColorsFold(six)
	if len(head) != annotToolbarMax || rest != nil {
		t.Fatalf("six colors fold to %d + %d", len(head), len(rest))
	}
	r, _ := annotFilterReader(t)
	tt := ui.NewTester(r.view, 1400, 900)
	settle(tt, 6)
	if _, ok := tt.Find("颜色 #e56eee"); ok {
		t.Fatal("toolbar should collapse palette into a single current-color dot")
	}
	if _, ok := tt.Find("更多颜色"); ok {
		t.Fatal("old more-colors button should not appear on toolbar")
	}
	if _, ok := tt.Find("当前颜色"); !ok {
		t.Fatal("no current color dot button on toolbar")
	}
	if err := tt.Click("当前颜色"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("洋红色") {
		t.Fatalf("the palette colors are not in the menu: %v", tt.Texts())
	}
	tt.CloseMenu()
	setReaderPalette(t, r, list[:annotToolbarMax])
	settle(tt, 3)
	if _, ok := tt.Find("当前颜色"); !ok {
		t.Fatal("current color dot missing with six colors")
	}
	if err := tt.Click("当前颜色"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if !tt.HasText("洋红色") || tt.HasText("灰色") {
		t.Fatalf("six-color palette menu unexpected: %v", tt.Texts())
	}
}

func setReaderPalette(t *testing.T, r *nativeReader, list []reader.AnnotColor) {
	t.Helper()
	raw, err := reader.EncodeAnnotColors(list)
	if err != nil {
		t.Fatal(err)
	}
	r.opts.Pref = func(key, def string) string {
		if key == prefAnnotColors {
			return raw
		}
		return def
	}
}

func TestAnnotColorFilterOtherColors(t *testing.T) {
	store := newFlowTestStore()
	store.setPref(prefAnnotColors, `[{"value":"#ffd400","name":"重点"},{"value":"#ff6666","name":"疑问"}]`)
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	ctx := context.Background()
	seed := func(key, color string) {
		t.Helper()
		a := reader.Annotation{Key: key}
		a.Data.Key = key
		a.Data.AnnotationType = "highlight"
		a.Data.AnnotationColor = color
		a.Data.ParentItem = "ATTFLOW1"
		a.Data.AnnotationText = key
		a.Data.AnnotationPosition = `{"type":"FragmentSelector","value":"epubcfi(/6/4!/4/2/1:0)"}`
		a.Data.AnnotationSortIndex = "00001"
		if err := store.annots.SaveAnnotation(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	seed("HLT00001", "#ffd400")
	seed("HLT00002", "#123456")
	r.loadAnnotations()
	if len(r.annots) != 2 {
		t.Fatalf("annots = %d", len(r.annots))
	}
	colors := r.flowFilterColors()
	if !slices.Equal(colors, []string{"#ffd400", annotColorOther}) {
		t.Fatalf("filter colors = %v", colors)
	}
	r.annotSelColors = []string{annotColorOther}
	shown := 0
	for _, a := range r.annots {
		if annotColorMatches(r.annotSelColors, r.annotColors(), a.Color) {
			shown++
		}
	}
	if shown != 1 {
		t.Fatalf("the other colors filter shows %d", shown)
	}
	r.annotSelColors = []string{"#ffd400"}
	shown = 0
	for _, a := range r.annots {
		if annotColorMatches(r.annotSelColors, r.annotColors(), a.Color) {
			if a.Key != "HLT00001" {
				t.Fatalf("yellow filter matched %s", a.Key)
			}
			shown++
		}
	}
	if shown != 1 {
		t.Fatalf("the yellow filter shows %d", shown)
	}
}

func TestAnnotColorFilterBarInFlowSidebar(t *testing.T) {
	store := newFlowTestStore()
	store.setPref(prefAnnotColors, `[{"value":"#ffd400","name":"重点"},{"value":"#ff6666","name":"疑问"}]`)
	r := flowReaderOpts(t, twoParagraphEPUB(t), "application/epub+zip", store, nil)
	tt := ui.NewTester(r.view, 1000, 700)
	flowSettle(tt, 8)
	seedFlowAnnot(t, store, "HLT00001", "#ffd400", "primer párrafo")
	seedFlowAnnot(t, store, "HLT00002", "#123456", "segundo párrafo")
	r.loadAnnotations()
	r.sideTab = 1
	flowSettle(tt, 4)
	if _, ok := tt.Find("筛选颜色 #ffd400"); !ok {
		t.Fatalf("no color filter in the flow sidebar: %v", tt.Texts())
	}
	if _, ok := tt.Find("其他颜色"); !ok {
		t.Fatalf("no other colors filter: %v", tt.Texts())
	}
	if err := tt.Click("其他颜色"); err != nil {
		t.Fatal(err)
	}
	flowSettle(tt, 4)
	if _, ok := tt.Find("批注 HLT00001"); ok {
		t.Fatal("the other colors filter still shows a palette annotation")
	}
	if _, ok := tt.Find("批注 HLT00002"); !ok {
		t.Fatal("the other colors filter hides the foreign color")
	}
}

func seedFlowAnnot(t *testing.T, store *flowTestStore, key, color, text string) {
	t.Helper()
	a := reader.Annotation{Key: key}
	a.Data.Key = key
	a.Data.ParentItem = "ATTFLOW1"
	a.Data.AnnotationType = "highlight"
	a.Data.AnnotationColor = color
	a.Data.AnnotationText = text
	a.Data.AnnotationPosition = `{"type":"FragmentSelector","value":"epubcfi(/6/4!/4/2/1:0)"}`
	a.Data.AnnotationSortIndex = "00001"
	if err := store.annots.SaveAnnotation(context.Background(), a); err != nil {
		t.Fatal(err)
	}
}

func TestAnnotRecolorSkipsReadOnly(t *testing.T) {
	r, _ := annotFilterReader(t)
	r.annots = append(r.annots, nreader.Annotation{
		Key:       "EXT00009",
		Type:      nreader.TypeHighlight,
		Text:      "ajeno",
		Color:     "#ffd400",
		Page:      0,
		PageLabel: "1",
		Rects:     []pdfapi.Rect{{X0: 72, Y0: 140, X1: 300, Y1: 152}},
		External:  true,
	})
	r.recolorAnnots([]string{"HLT00001", "HLT00002", "EXT00009"}, "#2ea8e5")
	if r.annots[0].Color != "#2ea8e5" || r.annots[1].Color != "#2ea8e5" {
		t.Fatalf("writable colors = %+v", r.annots)
	}
	if r.annots[len(r.annots)-1].Color != "#ffd400" {
		t.Fatal("the external annotation changed color")
	}
	if !strings.Contains(r.status, "跳过 1 条只读批注") {
		t.Fatalf("status = %q", r.status)
	}
	ctx := context.Background()
	list, err := r.opts.Store.Annotations(ctx, "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	saved := map[string]string{}
	for _, a := range list {
		saved[a.Key] = a.Data.AnnotationColor
	}
	if saved["HLT00001"] != "#2ea8e5" || saved["HLT00002"] != "#2ea8e5" {
		t.Fatalf("stored colors = %v", saved)
	}
}

func TestAnnotColorBatchFromMenu(t *testing.T) {
	r, tt := annotFilterReader(t)
	r.annotSel.keys = []string{"HLT00001", "HLT00002", "HLT00003"}
	settle(tt, 4)
	if err := tt.RightClick("批注 HLT00002"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("颜色"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click(annotColorMenuLabel(r.annotColors(), "#e56eee", "洋红色")); err != nil {
		t.Fatalf("%v in %v", err, tt.Texts())
	}
	settle(tt, 3)
	ctx := context.Background()
	list, err := r.opts.Store.Annotations(ctx, "ATT00001")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 4 {
		t.Fatalf("annots = %d", len(list))
	}
	want := map[string]string{"HLT00001": "#e56eee", "HLT00002": "#e56eee", "HLT00003": "#e56eee", "HLT00004": "#ffd400"}
	for _, a := range list {
		if want[a.Key] != a.Data.AnnotationColor {
			t.Fatalf("%s = %s, want %s", a.Key, a.Data.AnnotationColor, want[a.Key])
		}
	}
}

func TestLibraryRecolorAndUndo(t *testing.T) {
	a := colorsTestApp(t)
	ctx := context.Background()
	st := a.st
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(2, 'group', 0)`); err != nil {
		t.Fatal(err)
	}
	if err := st.PutObject(ctx, sync.Library{Type: sync.GroupLibrary, ID: 2}, sync.TypeItem, &sync.Object{
		Key: "ATTGRP01", Version: 1, Synced: true,
		Data: map[string]any{"itemType": "attachment", "parentItem": "ITEM0001", "linkMode": "imported_file", "contentType": "application/pdf", "filename": "g.pdf"},
	}); err != nil {
		t.Fatal(err)
	}
	seed := func(key, parent, color string, external bool) {
		t.Helper()
		annot := reader.Annotation{Key: key}
		annot.Data.Key = key
		annot.Data.ParentItem = parent
		annot.Data.AnnotationType = "highlight"
		annot.Data.AnnotationColor = color
		annot.Data.AnnotationText = key
		annot.Data.AnnotationPosition = `{"pageIndex":0,"rects":[]}`
		annot.Data.AnnotationIsExternal = external
		annot.Data.DateAdded = "2024-01-01T00:00:00Z"
		annot.Data.DateModified = "2024-01-01T00:00:00Z"
		if err := st.SaveAnnotation(ctx, annot); err != nil {
			t.Fatal(err)
		}
	}
	seed("USR00001", "ATT00001", "#ffd400", false)
	seed("USR00002", "ATT00001", "#ffd400", false)
	seed("USR00003", "ATT00001", "#ff6666", false)
	seed("EXT00001", "ATT00001", "#ffd400", true)
	seed("GRP00001", "ATTGRP01", "#ffd400", false)

	usage, err := a.annotColorUsage()
	if err != nil {
		t.Fatal(err)
	}
	yellow := annotColorUsageFor(usage, "#ffd400")
	if yellow.Total != 4 || yellow.Writable != 2 {
		t.Fatalf("yellow usage = %+v", yellow)
	}
	changed, skipped, undo, err := a.recolorLibraryAnnots("#ffd400", "#2ea8e5")
	if err != nil {
		t.Fatal(err)
	}
	if changed != 2 || skipped != 2 {
		t.Fatalf("changed %d, skipped %d", changed, skipped)
	}
	if len(undo) != 2 {
		t.Fatalf("undo records = %d", len(undo))
	}
	colors := map[string]string{}
	for _, key := range []string{"USR00001", "USR00002", "USR00003", "EXT00001", "GRP00001"} {
		annot, err := st.Annotation(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		colors[key] = annot.Data.AnnotationColor
	}
	if colors["USR00001"] != "#2ea8e5" || colors["USR00002"] != "#2ea8e5" {
		t.Fatalf("user colors = %v", colors)
	}
	if colors["EXT00001"] != "#ffd400" || colors["GRP00001"] != "#ffd400" {
		t.Fatalf("read only annotations changed: %v", colors)
	}
	if colors["USR00003"] != "#ff6666" {
		t.Fatalf("other color changed: %v", colors)
	}
	if n := a.undoLibraryRecolor(undo); n != 2 {
		t.Fatalf("undone %d", n)
	}
	annot, err := st.Annotation(ctx, "USR00001")
	if err != nil {
		t.Fatal(err)
	}
	if annot.Data.AnnotationColor != "#ffd400" {
		t.Fatalf("after undo = %q", annot.Data.AnnotationColor)
	}
}

func TestSettingsAnnotColorsSection(t *testing.T) {
	a := colorsTestApp(t)
	a.set.colors.loaded = false
	a.set.pane = paneReader
	tt := ui.NewTester(a.settingsView, 760, 1400)
	tt.Frame()
	if !tt.HasText("批注颜色") {
		t.Fatalf("no annotation colors section: %v", tt.Texts())
	}
	if err := tt.Click("颜色名字"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("重点")
	tt.Frame()
	list := a.annotColors()
	if list[0].Name != "重点" {
		t.Fatalf("renamed = %+v", list)
	}
	if err := tt.Click("红色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("颜色值"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("#12345g")
	tt.Frame()
	if got := a.annotColors()[1].Value; got != "#ff6666" {
		t.Fatalf("an illegal value was stored: %q", got)
	}
	if !tt.HasText("不是 #rrggbb") {
		t.Fatalf("no error line: %v", tt.Texts())
	}
	if err := tt.Click("颜色值"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("#ff6666")
	tt.Frame()
	if got := a.annotColors()[1].Value; got != "#ff6666" {
		t.Fatalf("fixed value = %q", got)
	}
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.annotColors()) != 9 {
		t.Fatalf("after add = %d", len(a.annotColors()))
	}
	if err := tt.Click("删掉这个颜色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.annotColors()) != 8 {
		t.Fatalf("after delete = %d", len(a.annotColors()))
	}
	if err := tt.Click("红色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("前移"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.annotColors(); got[0].Name != "红色" || got[1].Name != "重点" {
		t.Fatalf("after move = %+v", got)
	}
	if err := tt.Click("恢复默认批注颜色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.annotColors(); !reader.IsDefaultAnnotColors(got) {
		t.Fatalf("after reset = %+v", got)
	}
}

func TestAnnotColorExportNames(t *testing.T) {
	a := colorsTestApp(t)
	if err := a.saveAnnotColors([]reader.AnnotColor{
		{Value: "#ffd400", Name: "重点"},
		{Value: "#ff6666", Name: "红色"},
	}); err != nil {
		t.Fatal(err)
	}
	names := a.annotColorNames()
	if len(names) != 1 || names["#ffd400"] != "重点" {
		t.Fatalf("export names = %v", names)
	}
}

func TestSettingsLibraryRecolorDialog(t *testing.T) {
	a := colorsTestApp(t)
	ctx := context.Background()
	seed := func(key, color string, external bool) {
		t.Helper()
		annot := reader.Annotation{Key: key}
		annot.Data.Key = key
		annot.Data.ParentItem = "ATT00001"
		annot.Data.AnnotationType = "highlight"
		annot.Data.AnnotationColor = color
		annot.Data.AnnotationText = key
		annot.Data.AnnotationPosition = `{"pageIndex":0,"rects":[]}`
		annot.Data.AnnotationIsExternal = external
		annot.Data.DateAdded = "2024-01-01T00:00:00Z"
		annot.Data.DateModified = "2024-01-01T00:00:00Z"
		if err := a.st.SaveAnnotation(ctx, annot); err != nil {
			t.Fatal(err)
		}
	}
	seed("USR00001", "#ffd400", false)
	seed("EXT00001", "#ffd400", true)
	a.set.colors.loaded = false
	a.set.colors.usageOn = false
	a.set.pane = paneReader
	tt := ui.NewTester(a.settingsView, 780, 1500)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("其中 1 条只读") {
		t.Fatalf("no read only count: %v", tt.Texts())
	}
	if err := tt.Click("把「黄色」的批注都改成…"); err != nil {
		t.Fatalf("%v in %v", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("改成 红色"); err != nil {
		t.Fatalf("%v in %v", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("全都改成「红色」吗") {
		t.Fatalf("no confirm dialog: %v", tt.Texts())
	}
	if err := tt.Click("改成"); err != nil {
		t.Fatalf("%v in %v", err, tt.Texts())
	}
	tt.Frame()
	annot, err := a.st.Annotation(ctx, "USR00001")
	if err != nil {
		t.Fatal(err)
	}
	if annot.Data.AnnotationColor != "#ff6666" {
		t.Fatalf("color = %q", annot.Data.AnnotationColor)
	}
	other, err := a.st.Annotation(ctx, "EXT00001")
	if err != nil {
		t.Fatal(err)
	}
	if other.Data.AnnotationColor != "#ffd400" {
		t.Fatalf("the read only annotation changed: %q", other.Data.AnnotationColor)
	}
	if !tt.HasText("跳过 1 条只读批注") {
		t.Fatalf("no skip message: %v", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatalf("%v in %v", err, tt.Texts())
	}
	tt.Frame()
	annot, err = a.st.Annotation(ctx, "USR00001")
	if err != nil {
		t.Fatal(err)
	}
	if annot.Data.AnnotationColor != "#ffd400" {
		t.Fatalf("after undo = %q", annot.Data.AnnotationColor)
	}
}

func TestAnnotColorFilterOtherInPDF(t *testing.T) {
	r, tt := annotFilterReader(t)
	r.annots = append(r.annots, nreader.Annotation{
		Key:       "OLD00001",
		Type:      nreader.TypeHighlight,
		Text:      "sincronizada",
		Color:     "#123456",
		Page:      0,
		PageLabel: "1",
		Rects:     []pdfapi.Rect{{X0: 72, Y0: 150, X1: 300, Y1: 162}},
		DateAdded: "2000-01-01T00:00:00Z",
	})
	settle(tt, 4)
	if err := tt.Click("筛选批注"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if _, ok := tt.Find("其他颜色"); !ok {
		t.Fatalf("no other colors filter: %v", tt.Texts())
	}
	if err := tt.Click("其他颜色"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004", "OLD00001"); !slices.Equal(got, []string{"OLD00001"}) {
		t.Fatalf("other colors filter shows %v", got)
	}
	if err := tt.Click("筛选颜色 #ffd400"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if got := shownCards(tt, "HLT00001", "HLT00002", "HLT00003", "HLT00004", "OLD00001"); !slices.Equal(got, []string{"HLT00001", "HLT00004", "OLD00001"}) {
		t.Fatalf("other and yellow filter shows %v", got)
	}
}

func TestAnnotPenDefaultAndRemember(t *testing.T) {
	store := newFlowTestStore()
	r := flowReaderOpts(t, []byte("<html><body><p>texto</p></body></html>"), "text/html", store, nil)
	if r.pen != "#ffd400" {
		t.Fatalf("default pen = %q", r.pen)
	}
	r.pickPen("#2ea8e5")
	if got := store.prefs[prefAnnotPen]; got != "#2ea8e5" {
		t.Fatalf("saved pen = %q", got)
	}
	again := flowReaderOpts(t, []byte("<html><body><p>texto</p></body></html>"), "text/html", store, nil)
	if again.pen != "#2ea8e5" {
		t.Fatalf("remembered pen = %q", again.pen)
	}

	other := newFlowTestStore()
	other.prefs[prefAnnotColors] = `[{"value":"#123456","name":"一"},{"value":"#654321","name":"二"}]`
	third := flowReaderOpts(t, []byte("<html><body><p>texto</p></body></html>"), "text/html", other, nil)
	if third.pen != "#123456" {
		t.Fatalf("first palette color = %q", third.pen)
	}
}

func TestAnnotColorEditEntryInReader(t *testing.T) {
	r, _ := annotFilterReader(t)
	opened := 0
	r.opts.EditColors = func() { opened++ }
	setReaderPalette(t, r, reader.DefaultAnnotColorsCopy()[:annotToolbarShow])
	tt := ui.NewTester(r.view, 1400, 900)
	settle(tt, 6)
	if _, ok := tt.Find("更多颜色"); ok {
		t.Fatal("the arrow shows with five colors")
	}
	if err := tt.Click("当前颜色"); err != nil {
		t.Fatalf("no current color button: %v", err)
	}
	settle(tt, 2)
	if err := tt.Click("编辑颜色…"); err != nil {
		t.Fatalf("no edit item: %v", err)
	}
	settle(tt, 2)
	if opened != 1 {
		t.Fatalf("edit colors opened %d times", opened)
	}
}

func TestOpenAnnotColorSettingsPane(t *testing.T) {
	a := colorsTestApp(t)
	called := 0
	a.openSettingsFn = func() { called++ }
	a.set.pane = paneGeneral
	a.openAnnotColorSettings()
	if called != 1 || a.set.pane != paneReader {
		t.Fatalf("called %d, pane %d", called, a.set.pane)
	}
}
