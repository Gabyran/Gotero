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

func pluginMetaBadge(c *ui.Context, dotCol ui.Color, text string, textCol ui.Color) {
	t := c.Theme()
	ui.Row(c).Height(22).Padding(0, 8).Gap(5).Radius(999).AlignItems(ui.Center).
		Background(t.Surface).Border(1, t.Border).Shrink(0).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dotCol).Shrink(0)
		ui.Text(c, text).FontSize(11).FontWeight(500).TextColor(textCol).SingleLine()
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
		ui.Column(c).FillWidth().Gap(8).Margin(0, 1, 1, 1).Radius(0, 0, 9, 9).
			Padding(10, 14, 12, 40).Background(marginColor(t)).
			BorderWidth(1, 0, 0, 0).BorderColor(settingsRuleColor(t)).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
				ui.Text(c, tr(p.Replaces)).FontSize(11.5).TextColor(t.TextMuted)
			})
			ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
				for _, row := range p.Hides {
					pluginChip(c, tr(row[0])+" · "+tr(row[1]), false)
				}
			})
			ui.Text(c, tr("关闭只会隐藏界面入口，不会删除你的任何数据，随时可以重新打开。")).
				FontSize(11.5).TextColor(t.TextMuted)
		})
	}
}

func (a *App) xpiPluginCardRow(c *ui.Context, p xpi.PluginInfo) {
	t := c.Theme()
	key := xpiPluginKey(p.ID)
	open := a.plugSel == key
	status, off, danger := xpiPluginStatus(p.State)

	ui.Row(c.Key("xpi-row-"+p.ID)).FillWidth().AlignItems(ui.Center).Gap(10).Padding(9, 14).MinHeight(50).Children(func() {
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
				meta := trf("版本 %s · Zotero 原版插件", p.Version)
				if p.Author != "" {
					meta = trf("版本 %s · %s", p.Version, p.Author)
				}
				if !open && p.Description != "" {
					meta = p.Description
				}
				ui.Text(c, meta).FontSize(settingsRowDesc).TextColor(t.TextMuted).SingleLine()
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
		a.xpiPluginExpanded(c, p)
	}
}

func (a *App) xpiPluginExpanded(c *ui.Context, p xpi.PluginInfo) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(12).Margin(0, 1, 1, 1).Radius(0, 0, 9, 9).
		Padding(12, 16, 14, 16).Background(marginColor(t)).
		BorderWidth(1, 0, 0, 0).BorderColor(settingsRuleColor(t)).Children(func() {
		// 1. Metadata & compatibility summary bar
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
			switch {
			case p.State == xpiStateFailed:
				pluginMetaBadge(c, t.Danger, tr("启动失败"), t.Danger)
			case p.State == xpiStateRunning && len(p.Missing) > 0:
				pluginMetaBadge(c, t.Warning, trf("部分兼容 · 缺 %d 项接口", len(p.Missing)), t.Warning)
			case p.State == xpiStateRunning:
				pluginMetaBadge(c, t.Success, tr("兼容运行中"), t.Success)
			case p.State == xpiStateStarting:
				pluginMetaBadge(c, t.TextMuted, tr("启动中"), t.TextMuted)
			default:
				pluginMetaBadge(c, t.TextMuted, tr("已关闭"), t.TextMuted)
			}

			var metaParts []string
			metaParts = append(metaParts, "v"+p.Version)
			metaParts = append(metaParts, p.ID)
			if p.Author != "" {
				metaParts = append(metaParts, p.Author)
			}
			if sz := formatPluginFileSize(p.FileSize); sz != "" {
				metaParts = append(metaParts, sz)
			}
			ui.Text(c, strings.Join(metaParts, " · ")).
				FontSize(11.5).FontFeatures("tnum").TextColor(t.TextMuted).Selectable()
		})

		if p.Description != "" {
			ui.Text(c, p.Description).FontSize(12.5).LineHeight(1.45).TextColor(t.Text)
		}

		// 2. Error / missing API diagnostics banner
		a.xpiPluginBanner(c, p)

		// 3. Detailed capabilities & interactive controls (list columns toggleable inline!)
		cols := a.xpiPluginColumns(p.ID)
		hasSurface := len(cols) > 0 || p.Reg.Columns > 0 || p.Reg.Menus > 0 ||
			p.Reg.Sections > 0 || p.Reg.PrefPanes > 0 ||
			p.Reg.NotifierObservers > 0 || p.Reg.ReaderListeners > 0

		if hasSurface {
			ui.Column(c).FillWidth().Gap(10).Padding(10, 12).Radius(8).
				Background(t.Surface).Border(1, t.Border).Children(func() {
				// Interactive list columns section
				if len(cols) > 0 || p.Reg.Columns > 0 {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Text(c, tr("列表列")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
							if len(cols) > 0 {
								ui.Text(c, tr("点击可切换是否在条目列表显示")).FontSize(11).TextColor(t.TextMuted)
							}
						})
						ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
							if len(cols) > 0 {
								for _, col := range cols {
									col := col
									colID := xcolsColumnID(col.PluginID, col.DataKey)
									shown := a.columnVisible(colID)
									lbl := strings.TrimSpace(col.Label)
									if lbl == "" {
										lbl = col.DataKey
									}
									btn := ui.ButtonBase(c.Key("xpi-col-toggle-"+p.ID+"-"+col.DataKey)).
										Height(26).Padding(0, 9).Radius(6).Gap(5).AlignItems(ui.Center).
										Cursor(ui.CursorPointer).Label(lbl)
									if shown {
										btn.Background(t.Accent.Alpha(0.10)).Border(1, t.Accent.Alpha(0.32))
									} else {
										btn.Background(marginColor(t)).Border(1, t.Border)
									}
									btn.Children(func() {
										if shown {
											ui.Icon(c, icons.Get("check")).FontSize(12).TextColor(t.Accent).Shrink(0)
											ui.Text(c, lbl).FontSize(12).FontWeight(500).TextColor(t.Accent).SingleLine()
										} else {
											ui.Text(c, lbl).FontSize(12).TextColor(t.TextMuted).SingleLine()
										}
									})
									if btn.Clicked() {
										a.toggleColumn(colID)
									}
								}
							} else if len(p.Reg.ColumnLabels) > 0 {
								for _, lbl := range p.Reg.ColumnLabels {
									pluginChip(c, lbl, false)
								}
							} else {
								pluginChip(c, trf("%d 列", p.Reg.Columns), false)
							}
						})
					})
				}

				// Menu items section
				if p.Reg.Menus > 0 {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, tr("右键与工具菜单")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
							if len(p.Reg.MenuLabels) > 0 {
								for _, lbl := range p.Reg.MenuLabels {
									pluginChip(c, lbl, false)
								}
							} else {
								pluginChip(c, trf("%d 项", p.Reg.Menus), false)
							}
						})
					})
				}

				// Item pane sections / info rows
				if p.Reg.Sections > 0 {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, tr("条目面板")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
							if len(p.Reg.SectionLabels) > 0 {
								for _, lbl := range p.Reg.SectionLabels {
									pluginChip(c, lbl, false)
								}
							} else {
								pluginChip(c, trf("%d 块", p.Reg.Sections), false)
							}
						})
					})
				}

				// Preference panes
				if p.Reg.PrefPanes > 0 {
					canOpen := p.State == xpiStateRunning && len(a.xpiViews.panes[p.ID]) > 0
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, tr("设置页")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
							labels := p.Reg.PrefPaneLabels
							if len(labels) == 0 {
								labels = []string{trf("%d 页", p.Reg.PrefPanes)}
							}
							for i, lbl := range labels {
								if canOpen {
									btn := ui.ButtonBase(c.Key(fmt.Sprintf("xpi-pane-chip-%s-%d", p.ID, i))).
										Height(26).Padding(0, 9).Radius(6).Gap(5).AlignItems(ui.Center).
										Background(t.Accent.Alpha(0.10)).Border(1, t.Accent.Alpha(0.28)).
										Cursor(ui.CursorPointer).Label(lbl)
									btn.Children(func() {
										ui.Icon(c, icons.Get("settings")).FontSize(12).TextColor(t.Accent).Shrink(0)
										ui.Text(c, lbl).FontSize(12).FontWeight(500).TextColor(t.Accent).SingleLine()
									})
									if btn.Clicked() {
										a.openPluginSettings(p)
									}
								} else {
									pluginChip(c, lbl, true)
								}
							}
						})
					})
				}

				// Background hooks (notifiers & reader listeners)
				if p.Reg.NotifierObservers > 0 || p.Reg.ReaderListeners > 0 {
					ui.Column(c).FillWidth().Gap(6).Children(func() {
						ui.Text(c, tr("后台监听")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted)
						ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
							if p.Reg.NotifierObservers > 0 {
								pluginChip(c, trf("文库事件 · %d", p.Reg.NotifierObservers), false)
							}
							if p.Reg.ReaderListeners > 0 {
								pluginChip(c, trf("阅读器事件 · %d", p.Reg.ReaderListeners), false)
							}
						})
					})
				}
			})
		}

		// 4. Action bar: left utilities (reveal file, homepage, copy diagnostics), right primary actions (settings, uninstall)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if p.File != "" {
					if ui.Button(c.Key("xpi-reveal-"+p.ID), revealLabel()).Height(26).FontSize(12).Clicked() {
						a.revealPathInFinder(p.File)
					}
				}
				if p.Homepage != "" {
					if ui.Button(c.Key("xpi-home-"+p.ID), tr("主页")).Height(26).FontSize(12).Clicked() {
						a.openInBrowser(p.Homepage)
					}
				}
				hasBanner := p.State == xpiStateFailed || (p.State == xpiStateRunning && len(p.Missing) > 0)
				if !hasBanner {
					if ui.Button(c.Key("xpi-diag-"+p.ID), tr("复制诊断信息")).Height(26).FontSize(12).Clicked() {
						c.WriteClipboard(xpiPluginDetails(p))
						c.Toast(tr("已复制"))
					}
				}
			})
			ui.Spacer(c)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				a.pluginSettingsButton(c, p)
				if ui.Button(c.Key("xpi-uninstall-"+p.ID), tr("卸载")).Height(26).FontSize(12).TextColor(t.Danger).Clicked() {
					a.plugXPI.ask = true
				}
			})
		})
		if marginAlert(c.Key("xpi-uninstall-dlg-"+p.ID), &a.plugXPI.ask, trf("卸载 %s？", p.Name), tr("插件和它的设置都会删除。"), tr("取消"), tr("卸载")) == 1 {
			a.uninstallXPIPlugin(p.ID)
		}
	})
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
		ui.Column(c).FillWidth().Gap(8).Margin(0, 1, 1, 1).Radius(0, 0, 9, 9).
			Padding(10, 16, 12, 16).Background(marginColor(t)).
			BorderWidth(1, 0, 0, 0).BorderColor(settingsRuleColor(t)).Children(func() {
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
