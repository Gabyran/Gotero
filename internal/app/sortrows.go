//go:build mygo_v0_pending

package app

import (
	"bytes"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"gotero/internal/store"
)

var (
	rowCollOnce sync.Once
	rowColl     *collate.Collator
)

func rowCollator() *collate.Collator {
	rowCollOnce.Do(func() {
		rowColl = collate.New(language.Chinese, collate.Loose, collate.Numeric)
	})
	return rowColl
}

func rowSortValue(a *App, key string, r store.Row) string {
	switch key {
	case "date":
		return r.Date
	case "dateAdded":
		return r.Added
	case "dateModified":
		return r.Modified
	case "type":
		return typeName(r.Type)
	}
	if c, ok := columnByID(key); ok {
		return a.sortValue(c, r)
	}
	return ""
}

func appSortedColumn(key string) bool {
	c, ok := columnByID(key)
	return ok && columnSortable(c)
}

func appQuerySortedColumn(key string) bool {
	switch key {
	case "date", "dateAdded", "dateModified", "type":
		return true
	}
	return false
}

func appEmptyFirst(key string) bool {
	switch key {
	case "title", "date", "dateAdded", "dateModified", "type", progressKind, heatTimeKind,
		essTagTextKind, essStatusKind, essRatingKind, essRemarkKind:
		return true
	}
	return false
}

func (a *App) sortRows(rows []store.Row) {
	if a.isDuplicates() {
		return
	}
	key := a.sortKeyFor(a.sort)
	a.jrankPrepareSort(rows, key)
	a.citedPrepareSort(rows, key)
	sub := a.subSort
	if sub == key || !a.subSortUsable(sub, key) {
		sub = ""
	}
	if !appSortedColumn(key) && !(sub != "" && appQuerySortedColumn(key)) {
		return
	}
	keys, empty := rowSortKeys(a, rows, key)
	emptyFirst := appEmptyFirst(key)
	var subKeys [][]byte
	var subEmpty []bool
	if sub != "" {
		subKeys, subEmpty = rowSortKeys(a, rows, sub)
	}
	subEmptyFirst := appEmptyFirst(sub)
	idx := make([]int, len(rows))
	for i := range idx {
		idx[i] = i
	}
	desc := a.desc
	emptyLast := jrankSortKey(key) || citedIsColumn(key)
	sort.SliceStable(idx, func(i, j int) bool {
		x, y := idx[i], idx[j]
		cmp := compareSortKeys(keys, empty, x, y, emptyFirst)
		if desc && !(emptyLast && empty[x] != empty[y]) {
			cmp = -cmp
		}
		if cmp != 0 || sub == "" {
			return cmp < 0
		}
		return compareSortKeys(subKeys, subEmpty, x, y, subEmptyFirst) < 0
	})
	sorted := make([]store.Row, len(rows))
	for i, at := range idx {
		sorted[i] = rows[at]
	}
	copy(rows, sorted)
}

func rowSortKeys(a *App, rows []store.Row, key string) ([][]byte, []bool) {
	coll := rowCollator()
	buf := &collate.Buffer{}
	keys := make([][]byte, len(rows))
	empty := make([]bool, len(rows))
	for i, r := range rows {
		v := strings.TrimSpace(rowSortValue(a, key, r))
		if v == "" {
			empty[i] = true
			continue
		}
		if key == "type" {
			keys[i] = []byte(v)
			continue
		}
		buf.Reset()
		keys[i] = append([]byte(nil), coll.KeyFromString(buf, v)...)
	}
	return keys, empty
}

func compareSortKeys(keys [][]byte, empty []bool, x, y int, emptyFirst bool) int {
	switch {
	case empty[x] && empty[y]:
		return 0
	case empty[x]:
		if emptyFirst {
			return -1
		}
		return 1
	case empty[y]:
		if emptyFirst {
			return 1
		}
		return -1
	}
	return bytes.Compare(keys[x], keys[y])
}

const sortPref = "table.sort"

func (a *App) loadSort() {
	col, desc := "title", false
	a.subSort = ""
	raw := strings.TrimSpace(a.st.Pref(sortPref, ""))
	if raw != "" {
		primary, sub, _ := strings.Cut(raw, ",")
		if id, dir, ok := strings.Cut(primary, ":"); ok && id != "" {
			if a.columnVisible(id) && a.sortKeyFor(id) == id {
				col = id
				desc = dir == "desc"
			}
		}
		if sub = strings.TrimSpace(sub); a.subSortUsable(sub, col) {
			a.subSort = sub
		}
	}
	a.sort, a.desc = col, desc
	a.sortBy = ui.SortOrder{Column: col, Descending: desc}
	a.sortSeen = a.sortBy
	if col == "title" && !desc && raw == "" {
		a.sortPrefSeen = ""
	} else {
		a.sortPrefSeen = a.sortPrefValue()
	}
}

func (a *App) sortPrefValue() string {
	dir := "asc"
	if a.desc {
		dir = "desc"
	}
	v := a.sort + ":" + dir
	if a.subSort != "" {
		v += "," + a.subSort
	}
	return v
}

func (a *App) saveSort() {
	v := a.sortPrefValue()
	if v == a.sortPrefSeen {
		return
	}
	a.sortPrefSeen = v
	if err := a.st.SetPref(sortPref, v); err != nil {
		a.logf("table sort: %v", err)
	}
}
