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
)

func TestReaderTabTitlePreference(t *testing.T) {
	t.Skip("WP-3b: 阅读器标签页还没迁")
}

func TestTextSelectionAnnotationModeChangesAnnotationType(t *testing.T) {
	t.Skip("WP-3a: 原生阅读器还没迁")
}

func TestSettingsReaderPaneCardLayoutAndSwitches(t *testing.T) {
	a := st2cApp(t)
	a.set.pane = paneReader
	tt := newV1Tester(t, a.settingsView, 760, 1400)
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

	if err := tt.Click("左侧竖排"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.st.Pref(prefTabsPlacement, ""); got != "left" {
		t.Fatalf("tabs position = %q after clicking 左侧竖排", got)
	}
	t.Run("vertical collapse toggle", func(t *testing.T) {
		t.Skip("WP-3b: tabsVertical 还没迁")
		if !tt.HasText("左侧竖排时收成一列图标") {
			t.Fatalf("missing vertical collapse toggle: %v", tt.Texts())
		}
	})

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

func TestSettingsReaderPaneAnnotationRows(t *testing.T) {
	t.Skip("WP-2d: 批注颜色区块还没迁，选中文字和工具松开两行由它带出")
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
	book := st2cAddBook(t, a, title, "Author", "2026")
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
	return st2cItemID(t, a, saved[0].Key)
}

func TestReaderDefaultOpensFitPage(t *testing.T) {
	a := st2cApp(t)
	defer a.closeAllTabs()

	if got := a.readerDefaultZoom(); got != scalePageFit {
		t.Fatalf("readerDefaultZoom = %q, want %q", got, scalePageFit)
	}

	t.Skip("WP-3a/3b: 阅读器和标签页还没迁")
	pdfBytes := makeLetterPDF(t)
	att1 := addRealPDFAttachment(t, a, "Paper Fit Page", "paper1.pdf", pdfBytes)
	tt := newV1Tester(t, a.rootView, 1240, 800)
	st2cSettle(tt, 4)

	a.openTab(att1)
	st2cSettle(tt, 12)

	// Explicit user pref for fit-width is still respected for newly opened documents.
	if err := a.st.SetPref(prefDefaultZoom, scalePageWidth); err != nil {
		t.Fatal(err)
	}
	if got := a.readerDefaultZoom(); got != scalePageWidth {
		t.Fatalf("readerDefaultZoom after pref = %q, want %q", got, scalePageWidth)
	}
	att2 := addRealPDFAttachment(t, a, "Paper Fit Width", "paper2.pdf", pdfBytes)
	a.openTab(att2)
	st2cSettle(tt, 12)
}
