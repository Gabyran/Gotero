package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/termbase"
)

const prefTermIgnoreAccent = "termbase.ignoreAccent"

type termbaseState struct {
	loaded     bool
	dirty      bool
	list       []termbase.Term
	query      string
	msg        string
	msgErr     bool
	addSrc     string
	addDst     string
	addPair    string
	addPairSet bool
	creating   bool
	editID     int64
	focusCol   string
	pairPopID  int64
	pairPop    bool
	newPairPop bool
}

type termCardMatch struct {
	Src       string
	Dst       string
	DstRanges [][2]int
}

func (a *App) termIgnoreAccent() bool {
	return prefBool(a.st.Pref(prefTermIgnoreAccent, ""), false)
}

func (a *App) termOptions() termbase.Options {
	return termbase.Options{IgnoreAccent: a.termIgnoreAccent()}
}

func (a *App) termsLoad() []termbase.Term {
	if a.terms.loaded {
		return a.terms.list
	}
	a.reloadTerms()
	return a.terms.list
}

func (a *App) reloadTerms() {
	if a.st == nil {
		return
	}
	list, err := a.st.Terms()
	if err != nil {
		a.terms.msg = err.Error()
		return
	}
	a.terms.list = list
	a.terms.loaded = true
}

func (a *App) termHits(text, from, to string) []termbase.Hit {
	list := a.termsLoad()
	if len(list) == 0 || strings.TrimSpace(text) == "" {
		return nil
	}
	use := make([]termbase.Term, 0, len(list))
	for _, t := range list {
		if strings.TrimSpace(t.Src) == "" || strings.TrimSpace(t.Dst) == "" {
			continue
		}
		if termbase.PairMatches(t.Pair, from, to) {
			use = append(use, t)
		}
	}
	if len(use) == 0 {
		return nil
	}
	return termbase.Find(text, use, a.termOptions())
}

func (a *App) termHitsForTarget(text, to string) []termbase.Hit {
	list := a.termsLoad()
	if len(list) == 0 || strings.TrimSpace(text) == "" {
		return nil
	}
	use := make([]termbase.Term, 0, len(list))
	for _, t := range list {
		if strings.TrimSpace(t.Src) == "" || strings.TrimSpace(t.Dst) == "" {
			continue
		}
		_, pt := termbase.SplitPair(t.Pair)
		if termbase.SideMatches(pt, to) {
			use = append(use, t)
		}
	}
	if len(use) == 0 {
		return nil
	}
	return termbase.Find(text, use, a.termOptions())
}

func (a *App) cardTerms(src, dst, from, to string) []termCardMatch {
	hits := a.termHits(src, from, to)
	if len(hits) == 0 {
		return nil
	}
	rs := []rune(src)
	var out []termCardMatch
	seen := map[string]int{}
	for _, h := range hits {
		if h.Start < 0 || h.End > len(rs) || h.Start >= h.End {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(h.Term.Dst))
		if _, ok := seen[key]; ok {
			continue
		}
		m := termCardMatch{Src: string(rs[h.Start:h.End]), Dst: h.Term.Dst}
		if strings.TrimSpace(dst) != "" {
			dh := termbase.Find(dst, []termbase.Term{{Src: h.Term.Dst, Dst: h.Term.Dst}}, a.termOptions())
			for _, d := range dh {
				m.DstRanges = append(m.DstRanges, [2]int{d.Start, d.End})
			}
		}
		seen[key] = len(out)
		out = append(out, m)
	}
	return out
}

func termHighlightSpans(text string, matches []termCardMatch, bg, fg ui.Color, size float32) []ui.Span {
	if len(matches) == 0 {
		return []ui.Span{{Text: text, Size: size}}
	}
	rs := []rune(text)
	in := func(i int) bool {
		for _, m := range matches {
			for _, r := range m.DstRanges {
				if i >= r[0] && i < r[1] {
					return true
				}
			}
		}
		return false
	}
	var spans []ui.Span
	start := 0
	cur := false
	flush := func(end int, hi bool) {
		if end <= start {
			return
		}
		sp := ui.Span{Text: string(rs[start:end]), Size: size}
		if hi {
			sp.Background = bg
			sp.Color = fg
			sp.Radius = 3
		}
		spans = append(spans, sp)
	}
	for i := 0; i < len(rs); i++ {
		hi := in(i)
		if i == 0 {
			cur = hi
			continue
		}
		if hi != cur {
			flush(i, cur)
			start, cur = i, hi
		}
	}
	flush(len(rs), cur)
	return spans
}

func (a *App) trTranslateCards(ctx context.Context, text string, next bool) (trResult, error) {
	hits := a.termHitsForTarget(text, a.trTarget())
	if len(hits) == 0 {
		return a.trTranslate(ctx, text, next)
	}
	plan := termbase.NewPlan(text, hits)
	res, err := a.trTranslate(ctx, plan.Text, next)
	if err != nil {
		return res, err
	}
	if out, ok := plan.Restore(res.Text); ok {
		res.Text = out
		return res, nil
	}
	return a.trTranslate(ctx, text, false)
}

var termCommonPairs = []string{"es→zh", "en→zh", "fr→zh", "de→zh", "ja→zh"}

func (a *App) termEffectiveNewPair(list []termbase.Term) string {
	if a.terms.addPairSet {
		return strings.TrimSpace(a.terms.addPair)
	}
	if len(list) > 0 {
		return strings.TrimSpace(list[len(list)-1].Pair)
	}
	return ""
}

func (a *App) termPairLabel(pair string) string {
	p := strings.TrimSpace(pair)
	if p == "" {
		return tr("不限")
	}
	return p
}

func (a *App) termQuietButton(c *ui.Context, key, label string, disabled bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Padding(5, 9).Radius(6).Label(label)
	fg := t.TextMuted
	if disabled {
		b.Disabled(true)
		fg = colorMix(t.TextMuted, t.Surface, 0.5)
	} else if b.Pressed() {
		b.Background(t.SurfacePressed)
		fg = t.Text
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
		fg = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(settingsRowLabel).TextColor(fg)
	})
	return b
}

func (a *App) termPairPillView(c *ui.Context, label string) {
	t := c.Theme()
	ui.Box(c).Background(t.SurfacePressed).Radius(5).Padding(2, 6).Children(func() {
		ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
	})
}

func (a *App) termPairButton(c *ui.Context, key, accessLabel, pair string) ui.Element {
	t := c.Theme()
	shown := a.termPairLabel(pair)
	b := ui.ButtonBase(c.Key(key)).Background(t.SurfacePressed).Radius(5).Padding(2, 6).Label(accessLabel)
	if b.Hovered() {
		b.Background(colorMix(t.SurfacePressed, t.Text, 0.08))
	}
	b.Children(func() {
		ui.Text(c, shown).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
	})
	return b
}

func (a *App) termPairPopoverContent(c *ui.Context, keyPrefix string, pair *string, open *bool, onChanged func()) {
	t := c.Theme()
	ui.Column(c).Width(196).Gap(8).Padding(10).Children(func() {
		ui.Text(c, tr("语言对")).FontSize(12).FontWeight(600).TextColor(t.TextMuted)
		inp := ui.TextInput(c.Key(keyPrefix+".input"), pair).Width(176).Label(tr("语言对输入")).Placeholder("es→zh")
		inp.AutoFocus(ui.FocusOptions{PreventScroll: true})
		if inp.Changed() {
			onChanged()
		}
		if inp.Submitted() {
			*open = false
		}
		ui.Row(c).Gap(6).Wrap().Children(func() {
			for _, p := range termCommonPairs {
				cp := p
				on := strings.EqualFold(strings.TrimSpace(*pair), cp)
				chip := ui.ButtonBase(c.Key(keyPrefix+".chip."+cp)).Padding(3, 8).Radius(6).Border(1, t.Border).Label(cp)
				if on {
					chip.Background(colorMix(t.Surface, t.Accent, 0.12)).BorderColor(t.Accent)
				} else if chip.Hovered() {
					chip.Background(t.SurfaceHover)
				} else {
					chip.Background(t.Surface)
				}
				fg := t.Text
				if on {
					fg = t.Accent
				}
				chip.Children(func() {
					ui.Text(c, cp).FontSize(12).TextColor(fg)
				})
				if chip.Clicked() {
					*pair = cp
					onChanged()
					*open = false
				}
			}
			anyOn := strings.TrimSpace(*pair) == ""
			anyChip := ui.ButtonBase(c.Key(keyPrefix+".chip.any")).Padding(3, 8).Radius(6).Border(1, t.Border).Label(tr("不限"))
			if anyOn {
				anyChip.Background(colorMix(t.Surface, t.Accent, 0.12)).BorderColor(t.Accent)
			} else if anyChip.Hovered() {
				anyChip.Background(t.SurfaceHover)
			} else {
				anyChip.Background(t.Surface)
			}
			anyFG := t.Text
			if anyOn {
				anyFG = t.Accent
			}
			anyChip.Children(func() {
				ui.Text(c, tr("不限")).FontSize(12).TextColor(anyFG)
			})
			if anyChip.Clicked() {
				*pair = ""
				onChanged()
				*open = false
			}
		})
	})
}

func (a *App) settingsTermsMatchingSection(c *ui.Context) {
	a.settingsCap(c, tr("匹配选项"), nil)
	a.settingsCard(c, func() {
		ignore := a.termIgnoreAccent()
		if a.settingsSwitchRow(c, "terms.ignoreAccent", tr("匹配时忽略重音符号"), tr("比如 hablabamos 也算命中 hablábamos"), &ignore) {
			a.setBoolPref(prefTermIgnoreAccent, ignore)
			a.reloadTerms()
		}
	})
}

func (a *App) settingsTerms(c *ui.Context) {
	t := c.Theme()
	if a.terms.dirty {
		a.terms.dirty = false
		a.terms.loaded = false
		a.reloadTerms()
	}
	a.settingsHead(c, tr("术语库"), tr("翻译时这些词固定用你定的译法，命中的会在译文卡片里标出来。"))
	list := a.termsLoad()

	if len(list) == 0 && !a.terms.creating {
		a.settingsCard(c, func() {
			ui.Column(c).AlignItems(ui.Center).Padding(34, 24, 28, 24).Children(func() {
				ui.Text(c, tr("还没有术语")).FontSize(15).FontWeight(500)
				ui.Box(c).Height(6)
				ui.Text(c, tr("记下一个词的固定译法，以后翻到它就不会译成别的说法。")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(400)
				ui.Box(c).Height(16)
				ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(8, 14).Radius(8).Border(1, t.Border).BorderStyle(ui.BorderDashed).Children(func() {
					ui.Text(c, "realismo mágico").FontSize(13)
					ui.Text(c, "→").FontSize(13).TextColor(t.TextMuted)
					ui.Text(c, tr("魔幻现实主义")).FontSize(13)
					a.termPairPillView(c, tr("es→zh"))
				})
				ui.Box(c).Height(18)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if ui.PrimaryButton(c.Key("terms.empty.add"), tr("添加第一条")).Clicked() {
						a.terms.creating = true
						a.terms.focusCol = "new-src"
					}
					if ui.Button(c.Key("terms.empty.import"), tr("从 CSV 导入…")).Clicked() {
						a.termImportCSV()
					}
				})
			})
		})
		ui.Text(c, tr("CSV 两列就够：原文、译法；第三列语言、第四列备注可以不填。")).FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
		if a.terms.msg != "" {
			msgColor := t.TextMuted
			if a.terms.msgErr {
				msgColor = t.Danger
			}
			ui.Text(c, a.terms.msg).FontSize(12).TextColor(msgColor).Padding(0, 2)
		}
		a.settingsTermsMatchingSection(c)
		return
	}

	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		if ui.SearchField(c.Key("terms.query"), &a.terms.query).Grow(1).MinWidth(0).Label(tr("搜索术语")).Placeholder(tr("搜原文、译法或备注")).Changed() {
			a.reloadTerms()
		}
		if a.termQuietButton(c, "terms.import", tr("导入 CSV…"), false).Clicked() {
			a.termImportCSV()
		}
		if a.termQuietButton(c, "terms.export", tr("导出 CSV…"), len(list) == 0).Clicked() {
			a.termExportCSV()
		}
	})

	a.settingsCap(c, tr("术语列表"), func() {
		ui.Text(c, trf("共 %d 条", len(list))).FontSize(12).TextColor(t.TextMuted)
	})

	q := strings.ToLower(strings.TrimSpace(a.terms.query))
	shown := 0
	a.settingsCard(c, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(0, 14).MinHeight(30).Background(marginColor(t)).Radius(9, 9, 0, 0).Children(func() {
			ui.Box(c).Grow(1.25).MinWidth(0).Children(func() {
				ui.Text(c, tr("原文")).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
			})
			ui.Box(c).Width(12).Shrink(0)
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, tr("译法")).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
			})
			ui.Box(c).Width(64).Shrink(0).Children(func() {
				ui.Text(c, tr("语言")).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
			})
			ui.Box(c).Width(100).Shrink(0).Children(func() {
				ui.Text(c, tr("备注")).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
			})
			ui.Box(c).Width(36).Shrink(0)
		})
		a.settingsRowSep(c)

		for i := range list {
			term := list[i]
			if q != "" {
				hay := strings.ToLower(term.Src + " " + term.Dst + " " + term.Note + " " + term.Pair)
				if !strings.Contains(hay, q) {
					continue
				}
			}
			shown++
			idx := i
			editing := a.terms.editID == term.ID

			row := ui.Row(c.Key(fmt.Sprintf("term-row:%d", term.ID))).AlignItems(ui.Center).Gap(10).Padding(4, 14).MinHeight(38)
			if editing {
				row.Background(colorMix(t.Surface, t.Accent, 0.05))
			}
			rowHovered := row.Hovered()
			row.Children(func() {
				tp := a.termAt(idx)
				if tp == nil {
					return
				}
				if editing {
					srcIn := ui.TextInput(c.Key(fmt.Sprintf("term-src:%d", tp.ID)), &tp.Src).Grow(1.25).MinWidth(0).Label(trf("第 %d 条术语的原文", idx+1))
					if a.terms.focusCol == "src" {
						srcIn.AutoFocus(ui.FocusOptions{PreventScroll: true})
						a.terms.focusCol = ""
					}
					if srcIn.Changed() {
						a.termSaveRow(idx)
					}
					if srcIn.Submitted() {
						a.terms.editID = 0
					}

					ui.Text(c, "→").FontSize(12).TextColor(t.TextMuted).Width(12).Shrink(0)

					dstIn := ui.TextInput(c.Key(fmt.Sprintf("term-dst:%d", tp.ID)), &tp.Dst).Grow(1).MinWidth(0).Label(trf("第 %d 条术语的译文", idx+1))
					if a.terms.focusCol == "dst" {
						dstIn.AutoFocus(ui.FocusOptions{PreventScroll: true})
						a.terms.focusCol = ""
					}
					if dstIn.Changed() {
						a.termSaveRow(idx)
					}
					if dstIn.Submitted() {
						a.terms.editID = 0
					}

					ui.Box(c).Width(64).Shrink(0).AlignItems(ui.Start).Children(func() {
						pb := a.termPairButton(c, fmt.Sprintf("term-pair:%d", tp.ID), trf("第 %d 条术语的语言对", idx+1), tp.Pair)
						if pb.Clicked() {
							if a.terms.pairPop && a.terms.pairPopID == tp.ID {
								a.terms.pairPop = false
							} else {
								a.terms.pairPopID = tp.ID
								a.terms.pairPop = true
							}
						}
						if a.terms.pairPop && a.terms.pairPopID == tp.ID {
							ui.Popover(c, pb, &a.terms.pairPop, func() {
								a.termPairPopoverContent(c, fmt.Sprintf("term-pair-pop:%d", tp.ID), &tp.Pair, &a.terms.pairPop, func() {
									a.termSaveRow(idx)
								})
							})
						}
					})

					noteIn := ui.TextInput(c.Key(fmt.Sprintf("term-note:%d", tp.ID)), &tp.Note).Width(100).Shrink(0).Label(trf("第 %d 条术语的备注", idx+1)).Placeholder(tr("备注"))
					if a.terms.focusCol == "note" {
						noteIn.AutoFocus(ui.FocusOptions{PreventScroll: true})
						a.terms.focusCol = ""
					}
					if noteIn.Changed() {
						a.termSaveRow(idx)
					}
					if noteIn.Submitted() {
						a.terms.editID = 0
					}
				} else {
					srcBtn := ui.ButtonBase(c.Key(fmt.Sprintf("term-view-src:%d", tp.ID))).Grow(1.25).MinWidth(0).Padding(4, 0).Justify(ui.Start).Label(trf("第 %d 条术语的原文", idx+1))
					srcBtn.Children(func() {
						ui.Text(c, tp.Src).FontSize(13).SingleLine()
					})
					if srcBtn.Clicked() {
						a.terms.editID = tp.ID
						a.terms.focusCol = "src"
						a.terms.pairPop = false
						a.terms.newPairPop = false
					}

					ui.Text(c, "→").FontSize(12).TextColor(t.TextMuted).Width(12).Shrink(0)

					dstBtn := ui.ButtonBase(c.Key(fmt.Sprintf("term-view-dst:%d", tp.ID))).Grow(1).MinWidth(0).Padding(4, 0).Justify(ui.Start).Label(trf("第 %d 条术语的译文", idx+1))
					dstBtn.Children(func() {
						ui.Text(c, tp.Dst).FontSize(13).SingleLine()
					})
					if dstBtn.Clicked() {
						a.terms.editID = tp.ID
						a.terms.focusCol = "dst"
						a.terms.pairPop = false
						a.terms.newPairPop = false
					}

					ui.Box(c).Width(64).Shrink(0).AlignItems(ui.Start).Children(func() {
						pb := a.termPairButton(c, fmt.Sprintf("term-pair:%d", tp.ID), trf("第 %d 条术语的语言对", idx+1), tp.Pair)
						if pb.Clicked() {
							a.terms.editID = tp.ID
							a.terms.pairPopID = tp.ID
							a.terms.pairPop = true
							a.terms.newPairPop = false
							a.terms.focusCol = ""
						}
					})

					noteBtn := ui.ButtonBase(c.Key(fmt.Sprintf("term-view-note:%d", tp.ID))).Width(100).Shrink(0).MinHeight(24).Padding(4, 0).Justify(ui.Start).Label(trf("第 %d 条术语的备注", idx+1))
					noteBtn.Children(func() {
						if tp.Note != "" {
							ui.Text(c, tp.Note).FontSize(12).TextColor(t.TextMuted).SingleLine()
						}
					})
					if noteBtn.Clicked() {
						a.terms.editID = tp.ID
						a.terms.focusCol = "note"
						a.terms.pairPop = false
						a.terms.newPairPop = false
					}
				}

				ui.Row(c).Width(36).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
					if editing || rowHovered {
						del := ui.ButtonBase(c.Key(fmt.Sprintf("term-del:%d", tp.ID))).Size(26, 26).Radius(6).Justify(ui.Center).AlignItems(ui.Center).Label(trf("删掉第 %d 条术语", idx+1)).Tooltip(tr("删掉这条"))
						if del.Hovered() {
							del.Background(t.SurfaceHover)
						}
						del.Children(func() {
							ui.Icon(c, icons.Get("trash-2")).FontSize(14).TextColor(t.Danger)
						})
						if del.Clicked() {
							if err := a.st.DeleteTerm(tp.ID); err != nil {
								a.terms.msg = err.Error()
								a.terms.msgErr = true
							} else {
								a.terms.msg = tr("已删除这条术语")
								a.terms.msgErr = false
								a.terms.dirty = true
								if a.terms.editID == tp.ID {
									a.terms.editID = 0
								}
							}
							a.termInvalidateSettings()
						}
					}
				})
			})
			a.settingsRowSep(c)
		}

		if len(list) > 0 && shown == 0 {
			ui.Row(c).AlignItems(ui.Center).Padding(10, 14).Children(func() {
				ui.Text(c, tr("没有匹配的术语")).FontSize(12.5).TextColor(t.TextMuted)
			})
			a.settingsRowSep(c)
		}

		newPair := a.termEffectiveNewPair(list)
		ui.Row(c).AlignItems(ui.Center).Gap(10).Padding(5, 14).MinHeight(38).Children(func() {
			newSrcIn := ui.TextInput(c.Key("terms.new.src"), &a.terms.addSrc).Grow(1.25).MinWidth(0).Label(tr("新术语原文")).Placeholder(tr("新原文"))
			if a.terms.focusCol == "new-src" {
				newSrcIn.AutoFocus(ui.FocusOptions{PreventScroll: true})
				a.terms.focusCol = ""
			}
			ui.Text(c, "→").FontSize(12).TextColor(t.TextMuted).Width(12).Shrink(0)
			newDstIn := ui.TextInput(c.Key("terms.new.dst"), &a.terms.addDst).Grow(1).MinWidth(0).Label(tr("新术语译文")).Placeholder(tr("固定译法"))
			if (newSrcIn.Submitted() || newDstIn.Submitted()) && strings.TrimSpace(a.terms.addSrc) != "" && strings.TrimSpace(a.terms.addDst) != "" {
				a.termAdd()
			}

			ui.Box(c).Width(64).Shrink(0).AlignItems(ui.Start).Children(func() {
				pb := a.termPairButton(c, "terms.new.pair", tr("新术语语言对"), newPair)
				if pb.Clicked() {
					if !a.terms.addPairSet {
						a.terms.addPair = newPair
					}
					a.terms.newPairPop = !a.terms.newPairPop
				}
				if a.terms.newPairPop {
					ui.Popover(c, pb, &a.terms.newPairPop, func() {
						a.termPairPopoverContent(c, "terms.new.pair.pop", &a.terms.addPair, &a.terms.newPairPop, func() {
							a.terms.addPairSet = true
						})
					})
				}
			})

			ui.Box(c).Width(100).Shrink(0)

			ui.Row(c).Width(36).Shrink(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
				canAdd := strings.TrimSpace(a.terms.addSrc) != "" && strings.TrimSpace(a.terms.addDst) != ""
				if a.termQuietButton(c, "terms.new.add", tr("添加"), !canAdd).Clicked() {
					a.termAdd()
				}
			})
		})
	})

	if len(list) > 0 {
		hint := trf("共 %d 条 · 点任意一格直接改，改完就存。语言跟着上一条走，可以点开换。", len(list))
		if q != "" && shown != len(list) {
			hint = trf("匹配 %d / %d 条 · 点任意一格直接改，改完就存。语言跟着上一条走，可以点开换。", shown, len(list))
		}
		ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
	} else {
		ui.Text(c, tr("填好原文和固定译法，点「添加」或按回车保存。")).FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
	}
	if a.terms.msg != "" {
		msgColor := t.TextMuted
		if a.terms.msgErr {
			msgColor = t.Danger
		}
		ui.Text(c, a.terms.msg).FontSize(12).TextColor(msgColor).Padding(0, 2)
	}

	a.settingsTermsMatchingSection(c)
}

func (a *App) termAdd() {
	src := strings.TrimSpace(a.terms.addSrc)
	dst := strings.TrimSpace(a.terms.addDst)
	if src == "" || dst == "" {
		return
	}
	pair := strings.TrimSpace(a.termEffectiveNewPair(a.terms.list))
	if _, err := a.st.AddTerm(termbase.Term{Src: src, Dst: dst, Pair: pair}); err != nil {
		a.terms.msg = err.Error()
		a.terms.msgErr = true
		return
	}
	a.terms.addSrc, a.terms.addDst, a.terms.addPair = "", "", ""
	a.terms.addPairSet = false
	a.terms.creating = false
	a.terms.msg = trf("已添加「%s」", src)
	a.terms.msgErr = false
	a.reloadTerms()
	a.termInvalidateSettings()
}

func (a *App) termAt(i int) *termbase.Term {
	if i < 0 || i >= len(a.terms.list) {
		return nil
	}
	return &a.terms.list[i]
}

func (a *App) termSaveRow(i int) {
	list := a.terms.list
	if i < 0 || i >= len(list) {
		return
	}
	if strings.TrimSpace(list[i].Src) == "" || strings.TrimSpace(list[i].Dst) == "" {
		a.terms.msg = tr("原文和译文都不能空着，这条先不保存")
		a.terms.msgErr = true
		return
	}
	if err := a.st.UpdateTerm(list[i]); err != nil {
		a.terms.msg = err.Error()
		a.terms.msgErr = true
		return
	}
	a.terms.msg = ""
	a.terms.msgErr = false
}

func (a *App) termInvalidateSettings() {
	if a.settingsWin != nil {
		a.settingsWin.Update(func() {})
	}
}

func (a *App) termImportCSV() {
	a.bg(func() {
		paths, err := a.openDialog(mygo.OpenDialogOptions{
			Title:   tr("导入术语库"),
			Filters: []mygo.FileFilter{{Name: tr("CSV 文件"), Extensions: []string{"csv"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			a.onUI(func() { a.terms.msg = err.Error(); a.terms.msgErr = true })
			return
		}
		list, err := termbase.ParseCSV(data)
		if err != nil {
			a.onUI(func() { a.terms.msg = err.Error(); a.terms.msgErr = true })
			return
		}
		n, err := a.st.ImportTerms(list)
		if err != nil {
			a.onUI(func() { a.terms.msg = err.Error(); a.terms.msgErr = true })
			return
		}
		a.onUI(func() {
			a.terms.msg = trf("已导入 %d 条术语", n)
			a.terms.msgErr = false
			a.terms.creating = false
			a.reloadTerms()
			a.termInvalidateSettings()
		})
	})
}

func (a *App) termExportCSV() {
	list := append([]termbase.Term(nil), a.termsLoad()...)
	if len(list) == 0 {
		return
	}
	a.bg(func() {
		path, err := a.saveDialog(mygo.SaveDialogOptions{
			Title:       tr("导出术语库"),
			DefaultPath: tr("术语库.csv"),
			Filters:     []mygo.FileFilter{{Name: tr("CSV 文件"), Extensions: []string{"csv"}}},
		})
		if err != nil || path == "" {
			return
		}
		if err := os.WriteFile(path, termbase.CSV(list), 0o644); err != nil {
			a.onUI(func() { a.terms.msg = err.Error(); a.terms.msgErr = true })
			return
		}
		a.onUI(func() { a.terms.msg = trf("已导出到 %s", filepath.Base(path)); a.terms.msgErr = false })
	})
}
