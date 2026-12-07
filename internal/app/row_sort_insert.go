//go:build mygo_v0_pending

package app

import (
	"sort"

	"gotero/internal/store"
)

func compareRowID(x, y int64) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

func (a *App) positionRowInList(row store.Row) int {
	key := a.sortKeyFor(a.sort)
	rows := make([]store.Row, len(a.all), len(a.all)+1)
	copy(rows, a.all)
	rows = append(rows, row)
	last := len(rows) - 1
	keys, empty := rowSortKeys(a, rows, key)
	emptyFirst := appEmptyFirst(key)
	sub := a.subSort
	if sub == key || !a.subSortUsable(sub, key) {
		sub = ""
	}
	var subKeys [][]byte
	var subEmpty []bool
	subFirst := false
	if sub != "" {
		subKeys, subEmpty = rowSortKeys(a, rows, sub)
		subFirst = appEmptyFirst(sub)
	}
	desc := a.desc
	before := func(i int) bool {
		c := compareSortKeys(keys, empty, last, i, emptyFirst)
		if desc {
			c = -c
		}
		if c == 0 && sub != "" {
			c = compareSortKeys(subKeys, subEmpty, last, i, subFirst)
		}
		if c == 0 {
			c = compareRowID(row.ID, a.all[i].ID)
		}
		return c < 0
	}
	return sort.Search(len(a.all), before)
}
