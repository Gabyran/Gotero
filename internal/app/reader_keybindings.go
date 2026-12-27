package app

import (
	"fmt"
	"runtime"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/platform"
)

const readerKeyPrefPrefix = "extensions.gotero.readerKeys."

const (
	cmdReaderToolSelect      = "reader.toolSelect"
	cmdReaderToolHighlight   = "reader.toolHighlight"
	cmdReaderToolUnderline   = "reader.toolUnderline"
	cmdReaderToolNote        = "reader.toolNote"
	cmdReaderToolArea        = "reader.toolArea"
	cmdReaderToolHand        = "reader.toolHand"
	cmdReaderToggleSidebar   = "reader.toggleSidebar"
	cmdReaderToggleSplit     = "reader.toggleSplit"
	cmdReaderToggleBilingual = "reader.toggleBilingual"
	cmdReaderToggleAI        = "reader.toggleAI"
)

type readerKeyBinding struct {
	cmd string
	zh  string
	en  string
	def string
	run func(*nativeReader)
}

var readerKeyBindings = []readerKeyBinding{
	{
		cmd: cmdReaderToolSelect,
		zh:  "选择工具",
		en:  "Select Tool",
		def: "V",
		run: func(r *nativeReader) {
			r.status = ""
			r.annotPopupKey = ""
			r.tool = toolSelect
			r.setHand(false)
			r.clearHoverCursors()
		},
	},
	{
		cmd: cmdReaderToolHighlight,
		zh:  "高亮",
		en:  "Highlight",
		def: "H",
		run: func(r *nativeReader) {
			r.pickTool(toolHighlight, r.tool != toolHighlight)
		},
	},
	{
		cmd: cmdReaderToolUnderline,
		zh:  "下划线",
		en:  "Underline",
		def: "U",
		run: func(r *nativeReader) {
			r.pickTool(toolUnderline, r.tool != toolUnderline)
		},
	},
	{
		cmd: cmdReaderToolNote,
		zh:  "便签",
		en:  "Sticky Note",
		def: "N",
		run: func(r *nativeReader) {
			r.pickTool(toolNote, r.tool != toolNote)
		},
	},
	{
		cmd: cmdReaderToolArea,
		zh:  "图片区域",
		en:  "Area Selection",
		def: "R",
		run: func(r *nativeReader) {
			r.pickTool(toolImage, r.tool != toolImage)
		},
	},
	{
		cmd: cmdReaderToolHand,
		zh:  "抓手",
		en:  "Hand Tool",
		def: "G",
		run: func(r *nativeReader) {
			r.toggleHand()
		},
	},
	{
		cmd: cmdReaderToggleSidebar,
		zh:  "切换左栏",
		en:  "Toggle Left Sidebar",
		def: "S",
		run: func(r *nativeReader) {
			r.sideOpen = !r.sideOpen
		},
	},
	{
		cmd: cmdReaderToggleSplit,
		zh:  "分屏切换",
		en:  "Toggle Split View",
		def: "P",
		run: func(r *nativeReader) {
			if r.splitType != splitNone {
				r.setSplitType(splitNone)
			} else {
				r.setSplitType(splitVertical)
			}
			if r.uiCtx != nil {
				r.uiCtx.Post(func() {
					r.focusCanvas = true
					r.applyFocus()
				})
			} else {
				r.focusCanvas = true
			}
		},
	},
	{
		cmd: cmdReaderToggleBilingual,
		zh:  "双语对照切换",
		en:  "Toggle Bilingual View",
		def: "B",
		run: func(r *nativeReader) {
			r.toggleBilingualMode()
		},
	},
	{
		cmd: cmdReaderToggleAI,
		zh:  "AI 问答面板",
		en:  "Toggle AI Q&A",
		def: "A",
		run: func(r *nativeReader) {
			if r.aiEnabled() {
				r.toggleAIChat()
			}
		},
	},
}

func readerKeyText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func readerKeyLabel(kb readerKeyBinding) string {
	return readerKeyText(kb.zh, kb.en)
}

func readerKeyDefault(cmd string) string {
	for _, kb := range readerKeyBindings {
		if kb.cmd == cmd {
			return kb.def
		}
	}
	return ""
}

func isZoteroKeyCmd(cmd string) bool {
	for _, kb := range zoteroKeyBindings {
		if kb.cmd == cmd {
			return true
		}
	}
	return false
}

func readerKeyConflictLabel(cmd string) string {
	for _, kb := range readerKeyBindings {
		if kb.cmd == cmd {
			return readerKeyLabel(kb)
		}
	}
	for _, kb := range zoteroKeyBindings {
		if kb.cmd == cmd {
			return tr(kb.label)
		}
	}
	return cmd
}

type readerKeyCombo struct {
	mods ui.Modifiers
	key  ui.Key
	norm string
}

func parseReaderShortcut(raw string) (readerKeyCombo, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return readerKeyCombo{}, false
	}
	parts := strings.Split(trimmed, "+")
	if len(parts) == 0 {
		return readerKeyCombo{}, false
	}
	var mods ui.Modifiers
	for i := 0; i < len(parts)-1; i++ {
		tok := strings.ToLower(strings.TrimSpace(parts[i]))
		switch tok {
		case "cmd", "cmdorctrl", "command", "⌘":
			mods |= ui.Cmd
		case "ctrl", "control", "⌃":
			mods |= ui.Ctrl
		case "super", "meta", "win":
			mods |= ui.Super
		case "alt", "option", "opt", "⌥":
			mods |= ui.Alt
		case "shift", "⇧":
			mods |= ui.Shift
		default:
			return readerKeyCombo{}, false
		}
	}
	keyTok := strings.ToUpper(strings.TrimSpace(parts[len(parts)-1]))
	key, ok := keyLetters[keyTok]
	if !ok && keyTok == "PLUS" {
		key, ok = ui.KeyEqual, true
	}
	if !ok {
		return readerKeyCombo{}, false
	}
	norm := formatReaderShortcut(mods, key)
	if norm == "" {
		return readerKeyCombo{}, false
	}
	return readerKeyCombo{mods: mods, key: key, norm: norm}, true
}

func formatReaderShortcut(mods ui.Modifiers, key ui.Key) string {
	kStr, ok := keyByUIKey[key]
	if !ok {
		return ""
	}
	var parts []string
	rem := mods
	if rem&ui.Cmd == ui.Cmd {
		parts = append(parts, "Cmd")
		rem &^= ui.Cmd
	}
	if rem&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if rem&ui.Super != 0 {
		parts = append(parts, "Super")
	}
	if rem&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if rem&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	parts = append(parts, kStr)
	return strings.Join(parts, "+")
}

func readerShortcutCaps(spec string) []string {
	combo, ok := parseReaderShortcut(spec)
	if !ok {
		return nil
	}
	darwin := platform.Normalize(runtime.GOOS) == platform.Darwin
	var caps []string
	rem := combo.mods
	if rem&ui.Cmd == ui.Cmd {
		if darwin {
			caps = append(caps, "⌘")
		} else {
			caps = append(caps, "Ctrl")
		}
		rem &^= ui.Cmd
	}
	if rem&ui.Ctrl != 0 {
		if darwin {
			caps = append(caps, "⌃")
		} else {
			caps = append(caps, "Ctrl")
		}
	}
	if rem&ui.Super != 0 {
		if darwin {
			caps = append(caps, "⌘")
		} else {
			caps = append(caps, "Win")
		}
	}
	if rem&ui.Alt != 0 {
		if darwin {
			caps = append(caps, "⌥")
		} else {
			caps = append(caps, "Alt")
		}
	}
	if rem&ui.Shift != 0 {
		if darwin {
			caps = append(caps, "⇧")
		} else {
			caps = append(caps, "Shift")
		}
	}
	caps = append(caps, keyByUIKey[combo.key])
	return caps
}

func parseBindingCombo(cmd, raw string) (readerKeyCombo, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return readerKeyCombo{}, false
	}
	if isZoteroKeyCmd(cmd) && !strings.Contains(trimmed, "+") {
		trimmed = "Cmd+Shift+" + trimmed
	}
	return parseReaderShortcut(trimmed)
}

func readerKeyConflictFor(bindings map[string]string, cmd string) (string, bool) {
	curCombo, ok := parseBindingCombo(cmd, bindings[cmd])
	if !ok {
		return "", false
	}
	check := func(otherCmd string) (string, bool) {
		if otherCmd == cmd {
			return "", false
		}
		raw, exists := bindings[otherCmd]
		if !exists {
			return "", false
		}
		otherCombo, ok := parseBindingCombo(otherCmd, raw)
		if !ok {
			return "", false
		}
		if otherCombo.mods == curCombo.mods && otherCombo.key == curCombo.key {
			return readerKeyConflictLabel(otherCmd), true
		}
		return "", false
	}
	seen := make(map[string]bool, len(bindings))
	for _, kb := range readerKeyBindings {
		seen[kb.cmd] = true
		if label, hit := check(kb.cmd); hit {
			return label, true
		}
	}
	for _, kb := range zoteroKeyBindings {
		seen[kb.cmd] = true
		if label, hit := check(kb.cmd); hit {
			return label, true
		}
	}
	var extra []string
	for k := range bindings {
		if !seen[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		if label, hit := check(k); hit {
			return label, true
		}
	}
	return "", false
}

func resolveReaderKeyPref(read func(key, def string) string, cmd string) string {
	def := readerKeyDefault(cmd)
	if read == nil {
		return def
	}
	raw := strings.TrimSpace(read(readerKeyPrefPrefix+cmd, def))
	if raw == "" {
		return ""
	}
	if combo, ok := parseReaderShortcut(raw); ok {
		return combo.norm
	}
	return def
}

func (a *App) readerKeyPref(cmd string) string {
	if a == nil || a.st == nil {
		return readerKeyDefault(cmd)
	}
	return resolveReaderKeyPref(a.st.Pref, cmd)
}

func (a *App) setReaderKeyPref(cmd, spec string) bool {
	if a == nil || a.st == nil {
		return false
	}
	val := ""
	if strings.TrimSpace(spec) != "" {
		combo, ok := parseReaderShortcut(spec)
		if !ok {
			return false
		}
		val = combo.norm
	}
	if err := a.st.SetPref(readerKeyPrefPrefix+cmd, val); err != nil {
		a.setStatus(err.Error())
		return false
	}
	bumpRev(a.setSig().keys)
	return true
}

func (a *App) resetReaderKeyShortcuts() {
	for _, kb := range readerKeyBindings {
		a.setReaderKeyPref(kb.cmd, kb.def)
	}
}

func (a *App) activeReaderKey(cmd string) string {
	a.setSig().keys.Get()
	a.sig().prefsRev.Get()
	return a.readerKeyPref(cmd)
}

func (a *App) allShortcutBindings() map[string]string {
	a.setSig().keys.Get()
	a.sig().prefsRev.Get()
	out := make(map[string]string, len(readerKeyBindings)+len(zoteroKeyBindings))
	for _, kb := range activeKeyBindings() {
		if l := a.keyLetter(kb.cmd); l != "" {
			out[kb.cmd] = "Cmd+Shift+" + l
		}
	}
	for _, kb := range readerKeyBindings {
		out[kb.cmd] = a.readerKeyPref(kb.cmd)
	}
	return out
}

func (a *App) allShortcutBindingsWithCandidate(cmd, spec string) map[string]string {
	out := make(map[string]string, len(readerKeyBindings)+len(zoteroKeyBindings))
	for _, kb := range activeKeyBindings() {
		if l := a.keyLetter(kb.cmd); l != "" {
			out[kb.cmd] = "Cmd+Shift+" + l
		}
	}
	for _, kb := range readerKeyBindings {
		out[kb.cmd] = a.readerKeyPref(kb.cmd)
	}
	out[cmd] = spec
	return out
}

func (a *App) applyRecordedReaderKey(cmd, spec string, rs *keyRecordState) {
	if other, ok := readerKeyConflictFor(a.allShortcutBindingsWithCandidate(cmd, spec), cmd); ok {
		rs.conflict.Set(keyConflict{cmd: cmd, key: spec, other: other})
		return
	}
	a.setReaderKeyPref(cmd, spec)
	rs.stop()
}

func (r *nativeReader) readerKeyPref(cmd string) string {
	if r == nil {
		return readerKeyDefault(cmd)
	}
	if r.opts.Pref != nil {
		return resolveReaderKeyPref(r.opts.Pref, cmd)
	}
	if r.opts.App != nil && r.opts.App.st != nil {
		return resolveReaderKeyPref(r.opts.App.st.Pref, cmd)
	}
	return readerKeyDefault(cmd)
}

func (r *nativeReader) readerTabForSelf() *readerTab {
	a := r.opts.App
	if a == nil {
		return nil
	}
	if t := a.tabs().cur; t != nil && t.r == r {
		return t
	}
	all := a.allTabs()
	for _, t := range all {
		if t != nil && t.r == r {
			return t
		}
	}
	if r.opts.Key != "" {
		for _, t := range all {
			if t != nil && t.kind == tabReader && t.key == r.opts.Key {
				return t
			}
		}
	}
	return nil
}

func (r *nativeReader) toggleBilingualMode() {
	a := r.opts.App
	if a == nil {
		return
	}
	tab := r.readerTabForSelf()
	if tab == nil {
		return
	}
	d := a.biDocFor(tab)
	if d.mode == biModeDual {
		d.setMode(biModePDF)
		return
	}
	if a.biEnabled() {
		d.setMode(biModeDual)
	}
}

func (r *nativeReader) isReaderTyping() bool {
	if r == nil {
		return true
	}
	if r.uiCtx != nil && r.uiCtx.FocusTakesText() {
		return true
	}
	if r.popupTyping() || r.commentFocus || r.pageEditing || r.textEditKey != "" ||
		r.annotMenu.textKey != "" || r.pageLabelEdit.open || r.outlineEdit.open {
		return true
	}
	if r.searchEl.Valid() && r.searchEl.Focused() {
		return true
	}
	if r.pageBoxEl.Valid() && r.pageBoxEl.Focused() {
		return true
	}
	st := sidebarUI(r)
	if (st.popCommentEl.Valid() && st.popCommentEl.Focused()) ||
		(st.commentEl.Valid() && st.commentEl.Focused()) ||
		(st.tagEl.Valid() && st.tagEl.Focused()) {
		return true
	}
	return false
}

func (r *nativeReader) handleReaderKeybinding(ev ui.KeyEvent) bool {
	for _, kb := range readerKeyBindings {
		if kb.run == nil {
			continue
		}
		combo, ok := parseReaderShortcut(r.readerKeyPref(kb.cmd))
		if !ok {
			continue
		}
		if combo.key == ev.Key && combo.mods == ev.Mods {
			kb.run(r)
			return true
		}
	}
	return false
}

func (r *nativeReader) bindReaderShortcuts() {
	register := func() {
		for _, kb := range readerKeyBindings {
			if kb.run == nil {
				continue
			}
			combo, ok := parseReaderShortcut(r.readerKeyPref(kb.cmd))
			if !ok || combo.mods&(ui.Cmd|ui.Ctrl|ui.Alt) == 0 {
				continue
			}
			run := kb.run
			ui.Shortcut(combo.mods, combo.key, func() {
				if r.isReaderTyping() {
					return
				}
				run(r)
				r.changed()
			})
		}
	}
	if r.opts.App != nil {
		keys, prefs := r.opts.App.setSig().keys, r.opts.App.sig().prefsRev
		ui.DynamicOn(func() keyBindRev { return keyBindRev{keys.Get(), prefs.Get()} }, func(keyBindRev) {
			register()
		})
		return
	}
	register()
}

type readerKeyCtlState struct {
	rec  bool
	spec string
}

func (a *App) settingsReaderKeyRecorder(kb readerKeyBinding, rs *keyRecordState) {
	c := ui.Current()
	label := readerKeyLabel(kb)
	rec := ui.Row().Style(s.Padding(spaceHair), s.Gap(spaceTight), s.Align(s.Center), s.Radius(7), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Dynamic(func() s.Attr {
			return s.Shadow(s.BoxShadow{Spread: 3, Color: c.Theme().Resolve(s.Palette.Focus)})
		})).
		Focusable().
		FocusRing(false).
		AutoFocus().
		Label(readerKeyText("正在录制「"+label+"」快捷键", "Recording \""+label+"\" shortcut"))
	rec.OnFocus(func(on bool) {
		if !on && rs.recCmd.Peek() == kb.cmd {
			rs.stop()
		}
	})
	rec.OnKey(func(ev ui.KeyEvent) bool {
		if ev.Key == ui.KeyEscape {
			rs.ignoreNextText = ""
			rs.stop()
			return true
		}
		if (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete) && ev.Mods == 0 {
			rs.ignoreNextText = ""
			a.setReaderKeyPref(kb.cmd, "")
			rs.stop()
			return true
		}
		if pressed, ok := keyByUIKey[ev.Key]; ok {
			spec := formatReaderShortcut(ev.Mods, ev.Key)
			if ev.Mods == 0 {
				rs.ignoreNextText = pressed
			} else {
				rs.ignoreNextText = ""
			}
			a.applyRecordedReaderKey(kb.cmd, spec, rs)
			return true
		}
		return false
	})
	rec.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputText {
			return
		}
		if rs.ignoreNextText != "" {
			prev := rs.ignoreNextText
			rs.ignoreNextText = ""
			if strings.ToUpper(strings.TrimSpace(ev.Text)) == prev {
				return
			}
		}
		ch := keyChar(ev.Text)
		if _, ok := keyLetters[ch]; ok {
			a.applyRecordedReaderKey(kb.cmd, ch, rs)
		}
	})
	rec.Children(func() {
		ui.Text(readerKeyText("按下快捷键…", "Press shortcut…")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(0, spaceGroup, 0, spaceTight))
	})
}

func (a *App) settingsReaderKeyControl(kb readerKeyBinding, rs *keyRecordState) {
	ui.DynamicOn(func() readerKeyCtlState {
		return readerKeyCtlState{
			rec:  rs.recCmd.Get() == kb.cmd,
			spec: a.activeReaderKey(kb.cmd),
		}
	}, func(st readerKeyCtlState) {
		if st.rec {
			a.settingsReaderKeyRecorder(kb, rs)
			return
		}
		label := readerKeyLabel(kb)
		border := func() s.Color {
			if _, ok := readerKeyConflictFor(a.allShortcutBindings(), kb.cmd); ok {
				return s.Palette.Warning
			}
			return s.Palette.Border
		}
		ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			caps := readerShortcutCaps(st.spec)
			if len(caps) == 0 {
				caps = []string{"—"}
			}
			ui.ButtonBase().
				Label(readerKeyText("修改「"+label+"」快捷键", "Change \""+label+"\" shortcut")).
				OnClick(func() { rs.start(kb.cmd) }).
				Style(s.Padding(spaceHair), s.Gap(spaceTight), s.Radius(7), s.Cursor(s.CursorPointer)).
				Children(func() {
					for _, capText := range caps {
						txt := capText
						a.settingsKeyCap(func() string { return txt }, border)
					}
				})
			if st.spec != "" {
				clearLabel := readerKeyText("清空「"+label+"」快捷键", "Clear \""+label+"\" shortcut")
				ui.ButtonBase().
					Label(clearLabel).
					Tooltip(readerKeyText("清空快捷键", "Clear shortcut")).
					OnClick(func() {
						rs.stop()
						a.setReaderKeyPref(kb.cmd, "")
					}).
					Style(s.Width(22), s.Height(22), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).
					Children(func() {
						ui.Icon(icons.Get("x")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
			}
		})
	})
}

func (a *App) settingsReaderKeys(rs *keyRecordState) {
	a.settingsCap(readerKeyText("阅读器快捷键", "Reader Shortcuts"), nil)
	a.settingsCard(func() {
		for i, kb := range readerKeyBindings {
			if i > 0 {
				a.settingsRowSep()
			}
			label := readerKeyLabel(kb)
			warn := ui.NewMemo(func() string {
				all := a.allShortcutBindings()
				cf := rs.conflict.Get()
				if rs.recCmd.Get() == kb.cmd && cf.cmd == kb.cmd && cf.key != "" {
					return readerKeyText(
						fmt.Sprintf("刚按的 %s 已经给「%s」用了，换一个按键", cf.key, cf.other),
						fmt.Sprintf("%s is already assigned to \"%s\"; choose another shortcut", cf.key, cf.other),
					)
				}
				if other, ok := readerKeyConflictFor(all, kb.cmd); ok {
					return readerKeyText(
						fmt.Sprintf("与「%s」冲突", other),
						fmt.Sprintf("Conflicts with \"%s\"", other),
					)
				}
				return ""
			})
			ui.Row().Style(settingsRowStyle).Children(func() {
				ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
					ui.Text(label).Style(s.FontSize(settingsRowLabel))
					ui.Show(func() bool { return warn.Get() != "" }, func() {
						ui.Text(warn.Get).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.Warning))
					})
				})
				a.settingsReaderKeyControl(kb, rs)
			})
		}
	})
}
