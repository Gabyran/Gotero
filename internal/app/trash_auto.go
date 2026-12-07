//go:build mygo_v0_pending

package app

import "gotero/internal/store"

const defaultTrashAutoEmptyDays = 30

func (a *App) trashAutoEmptyDays() int {
	return a.st.PrefInt(store.TrashAutoEmptyDaysPref, defaultTrashAutoEmptyDays)
}

func (a *App) emptyExpiredTrash() {
	days := a.trashAutoEmptyDays()
	if days <= 0 {
		return
	}
	n, err := a.st.PurgeTrash(days)
	if err != nil {
		a.logf("trash: %v", err)
		return
	}
	if n > 0 {
		a.logf("trash: removed %d expired items", n)
	}
}
