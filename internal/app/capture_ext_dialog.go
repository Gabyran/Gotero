//go:build mygo_v0_pending

package app

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
)

func (a *App) openCapturePairDialog(ch connector.PairingChallenge) {
	st := a.captureState()
	c := ch
	st.mu.Lock()
	st.activePair = &c
	st.pairErr = ""
	existing := st.pairWin
	st.mu.Unlock()

	if existing != nil {
		existing.Show()
		existing.Focus()
		existing.Update(func() {})
		return
	}
	if a.win == nil {
		return
	}

	opts := mygo.WindowOptions{
		Title:         tr("浏览器扩展配对确认"),
		Width:         440,
		Height:        320,
		MinWidth:      400,
		MinHeight:     280,
		DisableResize: true,
		Content:       ui.View(a.capturePairDialogView),
	}
	if a.win != nil {
		opts.Parent = a.win
		opts.Modal = true
	}
	w := mygo.NewWindow(opts)
	st.mu.Lock()
	st.pairWin = w
	st.mu.Unlock()

	w.OnClosed(func() {
		st.mu.Lock()
		if st.pairWin == w {
			st.pairWin = nil
		}
		cur := st.activePair
		srv := st.srv
		st.activePair = nil
		st.mu.Unlock()

		if cur != nil && srv != nil {
			_ = srv.RejectPairing(cur.PairID)
		}
		if a.settingsWin != nil {
			a.settingsWin.Invalidate()
		}
	})
	w.Show()
	w.Focus()
}

func (a *App) closeCapturePairWindow() {
	st := a.existingCaptureState()
	if st == nil {
		return
	}
	st.mu.Lock()
	win := st.pairWin
	st.mu.Unlock()
	if win != nil {
		win.Close()
	}
}

func (a *App) currentCapturePairChallenge() (*connector.PairingChallenge, string) {
	st := a.existingCaptureState()
	if st == nil {
		return nil, ""
	}
	st.mu.Lock()
	var ch *connector.PairingChallenge
	if st.activePair != nil {
		copyCh := *st.activePair
		ch = &copyCh
	}
	srv := st.srv
	errMsg := st.pairErr
	st.mu.Unlock()

	if ch == nil && srv != nil {
		if pending := srv.PendingPairings(); len(pending) > 0 {
			copyCh := pending[0]
			ch = &copyCh
		}
	}
	return ch, errMsg
}

func captureRemainingText(seconds int) string {
	if seconds <= 0 {
		return tr("配对请求已过期")
	}
	if seconds >= 60 {
		return trf("剩余有效时间：%d 分 %02d 秒", seconds/60, seconds%60)
	}
	return trf("剩余有效时间：%d 秒", seconds)
}

func (a *App) capturePairDialogView(c *ui.Context) {
	t := c.Theme()
	ch, errMsg := a.currentCapturePairChallenge()

	ui.Column(c).Fill().Padding(22, 24).Gap(12).Children(func() {
		ui.Text(c, tr("浏览器扩展配对确认")).FontSize(16).Bold()
		if ch == nil {
			ui.Text(c, tr("当前没有待确认的浏览器扩展配对请求。")).FontSize(12.5).TextColor(t.TextMuted).Grow(1)
			ui.Row(c).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("capture-pair-close"), tr("关闭")).Clicked() {
					a.closeCapturePairWindow()
				}
			})
			return
		}

		clientDesc := ch.Name
		if ch.Browser != "" {
			clientDesc = trf("%s（%s）", ch.Name, ch.Browser)
		}
		ui.Text(c, trf("「%s」请求连接到 Gotero 文库。", clientDesc)).FontSize(13)
		ui.Text(c, tr("请核对浏览器扩展弹窗中显示的 4 位确认码是否一致：")).FontSize(12).TextColor(t.TextMuted)

		ui.Box(c).Padding(14, 20).Radius(10).Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Text(c, ch.Code).FontSize(34).Bold().Font("monospace")
		})

		rem := int(time.Until(ch.ExpiresAt).Seconds())
		expired := rem <= 0
		if expired {
			ui.Text(c, tr("配对请求已过期，请在浏览器扩展中重新发起连接。")).FontSize(12).TextColor(t.Danger)
		} else {
			ui.Text(c, captureRemainingText(rem)).FontSize(12).TextColor(t.TextMuted)
			c.After(time.Second)
		}

		if errMsg != "" {
			ui.Text(c, errMsg).FontSize(11.5).TextColor(t.Danger)
		}

		ui.Spacer(c)
		ui.Row(c).Gap(10).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			if ui.Button(c.Key("capture-pair-reject"), tr("拒绝")).Clicked() {
				a.rejectCapturePairing(ch.PairID)
			}
			if ui.PrimaryButton(c.Key("capture-pair-approve"), tr("允许连接")).Disabled(expired).Clicked() {
				a.approveCapturePairing(ch.PairID)
			}
		})
	})
}
