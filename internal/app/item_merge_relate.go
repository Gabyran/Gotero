//go:build mygo_v0_pending

package app

import (
	"fmt"
	"slices"
)

func (a *App) mergeGroupOf(id int64) []int64 {
	if a.mergeAdhoc(id) {
		return a.dupAdhoc
	}
	a.dupAdhoc = nil
	if !a.isDuplicates() {
		return nil
	}
	return a.dupOf[id]
}

func (a *App) mergeAdhoc(id int64) bool {
	if len(a.dupAdhoc) < 2 || !slices.Contains(a.dupAdhoc, id) || a.lib.chosen.Len() != len(a.dupAdhoc) {
		return false
	}
	for _, x := range a.dupAdhoc {
		if !a.lib.chosen.Has(x) {
			return false
		}
	}
	return true
}

func (a *App) mergeItems(ids []int64) {
	ids = a.regularIDs(ids)
	if len(ids) < 2 {
		return
	}
	first := a.typeOf(ids[0])
	for _, id := range ids[1:] {
		if a.typeOf(id) != first {
			a.setStatus("合并的项必须是相同类型")
			return
		}
	}
	a.lib.chosen.Clear()
	for _, id := range ids {
		a.lib.chosen.Add(id)
	}
	a.dupAdhoc = append([]int64{}, ids...)
	if !slices.Contains(ids, a.selID) {
		a.selID = ids[0]
	}
	a.merge = mergeState{}
}

func (a *App) relateItems(ids []int64) {
	ids = a.regularIDs(ids)
	if len(ids) < 2 {
		return
	}
	a.bg(func() {
		for i := 0; i < len(ids); i++ {
			for j := i + 1; j < len(ids); j++ {
				if err := a.st.AddRelated(ids[i], ids[j]); err != nil {
					a.setStatus(err.Error())
					return
				}
			}
		}
		a.setStatus(fmt.Sprintf("已关联 %d 个条目", len(ids)))
	})
}
