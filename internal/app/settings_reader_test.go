package app

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"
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
		"打开 PDF 的方式、批注颜色和阅读记录。",
		"打开",
		"打开 PDF 时默认缩放",
		"在新标签页中打开 PDF",
		"在标题下方显示阅读进度",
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
