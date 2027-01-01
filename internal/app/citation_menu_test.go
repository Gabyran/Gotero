package app

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/i18n"
	"gotero/internal/platform"
)

func citationMenu(t *testing.T, a *App) []*mygo.MenuItem {
	t.Helper()
	top := menuByLabel(a.menuBarItems(), tr("引用"))
	if top == nil {
		t.Fatalf("no citation menu: %v", menuLabels(a.menuBarItems()))
	}
	return top.Submenu
}

func chooseCitation(t *testing.T, a *App, label string) {
	t.Helper()
	it := menuByLabel(citationMenu(t, a), label)
	if it == nil || it.Click == nil {
		t.Fatalf("%q cannot be chosen: %v", label, menuLabels(citationMenu(t, a)))
	}
	it.Click(it, nil)
}

func TestCitationMenuGathersWritingAndExporting(t *testing.T) {
	a := emptyApp(t)
	a.menuOS = platform.Darwin
	if got, want := strings.Join(menuLabels(a.menuBarItems()), "|"), "Gotero|文件|编辑|视图|前往|引用|工具|窗口|帮助"; got != want {
		t.Fatalf("menu bar = %s, want %s", got, want)
	}
	menu := citationMenu(t, a)
	want := "复制引文|复制参考文献|创建参考文献表…|-|导入…|从剪贴板导入|导出所选条目…|导出文库…|自动导出为 .bib…|-|引用样式…|.bib 字段…|-|RTF 扫描|Word 插件…"
	if got := strings.Join(menuLabels(menu), "|"); got != want {
		t.Fatalf("citation menu = %s, want %s", got, want)
	}
	for label, keys := range map[string]string{
		"复制引文":   "CmdOrCtrl+Shift+A",
		"复制参考文献": "CmdOrCtrl+Shift+C",
		"导入…":    "CmdOrCtrl+Shift+I",
		"从剪贴板导入": "CmdOrCtrl+Shift+Alt+I",
	} {
		if it := menuByLabel(menu, label); it.Accelerator != keys {
			t.Errorf("%s shows %q, want %q", label, it.Accelerator, keys)
		}
	}
	file := a.fileMenuItems()
	for _, label := range []string{"导入…", "从剪贴板导入", "导出文库…"} {
		if menuByLabel(file, label) == nil {
			t.Errorf("文件 lost %s: %v", label, menuLabels(file))
		}
	}
}

func TestCitationMenuHidesWordWhereThereIsNone(t *testing.T) {
	for goos, want := range map[string]bool{platform.Windows: true, platform.Linux: false} {
		a := emptyApp(t)
		a.menuOS = goos
		menu := citationMenu(t, a)
		if got := menuByLabel(menu, "Word 插件…") != nil; got != want {
			t.Errorf("%s: Word 插件… shown = %v, want %v", goos, got, want)
		}
		if last := menu[len(menu)-1]; last.Type == mygo.MenuItemSeparator {
			t.Errorf("%s: the menu ends with a line", goos)
		}
	}
}

func TestCitationMenuActsOnTheChosenItems(t *testing.T) {
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	chosen := f.a.sig().selID.Peek()
	chooseCitation(t, f.a, "导出所选条目…")
	if d := f.a.imp.exp; d == nil || len(d.ids) != 1 || d.ids[0] != chosen {
		t.Fatalf("export dialog = %+v, want item %d", d, chosen)
	}
	chooseCitation(t, f.a, "创建参考文献表…")
	if ids := f.a.bib.ids; len(ids) != 1 || ids[0] != chosen {
		t.Fatalf("bibliography of %v, want item %d", ids, chosen)
	}
}

func TestCitationMenuAsksForAnItemFirst(t *testing.T) {
	a := emptyApp(t)
	for _, label := range []string{"导出所选条目…", "创建参考文献表…"} {
		a.setStatus("")
		chooseCitation(t, a, label)
		if got := a.status; got != "先选一条条目" {
			t.Errorf("%s with nothing chosen says %q", label, got)
		}
	}
	if a.imp.exp != nil {
		t.Error("an empty export opened")
	}
}

func TestCitationMenuOpensItsSettings(t *testing.T) {
	a := emptyApp(t)
	a.menuOS = platform.Darwin
	opened := 0
	a.openSettingsFn = func() { opened++ }
	for _, label := range []string{"引用样式…", "Word 插件…"} {
		a.set.pane = paneGeneral
		chooseCitation(t, a, label)
		if a.set.pane != paneCite {
			t.Errorf("%s opened settings page %d", label, a.set.pane)
		}
	}
	if opened != 2 {
		t.Errorf("settings opened %d times, want 2", opened)
	}
	chooseCitation(t, a, ".bib 字段…")
	if a.imp.fields == nil {
		t.Error(".bib 字段… did not open the fields")
	}
}

func TestCitationMenuShowsInTheWindowOnWindows(t *testing.T) {
	a := testApp(t)
	a.menuOS = platform.Windows
	tt := newV1Tester(t, a.winChromeTestView, 1400, 800)
	tt.SetScale(2)
	stepFrames(tt, 4)
	if err := tt.Click("引用"); err != nil {
		t.Fatal(err)
	}
	stepFrames(tt, 3)
	for _, want := range []string{"复制引文", "自动导出为 .bib…", ".bib 字段…", "RTF 扫描"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q: %v", want, tt.Texts())
		}
	}
	saveTestShot(t, tt, "citation-menu.png")
	tt.Key(0, ui.KeyEscape)
}

func TestCitationMenuInEnglish(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)
	a := emptyApp(t)
	a.menuOS = platform.Darwin
	want := "Copy Citation|Copy Bibliography|Create Bibliography…|-|Import…|Import from Clipboard|Export Selected Items…|Export Library…|Auto-Export as .bib…|-|Citation Styles…|.bib Fields…|-|RTF Scan|Word Plugin…"
	if got := strings.Join(menuLabels(citationMenu(t, a)), "|"); got != want {
		t.Fatalf("citation menu = %s, want %s", got, want)
	}
}

func TestCitationMenuOpensSettingsFromAnotherWindow(t *testing.T) {
	a := emptyApp(t)
	opened := 0
	a.openSettingsFn = func() { opened++ }
	b := a.openMainWindow(newWindowOptions{})
	a.menuOS, b.menuOS = platform.Darwin, platform.Darwin
	for _, label := range []string{"引用样式…", "Word 插件…"} {
		a.set.pane = paneGeneral
		chooseCitation(t, b, label)
		if a.set.pane != paneCite {
			t.Errorf("%s in the second window left the settings on page %d, want %d", label, a.set.pane, paneCite)
		}
	}
	if opened != 2 {
		t.Errorf("settings opened %d times, want 2", opened)
	}
}

func TestCitationMenuSettingsBeforeTheWindowIsReady(t *testing.T) {
	a := emptyApp(t)
	a.openSettingsFn = nil
	chooseCitation(t, a, "引用样式…")
	if a.set.pane != paneCite {
		t.Errorf("settings page %d, want %d", a.set.pane, paneCite)
	}
}

func TestCitationMenuDialogsShowWhileReading(t *testing.T) {
	for label, title := range map[string]string{"创建参考文献表…": "生成参考文献", "RTF 扫描": "RTF 扫描"} {
		t.Run(label, func(t *testing.T) {
			a, atts := tabsApp(t, 1)
			tt := newV1Tester(t, a.rootView, 1100, 800)
			settle(tt, 4)
			a.choose(a.sig().items.Peek()[0].ID)
			a.openTab(atts[0])
			settle(tt, 6)
			if a.currentRootMode().kind != "pdf" || tt.HasText(title) {
				t.Fatalf("not reading: mode %q, texts %v", a.currentRootMode().kind, tt.Texts())
			}
			chooseCitation(t, a, label)
			settle(tt, 6)
			if !tt.HasText(title) {
				t.Errorf("%s shows nothing in the reader: %v", label, tt.Texts())
			}
		})
	}
}

func TestCitationMenuTellsCitationFromBibliography(t *testing.T) {
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	var asked []bool
	f.a.imp.clip = func(cite.Content) error { return nil }
	f.a.imp.quote = func(_ context.Context, _ []map[string]any, citation bool) (*cite.Content, error) {
		asked = append(asked, citation)
		return &cite.Content{Text: "x"}, nil
	}
	chooseCitation(t, f.a, "复制引文")
	f.a.settle()
	chooseCitation(t, f.a, "复制参考文献")
	f.a.settle()
	if len(asked) != 2 || !asked[0] || asked[1] {
		t.Errorf("asked for citations %v, want [true false]", asked)
	}
}

func TestCitationMenuExportsTheWholeLibrary(t *testing.T) {
	f := newLibFixture(t)
	f.click("Arco de la niebla")
	chooseCitation(t, f.a, "导出文库…")
	if d := f.a.imp.exp; d == nil || len(d.ids) != 4 || !d.colls {
		t.Errorf("export dialog = %+v, want all 4 items", d)
	}
}

func TestCitationMenuStartsFromTheOpenCollection(t *testing.T) {
	f := newLibFixture(t)
	if got := f.a.currentCollectionID(); got != 0 {
		t.Errorf("in the library: collection %d, want 0", got)
	}
	f.click("Poesía")
	if got := f.a.currentCollectionID(); got != f.coll["POESIA01"] {
		t.Errorf("in Poesía: collection %d, want %d", got, f.coll["POESIA01"])
	}
}

func TestCitationMenuRefusesToExportABareAttachment(t *testing.T) {
	f := newLibFixture(t)
	if err := f.a.st.Exec(`UPDATE items SET parent=0, listable=1 WHERE key='ATTAAAAA'`); err != nil {
		t.Fatal(err)
	}
	f.a.invalidateLibCache()
	f.a.reload()
	f.tt.Frame()
	f.a.choose(f.item["ATTAAAAA"])
	if _, ok := f.a.index[f.item["ATTAAAAA"]]; !ok {
		t.Fatal("the attachment is not listed on its own")
	}
	chooseCitation(t, f.a, "导出所选条目…")
	if f.a.imp.exp != nil {
		t.Error("an export with nothing in it opened")
	}
	if got := f.a.status; got != "先选一条条目" {
		t.Errorf("status %q", got)
	}
}
