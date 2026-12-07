//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func TestWP14ReaderAnnotColorsAndHeat(t *testing.T) {
	a := colorsTestApp(t)
	a.set.colors.loaded = false
	a.set.pane = paneReader
	tt := ui.NewTester(a.settingsView, 760, 1400)
	tt.Frame()

	for _, want := range []string{"批注颜色", "文库里的批注", "相关插件", "阅读热度", "恢复默认", "8 / 12"} {
		if !tt.HasText(want) {
			t.Fatalf("reader pane missing %q: %v", want, tt.Texts())
		}
	}

	// Click swatch "红色" -> edit bar name input updates to "红色".
	if err := tt.Click("红色"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	nameInfo, ok := tt.Access("颜色名字")
	if !ok {
		t.Fatal("missing 颜色名字 TextInput")
	}
	if nameInfo.Value != "红色" {
		t.Fatalf("edit name after clicking 红色 = %q, want 红色", nameInfo.Value)
	}

	// Click "添加" -> one more swatch added (9 / 12).
	beforeCount := len(a.annotColors())
	if err := tt.Click("添加"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(a.annotColors()); got != beforeCount+1 {
		t.Fatalf("annot colors count = %d, want %d", got, beforeCount+1)
	}
	if !tt.HasText("9 / 12") {
		t.Fatalf("count badge not updated to 9 / 12: %v", tt.Texts())
	}

	// 阅读热度搬进插件页，阅读器里只留入口。
	if err := tt.Click("阅读记录和热度颜色搬到这个插件里了"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.set.pane != panePlugins || a.set.plug != builtinPluginKey("heat") {
		t.Fatalf("related plugin row should open heat page, got pane=%d plug=%q", a.set.pane, a.set.plug)
	}
	if !tt.HasText("还没有阅读时长记录") {
		t.Fatalf("heat page missing history row: %v", tt.Texts())
	}
	beforeHeat := a.heatEnabled()
	if err := tt.Click("启用 阅读热度"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.heatEnabled() == beforeHeat {
		t.Fatalf("heatEnabled did not toggle from %v", beforeHeat)
	}
	if !a.heatEnabled() {
		if err := tt.Click("开启"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}

	// Progress title bar switch in 阅读热度 card.
	beforeProg := a.progressTitleEnabled()
	if err := tt.Click("在标题下方显示阅读进度"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.progressTitleEnabled() == beforeProg {
		t.Fatalf("progressTitleEnabled did not toggle from %v", beforeProg)
	}
}

func TestWP14ReaderLibraryUsageAndClearAll(t *testing.T) {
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
	seed("WP14U001", "ATT00001", "#ffd400", false)
	seed("WP14U002", "ATT00001", "#ffd400", false)
	seed("WP14E001", "ATT00001", "#ff6666", true)

	att := progressAttachment(t, a, savedItemID(t, a, "ITEM0001"), "WP14HEAT", "application/pdf")
	if err := st.AddReadTime(store.ReadTimeWrite{Item: att, Kind: store.ReadTimeKindPDF, Unit: 1, Total: 10, Day: "2026-12-01", Secs: 3600}); err != nil {
		t.Fatal(err)
	}

	a.set.colors.loaded = false
	a.set.colors.usageOn = false
	a.set.pane = paneReader
	tt := ui.NewTester(a.settingsView, 760, 1400)
	tt.Frame()

	for _, want := range []string{"黄色", "2 条", "红色", "其中 1 条只读", "改成…"} {
		if !tt.HasText(want) {
			t.Fatalf("reader pane missing %q: %v", want, tt.Texts())
		}
	}
	a.openPluginPage(builtinPluginKey("heat"))
	tt.Frame()
	for _, want := range []string{"现在记着 1 个条目", "清除全部…"} {
		if !tt.HasText(want) {
			t.Fatalf("heat plugin page missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("清除全部…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("还没有阅读时长记录") {
		t.Fatalf("expected 还没有阅读时长记录 after clear all: %v", tt.Texts())
	}
}

func TestWP14CiteExportAndAdvanced(t *testing.T) {
	a := prefsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	_ = a.st.SetPref("cite.style", bundledStyleID(t, a, "/apa"))
	_ = a.setQuickCopyFormat(quickCopyFormat{style: bundledStyleID(t, a, "/chicago-notes-bibliography"), locale: "zh-CN"})
	a.loadStyles()

	// Cite pane.
	a.set.pane = paneCite
	tt := ui.NewTester(a.settingsView, 760, 1400)
	tt.Frame()

	for _, want := range []string{trf("拖进 Word、按 %s", cmdShiftHint("C")), "带格式复制", "右键一个样式可以删掉", "复制引文", "拖放"} {
		if !tt.HasText(want) {
			t.Fatalf("cite pane missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("删除选中的样式") {
		t.Fatalf("cite pane still has 删除选中的样式: %v", tt.Texts())
	}

	// Right-click a style row opens 删除样式… context menu.
	if err := tt.RightClick("Nature"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menuItems := tt.Menu()
	hasDelete := false
	for _, m := range menuItems {
		if m == "删除样式…" {
			hasDelete = true
		}
	}
	if !hasDelete {
		t.Fatalf("expected 删除样式… in context menu, got %v", menuItems)
	}
	tt.CloseMenu()

	// Export pane.
	a.set.pane = paneExport
	tt.Frame()
	if tt.HasText("默认格式") {
		t.Fatalf("export pane still has 默认格式: %v", tt.Texts())
	}
	if !tt.HasText("自动导出 .bib") {
		t.Fatalf("export pane missing 自动导出 .bib: %v", tt.Texts())
	}

	// Advanced pane.
	a.set.pane = paneAdvanced
	tt.Frame()
	if !tt.HasText("浏览器扩展连接") {
		t.Fatalf("advanced pane missing 浏览器扩展连接: %v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "translators") {
			t.Fatalf("advanced pane still shows translators path: %q", txt)
		}
	}
}

func TestWP14Screenshots(t *testing.T) {
	if os.Getenv("GOTERO_WP14_SHOTS") == "" {
		t.Skip("set GOTERO_WP14_SHOTS=1 to write WP-14 verification screenshots")
	}
	outDir := filepath.Join("..", "..", "screenshots")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	a := colorsTestApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	_ = a.st.SetPref("cite.style", bundledStyleID(t, a, "/apa"))
	_ = a.setQuickCopyFormat(quickCopyFormat{style: bundledStyleID(t, a, "/chicago-notes-bibliography"), locale: "zh-CN"})
	a.loadStyles()

	ctx := context.Background()
	seed := func(key, color string, external bool) {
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
		_ = a.st.SaveAnnotation(ctx, annot)
	}
	for i := 0; i < 6; i++ {
		seed("SY"+string(rune('A'+i)), "#ffd400", false)
	}
	seed("SR1", "#ff6666", false)
	seed("SR2", "#ff6666", true)
	seed("SB1", "#2ea8e5", false)

	att := progressAttachment(t, a, savedItemID(t, a, "ITEM0001"), "WP14SHOT", "application/pdf")
	_ = a.st.AddReadTime(store.ReadTimeWrite{Item: att, Kind: store.ReadTimeKindPDF, Unit: 1, Total: 20, Day: "2026-12-01", Secs: 5400})
	a.setProgressTitleEnabled(true)

	autobibState.mu.Lock()
	oldTargets := append([]autobib.Target(nil), autobibState.targets...)
	oldStates := autobibState.states
	oldLoaded := autobibState.loaded
	autobibState.loaded = true
	autobibState.targets = []autobib.Target{
		{ID: "wp14-thesis", Path: "/Users/gabi/Documents/thesis.bib", Format: autobib.FormatBibLaTeX, ScopeName: "博士论文"},
		{ID: "wp14-lib", Path: "/Users/gabi/Documents/library.bib", Format: autobib.FormatBibTeX, ScopeName: "我的文库"},
	}
	autobibState.states = map[string]autobibTargetState{
		"wp14-thesis": {done: true, count: 186, at: time.Date(2026, 12, 4, 13, 20, 0, 0, time.Local)},
		"wp14-lib":    {done: true, count: 642, at: time.Date(2026, 12, 4, 13, 20, 0, 0, time.Local)},
	}
	autobibState.mu.Unlock()
	t.Cleanup(func() {
		autobibState.mu.Lock()
		autobibState.targets = oldTargets
		autobibState.states = oldStates
		autobibState.loaded = oldLoaded
		autobibState.mu.Unlock()
	})

	a.connMsg = "已监听 http://127.0.0.1:23119"
	a.set.colors.loaded = false
	a.set.colors.usageOn = false

	panes := []struct {
		name string
		pane int
		w, h int
	}{
		{"wp14-reader", paneReader, 760, 1500},
		{"wp14-cite", paneCite, 760, 1060},
		{"wp14-export", paneExport, 760, 560},
		{"wp14-advanced", paneAdvanced, 760, 760},
	}

	for _, p := range panes {
		a.set.pane = p.pane
		tt := uxNewTester(a.settingsView, p.w, p.h)
		tt.SetDark(false)
		settle(tt, 2)
		uxWriteShot(t, tt, outDir, p.name+"-light.png")

		tt.SetDark(true)
		settle(tt, 2)
		uxWriteShot(t, tt, outDir, p.name+"-dark.png")
	}
}
