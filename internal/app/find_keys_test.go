package app

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func menuAccelerator(items []*mygo.MenuItem, label string) string {
	for _, it := range items {
		if it.Label == label {
			return it.Accelerator
		}
	}
	return ""
}

func TestFindKeyInLibrary(t *testing.T) {
	a, _ := searchApp(t)
	tt := newV1Tester(t, a.mainTestView, 1240, 800)
	a.setQuickText("Geografía")
	tt.Frame()
	if tt.Focused("快速搜索") {
		t.Fatal("⌘F 之前快速搜索框已有焦点")
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	if !tt.Focused("快速搜索") {
		t.Fatal("文库中 ⌘F 没有聚焦工具栏的快速搜索框")
	}
	tt.Command("copy")
	if got := tt.Clipboard(); got != "Geografía" {
		t.Fatalf("⌘F 没有全选已有文字：复制得到 %q", got)
	}
	if a.srch.text != "Geografía" {
		t.Fatalf("快速搜索文字被改动：%q", a.srch.text)
	}
}

func TestAdvancedSearchKeyInLibrary(t *testing.T) {
	needsWP(t, "WP-4b", "openAdvanced")
}

func TestFindKeyInReaderTab(t *testing.T) {
	needsWP(t, "WP-3b", "tabChrome 与 tabsApp 夹具")
}
