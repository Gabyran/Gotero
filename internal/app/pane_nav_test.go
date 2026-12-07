//go:build mygo_v0_pending

package app

func slicesContains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func idxOfItem(a *App, id int64) int {
	for i, r := range a.items {
		if r.ID == id {
			return i
		}
	}
	return -1
}
