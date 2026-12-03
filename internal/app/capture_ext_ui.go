package app

import (
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
)

const captureZoteroCompatLabel = "兼容旧版 Zotero Connector 协议（/connector/*）"

func formatCaptureTime(ts time.Time) string {
	if ts.IsZero() {
		return tr("尚未使用")
	}
	return ts.Local().Format("2006-01-02 15:04")
}

func (a *App) captureExtPane(c *ui.Context) {
	t := c.Theme()
	snap := a.captureStatus()
	pending := a.pendingCapturePairings()
	clients := a.listCaptureClients()

	ui.Column(c).Fill().Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("浏览器扩展（Gotero 抓取）")).FontSize(13).Bold().Grow(1)
			if ui.PrimaryButton(c.Key("capture-open-install-wizard"), tr("安装到浏览器…")).Clicked() {
				a.openCaptureInstallWizard()
			}
		})
		ui.Column(c).Padding(12, 14).Gap(6).Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				a.settingsLabel(c, tr("本地抓取服务："))
				if snap.running {
					ui.Badge(c, tr("运行中")).FontSize(10.5)
					ui.Text(c, snap.addr).FontSize(settingsTextSize).Font("monospace").Selectable()
				} else {
					ui.Badge(c, tr("未运行")).FontSize(10.5)
				}
			})
			if snap.portConflict {
				ui.Text(c, trf("端口 %d 冲突：%s", connector.CaptureDefaultPort, snap.statusMsg)).FontSize(11.5).TextColor(t.Danger)
			} else if snap.listenErr != "" {
				ui.Text(c, snap.statusMsg).FontSize(11.5).TextColor(t.Danger)
			} else if snap.running {
				a.settingsHint(c, trf("已在本机 %s 等待「Gotero 抓取」扩展连接（默认端口 23129）。", snap.addr))
			} else {
				a.settingsHint(c, snap.statusMsg)
			}
			a.settingsHint(c, tr("扩展自带 715 条站点识别规则，随扩展一起更新。"))
			a.settingsHint(c, tr("首次连接需核对 4 位配对确认码；本地仅持久化令牌哈希，不保存明文令牌。"))
		})

		if len(pending) > 0 {
			a.settingsSection(c, tr("待处理配对请求"))
			for _, req := range pending {
				p := req
				rem := int(time.Until(p.ExpiresAt).Seconds())
				expired := rem <= 0
				if !expired {
					c.After(time.Second)
				}
				ui.Column(c.Key("capture-pending-"+p.PairID)).Padding(12, 14).Gap(8).Radius(8).Background(t.Surface).Border(1, t.Accent).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						title := p.Name
						if p.Browser != "" {
							title = trf("%s（%s）", p.Name, p.Browser)
						}
						ui.Text(c, title).FontSize(settingsTextSize).Bold().Grow(1)
						ui.Badge(c, trf("确认码 %s", p.Code)).FontSize(11).Font("monospace")
					})
					if expired {
						ui.Text(c, tr("该配对请求已过期")).FontSize(11).TextColor(t.Danger)
					} else {
						a.settingsHint(c, captureRemainingText(rem))
					}
					ui.Row(c).Gap(8).Justify(ui.End).AlignItems(ui.Center).Children(func() {
						if ui.Button(c.Key("capture-pending-reject-"+p.PairID), tr("拒绝")).Clicked() {
							a.rejectCapturePairing(p.PairID)
						}
						if ui.PrimaryButton(c.Key("capture-pending-approve-"+p.PairID), tr("允许连接")).Disabled(expired).Clicked() {
							a.approveCapturePairing(p.PairID)
						}
					})
				})
			}
		}

		a.settingsSection(c, tr("已配对浏览器"))
		if snap.extMsg != "" {
			a.settingsHint(c, snap.extMsg)
		}
		if len(clients) == 0 {
			a.settingsHint(c, tr("暂无已配对浏览器。安装「Gotero 抓取」扩展后点击连接，即可在此核对确认码并管理授权。"))
		} else {
			for _, cl := range clients {
				client := cl
				ui.Row(c.Key("capture-client-"+client.ID)).Padding(10, 12).Gap(10).Radius(8).Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Gap(3).Grow(1).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, client.Name).FontSize(settingsTextSize).Bold()
							browserLabel := client.Browser
							if browserLabel == "" {
								browserLabel = tr("浏览器扩展")
							}
							ui.Badge(c, browserLabel).FontSize(10.5)
						})
						a.settingsHint(c, trf("配对时间：%s · 最近使用：%s", formatCaptureTime(client.CreatedAt), formatCaptureTime(client.LastUsedAt)))
					})
					if ui.Button(c.Key("capture-revoke-"+client.ID), tr("断开连接")).Clicked() {
						a.revokeCaptureClient(client.ID)
						c.Toast(tr("已断开连接"))
					}
				})
			}
		}

		a.settingsSection(c, tr("旧版兼容"))
		compat := a.st.PrefBool(connector.PrefZoteroCompat, true)
		compatLabel := tr(captureZoteroCompatLabel)
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.Switch(c.Key("capture-zotero-compat"), &compat).Label(compatLabel).Changed() {
				a.setBoolPref(connector.PrefZoteroCompat, compat)
			}
			a.settingsLabel(c, compatLabel)
		})
		a.settingsHint(c, tr("默认开启，用于在 23119 端口兼容旧版 Zotero Connector 的 /connector/* 抓取请求。关闭后不影响 Word 插件与本地 MCP 服务。"))
	})
}
