package app

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
)

func (a *App) settingsCited() {
	if a.st == nil {
		return
	}
	cross := ui.NewSignal(a.citedCrossrefOn())
	ui.Watch(func() int { return a.sig().prefsRev.Get() }, func(int, int) {
		cross.Set(a.citedCrossrefOn())
	})

	a.settingsCap(tr("怎么查"), nil)
	a.settingsCard(func() {
		a.settingsSwitchRow(
			tr("同时看 Crossref"),
			tr("两个来源取大的"),
			cross,
			func(on bool) {
				if a.st != nil {
					_ = a.st.SetPref(prefCitedCrossref, strconv.FormatBool(on))
				}
				if a.cited != nil {
					a.cited.SetCrossref(on)
				}
			},
		)
	})

	a.settingsCap(tr("全部更新"), nil)
	a.settingsCitedBatch()
}

func (a *App) settingsCitedBatch() {
	rev := a.citedRevSig()
	a.settingsCard(func() {
		ui.Dynamic(func() {
			rev.Get()
			var p citations.Progress
			if a.cited != nil {
				p = a.cited.Batch()
			}
			if p.Total == 0 {
				a.settingsRow(
					tr("更新整个文库"),
					tr("选中条目右键也能更新，这里可以一次把整个文库都过一遍。"),
					func() {
						ui.Button(tr("立即更新全部")).OnClick(a.citedUpdateAll)
					},
				)
			} else {
				a.settingsCitedBatchRow(p)
			}
		})
		a.settingsRowSep()
		ui.Row().Style(s.Align(s.Center), s.Padding(spacePair, spaceInset), s.MinHeight(40)).Children(func() {
			ui.Text(tr("查过的会记住 30 天，过期了自己悄悄更新。断网不会弹错，列里显示「—」")).
				Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MinWidth(0))
		})
	})
}

func (a *App) settingsCitedBatchRow(p citations.Progress) {
	title := trf("正在更新：%s / %s", formatIntCommas(p.Done), formatIntCommas(p.Total))
	switch {
	case !p.Running && p.Remaining > 0:
		title = trf("停下了：%s / %s，还剩 %s 个", formatIntCommas(p.Done), formatIntCommas(p.Total), formatIntCommas(p.Remaining))
	case !p.Running:
		title = trf("上次更新完了：%s 个条目", formatIntCommas(p.Total))
	}
	detail := trf("查到 %d 个 · 没有 %d 个 · 出错 %d 个", p.Found, p.Missing, p.Failed)
	if p.Current != "" && p.Running {
		detail += trf(" · 正在查 %s", p.Current)
	}

	ui.Column().Style(s.Gap(spaceGroup), s.Padding(spacePair, spaceInset, spaceInset, spaceInset)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(spacePair)).Children(func() {
			ui.Column().Style(s.Gap(spaceTight), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(title).Style(s.FontSize(14), s.FontWeight(500))
				ui.Text(detail).Style(s.FontSize(settingsRowDesc), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			})
			if p.Running {
				ui.Button(tr("停下来")).OnClick(func() {
					if a.cited != nil {
						a.cited.CancelBatch()
					}
					a.setStatus(tr("已停下，可以随时再点更新"))
					bumpRev(a.citedRevSig())
				})
			} else {
				ui.Button(tr("再更新一遍")).OnClick(a.citedUpdateAll)
			}
		})
		ui.ProgressBar(float64(p.Done)/float64(max(1, p.Total))).
			Style(s.Width(s.Fill), s.Height(4), s.Background(s.Palette.SurfacePressed))
	})
}

func (a *App) citedUpdateAll() {
	if a.cited == nil {
		return
	}
	ids := make([]int64, 0, len(a.all))
	for _, r := range a.all {
		ids = append(ids, r.ID)
	}
	if len(ids) == 0 {
		a.setStatus(tr("文库里还没有条目"))
		return
	}
	qs := a.citedQueriesFor(ids)
	n := 0
	for _, q := range qs {
		if q.Key() != "" {
			n++
		}
	}
	if n == 0 {
		a.setStatus(tr("这些条目都没有 DOI，也对不上标题，查不了"))
		return
	}
	a.cited.StartBatch(qs)
	bumpRev(a.citedRevSig())
	a.setStatus(trf("开始更新 %d 个条目的被引次数", n))
}

func (a *App) citedBatchRunning() (int, int, bool) {
	if a.cited == nil {
		return 0, 0, false
	}
	p := a.cited.Batch()
	return p.Done, p.Total, p.Running
}
