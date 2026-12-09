package app

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func readerKeyTestReader(t *testing.T, a *App) (*nativeReader, *readerTab) {
	t.Helper()
	doc, err := pdfapi.Demo{Pages: 4, Title: "Keybindings PDF"}.Open(context.Background(), bytes.NewReader(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	mem := reader.NewMemoryAnnotations()
	tab := &readerTab{
		att:   101,
		key:   "ATTKEY01",
		title: "keybindings.pdf",
	}
	r := newNativeReader(doc, nativeOptions{
		Key:         tab.key,
		Title:       tab.title,
		Author:      "Gabi",
		Store:       mem,
		LibraryID:   1,
		LibraryType: "user",
		App:         a,
		Pref:        a.st.Pref,
		PrefSet:     a.st.SetPref,
		Notes:       a.st,
		NoteDB:      a.st,
	})
	tab.r = r
	a.tabs().list = []*readerTab{tab}
	a.tabs().cur = tab
	t.Cleanup(func() {
		tab.closeReader()
	})
	return r, tab
}

func TestReaderKeybindingsPrefReadWriteAndFallback(t *testing.T) {
	a := prefsTestApp(t)

	expectedDefaults := map[string]string{
		"reader.toolSelect":      "V",
		"reader.toolHighlight":   "H",
		"reader.toolUnderline":   "U",
		"reader.toolNote":        "N",
		"reader.toolArea":        "R",
		"reader.toolHand":        "G",
		"reader.toggleSidebar":   "S",
		"reader.toggleSplit":     "P",
		"reader.toggleBilingual": "B",
		"reader.toggleAI":        "A",
	}
	for cmd, want := range expectedDefaults {
		if got := a.readerKeyPref(cmd); got != want {
			t.Fatalf("default readerKeyPref(%q) = %q, want %q", cmd, got, want)
		}
	}

	if !a.setReaderKeyPref("reader.toolHighlight", " j ") {
		t.Fatal("setReaderKeyPref single letter returned false")
	}
	if got := a.st.Pref("extensions.gotero.readerKeys.reader.toolHighlight", ""); got != "J" {
		t.Fatalf("stored pref = %q, want %q", got, "J")
	}
	if got := a.readerKeyPref("reader.toolHighlight"); got != "J" {
		t.Fatalf("readerKeyPref after set = %q, want %q", got, "J")
	}

	if !a.setReaderKeyPref("reader.toolNote", "cmd+shift+j") {
		t.Fatal("setReaderKeyPref modifier combo returned false")
	}
	if got := a.st.Pref("extensions.gotero.readerKeys.reader.toolNote", ""); got != "Cmd+Shift+J" {
		t.Fatalf("stored combo pref = %q, want %q", got, "Cmd+Shift+J")
	}
	if got := a.readerKeyPref("reader.toolNote"); got != "Cmd+Shift+J" {
		t.Fatalf("readerKeyPref combo = %q, want %q", got, "Cmd+Shift+J")
	}

	if err := a.st.SetPref("extensions.gotero.readerKeys.reader.toolUnderline", "BAD_KEY_COMBO"); err != nil {
		t.Fatal(err)
	}
	if got := a.readerKeyPref("reader.toolUnderline"); got != "U" {
		t.Fatalf("invalid pref fallback = %q, want %q", got, "U")
	}

	if !a.setReaderKeyPref("reader.toolArea", "") {
		t.Fatal("setReaderKeyPref clear returned false")
	}
	if got := a.readerKeyPref("reader.toolArea"); got != "" {
		t.Fatalf("cleared readerKeyPref = %q, want empty", got)
	}

	a.resetReaderKeyShortcuts()
	for cmd, want := range expectedDefaults {
		if got := a.readerKeyPref(cmd); got != want {
			t.Fatalf("after reset readerKeyPref(%q) = %q, want %q", cmd, got, want)
		}
		if got := a.st.Pref("extensions.gotero.readerKeys."+cmd, ""); got != want {
			t.Fatalf("after reset stored pref %q = %q, want %q", cmd, got, want)
		}
	}
}

func TestReaderKeybindingsDispatchAndRebind(t *testing.T) {
	a := prefsTestApp(t)
	r, tab := readerKeyTestReader(t, a)
	tt := newV1Tester(t, r.view, 1240, 860)
	settle(tt, 8)

	tt.Key(0, ui.KeyH)
	if r.tool != toolHighlight {
		t.Fatalf("default H tool = %d, want toolHighlight (%d)", r.tool, toolHighlight)
	}
	tt.Key(0, ui.KeyU)
	if r.tool != toolUnderline {
		t.Fatalf("default U tool = %d, want toolUnderline (%d)", r.tool, toolUnderline)
	}
	tt.Key(0, ui.KeyN)
	if r.tool != toolNote {
		t.Fatalf("default N tool = %d, want toolNote (%d)", r.tool, toolNote)
	}
	tt.Key(0, ui.KeyR)
	if r.tool != toolImage {
		t.Fatalf("default R tool = %d, want toolImage (%d)", r.tool, toolImage)
	}
	tt.Key(0, ui.KeyG)
	if !r.hand {
		t.Fatal("default G did not enable hand tool")
	}
	tt.Key(0, ui.KeyV)
	if r.tool != toolSelect || r.hand {
		t.Fatalf("default V tool=%d hand=%v, want toolSelect and hand=false", r.tool, r.hand)
	}

	sideWas := r.sideOpen
	tt.Key(0, ui.KeyS)
	if r.sideOpen == sideWas {
		t.Fatalf("default S did not toggle sidebar (stayed %v)", r.sideOpen)
	}

	splitWas := r.splitType
	tt.Key(0, ui.KeyP)
	if r.splitType == splitWas {
		t.Fatalf("default P did not toggle splitType (stayed %d)", r.splitType)
	}
	tt.Key(0, ui.KeyP)
	if r.splitType != splitNone {
		t.Fatalf("second P splitType = %d, want splitNone", r.splitType)
	}

	tt.Key(0, ui.KeyA)
	if !r.notes.open || r.contextTab() != paneAIChat {
		t.Fatalf("default A did not open AI panel: open=%v tab=%q", r.notes.open, r.contextTab())
	}

	tt.Key(0, ui.KeyB)
	if d := a.biDocFor(tab); d.mode != biModeDual {
		t.Fatalf("default B bilingual mode = %v, want biModeDual", d.mode)
	}

	if !a.setReaderKeyPref("reader.toolHighlight", "J") {
		t.Fatal("rebind highlight to J failed")
	}
	settle(tt, 2)

	r.tool = toolSelect
	if r.handleKey(ui.KeyEvent{Key: ui.KeyH}) {
		t.Fatal("old default H should not trigger after rebinding highlight to J")
	}
	if r.tool != toolSelect {
		t.Fatalf("tool changed on old key H: got %d", r.tool)
	}
	tt.Key(0, ui.KeyH)
	if r.tool != toolSelect {
		t.Fatalf("tester old key H triggered tool %d", r.tool)
	}

	tt.Key(0, ui.KeyJ)
	if r.tool != toolHighlight {
		t.Fatalf("new custom key J tool = %d, want toolHighlight (%d)", r.tool, toolHighlight)
	}

	if !a.setReaderKeyPref("reader.toolUnderline", "") {
		t.Fatal("clear underline failed")
	}
	r.tool = toolSelect
	tt.Key(0, ui.KeyU)
	if r.tool != toolSelect {
		t.Fatalf("cleared key U should not activate underline, got tool %d", r.tool)
	}

	if !a.setReaderKeyPref("reader.toolNote", "Cmd+Shift+J") {
		t.Fatal("rebind note to Cmd+Shift+J failed")
	}
	settle(tt, 2)
	r.tool = toolSelect
	tt.Key(0, ui.KeyN)
	if r.tool != toolSelect {
		t.Fatalf("old key N should not trigger note, got %d", r.tool)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	if r.tool != toolNote {
		t.Fatalf("custom Cmd+Shift+J tool = %d, want toolNote (%d)", r.tool, toolNote)
	}
}

func TestReaderKeyConflictDetection(t *testing.T) {
	bindings := map[string]string{
		"reader.toolSelect":      "V",
		"reader.toolHighlight":   "H",
		"reader.toolUnderline":   "h",
		"reader.toolNote":        "",
		"reader.toolArea":        "",
		"reader.toggleBilingual": "B",
		"quicksearch":            "Cmd+Shift+K",
		"addTag":                 "B",
	}

	if other, ok := readerKeyConflictFor(bindings, "reader.toolHighlight"); !ok || other != "下划线" {
		t.Fatalf("readerKeyConflictFor(toolHighlight) = (%q, %v), want (%q, true)", other, ok, "下划线")
	}
	if other, ok := readerKeyConflictFor(bindings, "reader.toolUnderline"); !ok || other != "高亮" {
		t.Fatalf("readerKeyConflictFor(toolUnderline) = (%q, %v), want (%q, true)", other, ok, "高亮")
	}
	if other, ok := readerKeyConflictFor(bindings, "reader.toolNote"); ok {
		t.Fatalf("empty binding should not conflict, got (%q, %v)", other, ok)
	}
	if other, ok := readerKeyConflictFor(bindings, "reader.toggleBilingual"); ok {
		t.Fatalf("reader single-key B should not false-conflict with main Cmd+Shift+B, got (%q, %v)", other, ok)
	}

	bindings["reader.toolHighlight"] = "K"
	if other, ok := readerKeyConflictFor(bindings, "reader.toolHighlight"); ok {
		t.Fatalf("reader single-key K should not false-conflict with quicksearch Cmd+Shift+K, got (%q, %v)", other, ok)
	}

	bindings["reader.toolHighlight"] = "Cmd+Shift+K"
	if other, ok := readerKeyConflictFor(bindings, "reader.toolHighlight"); !ok || other != "快速搜索" {
		t.Fatalf("same-combo Cmd+Shift+K conflict = (%q, %v), want (%q, true)", other, ok, "快速搜索")
	}
}

func TestReaderKeybindingsDoNotFireWhileTyping(t *testing.T) {
	a := prefsTestApp(t)
	r, _ := readerKeyTestReader(t, a)
	r.annots = append(r.annots, nreader.Annotation{
		Key:       "RKNOTE01",
		Type:      nreader.TypeHighlight,
		Page:      0,
		Color:     "#ffd400",
		Text:      "Sample highlighted text",
		Rects:     []pdfapi.Rect{{X0: 60, Y0: 680, X1: 180, Y1: 700}},
		DateAdded: "2026-01-01T00:00:00Z",
	})
	r.sideOpen = true
	r.sideTab = 2

	r.tool = toolSelect
	r.commentFocus = true
	if r.handleKey(ui.KeyEvent{Key: ui.KeyH}) {
		t.Fatal("handleKey fired reader shortcut while commentFocus=true")
	}
	if r.tool != toolSelect {
		t.Fatalf("tool changed during commentFocus: %d", r.tool)
	}
	r.commentFocus = false

	r.pageEditing = true
	if r.handleKey(ui.KeyEvent{Key: ui.KeyH}) {
		t.Fatal("handleKey fired reader shortcut while pageEditing=true")
	}
	if r.tool != toolSelect {
		t.Fatalf("tool changed during pageEditing: %d", r.tool)
	}
	r.pageEditing = false

	r.textEditKey = "TXT01"
	if r.handleKey(ui.KeyEvent{Key: ui.KeyH}) {
		t.Fatal("handleKey fired reader shortcut while textEditKey!=empty")
	}
	if r.tool != toolSelect {
		t.Fatalf("tool changed during textEditKey: %d", r.tool)
	}
	r.textEditKey = ""

	tt := newV1Tester(t, r.view, 1240, 860)
	settle(tt, 8)

	if err := tt.Focus("页码"); err != nil {
		t.Fatalf("focus pageBox: %v", err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyH)
	tt.Type("h")
	settle(tt, 2)
	if r.tool != toolSelect {
		t.Fatalf("reader shortcut H fired while pageBox focused: tool=%d", r.tool)
	}

	tt.Key(ui.Cmd, ui.KeyF)
	settle(tt, 2)
	if err := tt.Focus("在文档中查找"); err != nil {
		t.Fatalf("focus find input: %v", err)
	}
	tt.Key(0, ui.KeyH)
	tt.Type("h")
	settle(tt, 2)
	if r.tool != toolSelect {
		t.Fatalf("reader shortcut H fired while find input focused: tool=%d", r.tool)
	}
	if !strings.Contains(r.query, "h") {
		t.Fatalf("find input did not receive typed h: query=%q", r.query)
	}

	r.selectSingleAnnot("RKNOTE01")
	r.changed()
	settle(tt, 4)
	if err := tt.Click("批注评论"); err != nil {
		t.Fatalf("click comment input: %v", err)
	}
	settle(tt, 3)
	tt.Key(0, ui.KeyH)
	tt.Type("hello")
	settle(tt, 2)
	if r.tool != toolSelect {
		t.Fatalf("reader shortcut H fired while comment input focused: tool=%d", r.tool)
	}
	if !strings.Contains(r.commentDraft, "hello") {
		t.Fatalf("comment input did not receive typed text: %q", r.commentDraft)
	}
}

func TestSettingsKeysReaderSectionRecordClearConflictAndReset(t *testing.T) {
	a := prefsTestApp(t)
	a.set.pane = paneShortcuts
	tt := newV1Tester(t, a.settingsView, 760, 820)
	tt.Frame()

	for _, want := range []string{
		"阅读器快捷键",
		"选择工具",
		"高亮",
		"下划线",
		"便签",
		"图片区域",
		"抓手",
		"切换左栏",
		"分屏切换",
		"双语对照切换",
		"AI 问答面板",
		"V", "H", "U", "N", "R", "G", "S", "P", "B", "A",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in settings shortcuts texts: %v", want, tt.Texts())
		}
	}

	if err := tt.Click("修改「高亮」快捷键"); err != nil {
		t.Fatalf("click highlight keycap: %v", err)
	}
	tt.Frame()
	if !tt.HasText("按下快捷键…") {
		t.Fatalf("expected reader recording prompt: %v", tt.Texts())
	}

	tt.Key(0, ui.KeyU)
	tt.Frame()
	if !tt.HasText("按下快捷键…") {
		t.Fatalf("expected to stay in recording mode on reader conflict: %v", tt.Texts())
	}
	foundConflict := false
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "下划线") && strings.Contains(txt, "U") {
			foundConflict = true
			break
		}
	}
	if !foundConflict {
		t.Fatalf("expected conflict warning mentioning 下划线 and U in %v", tt.Texts())
	}
	if got := a.readerKeyPref("reader.toolHighlight"); got != "H" {
		t.Fatalf("conflict should not overwrite highlight pref, got %q", got)
	}

	tt.Key(0, ui.KeyK)
	tt.Frame()
	if tt.HasText("按下快捷键…") {
		t.Fatalf("single key K should not conflict with main Cmd+Shift+K, still recording: %v", tt.Texts())
	}
	if got := a.readerKeyPref("reader.toolHighlight"); got != "K" {
		t.Fatalf("highlight pref = %q, want K", got)
	}

	if err := tt.Click("修改「高亮」快捷键"); err != nil {
		t.Fatalf("click highlight keycap again: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyK)
	tt.Frame()
	if !tt.HasText("按下快捷键…") {
		t.Fatalf("Cmd+Shift+K should conflict with quicksearch and stay recording: %v", tt.Texts())
	}
	foundMainConflict := false
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "快速搜索") {
			foundMainConflict = true
			break
		}
	}
	if !foundMainConflict {
		t.Fatalf("expected conflict warning mentioning 快速搜索 in %v", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("按下快捷键…") {
		t.Fatalf("escape should cancel reader shortcut recording: %v", tt.Texts())
	}
	if got := a.readerKeyPref("reader.toolHighlight"); got != "K" {
		t.Fatalf("highlight pref changed after escape: %q", got)
	}

	if err := tt.Click("清空「下划线」快捷键"); err != nil {
		t.Fatalf("click clear underline shortcut: %v", err)
	}
	tt.Frame()
	if got := a.readerKeyPref("reader.toolUnderline"); got != "" {
		t.Fatalf("underline pref after clear = %q, want empty", got)
	}
	if !tt.HasText("—") {
		t.Fatalf("expected cleared placeholder — in %v", tt.Texts())
	}

	a.setKeyPref("quicksearch", "J")
	tt.Frame()
	if err := tt.Click("恢复默认"); err != nil {
		t.Fatalf("click reset defaults: %v", err)
	}
	tt.Frame()
	if got := a.keyLetter("quicksearch"); got != "K" {
		t.Fatalf("quicksearch after reset = %q, want K", got)
	}
	if got := a.readerKeyPref("reader.toolHighlight"); got != "H" {
		t.Fatalf("highlight after reset = %q, want H", got)
	}
	if got := a.readerKeyPref("reader.toolUnderline"); got != "U" {
		t.Fatalf("underline after reset = %q, want U", got)
	}
}

func TestSettingsKeysReaderSectionEnUSNoChineseResidue(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	a := prefsTestApp(t)
	a.set.pane = paneShortcuts
	tt := newV1Tester(t, a.settingsView, 760, 820)
	tt.Frame()

	for _, want := range []string{"Reader Shortcuts", "Highlight", "Underline"} {
		if !tt.HasText(want) {
			t.Fatalf("en-US shortcuts missing %q in %v", want, tt.Texts())
		}
	}

	for _, txt := range tt.Texts() {
		for _, r := range txt {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("en-US shortcuts pane contains Han text: %q", txt)
			}
		}
	}

	other, ok := readerKeyConflictFor(map[string]string{
		"reader.toolHighlight": "H",
		"reader.toolUnderline": "H",
	}, "reader.toolHighlight")
	if !ok || other != "Underline" {
		t.Fatalf("en-US readerKeyConflictFor = (%q, %v), want (%q, true)", other, ok, "Underline")
	}
}
