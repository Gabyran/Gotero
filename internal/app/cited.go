package app

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/citations"
	"gotero/internal/i18n"
	"gotero/internal/store"
	"gotero/model"
)

const (
	prefCitedOn       = "cited.on"
	prefCitedCrossref = "cited.crossref"
	citedKind         = "cited"
	citedField        = "DOI"
)

var (
	citedRevMu  sync.Mutex
	citedRevMap = map[*App]*ui.Signal[int]{}
)

func (a *App) citedRevSig() *ui.Signal[int] {
	h := a.hostApp()
	citedRevMu.Lock()
	defer citedRevMu.Unlock()
	sig := citedRevMap[h]
	if sig == nil {
		sig = ui.NewSignal(0)
		citedRevMap[h] = sig
	}
	return sig
}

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
	bumpRev(a.citedRevSig())
	if a.cited != nil {
		if p := a.cited.Batch(); p.Running && p.Total > 0 {
			a.setStatus(fmt.Sprintf("正在更新被引次数 %d/%d", p.Done, p.Total))
		}
	}
	if !drained {
		return
	}
	a.eachWindow(func(w *App) {
		if !w.citedSortWait {
			return
		}
		w.citedSortWait = false
		if w.sig().query.Peek() != "" || len(w.chosenIDs()) > 1 || w.sortKeyFor(w.sort) != citedKind {
			return
		}
		keep := w.sig().selID.Peek()
		w.reload()
		if i, ok := w.index[keep]; ok {
			w.selectItem(i)
		}
		w.setStatus("被引次数查完了，已经重新排好")
	})
}

func citedIsColumn(id string) bool {
	c, ok := columnByID(id)
	return ok && c.Kind == citedKind
}

func citedYear(date string) string {
	if y := rowYear(date); y != "" {
		return y
	}
	for i := 0; i+4 <= len(date); i++ {
		sub := date[i : i+4]
		ok := true
		for j := 0; j < 4; j++ {
			if sub[j] < '0' || sub[j] > '9' {
				ok = false
				break
			}
		}
		if ok {
			return sub
		}
	}
	return ""
}

func citedFieldVal(fields []model.Field, name string) string {
	if v := fieldValue(fields, name); v != "" {
		return v
	}
	for _, f := range fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func (a *App) citedQuery(r store.Row) citations.Query {
	return citations.Query{
		DOI:    strings.TrimSpace(a.rowExtra[r.ID].Fields[citedField]),
		Title:  r.Title,
		Author: citations.AuthorFamily(r.Creators),
		Year:   citedYear(r.Date),
	}
}

func (a *App) citedDetailQuery(d *store.Detail) citations.Query {
	q := citations.Query{
		DOI:   strings.TrimSpace(citedFieldVal(d.Fields, citedField)),
		Title: d.Title,
		Year:  citedYear(d.Date),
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
	a.loadRowExtras(a.sig().items.Peek())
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

func (a *App) citedCell(t *ui.Theme, r store.Row, muted s.Color) {
	if a.cited == nil {
		return
	}
	rev := a.citedRevSig()
	color := s.Palette.Text
	if a.dimmed(r.ID) {
		color = muted
	}
	q := a.citedQuery(r)
	ui.Dynamic(func() {
		rev.Get()
		e := a.citedEntry(q, false)
		a.citedText(e, color, false)
	})
}

func formatIntCommas(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	str := strconv.Itoa(n)
	if len(str) <= 3 {
		if neg {
			return "-" + str
		}
		return str
	}
	var out []byte
	rem := len(str) % 3
	if rem > 0 {
		out = append(out, str[:rem]...)
	}
	for i := rem; i < len(str); i += 3 {
		if len(out) > 0 {
			out = append(out, ',')
		}
		out = append(out, str[i:i+3]...)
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

func (a *App) citedText(e citations.Entry, muted s.Color, detail bool) {
	if !detail {
		ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Justify(s.End), s.Align(s.Center)).Children(func() {
			switch e.Status {
			case citations.Pending:
				ui.Box().Style(s.Width(24), s.Height(6), s.Radius(3), s.Background(s.Palette.SurfacePressed))
			case citations.Found:
				ui.Text(formatIntCommas(e.Count)).Style(s.TextColor(muted), s.FontFeatures("tnum"), s.TextAlign(s.End), s.SingleLine(true))
			case citations.Missing, citations.Failed, citations.None:
				ui.Text("—").Style(s.TextColor(s.Palette.TextMuted), s.TextAlign(s.End), s.SingleLine(true))
			}
		})
		return
	}
	switch e.Status {
	case citations.Pending:
		ui.Text(tr("查询中…")).Style(s.TextColor(muted), s.SingleLine(true))
	case citations.Found:
		ui.Text(formatCitedCount(e.Count)).Style(s.TextColor(muted), s.SingleLine(true))
	case citations.Missing, citations.Failed, citations.None:
		ui.Text(tr("暂无")).Style(s.TextColor(muted), s.SingleLine(true))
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

func (a *App) citedInfoRow(t *ui.Theme) {
	rev := a.citedRevSig()
	sg := a.sig()
	ui.Dynamic(func() {
		rev.Get()
		sg.prefsRev.Get()
		d := sg.detail.Get()
		if a.cited == nil || !a.citedOn() || d == nil || d.ID == 0 {
			return
		}
		q := a.citedDetailQuery(d)
		if q.Key() == "" {
			return
		}
		e := a.citedEntry(q, true)
		ui.Box().Style(s.Columns(s.Tracks(s.Fixed(infoLabelColWidth()), s.Fr(1))), s.GapX(spaceGroup)).Children(func() {
			ui.Text(tr("被引次数")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.End), s.JustifySelf(s.End))
			ui.Column().Style(s.MinWidth(0), s.Gap(0)).Children(func() {
				ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
					a.citedText(e, s.Palette.Text, true)
					a.citedRefreshButton(q)
				})
				if stamp := a.citedStamp(e); stamp != "" {
					ui.Text(stamp).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				}
			})
		})
	})
}

func (a *App) citedRefreshButton(q citations.Query) {
	ui.ButtonBase().Style(
		s.Padding(spaceHair, spaceGroup), s.Radius(4), s.Align(s.Center),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(tr("刷新被引次数")).OnClick(func() {
		a.cited.Refresh([]citations.Query{q})
		a.setStatus(tr("开始重新查这个条目的被引次数"))
	}).Children(func() {
		ui.Text(tr("刷新")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	})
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
	bumpRev(a.citedRevSig())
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
		m.Item(label).OnClick(func() { a.citedUpdate(ids) })
		m.Item("更新当前列表里全部条目").OnClick(func() { a.citedUpdateScope() })
		m.Separator()
		m.Item("重新查一遍（忽略缓存）").OnClick(func() { a.citedRefreshNow(ids) })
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
