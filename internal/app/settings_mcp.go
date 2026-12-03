package app

import (
	"strconv"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
)

const (
	prefMCPEnabled = "mcp.enabled"
	mcpSwitchText  = "允许本机的 AI 工具读取文库"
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

func (a *App) settingsMCP(c *ui.Context) {
	t := c.Theme()
	a.settingsSection(c, tr("AI 工具连接（MCP）"))
	enabled := a.st.PrefBool(prefMCPEnabled, false)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.Switch(c, &enabled).Label(tr(mcpSwitchText)).Changed() {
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

	endpoint := mcpEndpoint()
	command := mcpCommand(endpoint)
	config := mcpCursorConfig(endpoint)

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		a.settingsLabel(c, tr("地址："))
		ui.Text(c, endpoint).FontSize(settingsTextSize).Font("monospace").Grow(1).SingleLine().Selectable()
		if ui.Button(c, tr("复制")).Clicked() {
			c.WriteClipboard(endpoint)
			c.Toast(tr("已复制"))
		}
	})

	ui.Column(c).Gap(6).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			a.settingsLabel(c, "Claude Code").Grow(1)
			if ui.Button(c, tr("复制命令")).Clicked() {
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
			if ui.Button(c, tr("复制配置")).Clicked() {
				c.WriteClipboard(config)
				c.Toast(tr("已复制"))
			}
		})
		ui.Box(c).Padding(8, 10).Radius(6).Background(t.Surface).Children(func() {
			ui.Text(c, config).FontSize(11).Font("monospace").Selectable()
		})
	})
}
