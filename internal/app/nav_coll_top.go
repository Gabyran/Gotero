//go:build mygo_v0_pending

package app

func (a *App) collTopIDs(id int64) []int64 {
	ids, err := a.st.TopItemIDs(id)
	if err != nil {
		a.logf("coll items: %v", err)
		return nil
	}
	return ids
}

func (a *App) regularStored(id int64) bool {
	r, err := a.st.Query(`SELECT type FROM items WHERE id=?`, id)
	if err != nil || !r.Next() {
		return false
	}
	switch r.Str("type") {
	case "attachment", "note", "annotation":
		return false
	}
	return true
}
