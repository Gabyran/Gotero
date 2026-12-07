//go:build mygo_v0_pending

package app

import (
	"fmt"
	"os"

	"github.com/egoist/mygo"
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
	win = a.wordDlgWindow(content.title, 440, 190, func(c *ui.Context) {
		wordAlertView(c, content, func() { win.Close() })
	})
	win.OnClosed(func() { a.word.alert.Store(false) })
	mygo.App.Focus()
	win.Show()
	win.Focus()
}

func wordAlertView(c *ui.Context, content wordAlertContent, onClose func()) {
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Surface).Children(func() {
		wordDlgHeader(c, content.title)
		ui.Column(c).Grow(1).Padding(16, 20).Gap(6).Children(func() {
			ui.Text(c, content.body).FontSize(12)
			if content.detail != "" {
				ui.Text(c, content.detail).FontSize(11).TextColor(t.TextMuted)
			}
		})
		ui.Row(c).Height(52).Shrink(0).AlignItems(ui.Center).Padding(0, 20).Gap(8).Children(func() {
			ui.Spacer(c)
			if content.settings {
				if ui.Button(c.Key("word-alert-close"), "知道了").Clicked() {
					onClose()
				}
				if ui.PrimaryButton(c.Key("word-alert-settings"), "打开系统设置").Clicked() {
					mygo.Shell.OpenExternal(wordAutomationSettingsURL)
					onClose()
				}
				return
			}
			if ui.PrimaryButton(c.Key("word-alert-close"), "知道了").Clicked() {
				onClose()
			}
		})
	})
}
