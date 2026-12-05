package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/plugin"
	"gotero/internal/xpi"
)

func (a *App) openPlugins() {
	a.openSettingsPane(panePlugins)
}

func (a *App) invalidatePluginsUI() {
	if a.settingsWin != nil {
		a.settingsWin.Update(func() {})
	}
	if a.plugWin != nil {
		a.plugWin.Update(func() {})
	}
}

func (a *App) pluginsView(c *ui.Context) {
	th := a.styledTheme(c.Theme())
	c.SetTheme(th)
	ui.Scroll(c.Key("plugins-standalone-scroll")).Fill().Padding(22, 28, 28, 28).Gap(6).Background(th.Background).Children(func() {
		a.settingsPlugins(c)
	})
}

func (a *App) settingsPlugins(c *ui.Context) {
	t := c.Theme()
	if msg := a.plugXPI.toast; msg != "" {
		a.plugXPI.toast = ""
		c.Toast(msg)
	}
	xpis := a.xpiPlugins()
	natives := a.nativePlugins()
	builtins := builtinPlugins()
	if len(xpis) > 0 || len(natives) > 0 {
		a.pickPlugin(xpis, natives)
	}

	a.settingsHead(c, tr("插件"), tr("开关内置功能，或安装管理 Zotero 原版插件。关闭只会隐藏界面入口，不会删除数据。"))

	// Section 1: Installed external plugins (XPI + native process plugins).
	a.settingsCap(c, tr("已安装插件"), func() {
		if total := len(xpis) + len(natives); total > 0 {
			ui.Text(c, trf("%d 个", total)).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
		}
		label := tr("从文件安装…")
		if a.plugXPI.installing {
			label = tr("安装中…")
		}
		b := ui.Button(c.Key("plugins-install-xpi"), label)
		if a.plugXPI.installing {
			b = b.Disabled(true)
		}
		if b.Clicked() && !a.plugXPI.installing {
			a.installXPIPlugin()
		}
	})
	a.settingsCard(c, func() {
		if len(xpis) == 0 && len(natives) == 0 {
			a.settingsRow(c, tr("还没有安装第三方插件"), tr("支持导入 Zotero 原版 .xpi 插件，或从 Zotero 迁移时自动接力"), nil)
			return
		}
		rowIdx := 0
		for _, p := range xpis {
			if rowIdx > 0 {
				a.settingsRowSep(c)
			}
			rowIdx++
			a.xpiPluginCardRow(c, p)
		}
		for _, p := range natives {
			if rowIdx > 0 {
				a.settingsRowSep(c)
			}
			rowIdx++
			a.nativePluginCardRow(c, p)
		}
	})
	if a.plugXPI.flash != "" {
		ui.Text(c, a.plugXPI.flash).FontSize(12).TextColor(t.Danger).Padding(2, 2)
	}
	if a.plugFlash != "" {
		ui.Text(c, a.plugFlash).FontSize(12).TextColor(t.TextMuted).Padding(2, 2)
	}
	if len(xpis) > 0 || len(natives) > 0 {
		ui.Text(c, tr("第三方插件能读写你的文库，只装信得过的")).FontSize(12).TextColor(t.TextMuted).Padding(2, 2)
	}

	// Section 2: Built-in features (toggleable, with one-click settings jump).
	enabledCount := 0
	for _, p := range builtins {
		if p.Enabled(a) {
			enabledCount++
		}
	}
	a.settingsCap(c, tr("内置功能"), func() {
		ui.Text(c, fmt.Sprintf("%d / %d", enabledCount, len(builtins))).
			FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
	})
	a.settingsCard(c, func() {
		for i, p := range builtins {
			if i > 0 {
				a.settingsRowSep(c)
			}
			a.builtinPluginCardRow(c, p)
		}
	})
}

func (a *App) builtinPluginCardRow(c *ui.Context, p builtinPlugin) {
	t := c.Theme()
	key := builtinPluginKey(p.ID)
	open := a.plugSel == key
	on := p.Enabled(a)

	ui.Row(c.Key("builtin-row-"+p.ID)).FillWidth().AlignItems(ui.Center).Gap(10).Padding(9, 14).MinHeight(46).Children(func() {
		info := ui.ButtonBase(c.Key("builtin-expand-"+p.ID)).Grow(1).Shrink(1).MinWidth(0).
			Gap(10).AlignItems(ui.Center).Radius(6).Padding(2, 4).Label(tr(p.Name))
		if info.Hovered() {
			info.Background(t.SurfaceHover)
		}
		info.Children(func() {
			iconColor := t.TextMuted
			if on {
				iconColor = t.Accent
			}
			if ic := icons.Get(p.Icon); ic != nil {
				ui.Icon(c, ic).FontSize(16).TextColor(iconColor).Shrink(0)
			}
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				titleColor := t.Text
				if !on {
					titleColor = t.TextMuted
				}
				ui.Text(c, tr(p.Name)).FontSize(settingsRowLabel).FontWeight(500).TextColor(titleColor).SingleLine()
				ui.Text(c, tr(p.Summary)).FontSize(settingsRowDesc).TextColor(t.TextMuted).SingleLine()
			})
		})
		if info.Clicked() {
			if open {
				a.plugSel = ""
			} else {
				a.plugSel = key
			}
		}

		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			if p.Pane >= 0 {
				if ui.Button(c.Key("builtin-settings-"+p.ID), tr("设置")).
					Height(26).FontSize(12).Label(trf("设置 %s", tr(p.Name))).Clicked() {
					a.set.pane = p.Pane
				}
			}
			if ui.Switch(c.Key("builtin-enabled-"+p.ID), &on).Label(trf("启用 %s", tr(p.Name))).Changed() {
				p.Set(a, on)
			}
		})
	})

	if open && len(p.Hides) > 0 {
		ui.Column(c).FillWidth().Gap(4).Margin(0, 1, 1, 1).Radius(0, 0, 9, 9).Padding(8, 13, 10, 41).Background(marginColor(t)).Children(func() {
			ui.Text(c, tr(p.Replaces)).FontSize(11.5).TextColor(t.TextMuted)
			for _, row := range p.Hides {
				ui.Text(c, tr(row[0])+" · "+tr(row[1])).FontSize(12).TextColor(t.TextMuted).LineHeight(1.4)
			}
		})
	}
}

func (a *App) xpiPluginCardRow(c *ui.Context, p xpi.PluginInfo) {
	t := c.Theme()
	key := xpiPluginKey(p.ID)
	open := a.plugSel == key
	status, off, danger := xpiPluginStatus(p.State)

	ui.Row(c.Key("xpi-row-"+p.ID)).FillWidth().AlignItems(ui.Center).Gap(10).Padding(9, 14).MinHeight(48).Children(func() {
		info := ui.ButtonBase(c.Key("plugin-"+key)).Grow(1).Shrink(1).MinWidth(0).
			Gap(10).AlignItems(ui.Center).Radius(6).Padding(2, 4).Label(p.Name)
		if info.Hovered() {
			info.Background(t.SurfaceHover)
		}
		info.Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					nameCol := t.Text
					if off {
						nameCol = t.TextMuted
					}
					ui.Text(c, p.Name).FontSize(settingsRowLabel).FontWeight(500).TextColor(nameCol).SingleLine().Shrink(1)
					stCol := t.TextMuted
					if danger {
						stCol = t.Danger
					} else if !off {
						stCol = t.Success
					}
					ui.Text(c, status).FontSize(11).TextColor(stCol).Shrink(0)
				})
				ui.Text(c, trf("版本 %s · Zotero 原版插件", p.Version)).FontSize(settingsRowDesc).TextColor(t.TextMuted).SingleLine()
			})
			chev := "chevron-right"
			if open {
				chev = "chevron-down"
			}
			ui.Icon(c, icons.Get(chev)).FontSize(15).TextColor(t.TextMuted).Shrink(0)
		})
		if info.Clicked() {
			if open {
				a.plugSel = ""
			} else {
				a.plugSel = key
			}
		}

		on := p.Enabled
		if ui.Switch(c.Key("xpi-enabled-"+p.ID), &on).Label(tr("启用")).Changed() {
			a.setXPIPluginEnabled(p.ID, on)
		}
	})

	if open {
		ui.Column(c).FillWidth().Gap(10).Margin(0, 1, 1, 1).Radius(0, 0, 9, 9).Padding(10, 13, 12, 17).Background(marginColor(t)).Children(func() {
			a.xpiPluginBanner(c, p)
			if rows := xpiPluginAdds(p.Reg); len(rows) > 0 {
				ui.Text(c, tr("这个插件加了什么")).FontSize(12).Bold()
				colW := float32(76)
				if i18n.Current() == i18n.EnUS {
					colW = 104
				}
				ui.Column(c).Gap(4).Children(func() {
					for _, row := range rows {
						ui.Row(c).Gap(8).Children(func() {
							ui.Text(c, row[0]).FontSize(12).TextColor(t.TextMuted).Width(colW).SingleLine()
							ui.Text(c, row[1]).FontSize(12).Grow(1).SingleLine()
						})
					}
				})
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
				a.pluginSettingsButton(c, p)
				if ui.Button(c.Key("xpi-uninstall-"+p.ID), tr("卸载")).TextColor(t.Danger).Clicked() {
					a.plugXPI.ask = true
				}
			})
			if marginAlert(c.Key("xpi-uninstall-dlg-"+p.ID), &a.plugXPI.ask, trf("卸载 %s？", p.Name), tr("插件和它的设置都会删除。"), tr("取消"), tr("卸载")) == 1 {
				a.uninstallXPIPlugin(p.ID)
			}
		})
	}
}

func (a *App) nativePluginCardRow(c *ui.Context, p plugin.PluginInfo) {
	t := c.Theme()
	key := nativePluginKey(p.Name)
	open := a.plugSel == key
	status, off, danger := nativePluginStatus(p)

	ui.Row(c.Key("native-row-"+p.Name)).FillWidth().AlignItems(ui.Center).Gap(10).Padding(9, 14).MinHeight(48).Children(func() {
		info := ui.ButtonBase(c.Key("plugin-"+key)).Grow(1).Shrink(1).MinWidth(0).
			Gap(10).AlignItems(ui.Center).Radius(6).Padding(2, 4).Label(p.Name)
		if info.Hovered() {
			info.Background(t.SurfaceHover)
		}
		info.Children(func() {
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					nameCol := t.Text
					if off {
						nameCol = t.TextMuted
					}
					ui.Text(c, p.Name).FontSize(settingsRowLabel).FontWeight(500).TextColor(nameCol).SingleLine().Shrink(1)
					stCol := t.TextMuted
					if danger {
						stCol = t.Danger
					} else if !off {
						stCol = t.Success
					}
					ui.Text(c, status).FontSize(11).TextColor(stCol).Shrink(0)
				})
				desc := p.Version
				if p.Description != "" {
					if desc != "" {
						desc += " · "
					}
					desc += p.Description
				}
				if desc != "" {
					ui.Text(c, desc).FontSize(settingsRowDesc).TextColor(t.TextMuted).SingleLine()
				}
			})
			chev := "chevron-right"
			if open {
				chev = "chevron-down"
			}
			ui.Icon(c, icons.Get(chev)).FontSize(15).TextColor(t.TextMuted).Shrink(0)
		})
		if info.Clicked() {
			if open {
				a.plugSel = ""
			} else {
				a.plugSel = key
			}
		}

		on := p.Enabled
		if ui.Switch(c.Key("enable-"+p.Name), &on).Label(tr("启用")).Changed() {
			if err := a.plugins.SetEnabled(p.Name, on); err != nil {
				a.plugFlash = err.Error()
			} else if on {
				a.plugFlash = trf("%s 已启用", p.Name)
			} else {
				a.plugFlash = trf("%s 已关闭", p.Name)
			}
		}
	})

	if open {
		ui.Column(c).FillWidth().Gap(8).Margin(0, 1, 1, 1).Radius(0, 0, 9, 9).Padding(10, 13, 12, 17).Background(marginColor(t)).Children(func() {
			switch {
			case p.Missing:
				ui.Text(c, tr("插件目录里没有 manifest.json")).FontSize(12).TextColor(t.Danger)
			case p.Error != "":
				ui.Text(c, tr("错误：")+p.Error).FontSize(12).TextColor(t.Danger)
			case p.Running:
				ui.Text(c, tr("作为独立进程运行")).FontSize(12).TextColor(t.TextMuted)
			case p.Enabled:
				ui.Text(c, tr("已启用但没有运行")).FontSize(12).TextColor(t.Danger)
			default:
				ui.Text(c, tr("已关闭")).FontSize(12).TextColor(t.TextMuted)
			}
			if len(p.Manifest.Commands) > 0 {
				ui.Text(c, tr("命令")).FontSize(11).Bold()
				for _, cmd := range p.Manifest.Commands {
					ui.Text(c, cmd.ID+"  ·  "+cmd.Title).FontSize(12)
				}
			}
			if len(p.Manifest.Events) > 0 {
				ui.Text(c, tr("事件 · ")+join(p.Manifest.Events)).FontSize(11).TextColor(t.TextMuted)
			}
			if len(p.Manifest.Settings) > 0 {
				ui.Divider(c)
				ui.Text(c, tr("设置")).FontSize(11).Bold()
				for _, s := range p.Manifest.Settings {
					a.setting(c, p, s)
				}
			}
		})
	}
}

func xpiPluginStatus(state string) (status string, off, danger bool) {
	switch state {
	case xpiStateRunning:
		return tr("运行中"), false, false
	case xpiStateStarting:
		return tr("启动中"), false, false
	case xpiStateFailed:
		return tr("启动失败"), false, true
	default:
		return tr("已关闭"), true, false
	}
}

func nativePluginStatus(p plugin.PluginInfo) (status string, off, danger bool) {
	switch {
	case p.Missing:
		return tr("文件缺失"), false, true
	case p.Running:
		return tr("运行中"), false, false
	case p.Enabled:
		return tr("启动失败"), false, true
	default:
		return tr("已关闭"), true, false
	}
}

func (a *App) xpiPluginBanner(c *ui.Context, p xpi.PluginInfo) {
	t := c.Theme()
	if p.State != xpiStateFailed && !(p.State == xpiStateRunning && len(p.Missing) > 0) {
		return
	}
	color := t.Warning
	if p.State == xpiStateFailed {
		color = t.Danger
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 10).Radius(6).Background(t.Surface).Border(1, t.Border).Children(func() {
		ui.Icon(c, icons.Get("circle-alert")).FontSize(14).TextColor(color)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			if p.State == xpiStateFailed {
				ui.Text(c, tr("这个插件没能启动")).FontSize(12)
				ui.Text(c, truncate(p.Err, 200)).FontSize(11).TextColor(t.TextMuted)
			} else {
				ui.Text(c, trf("已启动，有 %d 项功能 Gotero 还不支持，用到时可能没反应", len(p.Missing))).FontSize(12)
			}
		})
		if ui.Button(c.Key("xpi-copy-details-"+p.ID), tr("复制详情")).Height(24).Background(t.Background).Clicked() {
			c.WriteClipboard(xpiPluginDetails(p))
			c.Toast(tr("已复制"))
		}
	})
}

func xpiPluginDetails(p xpi.PluginInfo) string {
	lines := []string{"ID: " + p.ID, tr("版本: ") + p.Version, tr("错误: ") + p.Err}
	lines = append(lines, p.Missing...)
	return strings.Join(lines, "\n")
}

func xpiPluginAdds(reg xpi.Registrations) [][2]string {
	out := [][2]string{}
	if reg.Menus > 0 {
		out = append(out, [2]string{tr("菜单"), trf("%d 项", reg.Menus)})
	}
	if reg.Columns > 0 {
		out = append(out, [2]string{tr("列表列"), trf("%d 列", reg.Columns)})
	}
	if reg.Sections > 0 {
		out = append(out, [2]string{tr("条目面板"), trf("%d 块", reg.Sections)})
	}
	if reg.PrefPanes > 0 {
		out = append(out, [2]string{tr("设置页"), trf("%d 页", reg.PrefPanes)})
	}
	return out
}

func join(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

func (a *App) setting(c *ui.Context, p plugin.PluginInfo, s plugin.Setting) {
	t := c.Theme()
	ui.Column(c).Gap(4).Children(func() {
		label := s.Label
		if label == "" {
			label = s.Key
		}
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted)
		switch s.Type {
		case "bool":
			on := false
			if v, ok := p.Settings[s.Key].(bool); ok {
				on = v
			}
			if ui.Switch(c.Key("set-"+p.Name+"-"+s.Key), &on).Label(label).Changed() {
				a.saveSetting(p.Name, s.Key, on)
			}
		case "enum":
			opts := s.Options
			if len(opts) == 0 {
				ui.Text(c, fmt.Sprint(p.Settings[s.Key])).FontSize(12)
				return
			}
			cur := 0
			val := fmt.Sprint(p.Settings[s.Key])
			for i, o := range opts {
				if o == val {
					cur = i
				}
			}
			if ui.Segmented(c.Key("set-"+p.Name+"-"+s.Key), &cur, opts...).Changed() {
				a.saveSetting(p.Name, s.Key, opts[cur])
			}
		case "number":
			val := fmt.Sprint(p.Settings[s.Key])
			if ui.TextInputBase(c.Key("set-"+p.Name+"-"+s.Key), &val).Width(120).Label(label).Submitted() {
				var f float64
				if _, err := fmt.Sscanf(val, "%g", &f); err == nil {
					a.saveSetting(p.Name, s.Key, f)
				}
			}
		default:
			val := fmt.Sprint(p.Settings[s.Key])
			if ui.TextInputBase(c.Key("set-"+p.Name+"-"+s.Key), &val).Width(220).Label(label).Submitted() {
				a.saveSetting(p.Name, s.Key, val)
			}
		}
		if s.Help != "" {
			ui.Text(c, s.Help).FontSize(10.5).TextColor(t.TextMuted)
		}
	})
}

func (a *App) saveSetting(name, key string, value any) {
	if err := a.plugins.SetSetting(name, key, value); err != nil {
		a.plugFlash = err.Error()
		return
	}
	a.plugFlash = trf("已保存 %s.%s = %v", name, key, value)
}
