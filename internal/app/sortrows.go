package app

import (
	"bytes"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"gotero/internal/store"
)

type rowCollWorker struct {
	coll *collate.Collator
	buf  collate.Buffer
}

var (
	rowCollOnce sync.Once
	rowColl     *collate.Collator
	rowCollPool = sync.Pool{
		New: func() any {
			return &rowCollWorker{coll: collate.New(language.Chinese, collate.Loose, collate.Numeric)}
		},
	}
)

func rowCollator() *collate.Collator {
	rowCollOnce.Do(func() {
		rowColl = collate.New(language.Chinese, collate.Loose, collate.Numeric)
	})
	return rowColl
}

type sortKeySpan struct {
	off uint32
	len uint32
}

type sortKeyEntry struct {
	arena []byte
	spans []sortKeySpan
}

type sortOrderKey struct {
	key  string
	sub  string
	desc bool
}

type sortKeyCache struct {
	base   []store.Row
	cols   map[string]*sortKeyEntry
	orders map[sortOrderKey][]int32
}

func (a *App) invalidateSortCache() {
	a.sortCache = sortKeyCache{}
}

func (a *App) ensureSortBase(rows []store.Row) []store.Row {
	if len(a.sortCache.base) == len(rows) && len(rows) > 0 {
		return a.sortCache.base
	}
	base := make([]store.Row, len(rows))
	copy(base, rows)
	a.sortCache = sortKeyCache{
		base:   base,
		cols:   map[string]*sortKeyEntry{},
		orders: map[sortOrderKey][]int32{},
	}
	return base
}

func (a *App) cachedSortKeys(key string) *sortKeyEntry {
	if e, ok := a.sortCache.cols[key]; ok {
		return e
	}
	base := a.sortCache.base
	n := len(base)
	e := &sortKeyEntry{
		arena: make([]byte, 0, n*16),
		spans: make([]sortKeySpan, n),
	}
	if key == "type" {
		seen := make(map[string]sortKeySpan, 32)
		for i, r := range base {
			v := strings.TrimSpace(typeName(r.Type))
			if v == "" {
				continue
			}
			if sp, ok := seen[v]; ok {
				e.spans[i] = sp
				continue
			}
			off := uint32(len(e.arena))
			e.arena = append(e.arena, v...)
			sp := sortKeySpan{off: off, len: uint32(len(v))}
			seen[v] = sp
			e.spans[i] = sp
		}
		a.sortCache.cols[key] = e
		return e
	}
	if n >= 2048 {
		workers := runtime.GOMAXPROCS(0)
		if workers > 8 {
			workers = 8
		}
		if workers > 1 {
			vals := make([]string, n)
			for i, r := range base {
				vals[i] = strings.TrimSpace(rowSortValue(a, key, r))
			}
			chunk := (n + workers - 1) / workers
			arenas := make([][]byte, workers)
			localSpans := make([][]sortKeySpan, workers)
			var wg sync.WaitGroup
			for w := 0; w < workers; w++ {
				lo := w * chunk
				if lo >= n {
					break
				}
				hi := lo + chunk
				if hi > n {
					hi = n
				}
				wg.Add(1)
				go func(w, lo, hi int) {
					defer wg.Done()
					cw := rowCollPool.Get().(*rowCollWorker)
					defer rowCollPool.Put(cw)
					m := hi - lo
					arena := make([]byte, 0, m*16)
					spans := make([]sortKeySpan, m)
					seenCap := m
					if seenCap > 256 {
						seenCap = 256
					}
					seen := make(map[string]sortKeySpan, seenCap)
					for i := 0; i < m; i++ {
						v := vals[lo+i]
						if v == "" {
							continue
						}
						if sp, ok := seen[v]; ok {
							spans[i] = sp
							continue
						}
						cw.buf.Reset()
						k := cw.coll.KeyFromString(&cw.buf, v)
						off := uint32(len(arena))
						arena = append(arena, k...)
						sp := sortKeySpan{off: off, len: uint32(len(k))}
						seen[v] = sp
						spans[i] = sp
					}
					arenas[w] = arena
					localSpans[w] = spans
				}(w, lo, hi)
			}
			wg.Wait()
			total := 0
			for _, ar := range arenas {
				total += len(ar)
			}
			e.arena = make([]byte, 0, total)
			for w := 0; w < workers; w++ {
				lo := w * chunk
				if lo >= n {
					break
				}
				baseOff := uint32(len(e.arena))
				e.arena = append(e.arena, arenas[w]...)
				for i, sp := range localSpans[w] {
					if sp.len > 0 {
						sp.off += baseOff
						e.spans[lo+i] = sp
					}
				}
			}
			a.sortCache.cols[key] = e
			return e
		}
	}
	cw := rowCollPool.Get().(*rowCollWorker)
	defer rowCollPool.Put(cw)
	seenCap := n
	if seenCap > 512 {
		seenCap = 512
	}
	seen := make(map[string]sortKeySpan, seenCap)
	for i, r := range base {
		v := strings.TrimSpace(rowSortValue(a, key, r))
		if v == "" {
			continue
		}
		if sp, ok := seen[v]; ok {
			e.spans[i] = sp
			continue
		}
		cw.buf.Reset()
		k := cw.coll.KeyFromString(&cw.buf, v)
		off := uint32(len(e.arena))
		e.arena = append(e.arena, k...)
		sp := sortKeySpan{off: off, len: uint32(len(k))}
		seen[v] = sp
		e.spans[i] = sp
	}
	a.sortCache.cols[key] = e
	return e
}

func asciiFoldCompare(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		ca, cb := a[i], b[i]
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca < cb {
			return -1
		}
		if ca > cb {
			return 1
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	}
	return 0
}

func compareEntryKey(e *sortKeyEntry, x, y int32, emptyFirst bool) int {
	sx, sy := e.spans[x], e.spans[y]
	switch {
	case sx.len == 0 && sy.len == 0:
		return 0
	case sx.len == 0:
		if emptyFirst {
			return -1
		}
		return 1
	case sy.len == 0:
		if emptyFirst {
			return 1
		}
		return -1
	}
	return bytes.Compare(e.arena[sx.off:sx.off+sx.len], e.arena[sy.off:sy.off+sy.len])
}

func (a *App) sqliteTieBreak(key string, desc bool, rx, ry store.Row) int {
	var c int
	switch key {
	case "title":
		c = asciiFoldCompare(rx.Title, ry.Title)
	case "creators":
		c = asciiFoldCompare(rx.Creators, ry.Creators)
	case "date":
		c = strings.Compare(rx.Date, ry.Date)
	case "dateAdded", "added":
		c = strings.Compare(rx.Added, ry.Added)
	case "dateModified":
		c = strings.Compare(rx.Modified, ry.Modified)
	case "type":
		c = strings.Compare(rx.Type, ry.Type)
	case "publicationTitle", "publisher", "language", "ISBN", "DOI":
		vx := a.columnFieldValue(rx, key)
		vy := a.columnFieldValue(ry, key)
		ex, ey := vx == "", vy == ""
		if ex != ey {
			if ex {
				c = 1
			} else {
				c = -1
			}
		} else {
			c = strings.Compare(vx, vy)
		}
	default:
		c = asciiFoldCompare(rx.Title, ry.Title)
	}
	if desc {
		c = -c
	}
	if c != 0 {
		return c
	}
	return compareRowID(rx.ID, ry.ID)
}

func (a *App) sortNeedsExtraLoaded(key string) bool {
	switch key {
	case "", "title", "creators", "date", "dateAdded", "dateModified", "type", "year",
		progressKind, heatTimeKind:
		return true
	case "notes":
		return false
	case "collections":
		return a.extraLoaded.colls
	case essTagTextKind, essStatusKind, essRatingKind:
		return a.extraLoaded.tags && a.extraLoaded.fields["extra"]
	case essRemarkKind:
		return a.extraLoaded.fields["extra"]
	case jrankKindRank, jrankKindIF, jrankKindCAS, jrankKindJCR:
		for _, f := range jrankVenueFields {
			if !a.extraLoaded.fields[f] {
				return false
			}
		}
		return true
	case citedKind:
		return a.extraLoaded.fields[citedField]
	}
	if c, ok := columnByID(key); ok {
		switch c.Kind {
		case "field", "fielddate":
			for _, f := range store.ColumnFieldNames(c.Field) {
				if !a.extraLoaded.fields[f] {
					return false
				}
			}
			return true
		case "plugin":
			return true
		}
	}
	return false
}

func (a *App) canResortInMemory() bool {
	if a.isDuplicates() || a.all == nil {
		return false
	}
	key := a.sortKeyFor(a.sort)
	if !a.sortNeedsExtraLoaded(key) {
		return false
	}
	sub := a.subSort
	if sub != "" && sub != key && a.subSortUsable(sub, key) {
		if !a.sortNeedsExtraLoaded(sub) {
			return false
		}
	}
	return true
}

func (a *App) resortAfterSortChange(keep int64) {
	if !a.canResortInMemory() {
		a.reload()
		if i, ok := a.index[keep]; ok {
			a.selectItem(i)
		}
		return
	}
	if a.sortRowsByPlugin(a.all) {
		return
	}
	prevItems := a.sig().items.Peek()
	filtered := len(prevItems) != len(a.all) || a.srch.text != "" || len(a.srch.tags) > 0 || a.ess.filter != 0
	var allowed map[int64]bool
	if filtered {
		allowed = make(map[int64]bool, len(prevItems))
		for _, r := range prevItems {
			allowed[r.ID] = true
		}
	}
	a.sortRowsInMemory(a.all)
	if filtered {
		next := make([]store.Row, 0, len(prevItems))
		for _, r := range a.all {
			if allowed[r.ID] {
				next = append(next, r)
			}
		}
		a.setItems(next)
	} else {
		a.setItems(a.all)
	}
	if keep != 0 {
		if i, ok := a.index[keep]; ok {
			a.selectItem(i)
		}
	}
}

func (a *App) sortRowsInMemory(rows []store.Row) {
	if a.isDuplicates() || len(rows) <= 1 {
		return
	}
	key := a.sortKeyFor(a.sort)
	a.jrankPrepareSort(rows, key)
	a.citedPrepareSort(rows, key)
	sub := a.subSort
	if sub == key || !a.subSortUsable(sub, key) {
		sub = ""
	}
	desc := a.desc
	isAll := len(a.all) == len(rows) && len(rows) > 0 && &rows[0] == &a.all[0]
	if !isAll {
		a.sortRowsDirect(rows, key, sub, desc)
		return
	}
	base := a.ensureSortBase(rows)
	ok := sortOrderKey{key: key, sub: sub, desc: desc}
	perm, hit := a.sortCache.orders[ok]
	if !hit {
		perm = a.computeSortPerm(base, key, sub, desc)
		a.sortCache.orders[ok] = perm
	}
	for i, at := range perm {
		rows[i] = base[at]
	}
}

func (a *App) computeSortPerm(base []store.Row, key, sub string, desc bool) []int32 {
	n := len(base)
	perm := make([]int32, n)
	for i := range perm {
		perm[i] = int32(i)
	}
	if sub == "" {
		switch key {
		case "date":
			slices.SortFunc(perm, func(x, y int32) int {
				c := strings.Compare(base[x].Date, base[y].Date)
				if desc {
					c = -c
				}
				if c != 0 {
					return c
				}
				return compareRowID(base[x].ID, base[y].ID)
			})
			return perm
		case "dateAdded", "added":
			slices.SortFunc(perm, func(x, y int32) int {
				c := strings.Compare(base[x].Added, base[y].Added)
				if desc {
					c = -c
				}
				if c != 0 {
					return c
				}
				return compareRowID(base[x].ID, base[y].ID)
			})
			return perm
		case "dateModified":
			slices.SortFunc(perm, func(x, y int32) int {
				c := strings.Compare(base[x].Modified, base[y].Modified)
				if desc {
					c = -c
				}
				if c != 0 {
					return c
				}
				return compareRowID(base[x].ID, base[y].ID)
			})
			return perm
		case "type":
			slices.SortFunc(perm, func(x, y int32) int {
				c := strings.Compare(typeName(base[x].Type), typeName(base[y].Type))
				if desc {
					c = -c
				}
				if c != 0 {
					return c
				}
				return a.sqliteTieBreak(key, desc, base[x], base[y])
			})
			return perm
		}
	}
	if !appSortedColumn(key) && !(sub != "" && appQuerySortedColumn(key)) {
		return perm
	}
	primary := a.cachedSortKeys(key)
	emptyFirst := appEmptyFirst(key)
	var subEntry *sortKeyEntry
	if sub != "" {
		subEntry = a.cachedSortKeys(sub)
	}
	subEmptyFirst := appEmptyFirst(sub)
	emptyLast := jrankSortKey(key) || citedIsColumn(key) || key == "collections"
	slices.SortFunc(perm, func(x, y int32) int {
		cmp := compareEntryKey(primary, x, y, emptyFirst)
		if desc && !(emptyLast && (primary.spans[x].len == 0) != (primary.spans[y].len == 0)) {
			cmp = -cmp
		}
		if cmp != 0 {
			return cmp
		}
		if subEntry != nil {
			if sc := compareEntryKey(subEntry, x, y, subEmptyFirst); sc != 0 {
				return sc
			}
		}
		return a.sqliteTieBreak(key, desc, base[x], base[y])
	})
	return perm
}

func (a *App) sortRowsDirect(rows []store.Row, key, sub string, desc bool) {
	if sub == "" {
		switch key {
		case "date":
			slices.SortFunc(rows, func(x, y store.Row) int {
				c := strings.Compare(x.Date, y.Date)
				if desc {
					c = -c
				}
				if c != 0 {
					return c
				}
				return compareRowID(x.ID, y.ID)
			})
			return
		case "dateAdded", "added":
			slices.SortFunc(rows, func(x, y store.Row) int {
				c := strings.Compare(x.Added, y.Added)
				if desc {
					c = -c
				}
				if c != 0 {
					return c
				}
				return compareRowID(x.ID, y.ID)
			})
			return
		case "dateModified":
			slices.SortFunc(rows, func(x, y store.Row) int {
				c := strings.Compare(x.Modified, y.Modified)
				if desc {
					c = -c
				}
				if c != 0 {
					return c
				}
				return compareRowID(x.ID, y.ID)
			})
			return
		case "type":
			slices.SortFunc(rows, func(x, y store.Row) int {
				c := strings.Compare(typeName(x.Type), typeName(y.Type))
				if desc {
					c = -c
				}
				if c != 0 {
					return c
				}
				return a.sqliteTieBreak(key, desc, x, y)
			})
			return
		}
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
	emptyLast := jrankSortKey(key) || citedIsColumn(key) || key == "collections"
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
	if !a.canResortInMemory() {
		a.sortRowsDirect(rows, key, sub, a.desc)
		return
	}
	a.sortRowsInMemory(rows)
}

func rowSortKeys(a *App, rows []store.Row, key string) ([][]byte, []bool) {
	keys := make([][]byte, len(rows))
	empty := make([]bool, len(rows))
	if len(a.extraLoaded.fields) > 0 && !a.sortNeedsExtraLoaded(key) {
		for i := range empty {
			empty[i] = true
		}
		return keys, empty
	}
	coll := rowCollator()
	buf := &collate.Buffer{}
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
	raw := strings.TrimSpace(a.winPref(sortPref, ""))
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
	a.setSortOrder(ui.SortOrder{Column: col, Descending: desc})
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
	if err := a.setWinPref(sortPref, v); err != nil {
		a.logf("table sort: %v", err)
	}
}
