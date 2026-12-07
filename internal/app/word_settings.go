//go:build mygo_v0_pending

package app

import (
	"runtime"
	"sync"

	"github.com/egoist/mygo/ui"
	"gotero/internal/wordint"
)

type wordInstallView struct {
	state wordint.InstallState
	known bool
	busy  bool
	err   string
}

type wordInstallCache struct {
	mu       sync.Mutex
	state    wordint.InstallState
	known    bool
	busy     bool
	checking bool
	err      string
	toast    string
}

var wordInstall wordInstallCache

func (w *wordInstallCache) snapshot() wordInstallView {
	w.mu.Lock()
	defer w.mu.Unlock()
	return wordInstallView{state: w.state, known: w.known, busy: w.busy, err: w.err}
}

func (w *wordInstallCache) takeToast() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	msg := w.toast
	w.toast = ""
	return msg
}

func (w *wordInstallCache) startCheck(a *App) {
	w.mu.Lock()
	if w.busy || w.checking {
		w.mu.Unlock()
		return
	}
	w.checking = true
	w.mu.Unlock()
	a.bg(func() {
		st := wordint.CheckInstall()
		w.mu.Lock()
		w.state = st
		w.known = true
		w.checking = false
		w.mu.Unlock()
		a.onUI(func() {})
	})
}

func (w *wordInstallCache) startInstall(a *App) {
	w.mu.Lock()
	if w.busy {
		w.mu.Unlock()
		return
	}
	w.busy = true
	w.err = ""
	w.mu.Unlock()
	a.bg(func() {
		err := wordint.Install()
		var msg string
		if err != nil {
			msg = err.Error()
		}
		var st wordint.InstallState
		if err == nil {
			st = wordint.CheckInstall()
		}
		w.mu.Lock()
		w.busy = false
		w.known = true
		w.err = msg
		if err == nil {
			w.state = st
			w.toast = tr("装好了，重新打开 Word 就能用")
		}
		w.mu.Unlock()
		a.onUI(func() {})
	})
}

func wordInstallStatus(st wordint.InstallState) string {
	switch {
	case st.Outdated:
		return tr("有新版本")
	case st.Installed:
		return tr("已安装。重新打开 Word 后，在 Zotero 选项卡里插入引文")
	}
	return tr("把 Gotero 加到 Word 里，就能在 Word 里插入引文")
}

func wordInstallButton(st wordint.InstallState) string {
	switch {
	case st.Outdated:
		return tr("更新")
	case st.Installed:
		return tr("重新安装")
	}
	return tr("安装")
}

func wordInstallRowText(v wordInstallView) (string, bool, string) {
	if !v.known {
		return "", false, ""
	}
	if !v.state.WordFound {
		return tr("没有找到 Microsoft Word"), false, ""
	}
	label := wordInstallButton(v.state)
	if v.busy {
		return wordInstallStatus(v.state), false, tr("安装中…")
	}
	if v.err != "" {
		return v.err, true, label
	}
	return wordInstallStatus(v.state), false, label
}

func (a *App) settingsWordPluginRow(c *ui.Context, btnKey string) {
	t := c.Theme()
	if msg := wordInstall.takeToast(); msg != "" {
		c.Toast(msg)
	}
	v := wordInstall.snapshot()
	if !v.known && !v.busy {
		wordInstall.startCheck(a)
	}
	wordText, wordDanger, wordBtn := wordInstallRowText(v)
	if wordDanger {
		a.settingsRow(c, tr("Microsoft Word 插件"), "", func() {
			if wordBtn != "" {
				if ui.Button(c.Key(btnKey), wordBtn).Disabled(v.busy).Clicked() {
					wordInstall.startInstall(a)
				}
			}
		})
		ui.Text(c, wordText).Padding(0, 14, 8, 14).FontSize(11).TextColor(t.Danger)
		return
	}
	a.settingsRow(c, tr("Microsoft Word 插件"), wordText, func() {
		if wordBtn != "" {
			if ui.Button(c.Key(btnKey), wordBtn).Disabled(v.busy).Clicked() {
				wordInstall.startInstall(a)
			}
		}
	})
}

func (a *App) wordSettingsRow(c *ui.Context) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return
	}
	t := c.Theme()
	if msg := wordInstall.takeToast(); msg != "" {
		c.Toast(msg)
	}
	v := wordInstall.snapshot()
	if !v.known && !v.busy {
		wordInstall.startCheck(a)
	}
	text, danger, label := wordInstallRowText(v)
	a.settingsSection(c, "Word")
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(3).Grow(1).Children(func() {
			ui.Text(c, tr("Microsoft Word 插件")).FontSize(12)
			line := ui.Text(c, text).FontSize(11)
			if danger {
				line.TextColor(t.Danger)
			} else {
				line.TextColor(t.TextMuted)
			}
		})
		if label == "" {
			return
		}
		if ui.Button(c, label).Disabled(v.busy).Clicked() {
			wordInstall.startInstall(a)
		}
	})
}
