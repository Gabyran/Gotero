package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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
	trText  *ui.Signal[string]
	trOut   *ui.Signal[trResult]
	trErr   *ui.Signal[string]
	trBusy  *ui.Signal[bool]
	trSeq   int
	termTxt *ui.Signal[string]
}

func (a *App) plugTrySignals() *plugTryState {
	p := &a.plugTry
	if p.trText == nil {
		p.trText = ui.NewSignal(plugTrySample)
		p.trOut = ui.NewSignal(trResult{})
		p.trErr = ui.NewSignal("")
		p.trBusy = ui.NewSignal(false)
		p.termTxt = ui.NewSignal("")
	}
	return p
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

func (a *App) pluginPageView(key string) {
	a.pluginsScope(func() {
		switch {
		case isBuiltinSel(key):
			if p, ok := findBuiltinPlugin(strings.TrimPrefix(key, "builtin:")); ok {
				a.builtinPluginPage(p)
				return
			}
		case strings.HasPrefix(key, "xpi:"):
			if p, ok := findXPIPlugin(a.xpiPlugins(), strings.TrimPrefix(key, "xpi:")); ok {
				a.xpiPluginPage(p)
				return
			}
		case strings.HasPrefix(key, "native:"):
			if p, ok := findNativePlugin(a.nativePlugins(), strings.TrimPrefix(key, "native:")); ok {
				a.nativePluginPage(p)
				return
			}
		}
		a.set.plug = ""
		a.settingsPlugins()
	})
}

func accentTint(alpha float32) func() s.Color {
	c := ui.Current()
	return func() s.Color { return c.Theme().Resolve(c.Theme().Accent).Alpha(alpha) }
}

func textTint(alpha float32) func() s.Color {
	c := ui.Current()
	return func() s.Color { return c.Theme().Resolve(c.Theme().Text).Alpha(alpha) }
}

func pluginTile(icon string, size float32, on, plain bool) {
	var bg, fg s.Attr
	switch {
	case !on:
		bg, fg = s.Background(marginStyle.Margin), s.TextColor(s.Palette.TextMuted)
	case plain:
		bg, fg = s.Background(marginStyle.Margin), s.TextColor(textTint(0.72))
	default:
		bg, fg = s.Background(accentTint(0.10)), s.TextColor(s.Palette.Accent)
	}
	radius := float32(9)
	iconSize := float32(20)
	if size < 34 {
		radius, iconSize = 7, 15
	}
	ui.Row().Style(s.Width(size), s.Height(size), s.Radius(radius), bg, s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(iconSize), fg)
	})
}

func (a *App) pluginBackLink() {
	b := ui.ButtonBase().Label(tr("全部插件")).OnClick(func() {
		a.set.plug = ""
		bumpRev(a.setSig().route)
	})
	b.Style(s.Gap(spaceTight), s.Align(s.Center), s.Radius(5), s.Padding(spaceHair, spaceGroup, spaceHair, spaceTight), s.Margin(-spaceGroup, 0, spaceTight, -spaceTight),
		s.AlignSelf(s.Start), s.Cursor(s.CursorPointer), hoverFade(s.Background(s.Palette.SurfaceHover)))
	b.Children(func() {
		ui.Icon(icons.Get("chevron-left")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Text(tr("全部插件")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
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

func (a *App) pluginPageHead(h pluginHead) {
	a.pluginBackLink()
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spacePair)).Children(func() {
		pluginTile(h.icon, 38, h.on, h.plain)
		ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(h.name).Style(s.Font(settingsTitleFont), s.FontSize(20), s.FontWeight(600), s.LineHeight(1.3), s.Shrink(1))
				if h.badge != nil {
					h.badge()
				}
			})
			if h.summary != "" {
				ui.Text(h.summary).Style(settingsDescStyle)
			}
		})
		if h.set != nil {
			on := ui.NewSignal(h.on)
			ui.Switch(on, "").Label(trf("启用 %s", h.name)).OnChange(func() { h.set(on.Peek()) })
		}
	})
	if h.where != "" {
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceTight), s.Align(s.Center), s.Padding(spaceGroup, 0, 0, 0)).Children(func() {
			ui.Icon(icons.Get("map-pin")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.Text(trf("出现在：%s", h.where)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	}
}

func (a *App) pluginOffCard(note string, enable func()) {
	ui.Box().Style(s.Height(spaceGroup))
	a.settingsCard(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spacePair), s.Padding(spaceInset), s.Align(s.Start)).Children(func() {
			ui.Text(note).Style(s.FontSize(12.5), s.LineHeight(1.55), s.TextColor(textTint(0.78)))
			ui.PrimaryButton(tr("开启")).OnClick(enable)
		})
	})
}

func (a *App) pluginFoot(text string) {
	ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(spaceGroup, 0, 0, 0))
}

func (a *App) builtinPluginPage(p builtinPlugin) {
	key := builtinPluginKey(p.ID)
	on := p.Enabled(a)
	a.pluginPageHead(pluginHead{
		key: key, icon: p.Icon, name: tr(p.Name), summary: tr(p.Summary), where: tr(p.Where), on: on,
		set: func(v bool) { p.Set(a, v) },
	})
	if !on {
		note := tr(p.OffNote)
		if p.OffFn != nil {
			note = p.OffFn(a)
		}
		a.pluginOffCard(note, func() { p.Set(a, true) })
		return
	}
	if p.Try != nil {
		p.Try(a)
	}
	if p.Body != nil {
		p.Body(a)
		return
	}
	a.pluginFoot(tr("这个插件没有要设置的东西，开着就能用。"))
}

func (a *App) pluginTryCard(body func(), hint func() string, action func()) {
	a.settingsCard(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(spacePair, 0, 0, 0)).Children(body)
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center), s.Padding(spaceGroup, spaceInset, spacePair, spaceInset)).Children(func() {
			if hint != nil {
				ui.Text(hint).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.MinWidth(0))
			} else {
				ui.Spacer()
			}
			if action != nil {
				action()
			}
		})
	})
}

func fixedText(v string) func() string { return func() string { return v } }

func pluginTryNote(text string) {
	ui.Text(text).Style(s.FontSize(12.5), s.LineHeight(1.5), s.Padding(0, spaceInset))
}

func (a *App) tryTranslate() {
	p := a.plugTrySignals()
	a.settingsCap(tr("试一试"), func() {
		ui.Text(tr("用的是下面选的服务")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	a.pluginTryCard(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, spaceInset)).Children(func() {
			ui.TextArea(p.trText).Lines(2, 5).Label(tr("要翻译的文字")).Style(s.FontSize(13), s.Width(s.Fill))
		})
		ui.Show(func() bool { return p.trOut.Get().Text != "" || p.trErr.Get() != "" }, func() {
			ui.Column().Style(s.Margin(0, spaceInset), s.Padding(spaceGroup, spacePair), s.Radius(7), s.Gap(spaceTight), s.Background(marginStyle.Margin)).Children(func() {
				ui.Show(func() bool { return p.trErr.Get() != "" }, func() {
					ui.Text(p.trErr).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				}, func() {
					ui.Show(func() bool { return p.trOut.Get().Service != "" }, func() {
						ui.Text(func() string { return p.trOut.Get().Service }).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})
					ui.Text(func() string { return p.trOut.Get().Text }).Style(s.FontSize(13), s.LineHeight(1.55)).Selectable()
				})
			})
		})
	}, fixedText(tr("换一段你自己的文字也行")), func() {
		ui.PrimaryButton(func() string {
			if p.trBusy.Get() {
				return tr("翻译中…")
			}
			return tr("翻译")
		}).Disabled(func() bool { return p.trBusy.Get() || strings.TrimSpace(p.trText.Get()) == "" }).
			OnClick(a.plugTryTranslate)
	})
}

func (a *App) plugTryTranslate() {
	p := a.plugTrySignals()
	text := strings.TrimSpace(p.trText.Peek())
	if text == "" || p.trBusy.Peek() {
		return
	}
	p.trSeq++
	seq := p.trSeq
	p.trBusy.Set(true)
	p.trErr.Set("")
	a.bg(func() {
		ctx, cancel := context.WithTimeout(context.Background(), plugTryTimeout)
		res, err := a.trTranslate(ctx, text, false)
		cancel()
		a.onUI(func() {
			if p.trSeq != seq {
				return
			}
			p.trBusy.Set(false)
			if err != nil {
				p.trErr.Set(err.Error())
				p.trOut.Set(trResult{})
			} else {
				p.trOut.Set(res)
			}
		})
	})
}

func (a *App) tryTerms() {
	p := a.plugTrySignals()
	if p.termTxt.Peek() == "" {
		p.termTxt = ui.NewSignal(a.plugTermSample())
	}
	input := p.termTxt
	a.settingsCap(tr("试一试"), nil)
	type found struct {
		n     int
		chips string
	}
	hits := ui.NewMemo(func() found {
		list := a.termHitsForTarget(input.Get(), a.trTarget())
		seen := map[string]bool{}
		var chips []string
		for _, h := range list {
			k := strings.ToLower(h.Term.Src)
			if seen[k] {
				continue
			}
			seen[k] = true
			chips = append(chips, h.Term.Src+" → "+h.Term.Dst)
		}
		return found{len(list), strings.Join(chips, "\n")}
	})
	a.pluginTryCard(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, spaceInset), s.Gap(spaceGroup)).Children(func() {
			ui.TextArea(input).Lines(2, 4).Label(tr("原文")).Style(s.FontSize(13), s.Width(s.Fill))
			ui.DynamicOn(func() string { return hits.Get().chips }, func(chips string) {
				if chips == "" {
					return
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Wrap(true)).Children(func() {
					for _, chip := range strings.Split(chips, "\n") {
						pluginChip(chip, true)
					}
				})
			})
		})
	}, func() string {
		if n := hits.Get().n; n > 0 {
			return trf("命中 %d 个词条", n)
		}
		return tr("贴一句原文，命中的词会标出来，翻译时按你定的译法")
	}, nil)
}

func (a *App) plugTermSample() string {
	for _, term := range a.termsLoad() {
		if src := strings.TrimSpace(term.Src); src != "" && strings.TrimSpace(term.Dst) != "" {
			return trf("This paper studies %s in detail.", src)
		}
	}
	return "This paper studies attention mechanisms in detail."
}

func (a *App) tryVocab() {
	n := 0
	if a.st != nil {
		if list, err := a.st.VocabList(store.VocabFilter{}); err == nil {
			n = len(list)
		}
	}
	a.settingsCap(tr("试一试"), nil)
	hint := tr("在阅读器里选中一个词，点「加入生词本」")
	if n > 0 {
		hint = trf("已经收了 %d 个词", n)
	}
	a.pluginTryCard(func() {
		pluginTryNote(tr("划词弹窗里点「加入生词本」，词和它所在的那句话会一起存下来。"))
	}, fixedText(hint), func() {
		ui.PrimaryButton(tr("打开生词本")).OnClick(a.openVocab)
	})
}

func (a *App) plugSampleRows(want func(store.Row) bool) []store.Row {
	var out []store.Row
	for _, r := range a.sig().items.Get() {
		if want(r) {
			out = append(out, r)
			if len(out) >= plugTrySampleMax {
				break
			}
		}
	}
	return out
}

func (a *App) plugSampleTable(rows []store.Row, mid string, midCell func(store.Row), last string, lastCell func(store.Row)) {
	head := func(text string) { ui.Text(text).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted)) }
	line := func(title func(), m func(), l func(), sep bool) {
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center), s.Padding(spaceGroup, spaceInset), s.MinHeight(30)).Children(func() {
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(title)
			if m != nil {
				ui.Row().Style(s.Width(120), s.NoShrink(true)).Children(m)
			}
			ui.Row().Style(s.Width(150), s.NoShrink(true)).Children(l)
		})
		if sep {
			a.settingsRowSep()
		}
	}
	var midHead func()
	if midCell != nil {
		midHead = func() { head(mid) }
	}
	line(func() { head(tr("标题")) }, midHead, func() { head(last) }, true)
	for _, r := range rows {
		var m func()
		if midCell != nil {
			m = func() { midCell(r) }
		}
		line(func() { ui.Text(r.Title).Style(s.FontSize(12.5), s.SingleLine(true), s.Shrink(1)) }, m, func() { lastCell(r) }, false)
	}
}

func (a *App) tryJRank() {
	a.settingsCap(tr("在列表里长这样"), nil)
	ui.Dynamic(func() {
		t := ui.Current().Theme()
		rows := a.plugSampleRows(func(r store.Row) bool { return a.jrankRowVenue(r).Name != "" })
		if len(rows) == 0 {
			a.pluginTryCard(func() {
				pluginTryNote(tr("当前列表里还没有带期刊名的条目，导入几篇期刊论文就能看到分区。"))
			}, nil, nil)
			return
		}
		a.jrankLookupSample(rows)
		a.pluginTryCard(func() {
			a.plugSampleTable(rows, tr("期刊"), func(r store.Row) {
				ui.Text(a.jrankRowVenue(r).Name).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Shrink(1))
			}, tr("分区"), func(r store.Row) {
				a.jrankCell(t, r, jrankKindRank, s.Palette.TextMuted, false)
			})
		}, fixedText(tr("当前列表里的几篇，按下面勾的显示")), nil)
	})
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

func (a *App) tryCited() {
	a.settingsCap(tr("在列表里长这样"), nil)
	ui.Dynamic(func() {
		t := ui.Current().Theme()
		rows := a.plugSampleRows(func(r store.Row) bool { return strings.TrimSpace(r.Title) != "" })
		if len(rows) == 0 {
			a.pluginTryCard(func() {
				pluginTryNote(tr("当前列表里还没有条目，导入几篇文献就能看到被引次数。"))
			}, nil, nil)
			return
		}
		for _, r := range rows {
			a.citedEntry(a.citedQuery(r), true)
		}
		a.pluginTryCard(func() {
			a.plugSampleTable(rows, "", nil, tr("被引"), func(r store.Row) {
				ui.Row().Style(s.Width(s.Fill)).Children(func() { a.citedCell(t, r, s.Palette.TextMuted) })
			})
		}, fixedText(tr("当前列表里的几篇，用 OpenAlex 查")), nil)
	})
}

func (a *App) tryHeat() {
	a.settingsCap(tr("在列表里长这样"), nil)
	ui.Dynamic(func() {
		t := ui.Current().Theme()
		var rows []store.Row
		for _, r := range a.sig().items.Get() {
			if a.heatOf(r.ID).Secs > 0 {
				rows = append(rows, r)
			}
		}
		sort.SliceStable(rows, func(i, j int) bool { return a.heatOf(rows[i].ID).Secs > a.heatOf(rows[j].ID).Secs })
		if len(rows) > plugTrySampleMax {
			rows = rows[:plugTrySampleMax]
		}
		if len(rows) == 0 {
			a.pluginTryCard(func() {
				pluginTryNote(tr("还没有阅读记录。打开一篇 PDF 读几页，回到列表就能看到标题下的色带。"))
			}, nil, nil)
			return
		}
		a.pluginTryCard(func() {
			for _, r := range rows {
				ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center), s.Padding(spaceTight, spaceInset)).Children(func() {
					ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(26), s.Align(s.Center), s.Padding(0, spaceGroup)).Children(func() {
						a.heatTitleBand(t, r.ID, false)
						ui.Text(r.Title).Style(s.FontSize(12.5), s.SingleLine(true), s.Shrink(1))
					})
					ui.Row().Style(s.Width(90), s.NoShrink(true)).Children(func() { a.heatTimeCell(t, r.ID, false) })
				})
			}
		}, fixedText(tr("颜色越深这页读得越久；空白是还没读的页")), nil)
	})
}

func (a *App) plugSelectedTitle() string {
	if d := a.sig().detail.Get(); d != nil && strings.TrimSpace(d.Title) != "" {
		return d.Title
	}
	return ""
}

func (a *App) plugFocusMain() {
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
}

func (a *App) tryGraph() {
	a.settingsCap(tr("试一试"), nil)
	a.pluginTryCard(func() {
		pluginTryNote(tr("把选中的文献，和跟它们有共同作者、共同标签的文献连成一张图。"))
	}, func() string {
		if title := a.plugSelectedTitle(); title != "" {
			return trf("从你选中的「%s」出发", truncate(title, 40))
		}
		return tr("先在主窗口选一条条目，再从这里打开")
	}, func() {
		ui.PrimaryButton(tr("打开关系图谱")).
			Disabled(func() bool { return a.plugSelectedTitle() == "" }).
			OnClick(func() {
				a.openGraph(a.regularIDs(a.topIDs(a.chosenIDs()))...)
				a.plugFocusMain()
			})
	})
}

func (a *App) tryMatrix() {
	chosen := func() []int64 {
		a.sig().selID.Get()
		return a.chosenIDs()
	}
	a.settingsCap(tr("试一试"), nil)
	a.pluginTryCard(func() {
		pluginTryNote(tr("每篇一行，标题、作者、年份、期刊自动带出来，还能加你自己的列，比如研究方法、结论。"))
	}, func() string {
		if n := len(chosen()); n > 0 {
			return trf("用主窗口里选中的 %d 篇", n)
		}
		return tr("先在主窗口选几篇文献，再从这里打开")
	}, func() {
		ui.PrimaryButton(tr("打开文献矩阵")).
			Disabled(func() bool { return len(chosen()) == 0 }).
			OnClick(func() { a.openMatrix(a.chosenIDs()) })
	})
}

func (a *App) tryNotesHub() {
	a.settingsCap(tr("试一试"), nil)
	a.pluginTryCard(func() {
		pluginTryNote(tr("所有笔记和高亮放在一起，能按时间、颜色、标签筛，点一条跳回原文。"))
	}, nil, func() {
		ui.PrimaryButton(tr("打开笔记与批注")).OnClick(a.openNotesHub)
	})
}

func (a *App) xpiPluginPage(p xpi.PluginInfo) {
	c := ui.Current()
	t := themeSnap(c)
	key := xpiPluginKey(p.ID)
	status, off, danger := xpiPluginStatus(p.State)
	summary := p.Description
	if summary == "" {
		summary = tr("Zotero 原版插件")
	}
	a.pluginPageHead(pluginHead{
		key: key, icon: "puzzle", name: p.Name, summary: summary, plain: true, on: p.Enabled,
		where: a.xpiPluginWhere(p),
		badge: func() { pluginStatusText(status, off, danger) },
		set:   func(v bool) { a.setXPIPluginEnabled(p.ID, v) },
	})
	ui.Box().Style(s.Height(spaceGroup))
	a.xpiPluginBanner(p)
	if !p.Enabled {
		a.pluginOffCard(tr("开启后，这个插件加的列、菜单和设置都会回来。"), func() { a.setXPIPluginEnabled(p.ID, true) })
	}
	if panes := a.xpiViews.panes[p.ID]; p.Enabled && len(panes) > 0 {
		capTitle := tr("插件自己的设置")
		if len(panes) == 1 && strings.TrimSpace(panes[0].Label) != "" {
			capTitle = panes[0].Label
		}
		a.settingsCap(capTitle, nil)
		a.settingsCard(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(spacePair), s.Padding(spacePair, spaceInset)).Children(func() {
				if p.State != xpiStateRunning {
					ui.Text(tr("插件没在运行，设置页打不开")).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
					return
				}
				a.xsetPaneTabs(p.ID)
				pv := a.xsetPaneHost(p.ID)
				if pv != nil && pv.host != nil {
					if n := pv.host.Unsupported(); n > 0 {
						a.xsetUnsupportedBanner(t, n)
					}
				}
				a.xsetPaneBody(t, pv)
			})
		})
		ui.Text(tr("改了马上生效，不用保存")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(spaceTight, 0, 0, 0))
	}
	a.xpiPluginSurfaces(p)
	ask := ui.NewSignal(false)
	a.settingsCap(tr("关于"), nil)
	a.settingsCard(func() {
		meta := []string{"v" + p.Version}
		if p.Author != "" {
			meta = append(meta, p.Author)
		}
		if sz := formatPluginFileSize(p.FileSize); sz != "" {
			meta = append(meta, sz)
		}
		a.settingsRow(strings.Join(meta, " · "), p.ID, func() {
			if p.Homepage != "" {
				ui.Button(tr("主页")).OnClick(func() { a.openInBrowser(p.Homepage) })
			}
			if p.File != "" {
				ui.Button(revealLabel()).OnClick(func() { a.revealPathInFinder(p.File) })
			}
		})
		a.settingsRowSep()
		a.settingsRow(tr("复制诊断信息"), tr("插件出问题时，把这段发给作者"), func() {
			ui.Button(tr("复制")).OnClick(func() {
				c.WriteClipboard(xpiPluginDetails(p))
				c.Toast(tr("已复制"))
			})
		})
		a.settingsRowSep()
		a.settingsRow(tr("卸载"), tr("插件和它的设置都会删除"), func() {
			ui.Button(tr("卸载…")).Style(s.TextColor(s.Palette.Danger)).OnClick(func() { ask.Set(true) })
		})
	})
	marginAlert(ask, trf("卸载 %s？", p.Name), tr("插件和它的设置都会删除。"),
		ui.AlertButton{Label: tr("取消")},
		ui.AlertButton{Label: tr("卸载"), Destructive: true, OnClick: func() { a.uninstallXPIPlugin(p.ID) }})
	if a.plugXPI.flash != "" {
		ui.Text(a.plugXPI.flash).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Padding(spaceHair, spaceTight))
	}
	a.pluginFoot(tr("第三方插件能读写你的文库，只装信得过的。"))
}

func pluginStatusText(status string, off, danger bool) {
	col := s.Palette.TextMuted
	switch {
	case danger:
		col = s.Palette.Danger
	case !off:
		col = s.Palette.Success
	}
	ui.Text(status).Style(s.FontSize(11.5), s.TextColor(col), s.NoShrink(true))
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

func (a *App) xpiPluginSurfaces(p xpi.PluginInfo) {
	cols := a.xpiPluginColumns(p.ID)
	hasCols := len(cols) > 0 || p.Reg.Columns > 0
	hasMenus := p.Reg.Menus > 0
	hasSecs := p.Reg.Sections > 0
	if !hasCols && !hasMenus && !hasSecs {
		return
	}
	a.settingsCap(tr("它加了什么"), nil)
	a.settingsCard(func() {
		first := true
		sep := func() {
			if !first {
				a.settingsRowSep()
			}
			first = false
		}
		if hasCols {
			sep()
			desc := ""
			if len(cols) > 0 {
				desc = tr("点一下切换是否在条目列表显示")
			}
			a.settingsStackRow(tr("列表列"), desc, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Wrap(true)).Children(func() {
					switch {
					case len(cols) > 0:
						for _, col := range cols {
							a.xpiColumnChip(col)
						}
					case len(p.Reg.ColumnLabels) > 0:
						for _, lbl := range p.Reg.ColumnLabels {
							pluginChip(lbl, false)
						}
					default:
						pluginChip(trf("%d 列", p.Reg.Columns), false)
					}
				})
			})
		}
		if hasMenus {
			sep()
			a.settingsStackRow(tr("右键与工具菜单"), "", func() {
				pluginChipList(p.Reg.MenuLabels, trf("%d 项", p.Reg.Menus))
			})
		}
		if hasSecs {
			sep()
			a.settingsStackRow(tr("条目右栏"), "", func() {
				pluginChipList(p.Reg.SectionLabels, trf("%d 块", p.Reg.Sections))
			})
		}
	})
}

func pluginChipList(labels []string, fallback string) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Wrap(true)).Children(func() {
		if len(labels) == 0 {
			pluginChip(fallback, false)
			return
		}
		for _, lbl := range labels {
			pluginChip(lbl, false)
		}
	})
}

func (a *App) xpiColumnChip(col xpi.ColumnInfo) {
	colID := xcolsColumnID(col.PluginID, col.DataKey)
	lbl := strings.TrimSpace(col.Label)
	if lbl == "" {
		lbl = col.DataKey
	}
	shown := ui.NewSignal(a.columnVisible(colID))
	btn := ui.ButtonBase().Label(lbl).Selected(shown).OnClick(func() {
		a.toggleColumn(colID)
		shown.Set(a.columnVisible(colID))
	})
	btn.Style(s.Height(26), s.Padding(0, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center), s.Cursor(s.CursorPointer), s.BorderWidth(1))
	btn.Children(func() {
		ui.DynamicOn(shown.Get, func(on bool) {
			if on {
				ui.Icon(icons.Get("check")).Style(s.FontSize(12), s.TextColor(s.Palette.Accent), s.NoShrink(true))
				ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(s.Palette.Accent), s.SingleLine(true))
			} else {
				ui.Text(lbl).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
		})
	})
	c := ui.Current()
	tint, edge := accentTint(0.10), accentTint(0.32)
	btn.Style(
		s.Background(func() s.Color {
			if shown.Get() {
				return tint()
			}
			return marginColor(c.Theme())
		}),
		s.BorderColor(func() s.Color {
			if shown.Get() {
				return edge()
			}
			return c.Theme().Border
		}))
}

func (a *App) nativePluginPage(p plugin.PluginInfo) {
	key := nativePluginKey(p.Name)
	status, off, danger := nativePluginStatus(p)
	summary := p.Description
	if summary == "" {
		summary = tr("独立运行的 Gotero 插件")
	}
	a.pluginPageHead(pluginHead{
		key: key, icon: "package", name: p.Name, summary: summary, plain: true, on: p.Enabled,
		badge: func() { pluginStatusText(status, off, danger) },
		set:   func(v bool) { a.setNativePluginEnabled(p.Name, v) },
	})
	ui.Box().Style(s.Height(spaceGroup))
	problem := func(text string) ui.Element {
		return ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Padding(spaceHair))
	}
	switch {
	case p.Missing:
		problem(tr("插件目录里没有 manifest.json"))
	case p.Error != "":
		problem(tr("错误：") + p.Error).Selectable()
	case p.Enabled && !p.Running:
		problem(tr("已启用但没有运行"))
	}
	if !p.Enabled {
		a.pluginOffCard(tr("开启后，这个插件会作为独立进程在后台运行。"), func() { a.setNativePluginEnabled(p.Name, true) })
	}
	if len(p.Manifest.Settings) > 0 {
		a.settingsCap(tr("插件自己的设置"), nil)
		a.settingsCard(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(spacePair), s.Padding(spacePair, spaceInset)).Children(func() {
				for _, opt := range p.Manifest.Settings {
					a.setting(p, opt)
				}
			})
		})
	}
	if len(p.Manifest.Commands) > 0 {
		a.settingsCap(tr("它加了什么"), nil)
		a.settingsCard(func() {
			for i, cmd := range p.Manifest.Commands {
				if i > 0 {
					a.settingsRowSep()
				}
				a.settingsRow(cmd.Title, cmd.ID, nil)
			}
		})
	}
	if p.Version != "" {
		a.pluginFoot(fmt.Sprintf("v%s", strings.TrimPrefix(p.Version, "v")))
	}
	if a.plugFlash != "" {
		ui.Text(a.plugFlash).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(spaceHair, spaceTight))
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
