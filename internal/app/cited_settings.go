package app

import (
	"github.com/egoist/mygo/ui"
)

func (a *App) settingsCited(c *ui.Context) {
	if a.st == nil {
		return
	}
	a.settingsSection(c, tr("被引次数"))
	a.settingsHint(c, tr("用不需要密钥的公开数据（OpenAlex，可选再叠一个 Crossref），查每个条目被引用了多少次。有 DOI 的按 DOI 查；没有 DOI 的按标题、第一作者和年份去匹配，对不上就空着，宁可没有也不硬凑。"))
	on := a.citedOn()
	if ui.Checkbox(c, &on, tr("在列表里显示「被引次数」列，并自动查询")).FontSize(settingsTextSize).Changed() {
		a.setBoolPref(prefCitedOn, on)
		a.citedSetColumn(on)
		if on {
			a.citedAutoLookup(a.all)
		}
		a.refreshCells()
	}
	cross := a.citedCrossrefOn()
	if ui.Checkbox(c, &cross, tr("同时看 Crossref 的引用数，两个来源取大的")).FontSize(settingsTextSize).Changed() {
		a.setBoolPref(prefCitedCrossref, cross)
		if a.cited != nil {
			a.cited.SetCrossref(cross)
		}
	}
	a.settingsHint(c, tr("查过的条目会记住 30 天，过期后自己悄悄更新。连不上网不会弹错，列里只显示「暂无」。"))
	a.settingsSection(c, tr("全部更新"))
	a.settingsCitedBatch(c)
}

func (a *App) settingsCitedBatch(c *ui.Context) {
	t := c.Theme()
	if a.cited == nil {
		return
	}
	p := a.cited.Batch()
	if p.Total == 0 {
		a.settingsHint(c, tr("选中条目右键也能更新，这里可以一次把整个文库都过一遍。"))
		if ui.Button(c, tr("立即更新全部")).Clicked() {
			a.citedUpdateAll()
		}
		return
	}
	title := trf("正在更新：%d/%d", p.Done, p.Total)
	switch {
	case !p.Running && p.Remaining > 0:
		title = trf("停下了：%d/%d，还剩 %d 个", p.Done, p.Total, p.Remaining)
	case !p.Running:
		title = trf("上次更新完了：%d 个条目", p.Total)
	}
	ui.Text(c, title).FontSize(settingsTextSize).Bold()
	ui.Progress(c, float64(p.Done)/float64(max(1, p.Total))).Width(320)
	detail := trf("查到 %d 个 · 没有 %d 个 · 出错 %d 个", p.Found, p.Missing, p.Failed)
	if p.Current != "" && p.Running {
		detail += trf(" · 正在查 %s", p.Current)
	}
	ui.Text(c, detail).FontSize(11).TextColor(t.TextMuted).SingleLine()
	if p.Running {
		if ui.Button(c, tr("停下来")).Clicked() {
			a.cited.CancelBatch()
			a.setStatus(tr("已停下，可以随时再点更新"))
		}
		return
	}
	if ui.Button(c, tr("再更新一遍")).Clicked() {
		a.citedUpdateAll()
	}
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
