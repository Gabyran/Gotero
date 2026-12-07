//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/plugin"
	"gotero/internal/store"
	"gotero/internal/xpi"
)

const (
	plugTrySample    = "The dominant sequence transduction models are based on complex recurrent or convolutional neural networks that include an encoder and a decoder."
	plugTryTimeout   = 20 * time.Second
	plugTrySampleMax = 3
)

type plugTryState struct {
	trText  string
	trOut   trResult
	trErr   string
	trBusy  bool
	trSeq   int
	termTxt string
}

type pluginPage struct {
	key   string
	name  string
	icon  string
	on    bool
	group string
}

func (a *App) pluginPages() []pluginPage {
	var out []pluginPage
	for _, p := range builtinPlugins() {
		out = append(out, pluginPage{key: builtinPluginKey(p.ID), name: tr(p.Name), icon: p.Icon, on: p.Enabled(a), group: p.Group})
	}
	for _, p := range a.xpiPlugins() {
		out = append(out, pluginPage{key: xpiPluginKey(p.ID), name: p.Name, icon: "puzzle", on: p.Enabled, group: "xpi"})
	}
	for _, p := range a.nativePlugins() {
		out = append(out, pluginPage{key: nativePluginKey(p.Name), name: p.Name, icon: "package", on: p.Enabled, group: "native"})
	}
	return out
}

func (a *App) pluginPageView(c *ui.Context, key string) {
	switch {
	case isBuiltinSel(key):
		if p, ok := findBuiltinPlugin(strings.TrimPrefix(key, "builtin:")); ok {
			a.builtinPluginPage(c, p)
			return
		}
	case strings.HasPrefix(key, "xpi:"):
		if p, ok := findXPIPlugin(a.xpiPlugins(), strings.TrimPrefix(key, "xpi:")); ok {
			a.xpiPluginPage(c, p)
			return
		}
	case strings.HasPrefix(key, "native:"):
		if p, ok := findNativePlugin(a.nativePlugins(), strings.TrimPrefix(key, "native:")); ok {
			a.nativePluginPage(c, p)
			return
		}
	}
	a.set.plug = ""
	a.settingsPlugins(c)
}

func pluginTile(c *ui.Context, icon string, size float32, on, plain bool) {
	t := c.Theme()
	m := margin(t)
	bg, fg := t.Accent.Alpha(0.10), t.Accent
	switch {
	case !on:
		bg, fg = m.Margin, t.TextMuted
	case plain:
		bg, fg = m.Margin, t.Text.Alpha(0.72)
	}
	radius := float32(9)
	iconSize := float32(20)
	if size < 34 {
		radius, iconSize = 7, 15
	}
	ui.Row(c).Size(size, size).Radius(radius).Background(bg).Shrink(0).
		AlignItems(ui.Center).Justify(ui.Center).Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(iconSize).TextColor(fg)
	})
}

func (a *App) pluginBackLink(c *ui.Context) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("plugpage-back")).Gap(2).AlignItems(ui.Center).Radius(5).
		Padding(2, 6, 2, 2).Margin(-8, 0, 2, -2).AlignSelf(ui.Start).Cursor(ui.CursorPointer).Label(tr("全部插件"))
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, icons.Get("chevron-left")).FontSize(13).TextColor(t.TextMuted)
		ui.Text(c, tr("全部插件")).FontSize(12).TextColor(t.TextMuted)
	})
	if b.Clicked() {
		a.set.plug = ""
	}
}

type pluginHead struct {
	key     string
	icon    string
	name    string
	summary string
	where   string
	plain   bool
	on      bool
	badge   func()
	set     func(bool)
}

func (a *App) pluginPageHead(c *ui.Context, h pluginHead) {
	t := c.Theme()
	a.pluginBackLink(c)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
		pluginTile(c, h.icon, 38, h.on, h.plain)
		ui.Column(c).Gap(4).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, h.name).Font(settingsTitleFont).FontSize(20).FontWeight(600).LineHeight(1.3).Shrink(1)
				if h.badge != nil {
					h.badge()
				}
			})
			if h.summary != "" {
				ui.Text(c, h.summary).FontSize(settingsRowDesc).LineHeight(1.42).TextColor(t.TextMuted)
			}
		})
		if h.set != nil {
			on := h.on
			if ui.Switch(c.Key("plugpage-on:"+h.key), &on).Label(trf("启用 %s", h.name)).Changed() {
				h.set(on)
			}
		}
	})
	if h.where != "" {
		ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Padding(6, 2, 0, 2).Children(func() {
			ui.Icon(c, icons.Get("map-pin")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
			ui.Text(c, trf("出现在：%s", h.where)).FontSize(12).TextColor(t.TextMuted)
		})
	}
}

func (a *App) pluginOffCard(c *ui.Context, key, note string, enable func()) {
	t := c.Theme()
	ui.Box(c).Height(8)
	a.settingsCard(c, func() {
		ui.Column(c).FillWidth().Gap(10).Padding(14).AlignItems(ui.Start).Children(func() {
			ui.Text(c, note).FontSize(12.5).LineHeight(1.55).TextColor(t.Text.Alpha(0.78))
			if ui.PrimaryButton(c.Key("plugpage-enable:"+key), tr("开启")).Clicked() {
				enable()
			}
		})
	})
}

func (a *App) pluginFoot(c *ui.Context, text string) {
	ui.Text(c, text).FontSize(12).TextColor(c.Theme().TextMuted).Padding(8, 2, 0, 2)
}

func (a *App) builtinPluginPage(c *ui.Context, p builtinPlugin) {
	key := builtinPluginKey(p.ID)
	on := p.Enabled(a)
	a.pluginPageHead(c, pluginHead{
		key: key, icon: p.Icon, name: tr(p.Name), summary: tr(p.Summary), where: tr(p.Where), on: on,
		set: func(v bool) { p.Set(a, v) },
	})
	if !on {
		note := tr(p.OffNote)
		if p.OffFn != nil {
			note = p.OffFn(a)
		}
		a.pluginOffCard(c, key, note, func() { p.Set(a, true) })
		return
	}
	if p.Try != nil {
		p.Try(a, c)
	}
	if p.Body != nil {
		p.Body(a, c)
		return
	}
	a.pluginFoot(c, tr("这个插件没有要设置的东西，开着就能用。"))
}

func (a *App) pluginTryCard(c *ui.Context, body func(), hint string, action func()) {
	t := c.Theme()
	a.settingsCard(c, func() {
		ui.Column(c).FillWidth().Gap(8).Padding(10, 0, 0, 0).Children(body)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(8, 14, 10, 14).Children(func() {
			if hint != "" {
				ui.Text(c, hint).FontSize(11.5).TextColor(t.TextMuted).Grow(1).Shrink(1).MinWidth(0)
			} else {
				ui.Spacer(c)
			}
			if action != nil {
				action()
			}
		})
	})
}

func (a *App) tryTranslate(c *ui.Context) {
	t := c.Theme()
	s := &a.plugTry
	if s.trText == "" && s.trSeq == 0 {
		s.trText = plugTrySample
	}
	a.settingsCap(c, tr("试一试"), func() {
		ui.Text(c, tr("用的是下面选的服务")).FontSize(12).TextColor(t.TextMuted)
	})
	a.pluginTryCard(c, func() {
		ui.Column(c).FillWidth().Padding(0, 14).Children(func() {
			ui.TextArea(c.Key("plugtry-tr-input"), &s.trText).Lines(2, 5).FontSize(13).FillWidth().Label(tr("要翻译的文字"))
		})
		if s.trOut.Text != "" || s.trErr != "" {
			ui.Column(c).Margin(0, 14).Padding(8, 10).Radius(7).Gap(2).Background(marginColor(t)).Children(func() {
				if s.trErr != "" {
					ui.Text(c, s.trErr).FontSize(12).TextColor(t.Danger)
					return
				}
				if s.trOut.Service != "" {
					ui.Text(c, s.trOut.Service).FontSize(11).TextColor(t.TextMuted)
				}
				ui.Text(c, s.trOut.Text).FontSize(13).LineHeight(1.55).Selectable()
			})
		}
	}, tr("换一段你自己的文字也行"), func() {
		label := tr("翻译")
		if s.trBusy {
			label = tr("翻译中…")
		}
		b := ui.PrimaryButton(c.Key("plugtry-tr-go"), label)
		if s.trBusy || strings.TrimSpace(s.trText) == "" {
			b.Disabled(true)
		}
		if b.Clicked() && !s.trBusy {
			a.plugTryTranslate()
		}
	})
}

func (a *App) plugTryTranslate() {
	s := &a.plugTry
	text := strings.TrimSpace(s.trText)
	if text == "" {
		return
	}
	s.trSeq++
	seq := s.trSeq
	s.trBusy, s.trErr = true, ""
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), plugTryTimeout)
		res, err := a.trTranslate(ctx, text, false)
		cancel()
		a.onUI(func() {
			if a.plugTry.trSeq != seq {
				return
			}
			s.trBusy = false
			if err != nil {
				s.trErr, s.trOut = err.Error(), trResult{}
			} else {
				s.trOut = res
			}
			a.notifyFeatureChange()
		})
	})
}

func (a *App) tryTerms(c *ui.Context) {
	s := &a.plugTry
	if s.termTxt == "" {
		s.termTxt = a.plugTermSample()
	}
	a.settingsCap(c, tr("试一试"), nil)
	hits := a.termHitsForTarget(s.termTxt, a.trTarget())
	hint := tr("贴一句原文，命中的词会标出来，翻译时按你定的译法")
	if len(hits) > 0 {
		hint = trf("命中 %d 个词条", len(hits))
	}
	a.pluginTryCard(c, func() {
		ui.Column(c).FillWidth().Padding(0, 14).Gap(8).Children(func() {
			ui.TextArea(c.Key("plugtry-terms-input"), &s.termTxt).Lines(2, 4).FontSize(13).FillWidth().Label(tr("原文"))
			if len(hits) == 0 {
				return
			}
			ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
				seen := map[string]bool{}
				for _, h := range hits {
					k := strings.ToLower(h.Term.Src)
					if seen[k] {
						continue
					}
					seen[k] = true
					pluginChip(c, h.Term.Src+" → "+h.Term.Dst, true)
				}
			})
		})
	}, hint, nil)
}

func (a *App) plugTermSample() string {
	for _, term := range a.termsLoad() {
		if src := strings.TrimSpace(term.Src); src != "" && strings.TrimSpace(term.Dst) != "" {
			return trf("This paper studies %s in detail.", src)
		}
	}
	return "This paper studies attention mechanisms in detail."
}

func (a *App) tryVocab(c *ui.Context) {
	n := 0
	if a.st != nil {
		if list, err := a.st.VocabList(store.VocabFilter{}); err == nil {
			n = len(list)
		}
	}
	a.settingsCap(c, tr("试一试"), nil)
	hint := tr("在阅读器里选中一个词，点「加入生词本」")
	if n > 0 {
		hint = trf("已经收了 %d 个词", n)
	}
	a.pluginTryCard(c, func() {
		ui.Text(c, tr("划词弹窗里点「加入生词本」，词和它所在的那句话会一起存下来。")).
			FontSize(12.5).LineHeight(1.5).Padding(0, 14)
	}, hint, func() {
		if ui.PrimaryButton(c.Key("plugtry-vocab-open"), tr("打开生词本")).Clicked() {
			a.openVocab()
		}
	})
}

func (a *App) plugSampleRows(want func(store.Row) bool) []store.Row {
	var out []store.Row
	for _, r := range a.items {
		if want(r) {
			out = append(out, r)
			if len(out) >= plugTrySampleMax {
				break
			}
		}
	}
	return out
}

func (a *App) plugSampleTable(c *ui.Context, rows []store.Row, mid string, midCell func(store.Row), last string, lastCell func(store.Row)) {
	t := c.Theme()
	line := func(title func(), m func(), l func(), head bool) {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Padding(6, 14).MinHeight(30).Children(func() {
			ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Children(title)
			if m != nil {
				ui.Row(c).Width(120).Shrink(0).Children(m)
			}
			ui.Row(c).Width(150).Shrink(0).Children(l)
		})
		if head {
			a.settingsRowSep(c)
		}
	}
	var midHead func()
	if midCell != nil {
		midHead = func() { ui.Text(c, mid).FontSize(11.5).TextColor(t.TextMuted) }
	}
	line(func() { ui.Text(c, tr("标题")).FontSize(11.5).TextColor(t.TextMuted) }, midHead,
		func() { ui.Text(c, last).FontSize(11.5).TextColor(t.TextMuted) }, true)
	for _, r := range rows {
		r := r
		var m func()
		if midCell != nil {
			m = func() { midCell(r) }
		}
		line(func() { ui.Text(c, r.Title).FontSize(12.5).SingleLine().Shrink(1) }, m, func() { lastCell(r) }, false)
	}
}

func (a *App) tryJRank(c *ui.Context) {
	t := c.Theme()
	rows := a.plugSampleRows(func(r store.Row) bool { return a.jrankRowVenue(r).Name != "" })
	a.settingsCap(c, tr("在列表里长这样"), nil)
	if len(rows) == 0 {
		a.pluginTryCard(c, func() {
			ui.Text(c, tr("当前列表里还没有带期刊名的条目，导入几篇期刊论文就能看到分区。")).FontSize(12.5).Padding(0, 14)
		}, "", nil)
		return
	}
	a.jrankLookupSample(rows)
	a.pluginTryCard(c, func() {
		a.plugSampleTable(c, rows, tr("期刊"), func(r store.Row) {
			ui.Text(c, a.jrankRowVenue(r).Name).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(1)
		}, tr("分区"), func(r store.Row) {
			a.jrankCell(c, t, r, jrankKindRank, t.TextMuted, false)
		})
	}, tr("当前列表里的几篇，按下面勾的显示"), nil)
}

func (a *App) jrankLookupSample(rows []store.Row) {
	if a.jrank == nil || !a.jrankReady() {
		return
	}
	for _, r := range rows {
		if v := a.jrankRowVenue(r); v.Name != "" {
			a.jrankGet(v, true)
		}
	}
}

func (a *App) tryCited(c *ui.Context) {
	t := c.Theme()
	rows := a.plugSampleRows(func(r store.Row) bool { return strings.TrimSpace(r.Title) != "" })
	a.settingsCap(c, tr("在列表里长这样"), nil)
	if len(rows) == 0 {
		a.pluginTryCard(c, func() {
			ui.Text(c, tr("当前列表里还没有条目，导入几篇文献就能看到被引次数。")).FontSize(12.5).Padding(0, 14)
		}, "", nil)
		return
	}
	for _, r := range rows {
		a.citedEntry(a.citedQuery(r), true)
	}
	a.pluginTryCard(c, func() {
		a.plugSampleTable(c, rows, "", nil, tr("被引"), func(r store.Row) {
			ui.Row(c).FillWidth().Children(func() { a.citedCell(c, t, r, t.TextMuted) })
		})
	}, tr("当前列表里的几篇，用 OpenAlex 查"), nil)
}

func (a *App) tryHeat(c *ui.Context) {
	t := c.Theme()
	var rows []store.Row
	for _, r := range a.items {
		if a.heatOf(r.ID).Secs > 0 {
			rows = append(rows, r)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return a.heatOf(rows[i].ID).Secs > a.heatOf(rows[j].ID).Secs })
	if len(rows) > plugTrySampleMax {
		rows = rows[:plugTrySampleMax]
	}
	a.settingsCap(c, tr("在列表里长这样"), nil)
	if len(rows) == 0 {
		a.pluginTryCard(c, func() {
			ui.Text(c, tr("还没有阅读记录。打开一篇 PDF 读几页，回到列表就能看到标题下的色带。")).FontSize(12.5).Padding(0, 14)
		}, "", nil)
		return
	}
	a.pluginTryCard(c, func() {
		for _, r := range rows {
			r := r
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Padding(4, 14).Children(func() {
				ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Height(26).AlignItems(ui.Center).Padding(0, 6).Children(func() {
					a.heatTitleBand(c, t, r.ID, false)
					ui.Text(c, r.Title).FontSize(12.5).SingleLine().Shrink(1)
				})
				ui.Row(c).Width(90).Shrink(0).Children(func() { a.heatTimeCell(c, t, r.ID, false) })
			})
		}
	}, tr("颜色越深这页读得越久；空白是还没读的页"), nil)
}

func (a *App) plugSelectedTitle() string {
	if a.detail != nil && strings.TrimSpace(a.detail.Title) != "" {
		return a.detail.Title
	}
	return ""
}

func (a *App) plugFocusMain() {
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
}

func (a *App) tryGraph(c *ui.Context) {
	title := a.plugSelectedTitle()
	hint := tr("先在主窗口选一条条目，再从这里打开")
	if title != "" {
		hint = trf("从你选中的「%s」出发", truncate(title, 40))
	}
	a.settingsCap(c, tr("试一试"), nil)
	a.pluginTryCard(c, func() {
		ui.Text(c, tr("以一篇文献为中心，把共同作者、共同标签的文献连起来，点节点能继续展开。")).
			FontSize(12.5).LineHeight(1.5).Padding(0, 14)
	}, hint, func() {
		b := ui.PrimaryButton(c.Key("plugtry-graph-open"), tr("打开关系图谱"))
		if title == "" {
			b.Disabled(true)
		}
		if b.Clicked() {
			a.openGraph(0)
			a.plugFocusMain()
		}
	})
}

func (a *App) tryMatrix(c *ui.Context) {
	ids := a.chosenIDs()
	hint := tr("先在主窗口选几篇文献，再从这里打开")
	if len(ids) > 0 {
		hint = trf("用主窗口里选中的 %d 篇", len(ids))
	}
	a.settingsCap(c, tr("试一试"), nil)
	a.pluginTryCard(c, func() {
		ui.Text(c, tr("每篇一行，标题、作者、年份、期刊自动带出来，还能加你自己的列，比如研究方法、结论。")).
			FontSize(12.5).LineHeight(1.5).Padding(0, 14)
	}, hint, func() {
		b := ui.PrimaryButton(c.Key("plugtry-matrix-open"), tr("打开文献矩阵"))
		if len(ids) == 0 {
			b.Disabled(true)
		}
		if b.Clicked() {
			a.openMatrix(ids)
		}
	})
}

func (a *App) tryNotesHub(c *ui.Context) {
	a.settingsCap(c, tr("试一试"), nil)
	a.pluginTryCard(c, func() {
		ui.Text(c, tr("所有笔记和高亮放在一起，能按时间、颜色、标签筛，点一条跳回原文。")).
			FontSize(12.5).LineHeight(1.5).Padding(0, 14)
	}, "", func() {
		if ui.PrimaryButton(c.Key("plugtry-hub-open"), tr("打开笔记与批注")).Clicked() {
			a.openNotesHub()
		}
	})
}

func (a *App) xpiPluginPage(c *ui.Context, p xpi.PluginInfo) {
	t := c.Theme()
	key := xpiPluginKey(p.ID)
	status, off, danger := xpiPluginStatus(p.State)
	summary := p.Description
	if summary == "" {
		summary = tr("Zotero 原版插件")
	}
	a.pluginPageHead(c, pluginHead{
		key: key, icon: "puzzle", name: p.Name, summary: summary, plain: true, on: p.Enabled,
		where: a.xpiPluginWhere(p),
		badge: func() { pluginStatusText(c, status, off, danger) },
		set:   func(v bool) { a.setXPIPluginEnabled(p.ID, v) },
	})
	ui.Box(c).Height(8)
	a.xpiPluginBanner(c, p)
	if !p.Enabled {
		a.pluginOffCard(c, key, tr("开启后，这个插件加的列、菜单和设置都会回来。"), func() { a.setXPIPluginEnabled(p.ID, true) })
	}
	if panes := a.xpiViews.panes[p.ID]; p.Enabled && len(panes) > 0 {
		capTitle := tr("插件自己的设置")
		if len(panes) == 1 && strings.TrimSpace(panes[0].Label) != "" {
			capTitle = panes[0].Label
		}
		a.settingsCap(c, capTitle, nil)
		a.settingsCard(c, func() {
			ui.Column(c).FillWidth().Gap(12).Padding(12, 14).Children(func() {
				if p.State != xpiStateRunning {
					ui.Text(c, tr("插件没在运行，设置页打不开")).FontSize(12.5).TextColor(t.TextMuted)
					return
				}
				a.xsetPaneTabs(c, p.ID)
				pv := a.xsetPaneHost(p.ID)
				if pv != nil && pv.host != nil {
					if n := pv.host.Unsupported(); n > 0 {
						a.xsetUnsupportedBanner(c, t, n)
					}
				}
				a.xsetPaneBody(c, t, pv)
			})
		})
		ui.Text(c, tr("改了马上生效，不用保存")).FontSize(11).TextColor(t.TextMuted).Padding(4, 2, 0, 2)
	}
	a.xpiPluginSurfaces(c, p)
	a.settingsCap(c, tr("关于"), nil)
	a.settingsCard(c, func() {
		meta := []string{"v" + p.Version}
		if p.Author != "" {
			meta = append(meta, p.Author)
		}
		if sz := formatPluginFileSize(p.FileSize); sz != "" {
			meta = append(meta, sz)
		}
		a.settingsRow(c, strings.Join(meta, " · "), p.ID, func() {
			if p.Homepage != "" {
				if ui.Button(c.Key("xpi-home-"+p.ID), tr("主页")).Clicked() {
					a.openInBrowser(p.Homepage)
				}
			}
			if p.File != "" {
				if ui.Button(c.Key("xpi-reveal-"+p.ID), revealLabel()).Clicked() {
					a.revealPathInFinder(p.File)
				}
			}
		})
		a.settingsRowSep(c)
		a.settingsRow(c, tr("复制诊断信息"), tr("插件出问题时，把这段发给作者"), func() {
			if ui.Button(c.Key("xpi-diag-"+p.ID), tr("复制")).Clicked() {
				c.WriteClipboard(xpiPluginDetails(p))
				c.Toast(tr("已复制"))
			}
		})
		a.settingsRowSep(c)
		a.settingsRow(c, tr("卸载"), tr("插件和它的设置都会删除"), func() {
			if ui.Button(c.Key("xpi-uninstall-"+p.ID), tr("卸载…")).TextColor(t.Danger).Clicked() {
				a.plugXPI.ask = true
			}
		})
	})
	if marginAlert(c.Key("xpi-uninstall-dlg-"+p.ID), &a.plugXPI.ask, trf("卸载 %s？", p.Name), tr("插件和它的设置都会删除。"), tr("取消"), tr("卸载")) == 1 {
		a.uninstallXPIPlugin(p.ID)
	}
	if a.plugXPI.flash != "" {
		ui.Text(c, a.plugXPI.flash).FontSize(12).TextColor(t.Danger).Padding(2, 2)
	}
	a.pluginFoot(c, tr("第三方插件能读写你的文库，只装信得过的。"))
}

func pluginStatusText(c *ui.Context, status string, off, danger bool) {
	t := c.Theme()
	col := t.TextMuted
	switch {
	case danger:
		col = t.Danger
	case !off:
		col = t.Success
	}
	ui.Text(c, status).FontSize(11.5).TextColor(col).Shrink(0)
}

func (a *App) xpiPluginWhere(p xpi.PluginInfo) string {
	var parts []string
	if p.Reg.Columns > 0 {
		parts = append(parts, tr("条目列表的列"))
	}
	if p.Reg.Menus > 0 {
		parts = append(parts, tr("右键与工具菜单"))
	}
	if p.Reg.Sections > 0 {
		parts = append(parts, tr("条目右栏"))
	}
	if p.Reg.PrefPanes > 0 {
		parts = append(parts, tr("这一页"))
	}
	return strings.Join(parts, " · ")
}

func (a *App) xpiPluginSurfaces(c *ui.Context, p xpi.PluginInfo) {
	t := c.Theme()
	cols := a.xpiPluginColumns(p.ID)
	hasCols := len(cols) > 0 || p.Reg.Columns > 0
	hasMenus := p.Reg.Menus > 0
	hasSecs := p.Reg.Sections > 0
	if !hasCols && !hasMenus && !hasSecs {
		return
	}
	a.settingsCap(c, tr("它加了什么"), nil)
	a.settingsCard(c, func() {
		first := true
		sep := func() {
			if !first {
				a.settingsRowSep(c)
			}
			first = false
		}
		if hasCols {
			sep()
			desc := ""
			if len(cols) > 0 {
				desc = tr("点一下切换是否在条目列表显示")
			}
			a.settingsStackRow(c, tr("列表列"), desc, func() {
				ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
					switch {
					case len(cols) > 0:
						for _, col := range cols {
							a.xpiColumnChip(c, t, p.ID, col)
						}
					case len(p.Reg.ColumnLabels) > 0:
						for _, lbl := range p.Reg.ColumnLabels {
							pluginChip(c, lbl, false)
						}
					default:
						pluginChip(c, trf("%d 列", p.Reg.Columns), false)
					}
				})
			})
		}
		if hasMenus {
			sep()
			a.settingsStackRow(c, tr("右键与工具菜单"), "", func() {
				pluginChipList(c, p.Reg.MenuLabels, trf("%d 项", p.Reg.Menus))
			})
		}
		if hasSecs {
			sep()
			a.settingsStackRow(c, tr("条目右栏"), "", func() {
				pluginChipList(c, p.Reg.SectionLabels, trf("%d 块", p.Reg.Sections))
			})
		}
	})
}

func pluginChipList(c *ui.Context, labels []string, fallback string) {
	ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
		if len(labels) == 0 {
			pluginChip(c, fallback, false)
			return
		}
		for _, lbl := range labels {
			pluginChip(c, lbl, false)
		}
	})
}

func (a *App) xpiColumnChip(c *ui.Context, t *ui.Theme, pluginID string, col xpi.ColumnInfo) {
	colID := xcolsColumnID(col.PluginID, col.DataKey)
	shown := a.columnVisible(colID)
	lbl := strings.TrimSpace(col.Label)
	if lbl == "" {
		lbl = col.DataKey
	}
	btn := ui.ButtonBase(c.Key("xpi-col-toggle-"+pluginID+"-"+col.DataKey)).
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

func (a *App) nativePluginPage(c *ui.Context, p plugin.PluginInfo) {
	t := c.Theme()
	key := nativePluginKey(p.Name)
	status, off, danger := nativePluginStatus(p)
	summary := p.Description
	if summary == "" {
		summary = tr("独立运行的 Gotero 插件")
	}
	a.pluginPageHead(c, pluginHead{
		key: key, icon: "package", name: p.Name, summary: summary, plain: true, on: p.Enabled,
		badge: func() { pluginStatusText(c, status, off, danger) },
		set:   func(v bool) { a.setNativePluginEnabled(p.Name, v) },
	})
	ui.Box(c).Height(8)
	switch {
	case p.Missing:
		ui.Text(c, tr("插件目录里没有 manifest.json")).FontSize(12).TextColor(t.Danger).Padding(2)
	case p.Error != "":
		ui.Text(c, tr("错误：")+p.Error).FontSize(12).TextColor(t.Danger).Padding(2).Selectable()
	case p.Enabled && !p.Running:
		ui.Text(c, tr("已启用但没有运行")).FontSize(12).TextColor(t.Danger).Padding(2)
	}
	if !p.Enabled {
		a.pluginOffCard(c, key, tr("开启后，这个插件会作为独立进程在后台运行。"), func() { a.setNativePluginEnabled(p.Name, true) })
	}
	if len(p.Manifest.Settings) > 0 {
		a.settingsCap(c, tr("插件自己的设置"), nil)
		a.settingsCard(c, func() {
			ui.Column(c).FillWidth().Gap(10).Padding(12, 14).Children(func() {
				for _, s := range p.Manifest.Settings {
					a.setting(c, p, s)
				}
			})
		})
	}
	if len(p.Manifest.Commands) > 0 {
		a.settingsCap(c, tr("它加了什么"), nil)
		a.settingsCard(c, func() {
			for i, cmd := range p.Manifest.Commands {
				if i > 0 {
					a.settingsRowSep(c)
				}
				a.settingsRow(c, cmd.Title, cmd.ID, nil)
			}
		})
	}
	if p.Version != "" {
		a.pluginFoot(c, fmt.Sprintf("v%s", strings.TrimPrefix(p.Version, "v")))
	}
	if a.plugFlash != "" {
		ui.Text(c, a.plugFlash).FontSize(12).TextColor(t.TextMuted).Padding(2, 2)
	}
}

func (a *App) setNativePluginEnabled(name string, on bool) {
	if a.plugins == nil {
		return
	}
	if err := a.plugins.SetEnabled(name, on); err != nil {
		a.plugFlash = err.Error()
	} else if on {
		a.plugFlash = trf("%s 已启用", name)
	} else {
		a.plugFlash = trf("%s 已关闭", name)
	}
	a.invalidatePluginsUI()
}
