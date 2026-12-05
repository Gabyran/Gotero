package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/bilingual"
	"gotero/internal/icons"
	"gotero/internal/langtr"
)

type biSettingsState struct {
	pickOpen     bool
	pickQ        string
	pickRail     string
	fromChoice   string
	toChoice     string
	fontChoice   string
	promptOpen   bool
	promptText   string
	clearConfirm bool
	stats        bilingual.Stats
	statsAt      time.Time
}

func biSizeText(n int64) string {
	switch {
	case n >= 1<<20:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/(1<<20)), ".0") + " MB"
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

func (a *App) biStats() bilingual.Stats {
	s := &a.bi
	if s.statsAt.IsZero() || time.Since(s.statsAt) > 3*time.Second {
		s.stats = a.biStore().Stats()
		s.statsAt = time.Now()
	}
	return s.stats
}

func (a *App) biResetJobs() {
	for _, t := range a.tabs().list {
		if t.bi != nil && t.bi.job != nil {
			t.bi.job.Close()
			t.bi.job = nil
			t.bi.jobSig = ""
		}
	}
}

func (a *App) setBiPref(key, v string) {
	if a.st == nil {
		return
	}
	_ = a.st.SetPref(key, v)
	a.invalidate()
}

func biStepper(c *ui.Context, key string, v, lo, hi int, label string) (int, bool) {
	t := c.Theme()
	next, changed := v, false
	btn := func(id, icon string, disabled bool) bool {
		b := ui.ButtonBase(c.Key(key+"-"+id)).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center).Label(label).Disabled(disabled)
		if b.Hovered() && !disabled {
			b.Background(t.SurfaceHover)
		}
		col := t.Text
		if disabled {
			col = t.TextMuted.Alpha(0.5)
		}
		b.Children(func() { ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(col) })
		return b.Clicked() && !disabled
	}
	ui.Row(c).Gap(2).Padding(1).Radius(7).Border(1, t.Border).AlignItems(ui.Center).Label(label).Children(func() {
		if btn("dec", "minus", v <= lo) {
			next, changed = v-1, true
		}
		ui.Text(c, strconv.Itoa(v)).FontSize(13).FontWeight(500).Width(26).TextAlign(ui.Center)
		if btn("inc", "plus", v >= hi) {
			next, changed = v+1, true
		}
	})
	return next, changed
}

func (a *App) settingsBilingual(c *ui.Context) {
	t := c.Theme()
	s := &a.bi
	a.settingsHead(c, tr("双语对照"), tr("在阅读模式里，把每段译文排在原文下面，原文一个字不动。PDF 会先重排成阅读模式再翻。"))

	on := a.biEnabled()
	a.settingsCard(c, func() {
		if a.settingsSwitchRow(c, "bi.on", tr("启用双语对照"), tr("关掉后阅读器里看不到任何双语入口，阅读模式照常用。已存的译文留着，再打开就能看"), &on) {
			a.setBoolPref(prefBiOn, on)
			if !on {
				for _, tab := range a.tabs().list {
					if tab.bi != nil && tab.bi.mode == biModeDual {
						tab.bi.setMode(biModeRead)
					}
				}
			}
		}
	})
	if !on {
		st := a.biStats()
		ui.Row(c).FillWidth().Padding(9, 14).Gap(8).Radius(8).AlignItems(ui.Start).
			Background(marginColor(t)).Children(func() {
			ui.Icon(c, icons.Get("info")).FontSize(14).TextColor(t.TextMuted).Shrink(0).Margin(1, 0, 0, 0)
			ui.Text(c, trf("已关闭。阅读器里不再出现双语入口，不会自动翻译，也不会发任何请求。已存的 %d 篇译文还在，打开后原样显示。", st.Docs)).
				FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).Grow(1).Shrink(1)
		})
		return
	}

	a.settingsCap(c, tr("怎么翻"), nil)
	a.settingsCard(c, func() {
		a.settingsRow(c, tr("语言"), tr("原文已经是译文语言的段落直接跳过"), func() {
			targets := langtr.Targets()
			to := make([]string, len(targets))
			from := []string{tr("自动检测")}
			for i, tg := range targets {
				to[i] = tr(tg.Name)
				from = append(from, to[i])
			}
			if s.fromChoice == "" {
				s.fromChoice = from[0]
				if v := a.biPref(prefBiFrom, "auto"); v != "auto" && v != "" {
					s.fromChoice = tr(langtr.TargetName(v))
				}
			}
			if s.toChoice == "" {
				s.toChoice = tr(langtr.TargetName(a.biTarget()))
			}
			if marginSelect(c.Key("bi.from"), &s.fromChoice, from).FontSize(settingsRowLabel).Width(116).Label(tr("原文语言")).Changed() {
				v := "auto"
				if s.fromChoice != from[0] {
					v = trTargetFromName(s.fromChoice)
				}
				a.setBiPref(prefBiFrom, v)
			}
			ui.Icon(c, icons.Get("arrow-left-right")).FontSize(13).TextColor(t.TextMuted)
			if marginSelect(c.Key("bi.to"), &s.toChoice, to).FontSize(settingsRowLabel).Width(116).Label(tr("译文语言")).Changed() {
				a.setBiPref(prefBiTo, trTargetFromName(s.toChoice))
			}
		})
		a.settingsRowSep(c)
		a.settingsRow(c, tr("模型"), tr("用「AI 问答」里配好的模型服务，不用再填一遍密钥"), func() { a.biModelChip(c) })
		a.settingsRowSep(c)
		a.settingsRow(c, tr("同时发几段"), tr("越多越快。看到很多 429 就调低"), func() {
			if v, ok := biStepper(c, "bi.conc", a.biConcurrency(), 1, 8, tr("同时发几段")); ok {
				a.setBiPref(prefBiConcurrency, strconv.Itoa(v))
			}
		})
	})

	a.settingsCap(c, tr("翻哪些"), nil)
	a.settingsCard(c, func() {
		boolRow := func(key, pref, label, desc string, def bool) {
			v := a.biBool(pref, def)
			if a.settingsSwitchRow(c, key, label, desc, &v) {
				a.setBoolPref(pref, v)
			}
		}
		boolRow("bi.refs", prefBiSkipRefs, tr("跳过参考文献"), tr("认出 References、参考文献这一节就停，省额度"), true)
		a.settingsRowSep(c)
		boolRow("bi.tables", prefBiWholeTables, tr("表格和目录整块翻"), tr("一张表、一页目录合成一张卡片。比逐行翻贵一些"), true)
		a.settingsRowSep(c)
		boolRow("bi.auto", prefBiAutostart, tr("进入阅读模式就开始翻"), tr("翻过的直接显示，只补没翻的段落"), true)
	})

	a.settingsCap(c, tr("译文样子"), func() {
		b := ui.ButtonBase(c.Key("bi.reset-look")).Padding(2, 6).Radius(5).Label(tr("恢复默认"))
		if b.Hovered() {
			b.Background(t.SurfaceHover)
		}
		b.Children(func() { ui.Text(c, tr("恢复默认")).FontSize(12).TextColor(t.Accent) })
		if b.Clicked() {
			for _, k := range []string{prefBiStyle, prefBiColor, prefBiFont, prefBiFontSize, prefBiLine} {
				a.setBiPref(k, "")
			}
			s.fontChoice = ""
		}
	})
	a.settingsCard(c, func() {
		a.settingsRow(c, tr("怎么和原文区分"), "", func() {
			idx := 1
			for i, v := range biStyles {
				if v == a.biStyle() {
					idx = i
				}
			}
			labels := make([]string, len(biStyleNames))
			for i, n := range biStyleNames {
				labels[i] = tr(n)
			}
			if ui.Segmented(c.Key("bi.style"), &idx, labels...).FontSize(settingsRowLabel).Background(marginColor(t)).Label(tr("怎么和原文区分")).Changed() {
				a.setBiPref(prefBiStyle, biStyles[idx])
			}
		})
		a.settingsRowSep(c)
		a.settingsRow(c, tr("颜色"), tr("朱砂留给你自己的批注，这里不提供"), func() {
			cur := a.biInk().key
			for _, k := range biInks {
				col := ui.Hex(k.hex)
				b := ui.ButtonBase(c.Key("bi.ink-"+k.key)).Size(22, 22).Radius(11).AlignItems(ui.Center).Justify(ui.Center).Label(tr(k.name)).Tooltip(tr(k.name))
				if k.key == cur {
					b.Border(2, col.Alpha(0.35))
				}
				b.Children(func() { ui.Box(c).Size(14, 14).Radius(7).Background(col) })
				if b.Clicked() {
					a.setBiPref(prefBiColor, k.key)
				}
			}
		})
		a.settingsRowSep(c)
		a.settingsRow(c, tr("字体和字号"), "", func() {
			fonts := []string{tr("宋体"), tr("黑体")}
			if s.fontChoice == "" {
				s.fontChoice = fonts[0]
				if !a.biSerif() {
					s.fontChoice = fonts[1]
				}
			}
			if marginSelect(c.Key("bi.font"), &s.fontChoice, fonts).FontSize(settingsRowLabel).Width(88).Label(tr("译文字体")).Changed() {
				v := "serif"
				if s.fontChoice == fonts[1] {
					v = "sans"
				}
				a.setBiPref(prefBiFont, v)
			}
			if v, ok := biStepper(c, "bi.size", int(a.biFontSize()), biFontSizeMin, biFontSizeMax, tr("译文字号")); ok {
				a.setBiPref(prefBiFontSize, strconv.Itoa(v))
			}
		})
		a.settingsRowSep(c)
		a.settingsRow(c, tr("行距"), "", func() {
			idx := a.biLineMode()
			labels := make([]string, len(biLineNames))
			for i, n := range biLineNames {
				labels[i] = tr(n)
			}
			if ui.Segmented(c.Key("bi.line"), &idx, labels...).FontSize(settingsRowLabel).Background(marginColor(t)).Label(tr("行距")).Changed() {
				a.setBiPref(prefBiLine, strconv.Itoa(idx))
			}
		})
		a.settingsRowSep(c)
		a.settingsStackRow(c, tr("预览"), "", func() { a.biPreview(c) })
	})

	a.settingsCap(c, tr("更多"), nil)
	a.settingsCard(c, func() {
		custom := strings.TrimSpace(a.biPref(prefBiPrompt, "")) != ""
		desc := tr("正在用内置的学术翻译提示词")
		if custom {
			desc = tr("正在用你改过的提示词")
		}
		a.settingsRow(c, tr("翻译提示词"), desc, func() {
			if !s.promptOpen && ui.Button(c.Key("bi.prompt-edit"), tr("编辑…")).Clicked() {
				s.promptOpen = true
				s.promptText = a.biPref(prefBiPrompt, "")
				if strings.TrimSpace(s.promptText) == "" {
					s.promptText = bilingual.DefaultPrompt
				}
			}
		})
		if s.promptOpen {
			ui.Column(c).FillWidth().Gap(8).Padding(0, 14, 12, 14).Children(func() {
				ui.TextArea(c.Key("bi.prompt"), &s.promptText).Lines(6, 14).FontSize(12.5).FillWidth().Label(tr("翻译提示词"))
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, tr("{from} 和 {to} 会换成原文和译文语言")).FontSize(11.5).TextColor(t.TextMuted).Grow(1).Shrink(1)
					if ui.Button(c.Key("bi.prompt-default"), tr("恢复内置")).Clicked() {
						s.promptText = bilingual.DefaultPrompt
					}
					if ui.Button(c.Key("bi.prompt-cancel"), tr("取消")).Clicked() {
						s.promptOpen = false
					}
					if ui.Button(c.Key("bi.prompt-save"), tr("保存")).Clicked() {
						v := strings.TrimSpace(s.promptText)
						if v == strings.TrimSpace(bilingual.DefaultPrompt) {
							v = ""
						}
						a.setBiPref(prefBiPrompt, v)
						s.promptOpen = false
					}
				})
			})
		}
		a.settingsRowSep(c)
		st := a.biStats()
		a.settingsRow(c, tr("已存的译文"), trf("%d 篇 · %s，存在 Gotero 数据目录里，同步下载附件时不会被冲掉", st.Docs, biSizeText(st.Bytes)), func() {
			if s.clearConfirm {
				if ui.Button(c.Key("bi.clear-cancel"), tr("取消")).Clicked() {
					s.clearConfirm = false
				}
				b := ui.ButtonBase(c.Key("bi.clear-go")).Height(28).Padding(0, 10).Radius(6).Background(t.Danger).AlignItems(ui.Center).Label(tr("确认清空"))
				b.Children(func() { ui.Text(c, tr("确认清空")).FontSize(12.5).FontWeight(500).TextColor(ui.RGB(255, 255, 255)) })
				if b.Clicked() {
					a.biResetJobs()
					if err := a.biStore().Clear(); err != nil {
						a.setStatus(err.Error())
					}
					s.clearConfirm = false
					s.statsAt = time.Time{}
				}
				return
			}
			if ui.Button(c.Key("bi.open-dir"), tr("打开文件夹")).Clicked() {
				dir := a.biStore().Dir
				_ = os.MkdirAll(dir, 0o755)
				open := mygo.Shell.OpenPath
				if a.openPath != nil {
					open = a.openPath
				}
				if err := open(dir); err != nil {
					a.setStatus(err.Error())
				}
			}
			if ui.Button(c.Key("bi.clear"), tr("清空…")).Disabled(st.Docs == 0).Clicked() {
				s.clearConfirm = true
			}
		})
		if s.clearConfirm {
			ui.Text(c, tr("清空后已存的译文全部删掉，改过的段落也一样，下次打开要重新翻。")).FontSize(12).TextColor(t.Danger).Padding(0, 14, 12, 14)
		}
	})
}

func (a *App) biModelChip(c *ui.Context) {
	t := c.Theme()
	s := &a.bi
	p, model, ok := a.biResolve()
	if !ok {
		if ui.Button(c.Key("bi.model-setup"), tr("去配置模型")).Clicked() {
			a.openAISettings()
		}
		return
	}
	b := ui.ButtonBase(c.Key("bi.model")).Height(28).Padding(0, 8, 0, 7).Radius(6).Gap(6).AlignItems(ui.Center).Border(1, t.Border).Label(tr("换模型")).MaxWidth(220)
	if s.pickOpen {
		b.Background(t.SurfacePressed)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		aiicons.Show(c, aiicons.For(p.ID, p.BaseURL, model), 14)
		ui.Text(c, model).FontSize(12.5).FontWeight(500).SingleLine().Shrink(1)
		ui.Icon(c, icons.Get("chevron-down")).FontSize(11).TextColor(t.TextMuted).Shrink(0)
	})
	if b.Clicked() {
		s.pickOpen = !s.pickOpen
		s.pickQ = ""
	}
	env := aiPickEnv{
		key:       "bi",
		open:      &s.pickOpen,
		q:         &s.pickQ,
		rail:      &s.pickRail,
		providers: a.aiProviders(),
		favs:      aiFavoritesIn(a.biPref),
		toggleFav: func(sel string) {
			if a.st != nil {
				aiToggleFavoriteIn(a.st.Pref, a.st.SetPref, sel)
			}
		},
		pick: func(provider, m string) {
			a.setBiPref(prefBiModel, aichat.Selection(provider, m))
			s.pickOpen = false
		},
		manage: a.openAISettings,
		wake:   a.invalidate,
	}
	ui.PopoverBase(c, b, &s.pickOpen, func(panel ui.Element) {
		panel.Width(352).Background(t.Surface).Border(1, t.Border).Radius(11).Clip().
			Shadow(0, 10, 28, 0, ui.RGBA(17, 19, 24, 36)).
			Children(func() { aiPickerPanel(c, env, p.ID, model) })
	})
}

func (a *App) biPreview(c *ui.Context) {
	t := c.Theme()
	ink := ui.Hex(a.biInk().hex)
	if lumaColor(t.Background) < 128 {
		ink = ink.Mix(ui.RGB(255, 255, 255), 0.62)
	}
	ui.Column(c).FillWidth().Gap(8).Padding(14, 16).Radius(8).Background(t.Background).Border(1, t.Border).Children(func() {
		ui.Text(c, "Attention mechanisms have become an integral part of compelling sequence modeling and transduction models in various tasks.").
			Font(flowSerif).FontSize(15).LineHeight(1.6)
		el := ui.Column(c).FillWidth()
		biApplyStyle(el, a.biStyle(), ink, false, false)
		el.Children(func() {
			tx := ui.Text(c, tr("注意力机制已经成为各类任务中序列建模和转导模型不可或缺的一部分。")).
				FontSize(a.biFontSize()).LineHeight(biLineHeights[a.biLineMode()]).TextColor(ink)
			if a.biSerif() {
				tx.Font(flowSerif)
			}
		})
	})
}
