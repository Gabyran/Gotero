package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/jrank"
	"gotero/internal/store"
)

func (a *App) jrankScopeLabel() string {
	cur := a.sig().cur.Peek()
	switch cur.kind {
	case "coll":
		return a.collName(cur.id)
	case "tag":
		return trf("标签「%s」", cur.name)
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
	bumpRev(a.set.jrank.sig())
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
	if a.jrank == nil || a.inTrash() {
		return
	}
	label := tr("更新期刊分区")
	b.Submenu(label, func(m *ui.Menu) {
		sel := tr("更新选中的条目")
		if len(ids) > 1 {
			sel = trf("更新选中的 %d 个条目", len(ids))
		}
		m.Item(sel).OnClick(func() { a.jrankUpdateSelection(ids) })
		scope := trf("更新「%s」全部条目", a.jrankScopeLabel())
		m.Item(scope).OnClick(a.jrankUpdateScope)
		m.Separator()
		m.Item(tr("清掉缓存重新查")).OnClick(func() { a.jrankRefresh(ids) })
		m.Item(tr("把分区写进「其他」字段")).OnClick(func() { a.jrankWriteExtraNow(ids) })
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

func (a *App) settingsBatch() {
	if a.jrank == nil {
		return
	}
	rev := a.set.jrank.sig()
	ui.Dynamic(func() {
		rev.Get()
		p := a.jrank.Batch()
		if p.Total == 0 {
			a.settingsHint(tr("选中条目右键可以更新一本或几本，这里可以整批更新当前分类或整个文库。"))
			ui.Button(trf("更新「%s」全部条目", a.jrankScopeLabel())).OnClick(a.jrankUpdateScope)
			return
		}
		title := trf("正在更新：%d/%d", p.Done, p.Total)
		switch {
		case !p.Running && p.Remaining > 0:
			title = trf("暂停了：%d/%d，还剩 %d 本", p.Done, p.Total, p.Remaining)
		case !p.Running:
			title = trf("上次更新完了：%d 本", p.Total)
		}
		ui.Text(title).Style(s.FontSize(settingsTextSize), s.FontWeight(s.Bold))
		ui.ProgressBar(float64(p.Done)/float64(max(1, p.Total))).Style(s.Width(320))
		detail := trf("查到 %d 本 · 没收录 %d 本 · 出错 %d 本", p.Found, p.Missing, p.Failed)
		if p.Current != "" && p.Running {
			detail += trf(" · 正在查 %s", p.Current)
		}
		ui.Text(detail).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
			if p.Running {
				ui.Button(tr("停下来")).OnClick(func() {
					a.jrank.CancelBatch()
					a.setStatus(tr("已暂停，可以随时继续"))
					bumpRev(rev)
				})
				return
			}
			if p.Remaining > 0 {
				ui.PrimaryButton(tr("继续")).OnClick(func() {
					a.jrank.ResumeBatch()
					bumpRev(rev)
				})
				ui.Button(tr("不要了")).OnClick(func() {
					a.jrank.DiscardBatch()
					a.setStatus(tr("这批不查了"))
					bumpRev(rev)
				})
				return
			}
			ui.Button(tr("再查一遍")).OnClick(a.jrankUpdateScope)
		})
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
