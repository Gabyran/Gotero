package app

import (
	"slices"

	"gotero/internal/store"
)

type libScopeCache struct {
	gen          int64
	allRows      []store.Row
	rowByID      map[int64]int32
	sortKey      string
	sortDesc     bool
	subSort      string
	collItems    map[int64][]int32
	collFallback map[int64]bool
	collLoaded   bool
	allExtras    map[int64]store.RowExtra
	extraState   extraLoadedState
	allSortCache sortKeyCache
}

func (a *App) invalidateLibCache() {
	a.libCache = libScopeCache{}
}

func (a *App) saveLibCache(rows []store.Row) {
	if a.st == nil {
		return
	}
	cp := make([]store.Row, len(rows))
	copy(cp, rows)
	byID := make(map[int64]int32, len(cp))
	for i, r := range cp {
		byID[r.ID] = int32(i)
	}
	a.libCache = libScopeCache{
		gen:          a.st.DataGen(),
		allRows:      cp,
		rowByID:      byID,
		sortKey:      a.sortKeyFor(a.sort),
		sortDesc:     a.desc,
		subSort:      a.subSort,
		allExtras:    a.rowExtra,
		extraState:   a.extraLoaded,
		allSortCache: a.sortCache,
	}
}

func (a *App) libCacheCoversExtras() bool {
	es := a.libCache.extraState
	if !es.fields["extra"] {
		return false
	}
	for _, c := range a.visibleColumns() {
		switch c.Kind {
		case "field", "fielddate":
			for _, f := range store.ColumnFieldNames(c.Field) {
				if !es.fields[f] {
					return false
				}
			}
		case jrankKindRank, jrankKindIF, jrankKindCAS, jrankKindJCR:
			for _, f := range jrankVenueFields {
				if !es.fields[f] {
					return false
				}
			}
		case citedKind:
			if !es.fields[citedField] {
				return false
			}
		case "collections":
			if !es.colls {
				return false
			}
		case "tags", essTagTextKind, essStatusKind, essRatingKind:
			if !es.tags {
				return false
			}
		case "notes":
			if !es.kids {
				return false
			}
		}
	}
	if a.sort == "collections" || a.subSort == "collections" {
		if !es.colls {
			return false
		}
	}
	if a.sort == essStatusKind || a.sort == essRatingKind || a.ess.filter != 0 {
		if !es.tags {
			return false
		}
	}
	if a.sort == "notes" {
		return false
	}
	if a.jrankAutoLookupWanted() {
		for _, f := range jrankVenueFields {
			if !es.fields[f] {
				return false
			}
		}
	}
	if a.citedReady() && !es.fields[citedField] {
		return false
	}
	return true
}

func (a *App) ensureCollItemsCache() bool {
	if a.libCache.collLoaded {
		return true
	}
	raw, err := a.st.AllCollectionItems()
	if err != nil {
		return false
	}
	out := make(map[int64][]int32, len(raw))
	fb := map[int64]bool{}
	for cid, ids := range raw {
		idxs := make([]int32, 0, len(ids))
		for _, id := range ids {
			if idx, ok := a.libCache.rowByID[id]; ok {
				idxs = append(idxs, idx)
			} else {
				fb[cid] = true
			}
		}
		slices.Sort(idxs)
		out[cid] = idxs
	}
	a.libCache.collItems = out
	a.libCache.collFallback = fb
	a.libCache.collLoaded = true
	return true
}

func (a *App) recursiveCollIDs(root int64) []int64 {
	colls := a.sig().colls.Peek()
	children := make(map[int64][]int64)
	for _, c := range colls {
		if c.Parent != 0 {
			children[int64(c.Parent)] = append(children[int64(c.Parent)], int64(c.ID))
		}
	}
	out := []int64{root}
	seen := map[int64]bool{root: true}
	for i := 0; i < len(out); i++ {
		for _, ch := range children[out[i]] {
			if !seen[ch] {
				seen[ch] = true
				out = append(out, ch)
			}
		}
	}
	return out
}

func (a *App) tryReloadFromLibCache(cur scope) bool {
	if a.st == nil || a.libCache.allRows == nil || a.libCache.gen != a.st.DataGen() {
		return false
	}
	if !a.canResortInMemory() || !a.libCacheCoversExtras() {
		return false
	}
	if _, _, isPlug := a.xpiasyncPluginKey(); isPlug {
		return false
	}

	var rows []store.Row
	sameOrder := a.libCache.sortKey == a.sortKeyFor(a.sort) &&
		a.libCache.sortDesc == a.desc &&
		a.libCache.subSort == a.subSort

	switch {
	case cur.kind == "lib" && cur.id == store.CollAll:
		rows = make([]store.Row, len(a.libCache.allRows))
		copy(rows, a.libCache.allRows)
		a.all = rows
		a.rowExtra = a.libCache.allExtras
		a.extraLoaded = a.libCache.extraState
		a.sortCache = a.libCache.allSortCache
		if !sameOrder {
			a.sortRowsInMemory(rows)
			a.libCache.allSortCache = a.sortCache
		}
	case cur.kind == "coll":
		if !a.ensureCollItemsCache() {
			return false
		}
		if !a.scopeCoversSubtree(cur) {
			if a.libCache.collFallback[cur.id] {
				return false
			}
			idxs := a.libCache.collItems[cur.id]
			rows = make([]store.Row, len(idxs))
			for i, idx := range idxs {
				rows[i] = a.libCache.allRows[idx]
			}
		} else {
			tree := a.recursiveCollIDs(cur.id)
			for _, cid := range tree {
				if a.libCache.collFallback[cid] {
					return false
				}
			}
			var idxs []int32
			if len(tree) == 1 {
				idxs = a.libCache.collItems[tree[0]]
			} else {
				seen := map[int32]bool{}
				for _, cid := range tree {
					for _, idx := range a.libCache.collItems[cid] {
						if !seen[idx] {
							seen[idx] = true
							idxs = append(idxs, idx)
						}
					}
				}
				slices.Sort(idxs)
			}
			rows = make([]store.Row, len(idxs))
			for i, idx := range idxs {
				rows[i] = a.libCache.allRows[idx]
			}
		}
		a.fillFolderMembers(a.cachedCollItems)
		a.all = rows
		a.invalidateSortCache()
		a.rowExtra = a.libCache.allExtras
		a.extraLoaded = a.libCache.extraState
		if !sameOrder {
			a.sortRowsInMemory(rows)
		}
	default:
		return false
	}

	a.mig.totalItems = len(a.libCache.allRows)
	a.sig().query.Set("")
	a.clearSelection()
	a.dupNoSelect = false
	if len(a.tagFilterGroups()) == 0 && len(store.QuickConditions(a.srch.mode, a.srch.text)) == 0 && a.ess.filter == 0 {
		a.srch.match = a.srch.scopeMatch
		a.setItems(rows)
		a.refreshTags()
		return true
	}
	a.setItems(rows)
	a.runFilter()
	return true
}
