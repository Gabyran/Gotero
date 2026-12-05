package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/mcpclients"
)

const (
	prefMCPEnabled      = "mcp.enabled"
	prefMCPWriteEnabled = "mcp.writeEnabled"
	mcpSwitchText       = "允许本机的 AI 工具读取文库"
	mcpWriteSwitchText  = "允许 AI 工具修改文库"
)

func mcpEndpoint() string {
	return "http://127.0.0.1:" + strconv.Itoa(connector.DefaultPort) + "/mcp"
}

func mcpStdioCommand() string {
	return "gotero mcp"
}

func mcpLocalText(zh, en string) string {
	if i18n.Current() == i18n.EnUS {
		return en
	}
	return zh
}

func (a *App) mcpClientEnv() mcpclients.Env {
	if a.set.mcpEnv != nil {
		return a.set.mcpEnv()
	}
	return mcpclients.DefaultEnv(mcpEndpoint())
}

func (a *App) ensureMCPClients(force bool) []mcpclients.Client {
	if force || !a.set.mcpClientsLoaded {
		a.set.mcpClients = mcpclients.Scan(a.mcpClientEnv())
		a.set.mcpClientsLoaded = true
	}
	return a.set.mcpClients
}

func mcpConnectedCount(clients []mcpclients.Client) int {
	n := 0
	for _, cl := range clients {
		if cl.Connected {
			n++
		}
	}
	return n
}

func (a *App) openMCPConnectModal() {
	a.ensureMCPClients(true)
	a.set.mcpModalErr = ""
	a.set.mcpModalMsg = ""
	if len(a.set.mcpClients) == 0 {
		a.set.mcpModalTab = 1
	} else {
		a.set.mcpModalTab = 0
	}
	a.set.mcpModalOpen = true
}

// settingsMCP renders the standalone AI Tools (MCP) settings section (used by screenshot tests).
func (a *App) settingsMCP(c *ui.Context) {
	a.settingsCap(c, tr("AI 工具"), nil)
	a.settingsMCPCard(c)
}

// settingsMCPCard renders the unified R2-B AI Tools (MCP) card and its re-enterable connect modal.
func (a *App) settingsMCPCard(c *ui.Context) {
	t := c.Theme()
	a.settingsCard(c, func() {
		enabled := a.st.PrefBool(prefMCPEnabled, false)
		if a.settingsSwitchRow(c, "adv.mcpEnabled", tr(mcpSwitchText),
			mcpLocalText(
				"支持 MCP 的工具可搜索条目、读全文和批注，默认只读",
				"Local MCP tools can search items and read full text and annotations (read-only by default)",
			), &enabled) {
			a.setBoolPref(prefMCPEnabled, enabled)
			if enabled {
				a.ensureMCPClients(true)
			}
		}
		if !enabled {
			return
		}

		writeEnabled := a.st.PrefBool(prefMCPWriteEnabled, false)
		a.settingsRowSep(c)
		if a.settingsSwitchRow(c, "adv.mcpWriteEnabled",
			mcpLocalText(mcpWriteSwitchText, "Allow AI tools to modify library"),
			mcpLocalText(
				"可编辑条目、笔记与批注，删除仍需显式确认",
				"Create/edit items, notes, and annotations; destructive deletes still require confirmation",
			), &writeEnabled) {
			a.setBoolPref(prefMCPWriteEnabled, writeEnabled)
		}

		clients := a.ensureMCPClients(false)
		connectedCount := mcpConnectedCount(clients)
		endpoint := mcpEndpoint()
		stdioCmd := mcpStdioCommand()

		// Row 3: HTTP endpoint + Copy + Connect Agent (with live connected badge).
		a.settingsRowSep(c)
		a.settingsMCPEndpointRow(c,
			mcpLocalText("HTTP 地址", "HTTP Endpoint"),
			endpoint,
			mcpLocalText(
				"Gotero 运行时可用，复制发给 Agent 即可配置",
				"Available while Gotero is running; copy to any MCP agent to configure",
			),
			func() {
				if ui.Button(c.Key("adv.mcpCopyEndpoint"), tr("复制")).
					Label(mcpLocalText("复制 HTTP 地址", "Copy HTTP Endpoint")).Clicked() {
					c.WriteClipboard(endpoint)
					c.Toast(tr("已复制"))
				}
				connectLabel := mcpLocalText("连接 Agent", "Connect Agents")
				btn := ui.ButtonBase(c.Key("adv.mcpConnectAgents")).
					Height(28).Padding(0, 10).Gap(6).Radius(6).
					Background(t.Surface).Border(1, t.Border).
					AlignItems(ui.Center).Cursor(ui.CursorPointer).
					Label(connectLabel)
				if btn.Hovered() {
					btn.Background(t.SurfaceHover)
				}
				if btn.Clicked() {
					a.openMCPConnectModal()
				}
				btn.Children(func() {
					ui.Icon(c, icons.Get("link")).FontSize(13).TextColor(t.TextMuted).Shrink(0)
					ui.Text(c, connectLabel).FontSize(12).TextColor(t.Text).SingleLine()
					if connectedCount > 0 {
						ui.Box(c).Padding(1, 6).Radius(8).Background(margin(t).AccentSoft).Children(func() {
							ui.Text(c, strconv.Itoa(connectedCount)).FontSize(11).FontWeight(600).TextColor(t.Accent).SingleLine()
						})
					}
				})
			},
		)

		// Row 4: stdio command + Copy.
		a.settingsRowSep(c)
		a.settingsMCPEndpointRow(c,
			mcpLocalText("stdio 命令", "stdio Command"),
			stdioCmd,
			mcpLocalText(
				"不开界面也能连，复制给 Agent 即可配置",
				"Works without GUI open and hot-reloads when running; copy to your agent to configure",
			),
			func() {
				if ui.Button(c.Key("adv.mcpCopyStdio"), tr("复制")).
					Label(mcpLocalText("复制 stdio 命令", "Copy stdio Command")).Clicked() {
					c.WriteClipboard(stdioCmd)
					c.Toast(tr("已复制"))
				}
			},
		)
	})

	a.settingsMCPModal(c)
}

func (a *App) settingsMCPEndpointRow(c *ui.Context, label, value, desc string, controls func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Padding(10, 14).MinHeight(44).Children(func() {
		ui.Column(c).Gap(3).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Text(c, label).FontSize(settingsRowLabel).LineHeight(1.25)
			ui.Text(c, value).FontSize(12).Font("monospace").TextColor(margin(t).InkSecondary).SingleLine().Selectable()
			ui.Text(c, desc).FontSize(settingsRowDesc).LineHeight(1.4).TextColor(t.TextMuted)
		})
		if controls != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(controls)
		}
	})
}

func (a *App) settingsMCPModal(c *ui.Context) {
	if !a.set.mcpModalOpen {
		return
	}
	t := c.Theme()
	marginModal(c, &a.set.mcpModalOpen, func() {
		ui.Column(c).Width(476).Gap(12).Children(func() {
			// Header: title + segmented tabs.
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, mcpLocalText("连接 AI 工具", "Connect AI Tools")).FontSize(15).FontWeight(600).Grow(1)
				ui.Segmented(
					c.Key("mcp.modal.tab"),
					&a.set.mcpModalTab,
					mcpLocalText("本机 Agent", "Local Agents"),
					mcpLocalText("其他应用", "Other Apps"),
				).FontSize(12).Background(marginColor(t))
			})

			if a.set.mcpModalTab == 0 {
				a.settingsMCPModalAgentsTab(c)
			} else {
				a.settingsMCPModalOtherTab(c)
			}
		})
	})
}

func (a *App) settingsMCPModalAgentsTab(c *ui.Context) {
	t := c.Theme()
	clients := a.ensureMCPClients(false)

	var connected, available []mcpclients.Client
	for _, cl := range clients {
		if cl.Connected {
			connected = append(connected, cl)
		} else {
			available = append(available, cl)
		}
	}

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, mcpLocalText(
			"开关即写入或移除配置，随时可回来管理。",
			"Toggle to add or remove Gotero from each agent's config anytime.",
		)).FontSize(12).LineHeight(1.4).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0)

		rescan := ui.ButtonBase(c.Key("mcp.modal.rescan")).
			Height(26).Padding(0, 9).Gap(5).Radius(6).
			Background(marginColor(t)).AlignItems(ui.Center).Cursor(ui.CursorPointer).
			Label(mcpLocalText("重新检测", "Rescan"))
		if rescan.Hovered() {
			rescan.Background(t.SurfaceHover)
		}
		if rescan.Clicked() {
			a.ensureMCPClients(true)
			a.set.mcpModalErr = ""
			a.set.mcpModalMsg = mcpLocalText(
				fmt.Sprintf("已重新检测，发现 %d 个 Agent", len(a.set.mcpClients)),
				fmt.Sprintf("Rescanned: found %d agent(s)", len(a.set.mcpClients)),
			)
		}
		rescan.Children(func() {
			ui.Icon(c, icons.Get("refresh-cw")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, mcpLocalText("重新检测", "Rescan")).FontSize(11.5).TextColor(margin(t).InkSecondary).SingleLine()
		})
	})

	if len(clients) == 0 {
		a.settingsCard(c, func() {
			ui.Column(c).FillWidth().Padding(18, 16).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Get("info")).FontSize(18).TextColor(t.TextMuted)
				ui.Text(c, mcpLocalText("未检测到常见本机 Agent", "No supported local agents detected")).FontSize(13).FontWeight(500)
				ui.Text(c, mcpLocalText(
					"可切到「其他应用」复制地址或配置片段。",
					"Switch to Other Apps to copy the endpoint or config snippets.",
				)).FontSize(12).TextColor(t.TextMuted)
				if ui.Button(c.Key("mcp.modal.gotoOther"), mcpLocalText("前往其他应用", "Open Other Apps")).Clicked() {
					a.set.mcpModalTab = 1
				}
			})
		})
	} else {
		ui.Scroll(c.Key("mcp.modal.agentsScroll")).FillWidth().MaxHeight(280).Gap(10).Children(func() {
			if len(connected) > 0 {
				a.settingsMCPAgentGroup(c, mcpLocalText("已连接", "Connected"), connected)
			}
			if len(available) > 0 {
				a.settingsMCPAgentGroup(c, mcpLocalText("未连接", "Not Connected"), available)
			}
		})
	}

	if a.set.mcpModalErr != "" {
		ui.Text(c, a.set.mcpModalErr).FontSize(11.5).TextColor(t.Danger)
	} else if a.set.mcpModalMsg != "" {
		ui.Text(c, a.set.mcpModalMsg).FontSize(11.5).TextColor(t.Success)
	}

	// Footer.
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(4, 0, 0, 0).Children(func() {
		ui.Text(c, mcpLocalText(
			"切换后重启对应 Agent 生效",
			"Restart the agent for changes to take effect",
		)).FontSize(11.5).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0)

		connectable := 0
		for _, cl := range available {
			if cl.ReadErr == "" {
				connectable++
			}
		}
		if connectable > 0 {
			if ui.Button(c.Key("mcp.modal.connectAll"), mcpLocalText("全部连接", "Connect All")).Clicked() {
				names, err := mcpclients.ConnectAll(a.mcpClientEnv())
				a.ensureMCPClients(true)
				if err != nil {
					a.set.mcpModalErr = err.Error()
					a.set.mcpModalMsg = ""
				} else if len(names) > 0 {
					a.set.mcpModalErr = ""
					a.set.mcpModalMsg = mcpLocalText(
						"已连接："+strings.Join(names, "、"),
						"Connected: "+strings.Join(names, ", "),
					)
				}
			}
		}
		if ui.Button(c.Key("mcp.modal.done"), mcpLocalText("完成", "Done")).
			Background(t.Accent).TextColor(t.AccentText).Clicked() {
			a.set.mcpModalOpen = false
		}
	})
}

func (a *App) settingsMCPAgentGroup(c *ui.Context, title string, list []mcpclients.Client) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 2).Children(func() {
			ui.Text(c, title).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, strconv.Itoa(len(list))).FontSize(11.5).TextColor(t.TextMuted)
		})
		a.settingsCard(c, func() {
			for i, cl := range list {
				if i > 0 {
					a.settingsRowSep(c)
				}
				cl := cl
				iconName := "link"
				modeHint := "HTTP"
				if cl.Transport == mcpclients.TransportStdio {
					iconName = "app-window"
					modeHint = "stdio"
				}
				sub := modeHint + " · " + cl.DisplayPath
				if cl.ReadErr != "" {
					sub = cl.ReadErr
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Padding(9, 12).MinHeight(44).Children(func() {
					ui.Box(c).Size(26, 26).Radius(6).Background(marginColor(t)).
						AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
						ui.Icon(c, icons.Get(iconName)).FontSize(14).TextColor(t.TextMuted)
					})
					textCol := ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Tooltip(cl.DisplayPath)
					if cl.ReadErr == "" {
						textCol.Cursor(ui.CursorPointer)
					}
					textCol.Children(func() {
						ui.Text(c, cl.Name).FontSize(13).LineHeight(1.25).SingleLine()
						subColor := t.TextMuted
						if cl.ReadErr != "" {
							subColor = t.Danger
						}
						ui.Text(c, sub).FontSize(11.5).LineHeight(1.35).TextColor(subColor).SingleLine()
					})
					on := cl.Connected
					changed := false
					if cl.ReadErr == "" && textCol.Clicked() {
						on = !on
						changed = true
					}
					if ui.Switch(c.Key("mcp.agent."+cl.ID), &on).
						Label(cl.Name).Disabled(cl.ReadErr != "").Changed() {
						changed = true
					}
					if changed {
						var err error
						if on {
							err = mcpclients.Connect(a.mcpClientEnv(), cl.ID)
						} else {
							err = mcpclients.Disconnect(a.mcpClientEnv(), cl.ID)
						}
						a.ensureMCPClients(true)
						if err != nil {
							a.set.mcpModalErr = cl.Name + "：" + err.Error()
							a.set.mcpModalMsg = ""
						} else {
							a.set.mcpModalErr = ""
							if on {
								a.set.mcpModalMsg = mcpLocalText(
									"已写入 "+cl.Name+" 配置",
									"Connected "+cl.Name,
								)
							} else {
								a.set.mcpModalMsg = mcpLocalText(
									"已从 "+cl.Name+" 移除",
									"Disconnected "+cl.Name,
								)
							}
						}
					}
				})
			}
		})
	})
}

func (a *App) settingsMCPModalOtherTab(c *ui.Context) {
	t := c.Theme()
	endpoint := mcpEndpoint()
	stdioCmd := mcpStdioCommand()
	snippets := mcpclients.Snippets(a.mcpClientEnv())

	ui.Text(c, mcpLocalText(
		"复制地址或命令发给任意 Agent，或按格式复制配置。",
		"Copy the endpoint or command to any agent, or copy a config snippet below.",
	)).FontSize(12).LineHeight(1.4).TextColor(t.TextMuted)

	// Quick copy bars for HTTP & stdio.
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		a.settingsMCPQuickCopyBar(c, "mcp.other.copyHTTP", "HTTP", endpoint)
		a.settingsMCPQuickCopyBar(c, "mcp.other.copyStdio", "stdio", stdioCmd)
	})

	// Format snippets card.
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 2).Children(func() {
			ui.Text(c, mcpLocalText("按格式复制配置", "Copy config by format")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, mcpLocalText("不改本机文件", "Read-only copy")).FontSize(11.5).TextColor(t.TextMuted)
		})
		a.settingsCard(c, func() {
			for i, sn := range snippets {
				if i > 0 {
					a.settingsRowSep(c)
				}
				sn := sn
				name := sn.Name
				hint := sn.Hint
				if i18n.Current() == i18n.EnUS && sn.ID == "json" {
					name = "Generic JSON"
					hint = "Claude Code, Cursor, Cline, etc."
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Padding(8, 12).MinHeight(42).Children(func() {
					ui.Box(c).Size(26, 26).Radius(6).Background(marginColor(t)).
						AlignItems(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
						ui.Icon(c, icons.Get("file-text")).FontSize(14).TextColor(t.TextMuted)
					})
					ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						ui.Text(c, name).FontSize(13).LineHeight(1.25).SingleLine()
						ui.Text(c, hint).FontSize(11.5).LineHeight(1.35).TextColor(t.TextMuted).SingleLine()
					})
					if ui.Button(c.Key("mcp.snip."+sn.ID), mcpLocalText("复制配置", "Copy")).
						Label(mcpLocalText("复制 "+name+" 配置", "Copy "+name+" config")).Clicked() {
						c.WriteClipboard(sn.Content)
						c.Toast(tr("已复制"))
					}
				})
			}
		})
	})

	// Footer.
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(4, 0, 0, 0).Children(func() {
		ui.Text(c, mcpLocalText(
			"读写权限沿用设置页开关",
			"Read/write access follows your settings switches",
		)).FontSize(11.5).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0)
		if ui.Button(c.Key("mcp.modal.doneOther"), mcpLocalText("完成", "Done")).
			Background(t.Accent).TextColor(t.AccentText).Clicked() {
			a.set.mcpModalOpen = false
		}
	})
}

func (a *App) settingsMCPQuickCopyBar(c *ui.Context, key, tag, value string) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(6, 10).
		Radius(8).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Box(c).Padding(2, 6).Radius(4).Background(marginColor(t)).Shrink(0).Children(func() {
			ui.Text(c, tag).FontSize(11).FontWeight(600).TextColor(t.TextMuted).SingleLine()
		})
		ui.Text(c, value).FontSize(12).Font("monospace").TextColor(t.Text).Grow(1).Shrink(1).MinWidth(0).SingleLine().Selectable()
		btn := ui.ButtonBase(c.Key(key)).
			Height(26).Padding(0, 9).Gap(5).Radius(6).
			Background(t.Surface).Border(1, t.Border).
			AlignItems(ui.Center).Cursor(ui.CursorPointer).
			Label(tr("复制") + " " + tag)
		if btn.Hovered() {
			btn.Background(t.SurfaceHover)
		}
		if btn.Clicked() {
			c.WriteClipboard(value)
			c.Toast(tr("已复制"))
		}
		btn.Children(func() {
			ui.Icon(c, icons.Get("copy")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, tr("复制")).FontSize(12).TextColor(t.Text).SingleLine()
		})
	})
}
