package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/bilingual"
	"gotero/internal/icons"
	"gotero/internal/langtr"
)

type biSettingsState struct {
	rev          *ui.Signal[int]
	promptOpen   *ui.Signal[bool]
	promptText   *ui.Signal[string]
	clearConfirm *ui.Signal[bool]
	stats        bilingual.Stats
	statsAt      time.Time
}

func (a *App) biSig() *biSettingsState {
	h := a.hostApp()
	if h == nil {
		h = a
	}
	if h.bi.rev == nil {
		h.bi.rev = ui.NewSignal(0)
		h.bi.promptOpen = ui.NewSignal(false)
		h.bi.promptText = ui.NewSignal("")
		h.bi.clearConfirm = ui.NewSignal(false)
	}
	return &h.bi
}

func (a *App) biRev() *ui.Signal[int] { return a.biSig().rev }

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
	st := &a.bi
	if st.statsAt.IsZero() || time.Since(st.statsAt) > 3*time.Second {
		st.stats = a.biStore().Stats()
		st.statsAt = time.Now()
	}
	return st.stats
}

func (a *App) biResetJobs() {
	for _, t := range a.allTabs() {
		if t != nil && t.bi != nil && t.bi.job != nil {
			t.bi.job.Close()
			t.bi.job = nil
			t.bi.jobSig = ""
			t.bi.prefSig = ""
		}
	}
	bumpRev(a.biRev())
}

func (a *App) setBiPref(key, v string) {
	if a.st == nil {
		return
	}
	_ = a.st.SetPref(key, v)
	a.prefsChanged()
}

func biStepper(v, lo, hi int, label string, set func(int)) {
	btn := func(icon string, disabled bool, next int) {
		b := ui.ButtonBase().Label(label).Disabled(disabled).
			Style(s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center))
		if !disabled {
			b.Style(hoverFade(s.Background(s.Palette.SurfaceHover))).OnClick(func() { set(next) })
		}
		b.Children(func() {
			ic := ui.Icon(icons.Get(icon)).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
			if disabled {
				ic.Style(s.TextColor(s.Palette.TextMuted), s.Opacity(0.5))
			}
		})
	}
	ui.Row().Label(label).Style(s.Gap(spaceTight), s.Padding(spaceHair), s.Radius(7), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center)).Children(func() {
		btn("minus", v <= lo, v-1)
		ui.Text(strconv.Itoa(v)).Style(s.FontSize(13), s.FontWeight(500), s.Width(26), s.TextAlign(s.Center))
		btn("plus", v >= hi, v+1)
	})
}

func (a *App) biOffNote() string {
	if st := a.biStats(); st.Docs > 0 {
		return trf("开启后，阅读器工具栏会多出「双语」与导出双语 PDF 入口，右键菜单里也会出现「PDF 全文翻译」。已存的 %d 篇译文还在，打开后原样显示。", st.Docs)
	}
	return tr("开启后，阅读器工具栏会多出「双语」与导出双语 PDF 入口，右键菜单里也会出现「PDF 全文翻译」。关着的时候不会自动翻译，也不会发任何请求。")
}

func (a *App) settingsBilingual() {
	if !a.biEnabled() {
		return
	}
	c := ui.Current()
	segmented := []s.Attr{s.FontSize(settingsRowLabel), s.Background(func() s.Color { return marginColor(c.Theme()) })}

	a.settingsCap(tr("怎么翻"), nil)
	a.settingsCard(func() {
		a.settingsRow(tr("语言"), tr("原文已经是译文语言的段落直接跳过"), func() {
			targets := langtr.Targets()
			to := make([]string, len(targets))
			from := []string{tr("自动检测")}
			for i, tg := range targets {
				to[i] = tr(tg.Name)
				from = append(from, to[i])
			}
			current := from[0]
			if v := a.biPref(prefBiFrom, "auto"); v != "auto" && v != "" {
				current = tr(langtr.TargetName(v))
			}
			fromSig := ui.NewSignal(current)
			marginSelect(fromSig, from).Label(tr("原文语言")).OnChange(func() {
				v := "auto"
				if fromSig.Peek() != from[0] {
					v = trTargetFromName(fromSig.Peek())
				}
				a.setBiPref(prefBiFrom, v)
			}).Style(s.FontSize(settingsRowLabel), s.Width(116))
			ui.Icon(icons.Get("arrow-left-right")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
			toSig := ui.NewSignal(tr(langtr.TargetName(a.biTarget())))
			marginSelect(toSig, to).Label(tr("译文语言")).OnChange(func() {
				a.setBiPref(prefBiTo, trTargetFromName(toSig.Peek()))
			}).Style(s.FontSize(settingsRowLabel), s.Width(116))
		})
		a.settingsRowSep()
		a.settingsRow(tr("模型"), tr("用「AI 问答」里配好的模型服务，不用再填一遍密钥"), a.biModelChip)
		a.settingsRowSep()
		a.settingsRow(tr("同时发几段"), tr("越多越快。看到很多 429 就调低"), func() {
			biStepper(a.biConcurrency(), 1, biConcurrencyMax, tr("同时发几段"), func(v int) {
				a.setBiPref(prefBiConcurrency, strconv.Itoa(v))
			})
		})
	})

	a.settingsCap(tr("翻哪些"), nil)
	a.settingsCard(func() {
		boolRow := func(pref, label, desc string) {
			a.settingsPrefSwitch(label, desc, a.biBool(pref, true), func(on bool) {
				a.setBoolPref(pref, on)
				a.prefsChanged()
			})
		}
		boolRow(prefBiSkipRefs, tr("跳过参考文献"), tr("认出 References、参考文献这一节就停，省额度"))
		a.settingsRowSep()
		boolRow(prefBiWholeTables, tr("表格和目录整块翻"), tr("一张表、一页目录合成一张卡片。比逐行翻贵一些"))
		a.settingsRowSep()
		boolRow(prefBiAutostart, tr("进入阅读模式就开始翻"), tr("翻过的直接显示，只补没翻的段落"))
	})

	a.settingsCap(tr("译文样子"), func() {
		ui.ButtonBase().Label(tr("恢复默认")).
			Style(s.Padding(spaceHair, spaceGroup), s.Radius(5), hoverFade(s.Background(s.Palette.SurfaceHover))).
			OnClick(func() {
				for _, k := range []string{prefBiStyle, prefBiColor, prefBiFont, prefBiFontSize, prefBiLine} {
					a.setBiPref(k, "")
				}
			}).Children(func() { ui.Text(tr("恢复默认")).Style(s.FontSize(12), s.TextColor(s.Palette.Accent)) })
	})
	a.settingsCard(func() {
		a.settingsRow(tr("怎么和原文区分"), "", func() {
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
			sel := ui.NewSignal(idx)
			ui.Segmented(sel, labels...).Label(tr("怎么和原文区分")).OnChange(func() {
				a.setBiPref(prefBiStyle, biStyles[sel.Peek()])
			}).Style(segmented...)
		})
		a.settingsRowSep()
		a.settingsRow(tr("颜色"), tr("朱砂留给你自己的批注，这里不提供"), func() {
			cur := a.biInk().key
			for _, k := range biInks {
				col := s.Hex(k.hex)
				b := ui.ButtonBase().Label(tr(k.name)).Tooltip(tr(k.name)).
					Style(s.Width(22), s.Height(22), s.Radius(11), s.Align(s.Center), s.Justify(s.Center))
				if k.key == cur {
					b.Style(s.BorderWidth(2), s.BorderColor(col.Alpha(0.35)))
				}
				b.OnClick(func() { a.setBiPref(prefBiColor, k.key) })
				b.Children(func() { ui.Box().Style(s.Width(14), s.Height(14), s.Radius(7), s.Background(col)) })
			}
		})
		a.settingsRowSep()
		a.settingsRow(tr("字体和字号"), "", func() {
			fonts := []string{tr("宋体"), tr("黑体")}
			current := fonts[0]
			if !a.biSerif() {
				current = fonts[1]
			}
			font := ui.NewSignal(current)
			marginSelect(font, fonts).Label(tr("译文字体")).OnChange(func() {
				v := "serif"
				if font.Peek() == fonts[1] {
					v = "sans"
				}
				a.setBiPref(prefBiFont, v)
			}).Style(s.FontSize(settingsRowLabel), s.Width(88))
			biStepper(int(a.biFontSize()), biFontSizeMin, biFontSizeMax, tr("译文字号"), func(v int) {
				a.setBiPref(prefBiFontSize, strconv.Itoa(v))
			})
		})
		a.settingsRowSep()
		a.settingsRow(tr("行距"), "", func() {
			labels := make([]string, len(biLineNames))
			for i, n := range biLineNames {
				labels[i] = tr(n)
			}
			sel := ui.NewSignal(a.biLineMode())
			ui.Segmented(sel, labels...).Label(tr("行距")).OnChange(func() {
				a.setBiPref(prefBiLine, strconv.Itoa(sel.Peek()))
			}).Style(segmented...)
		})
		a.settingsRowSep()
		a.settingsStackRow(tr("预览"), "", a.biPreview)
	})

	a.settingsPDF2ZHLayoutCard()
	a.settingsPDF2ZHExportCard()

	g := a.biSig()
	a.settingsCap(tr("更多"), nil)
	a.settingsCard(func() {
		desc := tr("正在用内置的学术翻译提示词")
		if strings.TrimSpace(a.biPref(prefBiPrompt, "")) != "" {
			desc = tr("正在用你改过的提示词")
		}
		a.settingsRow(tr("翻译提示词"), desc, func() {
			ui.Show(func() bool { return !g.promptOpen.Get() }, func() {
				ui.Button(tr("编辑…")).OnClick(func() {
					text := a.biPref(prefBiPrompt, "")
					if strings.TrimSpace(text) == "" {
						text = bilingual.DefaultPrompt
					}
					g.promptText.Set(text)
					g.promptOpen.Set(true)
				})
			})
		})
		ui.Show(g.promptOpen.Get, func() { a.biPromptEditor() })
		a.settingsRowSep()
		st := a.biStats()
		a.settingsRow(tr("已存的译文"), trf("%d 篇 · %s，存在 Gotero 数据目录里，同步下载附件时不会被冲掉", st.Docs, biSizeText(st.Bytes)), func() {
			ui.Show(g.clearConfirm.Get, a.biClearConfirm, func() {
				ui.Button(tr("打开文件夹")).OnClick(func() {
					dir := a.biStore().Dir
					_ = os.MkdirAll(dir, 0o755)
					open := mygo.Shell.OpenPath
					if a.openPath != nil {
						open = a.openPath
					}
					if err := open(dir); err != nil {
						a.setStatus(err.Error())
					}
				})
				ui.Button(tr("清空…")).Disabled(st.Docs == 0).OnClick(func() { g.clearConfirm.Set(true) })
			})
		})
		ui.Show(g.clearConfirm.Get, func() {
			ui.Text(tr("清空后已存的译文全部删掉，改过的段落也一样，下次打开要重新翻。")).
				Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Padding(0, spaceInset, spacePair, spaceInset))
		})
	})
}

func (a *App) biPromptEditor() {
	g := a.biSig()
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(0, spaceInset, spacePair, spaceInset)).Children(func() {
		ui.TextArea(g.promptText).Lines(6, 14).Label(tr("翻译提示词")).Style(s.FontSize(12.5), s.Width(s.Fill))
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Text(tr("{from} 和 {to} 会换成原文和译文语言")).
				Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1))
			ui.Button(tr("恢复内置")).OnClick(func() { g.promptText.Set(bilingual.DefaultPrompt) })
			ui.Button(tr("取消")).OnClick(func() { g.promptOpen.Set(false) })
			ui.Button(tr("保存")).OnClick(func() {
				v := strings.TrimSpace(g.promptText.Peek())
				if v == strings.TrimSpace(bilingual.DefaultPrompt) {
					v = ""
				}
				g.promptOpen.Set(false)
				a.setBiPref(prefBiPrompt, v)
			})
		})
	})
}

func (a *App) biClearConfirm() {
	g := a.biSig()
	ui.Button(tr("取消")).OnClick(func() { g.clearConfirm.Set(false) })
	ui.ButtonBase().Label(tr("确认清空")).
		Style(s.Height(28), s.Padding(0, spaceGroup), s.Radius(6), s.Background(s.Palette.Danger), s.Align(s.Center)).
		OnClick(func() {
			a.biResetJobs()
			if err := a.biStore().Clear(); err != nil {
				a.setStatus(err.Error())
			}
			a.clearSharedTrCache()
			g.statsAt = time.Time{}
			g.clearConfirm.Set(false)
			a.prefsChanged()
		}).
		Children(func() {
			ui.Text(tr("确认清空")).Style(s.FontSize(12.5), s.FontWeight(500), s.TextColor(s.RGB(255, 255, 255)))
		})
}

func (a *App) biModelChip() {
	p, model, ok := a.biResolve()
	if !ok {
		ui.Button(tr("去配置模型")).OnClick(a.openAISettings)
		return
	}
	var labels []string
	sels := map[string]string{}
	current := ""
	for _, pv := range a.aiProviders() {
		if !pv.Usable() {
			continue
		}
		for _, m := range pv.Models {
			label := pv.Name + " · " + m
			labels = append(labels, label)
			sels[label] = aichat.Selection(pv.ID, m)
			if pv.ID == p.ID && m == model {
				current = label
			}
		}
	}
	choice := ui.NewSignal(current)
	aiicons.Show(aiicons.For(p.ID, p.BaseURL, model), 14)
	marginSelect(choice, labels).Label(tr("换模型")).OnChange(func() {
		if sel := sels[choice.Peek()]; sel != "" {
			a.setBiPref(prefBiModel, sel)
		}
	}).Style(s.MaxWidth(240))
}

func (a *App) biPreview() {
	c := ui.Current()
	ink := s.Hex(a.biInk().hex)
	if themeSnap(c).Dark {
		ink = ink.Mix(s.RGB(255, 255, 255), 0.62)
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Padding(spaceInset, spaceInset), s.Radius(8), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text("Attention mechanisms have become an integral part of compelling sequence modeling and transduction models in various tasks.").
			Style(s.Font(flowSerif), s.FontSize(15), s.LineHeight(1.6))
		el := ui.Column().Style(s.Width(s.Fill))
		biApplyStyle(el, a.biStyle(), ink, false, false)
		el.Children(func() {
			tx := ui.Text(tr("注意力机制已经成为各类任务中序列建模和转导模型不可或缺的一部分。")).
				Style(s.FontSize(a.biFontSize()), s.LineHeight(biLineHeights[a.biLineMode()]), s.TextColor(ink))
			if a.biSerif() {
				tx.Style(s.Font(flowSerif))
			}
		})
	})
}
