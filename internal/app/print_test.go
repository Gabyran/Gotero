package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func printFixture(t *testing.T) (*App, int64) {
	t.Helper()
	a, _, att := exportPDFFixture(t)
	seedExportPDFAnnotation(t, a, att, "ANNOT001", "nota de prueba", false)
	key, err := a.st.ItemKey(att)
	if err != nil {
		t.Fatal(err)
	}
	tab := &readerTab{att: att, key: key, title: "annots.pdf"}
	a.readerTabsState.list = []*readerTab{tab}
	a.readerTabsState.cur = tab
	return a, att
}

func TestPrintMenuItemAndShortcut(t *testing.T) {
	a, _ := freshApp(t)
	a.printReader()
	if !strings.Contains(a.status, "先打开一个文档") {
		t.Fatalf("print without a reader: %q", a.status)
	}
	item := menuItemByLabel(a.fileMenuItems(), "打印")
	if item == nil {
		t.Fatalf("file menu lacks 打印")
	}
	if item.Accelerator != "CmdOrCtrl+P" {
		t.Fatalf("accelerator %q", item.Accelerator)
	}
	a, _ = printFixture(t)
	var opened []string
	a.openPath = func(p string) error { opened = append(opened, p); return nil }
	tt := newV1Tester(t, a.rootView, 1240, 800)
	tt.Frame()
	if len(tt.Texts()) == 0 {
		needsWP(t, "WP-3b", "rootView / tabShortcuts")
	}
	tt.Key(ui.Cmd, ui.KeyP)
	a.settle()
	if len(opened) != 1 {
		t.Fatalf("⌘P opened %v", opened)
	}
	if !strings.HasPrefix(opened[0], a.printDir()+string(filepath.Separator)) {
		t.Fatalf("printed to %q, not %q", opened[0], a.printDir())
	}
	if !strings.Contains(a.status, "已准备打印") {
		t.Fatalf("status %q", a.status)
	}
}

func menuItemByLabel(items []*mygo.MenuItem, label string) *mygo.MenuItem {
	for _, it := range items {
		if it.Label == label {
			return it
		}
	}
	return nil
}

func TestPrintReaderDocumentWithAnnotations(t *testing.T) {
	a, att := printFixture(t)
	src, err := a.filePathOf(att)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	var opened []string
	a.openPath = func(p string) error { opened = append(opened, p); return nil }
	a.printReader()
	a.settle()
	if len(opened) != 1 {
		t.Fatalf("opened %v", opened)
	}
	data, err := os.ReadFile(opened[0])
	if err != nil {
		t.Fatal(err)
	}
	contents := exportPDFContents(t, data)
	found := false
	for _, c := range contents {
		if strings.Contains(c, "nota de prueba") {
			found = true
		}
	}
	if !found {
		t.Fatalf("printed PDF lacks the annotation: %v", contents)
	}
	after, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("the attachment bytes changed")
	}
}
