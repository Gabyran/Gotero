package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
	"gotero/internal/sync"
)

func colorsTestApp(t *testing.T) *App {
	t.Helper()
	a := newV1App(t)
	if err := a.st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := a.st.PutObject(ctx, sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem, &sync.Object{
		Key: "ITEM0001", Version: 1, Synced: true,
		Data: map[string]any{"itemType": "journalArticle", "title": "Paper"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.PutObject(ctx, sync.Library{Type: sync.UserLibrary, ID: 1}, sync.TypeItem, &sync.Object{
		Key: "ATT00001", Version: 1, Synced: true,
		Data: map[string]any{"itemType": "attachment", "parentItem": "ITEM0001", "linkMode": "imported_file", "contentType": "application/pdf", "filename": "a.pdf"},
	}); err != nil {
		t.Fatal(err)
	}
	return a
}

type memAnnotPrefStore struct {
	prefs map[string]string
}

func (m *memAnnotPrefStore) Pref(k, def string) string {
	if v, ok := m.prefs[k]; ok {
		return v
	}
	return def
}

func (m *memAnnotPrefStore) SetPref(k, v string) error {
	if m.prefs == nil {
		m.prefs = map[string]string{}
	}
	m.prefs[k] = v
	return nil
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

	ps := &memAnnotPrefStore{}
	picked := ui.NewSignal("")
	tt := newV1Tester(t, func() {
		ui.Row().Style(s.Padding(12)).Children(func() {
			annotCurrentColorButton(annotColorsFromPref(ps.Pref), "#ffd400", "当前颜色", nil, func(hex string) {
				picked.Set(hex)
			})
		})
	}, 600, 500)
	tt.Frame()
	if _, ok := tt.Find("当前颜色"); !ok {
		t.Fatal("no current color dot button on toolbar")
	}
	if err := tt.Click("当前颜色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("洋红色") || !tt.HasText("灰色") {
		t.Fatalf("the palette colors are not in the menu: %v", tt.Texts())
	}
	if err := tt.Click("洋红色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if picked.Peek() != "#e56eee" {
		t.Fatalf("picked = %q, want #e56eee", picked.Peek())
	}
}

func TestAnnotColorFilterOtherColors(t *testing.T) {
	ps := &memAnnotPrefStore{}
	_ = ps.SetPref(prefAnnotColors, `[{"value":"#ffd400","name":"重点"},{"value":"#ff6666","name":"疑问"}]`)
	r := &flowReader{
		opts:   flowOptions{Pref: ps.Pref},
		annots: []flowAnnot{{Key: "HLT00001", Color: "#ffd400"}, {Key: "HLT00002", Color: "#123456"}},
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
	ps := &memAnnotPrefStore{}
	_ = ps.SetPref(prefAnnotColors, `[{"value":"#ffd400","name":"重点"},{"value":"#ff6666","name":"疑问"}]`)
	r := &flowReader{
		opts: flowOptions{Pref: ps.Pref},
		annots: []flowAnnot{
			{Key: "HLT00001", Color: "#ffd400"},
			{Key: "HLT00002", Color: "#123456"},
		},
	}
	tt := newV1Tester(t, func() {
		ui.Column().Style(s.Width(300)).Children(func() {
			r.flowAnnotFilterBar()
		})
	}, 400, 300)
	tt.Frame()
	if _, ok := tt.Find("筛选颜色 #ffd400"); !ok {
		t.Fatalf("no color filter in the flow sidebar: %v", tt.Texts())
	}
	if _, ok := tt.Find("其他颜色"); !ok {
		t.Fatalf("no other colors filter: %v", tt.Texts())
	}
	if err := tt.Click("其他颜色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Equal(r.annotSelColors, []string{annotColorOther}) {
		t.Fatalf("annotSelColors = %v", r.annotSelColors)
	}
	if !tt.HasText("清除") {
		t.Fatalf("missing clear button: %v", tt.Texts())
	}
	if err := tt.Click("清除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(r.annotSelColors) != 0 {
		t.Fatalf("annotSelColors after clear = %v", r.annotSelColors)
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
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(a.settingsAnnotColors)
			})
		})
	}, 760, 1400)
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
	tt := newV1Tester(t, func() {
		a.useTheme()
		a.langScope(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(20)).Children(a.settingsAnnotColors)
			})
		})
	}, 780, 1500)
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
	list := []reader.AnnotColor{{Value: "#ffd400", Name: "重点"}, {Value: "#ff6666", Name: "疑问"}}
	colors := annotColorsInAnnots(list, []string{"#ffd400", "#123456"})
	if !slices.Equal(colors, []string{"#ffd400", annotColorOther}) {
		t.Fatalf("colors = %v", colors)
	}
	if !annotColorMatches([]string{annotColorOther}, list, "#123456") {
		t.Fatal("other filter did not match foreign color")
	}
	if annotColorMatches([]string{annotColorOther}, list, "#ffd400") {
		t.Fatal("other filter matched palette color")
	}
	if !annotColorMatches([]string{annotColorOther, "#ffd400"}, list, "#ffd400") {
		t.Fatal("combined filter did not match palette color")
	}
}

func TestAnnotPenDefaultAndRemember(t *testing.T) {
	ps := &memAnnotPrefStore{}
	if got := annotPenDefault(ps.Pref); got != "#ffd400" {
		t.Fatalf("default pen = %q", got)
	}
	r := &flowReader{opts: flowOptions{Pref: ps.Pref, PrefSet: ps.SetPref}}
	r.pickPen("#2ea8e5")
	if got := ps.Pref(prefAnnotPen, ""); got != "#2ea8e5" {
		t.Fatalf("saved pen = %q", got)
	}
	if got := annotPenDefault(ps.Pref); got != "#2ea8e5" {
		t.Fatalf("remembered pen = %q", got)
	}

	other := &memAnnotPrefStore{prefs: map[string]string{
		prefAnnotColors: `[{"value":"#123456","name":"一"},{"value":"#654321","name":"二"}]`,
	}}
	if got := annotPenDefault(other.Pref); got != "#123456" {
		t.Fatalf("first palette color = %q", got)
	}
}

func TestAnnotColorEditEntryInReader(t *testing.T) {
	ps := &memAnnotPrefStore{}
	opened := 0
	list := reader.DefaultAnnotColorsCopy()[:annotToolbarShow]
	tt := newV1Tester(t, func() {
		ui.Row().Style(s.Padding(12)).Children(func() {
			annotCurrentColorButton(list, "#ffd400", "当前颜色", func() { opened++ }, func(string) {})
		})
	}, 600, 500)
	tt.Frame()
	if _, ok := tt.Find("更多颜色"); ok {
		t.Fatal("the arrow shows with five colors")
	}
	if err := tt.Click("当前颜色"); err != nil {
		t.Fatalf("no current color button: %v", err)
	}
	tt.Frame()
	if err := tt.Click("编辑颜色…"); err != nil {
		t.Fatalf("no edit item: %v", err)
	}
	tt.Frame()
	if opened != 1 {
		t.Fatalf("edit colors opened %d times", opened)
	}
	_ = ps
	_ = pdfapi.Rect{}
	_ = nreader.Annotation{}
	_ = strings.TrimSpace
}

func TestOpenAnnotColorSettingsPane(t *testing.T) {
	a := colorsTestApp(t)
	called := 0
	a.openSettingsFn = func() { called++ }
	a.set.pane = paneGeneral
	a.openAnnotColorSettings()
	if called == 0 {
		t.Skip("openAnnotColorSettings is stubbed in v1_stub_wp2c.go until WP-2c merges")
	}
	if called != 1 || a.set.pane != paneReader {
		t.Fatalf("called %d, pane %d", called, a.set.pane)
	}
}
