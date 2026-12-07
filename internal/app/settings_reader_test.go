//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func readerPrefsNative(t *testing.T, a *App) (*nativeReader, *reader.MemoryAnnotations, *ui.Tester) {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: 6, Title: "Native PDF rendering"}.Open(context.Background(), nil, 0)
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
		Pref:        a.st.Pref,
		PrefSet:     a.st.SetPref,
	})
	t.Cleanup(r.close)
	tt := ui.NewTester(r.view, 1240, 900)
	settle(tt, 10)
	return r, st, tt
}
func TestReaderTabTitlePreference(t *testing.T) {
	a, _ := freshApp(t)
	id, _ := linkedAttachment(t, a, "libro.pdf", "application/pdf")
	key, err := a.st.ItemKey(id)
	if err != nil {
		t.Fatal(err)
	}
	if got := a.tabTitle(id, key); got != "Cuaderno de formatos - Ensayo - 2001" {
		t.Fatalf("tab title = %q", got)
	}
	if err := a.st.SetPref(prefReaderTabTitle, "creatorYearTitle"); err != nil {
		t.Fatal(err)
	}
	if got := a.tabTitle(id, key); got != "Ensayo - 2001 - Cuaderno de formatos" {
		t.Fatalf("tab title = %q", got)
	}
	if err := a.st.SetPref(prefReaderTabTitle, "filename"); err != nil {
		t.Fatal(err)
	}
	if got := a.tabTitle(id, key); got != "libro.pdf" {
		t.Fatalf("tab title = %q", got)
	}

	a.readerTabsState.list = []*readerTab{{att: id, key: key, title: "viejo"}}
	a.st.SetPref(prefReaderTabTitle, "titleCreatorYear")
	a.refreshReaderTabTitles()
	if got := a.readerTabsState.list[0].title; got != "Cuaderno de formatos - Ensayo - 2001" {
		t.Fatalf("open tab title = %q", got)
	}
}

func TestTextSelectionAnnotationModeChangesAnnotationType(t *testing.T) {
	a := prefsTestApp(t)
	r, st, tt := readerPrefsNative(t, a)
	if err := a.st.SetPref(prefReaderTextAnnotMode, "underline"); err != nil {
		t.Fatal(err)
	}
	selectDemoText(t, r, tt)
	if err := tt.Click("选区颜色 #ff6666"); err != nil {
		t.Fatal(err)
	}
	list, err := st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 1 {
		t.Fatalf("annotations %d %v", len(list), err)
	}
	if list[0].Data.AnnotationType != nreader.TypeUnderline {
		t.Fatalf("annotation type = %q", list[0].Data.AnnotationType)
	}
	if err := a.st.SetPref(prefReaderTextAnnotMode, "highlight"); err != nil {
		t.Fatal(err)
	}
	selectDemoText(t, r, tt)
	if err := tt.Click("选区颜色 #ff6666"); err != nil {
		t.Fatal(err)
	}
	list, err = st.Annotations(context.Background(), "ATT00001")
	if err != nil || len(list) != 2 {
		t.Fatalf("annotations %d %v", len(list), err)
	}
	if list[0].Data.AnnotationType == list[1].Data.AnnotationType {
		t.Fatalf("annotation types = %q, %q", list[0].Data.AnnotationType, list[1].Data.AnnotationType)
	}
}

func TestSettingsReaderPaneCardLayoutAndSwitches(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneReader
	tt := ui.NewTester(a.settingsView, 760, 1400)
	tt.Frame()

	for _, want := range []string{
		"阅读器",
		"打开 PDF 的方式、批注颜色。",
		"打开",
		"打开 PDF 时默认缩放",
		"在新标签页中打开 PDF",
		"相关插件",
		"阅读热度",
		"标签页上显示",
		"标签页放在",
		"选中文字时",
		"便签、文本、图片工具用一次就松开",
		"别的文件用什么打开",
	} {
		if !tt.HasText(want) {
			t.Fatalf("reader pane missing %q: %v", want, tt.Texts())
		}
	}

	if _, ok := tt.AccessByRole(ui.RoleSwitch, "在新标签页中打开 PDF"); !ok {
		t.Fatalf("expected RoleSwitch for 在新标签页中打开 PDF")
	}
	if err := tt.Click("在新标签页中打开 PDF"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefOpenInTab, ""); got != "false" {
		t.Fatalf("prefOpenInTab = %q, want false", got)
	}

	if err := tt.Click("便签、文本、图片工具用一次就松开"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.autoDisableNoteTool() || a.autoDisableTextTool() || a.autoDisableImageTool() {
		t.Fatalf("autoDisableTools not toggled off")
	}

	if err := tt.Click("左侧竖排"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.tabsVertical() {
		t.Fatalf("tabsVertical = false after clicking 左侧竖排")
	}
	if !tt.HasText("左侧竖排时收成一列图标") {
		t.Fatalf("missing vertical collapse toggle: %v", tt.Texts())
	}

	if err := tt.Click("别的文件用什么打开"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"PDF 打开方式", "EPUB 打开方式", "网页快照打开方式", "Word 文档打开方式", "Markdown 打开方式"} {
		if !tt.HasText(want) {
			t.Fatalf("expanded handlers missing %q: %v", want, tt.Texts())
		}
	}
}

func makeLetterPDF(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	buf.WriteString("%PDF-1.4\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>")
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return buf.Bytes()
}

func addRealPDFAttachment(t *testing.T, a *App, title, name string, data []byte) int64 {
	t.Helper()
	book := addBook(t, a, title, "Author", "2026")
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType:    "attachment",
		ParentItem:  book.Key,
		Title:       name,
		LinkMode:    "linked_file",
		ContentType: "application/pdf",
		Extra:       map[string]any{"path": path},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return savedItemID(t, a, saved[0].Key)
}

func TestReaderDefaultOpensFitPage(t *testing.T) {
	a, _ := freshApp(t)
	defer a.closeAllTabs()

	if got := a.readerDefaultZoom(); got != scalePageFit {
		t.Fatalf("readerDefaultZoom = %q, want %q", got, scalePageFit)
	}

	pdfBytes := makeLetterPDF(t)
	att1 := addRealPDFAttachment(t, a, "Paper Fit Page", "paper1.pdf", pdfBytes)
	tt := ui.NewTester(a.rootView, 1240, 800)
	settle(tt, 4)

	a.openTab(att1)
	settle(tt, 12)

	tab := a.tabs().cur
	if tab == nil || tab.r == nil {
		t.Fatalf("expected active PDF reader tab, status=%q", a.status)
	}
	r := tab.r
	if got := r.scaleMode(); got != scalePageFit {
		t.Fatalf("opened scaleMode = %q, want %q", got, scalePageFit)
	}
	if r.layout == nil || len(r.layout.Pages) < 1 {
		t.Fatalf("expected reader layout")
	}
	first := r.layout.Pages[0]
	if r.scroll != 0 || r.scrollX != 0 {
		t.Fatalf("initial scroll = (%v, %v), want (0, 0)", r.scrollX, r.scroll)
	}
	if first.Y < 0 || first.Y+first.H > r.viewH {
		t.Fatalf("first page vertical bounds [%v, %v] exceed viewport height %v", first.Y, first.Y+first.H, r.viewH)
	}
	if first.X < 0 || first.X+first.W > r.viewW {
		t.Fatalf("first page horizontal bounds [%v, %v] exceed viewport width %v", first.X, first.X+first.W, r.viewW)
	}
	if first.W >= r.viewW-40 {
		t.Fatalf("first page width %v should not fill viewport width %v for portrait page in wide window", first.W, r.viewW)
	}

	// Explicit user pref for fit-width is still respected for newly opened documents.
	if err := a.st.SetPref(prefDefaultZoom, scalePageWidth); err != nil {
		t.Fatal(err)
	}
	if got := a.readerDefaultZoom(); got != scalePageWidth {
		t.Fatalf("readerDefaultZoom after pref = %q, want %q", got, scalePageWidth)
	}
	att2 := addRealPDFAttachment(t, a, "Paper Fit Width", "paper2.pdf", pdfBytes)
	a.openTab(att2)
	settle(tt, 12)
	r2 := a.tabs().cur.r
	if got := r2.scaleMode(); got != scalePageWidth {
		t.Fatalf("opened scaleMode with page-width pref = %q, want %q", got, scalePageWidth)
	}
	r2.zoomIn()
	r2.zoomReset()
	if got := r2.scaleMode(); got != scalePageWidth {
		t.Fatalf("zoomReset with page-width pref = %q, want %q", got, scalePageWidth)
	}
}
