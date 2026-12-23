package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
)

const captureZoteroCompatLabel = "兼容旧版 Zotero Connector"

func formatCaptureTime(ts time.Time) string {
	if ts.IsZero() {
		return tr("尚未使用")
	}
	local := ts.Local()
	now := time.Now().Local()
	if local.Year() == now.Year() && local.YearDay() == now.YearDay() {
		return trf("今天 %s", local.Format("15:04"))
	}
	return local.Format("2006-01-02 15:04")
}

func formatCaptureDate(ts time.Time) string {
	if ts.IsZero() {
		return tr("未知时间")
	}
	local := ts.Local()
	now := time.Now().Local()
	if i18n.Current() == i18n.EnUS {
		if local.Year() == now.Year() {
			return local.Format("Jan 2")
		}
		return local.Format("Jan 2, 2006")
	}
	if local.Year() == now.Year() {
		return local.Format("1 月 2 日")
	}
	return local.Format("2006 年 1 月 2 日")
}

func captureCode4(code string) {
	ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
		for _, r := range code {
			ui.Box().Style(s.Width(26), s.Height(30), s.Radius(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(string(r)).Style(s.FontSize(16), s.FontWeight(600), s.Font("monospace"))
			})
		}
	})
}

func captureStepRow(num string, active bool, title, desc string, body func()) {
	ui.Row().Style(s.Align(s.Start), s.Gap(spaceGroup)).Children(func() {
		bg, fg := s.Palette.SurfacePressed, s.Palette.Text
		if active {
			bg, fg = s.Palette.Accent, s.Palette.AccentText
		}
		ui.Box().Style(s.Width(20), s.Height(20), s.Radius(10), s.Background(bg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(num).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(fg))
		})
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1)).Children(func() {
			ui.Text(title).Style(s.FontSize(settingsRowLabel))
			if desc != "" {
				ui.Text(desc).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted))
			}
			if body != nil {
				ui.Box().Style(s.Height(spaceTight))
				body()
			}
		})
	})
}

func captureClientLabel(name, browser string) string {
	label := name
	if label == "" {
		label = browser
	} else if browser != "" && !strings.Contains(label, browser) {
		label = trf("%s（%s）", label, browser)
	}
	if label == "" {
		label = tr("浏览器扩展")
	}
	return label
}

func (a *App) captureInlinePairingCard(p connector.PairingChallenge) {
	rem := captureCountdown(p.ExpiresAt)
	expired := func() bool { return rem.Get() <= 0 }
	who := captureClientLabel(p.Name, p.Browser)
	ui.Row().Style(s.Padding(spacePair, spacePair), s.Gap(spaceGroup), s.Radius(8), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1)).Children(func() {
			ui.Text(trf("%s 想连接", who)).Style(s.FontSize(settingsRowLabel))
			ui.Text(func() string {
				if expired() {
					return tr("该配对请求已过期")
				}
				return captureRemainingText(rem.Get())
			}).Style(s.FontSize(11.5), s.Dynamic(func() s.Attr {
				if expired() {
					return s.TextColor(s.Palette.Danger)
				}
				return s.TextColor(s.Palette.TextMuted)
			}))
		})
		captureCode4(p.Code)
		ui.Button(tr("拒绝")).OnClick(func() { a.rejectCapturePairing(p.PairID) })
		ui.PrimaryButton(tr("允许连接")).Disabled(expired).OnClick(func() { a.approveCapturePairing(p.PairID) })
	})
}

func (a *App) captureExtPane() {
	rev := a.captureRev()
	prefs := a.sig().prefsRev
	compat := ui.NewSignal(a.st.PrefBool(connector.PrefZoteroCompat, true))
	ui.Watch(prefs.Get, func(int, int) { compat.Set(a.st.PrefBool(connector.PrefZoteroCompat, true)) })

	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
		a.settingsHead(tr("浏览器扩展"), tr("装上「Gotero 抓取」扩展，在论文页面点一下就能存进文库。"))
		ui.DynamicOn(rev.Get, func(int) {
			ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(a.captureExtBody)
		})

		a.settingsCap(tr("旧版兼容"), nil)
		a.settingsCard(func() {
			a.settingsSwitchRow(tr(captureZoteroCompatLabel), tr("已经装了 Zotero 官方扩展的话，不用换也能存进 Gotero"), compat, func(on bool) {
				a.setBoolPref(connector.PrefZoteroCompat, on)
			})
		})
	})
}

func (a *App) captureExtBody() {
	snap := a.captureStatus()
	pending := a.pendingCapturePairings()
	clients := a.listCaptureClients()
	if len(clients) == 0 {
		a.captureExtOnboarding(snap, pending)
		return
	}

	a.settingsCard(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(spacePair), s.Padding(spacePair, spaceInset)).Children(func() {
			ui.Column().Style(s.Gap(spaceTight), s.Grow(1)).Children(func() {
				captureExtStatusHead(snap)
				if !snap.running {
					captureExtStatusError(snap)
					return
				}
				var latest time.Time
				for _, cl := range clients {
					if cl.LastUsedAt.After(latest) {
						latest = cl.LastUsedAt
					}
				}
				desc := trf("已在 %s 监听 · 内置 715 条站点识别规则", snap.addr)
				if !latest.IsZero() {
					desc = trf("最近抓取：%s · 监听 %s", formatCaptureTime(latest), snap.addr)
				}
				ui.Text(desc).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted))
			})
		})
	})

	if len(pending) > 0 {
		a.settingsCap(tr("待处理配对请求"), nil)
		a.settingsCard(func() {
			for i, req := range pending {
				if i > 0 {
					a.settingsRowSep()
				}
				ui.Box().Style(s.Padding(spacePair, spaceInset)).Children(func() {
					a.captureInlinePairingCard(req)
				})
			}
		})
	}

	a.settingsCap(tr("已连上的浏览器"), nil)
	a.settingsCard(func() {
		for i, client := range clients {
			if i > 0 {
				a.settingsRowSep()
			}
			desc := trf("这台电脑 · %s连上", formatCaptureDate(client.CreatedAt))
			if !client.LastUsedAt.IsZero() {
				desc = trf("这台电脑 · %s连上 · 最近使用 %s", formatCaptureDate(client.CreatedAt), formatCaptureTime(client.LastUsedAt))
			}
			a.settingsRow(captureClientLabel(client.Name, client.Browser), desc, func() {
				c := ui.Current()
				ui.Button(tr("断开")).OnClick(func() {
					c.Toast(tr("已断开连接"))
					a.revokeCaptureClient(client.ID)
				})
			})
		}
		a.settingsRowSep()
		ui.Row().Style(s.Align(s.Center), s.Padding(spaceGroup, spaceInset), s.MinHeight(40)).Children(func() {
			ui.Button(tr("连接另一个浏览器…")).OnClick(a.openCaptureInstallWizard)
		})
	})
}

func captureExtStatusError(snap captureStatusSnapshot) {
	text, color := snap.statusMsg, s.Palette.TextMuted
	switch {
	case snap.portConflict:
		text, color = trf("端口 %d 冲突：%s", connector.CaptureDefaultPort, snap.statusMsg), s.Palette.Danger
	case snap.listenErr != "":
		color = s.Palette.Danger
	}
	ui.Text(text).Style(s.FontSize(settingsRowDesc), s.TextColor(color))
}

func captureExtStatusHead(snap captureStatusSnapshot) {
	c := ui.Current()
	title := tr("扩展在线")
	dot := s.Background(func() s.Color { return margin(c.Theme()).OK })
	switch {
	case snap.running:
	case snap.portConflict:
		title = trf("端口 %d 冲突", connector.CaptureDefaultPort)
		dot = s.Background(s.Palette.Danger)
	case snap.listenErr != "":
		title = tr("本地抓取服务未运行")
		dot = s.Background(s.Palette.Danger)
	default:
		title = tr("本地抓取服务未运行")
		dot = s.Of(s.BorderWidth(1.5), s.BorderColor(s.Palette.TextMuted))
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), dot)
		ui.Text(title).Style(s.FontSize(14), s.FontWeight(500))
	})
}

func (a *App) captureExtOnboarding(snap captureStatusSnapshot, pending []connector.PairingChallenge) {
	a.settingsCard(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(spacePair), s.Padding(spacePair, spaceInset)).Children(func() {
			ui.Column().Style(s.Gap(spaceTight), s.Grow(1)).Children(func() {
				ui.Text(tr("还没有浏览器连上")).Style(s.FontSize(14), s.FontWeight(500))
				ui.Text(tr("装好扩展后按下面三步走，一次就好。")).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted))
				if snap.portConflict || snap.listenErr != "" || !snap.running {
					captureExtStatusError(snap)
				}
			})
			ui.PrimaryButton(tr("安装到浏览器…")).OnClick(a.openCaptureInstallWizard)
		})
		a.settingsRowSep()
		ui.Column().Style(s.Gap(spaceGroup), s.Padding(spaceInset, spaceInset, spaceInset, spaceInset)).Children(func() {
			captureStepRow("1", false, tr("在 Chrome、Edge 或 Firefox 里装好扩展"), tr("点上面的按钮会打开安装向导，内置 715 条站点识别规则"), nil)
			captureStepRow("2", false, tr("在扩展里点「连接 Gotero」"), "", nil)
			captureStepRow("3", len(pending) > 0, tr("这里会出现一个确认码，和扩展里显示的一样就点「允许连接」"), "", func() {
				for _, req := range pending {
					a.captureInlinePairingCard(req)
				}
			})
		})
	})
}
