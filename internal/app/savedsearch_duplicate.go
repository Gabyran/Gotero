//go:build mygo_v0_pending

package app

import (
	"fmt"

	"gotero/internal/store"
)

func (a *App) duplicateSavedSearch(name string, conds []store.Condition) {
	if _, err := a.st.SaveSearch("", a.nextSearchName(name), conds); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.loadSaved()
}

func (a *App) nextSearchName(name string) string {
	names := map[string]bool{}
	for _, ss := range a.srch.saved {
		names[ss.Name] = true
	}
	out := name
	for i := 2; names[out]; i++ {
		out = fmt.Sprintf("%s %d", name, i)
	}
	return out
}
