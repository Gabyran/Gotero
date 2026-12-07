//go:build mygo_v0_pending

package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestWordingQuickSearchPanel(t *testing.T) {
	a, _ := freshApp(t)
	tt := ui.NewTester(a.panelView, 560, 440)
	tt.Frame()
	texts := tt.Texts()
	for _, want := range []string{"快速搜索", "0 条结果"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("quick search panel missing %q in %v", want, texts)
		}
	}
	for _, bad := range []string{"Search items, notes, annotations", "Quick search", "0 results"} {
		if slices.Contains(texts, bad) || panelSearchPlaceholder == bad {
			t.Fatalf("quick search panel still has English %q in %v", bad, texts)
		}
	}
	if panelSearchPlaceholder != "搜索条目、笔记、批注" {
		t.Fatalf("panelSearchPlaceholder = %q", panelSearchPlaceholder)
	}
}

func TestWordingAddViewNoPackageLeak(t *testing.T) {
	a, _ := freshApp(t)
	tt := ui.NewTester(a.addView, 460, 180)
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	if strings.Contains(joined, "translate") {
		t.Fatalf("addView leaks internal package name: %v", tt.Texts())
	}
	if !tt.HasText("按识别规则自动查询，并将条目添加到当前文库。") {
		t.Fatalf("addView missing updated hint: %v", tt.Texts())
	}
}

func TestWordingSettledTerms(t *testing.T) {
	defs := map[string]string{}
	for _, d := range condDefs() {
		defs[d.id] = d.label
	}
	wants := map[string]string{
		"savedSearch":       "已保存搜索",
		"childNote":         "条目笔记",
		"annotationText":    "批注文本",
		"annotationComment": "批注评论",
	}
	for id, want := range wants {
		if defs[id] != want {
			t.Fatalf("condDefs[%q] = %q, want %q", id, defs[id], want)
		}
	}

	a, _ := freshApp(t)
	a.srch.tagOp.autoAsk = true
	a.srch.tagOp.autoCount = 2
	tt := ui.NewTester(a.tagselDialogs, 480, 320)
	tt.Frame()
	if !tt.HasText("删除自动标签") || tt.HasText("自动删除标签") {
		t.Fatalf("delete automatic tags dialog texts = %v", tt.Texts())
	}

	exportOptionDialog(a, "Zotero RDF").ids = []int64{1}
	et := ui.NewTester(a.exportView, 480, 600)
	et.Frame()
	if !et.HasText("Zotero RDF 选项") || !et.HasText("带上笔记") || et.HasText("注释") {
		t.Fatalf("export dialog texts = %v", et.Texts())
	}
}
