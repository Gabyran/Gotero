//go:build mygo_v0_pending

package app

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
	"gotero/internal/connector"
	"gotero/internal/jrank"
	"gotero/internal/nreader"
	"gotero/internal/ocr"
	"gotero/internal/sync"
)

func splitMenuGroups(menu []string) [][]string {
	var groups [][]string
	var cur []string
	for _, item := range menu {
		if item == "-" {
			if len(cur) > 0 {
				groups = append(groups, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, item)
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	return groups
}

func nonSepMenuItems(menu []string) []string {
	var out []string
	for _, s := range menu {
		if s != "-" {
			out = append(out, s)
		}
	}
	return out
}

func TestItemMenuP7GroupsAnd19Items(t *testing.T) {
	f := newLibFixture(t)
	a := f.a
	a.jrank = jrank.NewService(&rankStubCache{}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.cited = citations.NewService(a.st, &citedStub{}, nil)
	t.Cleanup(a.cited.Close)
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "journalArticle",
		Title:    "Attention Is All You Need",
	}})
	if err != nil {
		t.Fatal(err)
	}
	artKey := saved[0].Key
	if err := a.st.PutObject(context.Background(), testLib, sync.TypeItem, &sync.Object{
		Key:     "ATTP7001",
		Version: 1,
		Synced:  true,
		Data: map[string]any{
			"itemType":    "attachment",
			"parentItem":  artKey,
			"linkMode":    "imported_file",
			"title":       "Attention.pdf",
			"contentType": "application/pdf",
			"filename":    "attention.pdf",
		},
	}); err != nil {
		t.Fatal(err)
	}
	attDir := filepath.Join(f.dir, "storage", "ATTP7001")
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "attention.pdf"), []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	addExportMDAnnotation(t, a, "ANNOTP71", "ATTP7001", "highlight", "Texto marcado", "Nota", "00000|000000|00100")
	a.refreshLibrary(0)
	f.tt.Frame()

	f.click("Attention Is All You Need")
	f.rightClick("Attention Is All You Need")
	menu := f.tt.Menu()
	groups := splitMenuGroups(menu)
	if len(groups) != 6 {
		t.Fatalf("expected 6 groups, got %d: %v", len(groups), groups)
	}
	items := nonSepMenuItems(menu)
	if len(items) != 19 {
		t.Fatalf("expected 19 top-level items, got %d: %v", len(items), items)
	}
	lastGroup := groups[len(groups)-1]
	if len(lastGroup) != 1 || lastGroup[0] != "移到回收站…" {
		t.Fatalf("last group = %v, want [移到回收站…]", lastGroup)
	}
	for _, wantSub := range []string{"阅读进度", "导出", "更新数据", "文字与翻译"} {
		if !slices.Contains(items, wantSub) {
			t.Fatalf("missing submenu %q in %v", wantSub, items)
		}
	}

	if err := f.tt.Click("更新数据"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	for _, want := range []string{"更新期刊分区", "更新被引次数"} {
		if !f.tt.HasText(want) {
			t.Fatalf("更新数据 submenu missing %q: %v", want, f.tt.Texts())
		}
	}
	f.tt.CloseMenu()

	f.rightClick("Attention Is All You Need")
	if err := f.tt.Click("文字与翻译"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	for _, want := range []string{"翻译标题", "翻译标题和摘要"} {
		if !f.tt.HasText(want) {
			t.Fatalf("文字与翻译 submenu missing %q: %v", want, f.tt.Texts())
		}
	}
	if ocr.Available() && !f.tt.HasText("识别文字（OCR）…") {
		t.Fatalf("文字与翻译 submenu missing OCR: %v", f.tt.Texts())
	}
	f.tt.CloseMenu()

	f.rightClick("Attention Is All You Need")
	for _, subItem := range []string{"标为已读完", "清除阅读进度", "清除阅读时长"} {
		if err := f.tt.ChooseMenuItem("阅读进度", subItem); err != nil {
			t.Fatalf("阅读进度 > %s failed: %v", subItem, err)
		}
		f.tt.Frame()
		f.rightClick("Attention Is All You Need")
	}
	f.tt.CloseMenu()

	f.rightClick("Attention Is All You Need")
	if err := f.tt.Click("导出"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	for _, want := range []string{"导出条目…", "导出批注为 Markdown…", "用所选条目创建参考文献表…", "生成条目报告…"} {
		if !f.tt.HasText(want) {
			t.Fatalf("导出 submenu missing %q: %v", want, f.tt.Texts())
		}
	}
}

func TestItemMenuP7HiddenAndOrderInContainers(t *testing.T) {
	if len(itemMenuDefaults) != 41 {
		t.Fatalf("expected 41 itemMenuDefaults IDs, got %d", len(itemMenuDefaults))
	}
	for _, container := range []string{"导出", "更新数据", "文字与翻译"} {
		if slices.Contains(itemMenuDefaults, container) {
			t.Fatalf("container %q must not be added to itemMenuDefaults", container)
		}
	}

	f := newLibFixture(t)
	a := f.a
	a.jrank = jrank.NewService(&rankStubCache{}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.cited = citations.NewService(a.st, &citedStub{}, nil)
	t.Cleanup(a.cited.Close)

	// Reordering inside 导出 keeps 导出 container in Group 4 and reorders its children.
	from := menuIndexOf(a.menuCfg().order, "生成条目报告…")
	to := menuIndexOf(a.menuCfg().order, "导出条目…")
	if from < 0 || to < 0 || from <= to {
		t.Fatalf("unexpected default positions: report=%d export=%d", from, to)
	}
	a.menuMoveEntry(from, to)

	f.click("Arco de la niebla")
	f.rightClick("Arco de la niebla")
	if err := f.tt.Click("导出"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	assertMenuOrder(t, f.tt.Texts(), []string{"生成条目报告…", "导出条目…"})
	f.tt.CloseMenu()

	// Hiding all but one entry in 导出 flattens that entry to top level.
	a.setMenuItemHidden("导出条目…", true)
	a.setMenuItemHidden("导出批注为 Markdown…", true)
	a.setMenuItemHidden("用所选条目创建参考文献表…", true)
	f.rightClick("Arco de la niebla")
	menu := nonSepMenuItems(f.tt.Menu())
	if slices.Contains(menu, "导出") {
		t.Fatalf("1-item container 导出 should flatten: %v", menu)
	}
	if !slices.Contains(menu, "生成条目报告…") {
		t.Fatalf("flattened item 生成条目报告… missing: %v", menu)
	}
	f.tt.CloseMenu()

	// Hiding the last entry removes 导出 completely.
	a.setMenuItemHidden("生成条目报告…", true)
	f.rightClick("Arco de la niebla")
	menu = nonSepMenuItems(f.tt.Menu())
	if slices.Contains(menu, "导出") || slices.Contains(menu, "生成条目报告…") {
		t.Fatalf("fully hidden 导出 still shown: %v", menu)
	}
	f.tt.CloseMenu()

	// Hiding 阅读进度 flattens 清除阅读时长; hiding 更新期刊分区 flattens 更新被引次数.
	a.setMenuItemHidden("阅读进度", true)
	a.setMenuItemHidden("更新期刊分区", true)
	f.rightClick("Arco de la niebla")
	menu = nonSepMenuItems(f.tt.Menu())
	if slices.Contains(menu, "阅读进度") || !slices.Contains(menu, "清除阅读时长") {
		t.Fatalf("阅读进度 container should flatten to 清除阅读时长: %v", menu)
	}
	if slices.Contains(menu, "更新数据") || !slices.Contains(menu, "更新被引次数") {
		t.Fatalf("更新数据 container should flatten to 更新被引次数: %v", menu)
	}
}

func TestCollectionMenuP7FourGroupsAndDanger(t *testing.T) {
	f := newLibFixture(t)
	f.tt.Frame()
	if err := f.tt.RightClick("Poesía"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	groups := splitMenuGroups(f.tt.Menu())
	if len(groups) != 4 {
		t.Fatalf("collection menu expected 4 groups, got %d: %v", len(groups), groups)
	}
	if !slices.Equal(groups[0], []string{"新建子分类…", "重命名", "移动到"}) {
		t.Fatalf("group 0 = %v", groups[0])
	}
	if !slices.Equal(groups[1], []string{"导出…", "自动导出为 .bib…", "创建参考文献表…", "生成报告…"}) {
		t.Fatalf("group 1 = %v", groups[1])
	}
	if !slices.Equal(groups[2], []string{"删除分类…"}) {
		t.Fatalf("group 2 = %v", groups[2])
	}
	if !slices.Equal(groups[3], []string{"删除分类和条目…"}) {
		t.Fatalf("group 3 = %v", groups[3])
	}
}

func TestReaderMenusP7AnnotCanvasTabs(t *testing.T) {
	r, _, tt := annotMenuReader(t, nreader.TypeHighlight)
	openAnnotCardMenu(t, tt)
	menu := tt.Menu()
	if slices.Contains(menu, "合并选中的批注") {
		t.Fatalf("single selection should not show 合并选中的批注: %v", menu)
	}
	groups := splitMenuGroups(menu)
	if len(groups) != 3 {
		t.Fatalf("single annot card menu expected 3 groups, got %d: %v", len(groups), groups)
	}
	if !slices.Equal(groups[0], []string{"复制", "添加至笔记"}) {
		t.Fatalf("annot group 0 = %v", groups[0])
	}
	if !slices.Equal(groups[1], []string{"颜色", "转换为下划线", "编辑批注文本", "编辑页码…"}) {
		t.Fatalf("annot group 1 = %v", groups[1])
	}
	if !slices.Equal(groups[2], []string{"删除"}) {
		t.Fatalf("annot group 2 = %v", groups[2])
	}
	tt.CloseMenu()

	// Add a second annotation and multi-select: 4 groups with 合并选中的批注 in group 3.
	r2 := nreader.Annotation{
		Key:          "MENU0002",
		Type:         nreader.TypeHighlight,
		Text:         "segunda",
		Color:        "#ffd400",
		Page:         0,
		PageLabel:    "1",
		Rects:        r.annots[0].Rects,
		SortIndex:    "00000|000001|00000",
		DateAdded:    "2000-01-01T00:00:01Z",
		DateModified: "2000-01-01T00:00:01Z",
	}
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r2)); err != nil {
		t.Fatal(err)
	}
	r.loadAnnotations()
	r.annotSel.keys = []string{"MENU0001", "MENU0002"}
	settle(tt, 2)
	openAnnotCardMenu(t, tt)
	groups = splitMenuGroups(tt.Menu())
	if len(groups) != 4 {
		t.Fatalf("multi annot card menu expected 4 groups, got %d: %v", len(groups), groups)
	}
	if !slices.Equal(groups[2], []string{"合并选中的批注"}) || !slices.Equal(groups[3], []string{"删除"}) {
		t.Fatalf("multi annot groups 2..3 = %v", groups[2:])
	}
	tt.CloseMenu()

	// Canvas menu: 4 groups, 8 items.
	ttCanvas := canvasOnlyTester(r)
	settle(ttCanvas, 6)
	openCanvasMenu(t, ttCanvas, r.canvasX+r.viewW/2, r.canvasY+r.viewH-60)
	cGroups := splitMenuGroups(ttCanvas.Menu())
	if len(cGroups) != 4 || len(nonSepMenuItems(ttCanvas.Menu())) != 8 {
		t.Fatalf("canvas menu groups = %v", cGroups)
	}

	// Tab menu: 4 groups, 6 items.
	dir := t.TempDir()
	a, ids := sessionApp(t, dir, 2)
	a.openTab(ids[0])
	ttApp := ui.NewTester(a.rootView, 1240, 800)
	settle(ttApp, 4)
	tabMenuOpen(t, ttApp, a.tabs().list[0].title)
	tGroups := splitMenuGroups(ttApp.Menu())
	if len(tGroups) != 4 || len(nonSepMenuItems(ttApp.Menu())) != 6 {
		t.Fatalf("tab menu groups = %v", tGroups)
	}
}

func TestMenuBarP7FileEditViewToolsAndShortcuts(t *testing.T) {
	a, _ := freshApp(t)
	bar := a.menuBarItems()
	findTop := func(label string) *mygo.MenuItem {
		for _, it := range bar {
			if it.Label == label {
				return it
			}
		}
		t.Fatalf("menu bar missing %q", label)
		return nil
	}

	// File menu
	file := findTop("文件").Submenu
	if slices.Contains(menuLabels(file), "快速搜索…") || slices.Contains(menuLabels(file), "命令面板…") {
		t.Fatalf("文件 menu should not contain 快速搜索… or 命令面板…: %v", menuLabels(file))
	}
	newNote := menuItemByLabel(file, "新建笔记")
	if newNote == nil || !slices.Equal(menuLabels(newNote.Submenu), []string{"条目笔记", "独立笔记", "-", "从 Markdown 文件导入…", "管理笔记模板…"}) {
		t.Fatalf("新建笔记 submenu = %v", menuLabels(newNote.Submenu))
	}
	for label, wantAcc := range map[string]string{
		"导入…":    "CmdOrCtrl+Shift+I",
		"从剪贴板导入": "CmdOrCtrl+Shift+Alt+I",
		"打印":     "CmdOrCtrl+P",
		"关闭标签页":  "CmdOrCtrl+W",
	} {
		it := menuItemByLabel(file, label)
		if it == nil || it.Accelerator != wantAcc {
			t.Fatalf("文件 > %s accelerator = %v, want %q", label, it, wantAcc)
		}
	}

	// Edit menu
	edit := findTop("编辑").Submenu
	if len(edit) < 8 || edit[3].Role != mygo.RoleCut || edit[4].Role != mygo.RoleCopy || edit[5].Role != mygo.RolePaste || edit[6].Role != mygo.RoleDelete || edit[7].Role != mygo.RoleSelectAll {
		t.Fatalf("编辑 menu roles 3..7 unexpected: %+v", edit)
	}
	editLabels := menuLabels(edit)
	assertMenuOrder(t, editLabels, []string{"复制引文", "复制参考文献", "快速搜索…", "高级搜索…", "命令面板…"})
	for label, wantAcc := range map[string]string{
		"复制引文":   a.keyAccelerator("copySelectedItemCitationsToClipboard"),
		"复制参考文献": "CmdOrCtrl+Shift+C",
		"快速搜索…":  "CmdOrCtrl+Alt+F",
		"高级搜索…":  "CmdOrCtrl+Shift+F",
		"命令面板…":  "CmdOrCtrl+K",
	} {
		it := menuItemByLabel(edit, label)
		if it == nil || it.Accelerator != wantAcc {
			t.Fatalf("编辑 > %s accelerator = %v, want %q", label, it, wantAcc)
		}
	}

	// View menu
	view := findTop("视图").Submenu
	viewLabels := menuLabels(view)
	assertMenuOrder(t, viewLabels, []string{
		"展开/折叠侧边栏", "开/合内容窗格",
		"布局", "密度", "字体大小", "笔记字体大小",
		"阅读器", "放大", "缩小", "重置缩放", "自动调整大小", "适应页面宽度", "适应页面高度",
		"手形工具", "滚动", "拆分视图",
		"列", "排序方式", "显示子分类中的条目",
	})
	readerHdr := menuItemByLabel(view, "阅读器")
	if readerHdr == nil || !readerHdr.Disabled {
		t.Fatalf("阅读器 header should be disabled: %+v", readerHdr)
	}
	for label, wantAcc := range map[string]string{
		"放大":   "CmdOrCtrl+Plus",
		"缩小":   "CmdOrCtrl+-",
		"重置缩放": "CmdOrCtrl+0",
	} {
		it := menuItemByLabel(view, label)
		if it == nil || it.Accelerator != wantAcc {
			t.Fatalf("视图 > %s accelerator = %v, want %q", label, it, wantAcc)
		}
	}

	// Tools menu
	tools := findTop("工具").Submenu
	toolsLabels := menuLabels(tools)
	wantTools := strings.Join([]string{"插件…", "重新加载插件", "安装浏览器扩展…", "-", "管理附件", "RTF 扫描", "重建索引"}, "|")
	if strings.Join(toolsLabels, "|") != wantTools {
		t.Fatalf("工具 menu = %v, want %s", toolsLabels, wantTools)
	}
}
