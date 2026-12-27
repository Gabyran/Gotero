package app

func (a *App) hasRelatedPair(ids []int64) bool {
	if a == nil || a.st == nil || len(ids) < 2 {
		return false
	}
	want := make(map[int64]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	for _, id := range ids {
		rel, err := a.st.RelatedItems(id)
		if err != nil {
			continue
		}
		for _, other := range rel {
			if other != id && want[other] {
				return true
			}
		}
	}
	return false
}

func (a *App) unrelateItems(ids []int64) {
	ids = a.wp2bRegularIDs(ids)
	if len(ids) < 2 || a.st == nil {
		return
	}
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if err := a.st.RemoveRelated(ids[i], ids[j]); err != nil {
				a.setStatus(err.Error())
				return
			}
		}
	}
	bumpRev(a.rel.sig().rev)
	if d := a.sig().detail.Peek(); d != nil {
		if reloaded, err := a.st.Detail(d.ID); err == nil {
			a.sig().detail.Set(reloaded)
		}
	}
	a.setStatus(trf("已取消 %d 个条目的关联", len(ids)))
}
