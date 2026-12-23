package app

import (
	"runtime"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/platform"
)

type keyBinding struct {
	cmd   string
	label string
	def   string
	run   func(*App)
}

var zoteroKeyBindings = []keyBinding{
	{cmd: "newItem", label: "新建条目", def: "N"},
	{cmd: "newNote", label: "新建笔记", def: "O", run: func(a *App) { a.newNote() }},
	{cmd: "library", label: "聚焦文库窗格", def: "L", run: func(a *App) { a.set.libraryPane.Focus() }},
	{cmd: "quicksearch", label: "快速搜索", def: "K", run: func(a *App) { a.focusSearch() }},
	{cmd: "addTag", label: "给选中的条目打标签", def: "B", run: func(a *App) { a.quickTagOpen() }},
	{cmd: "copySelectedItemCitationsToClipboard", label: "复制选定条目的引注到剪贴板", def: "A", run: func(a *App) { a.quickCopy(true) }},
	{cmd: "copySelectedItemsToClipboard", label: "复制选定的条目到剪贴板", def: "C", run: func(a *App) { a.quickCopy(false) }},
	{cmd: "toggleAllRead", label: "订阅条目全部标为已读/未读", def: "R"},
}

var keyCmdOrder = sortedKeyCmds()

func sortedKeyCmds() []string {
	out := make([]string, 0, len(zoteroKeyBindings))
	for _, kb := range zoteroKeyBindings {
		out = append(out, kb.cmd)
	}
	sort.Strings(out)
	return out
}

var keyLetters = map[string]ui.Key{
	"A": ui.KeyA, "B": ui.KeyB, "C": ui.KeyC, "D": ui.KeyD, "E": ui.KeyE,
	"F": ui.KeyF, "G": ui.KeyG, "H": ui.KeyH, "I": ui.KeyI, "J": ui.KeyJ,
	"K": ui.KeyK, "L": ui.KeyL, "M": ui.KeyM, "N": ui.KeyN, "O": ui.KeyO,
	"P": ui.KeyP, "Q": ui.KeyQ, "R": ui.KeyR, "S": ui.KeyS, "T": ui.KeyT,
	"U": ui.KeyU, "V": ui.KeyV, "W": ui.KeyW, "X": ui.KeyX, "Y": ui.KeyY,
	"Z": ui.KeyZ, "0": ui.Key0, "1": ui.Key1, "2": ui.Key2, "3": ui.Key3,
	"4": ui.Key4, "5": ui.Key5, "6": ui.Key6, "7": ui.Key7, "8": ui.Key8,
	"9": ui.Key9, "-": ui.KeyMinus, "=": ui.KeyEqual, ",": ui.KeyComma,
	".": ui.KeyPeriod, "/": ui.KeySlash, ";": ui.KeySemicolon,
	"'": ui.KeyQuote, "[": ui.KeyBracketLeft, "]": ui.KeyBracketRight,
	"\\": ui.KeyBackslash, "`": ui.KeyBackquote,
}

var keyByUIKey = reverseKeyLetters()

func reverseKeyLetters() map[ui.Key]string {
	out := make(map[ui.Key]string, len(keyLetters))
	for s, k := range keyLetters {
		out[k] = s
	}
	return out
}

func keyDefault(cmd string) string {
	for _, kb := range zoteroKeyBindings {
		if kb.cmd == cmd {
			return kb.def
		}
	}
	return ""
}

func (a *App) keyLetter(cmd string) string {
	def := keyDefault(cmd)
	if a.st == nil {
		return def
	}
	v := strings.ToUpper(strings.TrimSpace(a.st.Pref("keys."+cmd, def)))
	if len([]rune(v)) != 1 {
		return ""
	}
	return v
}

func (a *App) keyOwners() map[string]string {
	out := map[string]string{}
	for _, cmd := range keyCmdOrder {
		if v := a.keyLetter(cmd); v != "" {
			out[v] = cmd
		}
	}
	return out
}

func keyChar(v string) string {
	r := []rune(strings.ToUpper(strings.TrimSpace(v)))
	if len(r) == 0 {
		return ""
	}
	return string(r[0])
}

func (a *App) setKeyPref(cmd, v string) {
	if a.st == nil {
		return
	}
	if err := a.st.SetPref("keys."+cmd, keyChar(v)); err != nil {
		a.setStatus(err.Error())
		return
	}
	bumpRev(a.setSig().keys)
}

func (a *App) keyAccelerator(cmd string) string {
	k := a.keyLetter(cmd)
	if k == "" {
		return ""
	}
	return "CmdOrCtrl+Shift+" + k
}

type keyBindRev struct{ keys, prefs int }

func (a *App) bindKeyShortcuts() {
	keys, prefs := a.setSig().keys, a.sig().prefsRev
	ui.DynamicOn(func() keyBindRev { return keyBindRev{keys.Get(), prefs.Get()} }, func(keyBindRev) {
		byCmd := map[string]string{}
		for letter, cmd := range a.keyOwners() {
			byCmd[cmd] = letter
		}
		for _, kb := range zoteroKeyBindings {
			if kb.run == nil {
				continue
			}
			key, ok := keyLetters[byCmd[kb.cmd]]
			if !ok {
				continue
			}
			run := kb.run
			ui.Shortcut(ui.Cmd|ui.Shift, key, func() { run(a) })
		}
	})
}

type keyConflict struct {
	cmd   string
	key   string
	other string
}

type keyRecordState struct {
	recCmd         *ui.Signal[string]
	conflict       *ui.Signal[keyConflict]
	ignoreNextText string
}

func (a *App) keyRecState() *keyRecordState {
	return &a.setSig().rec
}

func (rs *keyRecordState) start(cmd string) {
	rs.ignoreNextText = ""
	rs.conflict.Set(keyConflict{})
	rs.recCmd.Set(cmd)
}

func (rs *keyRecordState) stop() {
	rs.conflict.Set(keyConflict{})
	rs.recCmd.Set("")
}

func activeKeyBindings() []keyBinding {
	out := make([]keyBinding, 0, len(zoteroKeyBindings))
	for _, kb := range zoteroKeyBindings {
		if kb.run != nil {
			out = append(out, kb)
		}
	}
	return out
}

func keyModCaps(goos string) []string {
	if platform.Normalize(goos) == platform.Darwin {
		return []string{"⌘", "⇧"}
	}
	return []string{"Ctrl", "Shift"}
}

func (a *App) keyConflictFor(active []keyBinding, letters map[string]string, cmd string) (string, bool) {
	cur := letters[cmd]
	if cur == "" {
		return "", false
	}
	for _, other := range active {
		if other.cmd == cmd {
			continue
		}
		if letters[other.cmd] == cur {
			return other.label, true
		}
	}
	return "", false
}

func (a *App) applyRecordedKey(cmd, letter string, rs *keyRecordState) {
	for _, other := range activeKeyBindings() {
		if other.cmd == cmd {
			continue
		}
		if a.keyLetter(other.cmd) == letter {
			rs.conflict.Set(keyConflict{cmd: cmd, key: letter, other: other.label})
			return
		}
	}
	if other, ok := readerKeyConflictFor(a.allShortcutBindingsWithCandidate(cmd, "Cmd+Shift+"+letter), cmd); ok {
		rs.conflict.Set(keyConflict{cmd: cmd, key: letter, other: other})
		return
	}
	a.setKeyPref(cmd, letter)
	rs.stop()
}

func (a *App) resetKeyShortcuts(rs *keyRecordState) {
	for _, kb := range zoteroKeyBindings {
		a.setKeyPref(kb.cmd, kb.def)
	}
	a.resetReaderKeyShortcuts()
	rs.ignoreNextText = ""
	rs.stop()
}

func (a *App) settingsKeyCap(text func() string, border func() s.Color) {
	mono := platform.FontFamily(runtime.GOOS, platform.FontMono)
	ui.Box().Style(s.MinWidth(22), s.Height(22), s.Padding(0, spaceGroup), s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1, 1, 2, 1), s.BorderColor(border), s.Radius(5)).Children(func() {
		label := ui.Text(text).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Text))
		label.Style(s.Dynamic(func() s.Attr {
			if v := text(); len([]rune(v)) == 1 && v[0] < 0x80 {
				return s.Font(mono)
			}
			return s.Of()
		}))
	})
}

func (a *App) settingsKeyRecorder(kb keyBinding, rs *keyRecordState) {
	c := ui.Current()
	rec := ui.Row().Style(s.Padding(spaceHair), s.Gap(spaceTight), s.Align(s.Center), s.Radius(7), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Accent), s.Dynamic(func() s.Attr {
			return s.Shadow(s.BoxShadow{Spread: 3, Color: c.Theme().Resolve(s.Palette.Focus)})
		})).
		Focusable().
		FocusRing(false).
		AutoFocus().
		Label(trf("正在录制「%s」快捷键", tr(kb.label)))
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
		if ev.Mods&^(ui.Shift) != 0 {
			return false
		}
		if pressed, ok := keyByUIKey[ev.Key]; ok {
			rs.ignoreNextText = pressed
			a.applyRecordedKey(kb.cmd, pressed, rs)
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
			a.applyRecordedKey(kb.cmd, ch, rs)
		}
	})
	rec.Children(func() {
		for _, m := range keyModCaps(runtime.GOOS) {
			a.settingsKeyCap(func() string { return m }, func() s.Color { return s.Palette.Border })
		}
		ui.Text(tr("按一个字母…")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(0, spaceGroup, 0, spaceTight))
	})
}

func (a *App) activeKeyLetters() map[string]string {
	a.setSig().keys.Get()
	a.sig().prefsRev.Get()
	active := activeKeyBindings()
	letters := make(map[string]string, len(active))
	for _, kb := range active {
		letters[kb.cmd] = a.keyLetter(kb.cmd)
	}
	return letters
}

func (a *App) settingsKeyControl(kb keyBinding, rs *keyRecordState) {
	ui.DynamicOn(func() bool { return rs.recCmd.Get() == kb.cmd }, func(recording bool) {
		if recording {
			a.settingsKeyRecorder(kb, rs)
			return
		}
		border := func() s.Color {
			if _, ok := a.keyConflictFor(activeKeyBindings(), a.activeKeyLetters(), kb.cmd); ok {
				return s.Palette.Warning
			}
			if _, ok := readerKeyConflictFor(a.allShortcutBindings(), kb.cmd); ok {
				return s.Palette.Warning
			}
			return s.Palette.Border
		}
		ui.ButtonBase().
			Label(trf("修改「%s」快捷键", tr(kb.label))).
			OnClick(func() { rs.start(kb.cmd) }).
			Style(s.Padding(spaceHair), s.Gap(spaceTight), s.Radius(7), s.Cursor(s.CursorPointer)).
			Children(func() {
				for _, m := range keyModCaps(runtime.GOOS) {
					a.settingsKeyCap(func() string { return m }, border)
				}
				a.settingsKeyCap(func() string {
					if v := a.activeKeyLetters()[kb.cmd]; v != "" {
						return v
					}
					return "—"
				}, border)
			})
	})
}

func (a *App) settingsKeys() {
	rs := a.keyRecState()
	active := activeKeyBindings()

	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(spacePair)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			a.settingsHead(tr("快捷键"), tr("点右边的按键，再按一个字母就换好了。"))
		})
		ui.Button(tr("恢复默认")).OnClick(func() { a.resetKeyShortcuts(rs) })
	})
	a.settingsCard(func() {
		for i, kb := range active {
			if i > 0 {
				a.settingsRowSep()
			}
			warn := ui.NewMemo(func() string {
				letters := a.activeKeyLetters()
				cf := rs.conflict.Get()
				if rs.recCmd.Get() == kb.cmd && cf.cmd == kb.cmd && cf.key != "" {
					return trf("刚按的 %s 已经给「%s」用了，换一个字母", cf.key, tr(cf.other))
				}
				if other, ok := a.keyConflictFor(active, letters, kb.cmd); ok {
					return trf("与「%s」冲突", tr(other))
				}
				if other, ok := readerKeyConflictFor(a.allShortcutBindings(), kb.cmd); ok {
					return trf("与「%s」冲突", tr(other))
				}
				return ""
			})
			ui.Row().Style(settingsRowStyle).Children(func() {
				ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
					ui.Text(tr(kb.label)).Style(s.FontSize(settingsRowLabel))
					ui.Show(func() bool { return warn.Get() != "" }, func() {
						ui.Text(warn.Get).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.Warning))
					})
				})
				a.settingsKeyControl(kb, rs)
			})
		}
	})
	a.settingsReaderKeys(rs)
}
