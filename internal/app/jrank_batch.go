//go:build mygo_v0_pending

package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/jrank"
	"gotero/internal/store"
)

func (a *App) jrankScopeLabel() string {
	switch a.cur.kind {
	case "coll":
		return a.collName(a.cur.id)
	case "tag":
		return trf("标签「%s」", a.cur.name)
	case "search":
		return tr("这个搜索")
	}
	return tr("整个文库")
}

func (a *App) jrankScopeVenues() []jrank.Venue {
	if a.st == nil || len(a.all) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(a.all))
	for _, r := range a.all {
		ids = append(ids, r.ID)
	}
	extras, err := a.st.RowExtras(ids, jrankVenueFields, false, false)
	if err != nil {
		a.setStatus(err.Error())
		return nil
	}
	out := make([]jrank.Venue, 0, len(ids))
	for _, r := range a.all {
		if v := a.jrankVenueOf(r.Type, extras[r.ID].Fields); v.Name != "" {
			out = append(out, v)
		}
	}
	return out
}

func (a *App) jrankVenuesFor(ids []int64) []jrank.Venue {
	if a.st == nil || len(ids) == 0 {
		return nil
	}
	extras, err := a.st.RowExtras(ids, jrankVenueFields, false, false)
	if err != nil {
		a.setStatus(err.Error())
		return nil
	}
	out := make([]jrank.Venue, 0, len(ids))
	for _, id := range ids {
		r, ok := a.rowByID(id)
		if !ok {
			continue
		}
		if v := a.jrankVenueOf(r.Type, extras[id].Fields); v.Name != "" {
			out = append(out, v)
		}
	}
	return out
}

func (a *App) rowByID(id int64) (store.Row, bool) {
	for _, r := range a.all {
		if r.ID == id {
			return r, true
		}
	}
	return store.Row{}, false
}

func (a *App) jrankKickBatch(venues []jrank.Venue, ids []int64, what string) {
	if a.jrank == nil {
		return
	}
	if !a.jrankReady() {
		a.openJournalRankSettings()
		a.setStatus(tr("期刊分区要先在设置里开一个数据源"))
		return
	}
	if len(venues) == 0 {
		a.setStatus(trf("%s里没有能查的期刊名", what))
		return
	}
	if a.jrankExtraOn() {
		a.set.jrank.extraQueue = append(a.set.jrank.extraQueue, ids...)
	}
	a.jrank.StartBatch(venues)
	a.setStatus(trf("开始更新 %d 本期刊的分区，可以在设置的「期刊分区」里看进度", len(venues)))
}

func (a *App) jrankUpdateSelection(ids []int64) {
	venues := a.jrankVenuesFor(ids)
	a.jrankKickBatch(venues, ids, tr("选中的条目"))
}

func (a *App) jrankUpdateScope() {
	venues := a.jrankScopeVenues()
	ids := make([]int64, 0, len(a.all))
	for _, r := range a.all {
		ids = append(ids, r.ID)
	}
	a.jrankKickBatch(venues, ids, a.jrankScopeLabel())
}

func (a *App) jrankItemMenu(b *itemMenuBuild, ids, top []int64) {
	if a.jrank == nil {
		return
	}
	label := tr("更新期刊分区")
	if a.inTrash() {
		return
	}
	b.Submenu(label, func(m *ui.Menu) {
		sel := tr("更新选中的条目")
		if len(ids) > 1 {
			sel = trf("更新选中的 %d 个条目", len(ids))
		}
		if m.Item(sel).Chosen() {
			a.afterBuild(func() { a.jrankUpdateSelection(ids) })
		}
		scope := trf("更新「%s」全部条目", a.jrankScopeLabel())
		if m.Item(scope).Chosen() {
			a.afterBuild(func() { a.jrankUpdateScope() })
		}
		m.Separator()
		if m.Item(tr("清掉缓存重新查")).Chosen() {
			a.afterBuild(func() { a.jrankRefresh(ids) })
		}
		if m.Item(tr("把分区写进「其他」字段")).Chosen() {
			a.afterBuild(func() { a.jrankWriteExtraNow(ids) })
		}
	})
}

func (a *App) jrankRefresh(ids []int64) {
	if a.jrank == nil {
		return
	}
	venues := a.jrankVenuesFor(ids)
	if len(venues) == 0 {
		a.setStatus(tr("选中的条目没有期刊名"))
		return
	}
	n := a.jrank.RefreshVenues(venues)
	a.setStatus(trf("重新查 %d 本期刊", n))
}

func (a *App) jrankAutoLookupWanted() bool {
	return a.jrank != nil && a.jrankReady() && a.jrankAuto()
}

func (a *App) jrankAutoLookup(rows []store.Row) {
	if a.jrank == nil || !a.jrankAuto() || !a.jrankReady() {
		return
	}
	venues := a.jrankRowVenues(rows)
	if len(venues) == 0 {
		return
	}
	a.jrank.RequestVenues(venues)
}

func (a *App) settingsBatch(c *ui.Context, t *ui.Theme) {
	if a.jrank == nil {
		return
	}
	p := a.jrank.Batch()
	if p.Total == 0 {
		a.settingsHint(c, tr("选中条目右键可以更新一本或几本，这里可以整批更新当前分类或整个文库。"))
		if ui.Button(c, trf("更新「%s」全部条目", a.jrankScopeLabel())).Clicked() {
			a.jrankUpdateScope()
		}
		return
	}
	title := trf("正在更新：%d/%d", p.Done, p.Total)
	switch {
	case !p.Running && p.Remaining > 0:
		title = trf("暂停了：%d/%d，还剩 %d 本", p.Done, p.Total, p.Remaining)
	case !p.Running:
		title = trf("上次更新完了：%d 本", p.Total)
	}
	ui.Text(c, title).FontSize(settingsTextSize).Bold()
	ui.Progress(c, float64(p.Done)/float64(max(1, p.Total))).Width(320)
	detail := trf("查到 %d 本 · 没收录 %d 本 · 出错 %d 本", p.Found, p.Missing, p.Failed)
	if p.Current != "" && p.Running {
		detail += trf(" · 正在查 %s", p.Current)
	}
	ui.Text(c, detail).FontSize(11).TextColor(t.TextMuted).SingleLine()
	ui.Row(c).Gap(8).Children(func() {
		if p.Running {
			if ui.Button(c, tr("停下来")).Clicked() {
				a.jrank.CancelBatch()
				a.setStatus(tr("已暂停，可以随时继续"))
			}
			return
		}
		if p.Remaining > 0 {
			if ui.PrimaryButton(c, tr("继续")).Clicked() {
				a.jrank.ResumeBatch()
			}
			if ui.Button(c, tr("不要了")).Clicked() {
				a.jrank.DiscardBatch()
				a.setStatus(tr("这批不查了"))
			}
			return
		}
		if ui.Button(c, tr("再查一遍")).Clicked() {
			a.jrankUpdateScope()
		}
	})
}

func (a *App) jrankVenueChanged(id int64, field string) {
	if a.jrank == nil || !a.jrankAuto() || !a.jrankReady() {
		return
	}
	switch field {
	case "publicationTitle", "proceedingsTitle", "conferenceName", "ISSN":
	default:
		return
	}
	if v := a.jrankVenuesFor([]int64{id}); len(v) > 0 {
		a.jrank.RequestVenues(v)
	}
}
