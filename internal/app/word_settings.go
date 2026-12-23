package app

import (
	"runtime"
	"sync"

	s "github.com/egoist/mygo/style"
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
	once     sync.Once
	rev      *ui.Signal[int]
}

var wordInstall wordInstallCache

func (w *wordInstallCache) sig() *ui.Signal[int] {
	w.once.Do(func() {
		w.rev = ui.NewSignal(0)
	})
	return w.rev
}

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
		a.onUI(func() { bumpRev(w.sig()) })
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
		a.onUI(func() { bumpRev(w.sig()) })
	})
}

func wordInstallStatusForOS(goos string, st wordint.InstallState) string {
	switch {
	case st.Outdated:
		return tr("有新版本")
	case st.Installed:
		if goos == "windows" {
			return tr("已安装。重新打开 Word 后，在 Gotero 选项卡里插入引文")
		}
		return tr("已安装。重新打开 Word 后，在 Zotero 选项卡里插入引文")
	}
	return tr("把 Gotero 加到 Word 里，就能在 Word 里插入引文")
}

func wordInstallStatus(st wordint.InstallState) string {
	return wordInstallStatusForOS(runtime.GOOS, st)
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

func (a *App) wordInstallWatch() func() wordInstallView {
	c := ui.Current()
	rev := wordInstall.sig()
	view := ui.NewMemo(func() wordInstallView {
		rev.Get()
		return wordInstall.snapshot()
	})
	ui.Watch(rev.Get, func(int, int) {
		if msg := wordInstall.takeToast(); msg != "" {
			c.Toast(msg)
		}
	})
	if v := wordInstall.snapshot(); !v.known && !v.busy {
		wordInstall.startCheck(a)
	}
	return view.Get
}

func (a *App) wordInstallControl(view func() wordInstallView) {
	label := func() string {
		_, _, label := wordInstallRowText(view())
		return label
	}
	ui.Show(func() bool { return label() != "" }, func() {
		ui.Button(label).
			Disabled(func() bool { return view().busy }).
			OnClick(func() {
				wordInstall.startInstall(a)
				bumpRev(wordInstall.sig())
			})
	})
}

func (a *App) settingsWordPluginRow(_ string) {
	view := a.wordInstallWatch()
	desc := func() string {
		text, danger, _ := wordInstallRowText(view())
		if danger {
			return ""
		}
		return text
	}
	a.settingsLiveRow(tr("Microsoft Word 插件"), desc, nil, func() {
		a.wordInstallControl(view)
	})
	settingsRowError(func() string {
		text, danger, _ := wordInstallRowText(view())
		if !danger {
			return ""
		}
		return text
	})
}

func (a *App) wordSettingsRow() {
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return
	}
	view := a.wordInstallWatch()
	a.settingsSection("Word")
	ui.Row().Style(s.Gap(spacePair), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1)).Children(func() {
			ui.Text(tr("Microsoft Word 插件")).Style(s.FontSize(12))
			ui.Text(func() string {
				text, _, _ := wordInstallRowText(view())
				return text
			}).Style(s.FontSize(11), s.Dynamic(func() s.Attr {
				if _, danger, _ := wordInstallRowText(view()); danger {
					return s.TextColor(s.Palette.Danger)
				}
				return s.TextColor(s.Palette.TextMuted)
			}))
		})
		a.wordInstallControl(view)
	})
}
