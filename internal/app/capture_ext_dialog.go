package app

import (
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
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
		bumpRev(a.captureRev())
		return
	}
	bumpRev(a.captureRev())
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
		Content:       ui.View(a.wordDlgRoot(a.capturePairDialogView)),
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
		a.captureChanged()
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

func captureCountdown(expires time.Time) *ui.Signal[int] {
	c := ui.Current()
	left := func() int { return int(time.Until(expires).Seconds()) }
	rem := ui.NewSignal(left())
	var cancel func()
	var tick func()
	tick = func() {
		rem.Set(left())
		if rem.Peek() > 0 {
			cancel = c.After(time.Second, tick)
		}
	}
	if rem.Peek() > 0 {
		cancel = c.After(time.Second, tick)
	}
	ui.OnCleanup(func() {
		if cancel != nil {
			cancel()
		}
	})
	return rem
}

func (a *App) capturePairDialogView() {
	rev := a.captureRev()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(spaceSection, spaceSection), s.Gap(spacePair)).Children(func() {
		ui.Text(tr("浏览器扩展配对确认")).Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.DynamicOn(rev.Get, func(int) {
			ch, errMsg := a.currentCapturePairChallenge()
			ui.Column().Style(s.Grow(1), s.Gap(spacePair)).Children(func() {
				a.capturePairBody(ch, errMsg)
			})
		})
	})
}

func (a *App) capturePairBody(ch *connector.PairingChallenge, errMsg string) {
	muted := s.TextColor(s.Palette.TextMuted)
	if ch == nil {
		ui.Text(tr("当前没有待确认的浏览器扩展配对请求。")).Style(s.FontSize(12.5), muted, s.Grow(1))
		ui.Row().Style(s.Justify(s.End)).Children(func() {
			ui.Button(tr("关闭")).OnClick(a.closeCapturePairWindow)
		})
		return
	}

	clientDesc := ch.Name
	if ch.Browser != "" {
		clientDesc = trf("%s（%s）", ch.Name, ch.Browser)
	}
	ui.Text(trf("「%s」请求连接到 Gotero 文库。", clientDesc)).Style(s.FontSize(13))
	ui.Text(tr("请核对浏览器扩展弹窗中显示的 4 位确认码是否一致：")).Style(s.FontSize(12), muted)

	ui.Box().Style(s.Padding(spaceInset, spaceEdge), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text(ch.Code).Style(s.FontSize(34), s.FontWeight(s.Bold), s.Font("monospace"))
	})

	rem := captureCountdown(ch.ExpiresAt)
	expired := func() bool { return rem.Get() <= 0 }
	ui.Text(func() string {
		if expired() {
			return tr("配对请求已过期，请在浏览器扩展中重新发起连接。")
		}
		return captureRemainingText(rem.Get())
	}).Style(s.FontSize(12), s.Dynamic(func() s.Attr {
		if expired() {
			return s.TextColor(s.Palette.Danger)
		}
		return muted
	}))

	if errMsg != "" {
		ui.Text(errMsg).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
	}

	ui.Spacer()
	ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End), s.Align(s.Center)).Children(func() {
		ui.Button(tr("拒绝")).OnClick(func() { a.rejectCapturePairing(ch.PairID) })
		ui.PrimaryButton(tr("允许连接")).Disabled(expired).OnClick(func() { a.approveCapturePairing(ch.PairID) })
	})
}
