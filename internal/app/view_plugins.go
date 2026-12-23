package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/plugin"
	"gotero/internal/xpi"
)

func (a *App) openPlugins() {
	a.openSettingsPane(panePlugins)
}

func (a *App) invalidatePluginsUI() {
	a.syncUI(func() {
		sig := a.setSig()
		bumpRev(sig.plugins)
		bumpRev(sig.route)
	})
}

func (a *App) pluginsScope(fn func()) {
	ui.DynamicOn(a.setSig().plugins.Get, func(int) { fn() })
}

func (a *App) pluginsView() {
	a.useTheme()
	a.langScope(func() {
		route := a.setSig().route
		ui.DynamicOn(func() string {
			route.Get()
			return a.set.plug
		}, func(string) {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(spaceSection, spaceSection, spaceSection, spaceSection), s.Gap(spaceGroup),
				s.Background(s.Palette.Background)).Children(func() {
				if a.set.plug == "" {
					a.settingsPlugins()
				} else {
					a.pluginPageView(a.set.plug)
				}
			})
		})
	})
}

func (a *App) settingsPlugins() {
	a.pluginsScope(a.pluginsOverview)
}

func (a *App) pluginsOverview() {
	c := ui.Current()
	ui.Watch(a.setSig().plugins.Get, func(int, int) {
		if msg := a.plugXPI.toast; msg != "" {
			a.plugXPI.toast = ""
			c.Toast(msg)
		}
	})
	xpis := a.xpiPlugins()
	natives := a.nativePlugins()
	builtins := builtinPlugins()

	a.settingsHead(tr("插件"), tr("插件开了就在对应的地方用得上；关掉只是藏起入口，数据都还在。点一行进去设置。"))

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
	count := func(text string) {
		ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))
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
			extra = func() { count(trf("%d / %d 已开启", enabled, len(builtins))) }
		}
		a.settingsCap(g.title, extra)
		a.settingsCard(func() {
			for i, p := range list {
				if i > 0 {
					a.settingsRowSep()
				}
				a.pluginOverviewRow(pluginRow{
					key: builtinPluginKey(p.ID), icon: p.Icon, name: tr(p.Name), desc: tr(p.Summary), on: p.Enabled(a),
					set: func(v bool) { p.Set(a, v) },
				})
			}
		})
	}

	a.settingsCap(tr("从 Zotero 带来的插件"), func() {
		if total := len(xpis) + len(natives); total > 0 {
			count(trf("%d 个", total))
		}
		label := tr("从文件安装…")
		if a.plugXPI.installing {
			label = tr("安装中…")
		}
		ui.Button(label).Disabled(a.plugXPI.installing).OnClick(func() {
			if a.plugXPI.installing {
				return
			}
			a.installXPIPlugin()
			a.invalidatePluginsUI()
		})
	})
	a.settingsCard(func() {
		if len(xpis) == 0 && len(natives) == 0 {
			a.settingsRow(tr("还没有安装第三方插件"), tr("支持导入 Zotero 原版 .xpi 插件，或从 Zotero 迁移时自动接力"), nil)
			return
		}
		i := 0
		for _, p := range xpis {
			if i > 0 {
				a.settingsRowSep()
			}
			i++
			status, off, danger := xpiPluginStatus(p.State)
			desc := p.Description
			if desc == "" {
				desc = trf("Zotero 原版插件 · v%s", p.Version)
			}
			if danger || (p.State == xpiStateRunning && len(p.Missing) > 0) {
				desc = tr("Zotero 原版插件 · 点进去看缺什么、怎么修")
			}
			a.pluginOverviewRow(pluginRow{
				key: xpiPluginKey(p.ID), icon: "puzzle", name: p.Name, desc: desc, on: p.Enabled, plain: true,
				badge: func() {
					if danger || off {
						pluginStatusText(status, off, danger)
					}
				},
				set: func(v bool) { a.setXPIPluginEnabled(p.ID, v) },
			})
		}
		for _, p := range natives {
			if i > 0 {
				a.settingsRowSep()
			}
			i++
			status, off, danger := nativePluginStatus(p)
			desc := p.Description
			if desc == "" {
				desc = tr("独立运行的 Gotero 插件")
			}
			a.pluginOverviewRow(pluginRow{
				key: nativePluginKey(p.Name), icon: "package", name: p.Name, desc: desc, on: p.Enabled, plain: true,
				badge: func() {
					if danger {
						pluginStatusText(status, off, danger)
					}
				},
				set: func(v bool) { a.setNativePluginEnabled(p.Name, v) },
			})
		}
	})
	if a.plugXPI.flash != "" {
		ui.Text(a.plugXPI.flash).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Padding(spaceHair, spaceTight))
	}
	a.pluginFoot(tr("第三方插件能读写你的文库，只装信得过的。"))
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

func (a *App) pluginOverviewRow(r pluginRow) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceGroup), s.Padding(spaceGroup, spaceInset, spaceGroup, spacePair), s.MinHeight(46)).Children(func() {
		info := ui.ButtonBase().Label(r.name).OnClick(func() {
			a.set.pane = panePlugins
			a.set.plug = r.key
			bumpRev(a.setSig().route)
		})
		info.Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spacePair), s.Align(s.Center), s.Radius(6), s.Padding(spaceTight, spaceTight),
			s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover)))
		info.Children(func() {
			pluginTile(r.icon, 30, r.on, r.plain)
			ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					col := s.Palette.Text
					if !r.on {
						col = s.Palette.TextMuted
					}
					ui.Text(r.name).Style(s.FontSize(settingsRowLabel), s.FontWeight(500), s.TextColor(col), s.SingleLine(true), s.Shrink(1))
					if r.badge != nil {
						r.badge()
					}
				})
				if r.desc != "" {
					ui.Text(r.desc).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
		})
		if r.state != "" {
			ui.Text(r.state).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
		if r.set != nil {
			on := ui.NewSignal(r.on)
			ui.Switch(on, "").Label(trf("启用 %s", r.name)).OnChange(func() { r.set(on.Peek()) })
		}
		ui.Icon(icons.Get("chevron-right")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	})
}

func (a *App) settingsPluginLinks(note string, ids ...string) {
	a.settingsCap(tr("相关插件"), nil)
	a.pluginsScope(func() {
		a.settingsCard(func() {
			for i, id := range ids {
				p, ok := findBuiltinPlugin(id)
				if !ok {
					continue
				}
				if i > 0 {
					a.settingsRowSep()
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
				a.pluginOverviewRow(pluginRow{key: builtinPluginKey(p.ID), icon: p.Icon, name: tr(p.Name), desc: desc, on: on, state: state})
			}
		})
	})
}

func pluginChip(text string, accent bool) {
	bg, border, fg := s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border), s.Palette.Text
	if accent {
		bg, border, fg = s.Background(accentTint(0.10)), s.BorderColor(accentTint(0.28)), s.Palette.Accent
	}
	ui.Row().Style(s.Height(24), s.Padding(0, spaceGroup), s.Radius(6), s.Align(s.Center), bg, s.BorderWidth(1), border, s.NoShrink(true)).Children(func() {
		ui.Text(text).Style(s.FontSize(11.5), s.TextColor(fg), s.SingleLine(true))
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

func (a *App) xpiPluginBanner(p xpi.PluginInfo) {
	if p.State != xpiStateFailed && !(p.State == xpiStateRunning && len(p.Missing) > 0) {
		return
	}
	c := ui.Current()
	pick := func() s.Color { return c.Theme().Warning }
	if p.State == xpiStateFailed {
		pick = func() s.Color { return c.Theme().Danger }
	}
	edge := func() s.Color { return c.Theme().Resolve(pick()).Alpha(0.32) }
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(spacePair, spacePair), s.Radius(8), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(edge)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Get("circle-alert")).Style(s.FontSize(14), s.TextColor(pick), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Gap(spaceTight), s.MinWidth(0)).Children(func() {
				if p.State == xpiStateFailed {
					ui.Text(tr("这个插件没能启动")).Style(s.FontSize(12), s.FontWeight(500))
					ui.Text(truncate(p.Err, 200)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				} else {
					ui.Text(trf("已启动，有 %d 项功能 Gotero 还不支持，用到时可能没反应", len(p.Missing))).Style(s.FontSize(12))
				}
			})
			ui.Button(tr("复制详情")).Style(s.Height(24), s.Background(s.Palette.Background)).OnClick(func() {
				c.WriteClipboard(xpiPluginDetails(p))
				c.Toast(tr("已复制"))
			})
		})
		if len(p.Missing) > 0 {
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Wrap(true)).Children(func() {
				limit := min(4, len(p.Missing))
				for i := 0; i < limit; i++ {
					ui.Row().Style(s.Height(22), s.Padding(0, spaceGroup), s.Radius(5), s.Align(s.Center),
						s.Background(marginStyle.Margin), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.NoShrink(true)).Children(func() {
						ui.Text(p.Missing[i]).Style(s.FontSize(11), s.Font("monospace"), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					})
				}
				if len(p.Missing) > limit {
					ui.Text(trf("另有 %d 项…", len(p.Missing)-limit)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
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

func (a *App) setting(p plugin.PluginInfo, opt plugin.Setting) {
	ui.Column().Style(s.Gap(spaceTight)).Children(func() {
		label := opt.Label
		if label == "" {
			label = opt.Key
		}
		ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		switch opt.Type {
		case "bool":
			v, _ := p.Settings[opt.Key].(bool)
			on := ui.NewSignal(v)
			ui.Switch(on, "").Label(label).OnChange(func() { a.saveSetting(p.Name, opt.Key, on.Peek()) })
		case "enum":
			opts := opt.Options
			if len(opts) == 0 {
				ui.Text(fmt.Sprint(p.Settings[opt.Key])).Style(s.FontSize(12))
				return
			}
			cur := 0
			val := fmt.Sprint(p.Settings[opt.Key])
			for i, o := range opts {
				if o == val {
					cur = i
				}
			}
			picked := ui.NewSignal(cur)
			ui.Segmented(picked, opts...).Label(label)
			onPick(picked, func(i int) { a.saveSetting(p.Name, opt.Key, opts[i]) })
		case "number":
			val := ui.NewSignal(fmt.Sprint(p.Settings[opt.Key]))
			ui.TextInput(val).OnSubmit(func() {
				var f float64
				if _, err := fmt.Sscanf(val.Peek(), "%g", &f); err == nil {
					a.saveSetting(p.Name, opt.Key, f)
				}
			}).Label(label).Style(s.Width(120))
		default:
			val := ui.NewSignal(fmt.Sprint(p.Settings[opt.Key]))
			ui.TextInput(val).OnSubmit(func() { a.saveSetting(p.Name, opt.Key, val.Peek()) }).Label(label).Style(s.Width(220))
		}
		if opt.Help != "" {
			ui.Text(opt.Help).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted))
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
