package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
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
	needsWP(t, "WP-2b", "条目右键菜单 menuCfg，以及 WP-2d 的 rankStubCache / citedStub 夹具")
}

func TestItemMenuP7HiddenAndOrderInContainers(t *testing.T) {
	needsWP(t, "WP-2b", "条目右键菜单 menuCfg 与 menuMoveEntry / setMenuItemHidden")
}

func TestCollectionMenuP7FourGroupsAndDanger(t *testing.T) {
	f := newLibFixture(t)
	f.tt.Frame()
	if err := f.tt.RightClick("Poesía"); err != nil {
		t.Fatal(err)
	}
	f.tt.Frame()
	groups := shownMenuGroups(f.tt)
	if len(groups) != 4 {
		t.Fatalf("collection menu expected 4 groups, got %d: %v", len(groups), groups)
	}
	if !slices.Equal(groups[0], []string{"新建子分类…", "重命名", "移动到"}) {
		t.Fatalf("group 0 = %v", groups[0])
	}
	if !slices.Equal(groups[2], []string{"删除分类…"}) {
		t.Fatalf("group 2 = %v", groups[2])
	}
	if !slices.Equal(groups[3], []string{"删除分类和条目…"}) {
		t.Fatalf("group 3 = %v", groups[3])
	}
	if slices.Equal(groups[1], []string{"导出…", "创建参考文献表…", "生成报告…"}) {
		needsWP(t, "WP-2d", "autobibCollMenuItem")
	}
	if !slices.Equal(groups[1], []string{"导出…", "自动导出为 .bib…", "创建参考文献表…", "生成报告…"}) {
		t.Fatalf("group 1 = %v", groups[1])
	}
}

func TestReaderMenusP7AnnotCanvasTabs(t *testing.T) {
	needsWP(t, "WP-3a", "批注卡片、画布与标签页右键菜单及其夹具")
}

func TestMenuBarP7FileEditViewToolsAndShortcuts(t *testing.T) {
	a := emptyApp(t)
	inOrder := func(have, want []string) {
		t.Helper()
		at := -1
		for _, w := range want {
			i := slices.Index(have, w)
			if i <= at {
				t.Fatalf("%q 的位置不对：%v", w, have)
			}
			at = i
		}
	}

	// File menu
	file := a.fileMenuItems()
	if slices.Contains(menuLabels(file), "快速搜索…") || slices.Contains(menuLabels(file), "命令面板…") {
		t.Fatalf("文件 menu should not contain 快速搜索… or 命令面板…: %v", menuLabels(file))
	}
	newNote := menuByLabel(file, "新建笔记")
	if newNote == nil || !slices.Equal(menuLabels(newNote.Submenu), []string{"条目笔记", "独立笔记", "-", "从 Markdown 文件导入…", "管理笔记模板…"}) {
		t.Fatalf("新建笔记 submenu = %v", menuLabels(newNote.Submenu))
	}
	for label, wantAcc := range map[string]string{
		"导入…":    "CmdOrCtrl+Shift+I",
		"从剪贴板导入": "CmdOrCtrl+Shift+Alt+I",
		"打印":     "CmdOrCtrl+P",
		"关闭标签页":  "CmdOrCtrl+W",
	} {
		it := menuByLabel(file, label)
		if it == nil || it.Accelerator != wantAcc {
			t.Fatalf("文件 > %s accelerator = %v, want %q", label, it, wantAcc)
		}
	}

	// Edit menu
	edit := a.editMenuItems()
	if len(edit) < 8 || edit[3].Role != mygo.RoleCut || edit[4].Role != mygo.RoleCopy || edit[5].Role != mygo.RolePaste || edit[6].Role != mygo.RoleDelete || edit[7].Role != mygo.RoleSelectAll {
		t.Fatalf("编辑 menu roles 3..7 unexpected: %+v", edit)
	}
	editLabels := menuLabels(edit)
	inOrder(editLabels, []string{"复制引文", "复制参考文献", "快速搜索…", "高级搜索…", "命令面板…"})
	for label, wantAcc := range map[string]string{
		"复制引文":   a.keyAccelerator("copySelectedItemCitationsToClipboard"),
		"复制参考文献": "CmdOrCtrl+Shift+C",
		"快速搜索…":  "CmdOrCtrl+Alt+F",
		"高级搜索…":  "CmdOrCtrl+Shift+F",
		"命令面板…":  "CmdOrCtrl+K",
	} {
		it := menuByLabel(edit, label)
		if it == nil || it.Accelerator != wantAcc {
			t.Fatalf("编辑 > %s accelerator = %v, want %q", label, it, wantAcc)
		}
	}

	// View menu
	if len(a.viewMenu()) == 0 || len(a.toolsMenuItems()) == 0 {
		needsWP(t, "WP-3b / WP-4b", "viewMenu / toolsMenuItems / helpMenuItems")
	}
	view := a.rearrangeViewMenu(a.viewMenu())
	viewLabels := menuLabels(view)
	inOrder(viewLabels, []string{
		"展开/折叠侧边栏", "开/合内容窗格",
		"布局", "密度", "字体大小", "笔记字体大小",
		"阅读器", "放大", "缩小", "重置缩放", "自动调整大小", "适应页面宽度", "适应页面高度",
		"手形工具", "滚动", "拆分视图",
		"列", "排序方式", "显示子分类中的条目",
	})
	readerHdr := menuByLabel(view, "阅读器")
	if readerHdr == nil || !readerHdr.Disabled {
		t.Fatalf("阅读器 header should be disabled: %+v", readerHdr)
	}
	for label, wantAcc := range map[string]string{
		"放大":   "CmdOrCtrl+Plus",
		"缩小":   "CmdOrCtrl+-",
		"重置缩放": "CmdOrCtrl+0",
	} {
		it := menuByLabel(view, label)
		if it == nil || it.Accelerator != wantAcc {
			t.Fatalf("视图 > %s accelerator = %v, want %q", label, it, wantAcc)
		}
	}

	// Tools menu
	tools := a.rearrangeToolsMenu(a.toolsMenuItems())
	toolsLabels := menuLabels(tools)
	wantTools := strings.Join([]string{"插件…", "重新加载插件", "安装浏览器扩展…", "-", "管理附件", "RTF 扫描", "重建索引"}, "|")
	if strings.Join(toolsLabels, "|") != wantTools {
		t.Fatalf("工具 menu = %v, want %s", toolsLabels, wantTools)
	}
}
