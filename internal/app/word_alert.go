package app

import (
	"fmt"
	"os"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type wordAlertContent struct {
	title    string
	body     string
	detail   string
	settings bool
}

func wordAlertOther(err error) wordAlertContent {
	return wordAlertContent{
		title:  "Gotero 连不上 Word",
		body:   "重启 Word 再点一次，还不行就重启 Gotero",
		detail: err.Error(),
	}
}

func (a *App) wordReportError(command string, err error) {
	fmt.Fprintln(os.Stderr, "word:", command, err)
	if wordAlertNeeded(err) {
		a.wordShowAlert(err)
	}
}

func (a *App) wordShowAlert(err error) {
	if !a.word.alert.CompareAndSwap(false, true) {
		return
	}
	content := wordAlertFor(err)
	var win *mygo.Window
	win = a.wordDlgWindow(content.title, 440, 190, func() {
		wordAlertView(content, func() { win.Close() })
	})
	win.OnClosed(func() { a.word.alert.Store(false) })
	mygo.App.Focus()
	win.Show()
	win.Focus()
}

func wordAlertView(content wordAlertContent, onClose func()) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Surface)).Children(func() {
		wordDlgHeader(content.title)
		ui.Column().Style(s.Grow(1), s.Padding(spaceInset, spaceEdge), s.Gap(spaceGroup)).Children(func() {
			ui.Text(content.body).Style(s.FontSize(12))
			if content.detail != "" {
				ui.Text(content.detail).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Row().Style(s.Height(52), s.NoShrink(true), s.Align(s.Center), s.Padding(0, spaceEdge), s.Gap(spaceGroup)).Children(func() {
			ui.Spacer()
			if content.settings {
				ui.Button("知道了").OnClick(onClose)
				ui.PrimaryButton("打开系统设置").OnClick(func() {
					mygo.Shell.OpenExternal(wordAutomationSettingsURL)
					onClose()
				})
				return
			}
			ui.PrimaryButton("知道了").OnClick(onClose)
		})
	})
}
