//go:build mygo_v0_pending

package app

import (
	"github.com/egoist/mygo/ui"
)

func appSubSortedColumn(key string) bool {
	if c, ok := columnByID(key); ok && c.Kind == "plugin" {
		return false
	}
	return appSortedColumn(key) || appQuerySortedColumn(key)
}

func (a *App) subSortUsable(col, primary string) bool {
	if col == "" || col == primary || !appSubSortedColumn(col) || !a.columnVisible(col) {
		return false
	}
	return a.sortKeyFor(col) == col
}

func (a *App) subSortMenu(m *ui.Menu, primary string) {
	m.Submenu(tr("二次排序"), func(s *ui.Menu) {
		for _, c := range a.visibleColumns() {
			if !appSubSortedColumn(c.ID) {
				continue
			}
			label := c.Label
			if label == "" {
				label = c.Title
			}
			if s.Item(label).Checked(a.subSort == c.ID).Disabled(c.ID == primary).Chosen() {
				col := c.ID
				if a.subSort == col {
					col = ""
				}
				a.setSubSort(col)
			}
		}
	})
}

func (a *App) setSubSort(col string) {
	primary := a.sortKeyFor(a.sort)
	if !a.subSortUsable(col, primary) {
		col = ""
	}
	if col == a.subSort {
		return
	}
	keep := a.selID
	a.subSort = col
	a.saveSort()
	a.reload()
	if i, ok := a.index[keep]; ok {
		a.selectItem(i)
	}
}

func (a *App) dropHiddenSubSort() {
	if a.subSort != "" && !a.subSortUsable(a.subSort, a.sortKeyFor(a.sort)) {
		a.subSort = ""
		a.saveSort()
	}
}
