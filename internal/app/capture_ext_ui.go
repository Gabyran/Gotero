package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
)

// Keep exported/shared test symbol intact; UI now renders concise card-row copy.
const captureZoteroCompatLabel = "兼容旧版 Zotero Connector 协议（/connector/*）"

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

func captureQuietButton(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Padding(5, 9).Radius(6).Label(label)
	if b.Pressed() {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(settingsRowLabel).TextColor(t.Text).SingleLine()
	})
	return b
}

func captureCode4(c *ui.Context, code string) {
	t := c.Theme()
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		for _, r := range code {
			ui.Box(c).Size(26, 30).Radius(6).Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, string(r)).FontSize(16).FontWeight(600).Font("monospace")
			})
		}
	})
}

func captureStepRow(c *ui.Context, num string, active bool, title, desc string, body func()) {
	t := c.Theme()
	ui.Row(c).AlignItems(ui.Start).Gap(10).Children(func() {
		bg, fg := t.SurfacePressed, t.Text
		if active {
			bg, fg = t.Accent, t.AccentText
		}
		ui.Box(c).Size(20, 20).Radius(10).Background(bg).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Text(c, num).FontSize(11).FontWeight(600).TextColor(fg)
		})
		ui.Column(c).Gap(2).Grow(1).Children(func() {
			ui.Text(c, title).FontSize(settingsRowLabel)
			if desc != "" {
				ui.Text(c, desc).FontSize(settingsRowDesc).TextColor(t.TextMuted)
			}
			if body != nil {
				ui.Box(c).Height(6)
				body()
			}
		})
	})
}

func (a *App) captureInlinePairingCard(c *ui.Context, p connector.PairingChallenge) {
	t := c.Theme()
	rem := int(time.Until(p.ExpiresAt).Seconds())
	expired := rem <= 0
	if !expired {
		c.After(time.Second)
	}
	who := p.Name
	if p.Browser != "" {
		if who == "" {
			who = p.Browser
		} else if !strings.Contains(who, p.Browser) {
			who = trf("%s（%s）", who, p.Browser)
		}
	}
	if who == "" {
		who = tr("浏览器扩展")
	}
	ui.Row(c.Key("capture-pending-"+p.PairID)).Padding(10, 12).Gap(10).Radius(8).Background(t.Background).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Gap(2).Grow(1).Children(func() {
			ui.Text(c, trf("%s 想连接", who)).FontSize(settingsRowLabel)
			if expired {
				ui.Text(c, tr("该配对请求已过期")).FontSize(11.5).TextColor(t.Danger)
			} else {
				ui.Text(c, captureRemainingText(rem)).FontSize(11.5).TextColor(t.TextMuted)
			}
		})
		captureCode4(c, p.Code)
		if ui.Button(c.Key("capture-pending-reject-"+p.PairID), tr("拒绝")).Clicked() {
			a.rejectCapturePairing(p.PairID)
		}
		if ui.PrimaryButton(c.Key("capture-pending-approve-"+p.PairID), tr("允许连接")).Disabled(expired).Clicked() {
			a.approveCapturePairing(p.PairID)
		}
	})
}

func (a *App) captureExtPane(c *ui.Context) {
	t := c.Theme()
	snap := a.captureStatus()
	pending := a.pendingCapturePairings()
	clients := a.listCaptureClients()

	ui.Column(c).FillWidth().Gap(6).Children(func() {
		a.settingsHead(c, tr("浏览器扩展"), tr("装上「Gotero 抓取」扩展，在论文页面点一下就能存进文库。"))
		ui.Box(c).Height(6)

		if len(clients) == 0 {
			a.settingsCard(c, func() {
				ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(12, 14).Children(func() {
					ui.Column(c).Gap(2).Grow(1).Children(func() {
						ui.Text(c, tr("还没有浏览器连上")).FontSize(14).FontWeight(500)
						ui.Text(c, tr("装好扩展后按下面三步走，一次就好。")).FontSize(settingsRowDesc).TextColor(t.TextMuted)
						if snap.portConflict {
							ui.Text(c, trf("端口 %d 冲突：%s", connector.CaptureDefaultPort, snap.statusMsg)).FontSize(settingsRowDesc).TextColor(t.Danger)
						} else if snap.listenErr != "" {
							ui.Text(c, snap.statusMsg).FontSize(settingsRowDesc).TextColor(t.Danger)
						} else if !snap.running {
							ui.Text(c, snap.statusMsg).FontSize(settingsRowDesc).TextColor(t.TextMuted)
						}
					})
					if ui.PrimaryButton(c.Key("capture-open-install-wizard"), tr("安装到浏览器…")).Clicked() {
						a.openCaptureInstallWizard()
					}
				})
				a.settingsRowSep(c)
				ui.Column(c).Gap(8).Padding(14, 14, 16, 14).Children(func() {
					captureStepRow(c, "1", false, tr("在 Chrome、Edge 或 Firefox 里装好扩展"), tr("点上面的按钮会打开安装向导，内置 715 条站点识别规则"), nil)
					captureStepRow(c, "2", false, tr("在扩展里点「连接 Gotero」"), "", nil)
					captureStepRow(c, "3", len(pending) > 0, tr("这里会出现一个确认码，和扩展里显示的一样就点「允许连接」"), "", func() {
						for _, req := range pending {
							a.captureInlinePairingCard(c, req)
						}
					})
				})
			})
		} else {
			a.settingsCard(c, func() {
				ui.Row(c).AlignItems(ui.Center).Gap(12).Padding(12, 14).Children(func() {
					ui.Column(c).Gap(3).Grow(1).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
							dot := ui.Box(c).Size(7, 7).Radius(4)
							title := tr("扩展在线")
							switch {
							case snap.running:
								dot.Background(t.Success)
							case snap.portConflict:
								dot.Background(t.Danger)
								title = trf("端口 %d 冲突", connector.CaptureDefaultPort)
							case snap.listenErr != "":
								dot.Background(t.Danger)
								title = tr("本地抓取服务未运行")
							default:
								dot.Border(1.5, t.TextMuted)
								title = tr("本地抓取服务未运行")
							}
							ui.Text(c, title).FontSize(14).FontWeight(500)
						})
						switch {
						case snap.portConflict:
							ui.Text(c, trf("端口 %d 冲突：%s", connector.CaptureDefaultPort, snap.statusMsg)).FontSize(settingsRowDesc).TextColor(t.Danger)
						case snap.listenErr != "":
							ui.Text(c, snap.statusMsg).FontSize(settingsRowDesc).TextColor(t.Danger)
						case !snap.running:
							ui.Text(c, snap.statusMsg).FontSize(settingsRowDesc).TextColor(t.TextMuted)
						default:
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
							ui.Text(c, desc).FontSize(settingsRowDesc).TextColor(t.TextMuted)
						}
					})
				})
			})

			if len(pending) > 0 {
				a.settingsCap(c, tr("待处理配对请求"), nil)
				a.settingsCard(c, func() {
					for i, req := range pending {
						if i > 0 {
							a.settingsRowSep(c)
						}
						ui.Box(c).Padding(10, 14).Children(func() {
							a.captureInlinePairingCard(c, req)
						})
					}
				})
			}

			a.settingsCap(c, tr("已连上的浏览器"), nil)
			a.settingsCard(c, func() {
				for i, cl := range clients {
					client := cl
					if i > 0 {
						a.settingsRowSep(c)
					}
					label := client.Name
					if label == "" {
						label = client.Browser
					} else if client.Browser != "" && !strings.Contains(label, client.Browser) {
						label = trf("%s（%s）", label, client.Browser)
					}
					if label == "" {
						label = tr("浏览器扩展")
					}
					desc := trf("这台电脑 · %s连上", formatCaptureDate(client.CreatedAt))
					if !client.LastUsedAt.IsZero() {
						desc = trf("这台电脑 · %s连上 · 最近使用 %s", formatCaptureDate(client.CreatedAt), formatCaptureTime(client.LastUsedAt))
					}
					ui.Box(c.Key("capture-client-" + client.ID)).Children(func() {
						a.settingsRow(c, label, desc, func() {
							if captureQuietButton(c, "capture-revoke-"+client.ID, tr("断开")).Clicked() {
								a.revokeCaptureClient(client.ID)
								c.Toast(tr("已断开连接"))
							}
						})
					})
				}
				a.settingsRowSep(c)
				ui.Row(c).AlignItems(ui.Center).Padding(9, 14).MinHeight(40).Children(func() {
					if ui.Button(c.Key("capture-open-install-wizard"), tr("连接另一个浏览器…")).Clicked() {
						a.openCaptureInstallWizard()
					}
				})
			})
		}

		a.settingsCap(c, tr("旧版兼容"), nil)
		a.settingsCard(c, func() {
			compat := a.st.PrefBool(connector.PrefZoteroCompat, true)
			if a.settingsSwitchRow(c, "capture-zotero-compat", tr("兼容旧版 Zotero Connector"), tr("已经装了 Zotero 官方扩展的话，不用换也能存进 Gotero"), &compat) {
				a.setBoolPref(connector.PrefZoteroCompat, compat)
			}
		})
	})
}
