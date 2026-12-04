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
	mcpSwitchText       = "允许本机的 AI 工具读取文库"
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
	a.settingsSection(c, tr("AI 工具连接（MCP）"))
	enabled := a.st.PrefBool(prefMCPEnabled, false)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Switch(c.Key("mcp.enabled"), &enabled).Label(tr(mcpSwitchText)).Changed() {
			v := "false"
			if enabled {
				v = "true"
			}
			if err := a.st.SetPref(prefMCPEnabled, v); err != nil {
				a.setStatus(err.Error())
			}
		}
		a.settingsLabel(c, tr(mcpSwitchText))
	})
	a.settingsHint(c, tr("打开后，Claude Code、Cursor 这类 AI 工具能搜索条目、读全文和批注。只能读，改不了文库，只有这台电脑上的程序能连。Gotero 开着时才能用。"))
	if !enabled {
		return
	}

	writeEnabled := a.st.PrefBool(prefMCPWriteEnabled, false)
	writeLabel := mcpLocalText(mcpWriteSwitchText, "Allow AI tools to modify library")
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Switch(c.Key("mcp.writeEnabled"), &writeEnabled).Label(writeLabel).Changed() {
			v := "false"
			if writeEnabled {
				v = "true"
			}
			if err := a.st.SetPref(prefMCPWriteEnabled, v); err != nil {
				a.setStatus(err.Error())
			}
		}
		a.settingsLabel(c, writeLabel)
	})
	a.settingsHint(c, mcpLocalText(
		"创建/编辑条目、分类、标签、笔记、批注、导出与 PDF 处理，破坏性删除仍需显式确认。",
		"Create/edit items, collections, tags, notes, annotations, exports, and PDF processing; destructive deletes still require explicit confirmation.",
	))

	endpoint := mcpEndpoint()
	command := mcpCommand(endpoint)
	config := mcpCursorConfig(endpoint)
	stdioCmd := mcpStdioCommand()

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("地址："))
		ui.Text(c, endpoint).FontSize(settingsTextSize).Font("monospace").Grow(1).SingleLine().Selectable()
		if ui.Button(c.Key("mcp.copyEndpoint"), tr("复制")).Clicked() {
			c.WriteClipboard(endpoint)
			c.Toast(tr("已复制"))
		}
	})

	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsLabel(c, "Claude Code").Grow(1)
			if ui.Button(c.Key("mcp.copyCommand"), tr("复制命令")).Clicked() {
				c.WriteClipboard(command)
				c.Toast(tr("已复制"))
			}
		})
		ui.Box(c).Padding(8, 10).Radius(6).Background(t.Surface).Children(func() {
			ui.Text(c, command).FontSize(11).Font("monospace").Selectable()
		})
	})

	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsLabel(c, tr("Cursor（放进 mcp.json）")).Grow(1)
			if ui.Button(c.Key("mcp.copyConfig"), tr("复制配置")).Clicked() {
				c.WriteClipboard(config)
				c.Toast(tr("已复制"))
			}
		})
		ui.Box(c).Padding(8, 10).Radius(6).Background(t.Surface).Children(func() {
			ui.Text(c, config).FontSize(11).Font("monospace").Selectable()
		})
	})

	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsLabel(c, mcpLocalText(
				"stdio 模式（无需打开界面也可连接，开着界面时自动热重载）",
				"stdio Mode (connects without GUI open; hot-reloads automatically when GUI is running)",
			)).Grow(1)
			if ui.Button(c.Key("mcp.copyStdio"), mcpLocalText("复制 stdio", "Copy stdio")).Clicked() {
				c.WriteClipboard(stdioCmd)
				c.Toast(tr("已复制"))
			}
		})
		ui.Box(c).Padding(8, 10).Radius(6).Background(t.Surface).Children(func() {
			ui.Text(c, stdioCmd).FontSize(11).Font("monospace").Selectable()
		})
	})
}
