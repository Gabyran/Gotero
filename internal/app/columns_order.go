//go:build mygo_v0_pending

package app

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

func columnLabel(c libColumn) string {
	if c.Label != "" {
		return c.Label
	}
	return c.Title
}

func (a *App) movableColumnIDs() []string {
	defs := a.allColumnDefs()
	ids := make([]string, 0, len(defs))
	for _, c := range defs {
		if !c.Fixed {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

func (a *App) effectiveColumnOrder() []string {
	ids := a.movableColumnIDs()
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range a.rows.List.Columns.Order {
		if slices.Contains(ids, id) && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range ids {
		if !seen[id] {
			out = append(out, id)
		}
	}
	return out
}

func (a *App) moveColumnLeft(id string) {
	order := a.effectiveColumnOrder()
	at := slices.Index(order, id)
	if at < 0 {
		return
	}
	prev := -1
	for j := at - 1; j >= 0; j-- {
		if a.columnVisible(order[j]) {
			prev = j
			break
		}
	}
	if prev < 0 {
		return
	}
	next := make([]string, 0, len(order))
	next = append(next, order[:prev]...)
	next = append(next, id)
	next = append(next, order[prev:at]...)
	next = append(next, order[at+1:]...)
	a.rows.List.Columns.Order = next
	a.saveTableLayout()
	a.tblCols = a.visibleColumns()
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (a *App) restoreColumnOrder() {
	if len(a.rows.List.Columns.Order) == 0 {
		return
	}
	a.rows.List.Columns.Order = nil
	a.saveTableLayout()
	a.tblCols = a.visibleColumns()
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (a *App) moveColumnMenu(m *ui.Menu) {
	defs := a.allColumnDefs()
	vis := make([]libColumn, 0, len(defs))
	for _, c := range a.visibleColumns() {
		if !c.Fixed {
			vis = append(vis, c)
		}
	}
	m.Submenu("将列移至左侧", func(s *ui.Menu) {
		for i, c := range vis {
			if i == 0 {
				continue
			}
			if s.Item(columnLabel(c)).Chosen() {
				a.moveColumnLeft(c.ID)
			}
		}
	})
}
