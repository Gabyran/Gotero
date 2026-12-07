package app

import (
	"bytes"
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func outlineTestDrafts() []outlineDraft {
	return []outlineDraft{
		{Title: "Uno", Page: "1", Depth: 0},
		{Title: "Uno a", Page: "2", Depth: 1},
		{Title: "Uno a i", Page: "3", Depth: 2},
		{Title: "Dos", Page: "4", Depth: 0},
		{Title: "Tres", Page: "5", Depth: 1},
	}
}

func TestOutlineDraftNormalize(t *testing.T) {
	ds := []outlineDraft{
		{Title: "a", Page: "1", Depth: 3},
		{Title: "b", Page: "2", Depth: 9},
		{Title: "c", Page: "3", Depth: 5},
		{Title: "d", Page: "4", Depth: -2},
	}
	normalizeOutlineDrafts(ds)
	want := []int{0, 1, 2, 0}
	for i, d := range ds {
		if d.Depth != want[i] {
			t.Fatalf("depth %d = %d, want %d (%+v)", i, d.Depth, want[i], ds)
		}
	}
	normalizeOutlineDrafts(nil)
}

func TestOutlineDraftIndentOutdentSubtree(t *testing.T) {
	ds := outlineTestDrafts()
	if outlineDraftIndent(ds, 0) {
		t.Fatal("first row indented")
	}
	if outlineDraftIndent(ds, 1) {
		t.Fatal("row deeper than the one before it indented")
	}
	if !outlineDraftIndent(ds, 3) {
		t.Fatal("indent row 3 rejected")
	}
	if ds[3].Depth != 1 || ds[4].Depth != 2 {
		t.Fatalf("subtree not indented: %+v", ds)
	}
	if outlineDraftIndent(ds, 4) {
		t.Fatal("subtree row indented away from its parent")
	}
	if !outlineDraftOutdent(ds, 3) {
		t.Fatal("outdent row 3 rejected")
	}
	if ds[3].Depth != 0 || ds[4].Depth != 1 {
		t.Fatalf("subtree not outdented: %+v", ds)
	}
	if outlineDraftOutdent(ds, 0) {
		t.Fatal("first row outdented")
	}
}

func TestOutlineDraftRemoveKeepsChildren(t *testing.T) {
	ds := outlineTestDrafts()
	ds, sel := outlineDraftRemove(ds, 0)
	if len(ds) != 4 {
		t.Fatalf("len = %d", len(ds))
	}
	if ds[0].Title != "Uno a" || ds[1].Title != "Uno a i" || ds[2].Title != "Dos" {
		t.Fatalf("children not kept: %+v", ds)
	}
	if ds[0].Depth != 0 || ds[1].Depth != 1 {
		t.Fatalf("children not normalized: %+v", ds)
	}
	if sel != 0 {
		t.Fatalf("sel = %d, want 0", sel)
	}
	ds, sel = outlineDraftRemove(ds, 3)
	if len(ds) != 3 || sel != 2 {
		t.Fatalf("last row removal: len %d sel %d", len(ds), sel)
	}
	ds, sel = outlineDraftRemove(nil, 0)
	if len(ds) != 0 || sel != -1 {
		t.Fatalf("empty removal: len %d sel %d", len(ds), sel)
	}
}

func TestOutlineDraftMoveSubtree(t *testing.T) {
	ds := outlineTestDrafts()
	moved, sel, ok := outlineDraftMove(ds, 3, 0)
	if !ok {
		t.Fatal("move rejected")
	}
	if moved[0].Title != "Dos" || moved[0].Depth != 0 || sel != 0 {
		t.Fatalf("order = %+v sel %d", moved, sel)
	}
	moved, sel, ok = outlineDraftMove(ds, 0, 4)
	if !ok {
		t.Fatal("move of a subtree rejected")
	}
	titles := []string{"Dos", "Uno", "Uno a", "Uno a i", "Tres"}
	for i, want := range titles {
		if moved[i].Title != want {
			t.Fatalf("order = %+v", moved)
		}
	}
	if sel != 1 {
		t.Fatalf("sel = %d", sel)
	}
	if moved[0].Depth != 0 || moved[1].Depth != 1 || moved[2].Depth != 2 || moved[3].Depth != 3 {
		t.Fatalf("subtree depths not shifted: %+v", moved)
	}
	if _, _, ok := outlineDraftMove(ds, 1, 2); ok {
		t.Fatal("moved into own subtree")
	}
	if _, _, ok := outlineDraftMove(ds, 1, 1); ok {
		t.Fatal("moved onto itself")
	}
	if _, _, ok := outlineDraftMove(ds, 0, 99); ok {
		t.Fatal("moved out of range")
	}
	moved, _, ok = outlineDraftMove(ds, 4, 0)
	if !ok {
		t.Fatal("move to top rejected")
	}
	if moved[0].Title != "Tres" || moved[0].Depth != 0 {
		t.Fatalf("moved row depth = %+v", moved[0])
	}
}

func TestOutlineDraftIssue(t *testing.T) {
	ds := []outlineDraft{
		{Title: "Uno", Page: "1", Depth: 0},
		{Title: "Dos", Page: "99", Depth: 0},
		{Title: "  ", Page: "3", Depth: 0},
	}
	n, msg := outlineDraftIssue(ds, 12)
	if n != 2 || msg != "第 2 条页码超出范围（共 12 页）" {
		t.Fatalf("issue = %d %q", n, msg)
	}
	ds[1].Page = "0"
	if _, msg := outlineDraftIssue(ds, 12); msg != "第 2 条页码超出范围（共 12 页）" {
		t.Fatalf("zero page msg = %q", msg)
	}
	ds[1].Page = "2"
	if _, msg := outlineDraftIssue(ds, 12); msg != "第 3 条标题是空的" {
		t.Fatalf("empty title msg = %q", msg)
	}
	ds[2].Title = "Tres"
	if n, msg := outlineDraftIssue(ds, 12); n != 0 || msg != "" {
		t.Fatalf("valid issue = %d %q", n, msg)
	}
	ds = append(ds,
		outlineDraft{Title: "Sitio", Page: "网址", URL: "https://www.zotero.org", Depth: 0},
		outlineDraft{Title: "Sin destino", Page: "-", NoDest: true, Depth: 0},
	)
	if n, msg := outlineDraftIssue(ds, 12); n != 0 || msg != "" {
		t.Fatalf("url row failed validation = %d %q", n, msg)
	}
	ds = append(ds, outlineDraft{Title: "Mal", Page: "99", Depth: 0})
	if n, msg := outlineDraftIssue(ds, 12); n != 6 || msg != "第 6 条页码超出范围（共 12 页）" {
		t.Fatalf("issue after url rows = %d %q", n, msg)
	}
}

func TestOutlineDraftItemsRoundTrip(t *testing.T) {
	rect := [4]float64{10, 700, 10, 700}
	items := []pdfapi.OutlineItem{
		{Title: "Uno", Page: 0, Depth: 0, Rect: rect},
		{Title: "Dos", Page: 4, Depth: 1, Rect: rect},
		{Title: "Sitio", Page: -1, Depth: 1, URL: "https://www.zotero.org"},
		{Title: "Sin destino", Page: -1, Depth: 1},
	}
	ds := outlineDraftsFromItems(items)
	if ds[0].Page != "1" || ds[1].Page != "5" || ds[1].Depth != 1 {
		t.Fatalf("drafts = %+v", ds)
	}
	if ds[0].Rect != rect || ds[0].origPage != "1" || !ds[0].hasPage() {
		t.Fatalf("page row = %+v", ds[0])
	}
	if ds[2].Page != "网址" || ds[2].URL != "https://www.zotero.org" || ds[2].hasPage() {
		t.Fatalf("url row = %+v", ds[2])
	}
	if ds[3].Page != "-" || !ds[3].NoDest || ds[3].hasPage() {
		t.Fatalf("no dest row = %+v", ds[3])
	}
	back := outlineDraftItems(ds)
	if !reflect.DeepEqual(back, items) {
		t.Fatalf("items = %+v, want %+v", back, items)
	}
}

func outlineEditableReader(t *testing.T, rect [4]float64) (*nativeReader, *ui.Tester) {
	t.Helper()
	r, _ := demoNative(t, 12)
	r.doc = &outlineEditableDoc{Document: r.doc, items: []pdfapi.OutlineItem{
		{Title: "Uno", Page: 0, Depth: 0, Rect: rect},
		{Title: "Sitio", Page: -1, Depth: 1, URL: "https://www.zotero.org"},
		{Title: "Sin destino", Page: -1, Depth: 1},
		{Title: "Dos", Page: 3, Depth: 0, Rect: rect},
	}}
	tt := newV1Tester(t, r.view, 1400, 900)
	settle(tt, 6)
	return r, tt
}

func TestOutlineEditLoadsEditableOutline(t *testing.T) {
	rect := [4]float64{10, 700, 10, 700}
	r, tt := outlineEditableReader(t, rect)
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 4)
	if len(r.outlineEdit.drafts) != 4 {
		t.Fatalf("drafts = %+v", r.outlineEdit.drafts)
	}
	if r.outlineEdit.drafts[0].Rect != rect {
		t.Fatalf("rect dropped: %+v", r.outlineEdit.drafts[0])
	}
	if r.outlineEdit.drafts[1].Page != "网址" || r.outlineEdit.drafts[1].URL != "https://www.zotero.org" {
		t.Fatalf("url row = %+v", r.outlineEdit.drafts[1])
	}
	if r.outlineEdit.drafts[2].Page != "-" || !r.outlineEdit.drafts[2].NoDest {
		t.Fatalf("no dest row = %+v", r.outlineEdit.drafts[2])
	}
	if !tt.HasText("网址") || !tt.HasText("-") {
		t.Fatalf("page column missing: %v", tt.Texts())
	}
	if !tt.HasText("共 4 条") {
		t.Fatalf("count missing: %v", tt.Texts())
	}
	if err := tt.Click("目录第 2 条 Sitio"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !tt.HasText("这条是网址，没有对应页面") {
		t.Fatalf("url preview text missing: %v", tt.Texts())
	}
	before := r.outlineEdit.drafts[1].Page
	r.setOutlinePreviewPage()
	r.changed()
	if r.outlineEdit.drafts[1].Page != before {
		t.Fatalf("url row page changed: %+v", r.outlineEdit.drafts[1])
	}
	if err := tt.Click("目录第 3 条 Sin destino"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !tt.HasText("这条没有跳转位置") {
		t.Fatalf("no dest preview text missing: %v", tt.Texts())
	}
	if err := tt.Click("目录第 1 条 Uno"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !tt.HasText("第 1 页 · 印刷页码 1") {
		t.Fatalf("page preview text missing: %v", tt.Texts())
	}
}

func TestOutlineEditTypingPageClearsRect(t *testing.T) {
	rect := [4]float64{10, 700, 10, 700}
	r, tt := outlineEditableReader(t, rect)
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 4)
	if err := tt.Click("PDF 页码"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Type("9")
	settle(tt, 3)
	if r.outlineEdit.drafts[0].Page == "1" {
		t.Fatalf("page not typed: %+v", r.outlineEdit.drafts[0])
	}
	if r.outlineEdit.drafts[0].Rect != [4]float64{} {
		t.Fatalf("rect kept after a page edit: %+v", r.outlineEdit.drafts[0])
	}
	if r.outlineEdit.drafts[3].Rect != rect {
		t.Fatalf("other rows touched: %+v", r.outlineEdit.drafts[3])
	}
	if err := tt.Click("目录第 4 条 Dos"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	row, ok := tt.Find("目录第 4 条 Dos")
	if !ok {
		t.Fatalf("row missing: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: row.X + 200, Y: row.Y + row.H/2})
	settle(tt, 2)
	tt.Type("x")
	settle(tt, 3)
	if r.outlineEdit.drafts[3].Title == "Dos" {
		t.Fatalf("title not typed: %+v", r.outlineEdit.drafts[3])
	}
	if r.outlineEdit.drafts[3].Rect != rect {
		t.Fatalf("title edit cleared the rect: %+v", r.outlineEdit.drafts[3])
	}
}

func outlineWriteFile(t *testing.T, path string, items []pdfapi.OutlineItem) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	ed, ok := doc.(pdfapi.OutlineEditor)
	if !ok {
		doc.Close()
		f.Close()
		t.Fatal("engine document is not an outline editor")
	}
	out, err := ed.WriteOutline(context.Background(), items)
	doc.Close()
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func editableOutlineOfFile(t *testing.T, path string) []pdfapi.OutlineItem {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	ed, ok := doc.(interface {
		EditableOutline(context.Context) ([]pdfapi.OutlineItem, error)
	})
	if !ok {
		t.Fatal("engine document has no EditableOutline")
	}
	items, err := ed.EditableOutline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func outlineSaveReader(t *testing.T) (*nativeReader, *ui.Tester, string, []pdfapi.OutlineItem) {
	t.Helper()
	_, r, tt, path := pageEditReader(t, "en.pdf")
	size, err := r.doc.Size(0)
	if err != nil {
		t.Fatal(err)
	}
	rect := [4]float64{60, float64(size.H) - 80, 60, float64(size.H) - 80}
	rect2 := [4]float64{30, float64(size.H) - 200, 30, float64(size.H) - 200}
	items := []pdfapi.OutlineItem{
		{Title: "Uno", Page: 0, Depth: 0, Rect: rect},
		{Title: "Sitio", Page: -1, Depth: 1, URL: "https://www.zotero.org"},
		{Title: "Dos", Page: 2, Depth: 0, Rect: rect2},
	}
	outlineWriteFile(t, path, items)
	if err := r.reopenDocument(); err != nil {
		t.Fatal(err)
	}
	return r, tt, path, items
}

func TestOutlineEditSaveKeepsRectAndURL(t *testing.T) {
	r, tt, path, items := outlineSaveReader(t)
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 3)
	if r.outlineEdit.drafts[1].URL != "https://www.zotero.org" {
		t.Fatalf("url not loaded: %+v", r.outlineEdit.drafts[1])
	}
	r.outlineEdit.drafts[0].Title = "Uno editado"
	r.writeOutline()
	r.changed()
	if r.outlineEdit.err != "" {
		t.Fatalf("save error: %s", r.outlineEdit.err)
	}
	want := []pdfapi.OutlineItem{
		{Title: "Uno editado", Page: 0, Depth: 0, Rect: items[0].Rect},
		{Title: "Sitio", Page: -1, Depth: 1, URL: "https://www.zotero.org"},
		{Title: "Dos", Page: 2, Depth: 0, Rect: items[2].Rect},
	}
	got := editableOutlineOfFile(t, path)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("outline = %+v, want %+v", got, want)
	}
	if len(r.outline) != 2 || r.outline[0].Title != "Uno editado" || r.outline[1].Title != "Dos" {
		t.Fatalf("sidebar outline = %+v", r.outline)
	}
}

func TestOutlineEditSavePageChangeDropsRect(t *testing.T) {
	r, tt, path, items := outlineSaveReader(t)
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 3)
	outlineDraftSetPage(&r.outlineEdit.drafts[0], "4")
	r.writeOutline()
	r.changed()
	if r.outlineEdit.err != "" {
		t.Fatalf("save error: %s", r.outlineEdit.err)
	}
	got := editableOutlineOfFile(t, path)
	if len(got) != 3 || got[0].Page != 3 {
		t.Fatalf("outline = %+v", got)
	}
	if got[0].Rect == items[0].Rect {
		t.Fatalf("rect kept after a page change: %+v", got[0])
	}
	if got[0].Rect[0] != got[0].Rect[2] || got[0].Rect[1] != got[0].Rect[3] {
		t.Fatalf("rect is not a whole page jump: %+v", got[0])
	}
	if got[2].Rect != items[2].Rect {
		t.Fatalf("other row rect lost: %+v", got[2])
	}
}

func TestOutlineDraftSetPage(t *testing.T) {
	rect := [4]float64{10, 700, 10, 700}
	d := outlineDraft{Title: "Uno", Page: "1", origPage: "1", Rect: rect}
	d.Title = "Otro"
	if d.Rect != rect {
		t.Fatalf("title change cleared the rect: %+v", d)
	}
	outlineDraftSetPage(&d, "3")
	if d.Rect != [4]float64{} {
		t.Fatalf("page change kept the rect: %+v", d)
	}
	outlineDraftSetPage(&d, "1")
	if d.Rect != [4]float64{} {
		t.Fatalf("page back to the original restored the rect: %+v", d)
	}
}

func TestOutlinePrintedPageRoman(t *testing.T) {
	cases := map[int]string{-7: "vii", -4: "iv", 23: "23", 0: "-"}
	for in, want := range cases {
		if got := outlinePrintedPage(in); got != want {
			t.Fatalf("printed %d = %q, want %q", in, got, want)
		}
	}
}

func TestOutlineTOCLinesGrouping(t *testing.T) {
	quads := []pdfapi.Quad{
		{Text: "Prefacio", Rects: []pdfapi.Rect{{X0: 10, Y0: 100, X1: 60, Y1: 110}}},
		{Text: "vii", Rects: []pdfapi.Rect{{X0: 200, Y0: 101, X1: 210, Y1: 111}}},
		{Text: "Capitulo", Rects: []pdfapi.Rect{{X0: 10, Y0: 130, X1: 70, Y1: 140}}},
		{Text: "1", Rects: []pdfapi.Rect{{X0: 200, Y0: 131, X1: 205, Y1: 141}}},
		{Text: "Sin rect", Rects: nil},
	}
	lines := outlineTOCLines(quads)
	if len(lines) != 2 || lines[0] != "Prefacio vii" || lines[1] != "Capitulo 1" {
		t.Fatalf("lines = %#v", lines)
	}
}

type outlineHalfRow struct {
	pdfapi.Document
}

func (d outlineHalfRow) Outline(ctx context.Context) ([]pdfapi.OutlineItem, error) {
	return nil, nil
}

func outlineDialogReader(t *testing.T) (*nativeReader, *ui.Tester) {
	t.Helper()
	r, _ := demoNative(t, 12)
	r.sideOpen, r.sideTab = true, 0
	tt := newV1Tester(t, r.view, 1400, 900)
	settle(tt, 6)
	return r, tt
}

func TestOutlineEditDialogLayout(t *testing.T) {
	r, tt := outlineDialogReader(t)
	if err := tt.Click("编辑目录"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if !r.outlineEdit.open || r.outlineEdit.tab != 0 {
		t.Fatalf("dialog not open on manual: %+v", r.outlineEdit)
	}
	for _, want := range []string{
		"编辑目录", "手动", "按字号生成", "从印刷目录",
		"新增", "降一级", "升一级", "删除", "共 6 条", "标题", "PDF 页",
		"设为这条目录的页码", "第 1 页 · 印刷页码 1",
		"Tab 降一级，Shift+Tab 升一级，拖动换位置。保存会替换原 PDF，批注不受影响。",
		"取消", "保存目录",
	} {
		if !tt.HasText(want) {
			t.Fatalf("%q missing: %v", want, tt.Texts())
		}
	}
}

func TestOutlineEditTabs(t *testing.T) {
	r, tt := outlineDialogReader(t)
	if err := tt.Click("编辑目录"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if err := tt.Click("按字号生成"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.outlineEdit.tab != 1 {
		t.Fatalf("tab = %d", r.outlineEdit.tab)
	}
	for _, want := range []string{"重新检测", "已选 0 条，会替换当前的目录", "用这份，继续改"} {
		if !tt.HasText(want) {
			t.Fatalf("%q missing: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("从印刷目录"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.outlineEdit.tab != 2 {
		t.Fatalf("tab = %d", r.outlineEdit.tab)
	}
	for _, want := range []string{"目录在第", "起始页", "结束页", "读取", "页码偏移", "印刷目录文字", "生成结果", "印刷页", "PDF 页", "共 0 条，会替换当前的目录"} {
		if !tt.HasText(want) {
			t.Fatalf("%q missing: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("手动"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.outlineEdit.tab != 0 || !tt.HasText("共 6 条") {
		t.Fatalf("back to manual: tab %d texts %v", r.outlineEdit.tab, tt.Texts())
	}
}

func TestOutlineEditAddDeleteValidateCancel(t *testing.T) {
	r, tt := outlineDialogReader(t)
	if err := tt.Click("编辑目录"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 4)
	if err := tt.Click("新增"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if len(r.outlineEdit.drafts) != 7 {
		t.Fatalf("drafts = %d", len(r.outlineEdit.drafts))
	}
	if r.outlineEdit.sel != 3 {
		t.Fatalf("sel = %d", r.outlineEdit.sel)
	}
	added := r.outlineEdit.drafts[3]
	if added.Title != "新条目" || added.Page != "1" || added.Depth != 0 {
		t.Fatalf("added = %+v", added)
	}
	if !tt.HasText("共 7 条") {
		t.Fatalf("count not refreshed: %v", tt.Texts())
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if len(r.outlineEdit.drafts) != 6 || r.outlineEdit.sel != 3 {
		t.Fatalf("after delete drafts %d sel %d", len(r.outlineEdit.drafts), r.outlineEdit.sel)
	}
	r.outlineEdit.drafts[0].Page = "99"
	r.changed()
	settle(tt, 3)
	if !tt.HasText("第 1 条页码超出范围（共 12 页）") {
		t.Fatalf("page hint missing: %v", tt.Texts())
	}
	if err := tt.Click("保存目录"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.outlineEdit.err != "" {
		t.Fatalf("save attempted with a bad page: %q", r.outlineEdit.err)
	}
	if !r.outlineEdit.open {
		t.Fatal("dialog closed with a bad page")
	}
	r.outlineEdit.drafts[0].Page = "1"
	r.outlineEdit.drafts[0].Title = "   "
	r.changed()
	settle(tt, 3)
	if !tt.HasText("第 1 条标题是空的") {
		t.Fatalf("title hint missing: %v", tt.Texts())
	}
	r.outlineEdit.drafts[0].Title = "Cambiado"
	r.changed()
	settle(tt, 2)
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.outlineEdit.open {
		t.Fatal("dialog stayed open after cancel")
	}
	if len(r.outline) != 6 || r.outline[0].Title != "Native PDF rendering" {
		t.Fatalf("outline changed after cancel: %+v", r.outline)
	}
}

func TestOutlineEditReadOnlyHidesEntryPoints(t *testing.T) {
	r, _ := demoNative(t, 12)
	r.sideOpen, r.sideTab = true, 0
	r.opts.ReadOnly = true
	tt := newV1Tester(t, r.view, 1400, 900)
	settle(tt, 6)
	if tt.HasText("编辑目录") {
		t.Fatalf("edit button shown in read only: %v", tt.Texts())
	}
	r.outline = nil
	r.changed()
	settle(tt, 3)
	if !tt.HasText("这份文档没有目录") {
		t.Fatalf("empty state missing: %v", tt.Texts())
	}
	if tt.HasText("生成目录") {
		t.Fatalf("generate button shown in read only: %v", tt.Texts())
	}
}

func TestOutlineEditEmptyStateOpensFontTab(t *testing.T) {
	doc, err := pdfapi.Demo{Pages: 12}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	r := newNativeReader(outlineHalfRow{doc}, nativeOptions{
		Key:         "ATT00001",
		Title:       "demo.pdf",
		Store:       reader.NewMemoryAnnotations(),
		SharedLimit: true,
	})
	t.Cleanup(r.close)
	r.sideOpen, r.sideTab = true, 0
	tt := newV1Tester(t, r.view, 1400, 900)
	settle(tt, 6)
	if !tt.HasText("这份文档没有目录") {
		t.Fatalf("empty state missing: %v", tt.Texts())
	}
	if err := tt.Click("生成目录"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if !r.outlineEdit.open || r.outlineEdit.tab != 1 {
		t.Fatalf("dialog not on the font tab: %+v", r.outlineEdit)
	}
}

type outlineEditableDoc struct {
	pdfapi.Document
	items []pdfapi.OutlineItem
}

func (d *outlineEditableDoc) EditableOutline(ctx context.Context) ([]pdfapi.OutlineItem, error) {
	return d.items, nil
}

type outlineFakeDoc struct {
	pdfapi.Document
	toc       []pdfapi.OutlineItem
	found     []pdfapi.OutlineItem
	offset    int
	gotOffset *int
}

func (d *outlineFakeDoc) OutlineFromTOC(ctx context.Context, lines []string, offset *int) ([]pdfapi.OutlineItem, int, error) {
	d.gotOffset = offset
	off := d.offset
	if offset != nil {
		off = *offset
	}
	return d.toc, off, nil
}

func (d *outlineFakeDoc) DetectOutline(ctx context.Context) ([]pdfapi.OutlineItem, error) {
	return d.found, nil
}

func (d *outlineFakeDoc) WriteOutline(ctx context.Context, items []pdfapi.OutlineItem) ([]byte, error) {
	return []byte("outline"), nil
}

func TestOutlineEditTOCOffset(t *testing.T) {
	r, _ := demoNative(t, 12)
	fake := &outlineFakeDoc{
		Document: r.doc,
		toc: []pdfapi.OutlineItem{
			{Title: "Prefacio", Page: 6, Depth: 0},
			{Title: "Uno", Page: 8, Depth: 0},
		},
		offset: 8,
	}
	r.doc = fake
	r.openOutlineEdit(2)
	tt := newV1Tester(t, r.view, 1400, 900)
	settle(tt, 4)
	r.outlineEdit.tocText = "Prefacio .... vii\nUno .... 1"
	r.runOutlineTOC()
	r.changed()
	if fake.gotOffset != nil {
		t.Fatalf("auto offset passed %d", *fake.gotOffset)
	}
	if r.outlineEdit.offset != "+8" {
		t.Fatalf("offset = %q", r.outlineEdit.offset)
	}
	if !strings.Contains(r.outlineEdit.tocAuto, "印刷第 1 页是 PDF 第 9 页") {
		t.Fatalf("auto hint = %q", r.outlineEdit.tocAuto)
	}
	if len(r.outlineEdit.tocResult) != 2 {
		t.Fatalf("result = %+v", r.outlineEdit.tocResult)
	}
	r.outlineEdit.offsetTouched = true
	r.outlineEdit.offset = "-3"
	r.runOutlineTOC()
	r.changed()
	if fake.gotOffset == nil || *fake.gotOffset != -3 {
		t.Fatalf("touched offset not passed: %v", fake.gotOffset)
	}
}

func TestOutlineEditTOCDebounce(t *testing.T) {
	r, _ := demoNative(t, 12)
	fake := &outlineFakeDoc{Document: r.doc, offset: 2}
	r.doc = fake
	r.openOutlineEdit(2)
	tt := newV1Tester(t, r.view, 1400, 900)
	settle(tt, 4)
	r.outlineEdit.tocDirty = true
	r.outlineEdit.tocDue = r.outlineNow().Add(time.Hour)
	r.changed()
	settle(tt, 2)
	if !r.outlineEdit.tocDirty {
		t.Fatal("recomputed before the debounce")
	}
	r.outlineEdit.tocDue = r.outlineNow().Add(-time.Second)
	r.changed()
	settle(tt, 3)
	if r.outlineEdit.tocDirty {
		t.Fatal("debounce never fired")
	}
	if r.outlineEdit.offset != "+2" {
		t.Fatalf("offset = %q", r.outlineEdit.offset)
	}
}

func TestOutlineEditReadTOCPages(t *testing.T) {
	r, _ := demoNative(t, 12)
	r.openOutlineEdit(2)
	tt := newV1Tester(t, r.view, 1400, 900)
	settle(tt, 4)
	r.outlineEdit.from, r.outlineEdit.to = "1", "1"
	r.readOutlineTOC()
	r.changed()
	if strings.TrimSpace(r.outlineEdit.tocText) == "" {
		t.Fatalf("no text read: %q", r.outlineEdit.tocNote)
	}
	r.outlineEdit.from, r.outlineEdit.to = "99", "99"
	r.readOutlineTOC()
	r.changed()
	if r.outlineEdit.tocNote != "这几页没有文字，可能是扫描件。先识别文字，或者自己把目录粘贴进来" {
		t.Fatalf("empty read note = %q", r.outlineEdit.tocNote)
	}
}

func outlineOfFile(t *testing.T, path string) []pdfapi.OutlineItem {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfengine.Engine{}.Open(context.Background(), f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	items, err := doc.Outline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestOutlineEditSaveWritesOutline(t *testing.T) {
	_, r, _, path := pageEditReader(t, "en.pdf")
	r.outlineEdit.open = true
	r.outlineEdit.drafts = []outlineDraft{
		{Title: "Primero", Page: "2", Depth: 0},
		{Title: "Segundo", Page: "3", Depth: 1},
	}
	r.writeOutline()
	r.changed()
	if r.outlineEdit.open {
		t.Fatalf("dialog stayed open: %q", r.outlineEdit.err)
	}
	if r.outlineEdit.err != "" {
		t.Fatalf("save error: %s", r.outlineEdit.err)
	}
	if !strings.Contains(r.status, "已保存目录，共 2 条") {
		t.Fatalf("status = %q", r.status)
	}
	items := outlineOfFile(t, path)
	if len(items) != 2 {
		t.Fatalf("outline = %+v", items)
	}
	if items[0].Title != "Primero" || items[0].Page != 1 || items[0].Depth != 0 {
		t.Fatalf("first = %+v", items[0])
	}
	if items[1].Title != "Segundo" || items[1].Page != 2 || items[1].Depth != 1 {
		t.Fatalf("second = %+v", items[1])
	}
	if len(r.outline) != 2 || r.outline[0].Title != "Primero" {
		t.Fatalf("reader outline not reloaded: %+v", r.outline)
	}
}

func TestOutlineEditPreview(t *testing.T) {
	r, tt := outlineDialogReader(t)
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 4)
	if !tt.HasText("第 1 页 · 印刷页码 1") {
		t.Fatalf("preview label missing: %v", tt.Texts())
	}
	r.stepOutlinePreview(1)
	r.stepOutlinePreview(1)
	r.changed()
	settle(tt, 2)
	if r.outlineEdit.preview != 2 || !tt.HasText("第 3 页 · 印刷页码 3") {
		t.Fatalf("preview = %d texts %v", r.outlineEdit.preview, tt.Texts())
	}
	r.stepOutlinePreview(-1)
	r.changed()
	settle(tt, 2)
	if r.outlineEdit.preview != 1 {
		t.Fatalf("preview = %d", r.outlineEdit.preview)
	}
	if r.outlineEdit.drafts[0].Page != "1" {
		t.Fatalf("preview changed the draft: %+v", r.outlineEdit.drafts[0])
	}
	if err := tt.Click("设为这条目录的页码"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if r.outlineEdit.drafts[0].Page != "2" {
		t.Fatalf("draft page = %q", r.outlineEdit.drafts[0].Page)
	}
	r.outlineEdit.drafts[0].Page = "nada"
	r.changed()
	if err := tt.Click("目录第 4 条 Annotations"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	if err := tt.Click("目录第 1 条 Native PDF rendering"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.outlineEdit.preview != -1 || !tt.HasText("页码无效") {
		t.Fatalf("invalid preview = %d texts %v", r.outlineEdit.preview, tt.Texts())
	}
}

func TestOutlineEditTabShortcuts(t *testing.T) {
	r, tt := outlineDialogReader(t)
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 4)
	if err := tt.Click("目录第 4 条 Annotations"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.outlineEdit.sel != 3 {
		t.Fatalf("sel = %d", r.outlineEdit.sel)
	}
	if err := tt.Click("PDF 页码"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 2)
	tt.Key(0, ui.KeyTab)
	settle(tt, 3)
	if r.outlineEdit.drafts[3].Depth != 1 || r.outlineEdit.drafts[4].Depth != 2 {
		t.Fatalf("tab did not indent: %+v", r.outlineEdit.drafts)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	settle(tt, 3)
	if r.outlineEdit.drafts[3].Depth != 0 || r.outlineEdit.drafts[4].Depth != 1 {
		t.Fatalf("shift tab did not outdent: %+v", r.outlineEdit.drafts)
	}
	row, ok := tt.Find("目录第 4 条 Annotations")
	if !ok {
		t.Fatalf("row missing: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: row.X + 200, Y: row.Y + row.H/2})
	settle(tt, 2)
	tt.Key(0, ui.KeyTab)
	settle(tt, 3)
	if r.outlineEdit.drafts[3].Depth != 1 {
		t.Fatalf("tab on the title input did not indent: %+v", r.outlineEdit.drafts)
	}
}

func outlineDragRow(tt *ui.Tester, t *testing.T, from, to string) {
	t.Helper()
	src, ok := tt.Find(from)
	if !ok {
		t.Fatalf("%q not found: %v", from, tt.Texts())
	}
	dst, ok := tt.Find(to)
	if !ok {
		t.Fatalf("%q not found", to)
	}
	tt.Press(ui.Point{X: src.X + 8, Y: src.Y + src.H/2}, 0)
	tt.Frame()
	tt.MoveTo(ui.Point{X: dst.X + 8, Y: dst.Y + dst.H/2})
	tt.Frame()
	tt.MoveTo(ui.Point{X: dst.X + 8, Y: dst.Y + dst.H/2 + 2})
	tt.Release(ui.Point{X: dst.X + 8, Y: dst.Y + dst.H/2 + 2})
	settle(tt, 3)
}

func TestOutlineEditDragRow(t *testing.T) {
	r, tt := outlineDialogReader(t)
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 4)
	outlineDragRow(tt, t, "目录第 6 条 Measurements", "目录第 1 条 Native PDF rendering")
	if len(r.outlineEdit.drafts) != 6 {
		t.Fatalf("drafts = %+v", r.outlineEdit.drafts)
	}
	if r.outlineEdit.drafts[0].Title != "Measurements" || r.outlineEdit.drafts[0].Depth != 0 {
		t.Fatalf("drop did not move the row: %+v", r.outlineEdit.drafts)
	}
	if r.outlineEdit.sel != 0 {
		t.Fatalf("sel = %d", r.outlineEdit.sel)
	}
}

func TestOutlineEditDragSubtree(t *testing.T) {
	r, tt := outlineDialogReader(t)
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 4)
	outlineDragRow(tt, t, "目录第 1 条 Native PDF rendering", "目录第 5 条 Sort order and Zotero")
	want := []string{"Annotations", "Native PDF rendering", "Rendering off the main thread", "Tiles and budget", "Sort order and Zotero", "Measurements"}
	depths := []int{0, 1, 2, 2, 1, 0}
	for i, title := range want {
		if r.outlineEdit.drafts[i].Title != title || r.outlineEdit.drafts[i].Depth != depths[i] {
			t.Fatalf("row %d = %+v, want %s/%d: %+v", i, r.outlineEdit.drafts[i], title, depths[i], r.outlineEdit.drafts)
		}
	}
}

func TestOutlineEditDragIntoSubtreeIgnored(t *testing.T) {
	r, tt := outlineDialogReader(t)
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 4)
	before := append([]outlineDraft(nil), r.outlineEdit.drafts...)
	outlineDragRow(tt, t, "目录第 1 条 Native PDF rendering", "目录第 2 条 Rendering off the main thread")
	if len(r.outlineEdit.drafts) != len(before) {
		t.Fatalf("drafts = %+v", r.outlineEdit.drafts)
	}
	for i := range before {
		if r.outlineEdit.drafts[i] != before[i] {
			t.Fatalf("row %d changed: %+v", i, r.outlineEdit.drafts)
		}
	}
}

func TestOutlineEditCancelWritesNothing(t *testing.T) {
	_, r, tt, path := pageEditReader(t, "en.pdf")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r.openOutlineEdit(0)
	r.changed()
	settle(tt, 4)
	r.outlineEdit.drafts[0].Title = "Cambiado"
	r.outlineEdit.drafts[0].Page = "2"
	r.changed()
	if err := tt.Click("新增"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	settle(tt, 3)
	if r.outlineEdit.open {
		t.Fatal("dialog stayed open")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("file changed after cancel")
	}
	if r.outline[0].Title == "Cambiado" {
		t.Fatalf("reader outline changed: %+v", r.outline)
	}
}
