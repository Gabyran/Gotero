package app

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/i18n"
	"gotero/internal/store"
)

func z11TabContentSettle(tt *ui.Tester, n int) {
	for range n {
		tt.Frame()
	}
}

func z11TabContentScrollAndClick(t *testing.T, tt *ui.Tester, mods ui.Modifiers, label string) {
	t.Helper()
	b, ok := tt.Find(label)
	if !ok {
		t.Fatalf("element %q not found; texts=%v", label, tt.Texts())
	}
	if b.Y < 40 || b.Y+b.H > 680 {
		tt.Scroll(ui.Point{X: 460, Y: 360}, 0, b.Y-360)
		tt.Frame()
		b, ok = tt.Find(label)
		if !ok {
			t.Fatalf("element %q not found after scroll", label)
		}
	}
	if mods != 0 {
		tt.HoldModifiers(mods)
		defer tt.HoldModifiers(0)
	}
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q failed: %v", label, err)
	}
}

func TestZ11TabContentContractSignatures(t *testing.T) {
	var (
		_ advOpenTarget = advOpenDialog
		_ advOpenTarget = advOpenTab
		_ advOpenTarget = advOpenWindow

		_ func(ui.Modifiers) advOpenTarget          = advTargetFor
		_ func(*App)                                = (*App).advSearchButton
		_ func(*App, advOpenTarget, string, string) = (*App).openAdvancedIn
		_ func(*App, string, string)                = (*App).prefillAdvanced
		_ func(*App, int64) *readerTab              = (*App).openNoteTab
		_ func(*App, int64) *App                    = (*App).openNoteWindow
		_ func(*App, *readerTab)                    = (*App).noteTabView
		_ func(*App, int, int)                      = (*App).movePaneSection
		_ func(*App)                                = (*App).settingsTabsWindows
	)

	if tabBodies[tabNote] == nil {
		t.Fatal("tabBodies[tabNote] not registered")
	}
	if tabBodies[tabAdvanced] == nil {
		t.Fatal("tabBodies[tabAdvanced] not registered")
	}
	if len(quickSearchTrailing) == 0 {
		t.Fatal("quickSearchTrailing has no registered buttons")
	}
}

func TestZ11TabContentAdvSearchEntryAndPrefill(t *testing.T) {
	if advTargetFor(0) != advOpenDialog {
		t.Fatalf("advTargetFor(0) = %v, want advOpenDialog", advTargetFor(0))
	}
	if advTargetFor(ui.Cmd) != advOpenTab {
		t.Fatalf("advTargetFor(Cmd) = %v, want advOpenTab", advTargetFor(ui.Cmd))
	}
	if advTargetFor(ui.Ctrl) != advOpenTab {
		t.Fatalf("advTargetFor(Ctrl) = %v, want advOpenTab", advTargetFor(ui.Ctrl))
	}
	if advTargetFor(ui.Shift) != advOpenWindow {
		t.Fatalf("advTargetFor(Shift) = %v, want advOpenWindow", advTargetFor(ui.Shift))
	}

	env := z11WinNewEnv(t)
	a := env.a
	tt := newV1Tester(t, a.rootView, 1240, 800)
	z11TabContentSettle(tt, 4)

	a.setQuickText("title:Quantum")
	tt.Frame()

	if err := tt.Click("高级搜索…"); err != nil {
		t.Fatalf("click adv search button failed: %v", err)
	}
	z11TabContentSettle(tt, 2)
	if len(a.tabs().list) != 0 {
		t.Fatalf("normal click should open dialog without adding tab, got %d tabs", len(a.tabs().list))
	}
	if len(a.windows().apps) != 1 {
		t.Fatalf("normal click should not open new window, got %d windows", len(a.windows().apps))
	}

	a.setQuickText("tag:physics title:Quantum")
	tt.Frame()

	clickWith(tt, ui.Cmd, "高级搜索…")
	z11TabContentSettle(tt, 4)

	if a.srch.text != "tag:physics title:Quantum" {
		t.Fatalf("source quick search text mutated: %q", a.srch.text)
	}
	if len(a.tabs().list) != 1 || a.tabs().cur == nil || a.tabs().cur.kind != tabAdvanced {
		t.Fatalf("Cmd+click should open 1 tabAdvanced tab, got list=%d cur=%+v", len(a.tabs().list), a.tabs().cur)
	}
	if len(a.srch.adv.conds) < 2 {
		t.Fatalf("expected >= 2 prefilled syntax conditions, got %+v", a.srch.adv.conds)
	}
	if !a.srch.adv.ran || len(a.srch.adv.results) != 2 {
		t.Fatalf("expected 2 Quantum+physics results, got ran=%v results=%+v", a.srch.adv.ran, a.srch.adv.results)
	}
	if !tt.HasText("高级搜索") || !tt.HasText("2 个条目") {
		t.Fatalf("adv tab body did not render expected results: %v", tt.Texts())
	}

	a.selectTab(nil)
	z11TabContentSettle(tt, 3)
	a.setQuickText("author:Dirac")
	tt.Frame()
	clickWith(tt, ui.Cmd, "高级搜索…")
	z11TabContentSettle(tt, 4)

	advCount := 0
	for _, tab := range a.tabs().list {
		if tab != nil && tab.kind == tabAdvanced {
			advCount++
		}
	}
	if advCount != 1 {
		t.Fatalf("second Cmd+click created duplicate tabAdvanced: count=%d", advCount)
	}
	if a.tabs().cur == nil || a.tabs().cur.kind != tabAdvanced {
		t.Fatalf("second Cmd+click did not switch back to tabAdvanced: cur=%+v", a.tabs().cur)
	}
	if len(a.srch.adv.results) != 1 || a.srch.adv.results[0].Title != "Quantum Mechanics Primer" {
		t.Fatalf("second Cmd+click did not refresh prefill: %+v", a.srch.adv.results)
	}

	a.selectTab(nil)
	z11TabContentSettle(tt, 3)
	a.setQuickText("Gibbs")
	a.setQuickMode(store.ModeFields)
	tt.Frame()
	clickWith(tt, ui.Shift, "高级搜索…")
	z11TabContentSettle(tt, 4)

	if len(a.windows().apps) != 2 {
		t.Fatalf("Shift+click should open new main window, got %d windows", len(a.windows().apps))
	}
	if a.srch.text != "Gibbs" {
		t.Fatalf("Shift+click mutated source quick search: %q", a.srch.text)
	}
	w2 := a.windows().apps[1]
	if w2.tabs().cur == nil || w2.tabs().cur.kind != tabAdvanced {
		t.Fatalf("new window active tab should be tabAdvanced, got %+v", w2.tabs().cur)
	}
	if !w2.srch.adv.ran || len(w2.srch.adv.results) != 1 || w2.srch.adv.results[0].Title != "Statistical Thermodynamics" {
		t.Fatalf("new window prefill search mismatch: ran=%v results=%+v", w2.srch.adv.ran, w2.srch.adv.results)
	}
	ttW2 := newV1Tester(t, w2.rootView, 1100, 760)
	z11TabContentSettle(ttW2, 4)
	if !ttW2.HasText("1 个条目") || !ttW2.HasText("Statistical Thermodynamics") {
		t.Fatalf("new window adv tab did not render prefilled result: %v", ttW2.Texts())
	}

	a.prefillAdvanced("author:Dirac or author:Gibbs", store.ModeTitleCreatorYear)
	if !a.srch.adv.any || len(a.srch.adv.results) != 2 {
		t.Fatalf("OR syntax prefill mismatch: any=%v results=%+v", a.srch.adv.any, a.srch.adv.results)
	}
}

func TestZ11TabContentNoteTabWindowMenuAndSync(t *testing.T) {
	a, _ := noteTestApp(t)
	_ = z11WinInstallFakeFactory(a)
	standaloneID := addSyncedNote(t, a, "NOTE0003", "", `<div data-schema-version="9"><p>独立可编辑笔记</p></div>`)
	childID := itemIDByKey(t, a, "NOTE0001")

	b := a.openNoteWindow(standaloneID)
	if b == nil || b == a {
		t.Fatal("openNoteWindow returned nil or same app")
	}
	if !b.tabs().noHome {
		t.Fatal("openNoteWindow must set NoHome: true")
	}
	if len(b.tabs().list) != 1 || b.tabs().cur == nil || b.tabs().cur.kind != tabNote || b.tabs().cur.item != standaloneID {
		t.Fatalf("openNoteWindow tabs = %+v cur = %+v", b.tabs().list, b.tabs().cur)
	}
	ttB := newV1Tester(t, b.rootView, 1000, 720)
	z11TabContentSettle(ttB, 4)

	if _, ok := ttB.Find("标签栏"); !ok {
		t.Fatalf("note window missing full tab bar: %v", ttB.Texts())
	}
	if b.ned == nil || b.ned.id != standaloneID || b.ned.note.ReadOnly || b.ned.viewOnly {
		t.Fatalf("note window editor not editable: ned=%+v", b.ned)
	}
	if !ttB.HasText("独立可编辑笔记") {
		t.Fatalf("note window missing note content: %v", ttB.Texts())
	}

	ttA := newV1Tester(t, a.rootView, 1100, 760)
	z11TabContentSettle(ttA, 4)

	noteTab := a.openNoteTab(standaloneID)
	if noteTab == nil || noteTab.kind != tabNote || noteTab.item != standaloneID {
		t.Fatalf("openNoteTab returned %+v", noteTab)
	}
	z11TabContentSettle(ttA, 4)
	if a.ned == nil || a.ned.id != standaloneID {
		t.Fatalf("noteTabView did not initialize a.ned for note %d", standaloneID)
	}

	againTab := a.openNoteTab(standaloneID)
	if againTab != noteTab {
		t.Fatalf("openNoteTab duplicated tab for same note: %p vs %p", againTab, noteTab)
	}

	a.ned.doc.SetText(richtext.ParseHTML("<p>跨标签切走前自动保存</p>"))
	a.ned.dirty = true
	a.selectTab(nil)
	z11TabContentSettle(ttA, 4)

	savedText := storedNote(t, a, standaloneID)
	if !strings.Contains(savedText, "跨标签切走前自动保存") {
		t.Fatalf("switching away from note tab did not flush to DB: %q", savedText)
	}

	a.selectTab(noteTab)
	z11TabContentSettle(ttA, 4)
	a.ned.doc.SetText(richtext.ParseHTML("<p>双窗同步更新正文</p>"))
	a.ned.dirty = true
	a.saveNote()
	z11TabContentSettle(ttA, 2)
	z11TabContentSettle(ttB, 4)

	if b.ned == nil || !strings.Contains(b.ned.doc.Text().String(), "双窗同步更新正文") {
		t.Fatalf("window B did not sync after window A saved: %q", b.ned.doc.Text().String())
	}
	if !ttB.HasText("双窗同步更新正文") {
		t.Fatalf("window B UI did not render synced text: %v", ttB.Texts())
	}

	var targetID int64 = childID
	ttMenu := newV1Tester(t, func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Button("笔记右键入口").PopoverMenu(func(m *ui.Menu) {
				a.itemMenu(m, targetID)
			})
		})
	}, 400, 300)
	z11TabContentSettle(ttMenu, 2)
	if err := ttMenu.RightClick("笔记右键入口"); err != nil {
		t.Fatal(err)
	}
	z11TabContentSettle(ttMenu, 2)
	menuItems := shownMenu(ttMenu)
	if !slices.Contains(menuItems, "在新标签页中打开") || !slices.Contains(menuItems, "在新窗口中打开") {
		t.Fatalf("note context menu missing open in tab/window: %v texts=%v menu=%v", menuItems, ttMenu.Texts(), ttMenu.Menu())
	}
	if err := ttMenu.Click("在新标签页中打开"); err != nil {
		t.Fatal(err)
	}
	z11TabContentSettle(ttMenu, 2)
	if a.tabs().cur == nil || a.tabs().cur.kind != tabNote || a.tabs().cur.item != childID {
		t.Fatalf("clicking 在新标签页中打开 did not open child note tab: cur=%+v", a.tabs().cur)
	}
}

func TestZ11TabContentPaneSectionOrdering(t *testing.T) {
	a := detailPaneTestApp(t)
	_ = z11WinInstallFakeFactory(a)
	tt := newV1Tester(t, func() { wp2bHarnessView(a) }, 1400, 800)
	tt.Frame()

	if err := tt.Click("Attention Is All You Need"); err != nil {
		t.Fatal(err)
	}
	z11TabContentSettle(tt, 4)

	navInfoBefore, ok1 := tt.Find("跳到信息")
	navTagsBefore, ok2 := tt.Find("跳到标签")
	secInfoBefore, ok3 := tt.Find("信息")
	secTagsBefore, ok4 := tt.Find("标签")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		t.Fatalf("missing initial nav/section bounds: %v %v %v %v", ok1, ok2, ok3, ok4)
	}
	if navInfoBefore.Y >= navTagsBefore.Y || secInfoBefore.Y >= secTagsBefore.Y {
		t.Fatalf("expected info above tags initially: nav=(%v,%v) sec=(%v,%v)", navInfoBefore.Y, navTagsBefore.Y, secInfoBefore.Y, secTagsBefore.Y)
	}

	if err := tt.RightClick("跳到信息"); err != nil {
		t.Fatal(err)
	}
	z11TabContentSettle(tt, 2)
	infoMenu := shownMenu(tt)
	if !slices.Contains(infoMenu, "上移") || !slices.Contains(infoMenu, "下移") {
		t.Fatalf("pane nav context menu missing move items: %v", infoMenu)
	}
	if upItem, ok := tt.AccessByRole(ui.RoleMenuItem, "上移"); !ok || !upItem.Disabled {
		t.Fatalf("first section should disable 上移: %+v ok=%v", upItem, ok)
	}
	if downItem, ok := tt.AccessByRole(ui.RoleMenuItem, "下移"); !ok || downItem.Disabled {
		t.Fatalf("first section should enable 下移: %+v ok=%v", downItem, ok)
	}
	tt.Key(0, ui.KeyEscape)
	z11TabContentSettle(tt, 2)

	if err := tt.RightClick("跳到标签"); err != nil {
		t.Fatal(err)
	}
	z11TabContentSettle(tt, 2)
	if downItem, ok := tt.AccessByRole(ui.RoleMenuItem, "下移"); !ok || !downItem.Disabled {
		t.Fatalf("last section should disable 下移: %+v ok=%v", downItem, ok)
	}
	tt.Key(0, ui.KeyEscape)
	z11TabContentSettle(tt, 2)

	a.movePaneSection(secInfo, -1)
	if got := a.paneOrder(); got[0] != secInfo {
		t.Fatalf("first section should not move up: %v", got)
	}

	for a.paneOrder()[1] != secTags {
		if err := tt.RightClick("跳到标签"); err != nil {
			t.Fatal(err)
		}
		z11TabContentSettle(tt, 2)
		if err := tt.Click("上移"); err != nil {
			t.Fatal(err)
		}
		z11TabContentSettle(tt, 3)
	}

	navTagsAfter, _ := tt.Find("跳到标签")
	navRelAfter, _ := tt.Find("跳到相关")
	secTagsAfter, _ := tt.Find("标签")
	secRelAfter, _ := tt.Find("相关")
	if navTagsAfter.Y >= navRelAfter.Y || secTagsAfter.Y >= secRelAfter.Y {
		t.Fatalf("expected tags moved above related in both nav and detail: nav=(%v,%v) sec=(%v,%v)",
			navTagsAfter.Y, navRelAfter.Y, secTagsAfter.Y, secRelAfter.Y)
	}

	b := a.openMainWindow(newWindowOptions{})
	if !slices.Equal(b.paneOrder(), a.paneOrder()) {
		t.Fatalf("new window did not inherit pane order: got %v, want %v", b.paneOrder(), a.paneOrder())
	}
	origA := slices.Clone(a.paneOrder())
	b.movePaneSection(secInfo, 1)
	if slices.Equal(b.paneOrder(), origA) {
		t.Fatalf("moving section in window B did not change B order: %v", b.paneOrder())
	}
	if !slices.Equal(a.paneOrder(), origA) {
		t.Fatalf("moving section in window B mutated window A order: %v vs %v", a.paneOrder(), origA)
	}

	if err := a.setWinPref(prefPaneOrder, "bogus,tags,tags,999,info"); err != nil {
		t.Fatal(err)
	}
	cleaned := a.paneOrder()
	if len(cleaned) != len(defaultPaneSectionOrder) {
		t.Fatalf("cleaned paneOrder len = %d, want %d: %v", len(cleaned), len(defaultPaneSectionOrder), cleaned)
	}
	if cleaned[0] != secTags || cleaned[1] != secInfo {
		t.Fatalf("cleaned paneOrder prefix = %v, want [tags, info, ...]", cleaned)
	}
	for _, want := range defaultPaneSectionOrder {
		if !slices.Contains(cleaned, want) {
			t.Fatalf("cleaned paneOrder missing %d: %v", want, cleaned)
		}
	}
}

func TestZ11TabContentSettingsTabsAndWindowsAndI18n(t *testing.T) {
	a, tt := settingsTester(t)
	_ = z11WinInstallFakeFactory(a)
	b := a.openMainWindow(newWindowOptions{})

	for _, want := range []string{
		"标签页与窗口",
		"启动时恢复上次的窗口和标签页",
		"新标签页位置",
		"末尾",
		"当前标签之后",
		"拖动时悬停切换标签页",
		"允许快捷键关闭固定标签页",
	} {
		if !tt.HasText(want) {
			t.Fatalf("settings General missing %q: %v", want, tt.Texts())
		}
	}

	if !a.st.PrefBool(prefWindowsRestoreSession, true) {
		t.Fatal("windows.restoreSession default should be true")
	}
	if a.winPref(prefTabsNewPosition, "end") != "end" {
		t.Fatal("tabs.newPosition default should be end")
	}
	if a.winPref(prefTabsDragSwitch, "true") != "true" {
		t.Fatal("tabs.dragSwitch default should be true")
	}
	if a.winPref(prefTabsClosePinned, "false") != "false" {
		t.Fatal("tabs.closePinned default should be false")
	}

	z11TabContentScrollAndClick(t, tt, 0, "启动时恢复上次的窗口和标签页")
	tt.Frame()
	if a.st.PrefBool(prefWindowsRestoreSession, true) {
		t.Fatal("toggling windows.restoreSession did not write false")
	}
	if b.winPref(prefWindowsRestoreSession, "true") != "false" {
		t.Fatal("windows.restoreSession did not sync to open window B")
	}

	z11TabContentScrollAndClick(t, tt, 0, "当前标签之后")
	tt.Frame()
	if got := a.st.Pref(prefTabsNewPosition, ""); got != "after" {
		t.Fatalf("tabs.newPosition = %q, want after", got)
	}
	if got := b.winPref(prefTabsNewPosition, ""); got != "after" {
		t.Fatalf("window B tabs.newPosition = %q, want after", got)
	}
	for _, k := range []string{prefWindowsRestoreSession, prefTabsNewPosition, prefTabsDragSwitch, prefTabsClosePinned} {
		if _, frozen := b.conf[k]; frozen {
			t.Fatalf("global pref %q must not be frozen into secondary window conf: %+v", k, b.conf)
		}
	}

	t1 := &readerTab{key: "lib:1", kind: tabLibrary, title: "Lib 1", lib: &libTabState{Nav: "lib"}}
	t2 := &readerTab{key: "lib:2", kind: tabLibrary, title: "Lib 2", lib: &libTabState{Nav: "lib"}}
	t3 := &readerTab{key: "lib:3", kind: tabLibrary, title: "Lib 3", lib: &libTabState{Nav: "lib"}}
	b.insertNewTab(t1)
	b.insertNewTab(t2)
	b.selectTab(t2)
	b.insertNewTab(t3)
	if idx := b.tabIndex(t3); idx != b.tabIndex(t2)+1 || idx != 1 {
		t.Fatalf("new tab inserted at index %d with tabs.newPosition=after, want 1 (after t2 at %d)", idx, b.tabIndex(t2))
	}

	z11TabContentScrollAndClick(t, tt, 0, "拖动时悬停切换标签页")
	tt.Frame()
	if a.st.PrefBool(prefTabsDragSwitch, true) {
		t.Fatal("toggling tabs.dragSwitch did not write false")
	}
	if b.winPref(prefTabsDragSwitch, "true") != "false" {
		t.Fatal("tabs.dragSwitch did not sync to open window B")
	}

	z11TabContentScrollAndClick(t, tt, 0, "允许快捷键关闭固定标签页")
	tt.Frame()
	if !a.st.PrefBool(prefTabsClosePinned, false) {
		t.Fatal("toggling tabs.closePinned did not write true")
	}
	if b.winPref(prefTabsClosePinned, "false") != "true" {
		t.Fatal("tabs.closePinned did not sync to open window B")
	}

	b.setTabPinned(t1, true)
	b.requestCloseTab(t1, true)
	if b.tabIndex(t1) >= 0 {
		t.Fatal("closing pinned tab with shortcut failed after enabling tabs.closePinned")
	}

	env := z11WinNewEnv(t)
	eApp := env.a
	eApp.openTab(env.atts[0])
	sec := eApp.openMainWindow(newWindowOptions{})
	sec.openTab(env.atts[1])
	eApp.saveWindowSession()
	savedSess := eApp.st.Pref(windowSessionPref, "")
	if savedSess == "" {
		t.Fatal("expected saved windows.session")
	}
	if err := eApp.st.SetPref(prefWindowsRestoreSession, "false"); err != nil {
		t.Fatal(err)
	}

	rOff, _, _ := z11WinOpenAppAt(t, env.dir)
	if len(rOff.windows().apps) != 1 || len(rOff.tabs().list) != 0 {
		t.Fatalf("restoreSession=false opened apps=%d tabs=%d, want 1 window and 0 tabs", len(rOff.windows().apps), len(rOff.tabs().list))
	}
	if got := rOff.st.Pref(windowSessionPref, ""); got != savedSess {
		t.Fatalf("restoreSession=false deleted/modified windows.session: got %q, want %q", got, savedSess)
	}
	if err := rOff.st.SetPref(prefWindowsRestoreSession, "true"); err != nil {
		t.Fatal(err)
	}
	rOn, _, _ := z11WinOpenAppAt(t, env.dir)
	if len(rOn.windows().apps) != 2 {
		t.Fatalf("re-enabling restoreSession should restore 2 windows, got %d", len(rOn.windows().apps))
	}

	prevLang := i18n.Requested()
	t.Cleanup(func() {
		_ = a.setUILanguage(prevLang)
	})
	if err := a.setUILanguage(i18n.EnUS); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hanRe := regexp.MustCompile(`[\p{Han}]`)
	for _, wantEn := range []string{
		"Tabs and Windows",
		"Restore windows and tabs from last session at startup",
		"New tab position",
		"End",
		"After current tab",
		"Switch tabs when hovering during drag",
		"Allow closing pinned tabs with keyboard shortcut",
	} {
		if !tt.HasText(wantEn) {
			t.Fatalf("en-US settings missing %q: %v", wantEn, tt.Texts())
		}
	}
	for _, txt := range tt.Texts() {
		if hanRe.MatchString(txt) {
			t.Fatalf("en-US settings still contains Han characters: %q (all=%v)", txt, tt.Texts())
		}
	}
}

func TestZ11TabContentRestoredTitlesAndAdvCrossWindowAndNoteToReaderFlush(t *testing.T) {
	env := z11WinNewEnv(t)
	a := env.a
	noteID := addSyncedNote(t, a, "NOTEZ11A", "", `<div data-schema-version="9"><p>持久化的笔记标题</p></div>`)

	ttA := newV1Tester(t, a.rootView, 1240, 800)
	z11TabContentSettle(ttA, 4)

	noteTab := a.openNoteTab(noteID)
	z11TabContentSettle(ttA, 4)
	a.ned.doc.SetText(richtext.ParseHTML("<p>切阅读器前自动保存</p>"))
	a.ned.dirty = true
	a.openTab(env.atts[0])
	z11TabContentSettle(ttA, 4)

	if got := storedNote(t, a, noteID); !strings.Contains(got, "切阅读器前自动保存") {
		t.Fatalf("switching from note tab to reader tab did not flush note to DB: %q", got)
	}

	a.selectTab(nil)
	z11TabContentSettle(ttA, 3)
	a.setQuickText("title:Quantum")
	ttA.Frame()
	clickWith(ttA, ui.Cmd, "高级搜索…")
	z11TabContentSettle(ttA, 4)
	if len(a.srch.adv.results) != 2 {
		t.Fatalf("expected 2 Quantum results before move/restart, got %+v", a.srch.adv.results)
	}

	a.selectTab(nil)
	z11TabContentSettle(ttA, 3)
	a.saveWindowSession()

	rApp, _, _ := z11WinOpenAppAt(t, env.dir)
	if rApp.tabs().cur != nil {
		t.Fatalf("expected home tab active after restart, got %+v", rApp.tabs().cur)
	}
	var restoredNote, restoredAdv *readerTab
	for _, tab := range rApp.tabs().list {
		if tab == nil {
			continue
		}
		switch tab.kind {
		case tabNote:
			restoredNote = tab
		case tabAdvanced:
			restoredAdv = tab
		}
	}
	if restoredNote == nil || restoredNote.title != "切阅读器前自动保存" {
		t.Fatalf("restored inactive note tab title = %+v, want 切阅读器前自动保存", restoredNote)
	}
	if restoredAdv == nil || restoredAdv.title != tr("高级搜索") {
		t.Fatalf("restored inactive adv tab title = %+v, want %q", restoredAdv, tr("高级搜索"))
	}
	ttRestored := newV1Tester(t, rApp.rootView, 1240, 800)
	z11TabContentSettle(ttRestored, 4)
	if !ttRestored.HasText("切阅读器前自动保存") || !ttRestored.HasText("高级搜索") {
		t.Fatalf("restored tab bar missing real titles: %v", ttRestored.Texts())
	}

	rApp.selectTab(restoredAdv)
	z11TabContentSettle(ttRestored, 4)
	if !rApp.srch.adv.ran || len(rApp.srch.adv.results) != 2 {
		t.Fatalf("activating restored adv tab lost conditions/results: ran=%v conds=%+v results=%+v",
			rApp.srch.adv.ran, rApp.srch.adv.conds, rApp.srch.adv.results)
	}
	if !ttRestored.HasText("2 个条目") || !ttRestored.HasText("Quantum Mechanics Primer") {
		t.Fatalf("restored adv tab UI missing results: %v", ttRestored.Texts())
	}

	rApp.saveWindowSession()
	rActive, _, _ := z11WinOpenAppAt(t, env.dir)
	if rActive.tabs().cur == nil || rActive.tabs().cur.kind != tabAdvanced {
		t.Fatalf("expected active adv tab on restart, got %+v", rActive.tabs().cur)
	}
	if !rActive.srch.adv.ran || len(rActive.srch.adv.results) != 2 {
		t.Fatalf("active adv tab after restart lost conditions/results: ran=%v conds=%+v results=%+v",
			rActive.srch.adv.ran, rActive.srch.adv.conds, rActive.srch.adv.results)
	}

	wNew := rActive.moveTabToNewWindow(rActive.tabs().cur, nil)
	if wNew == nil || wNew.tabs().cur == nil || wNew.tabs().cur.kind != tabAdvanced {
		t.Fatalf("moveTabToNewWindow failed for adv tab: %+v", wNew)
	}
	if !wNew.srch.adv.ran || len(wNew.srch.adv.conds) == 0 || len(wNew.srch.adv.results) != 2 {
		t.Fatalf("moved adv tab in new window lost state: ran=%v conds=%+v results=%+v",
			wNew.srch.adv.ran, wNew.srch.adv.conds, wNew.srch.adv.results)
	}
	ttNew := newV1Tester(t, wNew.rootView, 1100, 760)
	z11TabContentSettle(ttNew, 4)
	if !ttNew.HasText("2 个条目") || !ttNew.HasText("Quantum Mechanics Primer") {
		t.Fatalf("new window adv tab UI did not render preserved results: %v", ttNew.Texts())
	}

	wOther := rActive.openMainWindow(newWindowOptions{})
	wOther.openAdvancedIn(advOpenTab, "author:Gibbs", store.ModeTitleCreatorYear)
	if len(wOther.srch.adv.results) != 1 {
		t.Fatalf("expected 1 Gibbs result in wOther before move, got %+v", wOther.srch.adv.results)
	}
	wNew.moveTabToWindow(wNew.tabs().cur, wOther, -1)
	advCount := 0
	for _, tab := range wOther.tabs().list {
		if tab != nil && tab.kind == tabAdvanced {
			advCount++
		}
	}
	if advCount != 1 {
		t.Fatalf("moving adv tab into window with existing adv tab produced %d adv tabs, want 1", advCount)
	}
	if !wOther.srch.adv.ran || len(wOther.srch.adv.results) != 2 {
		t.Fatalf("moved adv tab state did not replace/sync in target window: ran=%v results=%+v",
			wOther.srch.adv.ran, wOther.srch.adv.results)
	}
	_ = noteTab
}

