//go:build mygo_v0_pending

package app

func (a *App) newSavedSearch() {
	if a.win != nil {
		a.openAdvanced("")
	} else {
		a.initAdvanced("")
	}
	ad := &a.srch.adv
	ad.creating, ad.name = true, tr("未命名")
	ad.conds = []advCond{{cond: "title", op: "contains", unit: "days"}}
	if a.srch.advWin != nil {
		a.srch.advWin.Update(func() {})
	}
}
