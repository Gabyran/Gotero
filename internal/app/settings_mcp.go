package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/i18n"
)

const (
	prefMCPEnabled      = "mcp.enabled"
	prefMCPWriteEnabled = "mcp.writeEnabled"
	mcpWriteSwitchText  = "允许 AI 工具修改文库"
)

func mcpEndpoint() string {
	return "http://127.0.0.1:" + strconv.Itoa(connector.DefaultPort) + "/mcp"
}

func mcpCommand(endpoint string) string {
	return "claude mcp add --transport http gotero " + endpoint
}

func mcpCursorConfig(endpoint string) string {
	return "{\n  \"mcpServers\": {\n    \"gotero\": { \"url\": \"" + endpoint + "\" }\n  }\n}"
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

func (a *App) settingsMCP(c *ui.Context) {
	t := c.Theme()
	if a.st == nil || !a.st.PrefBool(prefMCPEnabled, false) {
		return
	}
	a.settingsCap(c, tr("权限"), nil)
	a.settingsCard(c, func() {
		writeEnabled := a.st.PrefBool(prefMCPWriteEnabled, false)
		if a.settingsSwitchRow(c, "mcp.writeEnabled",
			mcpLocalText(mcpWriteSwitchText, "Allow AI tools to modify library"),
			mcpLocalText(
				"创建/编辑条目、分类、标签、笔记、批注、导出与 PDF 处理，破坏性删除仍需显式确认",
				"Create/edit items, collections, tags, notes, annotations, exports, and PDF processing; destructive deletes still require explicit confirmation",
			), &writeEnabled) {
			a.setBoolPref(prefMCPWriteEnabled, writeEnabled)
		}
	})

	endpoint := mcpEndpoint()
	command := mcpCommand(endpoint)
	config := mcpCursorConfig(endpoint)
	stdioCmd := mcpStdioCommand()
	a.settingsCap(c, tr("怎么连"), nil)
	a.settingsCard(c, func() {
		a.settingsRow(c, tr("地址"), endpoint, func() {
			if ui.Button(c.Key("mcp.copyEndpoint"), tr("复制")).Clicked() {
				c.WriteClipboard(endpoint)
				c.Toast(tr("已复制"))
			}
		})

		a.settingsRowSep(c)
		a.settingsStackRow(c, "Claude Code", "", func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Padding(6, 10).Radius(6).Background(marginColor(t)).Children(func() {
					ui.Text(c, command).FontSize(11).Font("monospace").Selectable()
				})
				if ui.Button(c.Key("mcp.copyCommand"), tr("复制命令")).Clicked() {
					c.WriteClipboard(command)
					c.Toast(tr("已复制"))
				}
			})
		})

		a.settingsRowSep(c)
		a.settingsStackRow(c, tr("Cursor（放进 mcp.json）"), "", func() {
			ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(8).Children(func() {
				ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Padding(6, 10).Radius(6).Background(marginColor(t)).Children(func() {
					ui.Text(c, config).FontSize(11).Font("monospace").Selectable()
				})
				if ui.Button(c.Key("mcp.copyConfig"), tr("复制配置")).Clicked() {
					c.WriteClipboard(config)
					c.Toast(tr("已复制"))
				}
			})
		})

		a.settingsRowSep(c)
		a.settingsStackRow(c, mcpLocalText(
			"stdio 模式（无需打开界面也可连接，开着界面时自动热重载）",
			"stdio Mode (connects without GUI open; hot-reloads automatically when GUI is running)",
		), "", func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Padding(6, 10).Radius(6).Background(marginColor(t)).Children(func() {
					ui.Text(c, stdioCmd).FontSize(11).Font("monospace").Selectable()
				})
				if ui.Button(c.Key("mcp.copyStdio"), mcpLocalText("复制 stdio", "Copy stdio")).Clicked() {
					c.WriteClipboard(stdioCmd)
					c.Toast(tr("已复制"))
				}
			})
		})
	})
}
