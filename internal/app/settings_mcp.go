package app

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/mcpclients"
)

const (
	prefMCPEnabled      = "mcp.enabled"
	prefMCPWriteEnabled = "mcp.writeEnabled"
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
	sg := a.setSig()
	sg.mcpModalErr.Set("")
	sg.mcpModalMsg.Set("")
	if len(a.set.mcpClients) == 0 {
		sg.mcpModalTab.Set(1)
	} else {
		sg.mcpModalTab.Set(0)
	}
	bumpRev(sg.mcp)
	sg.mcpModalOpen.Set(true)
}

func mcpCopy(c *ui.Context, text string) {
	c.WriteClipboard(text)
	c.Toast(tr("已复制"))
}

func mcpSmallButton(label, icon, text string, height, font float32, bg, ink s.Color, bordered bool, onClick func()) {
	b := ui.ButtonBase().Label(label).OnClick(onClick)
	b.Style(s.Height(height), s.Padding(0, spaceGroup), s.Gap(spaceTight), s.Radius(6), s.Background(bg), s.Align(s.Center), s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover)))
	if bordered {
		b.Style(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	}
	b.Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(text).Style(s.FontSize(font), s.TextColor(ink), s.SingleLine(true))
	})
}

func (a *App) settingsMCP() {
	if a.st == nil || !a.st.PrefBool(prefMCPEnabled, false) {
		return
	}
	c := ui.Current()
	sg := a.setSig()
	a.settingsCap(tr("权限"), nil)
	a.settingsCard(func() {
		write := ui.NewSignal(a.st.PrefBool(prefMCPWriteEnabled, false))
		a.settingsSwitchRow(
			mcpLocalText(mcpWriteSwitchText, "Allow AI tools to modify library"),
			mcpLocalText(
				"可编辑条目、笔记与批注，删除仍需显式确认",
				"Create/edit items, notes, and annotations; destructive deletes still require confirmation",
			), write, func(on bool) { a.setBoolPref(prefMCPWriteEnabled, on) })
	})

	a.ensureMCPClients(false)
	endpoint := mcpEndpoint()
	stdioCmd := mcpStdioCommand()
	a.settingsCap(tr("怎么连"), nil)
	a.settingsCard(func() {
		a.settingsMCPEndpointRow(
			mcpLocalText("HTTP 地址", "HTTP Endpoint"),
			endpoint,
			mcpLocalText(
				"Gotero 运行时可用，复制发给 Agent 即可配置",
				"Available while Gotero is running; copy to any MCP agent to configure",
			),
			func() {
				ui.Button(tr("复制")).Label(mcpLocalText("复制 HTTP 地址", "Copy HTTP Endpoint")).
					OnClick(func() { mcpCopy(c, endpoint) })
				connectLabel := mcpLocalText("连接 Agent", "Connect Agents")
				btn := ui.ButtonBase().Label(connectLabel).OnClick(a.openMCPConnectModal)
				btn.Style(s.Height(28), s.Padding(0, spaceGroup), s.Gap(spaceGroup), s.Radius(6),
					s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
					s.Align(s.Center), s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover)))
				btn.Children(func() {
					ui.Icon(icons.Get("link")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
					ui.Text(connectLabel).Style(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true))
					ui.DynamicOn(func() int { sg.mcp.Get(); return mcpConnectedCount(a.set.mcpClients) }, func(n int) {
						if n > 0 {
							ui.Box().Style(s.Padding(spaceHair, spaceGroup), s.Radius(8), s.Background(marginStyle.AccentSoft)).Children(func() {
								ui.Text(strconv.Itoa(n)).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.SingleLine(true))
							})
						}
					})
				})
			},
		)

		a.settingsRowSep()
		a.settingsMCPEndpointRow(
			mcpLocalText("stdio 命令", "stdio Command"),
			stdioCmd,
			mcpLocalText(
				"不开界面也能连，复制给 Agent 即可配置",
				"Works without GUI open and hot-reloads when running; copy to your agent to configure",
			),
			func() {
				ui.Button(tr("复制")).Label(mcpLocalText("复制 stdio 命令", "Copy stdio Command")).
					OnClick(func() { mcpCopy(c, stdioCmd) })
			},
		)
	})

	a.settingsMCPModal()
}

func (a *App) settingsMCPEndpointRow(label, value, desc string, controls func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair), s.Padding(spacePair, spaceInset), s.MinHeight(44)).Children(func() {
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(label).Style(s.FontSize(settingsRowLabel), s.LineHeight(1.25))
			ui.Text(value).Selectable().Style(s.FontSize(12), s.Font("monospace"), s.TextColor(marginStyle.InkSecondary), s.SingleLine(true))
			ui.Text(desc).Style(s.FontSize(settingsRowDesc), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))
		})
		if controls != nil {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true)).Children(controls)
		}
	})
}

type mcpModalKey struct {
	tab, rev int
}

func (a *App) settingsMCPModal() {
	sg := a.setSig()
	marginModal(sg.mcpModalOpen, func() {
		ui.Column().Style(s.Width(476), s.Gap(spacePair)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
				ui.Text(mcpLocalText("连接 AI 工具", "Connect AI Tools")).Style(s.FontSize(15), s.FontWeight(600), s.Grow(1))
				ui.Segmented(sg.mcpModalTab,
					mcpLocalText("本机 Agent", "Local Agents"),
					mcpLocalText("其他应用", "Other Apps"),
				).Style(s.FontSize(12), s.Background(marginStyle.Margin))
			})
			ui.DynamicOn(func() mcpModalKey { return mcpModalKey{sg.mcpModalTab.Get(), sg.mcp.Get()} }, func(k mcpModalKey) {
				if k.tab == 0 {
					a.settingsMCPModalAgentsTab()
				} else {
					a.settingsMCPModalOtherTab()
				}
			})
		})
	})
}

func (a *App) mcpModalResult(errText, msg string) {
	sg := a.setSig()
	sg.mcpModalErr.Set(errText)
	sg.mcpModalMsg.Set(msg)
	bumpRev(sg.mcp)
}

func (a *App) settingsMCPModalAgentsTab() {
	sg := a.setSig()
	clients := a.ensureMCPClients(false)

	var connected, available []mcpclients.Client
	for _, cl := range clients {
		if cl.Connected {
			connected = append(connected, cl)
		} else {
			available = append(available, cl)
		}
	}

	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup)).Children(func() {
		ui.Text(mcpLocalText(
			"开关即写入或移除配置，随时可回来管理。",
			"Toggle to add or remove Gotero from each agent's config anytime.",
		)).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.MinWidth(0))

		rescan := mcpLocalText("重新检测", "Rescan")
		mcpSmallButton(rescan, "refresh-cw", rescan, 26, 11.5, marginStyle.Margin, marginStyle.InkSecondary, false, func() {
			found := len(a.ensureMCPClients(true))
			a.mcpModalResult("", mcpLocalText(
				fmt.Sprintf("已重新检测，发现 %d 个 Agent", found),
				fmt.Sprintf("Rescanned: found %d agent(s)", found),
			))
		})
	})

	if len(clients) == 0 {
		a.settingsCard(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Icon(icons.Get("info")).Style(s.FontSize(18), s.TextColor(s.Palette.TextMuted))
				ui.Text(mcpLocalText("未检测到常见本机 Agent", "No supported local agents detected")).Style(s.FontSize(13), s.FontWeight(500))
				ui.Text(mcpLocalText(
					"可切到「其他应用」复制地址或配置片段。",
					"Switch to Other Apps to copy the endpoint or config snippets.",
				)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Button(mcpLocalText("前往其他应用", "Open Other Apps")).OnClick(func() { sg.mcpModalTab.Set(1) })
			})
		})
	} else {
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(280), s.Gap(spacePair)).Children(func() {
			if len(connected) > 0 {
				a.settingsMCPAgentGroup(mcpLocalText("已连接", "Connected"), connected)
			}
			if len(available) > 0 {
				a.settingsMCPAgentGroup(mcpLocalText("未连接", "Not Connected"), available)
			}
		})
	}

	if msg := sg.mcpModalErr.Peek(); msg != "" {
		ui.Text(msg).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
	} else if msg := sg.mcpModalMsg.Peek(); msg != "" {
		ui.Text(msg).Style(s.FontSize(11.5), s.TextColor(s.Palette.Success))
	}

	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceTight, 0, 0, 0)).Children(func() {
		ui.Text(mcpLocalText(
			"切换后重启对应 Agent 生效",
			"Restart the agent for changes to take effect",
		)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.MinWidth(0))

		connectable := 0
		for _, cl := range available {
			if cl.ReadErr == "" {
				connectable++
			}
		}
		if connectable > 0 {
			ui.Button(mcpLocalText("全部连接", "Connect All")).OnClick(func() {
				names, err := mcpclients.ConnectAll(a.mcpClientEnv())
				a.ensureMCPClients(true)
				switch {
				case err != nil:
					a.mcpModalResult(err.Error(), "")
				case len(names) > 0:
					a.mcpModalResult("", mcpLocalText(
						"已连接："+strings.Join(names, "、"),
						"Connected: "+strings.Join(names, ", "),
					))
				default:
					bumpRev(sg.mcp)
				}
			})
		}
		ui.PrimaryButton(mcpLocalText("完成", "Done")).OnClick(func() { sg.mcpModalOpen.Set(false) })
	})
}

func (a *App) settingsMCPAgentGroup(title string, list []mcpclients.Client) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, spaceTight)).Children(func() {
			ui.Text(title).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Text(strconv.Itoa(len(list))).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		})
		a.settingsCard(func() {
			for i, cl := range list {
				if i > 0 {
					a.settingsRowSep()
				}
				a.settingsMCPAgentRow(cl)
			}
		})
	})
}

func (a *App) settingsMCPAgentRow(cl mcpclients.Client) {
	iconName := "link"
	modeHint := "HTTP"
	if cl.Transport == mcpclients.TransportStdio {
		iconName = "app-window"
		modeHint = "stdio"
	}
	sub := modeHint + " · " + cl.DisplayPath
	subColor := s.Palette.TextMuted
	if cl.ReadErr != "" {
		sub = cl.ReadErr
		subColor = s.Palette.Danger
	}
	toggle := func(on bool) {
		var err error
		if on {
			err = mcpclients.Connect(a.mcpClientEnv(), cl.ID)
		} else {
			err = mcpclients.Disconnect(a.mcpClientEnv(), cl.ID)
		}
		a.ensureMCPClients(true)
		switch {
		case err != nil:
			a.mcpModalResult(cl.Name+"："+err.Error(), "")
		case on:
			a.mcpModalResult("", mcpLocalText("已写入 "+cl.Name+" 配置", "Connected "+cl.Name))
		default:
			a.mcpModalResult("", mcpLocalText("已从 "+cl.Name+" 移除", "Disconnected "+cl.Name))
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spacePair), s.MinHeight(44)).Children(func() {
		ui.Box().Style(s.Width(26), s.Height(26), s.Radius(6), s.Background(marginStyle.Margin), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			ui.Icon(icons.Get(iconName)).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		})
		textCol := ui.Column().Tooltip(cl.DisplayPath)
		textCol.Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if cl.ReadErr == "" {
			textCol.OnClick(func() { toggle(!cl.Connected) }).Style(s.Cursor(s.CursorPointer))
		}
		textCol.Children(func() {
			ui.Text(cl.Name).Style(s.FontSize(13), s.LineHeight(1.25), s.SingleLine(true))
			ui.Text(sub).Style(s.FontSize(11.5), s.LineHeight(1.35), s.TextColor(subColor), s.SingleLine(true))
		})
		on := ui.NewSignal(cl.Connected)
		ui.Switch(on, "").Label(cl.Name).Disabled(cl.ReadErr != "").OnChange(func() { toggle(on.Peek()) })
	})
}

func (a *App) settingsMCPModalOtherTab() {
	c := ui.Current()
	sg := a.setSig()
	endpoint := mcpEndpoint()
	stdioCmd := mcpStdioCommand()
	snippets := mcpclients.Snippets(a.mcpClientEnv())

	ui.Text(mcpLocalText(
		"复制地址或命令发给任意 Agent，或按格式复制配置。",
		"Copy the endpoint or command to any agent, or copy a config snippet below.",
	)).Style(s.FontSize(12), s.LineHeight(1.4), s.TextColor(s.Palette.TextMuted))

	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
		a.settingsMCPQuickCopyBar("HTTP", endpoint)
		a.settingsMCPQuickCopyBar("stdio", stdioCmd)
	})

	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceTight)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, spaceTight)).Children(func() {
			ui.Text(mcpLocalText("按格式复制配置", "Copy config by format")).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Text(mcpLocalText("不改本机文件", "Read-only copy")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		})
		a.settingsCard(func() {
			for i, sn := range snippets {
				if i > 0 {
					a.settingsRowSep()
				}
				name := sn.Name
				hint := sn.Hint
				if i18n.Current() == i18n.EnUS && sn.ID == "json" {
					name = "Generic JSON"
					hint = "Claude Code, Cursor, Cline, etc."
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spacePair), s.MinHeight(42)).Children(func() {
					ui.Box().Style(s.Width(26), s.Height(26), s.Radius(6), s.Background(marginStyle.Margin), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
						ui.Icon(icons.Get("file-text")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
					})
					ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						ui.Text(name).Style(s.FontSize(13), s.LineHeight(1.25), s.SingleLine(true))
						ui.Text(hint).Style(s.FontSize(11.5), s.LineHeight(1.35), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
					ui.Button(mcpLocalText("复制配置", "Copy")).
						Label(mcpLocalText("复制 "+name+" 配置", "Copy "+name+" config")).
						OnClick(func() { mcpCopy(c, sn.Content) })
				})
			}
		})
	})

	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceTight, 0, 0, 0)).Children(func() {
		ui.Text(mcpLocalText(
			"读写权限沿用设置页开关",
			"Read/write access follows your settings switches",
		)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		ui.PrimaryButton(mcpLocalText("完成", "Done")).OnClick(func() { sg.mcpModalOpen.Set(false) })
	})
}

func (a *App) settingsMCPQuickCopyBar(tag, value string) {
	c := ui.Current()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceGroup), s.Radius(8),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Box().Style(s.Padding(spaceHair, spaceGroup), s.Radius(4), s.Background(marginStyle.Margin), s.NoShrink(true)).Children(func() {
			ui.Text(tag).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Text(value).Selectable().Style(s.FontSize(12), s.Font("monospace"), s.TextColor(s.Palette.Text), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
		mcpSmallButton(tr("复制")+" "+tag, "copy", tr("复制"), 26, 12, s.Palette.Surface, s.Palette.Text, true, func() { mcpCopy(c, value) })
	})
}
