//go:build mygo_v0_pending

package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/icons"
	"gotero/internal/store"
)

const aiPaneWidth = 440

func (r *nativeReader) aiView(c *ui.Context) {
	r.aiLoad()
	k := r.aiState()
	if _, _, ok := r.aiResolve(); !ok && len(k.msgs) == 0 && k.run == nil {
		r.aiNoModel(c)
		return
	}
	r.aiHeader(c)
	ui.Divider(c)
	if k.conv == 0 && k.run == nil {
		r.aiFresh(c)
	} else {
		r.aiThread(c)
	}
	r.aiComposer(c)
}

func aiButton(c *ui.Context, key, label string, primary bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Padding(4, 11).Radius(6).Label(label)
	fg := t.Text
	switch {
	case primary:
		bg := t.Accent
		if b.Hovered() {
			bg = t.AccentHover
		}
		b.Background(bg)
		fg = t.AccentText
	default:
		b.Border(1, t.Border).Background(t.Surface)
		if b.Hovered() {
			b.Background(t.SurfaceHover)
		}
	}
	b.Children(func() { ui.Text(c, label).FontSize(12).TextColor(fg) })
	return b.Clicked()
}

func (r *nativeReader) aiOpenSettings() {
	if r.opts.App != nil {
		r.opts.App.openAISettings()
	}
}

func (r *nativeReader) aiNoModel(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Grow(1).AlignItems(ui.Center).Justify(ui.Center).Padding(0, 28, 60, 28).Gap(6).Children(func() {
		ui.Icon(c, icons.Get("message-square-text")).FontSize(22).TextColor(t.TextMuted).Margin(0, 0, 4, 0)
		ui.Text(c, tr("还没配好模型")).FontSize(14).FontWeight(500)
		ui.Text(c, aiHint(&aichat.Error{Kind: aichat.ErrConfig}, "")).FontSize(12).LineHeight(1.5).TextColor(t.TextMuted).TextAlign(ui.Center).Margin(0, 0, 8, 0)
		if aiButton(c, "ai-go-settings", tr("去设置"), true) {
			r.aiOpenSettings()
		}
	})
}

func aiWhen(ms int64) string {
	if ms <= 0 {
		return ""
	}
	at := time.UnixMilli(ms)
	d := time.Since(at)
	switch {
	case d < 2*time.Minute:
		return tr("刚刚")
	case d < time.Hour:
		return fmt.Sprintf(tr("%d 分钟前"), int(d.Minutes()))
	case at.YearDay() == time.Now().YearDay() && at.Year() == time.Now().Year():
		return at.Format("15:04")
	case at.Year() == time.Now().Year():
		return fmt.Sprintf(tr("%d 月 %d 日"), int(at.Month()), at.Day())
	}
	return at.Format("2006-01-02")
}

func (r *nativeReader) aiHeader(c *ui.Context) {
	t := c.Theme()
	k := r.aiState()
	ui.Row(c).FillWidth().Padding(10, 14, 10, 20).Gap(4).AlignItems(ui.Center).Children(func() {
		conv := ui.ButtonBase(c.Key("ai-conv")).Padding(4, 8).Margin(0, 0, 0, -8).Radius(6).Gap(5).AlignItems(ui.Center).Shrink(1).Label(tr("切换对话"))
		if conv.Hovered() {
			conv.Background(t.SurfaceHover)
		}
		conv.Children(func() {
			ui.Text(c, k.title()).FontSize(13).FontWeight(600).SingleLine().Shrink(1)
			if n := len(k.convs); n > 0 {
				ui.Text(c, aiConvCount(n)).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").Shrink(0)
			}
			ui.Icon(c, icons.Get("chevron-down")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		})
		conv.PopoverMenuButton(func(m *ui.Menu) {
			for _, cv := range k.convs {
				title := cv.Title
				if title == "" {
					title = tr("未命名对话")
				}
				id := cv.ID
				if m.Item(title).Checked(id == k.conv).Subtitle(aiWhen(cv.Updated)).Chosen() {
					r.aiOpenConv(id)
				}
			}
			if len(k.convs) > 0 {
				m.Separator()
			}
			if m.Item(tr("新对话")).Chosen() {
				r.aiNewConv()
			}
			if k.conv != 0 {
				if m.Item(tr("删除这段对话")).Danger().Chosen() {
					r.aiDeleteConv(k.conv)
				}
			}
		})
		ui.Spacer(c)
		nb := ui.ButtonBase(c.Key("ai-new")).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center).Label(tr("新对话")).Tooltip(tr("新对话"))
		if nb.Hovered() {
			nb.Background(t.SurfaceHover)
		}
		nb.Children(func() { ui.Icon(c, icons.Get("square-pen")).FontSize(15).TextColor(t.TextMuted) })
		if nb.Clicked() {
			r.aiNewConv()
		}
	})
}

func (r *nativeReader) aiDeleteConv(id int64) {
	if r.opts.NoteDB == nil {
		return
	}
	r.aiStop()
	r.opts.NoteDB.DeleteAIConversation(id)
	r.aiReloadConvs()
	k := r.aiState()
	if len(k.convs) > 0 {
		r.aiOpenConv(k.convs[0].ID)
		return
	}
	r.aiNewConv()
}

func (r *nativeReader) aiAnnCount() int {
	return len(r.aiAnnotations())
}

func (r *nativeReader) aiFresh(c *ui.Context) {
	t := c.Theme()
	k := r.aiState()
	ui.Column(c).Grow(1).Justify(ui.Center).Padding(0, 30, 20, 30).Gap(16).Children(func() {
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, tr("问这篇文献")).Font(flowSerif).FontSize(20).FontWeight(600).LineHeight(1.4)
			sub := tr("会带上全文；在正文里选一段再问，会一起带上。")
			if n := r.aiAnnCount(); n > 0 && !k.noAnn {
				sub = fmt.Sprintf(tr("会带上全文和你的 %d 条批注；在正文里选一段再问，会一起带上。"), n)
			}
			ui.Text(c, sub).FontSize(13).LineHeight(1.54).TextColor(t.TextMuted)
		})
		qs := make([]string, len(aiStarterQuestions))
		for i, q := range aiStarterQuestions {
			qs[i] = tr(q)
		}
		r.aiSuggestions(c, "ai-start", qs)
		if k.err != nil {
			r.aiErrorBlock(c)
		}
	})
}

func (r *nativeReader) aiSuggestions(c *ui.Context, key string, qs []string) {
	t := c.Theme()
	ui.Column(c).Gap(7).AlignItems(ui.Start).Children(func() {
		for i, q := range qs {
			b := ui.ButtonBase(c.Key(fmt.Sprintf("%s-%d", key, i))).Height(32).Padding(0, 12).Radius(16).Gap(7).AlignItems(ui.Center).Border(1, t.Border).Background(t.Surface).Label(q).Shrink(1)
			if b.Hovered() {
				b.Background(t.SurfaceHover)
			}
			b.Children(func() {
				ui.Icon(c, icons.Get("corner-down-right")).FontSize(13).TextColor(t.TextMuted).Shrink(0)
				ui.Text(c, q).FontSize(13).SingleLine().Shrink(1)
			})
			if b.Clicked() {
				r.aiAsk(q)
			}
		}
	})
}

const (
	aiRowLive = -1 - iota
	aiRowErr
	aiRowSug
)

func (r *nativeReader) aiThread(c *ui.Context) {
	k := r.aiState()
	run := k.run
	busy := run != nil
	lastAnswer := -1
	for i, m := range k.msgs {
		if m.Role == "assistant" {
			lastAnswer = i
		}
	}
	rows := make([]int, 0, len(k.msgs)+2)
	for i := range k.msgs {
		rows = append(rows, i)
	}
	var sugs []string
	switch {
	case busy:
		rows = append(rows, aiRowLive)
	case k.err != nil:
		rows = append(rows, aiRowErr)
	case k.rev == nil && lastAnswer >= 0 && lastAnswer == len(k.msgs)-1:
		if _, sugs = aichat.SplitFollowUps(k.msgs[lastAnswer].Text); len(sugs) > 0 {
			rows = append(rows, aiRowSug)
		}
	}
	k.list.Key = func(i int) any {
		if rows[i] < 0 {
			return rows[i]
		}
		return k.msgs[rows[i]].ID
	}
	ui.List(c.Key("ai-thread"), &k.list, len(rows), func(i int) {
		switch row := rows[i]; row {
		case aiRowLive:
			r.aiStreaming(c, run)
		case aiRowErr:
			r.aiErrorBlock(c)
		case aiRowSug:
			r.aiSuggestions(c, fmt.Sprintf("ai-sug-%d", k.msgs[lastAnswer].ID), sugs)
		default:
			if m := k.msgs[row]; m.Role == "user" {
				r.aiUserTurn(c, m)
			} else {
				r.aiAnswer(c, row, m, row == lastAnswer && row == len(k.msgs)-1 && !busy)
			}
		}
	}).Grow(1).FillWidth().Padding(6, 28, 10, 24).Gap(26).Justify(ui.End)
	if k.status != "" {
		ui.Text(c, k.status).FontSize(11).TextColor(c.Theme().TextMuted).Padding(2, 24).SingleLine()
	}
}

func (r *nativeReader) aiUserTurn(c *ui.Context, m store.AIMessage) {
	t := c.Theme()
	ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
		ui.Column(c).MaxWidth(aiPaneWidth*0.74).Background(marginColor(t)).Radius(12).Padding(10, 14).Gap(7).Shrink(1).Children(func() {
			if m.Quote != "" {
				label, text := aiSplitQuote(m.Quote)
				ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
					ui.Icon(c, icons.Get("text-select")).FontSize(12).TextColor(t.TextMuted).Margin(2, 0, 0, 0).Shrink(0)
					s := "「" + text + "」"
					if label != "" {
						s = "p." + label + s
					}
					ui.Text(c, s).FontSize(12).LineHeight(1.42).TextColor(t.TextMuted).MaxLines(2).Shrink(1)
				})
			}
			ui.Text(c, m.Text).FontSize(14).LineHeight(1.5).Selectable()
		})
	})
}

func (r *nativeReader) aiMarkdownFor(c *ui.Context, key string, caret bool) *aiMarkdown {
	return &aiMarkdown{
		key: key, size: 14, line: 23, gap: 10, caret: caret,
		onPage: r.aiJump,
		onCopy: func(s string) { c.WriteClipboard(s) },
		pageOK: func(l string) bool { _, ok := r.aiPageIndex(l); return ok },
	}
}

func (r *nativeReader) aiModelIcon(model string) string {
	cur, cm, ok := r.aiResolve()
	if ok && cm == model {
		return aiModelIconOf(cur, model)
	}
	for _, p := range r.aiProviders() {
		for _, m := range p.Models {
			if m == model {
				return aiModelIconOf(p, model)
			}
		}
	}
	return aiicons.ForModel(model)
}

func (r *nativeReader) aiWho(c *ui.Context, model, state string) {
	t := c.Theme()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		aiicons.Show(c, r.aiModelIcon(model), 16)
		ui.Text(c, model).FontSize(12).FontWeight(500)
		if state != "" {
			ui.Text(c, "· "+state).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func (r *nativeReader) aiAnswer(c *ui.Context, i int, m store.AIMessage, last bool) {
	t := c.Theme()
	k := r.aiState()
	body, _ := aichat.SplitFollowUps(m.Text)
	quote := ""
	if i > 0 && k.msgs[i-1].Role == "user" {
		quote = k.msgs[i-1].Quote
	}
	revealing := false
	if rv := k.rev; rv != nil && rv.msg == m.ID {
		if body, revealing = rv.step(c, body); revealing {
			c.Invalidate()
		} else {
			k.rev = nil
		}
	}
	col := ui.Column(c.Key(fmt.Sprintf("ai-ans-%d", m.ID))).FillWidth().Gap(10)
	hovered := col.Hovered()
	col.Children(func() {
		if m.Model != "" {
			r.aiWho(c, m.Model, "")
		}
		r.aiMarkdownFor(c, fmt.Sprintf("ai-md-%d", m.ID), revealing).render(c, k.markdown(body))
		row := ui.Row(c).FillWidth().Gap(2).AlignItems(ui.Center).Margin(0, 0, 0, -7)
		if revealing {
			row.Opacity(0)
		}
		if !hovered && !last {
			row.Opacity(0)
		}
		row.Children(func() {
			if r.aiAct(c, fmt.Sprintf("ai-copy-%d", m.ID), "copy", tr("复制")) {
				c.WriteClipboard(body)
				k.status = tr("已复制")
			}
			if last && r.aiAct(c, fmt.Sprintf("ai-retry-%d", m.ID), "rotate-ccw", tr("重试")) {
				r.aiRetry()
			}
			if !r.opts.ReadOnly && r.aiAct(c, fmt.Sprintf("ai-annot-%d", m.ID), "highlighter", tr("存成批注")) {
				r.aiSaveAnnotation(m, quote)
			}
			ui.Spacer(c)
			meta := m.Model
			if d, ok := k.took[m.ID]; ok {
				meta += fmt.Sprintf(tr(" · %d 秒"), int(d.Seconds()+0.5))
			}
			ui.Text(c, meta).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
		})
	})
}

func (r *nativeReader) aiAct(c *ui.Context, key, icon, label string) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(26).Padding(0, 7).Radius(6).Gap(4).AlignItems(ui.Center).Label(label)
	fg := t.TextMuted
	if b.Hovered() {
		b.Background(t.SurfaceHover)
		fg = t.Text
	}
	b.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(14).TextColor(fg)
		ui.Text(c, label).FontSize(12).TextColor(fg)
	})
	return b.Clicked()
}

func (r *nativeReader) aiStreaming(c *ui.Context, run *aiRun) {
	k := r.aiState()
	partial, model := run.partial.String(), run.model
	state := tr("正在写…")
	if run.phase == aiReading {
		state = tr("正在读全文…")
	}
	body, _ := aichat.SplitFollowUps(partial)
	if k.rev != nil {
		var more bool
		if body, more = k.rev.step(c, body); more {
			c.Invalidate()
		}
	}
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		r.aiWho(c, model, state)
		if strings.TrimSpace(body) == "" {
			ui.Text(c, "▍").FontSize(14).TextColor(c.Theme().Accent)
			return
		}
		r.aiMarkdownFor(c, "ai-md-live", true).render(c, k.markdown(body))
	})
}

func (r *nativeReader) aiErrorBlock(c *ui.Context) {
	t := c.Theme()
	k := r.aiState()
	var e *aichat.Error
	if !errors.As(k.err, &e) {
		e = &aichat.Error{Kind: aichat.ErrNetwork, Err: k.err}
	}
	ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Start).Children(func() {
		ui.Icon(c, icons.Get("circle-alert")).FontSize(15).TextColor(t.Warning).Margin(2, 0, 0, 0).Shrink(0)
		ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
			ui.Text(c, aiErrTitle(e)).FontSize(13).FontWeight(500)
			ui.Text(c, aiHint(e, k.errHost)).FontSize(12).LineHeight(1.42).TextColor(t.TextMuted).Margin(0, 0, 6, 0)
			ui.Row(c).Gap(6).Children(func() {
				switch e.Kind {
				case aichat.ErrConfig, aichat.ErrAuth:
					if aiButton(c, "ai-err-settings", tr("去设置"), false) {
						r.aiOpenSettings()
					}
					if e.Kind == aichat.ErrAuth && aiButton(c, "ai-err-retry", tr("重试"), false) {
						r.aiRetry()
					}
				default:
					if aiButton(c, "ai-err-retry", tr("重试"), false) {
						r.aiRetry()
					}
					if alt, ok := r.aiAltModel(); ok && aiButton(c, "ai-err-alt", fmt.Sprintf(tr("换成 %s"), alt.model), false) {
						r.aiSetModel(alt.provider, alt.model)
						r.aiRetry()
					}
				}
			})
		})
	})
}

type aiModelRef struct{ provider, model string }

func (r *nativeReader) aiAltModel() (aiModelRef, bool) {
	cur, model, ok := r.aiResolve()
	if !ok {
		return aiModelRef{}, false
	}
	for _, p := range r.aiProviders() {
		if !p.Usable() {
			continue
		}
		for _, m := range p.Models {
			if p.ID != cur.ID || m != model {
				return aiModelRef{p.ID, m}, true
			}
		}
	}
	return aiModelRef{}, false
}

func (r *nativeReader) aiSetModel(provider, model string) {
	if r.opts.NoteDB != nil {
		r.opts.NoteDB.SetPref(aichat.PrefDefault, aichat.Selection(provider, model))
	}
}

func (r *nativeReader) aiChip(c *ui.Context, key, icon, label, tip string, closable bool) (closed bool) {
	t := c.Theme()
	ui.Row(c).Height(22).Padding(0, 4, 0, 7).Radius(6).Gap(4).AlignItems(ui.Center).Background(marginColor(t)).Border(1, t.Border).Shrink(1).Tooltip(tip).Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		ui.Text(c, label).FontSize(11.5).SingleLine().Shrink(1).Margin(0, 3, 0, 0)
		if !closable {
			return
		}
		x := ui.ButtonBase(c.Key(key)).Size(16, 16).Radius(4).AlignItems(ui.Center).Justify(ui.Center).Label(tr("去掉"))
		fg := t.TextMuted
		if x.Hovered() {
			x.Background(t.SurfacePressed)
			fg = t.Text
		}
		x.Children(func() { ui.Icon(c, icons.Get("x")).FontSize(11).TextColor(fg) })
		closed = x.Clicked()
	})
	return closed
}

func (r *nativeReader) aiComposer(c *ui.Context) {
	t := c.Theme()
	k := r.aiState()
	busy := k.run != nil
	ui.Column(c).FillWidth().Padding(6, 20, 14, 20).Shrink(0).Children(func() {
		box := ui.Column(c).FillWidth().Radius(14).Padding(10, 10, 8, 12).Gap(8).Background(t.Surface).Border(1, t.Border).Shadow(0, 1, 2, 0, t.Text.Alpha(0.04))
		box.Children(func() {
			ui.Row(c).FillWidth().Gap(5).Wrap().Children(func() {
				r.aiChip(c, "ai-chip-full", "file-text", tr("全文"), tr("全文总会带上"), false)
				if n := r.aiAnnCount(); n > 0 {
					label := fmt.Sprintf(tr("批注 %d 条"), n)
					if k.noAnn {
						b := ui.ButtonBase(c.Key("ai-chip-ann-on")).Height(22).Padding(0, 7).Radius(6).Gap(4).AlignItems(ui.Center).Border(1, t.Border).BorderStyle(ui.BorderDashed).Label(label).Tooltip(tr("带上批注"))
						b.Children(func() {
							ui.Icon(c, icons.Get("plus")).FontSize(12).TextColor(t.TextMuted)
							ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted)
						})
						if b.Clicked() {
							k.noAnn = false
						}
					} else if r.aiChip(c, "ai-chip-ann", "highlighter", label, tr("你在这篇里的批注"), true) {
						k.noAnn = true
					}
				}
				if sel, _ := r.aiSelection(); sel != "" && k.noSel != sel {
					short := sel
					if utf8Len(short) > 14 {
						short = string([]rune(short)[:14]) + "…"
					}
					if r.aiChip(c, "ai-chip-sel", "text-select", fmt.Sprintf(tr("选中「%s」"), short), sel, true) {
						k.noSel = sel
					}
				}
			})
			ph := tr("接着问…")
			if k.conv == 0 {
				ph = tr("问点什么…")
			}
			in := ui.TextAreaBase(c.Key("ai-input"), &k.input).FillWidth().Lines(2, 8).FontSize(14).LineHeight(1.5).Placeholder(ph).Label(tr("提问")).Padding(0, 2)
			in.OnTextKey(func(e ui.TextKey) bool {
				if e.Key == ui.KeyEnter && e.Mods == 0 {
					r.aiAsk(k.input)
					return true
				}
				return false
			})
			if in.Focused() {
				box.Border(1, t.Accent.Alpha(0.55)).Shadow(0, 0, 0, 3, t.Accent.Alpha(0.12))
			}
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				r.aiModelChip(c)
				ui.Spacer(c)
				send := ui.ButtonBase(c.Key("ai-send")).Size(30, 30).Radius(15).AlignItems(ui.Center).Justify(ui.Center)
				switch {
				case busy:
					send.Background(t.Text).Label(tr("停下")).Tooltip(tr("停下"))
					send.Children(func() { ui.Icon(c, icons.Get("square")).FontSize(11).TextColor(t.Background) })
					if send.Clicked() {
						r.aiStop()
					}
				case strings.TrimSpace(k.input) == "":
					send.Background(t.SurfacePressed).Label(tr("发送")).Disabled(true)
					send.Children(func() { ui.Icon(c, icons.Get("arrow-up")).FontSize(15).TextColor(t.TextMuted) })
				default:
					bg := t.Accent
					if send.Hovered() {
						bg = t.AccentHover
					}
					send.Background(bg).Label(tr("发送")).Tooltip(tr("发送"))
					send.Children(func() { ui.Icon(c, icons.Get("arrow-up")).FontSize(15).TextColor(t.AccentText) })
					if send.Clicked() {
						r.aiAsk(k.input)
					}
				}
			})
		})
		ui.Text(c, tr("回答可能出错，引用的页码点了可以核对原文")).FontSize(10.5).TextColor(t.TextMuted).TextAlign(ui.Center).FillWidth().Margin(8, 0, 0, 0)
	})
}

func utf8Len(s string) int { return len([]rune(s)) }

func aiModelIconOf(p aichat.Provider, model string) string {
	if ic := aiicons.For(p.ID, p.BaseURL, model); ic != "" {
		return ic
	}
	return p.Icon
}

func aiConvCount(n int) string {
	if n == 1 {
		return tr("· 1 段")
	}
	return fmt.Sprintf(tr("· %d 段"), n)
}
