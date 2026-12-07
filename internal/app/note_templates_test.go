//go:build mygo_v0_pending

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/note"
)

func TestNoteMenuShowsTemplatesAndCreatesEditableNotes(t *testing.T) {
	a, _ := noteTestApp(t)
	tt := ui.NewTester(a.view, 1600, 900)
	frames(tt, 2)

	// Open the New Note toolbar dropdown and verify template entries appear.
	if err := tt.Click("新建笔记"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	for _, want := range []string{"新建独立笔记", "添加条目笔记", "从 Markdown 文件导入…", "从模板新建条目笔记", "从模板新建独立笔记", "管理笔记模板…"} {
		if !tt.HasText(want) {
			t.Errorf("new-note menu missing %q; texts=%v", want, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	frames(tt, 2)

	// Select the book item ("Ficciones") and create a child note from the built-in item template.
	if err := tt.Click("Ficciones"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)

	itemTpls := a.noteTemplatesFor(true)
	if len(itemTpls) == 0 {
		t.Fatal("expected built-in item templates")
	}
	a.addNoteFromTemplate(true, itemTpls[0])
	frames(tt, 3)

	if a.ned == nil {
		t.Fatal("note editor did not open after addNoteFromTemplate(true)")
	}
	if a.ned.note.ReadOnly {
		t.Fatalf("template-generated item note opened read-only! html=%s", a.ned.saved)
	}
	if !strings.Contains(a.ned.saved, "Ficciones") || !strings.Contains(a.ned.saved, "<table>") {
		t.Fatalf("template-generated item note missing expected content: %s", a.ned.saved)
	}

	// Create a standalone note from the built-in standalone template ("文献阅读日志").
	standaloneTpls := a.noteTemplatesFor(false)
	if len(standaloneTpls) == 0 {
		t.Fatal("expected built-in standalone templates")
	}
	a.addNoteFromTemplate(false, standaloneTpls[0])
	frames(tt, 3)

	if a.ned == nil || a.ned.parent != 0 {
		t.Fatalf("expected standalone note editor, got %+v", a.ned)
	}
	if a.ned.note.ReadOnly {
		t.Fatalf("template-generated standalone note opened read-only! html=%s", a.ned.saved)
	}
	if !strings.Contains(a.ned.saved, "文献阅读日志") || !strings.Contains(a.ned.saved, "<table>") {
		t.Fatalf("standalone template note missing expected content: %s", a.ned.saved)
	}
}

func TestImportMarkdownFileCreatesEditableNote(t *testing.T) {
	a, _ := noteTestApp(t)
	mdPath := filepath.Join(t.TempDir(), "reading.md")
	if err := os.WriteFile(mdPath, []byte("# 精读总结\n\n| 维度 | 内容 |\n| --- | --- |\n| 方法 | **对比学习** |\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{mdPath}, nil
	}

	tt := ui.NewTester(a.view, 1600, 900)
	frames(tt, 2)
	a.importMarkdownNote(false)
	frames(tt, 3)

	if a.ned == nil || a.ned.note.ReadOnly {
		t.Fatalf("imported markdown note should be editable; ned=%+v", a.ned)
	}
	if !strings.Contains(a.ned.saved, "精读总结") || !strings.Contains(a.ned.saved, "对比学习") {
		t.Fatalf("imported markdown note HTML missing content: %s", a.ned.saved)
	}
}

func TestNoteTemplatesManagerViewCRUDAndZoteroImport(t *testing.T) {
	a, _ := noteTestApp(t)
	a.ntplReload()

	// Configure a fake Zotero Better Notes detection returning 1 custom template.
	bnTpl := note.ParseBetterNotesTemplate("[Item] Zotero精读", `// @default-begin
<h1 style="color: #193c47">${topItem.getField("title")}</h1>
<p>作者：${topItem.getCreators().map(c => c.lastName).join(", ")}</p>
// @default-end`)
	a.ntpl.detectZoteroFn = func() ([]note.Template, string, error) {
		return []note.Template{bnTpl}, "/fake/prefs.js", nil
	}

	tt := ui.NewTester(a.noteTemplatesView, 900, 640)
	frames(tt, 3)

	// Built-in templates should be listed.
	for _, want := range []string{"文献精读笔记", "文献阅读日志", "主题/读书卡片"} {
		if !tt.HasText(want) {
			t.Fatalf("template manager missing built-in %q; texts=%v", want, tt.Texts())
		}
	}

	// Click "从 Zotero 导入模板".
	if err := tt.Click("从 Zotero 导入模板"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if !tt.HasText("[Item] Zotero精读") {
		t.Fatalf("imported Zotero template not shown; texts=%v", tt.Texts())
	}

	// Click "新建模板", insert a variable chip, and save.
	if err := tt.Click("新建模板"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	beforeLen := len(a.ntpl.editContent)
	if err := tt.Click("DOI"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if len(a.ntpl.editContent) <= beforeLen || !strings.Contains(a.ntpl.editContent, "{{doi}}") {
		t.Fatalf("variable chip did not append {{doi}}: %q", a.ntpl.editContent)
	}
	if err := tt.Click("保存模板"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)

	// Reload from prefs and confirm both custom and Zotero templates persisted.
	loaded, _ := a.loadNoteTemplates()
	var hasZotero, hasNew bool
	for _, tpl := range loaded {
		if tpl.Name == "[Item] Zotero精读" {
			hasZotero = true
		}
		if tpl.Name == "新建笔记模板" && strings.Contains(tpl.Content, "{{doi}}") {
			hasNew = true
		}
	}
	if !hasZotero || !hasNew {
		t.Fatalf("templates did not persist (hasZotero=%v hasNew=%v): %+v", hasZotero, hasNew, loaded)
	}

	// Import a Better Notes YAML template file via file dialog.
	ymlPath := filepath.Join(t.TempDir(), "bn.yml")
	if err := os.WriteFile(ymlPath, []byte("name: \"[Text] 每日复盘\"\ncontent: |-\n  // @use-markdown\n  # 每日复盘 {{today}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.imp.openDlg = func(mygo.OpenDialogOptions) ([]string, error) {
		return []string{ymlPath}, nil
	}
	if err := tt.Click("导入 YAML / MD 文件…"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if !tt.HasText("[Text] 每日复盘") {
		t.Fatalf("imported YAML template not shown; texts=%v", tt.Texts())
	}

	// Verify dark mode renders cleanly.
	tt.SetDark(true)
	frames(tt, 2)
	if tt.Image() == nil {
		t.Fatal("dark mode image nil")
	}
}
