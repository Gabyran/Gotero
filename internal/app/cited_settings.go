package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
)

func (a *App) settingsCited(c *ui.Context) {
	if a.st == nil {
		return
	}
	a.settingsHead(c, tr("被引次数"), tr("用免费的 OpenAlex 数据查每篇被引用了多少次，不用密钥。"))

	a.settingsCard(c, func() {
		on := a.citedOn()
		if a.settingsSwitchRow(c, "cited-on",
			tr("在列表里显示「被引次数」列"),
			tr("有 DOI 的按 DOI 查，没有的按标题、作者和年份对；对不上就空着"),
			&on) {
			a.setBoolPref(prefCitedOn, on)
			a.citedSetColumn(on)
			if on {
				a.citedAutoLookup(a.all)
			}
			a.refreshCells()
		}
		a.settingsRowSep(c)
		cross := a.citedCrossrefOn()
		if a.settingsSwitchRow(c, "cited-crossref",
			tr("同时看 Crossref"),
			tr("两个来源取大的"),
			&cross) {
			a.setBoolPref(prefCitedCrossref, cross)
			if a.cited != nil {
				a.cited.SetCrossref(cross)
			}
		}
	})

	a.settingsCap(c, tr("全部更新"), nil)
	a.settingsCitedBatch(c)
}

func (a *App) settingsCitedBatch(c *ui.Context) {
	t := c.Theme()
	var p citations.Progress
	if a.cited != nil {
		p = a.cited.Batch()
	}
	a.settingsCard(c, func() {
		if p.Total == 0 {
			a.settingsRow(c,
				tr("更新整个文库"),
				tr("选中条目右键也能更新，这里可以一次把整个文库都过一遍。"),
				func() {
					if ui.Button(c.Key("cited-update-all"), tr("立即更新全部")).Clicked() {
						a.citedUpdateAll()
					}
				},
			)
		} else {
			a.settingsCitedBatchRow(c, p)
		}
		a.settingsRowSep(c)
		ui.Row(c).AlignItems(ui.Center).Padding(10, 14).MinHeight(40).Children(func() {
			ui.Text(c, tr("查过的会记住 30 天，过期了自己悄悄更新。断网不会弹错，列里显示「暂无」")).
				FontSize(settingsRowDesc).TextColor(t.TextMuted).Grow(1).MinWidth(0)
		})
	})
}

func (a *App) settingsCitedBatchRow(c *ui.Context, p citations.Progress) {
	t := c.Theme()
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

	ui.Column(c).Gap(8).Padding(12, 14, 14, 14).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, title).FontSize(14).FontWeight(500)
				ui.Text(c, detail).FontSize(settingsRowDesc).TextColor(t.TextMuted).SingleLine()
			})
			if p.Running {
				if ui.Button(c.Key("cited-stop-batch"), tr("停下来")).Clicked() {
					if a.cited != nil {
						a.cited.CancelBatch()
					}
					a.setStatus(tr("已停下，可以随时再点更新"))
				}
			} else {
				if ui.Button(c.Key("cited-update-again"), tr("再更新一遍")).Clicked() {
					a.citedUpdateAll()
				}
			}
		})
		ui.Progress(c, float64(p.Done)/float64(max(1, p.Total))).
			FillWidth().Height(4).Background(t.SurfacePressed)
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
	a.setStatus(trf("开始更新 %d 个条目的被引次数", n))
}

func (a *App) citedBatchRunning() (int, int, bool) {
	if a.cited == nil {
		return 0, 0, false
	}
	p := a.cited.Batch()
	return p.Done, p.Total, p.Running
}
