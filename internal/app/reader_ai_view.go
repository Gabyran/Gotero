package app

import (
	"errors"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
	"gotero/internal/icons"
	"gotero/internal/store"
)

const aiPaneWidth = 440

func (r *nativeReader) aiView() {
	r.aiLoadInit()
	k := r.aiState()
	k.initSigs()
	c := ui.Current()
	ui.Watch(k.inputSig.Get, func(v string, _ string) {
		k.input = v
	})
	ui.Show(func() bool {
		k.revSig.Get()
		_, _, ok := r.aiResolve()
		return !ok && len(k.msgs) == 0 && k.run == nil
	}, func() {
		r.aiNoModel()
	}, func() {
		r.aiHeader()
		ui.Divider()
		ui.Show(func() bool {
			k.revSig.Get()
			return k.conv == 0 && k.run == nil
		}, func() {
			r.aiFresh()
		}, func() {
			r.aiThread(c)
		})
		r.aiComposer()
	})
}

func aiButton(key, label string, primary bool, onClick func()) {
	var look s.Attr
	fg := s.Palette.Text
	if primary {
		look = s.Of(
			s.Background(s.Palette.Accent),
			hoverFade(s.Background(s.Palette.AccentHover)),
		)
		fg = s.Palette.AccentText
	} else {
		look = s.Of(
			s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Background(s.Palette.Surface),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		)
	}
	ui.ButtonBase().Key(key).Label(label).OnClick(onClick).Style(
		s.Padding(spaceTight, spacePair), s.Radius(6), look,
	).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(fg))
	})
}

func (r *nativeReader) aiOpenSettings() {
	if r.opts.App != nil {
		r.opts.App.openAISettings()
	}
}

func (r *nativeReader) aiNoModel() {
	ui.Column().Style(
		s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
		s.Padding(0, spaceSection, spaceBreath, spaceSection), s.Gap(spaceGroup),
	).Children(func() {
		ui.Icon(icons.Get("message-square-text")).Style(s.FontSize(22), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, spaceTight, 0))
		ui.Text(tr("还没配好模型")).Style(s.FontSize(14), s.FontWeight(s.Medium))
		ui.Text(aiHint(&aichat.Error{Kind: aichat.ErrConfig}, "")).Style(
			s.FontSize(12), s.LineHeight(1.5), s.TextColor(s.Palette.TextMuted),
			s.TextAlign(s.Center), s.Margin(0, 0, spaceGroup, 0),
		)
		aiButton("ai-go-settings", tr("去设置"), true, r.aiOpenSettings)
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

func (r *nativeReader) aiHeader() {
	k := r.aiState()
	ui.Row().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset, spacePair, spaceEdge), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
		conv := ui.ButtonBase().Key("ai-conv").Label(tr("切换对话")).Tooltip(tr("切换历史对话")).Style(
			s.Padding(spaceTight, spaceGroup), s.Margin(0, 0, 0, -spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center), s.Shrink(1),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		)
		conv.Children(func() {
			ui.Text(func() string {
				k.revSig.Get()
				return k.title()
			}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.SingleLine(true), s.Shrink(1))
			ui.Show(func() bool {
				k.revSig.Get()
				return len(k.convs) > 0
			}, func() {
				ui.Text(func() string {
					k.revSig.Get()
					return aiConvCount(len(k.convs))
				}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.NoShrink(true))
			})
			ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
		conv.PopoverMenuButton(func(m *ui.Menu) {
			for _, cv := range k.convs {
				title := cv.Title
				if title == "" {
					title = tr("未命名对话")
				}
				id := cv.ID
				m.Item(title).Checked(id == k.conv).Subtitle(aiWhen(cv.Updated)).OnClick(func() {
					r.aiOpenConv(id)
				})
			}
			if len(k.convs) > 0 {
				m.Separator()
			}
			m.Item(tr("新对话")).OnClick(r.aiNewConv)
			if k.conv != 0 {
				curConv := k.conv
				m.Item(tr("删除这段对话")).Danger().OnClick(func() {
					r.aiDeleteConv(curConv)
				})
			}
		})
		ui.Spacer()
		ui.ButtonBase().Key("ai-settings").Label(tr("AI 设置")).Tooltip(tr("AI 阅读设置")).OnClick(r.aiOpenSettings).Style(
			s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		).Children(func() {
			ui.Icon(icons.Get("settings")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		})
		ui.ButtonBase().Key("ai-new").Label(tr("新对话")).Tooltip(tr("新对话")).OnClick(r.aiNewConv).Style(
			s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		).Children(func() {
			ui.Icon(icons.Get("square-pen")).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
		})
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

func (r *nativeReader) aiFresh() {
	k := r.aiState()
	ui.Column().Style(s.Grow(1), s.Justify(s.Center), s.Padding(0, spaceZone, spaceEdge, spaceZone), s.Gap(spaceInset)).Children(func() {
		ui.Column().Style(s.Gap(spaceTight)).Children(func() {
			ui.Text(tr("问这篇文献")).Style(s.Font(flowSerif), s.FontSize(20), s.FontWeight(s.Semibold), s.LineHeight(1.4))
			ui.Text(func() string {
				k.revSig.Get()
				r.wp3bSigs().rev.Get()
				if n := r.aiAnnCount(); n > 0 && !k.noAnn {
					return fmt.Sprintf(tr("会带上全文和你的 %d 条批注；在正文里选一段再问，会一起带上。"), n)
				}
				return tr("会带上全文；在正文里选一段再问，会一起带上。")
			}).Style(s.FontSize(13), s.LineHeight(1.54), s.TextColor(s.Palette.TextMuted))
		})
		ui.Dynamic(func() {
			k.revSig.Get()
			if r.opts.App != nil {
				r.opts.App.sig().prefsRev.Get()
			}
			r.aiQuickPromptButtons("ai-start", r.aiQuickPrompts())
		})
		ui.Dynamic(func() {
			k.revSig.Get()
			if k.err != nil {
				r.aiErrorBlock()
			}
		})
	})
}

func (r *nativeReader) aiQuickPromptButtons(key string, ps []aichat.QuickPrompt) {
	ui.Column().Style(s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
		for i, p := range ps {
			p := p
			ui.ButtonBase().Key(fmt.Sprintf("%s-%d", key, i)).Label(p.Name).Tooltip(p.Content).OnClick(func() {
				r.aiAsk(p.Content)
			}).Style(
				s.Height(32), s.Padding(0, spacePair), s.Radius(16), s.Gap(spaceGroup), s.Align(s.Center), s.Shrink(1),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface),
				hoverFade(s.Background(s.Palette.SurfaceHover)),
			).Children(func() {
				ui.Icon(icons.Get("corner-down-right")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text(p.Name).Style(s.FontSize(13), s.SingleLine(true), s.Shrink(1))
			})
		}
	})
}

func (r *nativeReader) aiQuickPromptChip() {
	btn := ui.ButtonBase().Key("ai-prompts").Label(tr("快捷指令")).Tooltip(tr("快捷指令")).Style(
		s.Height(26), s.Padding(0, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center), s.NoShrink(true),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	)
	btn.Children(func() {
		ui.Icon(icons.Get("list")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Text(tr("指令")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		for _, p := range r.aiQuickPrompts() {
			p := p
			item := m.Item(p.Name).OnClick(func() {
				r.aiAsk(p.Content)
			})
			if p.Content != p.Name {
				item.Subtitle(truncate(p.Content, 36))
			}
		}
		m.Separator()
		m.Item(tr("AI 阅读设置…")).OnClick(r.aiOpenSettings)
	})
}

func (r *nativeReader) aiSuggestions(key string, qs []string) {
	ui.Column().Style(s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
		for i, q := range qs {
			q := q
			ui.ButtonBase().Key(fmt.Sprintf("%s-%d", key, i)).Label(q).OnClick(func() {
				r.aiAsk(q)
			}).Style(
				s.Height(32), s.Padding(0, spacePair), s.Radius(16), s.Gap(spaceGroup), s.Align(s.Center), s.Shrink(1),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface),
				hoverFade(s.Background(s.Palette.SurfaceHover)),
			).Children(func() {
				ui.Icon(icons.Get("corner-down-right")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Text(q).Style(s.FontSize(13), s.SingleLine(true), s.Shrink(1))
			})
		}
	})
}

const (
	aiRowLive = -1 - iota
	aiRowErr
	aiRowSug
)

type aiThreadItem struct {
	key        string
	kind       int
	idx        int
	msg        store.AIMessage
	last       bool
	lastAnswer int64
	sugsKey    string
}

func (r *nativeReader) aiStepReveal(c *ui.Context) bool {
	k := r.aiState()
	rv := k.rev
	if rv == nil {
		return false
	}
	src := ""
	if k.run != nil {
		src, _ = aichat.SplitFollowUps(k.run.partial.String())
	} else if rv.msg != 0 {
		for _, m := range k.msgs {
			if m.ID == rv.msg {
				src, _ = aichat.SplitFollowUps(m.Text)
				break
			}
		}
	}
	if src == "" && k.run == nil {
		k.rev = nil
		k.bump()
		return false
	}
	prevShown := rv.shown
	_, more := rv.stepAt(c.Now(), c.Preferences().ReduceMotion, src)
	if rv.shown != prevShown {
		k.bumpStream()
	}
	if !more && k.run == nil && rv.msg != 0 {
		k.rev = nil
		k.bump()
		return false
	}
	return more
}

func (r *nativeReader) aiThread(c *ui.Context) {
	k := r.aiState()
	loop := ui.OnFrame(func(f ui.Frame) bool {
		return r.aiStepReveal(c)
	})
	ui.Watch(func() int {
		return k.revSig.Get() + k.streamSig.Get()
	}, func(_, _ int) {
		if k.rev == nil {
			return
		}
		if k.run == nil || k.rev.shown < k.run.partial.Len() {
			loop.Start()
		}
	})

	rowsMemo := ui.NewMemoFunc(func() []aiThreadItem {
		k.revSig.Get()
		run := k.run
		busy := run != nil
		lastAnswer := -1
		for i, m := range k.msgs {
			if m.Role == "assistant" {
				lastAnswer = i
			}
		}
		items := make([]aiThreadItem, 0, len(k.msgs)+2)
		for i, m := range k.msgs {
			isLast := i == lastAnswer && i == len(k.msgs)-1 && !busy
			key := fmt.Sprintf("m:%d:%t:%s", m.ID, isLast, m.Text)
			items = append(items, aiThreadItem{
				key:  key,
				kind: 0,
				idx:  i,
				msg:  m,
				last: isLast,
			})
		}
		switch {
		case busy:
			items = append(items, aiThreadItem{key: "live", kind: aiRowLive})
		case k.err != nil:
			items = append(items, aiThreadItem{key: fmt.Sprintf("err:%v", k.err), kind: aiRowErr})
		case k.rev == nil && lastAnswer >= 0 && lastAnswer == len(k.msgs)-1:
			if _, sugs := aichat.SplitFollowUps(k.msgs[lastAnswer].Text); len(sugs) > 0 {
				items = append(items, aiThreadItem{
					key:        fmt.Sprintf("sug:%d", k.msgs[lastAnswer].ID),
					kind:       aiRowSug,
					lastAnswer: k.msgs[lastAnswer].ID,
					sugsKey:    strings.Join(sugs, "\x00"),
				})
			}
		}
		return items
	}, nil)

	ui.List(rowsMemo, func(it aiThreadItem) string { return it.key }, func(it aiThreadItem, _ ui.ListRow) {
		switch it.kind {
		case aiRowLive:
			r.aiStreaming(c)
		case aiRowErr:
			r.aiErrorBlock()
		case aiRowSug:
			sugs := strings.Split(it.sugsKey, "\x00")
			r.aiSuggestions(fmt.Sprintf("ai-sug-%d", it.lastAnswer), sugs)
		default:
			if it.msg.Role == "user" {
				r.aiUserTurn(it.msg)
			} else {
				r.aiAnswer(c, it.idx, it.msg, it.last)
			}
		}
	}).FollowEnd().FollowAnimation(ui.Smooth).Style(
		s.Grow(1), s.Width(s.Fill), s.Padding(spaceGroup, spaceSection, spacePair, spaceSection), s.Gap(spaceSection), s.Justify(s.End),
	).Key("ai-thread")
	ui.Show(func() bool {
		k.revSig.Get()
		return k.status != ""
	}, func() {
		ui.Text(func() string {
			k.revSig.Get()
			return k.status
		}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(spaceHair, spaceSection), s.SingleLine(true))
	})
}

func (r *nativeReader) aiUserTurn(m store.AIMessage) {
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
		ui.Column().Style(
			s.MaxWidth(aiPaneWidth*0.74), s.Background(marginStyle.Margin),
			s.Radius(12), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Shrink(1),
		).Children(func() {
			if m.Quote != "" {
				label, text := aiSplitQuote(m.Quote)
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
					ui.Icon(icons.Get("text-select")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Margin(spaceHair, 0, 0, 0), s.NoShrink(true))
					txt := "「" + text + "」"
					if label != "" {
						txt = "p." + label + txt
					}
					ui.Text(txt).Style(s.FontSize(12), s.LineHeight(1.42), s.TextColor(s.Palette.TextMuted), s.MaxLines(2), s.Shrink(1))
				})
			}
			ui.Text(m.Text).Selectable().Style(s.FontSize(14), s.LineHeight(1.5))
		})
	})
}

func (r *nativeReader) aiMarkdownFor(c *ui.Context, key string, caret bool) *aiMarkdown {
	return &aiMarkdown{
		key: key, size: 14, line: 23, gap: 10, caret: caret,
		onPage: r.aiJump,
		onCopy: func(txt string) { c.Clipboard().SetText(txt) },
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

func (r *nativeReader) aiWho(model, state string) {
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		aiicons.Show(r.aiModelIcon(model), 16)
		ui.Text(model).Style(s.FontSize(12), s.FontWeight(s.Medium))
		if state != "" {
			ui.Text("· " + state).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func (r *nativeReader) aiAnswer(c *ui.Context, i int, m store.AIMessage, last bool) {
	k := r.aiState()
	fullBody, _ := aichat.SplitFollowUps(m.Text)
	quote := ""
	if i > 0 && i-1 < len(k.msgs) && k.msgs[i-1].Role == "user" {
		quote = k.msgs[i-1].Quote
	}
	hovered := ui.NewSignal(false)
	col := ui.Column().Key(fmt.Sprintf("ai-ans-%d", m.ID)).
		OnHover(func(in bool) { hovered.Set(in) }).
		Style(s.Width(s.Fill), s.Gap(spacePair))
	col.Children(func() {
		if m.Model != "" {
			r.aiWho(m.Model, "")
		}
		ui.Dynamic(func() {
			k.streamSig.Get()
			k.revSig.Get()
			body := fullBody
			revealing := false
			if rv := k.rev; rv != nil && rv.msg == m.ID {
				body, revealing = rv.peek(fullBody)
			}
			r.aiMarkdownFor(c, fmt.Sprintf("ai-md-%d", m.ID), revealing).render(k.markdown(body))
		})
		row := ui.Row().Style(
			s.Width(s.Fill), s.Gap(spaceTight), s.Align(s.Center), s.Margin(0, 0, 0, -spaceGroup),
			s.Dynamic(func() s.Attr {
				k.streamSig.Get()
				k.revSig.Get()
				revealing := false
				if rv := k.rev; rv != nil && rv.msg == m.ID {
					_, revealing = rv.peek(fullBody)
				}
				if revealing || (!hovered.Get() && !last) {
					return s.Opacity(0)
				}
				return s.Attr{}
			}),
		)
		row.Children(func() {
			r.aiAct(fmt.Sprintf("ai-copy-%d", m.ID), "copy", tr("复制"), func() {
				c.Clipboard().SetText(fullBody)
				k.status = tr("已复制")
				k.bump()
			})
			if last {
				r.aiAct(fmt.Sprintf("ai-retry-%d", m.ID), "rotate-ccw", tr("重试"), r.aiRetry)
			}
			if !r.opts.ReadOnly {
				r.aiAct(fmt.Sprintf("ai-annot-%d", m.ID), "highlighter", tr("存成批注"), func() {
					r.aiSaveAnnotation(m, quote)
				})
			}
			ui.Spacer()
			meta := m.Model
			if d, ok := k.took[m.ID]; ok {
				meta += fmt.Sprintf(tr(" · %d 秒"), int(d.Seconds()+0.5))
			}
			ui.Text(meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
		})
	})
}

func (r *nativeReader) aiAct(key, icon, label string, onClick func()) {
	ui.ButtonBase().Key(key).Label(label).OnClick(onClick).Style(
		s.Height(26), s.Padding(0, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
	).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(14))
		ui.Text(label).Style(s.FontSize(12))
	})
}

func (r *nativeReader) aiStreaming(c *ui.Context) {
	k := r.aiState()
	ui.Dynamic(func() {
		k.streamSig.Get()
		k.revSig.Get()
		run := k.run
		if run == nil {
			return
		}
		partial, model := run.partial.String(), run.model
		state := tr("正在写…")
		if run.phase == aiReading {
			state = tr("正在读全文…")
		}
		body, _ := aichat.SplitFollowUps(partial)
		if k.rev != nil {
			body, _ = k.rev.peek(body)
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(spacePair)).Children(func() {
			r.aiWho(model, state)
			if strings.TrimSpace(body) == "" {
				ui.Text("▍").Style(s.FontSize(14), s.TextColor(s.Palette.Accent))
				return
			}
			r.aiMarkdownFor(c, "ai-md-live", true).render(k.markdown(body))
		})
	})
}

func (r *nativeReader) aiErrorBlock() {
	k := r.aiState()
	if k.err == nil {
		return
	}
	var e *aichat.Error
	if !errors.As(k.err, &e) {
		e = &aichat.Error{Kind: aichat.ErrNetwork, Err: k.err}
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
		ui.Icon(icons.Get("circle-alert")).Style(s.FontSize(15), s.TextColor(s.Palette.Warning), s.Margin(spaceHair, 0, 0, 0), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(spaceTight)).Children(func() {
			ui.Text(aiErrTitle(e)).Style(s.FontSize(13), s.FontWeight(s.Medium))
			ui.Text(aiHint(e, k.errHost)).Style(s.FontSize(12), s.LineHeight(1.42), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, spaceTight, 0))
			ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
				switch e.Kind {
				case aichat.ErrConfig, aichat.ErrAuth:
					aiButton("ai-err-settings", tr("去设置"), false, r.aiOpenSettings)
					if e.Kind == aichat.ErrAuth {
						aiButton("ai-err-retry", tr("重试"), false, r.aiRetry)
					}
				default:
					aiButton("ai-err-retry", tr("重试"), false, r.aiRetry)
					if alt, ok := r.aiAltModel(); ok {
						aiButton("ai-err-alt", fmt.Sprintf(tr("换成 %s"), alt.model), false, func() {
							r.aiSetModel(alt.provider, alt.model)
							r.aiRetry()
						})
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

func (r *nativeReader) aiChip(key, icon, label, tip string, onClose func()) {
	ui.Row().Tooltip(tip).Style(
		s.Height(22), s.Padding(0, spaceTight, 0, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center),
		s.Background(marginStyle.Margin), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Shrink(1),
	).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(label).Style(s.FontSize(11.5), s.SingleLine(true), s.Shrink(1), s.Margin(0, spaceTight, 0, 0))
		if onClose == nil {
			return
		}
		ui.ButtonBase().Key(key).Label(tr("去掉")).Tooltip(tr("移除此上下文")).OnClick(onClose).Style(
			s.Width(16), s.Height(16), s.Radius(4), s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(s.Palette.TextMuted),
			s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)),
		).Children(func() {
			ui.Icon(icons.Get("x")).Style(s.FontSize(11))
		})
	})
}

var aiComposerShadow = s.LightDark(
	marginLight.Ink.Alpha(0.04),
	marginDark.Ink.Alpha(0.04),
)

func (r *nativeReader) aiComposer() {
	k := r.aiState()
	focused := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Padding(spaceGroup, spaceEdge, spaceInset, spaceEdge), s.NoShrink(true)).Children(func() {
		box := ui.Column().Style(
			s.Width(s.Fill), s.Radius(14), s.Padding(spacePair, spacePair, spaceGroup, spacePair), s.Gap(spaceGroup),
			s.Background(s.Palette.Surface),
			s.Dynamic(func() s.Attr {
				if focused.Get() {
					return s.Of(
						s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.55)),
						s.Shadow(s.BoxShadow{Spread: 3, Color: s.Palette.Accent.Alpha(0.12)}),
					)
				}
				return s.Of(
					s.BorderWidth(1), s.BorderColor(s.Palette.Border),
					s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: aiComposerShadow}),
				)
			}),
		)
		box.Children(func() {
			ui.Dynamic(func() {
				k.revSig.Get()
				r.wp3bSigs().rev.Get()
				ui.Row().Style(s.Width(s.Fill), s.Gap(spaceTight), s.Wrap(true)).Children(func() {
					r.aiChip("ai-chip-full", "file-text", tr("全文"), tr("全文总会带上"), nil)
					if n := r.aiAnnCount(); n > 0 {
						label := fmt.Sprintf(tr("批注 %d 条"), n)
						if k.noAnn {
							ui.ButtonBase().Key("ai-chip-ann-on").Label(label).Tooltip(tr("带上批注")).OnClick(func() {
								k.noAnn = false
								k.bump()
							}).Style(
								s.Height(22), s.Padding(0, spaceGroup), s.Radius(6), s.Gap(spaceTight), s.Align(s.Center),
								s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.BorderStyle(s.Dashed),
							).Children(func() {
								ui.Icon(icons.Get("plus")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
								ui.Text(label).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
							})
						} else {
							r.aiChip("ai-chip-ann", "highlighter", label, tr("你在这篇里的批注"), func() {
								k.noAnn = true
								k.bump()
							})
						}
					}
					if sel, _ := r.aiSelection(); sel != "" && k.noSel != sel {
						short := sel
						if utf8Len(short) > 14 {
							short = string([]rune(short)[:14]) + "…"
						}
						r.aiChip("ai-chip-sel", "text-select", fmt.Sprintf(tr("选中「%s」"), short), sel, func() {
							k.noSel = sel
							k.bump()
						})
					}
				})
			})
			aiIn := ui.TextAreaBase(k.inputSig).
				Lines(2, 8).
				Placeholder(func() string {
					k.revSig.Get()
					if k.conv == 0 {
						return tr("问点什么…")
					}
					return tr("接着问…")
				}).
				OnTextKey(func(e ui.TextKey) bool {
					if e.Key == ui.KeyEnter && e.Mods == 0 {
						r.aiAsk(k.inputSig.Peek())
						return true
					}
					return false
				}).
				Key("ai-input").
				Label(tr("提问")).
				OnFocus(func(in bool) { focused.Set(in) }).
				Style(s.Width(s.Fill), s.FontSize(14), s.LineHeight(1.5), s.Padding(0, spaceTight))
			if r.opts.App != nil {
				r.opts.App.trackReaderTextInput(aiIn)
			}

			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				r.aiModelChip()
				r.aiQuickPromptChip()
				ui.Spacer()
				ui.Dynamic(func() {
					k.revSig.Get()
					busy := k.run != nil
					empty := strings.TrimSpace(k.inputSig.Get()) == ""
					switch {
					case busy:
						ui.ButtonBase().Key("ai-send").Label(tr("停下")).Tooltip(tr("停下")).OnClick(r.aiStop).Style(
							s.Width(30), s.Height(30), s.Radius(15), s.Align(s.Center), s.Justify(s.Center),
							s.Background(s.Palette.Text),
						).Children(func() {
							ui.Icon(icons.Get("square")).Style(s.FontSize(11), s.TextColor(s.Palette.Background))
						})
					case empty:
						ui.ButtonBase().Key("ai-send").Label(tr("发送")).Disabled(true).Style(
							s.Width(30), s.Height(30), s.Radius(15), s.Align(s.Center), s.Justify(s.Center),
							s.Background(s.Palette.SurfacePressed),
						).Children(func() {
							ui.Icon(icons.Get("arrow-up")).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
						})
					default:
						ui.ButtonBase().Key("ai-send").Label(tr("发送")).Tooltip(tr("发送")).OnClick(func() {
							r.aiAsk(k.inputSig.Peek())
						}).Style(
							s.Width(30), s.Height(30), s.Radius(15), s.Align(s.Center), s.Justify(s.Center),
							s.Background(s.Palette.Accent),
							hoverFade(s.Background(s.Palette.AccentHover)),
						).Children(func() {
							ui.Icon(icons.Get("arrow-up")).Style(s.FontSize(15), s.TextColor(s.Palette.AccentText))
						})
					}
				})
			})
		})
		ui.Text(tr("回答可能出错，引用的页码点了可以核对原文")).Style(
			s.FontSize(10.5), s.TextColor(s.Palette.TextMuted),
			s.TextAlign(s.Center), s.Width(s.Fill), s.Margin(spaceGroup, 0, 0, 0),
		)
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
