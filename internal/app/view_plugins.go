package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/i18n"
	"gotero/internal/icons"
	"gotero/internal/plugin"
	"gotero/internal/xpi"
)

func (a *App) openPlugins() {
	if a.plugWin != nil {
		a.plugWin.Show()
		a.plugWin.Focus()
		a.plugWin.Update(func() {})
		return
	}
	a.plugWin = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("插件"),
		Width:     760,
		Height:    540,
		MinWidth:  620,
		MinHeight: 420,
		StateKey:  "plugins",
		Content:   ui.View(a.pluginsView),
	})
	a.plugWin.OnClosed(func() { a.plugWin = nil })
	a.plugWin.Show()
	a.plugWin.Focus()
}

func (a *App) pluginsView(c *ui.Context) {
	th := a.styledTheme(c.Theme())
	c.SetTheme(th)
	t := th
	if msg := a.plugXPI.toast; msg != "" {
		a.plugXPI.toast = ""
		c.Toast(msg)
	}
	xpis := a.xpiPlugins()
	natives := a.nativePlugins()
	builtins := builtinPlugins()
	a.pickPlugin(xpis, natives)
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(t.Background).Children(func() {
		a.pluginsSidebar(c, xpis, natives, builtins)
		ui.Box(c).Width(1).Background(t.Border)
		a.pluginsDetail(c, xpis, natives)
	})
}

func (a *App) pluginsSidebar(c *ui.Context, xpis []xpi.PluginInfo, natives []plugin.PluginInfo, builtins []builtinPlugin) {
	t := c.Theme()
	ui.Column(c).Width(240).Gap(1).Background(marginColor(t)).Children(func() {
		ui.Scroll(c.Key("plugins-sidebar-scroll")).Grow(1).Gap(2).Padding(8, 8).Children(func() {
			if len(xpis) > 0 || len(natives) > 0 {
				ui.Text(c, tr("已安装插件")).
					Margin(2, 0, 2, 0).Padding(2, 8).
					FontSize(12).FontWeight(600).LineHeight(1.33).
					TextColor(t.TextMuted).Shrink(0)
				for _, p := range xpis {
					status, off, danger := xpiPluginStatus(p.State)
					a.pluginRow(c, xpiPluginKey(p.ID), p.Name, status, off, danger)
				}
				for _, p := range natives {
					status, off, danger := nativePluginStatus(p)
					a.pluginRow(c, nativePluginKey(p.Name), p.Name, status, off, danger)
				}
			}
			ui.Text(c, tr("内置功能")).
				Margin(8, 0, 2, 0).Padding(2, 8).
				FontSize(12).FontWeight(600).LineHeight(1.33).
				TextColor(t.TextMuted).Shrink(0)
			for _, p := range builtins {
				on := p.Enabled(a)
				status := tr("运行中")
				if !on {
					status = tr("已关闭")
				}
				a.pluginRow(c, builtinPluginKey(p.ID), tr(p.Name), status, !on, false)
			}
		})
		ui.Column(c).Padding(8).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
			label := tr("从文件安装…")
			if a.plugXPI.installing {
				label = tr("安装中…")
			}
			b := ui.Button(c.Key("plugins-install-xpi"), label).Height(28).FillWidth().Background(t.Surface)
			if a.plugXPI.installing {
				b = b.Disabled(true)
			}
			if b.Clicked() && !a.plugXPI.installing {
				a.installXPIPlugin()
			}
		})
	})
}

func (a *App) pluginRow(c *ui.Context, key, name, status string, off, danger bool) {
	t := c.Theme()
	sel := key == a.plugSel
	b := ui.ButtonBase(c.Key("plugin-"+key)).Height(32).Padding(0, 8).Radius(8).Gap(6).AlignItems(ui.Center).Label(name)
	if sel {
		b.Background(t.Surface).Border(1, t.Text.Alpha(0.09)).Shadow(0, 1, 2, 0, t.Text.Alpha(0.06))
	} else {
		b.Border(1, ui.Transparent)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.04))
		}
	}
	b.Children(func() {
		color := t.Text
		if off {
			color = t.TextMuted
		}
		weight := 400
		if sel {
			weight = 500
		}
		ui.Text(c, name).FontSize(12.5).FontWeight(weight).Grow(1).SingleLine().TextColor(color)
		statusColor := t.TextMuted
		if danger {
			statusColor = t.Danger
		}
		ui.Text(c, status).FontSize(11).TextColor(statusColor).Shrink(0)
	})
	if b.Clicked() {
		a.plugSel = key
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

func (a *App) pluginsDetail(c *ui.Context, xpis []xpi.PluginInfo, natives []plugin.PluginInfo) {
	t := c.Theme()
	ui.Column(c).Grow(1).Padding(20, 24).Gap(10).Children(func() {
		switch {
		case strings.HasPrefix(a.plugSel, "xpi:"):
			if p, ok := findXPIPlugin(xpis, strings.TrimPrefix(a.plugSel, "xpi:")); ok {
				a.xpiPluginDetail(c, p)
			}
		case strings.HasPrefix(a.plugSel, "native:"):
			if p, ok := findNativePlugin(natives, strings.TrimPrefix(a.plugSel, "native:")); ok {
				a.nativePluginDetail(c, p)
			}
		case isBuiltinSel(a.plugSel):
			if p, ok := findBuiltinPlugin(strings.TrimPrefix(a.plugSel, "builtin:")); ok {
				a.builtinPluginDetail(c, p)
			}
		default:
			ui.Box(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, tr("还没有插件，点左下角安装")).FontSize(12).TextColor(t.TextMuted)
			})
		}
		if a.plugXPI.flash != "" {
			ui.Text(c, a.plugXPI.flash).FontSize(11).TextColor(t.Danger)
		}
	})
}

func (a *App) xpiPluginDetail(c *ui.Context, p xpi.PluginInfo) {
	t := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, p.Name).FontSize(17).Bold().Grow(1).SingleLine()
		label := ui.ButtonBase(c.Key("xpi-enabled-label-" + p.ID)).Padding(0).Radius(0).Children(func() {
			ui.Text(c, tr("启用")).FontSize(12).TextColor(t.TextMuted)
		})
		if label.Clicked() {
			a.setXPIPluginEnabled(p.ID, !p.Enabled)
		}
		on := p.Enabled
		if ui.Switch(c.Key("xpi-enabled-"+p.ID), &on).Label(tr("启用")).Changed() {
			a.setXPIPluginEnabled(p.ID, on)
		}
	})
	ui.Text(c, trf("版本 %s · Zotero 原版插件", p.Version)).FontSize(11).TextColor(t.TextMuted)
	a.xpiPluginBanner(c, p)
	if rows := xpiPluginAdds(p.Reg); len(rows) > 0 {
		ui.Divider(c)
		ui.Text(c, tr("这个插件加了什么")).FontSize(12).Bold()
		colW := float32(76)
		if i18n.Current() == i18n.EnUS {
			colW = 104
		}
		ui.Column(c).Gap(6).Children(func() {
			for _, row := range rows {
				ui.Row(c).Gap(8).Children(func() {
					ui.Text(c, row[0]).FontSize(12).TextColor(t.TextMuted).Width(colW).SingleLine()
					ui.Text(c, row[1]).FontSize(12).Grow(1).SingleLine()
				})
			}
		})
	}
	ui.Spacer(c)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tr("第三方插件能读写你的文库，只装信得过的")).FontSize(11).TextColor(t.TextMuted).Grow(1).SingleLine()
		a.pluginSettingsButton(c, p)
		if ui.Button(c, tr("卸载")).TextColor(t.Danger).Clicked() {
			a.plugXPI.ask = true
		}
	})
	if marginAlert(c, &a.plugXPI.ask, trf("卸载 %s？", p.Name), tr("插件和它的设置都会删除。"), tr("取消"), tr("卸载")) == 1 {
		a.uninstallXPIPlugin(p.ID)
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
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 10).Radius(6).Background(t.Surface).Children(func() {
		ui.Icon(c, icons.Get("circle-alert")).FontSize(14).TextColor(color)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			if p.State == xpiStateFailed {
				ui.Text(c, tr("这个插件没能启动")).FontSize(12)
				ui.Text(c, truncate(p.Err, 200)).FontSize(11).TextColor(t.TextMuted)
			} else {
				ui.Text(c, trf("已启动，有 %d 项功能 Gotero 还不支持，用到时可能没反应", len(p.Missing))).FontSize(12)
			}
		})
		if ui.Button(c, tr("复制详情")).Height(24).Background(t.Background).Clicked() {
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

func (a *App) nativePluginDetail(c *ui.Context, p plugin.PluginInfo) {
	t := c.Theme()
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, p.Name).FontSize(17).Bold().Grow(1).SingleLine()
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
	ui.Text(c, p.Version+"  ·  "+p.Description).FontSize(11).TextColor(t.TextMuted)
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
	if a.plugFlash != "" {
		ui.Text(c, a.plugFlash).FontSize(11).TextColor(t.TextMuted)
	}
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
