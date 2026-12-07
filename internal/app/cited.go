//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
	"gotero/internal/i18n"
	"gotero/internal/store"
)

const (
	prefCitedOn       = "cited.on"
	prefCitedCrossref = "cited.crossref"
	citedKind         = "cited"
	citedField        = "DOI"
)

func (a *App) startCitationCounts() {
	if a.st == nil {
		return
	}
	a.cited = citations.NewService(a.st, citations.NewClient(), func(drained bool) {
		a.onUI(func() { a.citedChanged(drained) })
	})
	a.cited.SetCrossref(a.citedCrossrefOn())
}

func (a *App) stopCitationCounts() {
	if a.cited != nil {
		a.cited.Close()
	}
}

func (a *App) citedOn() bool {
	return a.st != nil && a.st.PrefBool(prefCitedOn, true)
}

func (a *App) citedCrossrefOn() bool {
	return a.st != nil && a.st.PrefBool(prefCitedCrossref, true)
}

func (a *App) citedReady() bool {
	return a.cited != nil && a.citedOn()
}

func (a *App) citedChanged(drained bool) {
	if a.settingsWin != nil {
		a.settingsWin.Invalidate()
	}
	if a.win != nil {
		a.win.Update(func() {})
	}
	if a.cited != nil {
		if p := a.cited.Batch(); p.Running && p.Total > 0 {
			a.setStatus(fmt.Sprintf("正在更新被引次数 %d/%d", p.Done, p.Total))
		}
	}
	if !drained || !a.citedSortWait {
		return
	}
	a.citedSortWait = false
	if a.query != "" || a.lib.chosen.Len() > 1 || a.sortKeyFor(a.sort) != citedKind {
		return
	}
	keep := a.selID
	a.reload()
	if i, ok := a.index[keep]; ok {
		a.selectItem(i)
	}
	a.setStatus("被引次数查完了，已经重新排好")
}

func citedIsColumn(id string) bool {
	c, ok := columnByID(id)
	return ok && c.Kind == citedKind
}

func (a *App) citedQuery(r store.Row) citations.Query {
	return citations.Query{
		DOI:    strings.TrimSpace(a.rowExtra[r.ID].Fields[citedField]),
		Title:  r.Title,
		Author: citations.AuthorFamily(r.Creators),
		Year:   rowYear(r.Date),
	}
}

func (a *App) citedDetailQuery(d *store.Detail) citations.Query {
	q := citations.Query{
		DOI:   strings.TrimSpace(fieldValue(d.Fields, citedField)),
		Title: d.Title,
		Year:  rowYear(d.Date),
	}
	for _, cr := range d.Creators {
		if cr.Role != "" && cr.Role != "author" {
			continue
		}
		if cr.Last != "" {
			q.Author = cr.Last
		} else {
			q.Author = cr.Display()
		}
		break
	}
	return q
}

func (a *App) citedEntry(q citations.Query, front bool) citations.Entry {
	if a.cited == nil {
		return citations.Entry{}
	}
	if !a.citedOn() {
		return a.cited.Peek(q)
	}
	return a.cited.Get(q, front)
}

func (a *App) citedSetColumn(on bool) {
	if a.st == nil || a.columnVisible("citedCount") == on {
		return
	}
	if on {
		a.colOn["citedCount"] = true
	} else {
		delete(a.colOn, "citedCount")
	}
	a.saveColumns()
	a.tblCols = a.visibleColumns()
	a.loadRowExtras(a.items)
	a.dropHiddenSubSort()
}

func (a *App) citedAutoLookup(rows []store.Row) {
	if !a.citedReady() || len(rows) == 0 {
		return
	}
	qs := make([]citations.Query, 0, len(rows))
	for _, r := range rows {
		qs = append(qs, a.citedQuery(r))
	}
	a.cited.Request(qs)
}

func (a *App) citedPrepareSort(rows []store.Row, key string) {
	if !a.citedReady() || key != citedKind {
		return
	}
	qs := make([]citations.Query, 0, len(rows))
	for _, r := range rows {
		qs = append(qs, a.citedQuery(r))
	}
	if n := a.cited.Request(qs); n > 0 {
		a.citedSortWait = true
		a.setStatus(fmt.Sprintf("还有 %d 个条目在查被引次数，查完自动重排", n))
	}
}

func (a *App) citedCell(c *ui.Context, t *ui.Theme, r store.Row, muted ui.Color) {
	if a.cited == nil {
		return
	}
	e := a.citedEntry(a.citedQuery(r), false)
	color := t.Text
	if a.dimmed(r.ID) {
		color = muted
	}
	a.citedText(c, e, color, false)
}

func formatIntCommas(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var out []byte
	rem := len(s) % 3
	if rem > 0 {
		out = append(out, s[:rem]...)
	}
	for i := rem; i < len(s); i += 3 {
		if len(out) > 0 {
			out = append(out, ',')
		}
		out = append(out, s[i:i+3]...)
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func formatCitedCount(n int) string {
	if i18n.Current() == i18n.EnUS {
		return formatIntCommas(n)
	}
	return strconv.Itoa(n) + " 次"
}

func (a *App) citedText(c *ui.Context, e citations.Entry, muted ui.Color, detail bool) {
	if !detail {
		t := c.Theme()
		ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			switch e.Status {
			case citations.Pending:
				ui.Box(c).Size(24, 6).Radius(3).Background(t.SurfacePressed)
			case citations.Found:
				ui.Text(c, formatIntCommas(e.Count)).TextColor(muted).FontFeatures("tnum").TextAlign(ui.End).SingleLine()
			case citations.Missing, citations.Failed, citations.None:
				ui.Text(c, "—").TextColor(t.TextMuted).TextAlign(ui.End).SingleLine()
			}
		})
		return
	}
	switch e.Status {
	case citations.Pending:
		ui.Text(c, tr("查询中…")).TextColor(muted).SingleLine()
	case citations.Found:
		ui.Text(c, formatCitedCount(e.Count)).TextColor(muted).SingleLine()
	case citations.Missing, citations.Failed, citations.None:
		ui.Text(c, tr("暂无")).TextColor(muted).SingleLine()
	}
}

func (a *App) citedSortValue(r store.Row) string {
	if a.cited == nil {
		return ""
	}
	e := a.citedEntry(a.citedQuery(r), false)
	if e.Status != citations.Found {
		return ""
	}
	return fmt.Sprintf("%010d", e.Count)
}

func (a *App) citedStamp(e citations.Entry) string {
	if e.At.IsZero() {
		return ""
	}
	at := e.At.Local().Format("2006/1/2 15:04")
	if e.Source == "" {
		return tr("更新于 ") + at
	}
	return e.Source + " · " + tr("更新于 ") + at
}

func (a *App) citedInfoRow(c *ui.Context, t *ui.Theme) {
	if a.cited == nil || !a.citedOn() || a.detail == nil || a.detail.ID == 0 {
		return
	}
	q := a.citedDetailQuery(a.detail)
	if q.Key() == "" {
		return
	}
	e := a.citedEntry(q, true)
	ui.Grid(c).ColumnTracks(ui.Fixed(infoLabelColWidth()), ui.Fr(1)).GapX(10).Children(func() {
		ui.Text(c, tr("被引次数")).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.End).JustifySelf(ui.End)
		ui.Column(c).MinWidth(0).Gap(1).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				a.citedText(c, e, t.Text, true)
				a.citedRefreshButton(c, t, a.detail.ID, q)
			})
			if stamp := a.citedStamp(e); stamp != "" {
				ui.Text(c, stamp).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
			}
		})
	})
}

func (a *App) citedRefreshButton(c *ui.Context, t *ui.Theme, id int64, q citations.Query) {
	b := ui.ButtonBase(c.Key(fmt.Sprintf("cited-refresh-%d", id))).Padding(2, 6).Radius(4).
		AlignItems(ui.Center).Label(tr("刷新被引次数"))
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Text(c, tr("刷新")).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
	if b.Clicked() {
		a.cited.Refresh([]citations.Query{q})
		a.setStatus(tr("开始重新查这个条目的被引次数"))
	}
}

func (a *App) citedQueriesFor(ids []int64) []citations.Query {
	if a.st == nil || len(ids) == 0 {
		return nil
	}
	extras, err := a.st.RowExtras(ids, []string{citedField}, false, false)
	if err != nil {
		a.setStatus(err.Error())
		return nil
	}
	qs := make([]citations.Query, 0, len(ids))
	for _, id := range ids {
		r, ok := a.rowByID(id)
		if !ok {
			continue
		}
		qs = append(qs, citations.Query{
			DOI:    strings.TrimSpace(extras[id].Fields[citedField]),
			Title:  r.Title,
			Author: citations.AuthorFamily(r.Creators),
			Year:   rowYear(r.Date),
		})
	}
	return qs
}

func (a *App) citedUpdate(ids []int64) {
	if a.cited == nil {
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
		a.setStatus("选中的条目没有 DOI，也对不上标题和年份，查不了")
		return
	}
	a.cited.StartBatch(qs)
	a.setStatus(fmt.Sprintf("开始更新 %d 个条目的被引次数，右边状态栏能看进度", n))
}

func (a *App) citedUpdateScope() {
	ids := make([]int64, 0, len(a.all))
	for _, r := range a.all {
		ids = append(ids, r.ID)
	}
	a.citedUpdate(ids)
}

func (a *App) citedItemMenu(b *itemMenuBuild, ids []int64) {
	if a.cited == nil || a.inTrash() {
		return
	}
	b.Submenu("更新被引次数", func(m *ui.Menu) {
		label := "更新这个条目"
		if len(ids) > 1 {
			label = fmt.Sprintf("更新选中的 %d 个条目", len(ids))
		}
		if m.Item(label).Chosen() {
			a.afterBuild(func() { a.citedUpdate(ids) })
		}
		if m.Item("更新当前列表里全部条目").Chosen() {
			a.afterBuild(func() { a.citedUpdateScope() })
		}
		m.Separator()
		if m.Item("重新查一遍（忽略缓存）").Chosen() {
			a.afterBuild(func() { a.citedRefreshNow(ids) })
		}
	})
}

func (a *App) citedRefreshNow(ids []int64) {
	if a.cited == nil {
		return
	}
	qs := a.citedQueriesFor(ids)
	if n := a.cited.Refresh(qs); n == 0 {
		a.setStatus("选中的条目没有能查的 DOI 或标题")
		return
	}
	a.setStatus("重新查这些条目的被引次数")
}
