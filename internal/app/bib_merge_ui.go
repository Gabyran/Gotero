package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/bibmerge"
	"gotero/internal/i18n"
)

const (
	bibMergeFieldWidth     = 96
	bibMergeWideFieldWidth = 132
	bibMergeOldWidth       = 200
	bibMergeCheckWidth     = 16
	bibMergeValueRunes     = 280
)

func (a *App) showBibMerge(m *bibMergeSession) {
	a.imp.merge = m
	bumpRev(a.imp.sig(a).mergeRev)
	if a.win == nil {
		return
	}
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     bibMergeTitle(m),
		Width:     820,
		Height:    620,
		MinWidth:  640,
		MinHeight: 480,
		Parent:    a.win,
		Modal:     true,
		Content:   ui.View(a.bibMergeView),
	})
	a.imp.mergeWin = w
	w.OnClosed(func() {
		if a.imp.mergeWin == w {
			a.bibMergeClosed()
		}
	})
	w.Show()
	w.Focus()
}

func bibMergeTitle(m *bibMergeSession) string {
	return trf("合并 %s", m.job.name)
}

func (a *App) bibMergeView() {
	a.useTheme()
	a.langScope(func() {
		ui.DynamicOn(a.imp.sig(a).mergeRev.Get, func(int) {
			if m := a.imp.merge; m != nil {
				a.bibMergeBody(m)
			}
		})
	})
}

func (a *App) bibMergeBody(m *bibMergeSession) {
	settled := func() string {
		switch m.phase.Get() {
		case bibMergeDone, bibMergeUndone:
			return m.phase.Get()
		}
		return bibMergeReview
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.DynamicOn(settled, func(phase string) {
			a.bibMergeHeader(m, phase)
			a.bibMergeList(m, phase)
			a.bibMergeFooter(m, phase)
		})
	})
}

func (a *App) bibMergeHeader(m *bibMergeSession, phase string) {
	title, sub := bibMergeTitle(m), bibMergeSummary(m.plan)
	switch phase {
	case bibMergeDone:
		title, sub = tr("合并完成"), bibMergeResultText(m.outcome)
	case bibMergeUndone:
		title, sub = tr("已撤销合并"), bibMergeUndoText(m.outcome)
	}
	busy := func() bool { return m.phase.Get() == bibMergeBusy }
	ui.Row().Style(s.Width(s.Fill), s.Padding(spaceInset, spaceEdge), s.Align(s.Center), s.Gap(spaceGroup), s.NoShrink(true),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
			ui.Text(title).Style(s.Font(settingsTitleFont), s.FontSize(17), s.FontWeight(600), s.SingleLine(true))
			ui.Text(sub).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		if phase == bibMergeReview && len(m.plan.Updates) > 0 {
			ui.Button(tr("全部采用 .bib")).Disabled(busy).OnClick(func() { m.pickAll(true) })
			ui.Button(tr("全部保留文库")).Disabled(busy).OnClick(func() { m.pickAll(false) })
		}
	})
}

func (a *App) bibMergeList(m *bibMergeSession, phase string) {
	var shown []int
	for u := range m.plan.Updates {
		if phase == bibMergeReview || phase == bibMergeDone && len(bibMergeShown(m, u, phase)) > 0 {
			shown = append(shown, u)
		}
	}
	if len(shown) == 0 {
		ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(bibMergeEmptyText(phase)).Style(s.FontSize(12.5), s.TextColor(s.Palette.TextMuted))
		})
		return
	}
	ui.List(func() []int { return shown }, func(u int) int { return u }, func(u int, _ ui.ListRow) {
		a.bibMergeCard(m, u, phase)
	}).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Padding(spaceInset, spaceEdge), s.Gap(spacePair)).Key("bib-merge-list")
}

func bibMergeShown(m *bibMergeSession, u int, phase string) []int {
	var out []int
	for c := range m.plan.Updates[u].Changes {
		if phase == bibMergeReview || m.picks[u][c].Peek() && m.wasApplied(u, c) {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) bibMergeCard(m *bibMergeSession, u int, phase string) {
	update := m.plan.Updates[u]
	ui.Column().Style(s.Width(s.Fill), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Radius(8),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(marginStyle.Separator)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Text(update.Title).Style(s.FontSize(13), s.FontWeight(600), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
			ui.Text(bibMergeMatchText(update.Match)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		})
		for _, c := range bibMergeShown(m, u, phase) {
			bibMergeRow(m, u, c, phase)
		}
	})
}

func bibMergeRow(m *bibMergeSession, u, c int, phase string) {
	change, pick := m.plan.Updates[u].Changes[c], m.picks[u][c]
	name := bibMergeFieldName(change)
	muted := s.TextColor(s.Palette.TextMuted)
	ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
		if phase == bibMergeReview {
			ui.Checkbox(pick, "").Label(name).Disabled(func() bool { return m.phase.Get() == bibMergeBusy }).
				Style(s.Width(bibMergeCheckWidth), s.Margin(spaceHair, 0, 0, 0), s.NoShrink(true))
		}
		ui.Text(name).Style(s.FontSize(12.5), s.Width(bibMergeNameWidth()), s.NoShrink(true), s.SingleLine(true), muted)
		ui.Text(bibMergeOldText(change)).Style(s.FontSize(12.5), s.MaxWidth(bibMergeOldWidth), s.NoShrink(true), s.SingleLine(true), muted)
		ui.Text("→").Style(s.FontSize(12.5), s.NoShrink(true), muted)
		ui.Text(bibMergeNewText(change)).Style(s.FontSize(12.5), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontWeight(500),
			s.TextColor(func() s.Color {
				if pick.Get() {
					return s.Palette.Accent
				}
				return s.Palette.TextMuted
			}))
	})
}

func (a *App) bibMergeFooter(m *bibMergeSession, phase string) {
	busy := func() bool { return m.phase.Get() == bibMergeBusy }
	hint := ""
	if phase == bibMergeReview {
		hint = tr("已有引用键保持不变，合并后可撤销")
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(spacePair, spaceEdge), s.Gap(spaceGroup), s.Align(s.Center), s.NoShrink(true),
		s.Background(marginStyle.Margin), s.BorderWidth(1, 0, 0, 0), s.BorderColor(marginStyle.Separator)).Children(func() {
		ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Show(func() bool { return m.failure.Get() != "" }, func() {
				ui.Text(m.failure).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.SingleLine(true))
			}, func() {
				ui.Text(hint).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
		})
		switch phase {
		case bibMergeReview:
			label := tr("合并")
			if m.plan.NewTop > 0 {
				label = tr("合并并导入")
			}
			ui.Button(tr("取消")).Disabled(busy).OnClick(a.closeBibMerge)
			ui.PrimaryButton(label).Disabled(func() bool { return busy() || !m.hasWork() }).OnClick(func() { a.applyBibMerge(m) })
		case bibMergeDone:
			ui.Button(tr("撤销合并")).Disabled(busy).OnClick(func() { a.undoBibMerge(m) })
			ui.PrimaryButton(tr("完成")).Disabled(busy).OnClick(a.closeBibMerge)
		default:
			ui.PrimaryButton(tr("完成")).OnClick(a.closeBibMerge)
		}
	})
}

func bibMergeSummary(plan bibmerge.Plan) string {
	var parts []string
	if n := len(plan.Updates); n > 0 {
		parts = append(parts, trf("%d 个条目有更新", n))
	}
	if plan.NewTop > 0 {
		parts = append(parts, trf("%d 个新条目", plan.NewTop))
	}
	if plan.Same > 0 {
		parts = append(parts, trf("%d 个无变化", plan.Same))
	}
	return strings.Join(parts, " · ")
}

func bibMergeResultText(out bibMergeOutcome) string {
	text := trf("已更新 %d 个条目，新增 %d 个条目", len(out.changes.Applied), out.added)
	if n := out.changes.Skipped; n > 0 {
		text += tr("；") + trf("%d 处在合并前已有新修改，未覆盖", n)
	}
	return text
}

func bibMergeUndoText(out bibMergeOutcome) string {
	text := tr("文库已恢复到合并前")
	if out.added > 0 {
		text += tr("；") + trf("%d 个新条目已移到回收站", out.added)
	}
	if out.kept > 0 {
		text += tr("；") + trf("%d 处在合并后又有修改，已保留", out.kept)
	}
	return text
}

func bibMergeEmptyText(phase string) string {
	switch phase {
	case bibMergeDone:
		return tr("没有更新已有条目")
	case bibMergeUndone:
		return tr("可以重新导入该文件，再次选择要合并的字段")
	}
	return tr("已有条目均为最新，没有需要合并的字段")
}

func bibMergeMatchText(match bibmerge.Match) string {
	switch match {
	case bibmerge.ByCitationKey:
		return tr("引用键匹配")
	case bibmerge.ByDOI:
		return tr("DOI 匹配")
	}
	return tr("标题匹配")
}

func bibMergeFieldName(change bibmerge.Change) string {
	switch change.Field {
	case "creators":
		return roleName(change.Label)
	case "citationKey":
		return tr("引用键")
	}
	return fieldName(change.Field)
}

func bibMergeNameWidth() float32 {
	if i18n.Current() == i18n.ZhCN {
		return bibMergeFieldWidth
	}
	return bibMergeWideFieldWidth
}

func bibMergeOldText(change bibmerge.Change) string {
	if change.Old == "" {
		return tr("空")
	}
	return bibMergeClip(change.Old)
}

func bibMergeNewText(change bibmerge.Change) string {
	if change.Field == "extra" && change.Label != "" {
		return bibMergeClip(fmt.Sprintf("%s: %s", change.Label, change.New))
	}
	return bibMergeClip(change.New)
}

func bibMergeClip(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= bibMergeValueRunes {
		return string(runes)
	}
	return string(runes[:bibMergeValueRunes]) + "…"
}
