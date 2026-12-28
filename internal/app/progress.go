package app

import (
	"fmt"
	"strings"
	"time"

	"gotero/internal/store"
)

const (
	progressKind        = "progress"
	prefProgressTitle   = "reader.progressTitleBar"
	prefProgressCol     = "table.columns.progress"
	prefProgressSeed    = "reader.progressBackfilled"
	progressTotal       = 1000
	progressTitleHeight = 2
	progressBarWidth    = 54
	progressBarHeight   = 4
)

type progressEntry struct {
	Pct     int
	Pos     int
	Total   int
	Updated int64
	Kind    string
}

type progressState struct {
	byItem      map[int64]progressEntry
	byRow       map[int64]progressEntry
	tab         map[int64]progressEntry
	titleLine   bool
	titleLoaded bool
}

func (a *App) progressTitleEnabled() bool {
	if a.st == nil {
		return false
	}
	if !a.prog.titleLoaded {
		a.prog.titleLoaded = true
		a.prog.titleLine = a.st.Pref(prefProgressTitle, "false") == "true"
	}
	return a.prog.titleLine
}

func (a *App) setProgressTitleEnabled(on bool) {
	a.prog.titleLoaded, a.prog.titleLine = true, on
	a.setBoolPref(prefProgressTitle, on)
	a.refreshRows()
}

func (a *App) progressUse() *progressState {
	p := &a.prog
	if p.byItem == nil {
		p.byItem = map[int64]progressEntry{}
	}
	if p.byRow == nil {
		p.byRow = map[int64]progressEntry{}
	}
	if p.tab == nil {
		p.tab = map[int64]progressEntry{}
	}
	return p
}

func progressEntryOf(p store.ReadProgress) progressEntry {
	return progressEntry{Pct: p.Pct, Pos: p.Pos, Total: p.Total, Updated: p.Updated, Kind: p.Kind}
}

func (a *App) progressOf(id int64) progressEntry {
	if id == 0 {
		return progressEntry{}
	}
	if e, ok := a.prog.byItem[id]; ok {
		return e
	}
	return a.prog.byRow[id]
}

func (a *App) loadProgress(rows []store.Row) {
	if a.st == nil {
		return
	}
	if !a.progressSeeded() {
		a.backfillProgress()
	}
	ids := make([]int64, 0, len(rows))
	seen := make(map[int64]bool, len(rows))
	for _, r := range rows {
		if seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		ids = append(ids, r.ID)
	}
	for id, k := range a.kid {
		if seen[id] || !seen[k.Parent] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	p := a.progressUse()
	byItem := make(map[int64]progressEntry, len(ids))
	byRow := make(map[int64]progressEntry, len(rows))
	if len(ids) > 0 {
		recs, err := a.st.ReadProgressBatch(ids)
		if err != nil {
			a.setStatus(err.Error())
			return
		}
		for _, r := range recs {
			e := progressEntryOf(r)
			byItem[r.Item] = e
			owner := r.Item
			if r.Parent != 0 {
				owner = r.Parent
			}
			if !seen[owner] {
				continue
			}
			if cur, ok := byRow[owner]; ok && cur.Pct >= e.Pct {
				continue
			}
			byRow[owner] = e
		}
	}
	p.byItem, p.byRow = byItem, byRow
}

func (a *App) progressRecord(key, kind string, pos, total int) {
	if a.st == nil || key == "" {
		return
	}
	p, ok := a.st.SaveReadProgress(key, kind, pos, total)
	if !ok {
		return
	}
	a.progressPut(p)
}

func (a *App) progressPut(r store.ReadProgress) {
	p := a.progressUse()
	e := progressEntryOf(r)
	old, had := p.byItem[r.Item]
	p.byItem[r.Item] = e
	owner := r.Item
	if r.Parent != 0 {
		owner = r.Parent
	}
	if cur, ok := p.byRow[owner]; !ok || cur.Pct < e.Pct {
		p.byRow[owner] = e
	}
	p.tab[r.Item] = e
	if !had || e.Pct > old.Pct {
		a.refreshRows()
	}
	if e.Pct >= 100 {
		a.statusAutoDone(owner)
	}
}

func (a *App) progressSeeded() bool {
	return a.st != nil && a.st.Pref(prefProgressSeed, "false") == "true"
}

func (a *App) backfillProgress() {
	if a.st == nil {
		return
	}
	if _, err := a.st.BackfillReadProgress(); err != nil {
		return
	}
	_ = a.st.SetPref(prefProgressSeed, "true")
}

func (a *App) tabProgress(id int64) (progressEntry, bool) {
	if id == 0 {
		return progressEntry{}, false
	}
	p := a.progressUse()
	if e, ok := p.tab[id]; ok {
		return e, e.Pct > 0
	}
	if e, ok := p.byItem[id]; ok {
		p.tab[id] = e
		return e, e.Pct > 0
	}
	if a.st == nil {
		return progressEntry{}, false
	}
	r, ok := a.st.ReadProgressItem(id)
	if !ok {
		p.tab[id] = progressEntry{}
		return progressEntry{}, false
	}
	e := progressEntryOf(r)
	p.tab[id] = e
	return e, e.Pct > 0
}

func (a *App) progressReload() {
	a.loadProgress(a.sig().items.Peek())
	a.invalidateSortCache()
	a.invalidateLibCache()
	if a.sortKeyFor(a.sort) == progressKind {
		keep := a.sig().selID.Peek()
		a.sortRows(a.sig().items.Peek())
		a.setItems(a.sig().items.Peek())
		if i, ok := a.index[keep]; ok {
			a.selectItem(i)
		}
	}
	a.refreshRows()
}

func (a *App) markProgressDone(ids []int64) {
	n, err := a.st.MarkReadProgress(ids)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if n == 0 {
		a.setStatus("这些条目没有可读的附件")
		return
	}
	a.prog.tab = nil
	a.setStatus(fmt.Sprintf("已把 %d 个附件标为读完", n))
	a.progressReload()
	for _, id := range ids {
		a.statusAutoDone(id)
	}
}

func (a *App) clearProgress(ids []int64) {
	n, err := a.st.ClearReadProgress(ids)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if n == 0 {
		a.setStatus("这些条目还没有阅读进度")
		return
	}
	a.prog.tab = nil
	a.setStatus(fmt.Sprintf("已清除 %d 个附件的阅读进度", n))
	a.progressReload()
}

func progressDate(unix int64) string {
	if unix <= 0 {
		return ""
	}
	t := time.Unix(unix, 0)
	if t.Year() == time.Now().Year() {
		return trf("%d月%d日", int(t.Month()), t.Day())
	}
	return trf("%d年%d月%d日", t.Year(), int(t.Month()), t.Day())
}

func progressHint(e progressEntry) string {
	var parts []string
	switch {
	case e.Pct >= 100:
		parts = append(parts, tr("已读完"))
	case e.Kind == store.ReadKindPDF && e.Total > 0:
		parts = append(parts, trf("读到第 %d / %d 页", e.Pos, e.Total))
	default:
		parts = append(parts, trf("读到全书 %d%%", e.Pct))
	}
	if d := progressDate(e.Updated); d != "" {
		parts = append(parts, tr("上次阅读 ")+d)
	}
	return strings.Join(parts, " · ")
}

func (a *App) progressSortValue(id int64) string {
	e := a.progressOf(id)
	if e.Pct <= 0 {
		return ""
	}
	return fmt.Sprintf("%03d", e.Pct)
}

func (a *App) progressColumnDefault(shown map[string]bool) {
	if shown[progressKind] {
		return
	}
	if a.st == nil || a.st.Pref(prefProgressCol, "1") == "0" {
		return
	}
	shown[progressKind] = true
}

func (a *App) saveProgressColumn(on bool) {
	if a.st == nil {
		return
	}
	v := "1"
	if !on {
		v = "0"
	}
	_ = a.st.SetPref(prefProgressCol, v)
}

func (a *App) progressMenuItems(b *itemMenuBuild, ids []int64) {
	if len(ids) == 0 {
		return
	}
	b.Separator()
	b.Item("标为已读完").OnClick(func() { a.markProgressDone(ids) })
	b.Item("清除阅读进度").OnClick(func() { a.clearProgress(ids) })
}

func (r *nativeReader) progressSaved(v savedView) {
	if r.opts.App == nil || r.opts.Key == "" || r.pages <= 0 {
		return
	}
	page := v.PageIndex + 1
	if page < 1 {
		page = 1
	}
	if page > r.pages {
		page = r.pages
	}
	r.opts.App.progressRecord(r.opts.Key, store.ReadKindPDF, page, r.pages)
}

func (r *flowReader) progressSaved(p *flowPos) {
	if r.opts.App == nil || r.key == "" || p == nil {
		return
	}
	permille := r.progressPermille(*p)
	if permille <= 0 {
		return
	}
	r.opts.App.progressRecord(r.key, store.ReadKindFlow, clampInt(permille, 0, progressTotal), progressTotal)
}

func (r *flowReader) progressPermille(p flowPos) int {
	if r.kind == flowSnapshot {
		n := len(r.blocks())
		if n <= 0 {
			return 0
		}
		block := clampInt(p.Block, 0, n-1)
		return clampInt(int(float32(block+1)/float32(n)*progressTotal+0.5), 0, progressTotal)
	}
	n := r.chapterCount()
	if n <= 0 {
		return 0
	}
	chapter := clampInt(p.Chapter, 0, n-1)
	frac := 0.0
	if blocks := r.chapterBlockCount(chapter); blocks > 0 {
		frac = float64(clampInt(p.Block, 0, blocks-1)+1) / float64(blocks)
	}
	if length, total, ok := r.chapterLength(chapter); ok && total > 0 {
		before := 0
		for i := 0; i < chapter; i++ {
			before += r.chapterLensAt(i)
		}
		return clampInt(int((float64(before)+frac*float64(length))/float64(total)*progressTotal+0.5), 0, progressTotal)
	}
	return clampInt(int((float64(chapter)+frac)/float64(n)*progressTotal+0.5), 0, progressTotal)
}

func (r *flowReader) chapterBlockCount(i int) int {
	if i == r.cur {
		return len(r.blocks())
	}
	r.docsMu.Lock()
	ch := r.docs[i]
	r.docsMu.Unlock()
	if ch == nil || ch.doc == nil {
		return 0
	}
	return len(ch.doc.Blocks)
}
