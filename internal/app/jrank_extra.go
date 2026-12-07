//go:build mygo_v0_pending

package app

import (
	"strconv"

	"gotero/internal/jrank"
)

func (a *App) jrankWriteExtraFor(ids []int64) int {
	if a.jrank == nil || a.st == nil {
		return 0
	}
	written := 0
	for _, id := range ids {
		d, err := a.st.Detail(id)
		if err != nil || d == nil {
			continue
		}
		if d.Type != "journalArticle" && d.Type != "conferencePaper" {
			continue
		}
		fields := map[string]string{}
		for _, f := range d.Fields {
			fields[f.Name] = f.Value
		}
		v := a.jrankVenueOf(d.Type, fields)
		if v.Name == "" {
			continue
		}
		e := a.jrank.GetISSN(v.Name, v.ISSN, false)
		if e.Status != jrank.Found && e.FreeStatus != jrank.Found {
			continue
		}
		lines := jrank.ExtraLines(e.Rank, jrank.IsChineseJournal(v.Name))
		lines = append(lines, jrank.FreeExtraLines(e.Free)...)
		old := fields["extra"]
		merged := jrank.MergeExtra(old, lines)
		if merged == "" || merged == old {
			continue
		}
		if err := a.st.SetField(id, "extra", merged); err != nil {
			continue
		}
		written++
	}
	return written
}

func (a *App) jrankWriteExtraNow(ids []int64) {
	ids = a.uniqueIDs(ids)
	if len(ids) == 0 {
		a.setStatus("选中的条目里没有期刊论文")
		return
	}
	a.bg(func() {
		n := a.jrankWriteExtraFor(ids)
		a.onUI(func() {
			if n == 0 {
				a.setStatus("还没有查到分区，先更新一下再写")
				return
			}
			a.loadRowExtras(a.all)
			a.setStatus("已写进 " + strconv.Itoa(n) + " 个条目的「其他」字段")
			if a.win != nil {
				a.win.Update(func() {})
			}
		})
	})
}

func (a *App) jrankFlushExtra() {
	q := a.set.jrank.extraQueue
	a.set.jrank.extraQueue = nil
	if len(q) == 0 || !a.jrankExtraOn() {
		return
	}
	ids := a.uniqueIDs(q)
	if len(ids) == 0 {
		return
	}
	a.bg(func() {
		n := a.jrankWriteExtraFor(ids)
		if n == 0 {
			return
		}
		a.onUI(func() {
			a.loadRowExtras(a.all)
			a.setStatus("分区已经写进 " + strconv.Itoa(n) + " 个条目的「其他」字段")
			if a.win != nil {
				a.win.Update(func() {})
			}
		})
	})
}

func (a *App) uniqueIDs(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}
