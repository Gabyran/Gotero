package app

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/vocab"
)

func (a *App) vocabStartReview() {
	g := a.vocabSig()
	list, err := a.st.VocabList(store.VocabFilter{Mastery: -1, DueOnly: true, Now: time.Now()})
	if err != nil {
		g.msg.Set(err.Error())
		return
	}
	a.vocab.review = list
	g.reviewI.Set(0)
	g.back.Set(false)
	g.done.Set(0)
	g.msg.Set("")
	bumpRev(g.reviewRound)
}

func (a *App) vocabReviewCurrent() (vocab.Entry, bool) {
	i := a.vocabSig().reviewI.Peek()
	if i < 0 || i >= len(a.vocab.review) {
		return vocab.Entry{}, false
	}
	return a.vocab.review[i], true
}

type vocabReviewKey struct{ round, i int }

func (a *App) vocabReviewPane() {
	g := a.vocabSig()
	ui.DynamicOn(func() vocabReviewKey {
		return vocabReviewKey{g.reviewRound.Get(), g.reviewI.Get()}
	}, func(vocabReviewKey) { a.vocabReviewCard() })
}

func (a *App) vocabReviewCard() {
	g := a.vocabSig()
	muted := s.TextColor(s.Palette.TextMuted)
	e, ok := a.vocabReviewCurrent()
	if !ok {
		ui.Column().Style(s.Gap(spaceGroup), s.Padding(spacePair)).Children(func() {
			title := tr("今天没有要复习的生词。")
			if n := g.done.Peek(); n > 0 {
				title = trf("这一轮复习完了，共看了 %d 条。", n)
			}
			ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Bold))
			ui.Text(tr("间隔是 1、3、7、14、30 天：认识就往后走一格，不认识就回到一天后再来。")).Style(s.FontSize(11), muted)
			ui.Button(tr("重新开始这一轮")).OnClick(a.vocabStartReview)
		})
		return
	}
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(trf("还剩 %d 条", len(a.vocab.review)-g.reviewI.Peek())).Style(s.FontSize(11), muted)
		ui.Spacer()
	})
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		ui.Column().Style(s.Width(640), s.Gap(spacePair), s.Padding(spaceInset), s.Radius(10), s.Background(s.Palette.Surface),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Text(tr("这个词或短语")).Style(s.FontSize(10.5), muted)
			ui.Text(e.Term).Style(s.FontSize(22), s.FontWeight(s.Bold))
			if e.Context != "" {
				ui.Text(e.Context).Style(s.FontSize(12), muted, s.LineHeight(1.4))
			}
			if line := vocabSourceLine(e); line != "" {
				ui.Text(line).Style(s.FontSize(10.5), muted)
			}
			ui.Show(g.back.Get, func() { a.vocabReviewBack(e) }, func() {
				ui.PrimaryButton(tr("显示答案")).OnClick(func() { g.back.Set(true) })
			})
		})
	})
}

func (a *App) vocabReviewBack(e vocab.Entry) {
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Box().Style(s.Height(1), s.Background(s.Palette.Border))
	answer := strings.TrimSpace(e.Translation)
	if answer == "" {
		answer = tr("（还没有填译文）")
	}
	ui.Text(answer).Style(s.FontSize(15))
	if e.Lemma != "" {
		ui.Text(trf("原形：%s", e.Lemma)).Style(s.FontSize(11), muted)
	}
	ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
		ui.Button(tr("不认识")).OnClick(func() { a.vocabReviewAnswer(false) })
		ui.PrimaryButton(tr("认识")).OnClick(func() { a.vocabReviewAnswer(true) })
	})
	ui.Text(trf("选了认识：下次 %s；不认识：明天再来。", vocabIntervalText(e.Step, true))).Style(s.FontSize(10.5), muted)
}

func (a *App) vocabReviewAnswer(known bool) {
	e, ok := a.vocabReviewCurrent()
	if !ok {
		return
	}
	g := a.vocabSig()
	if _, err := a.st.VocabReview(e.ID, known, time.Now()); err != nil {
		g.msg.Set(err.Error())
		return
	}
	g.msg.Set(trf("「%s」下次复习：%s", e.Term, vocabIntervalText(e.Step, known)))
	g.done.Set(g.done.Peek() + 1)
	g.back.Set(false)
	g.reviewI.Set(g.reviewI.Peek() + 1)
}

func vocabIntervalText(step int, known bool) string {
	intervals := vocab.Intervals()
	if len(intervals) == 0 {
		return vocab.NextIntervalLabel(step, known)
	}
	days := intervals[0]
	if known {
		next := step + 1
		if next >= len(intervals) {
			next = len(intervals) - 1
		}
		days = intervals[next]
	}
	if days == 1 {
		return tr("1 天后")
	}
	return trf("%d 天后", days)
}
