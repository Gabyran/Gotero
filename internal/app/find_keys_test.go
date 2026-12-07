//go:build mygo_v0_pending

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
	tt := ui.NewTester(a.view, 1240, 800)
	a.srch.text = "Geografía"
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
	a, _ := searchApp(t)
	a.srch.adv.conds = []advCond{{cond: "creator", op: "is", val: "x"}, {cond: "tag", op: "is", val: "y"}}
	tt := ui.NewTester(a.view, 1240, 800)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Frame()
	if conds := a.srch.adv.conds; len(conds) != 1 || conds[0].cond != "title" || conds[0].val != "" {
		t.Fatalf("文库中 ⌘⇧F 没有打开高级搜索：条件 %+v", conds)
	}
	if a.panel != nil {
		t.Fatal("⌘⇧F 打开了快速搜索面板")
	}
	if tt.Focused("快速搜索") {
		t.Fatal("⌘⇧F 把焦点放进了快速搜索框")
	}
}

func TestFindKeyInReaderTab(t *testing.T) {
	a, ids := tabsApp(t, 1)
	tt := ui.NewTester(a.rootView, 1240, 800)
	tt.Frame()
	a.openTab(ids[0])
	settle(tt, 10)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("在文档中查找") {
		t.Fatal("阅读器标签页中 ⌘F 没有打开文档内查找")
	}
	if a.srch.focus {
		t.Fatal("阅读器标签页中 ⌘F 被文库快速搜索抢走")
	}
	if a.panel != nil || a.srch.advWin != nil {
		t.Fatal("阅读器标签页中 ⌘F 打开了别的窗口")
	}
	if tt.Focused("快速搜索") {
		t.Fatal("阅读器标签页中焦点进了文库快速搜索框")
	}
}
