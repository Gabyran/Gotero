//go:build mygo_v0_pending

package app

import "gotero/internal/store"

func (a *App) savedSearchItemIDs(ss *store.SavedSearch) []int64 {
	if ss == nil {
		return nil
	}
	res, err := a.st.Find(ss.Conditions, store.FindOptions{})
	if err != nil {
		a.logf("saved search %q: %v", ss.Name, err)
		return nil
	}
	return res.Top
}
