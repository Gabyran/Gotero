//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
	"gotero/internal/vocab"
)

func (a *App) vocabStartReview() {
	list, err := a.st.VocabList(store.VocabFilter{Mastery: -1, DueOnly: true, Now: time.Now()})
	if err != nil {
		a.vocab.msg = err.Error()
		return
	}
	a.vocab.review = list
	a.vocab.reviewI = 0
	a.vocab.back = false
	a.vocab.done = 0
	a.vocab.msg = ""
}

func (a *App) vocabReviewCurrent() (vocab.Entry, bool) {
	i := a.vocab.reviewI
	if i < 0 || i >= len(a.vocab.review) {
		return vocab.Entry{}, false
	}
	return a.vocab.review[i], true
}

func (a *App) vocabReviewPane(c *ui.Context) {
	t := c.Theme()
	if a.vocab.review == nil && a.vocab.done == 0 && a.vocab.reviewI == 0 {
		a.vocabStartReview()
	}
	e, ok := a.vocabReviewCurrent()
	if !ok {
		ui.Column(c).Gap(8).Padding(12).Children(func() {
			if a.vocab.done > 0 {
				ui.Text(c, fmt.Sprintf("这一轮复习完了，共看了 %d 条。", a.vocab.done)).FontSize(14).Bold()
			} else {
				ui.Text(c, "今天没有要复习的生词。").FontSize(14).Bold()
			}
			ui.Text(c, "间隔是 1、3、7、14、30 天：认识就往后走一格，不认识就回到一天后再来。").FontSize(11).TextColor(t.TextMuted)
			if ui.Button(c, "重新开始这一轮").Clicked() {
				a.vocabStartReview()
			}
		})
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf("还剩 %d 条", len(a.vocab.review)-a.vocab.reviewI)).FontSize(11).TextColor(t.TextMuted)
		ui.Spacer(c)
	})
	ui.Row(c).Justify(ui.Center).Children(func() {
		card := ui.Column(c).Width(640).Gap(10).Padding(18).Radius(10).Background(t.Surface).Border(1, t.Border)
		card.Children(func() {
			ui.Text(c, "这个词或短语").FontSize(10.5).TextColor(t.TextMuted)
			ui.Text(c, e.Term).FontSize(22).Bold()
			if e.Context != "" {
				ui.Text(c, e.Context).FontSize(12).TextColor(t.TextMuted).LineHeight(1.4)
			}
			line := vocabSourceLine(e)
			if line != "" {
				ui.Text(c, line).FontSize(10.5).TextColor(t.TextMuted)
			}
			if !a.vocab.back {
				if ui.PrimaryButton(c, "显示答案").Clicked() {
					a.vocab.back = true
				}
				return
			}
			ui.Box(c).Height(1).Background(t.Border)
			answer := strings.TrimSpace(e.Translation)
			if answer == "" {
				answer = "（还没有填译文）"
			}
			ui.Text(c, answer).FontSize(15)
			if e.Lemma != "" {
				ui.Text(c, "原形："+e.Lemma).FontSize(11).TextColor(t.TextMuted)
			}
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "不认识").Clicked() {
					a.vocabReviewAnswer(false)
				}
				if ui.PrimaryButton(c, "认识").Clicked() {
					a.vocabReviewAnswer(true)
				}
			})
			step := e.Step
			ui.Text(c, "选了认识：下次 "+vocab.NextIntervalLabel(step, true)+"；不认识：明天再来。").FontSize(10.5).TextColor(t.TextMuted)
		})
	})
}

func (a *App) vocabReviewAnswer(known bool) {
	e, ok := a.vocabReviewCurrent()
	if !ok {
		return
	}
	now := time.Now()
	if _, err := a.st.VocabReview(e.ID, known, now); err != nil {
		a.vocab.msg = err.Error()
		return
	}
	a.vocab.done++
	a.vocab.reviewI++
	a.vocab.back = false
	a.vocab.msg = fmt.Sprintf("「%s」下次复习：%s", e.Term, vocab.NextIntervalLabel(e.Step, known))
	a.vocabInvalidate()
}
