//go:build mygo_v0_pending

package app

import (
	"runtime"
	"sort"
	"strings"
	"sync"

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

type keyRecordState struct {
	recCmd         string
	needFocus      bool
	wasFocused     bool
	conflictCmd    string
	conflictKey    string
	conflictOther  string
	ignoreNextText string
}

var (
	keyRecMu sync.Mutex
	keyRecs  = map[*App]*keyRecordState{}
)

func (a *App) keyRecState() *keyRecordState {
	keyRecMu.Lock()
	defer keyRecMu.Unlock()
	st := keyRecs[a]
	if st == nil {
		st = &keyRecordState{}
		keyRecs[a] = st
	}
	return st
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
			rs.conflictCmd = cmd
			rs.conflictKey = letter
			rs.conflictOther = other.label
			return
		}
	}
	a.setKeyPref(cmd, letter)
	rs.recCmd = ""
	rs.conflictCmd = ""
	rs.conflictKey = ""
	rs.conflictOther = ""
	rs.wasFocused = false
}

func (a *App) resetKeyShortcuts(rs *keyRecordState) {
	for _, kb := range zoteroKeyBindings {
		a.setKeyPref(kb.cmd, kb.def)
	}
	rs.recCmd = ""
	rs.conflictCmd = ""
	rs.conflictKey = ""
	rs.conflictOther = ""
	rs.wasFocused = false
	rs.ignoreNextText = ""
}

func (a *App) settingsKeyCap(c *ui.Context, text string, borderCol ui.Color) {
	t := c.Theme()
	mono := platform.FontFamily(runtime.GOOS, platform.FontMono)
	ui.Box(c).
		MinWidth(22).
		Height(22).
		Padding(0, 6).
		Center().
		Background(t.Surface).
		BorderWidth(1, 1, 2, 1).
		BorderColor(borderCol).
		Radius(5).
		Children(func() {
			label := ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(t.Text)
			if len([]rune(text)) == 1 && text[0] < 0x80 {
				label.Font(mono)
			}
		})
}

func (a *App) settingsKeyControl(c *ui.Context, kb keyBinding, letter string, hasConflict bool, rs *keyRecordState) {
	t := c.Theme()
	mods := keyModCaps(runtime.GOOS)
	if rs.recCmd == kb.cmd {
		rec := ui.Row(c.Key("keyrec."+kb.cmd)).
			Padding(2).
			Gap(3).
			AlignItems(ui.Center).
			Radius(7).
			Background(t.Surface).
			BorderWidth(1).
			BorderColor(t.Accent).
			Shadow(0, 0, 0, 3, t.Focus).
			Focusable().
			FocusRing(false).
			Label(trf("正在录制「%s」快捷键", tr(kb.label)))
		if rs.needFocus {
			rec.Focus()
			rs.needFocus = false
			rs.wasFocused = false
		} else if rec.Focused() {
			rs.wasFocused = true
		} else if rs.wasFocused {
			rs.recCmd = ""
			rs.conflictCmd = ""
			rs.conflictKey = ""
			rs.conflictOther = ""
			rs.wasFocused = false
			c.Invalidate()
			return
		}
		rec.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputKeyDown:
				if ev.Key == ui.KeyEscape {
					rs.recCmd = ""
					rs.conflictCmd = ""
					rs.conflictKey = ""
					rs.conflictOther = ""
					rs.wasFocused = false
					rs.ignoreNextText = ""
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
			case ui.InputText:
				if rs.ignoreNextText != "" {
					prev := rs.ignoreNextText
					rs.ignoreNextText = ""
					if strings.ToUpper(strings.TrimSpace(ev.Text)) == prev {
						return true
					}
				}
				ch := keyChar(ev.Text)
				if _, ok := keyLetters[ch]; ok {
					a.applyRecordedKey(kb.cmd, ch, rs)
					return true
				}
			}
			return false
		})
		rec.Children(func() {
			for _, m := range mods {
				a.settingsKeyCap(c, m, t.Border)
			}
			ui.Text(c, tr("按一个字母…")).FontSize(12).TextColor(t.TextMuted).Padding(0, 6, 0, 4)
		})
		return
	}

	borderCol := t.Border
	if hasConflict {
		borderCol = t.Warning
	}
	btn := ui.ButtonBase(c.Key("keycap." + kb.cmd)).
		Padding(2).
		Gap(3).
		Radius(7).
		Cursor(ui.CursorPointer).
		Label(trf("修改「%s」快捷键", tr(kb.label)))
	btn.Children(func() {
		for _, m := range mods {
			a.settingsKeyCap(c, m, borderCol)
		}
		disp := letter
		if disp == "" {
			disp = "—"
		}
		a.settingsKeyCap(c, disp, borderCol)
	})
	if btn.Clicked() {
		rs.recCmd = kb.cmd
		rs.needFocus = true
		rs.wasFocused = false
		rs.conflictCmd = ""
		rs.conflictKey = ""
		rs.conflictOther = ""
		rs.ignoreNextText = ""
		c.Invalidate()
	}
}

func (a *App) settingsKeys(c *ui.Context) {
	t := c.Theme()
	rs := a.keyRecState()
	active := activeKeyBindings()
	letters := make(map[string]string, len(active))
	for _, kb := range active {
		letters[kb.cmd] = a.keyLetter(kb.cmd)
	}

	a.settingsHead(c, tr("快捷键"), tr("点右边的按键，再按一个字母就换好了。"))
	a.settingsCard(c, func() {
		for i, kb := range active {
			if i > 0 {
				a.settingsRowSep(c)
			}
			kb := kb
			letter := letters[kb.cmd]
			conflictOther, hasConflict := a.keyConflictFor(active, letters, kb.cmd)
			warnMsg := ""
			if rs.recCmd == kb.cmd && rs.conflictCmd == kb.cmd && rs.conflictKey != "" {
				warnMsg = trf("刚按的 %s 已经给「%s」用了，换一个字母", rs.conflictKey, tr(rs.conflictOther))
			} else if hasConflict {
				warnMsg = trf("与「%s」冲突", tr(conflictOther))
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(9, 14).MinHeight(40).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					ui.Text(c, tr(kb.label)).FontSize(settingsRowLabel)
					if warnMsg != "" {
						ui.Text(c, warnMsg).FontSize(settingsRowDesc).TextColor(t.Warning)
					}
				})
				a.settingsKeyControl(c, kb, letter, hasConflict, rs)
			})
		}
	})
	ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
		if ui.Button(c.Key("keys.reset"), tr("恢复默认")).Clicked() {
			a.resetKeyShortcuts(rs)
		}
	})
}
