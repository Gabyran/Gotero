//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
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
	ui.Scroll(c.Key("plugins-standalone-scroll:"+a.set.plug)).Fill().Padding(22, 28, 28, 28).Gap(6).Background(th.Background).Children(func() {
		if a.set.plug == "" {
			a.settingsPlugins(c)
		} else {
			a.pluginPageView(c, a.set.plug)
		}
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

	a.settingsHead(c, tr("插件"), tr("插件开了就在对应的地方用得上；关掉只是藏起入口，数据都还在。点一行进去设置。"))

	enabled := 0
	for _, p := range builtins {
		if p.Enabled(a) {
			enabled++
		}
	}
	groups := []struct{ id, title string }{
		{plugGroupRead, tr("读文献时")},
		{plugGroupLib, tr("管文献时")},
		{plugGroupExt, tr("连到别的工具")},
	}
	for gi, g := range groups {
		var list []builtinPlugin
		for _, p := range builtins {
			if p.Group == g.id {
				list = append(list, p)
			}
		}
		if len(list) == 0 {
			continue
		}
		var extra func()
		if gi == 0 {
			extra = func() {
				ui.Text(c, trf("%d / %d 已开启", enabled, len(builtins))).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum")
			}
		}
		a.settingsCap(c, g.title, extra)
		a.settingsCard(c, func() {
			for i, p := range list {
				if i > 0 {
					a.settingsRowSep(c)
				}
				p := p
				a.pluginOverviewRow(c, pluginRow{
					key: builtinPluginKey(p.ID), icon: p.Icon, name: tr(p.Name), desc: tr(p.Summary), on: p.Enabled(a),
					set: func(v bool) { p.Set(a, v) },
				})
			}
		})
	}

	a.settingsCap(c, tr("从 Zotero 带来的插件"), func() {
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
		i := 0
		for _, p := range xpis {
			if i > 0 {
				a.settingsRowSep(c)
			}
			i++
			p := p
			status, off, danger := xpiPluginStatus(p.State)
			desc := p.Description
			if desc == "" {
				desc = trf("Zotero 原版插件 · v%s", p.Version)
			}
			if danger || (p.State == xpiStateRunning && len(p.Missing) > 0) {
				desc = tr("Zotero 原版插件 · 点进去看缺什么、怎么修")
			}
			a.pluginOverviewRow(c, pluginRow{
				key: xpiPluginKey(p.ID), icon: "puzzle", name: p.Name, desc: desc, on: p.Enabled, plain: true,
				badge: func() {
					if danger || off {
						pluginStatusText(c, status, off, danger)
					}
				},
				set: func(v bool) { a.setXPIPluginEnabled(p.ID, v) },
			})
		}
		for _, p := range natives {
			if i > 0 {
				a.settingsRowSep(c)
			}
			i++
			p := p
			status, off, danger := nativePluginStatus(p)
			desc := p.Description
			if desc == "" {
				desc = tr("独立运行的 Gotero 插件")
			}
			a.pluginOverviewRow(c, pluginRow{
				key: nativePluginKey(p.Name), icon: "package", name: p.Name, desc: desc, on: p.Enabled, plain: true,
				badge: func() {
					if danger {
						pluginStatusText(c, status, off, danger)
					}
				},
				set: func(v bool) { a.setNativePluginEnabled(p.Name, v) },
			})
		}
	})
	if a.plugXPI.flash != "" {
		ui.Text(c, a.plugXPI.flash).FontSize(12).TextColor(t.Danger).Padding(2, 2)
	}
	a.pluginFoot(c, tr("第三方插件能读写你的文库，只装信得过的。"))
}

type pluginRow struct {
	key   string
	icon  string
	name  string
	desc  string
	on    bool
	plain bool
	badge func()
	set   func(bool)
	state string
}

func (a *App) pluginOverviewRow(c *ui.Context, r pluginRow) {
	t := c.Theme()
	ui.Row(c.Key("plugrow:"+r.key)).FillWidth().AlignItems(ui.Center).Gap(10).Padding(7, 14, 7, 10).MinHeight(46).Children(func() {
		info := ui.ButtonBase(c.Key("plugrow-open:"+r.key)).Grow(1).Shrink(1).MinWidth(0).
			Gap(12).AlignItems(ui.Center).Radius(6).Padding(3, 4).Cursor(ui.CursorPointer).Label(r.name)
		if info.Hovered() {
			info.Background(t.SurfaceHover)
		}
		info.Children(func() {
			pluginTile(c, r.icon, 30, r.on, r.plain)
			ui.Column(c).Gap(2).Grow(1).Shrink(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					col := t.Text
					if !r.on {
						col = t.TextMuted
					}
					ui.Text(c, r.name).FontSize(settingsRowLabel).FontWeight(500).TextColor(col).SingleLine().Shrink(1)
					if r.badge != nil {
						r.badge()
					}
				})
				if r.desc != "" {
					ui.Text(c, r.desc).FontSize(settingsRowDesc).TextColor(t.TextMuted).SingleLine()
				}
			})
		})
		if info.Clicked() {
			a.set.pane = panePlugins
			a.set.plug = r.key
		}
		if r.state != "" {
			ui.Text(c, r.state).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		}
		if r.set != nil {
			on := r.on
			if ui.Switch(c.Key("plugrow-on:"+r.key), &on).Label(trf("启用 %s", r.name)).Changed() {
				r.set(on)
			}
		}
		ui.Icon(c, icons.Get("chevron-right")).FontSize(14).TextColor(t.TextMuted).Shrink(0)
	})
}

func (a *App) settingsPluginLinks(c *ui.Context, note string, ids ...string) {
	a.settingsCap(c, tr("相关插件"), nil)
	a.settingsCard(c, func() {
		for i, id := range ids {
			p, ok := findBuiltinPlugin(id)
			if !ok {
				continue
			}
			if i > 0 {
				a.settingsRowSep(c)
			}
			state := tr("已关闭")
			on := p.Enabled(a)
			if on {
				state = tr("已开启")
			}
			desc := tr(p.Summary)
			if i == 0 && note != "" {
				desc = note
			}
			a.pluginOverviewRow(c, pluginRow{key: builtinPluginKey(p.ID), icon: p.Icon, name: tr(p.Name), desc: desc, on: on, state: state})
		}
	})
}

func pluginChip(c *ui.Context, text string, accent bool) {
	t := c.Theme()
	bg := t.Surface
	border := t.Border
	fg := t.Text
	if accent {
		bg = t.Accent.Alpha(0.10)
		border = t.Accent.Alpha(0.28)
		fg = t.Accent
	}
	ui.Row(c).Height(24).Padding(0, 9).Radius(6).AlignItems(ui.Center).
		Background(bg).Border(1, border).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(11.5).TextColor(fg).SingleLine()
	})
}

func formatPluginFileSize(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func (a *App) xpiPluginColumns(pluginID string) []xpi.ColumnInfo {
	var out []xpi.ColumnInfo
	for _, d := range a.xpiCols.defs {
		if d.PluginID == pluginID && d.DataKey != "" {
			out = append(out, d)
		}
	}
	if len(out) == 0 && a.xpi != nil {
		for _, d := range a.xpi.Columns() {
			if d.PluginID == pluginID && d.DataKey != "" {
				out = append(out, d)
			}
		}
	}
	return out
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
	ui.Column(c).FillWidth().Gap(8).Padding(10, 12).Radius(8).Background(t.Surface).Border(1, color.Alpha(0.32)).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("circle-alert")).FontSize(14).TextColor(color).Shrink(0)
			ui.Column(c).Grow(1).Gap(2).MinWidth(0).Children(func() {
				if p.State == xpiStateFailed {
					ui.Text(c, tr("这个插件没能启动")).FontSize(12).FontWeight(500)
					ui.Text(c, truncate(p.Err, 200)).FontSize(11.5).TextColor(t.TextMuted)
				} else {
					ui.Text(c, trf("已启动，有 %d 项功能 Gotero 还不支持，用到时可能没反应", len(p.Missing))).FontSize(12)
				}
			})
			if ui.Button(c.Key("xpi-copy-details-"+p.ID), tr("复制详情")).Height(24).Background(t.Background).Clicked() {
				c.WriteClipboard(xpiPluginDetails(p))
				c.Toast(tr("已复制"))
			}
		})
		if len(p.Missing) > 0 {
			ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
				limit := min(4, len(p.Missing))
				for i := 0; i < limit; i++ {
					ui.Row(c).Height(22).Padding(0, 7).Radius(5).AlignItems(ui.Center).
						Background(marginColor(t)).Border(1, t.Border).Shrink(0).Children(func() {
						ui.Text(c, p.Missing[i]).FontSize(11).Font("monospace").TextColor(t.TextMuted).SingleLine()
					})
				}
				if len(p.Missing) > limit {
					ui.Text(c, trf("另有 %d 项…", len(p.Missing)-limit)).FontSize(11).TextColor(t.TextMuted)
				}
			})
		}
	})
}

func xpiPluginDetails(p xpi.PluginInfo) string {
	lines := []string{"ID: " + p.ID, tr("版本: ") + p.Version, tr("状态: ") + p.State}
	if p.Author != "" {
		lines = append(lines, tr("作者: ")+p.Author)
	}
	if p.Err != "" {
		lines = append(lines, tr("错误: ")+p.Err)
	}
	lines = append(lines, p.Missing...)
	return strings.Join(lines, "\n")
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
