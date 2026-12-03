package app

import (
	"sort"
	"strings"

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
	{cmd: "library", label: "聚焦文库窗格", def: "L", run: func(a *App) { a.navFocus.Focus() }},
	{cmd: "quicksearch", label: "快速搜索", def: "K", run: func(a *App) { a.srch.focus = true }},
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
	if err := a.st.SetPref("keys."+cmd, keyChar(v)); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) keyAccelerator(cmd string) string {
	k := a.keyLetter(cmd)
	if k == "" {
		return ""
	}
	return "CmdOrCtrl+Shift+" + k
}

func (a *App) bindKeyShortcuts(c *ui.Context) {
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
		c.OnShortcut(ui.Cmd|ui.Shift, key, func() { run(a) })
	}
}

func (a *App) settingsKeys(c *ui.Context) {
	t := c.Theme()
	a.settingsSection(c, tr("快捷键"))
	if len(a.set.keyBufs) != len(zoteroKeyBindings) {
		a.set.keyBufs = make([]string, len(zoteroKeyBindings))
		for i, kb := range zoteroKeyBindings {
			a.set.keyBufs[i] = a.keyLetter(kb.cmd)
		}
	}
	for i, kb := range zoteroKeyBindings {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsLabel(c, tr(kb.label)+tr("：")).Grow(1)
			ui.Text(c, modPrefix(platform.ModCmd|platform.ModShift)).FontSize(settingsTextSize).TextColor(t.TextMuted)
			if kb.run == nil {
				ui.Text(c, a.set.keyBufs[i]).FontSize(settingsTextSize).TextColor(t.TextMuted).Width(44)
				return
			}
			if ui.TextInput(c, &a.set.keyBufs[i]).FontSize(settingsTextSize).Width(44).Label(tr(kb.label)).Changed() {
				a.setKeyPref(kb.cmd, a.set.keyBufs[i])
				a.set.keyBufs[i] = keyChar(a.set.keyBufs[i])
			}
		})
	}
	a.settingsHint(c, tr("灰色的项在本版 gotero 还没有对应功能。"))
}
