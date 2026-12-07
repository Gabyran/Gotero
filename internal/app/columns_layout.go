package app

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

const tableLayoutPref = "table.layout"

type savedTableLayout struct {
	Order  []string           `json:"order,omitempty"`
	Widths map[string]float32 `json:"widths,omitempty"`
}

func tableLayoutKnown(known map[string]bool, id string) bool {
	return known[id] || strings.HasPrefix(id, "xpi:")
}

func (a *App) colLayout() ui.TableLayout { return a.lv().columns.Peek() }

func (a *App) setColLayout(order []string, widths map[string]float32) {
	a.lv().columns.Set(ui.TableLayout{Order: order, Widths: widths})
}

func (a *App) columnsChanged() { bumpRev(a.lv().cols) }

func (a *App) loadTableLayout() {
	a.tblLayoutSeen = ""
	raw := strings.TrimSpace(a.st.Pref(tableLayoutPref, ""))
	if raw == "" {
		return
	}
	var saved savedTableLayout
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		return
	}
	known := map[string]bool{}
	for _, c := range libColumnDefs {
		known[c.ID] = true
	}
	order := make([]string, 0, len(saved.Order))
	seen := map[string]bool{}
	for _, id := range saved.Order {
		if !tableLayoutKnown(known, id) || seen[id] {
			continue
		}
		seen[id] = true
		order = append(order, id)
	}
	widths := map[string]float32{}
	for id, w := range saved.Widths {
		if !tableLayoutKnown(known, id) || w <= 0 || math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) {
			continue
		}
		widths[id] = w
	}
	lay := a.colLayout()
	if len(order) > 0 {
		lay.Order = order
	}
	if len(widths) > 0 {
		lay.Widths = widths
	}
	a.setColLayout(lay.Order, lay.Widths)
	a.tblLayoutSeen = a.tableLayoutJSON()
}

func (a *App) tableLayoutJSON() string {
	lay := a.colLayout()
	known := map[string]bool{}
	for _, c := range libColumnDefs {
		known[c.ID] = true
	}
	var saved savedTableLayout
	seen := map[string]bool{}
	for _, id := range lay.Order {
		if !tableLayoutKnown(known, id) || seen[id] {
			continue
		}
		seen[id] = true
		saved.Order = append(saved.Order, id)
	}
	for id, w := range lay.Widths {
		if !tableLayoutKnown(known, id) || w <= 0 || math.IsNaN(float64(w)) || math.IsInf(float64(w), 0) {
			continue
		}
		if saved.Widths == nil {
			saved.Widths = map[string]float32{}
		}
		saved.Widths[id] = w
	}
	if len(saved.Order) == 0 && len(saved.Widths) == 0 {
		return ""
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		return ""
	}
	return string(raw)
}

func (a *App) saveTableLayout() {
	cur := a.tableLayoutJSON()
	if cur == a.tblLayoutSeen {
		return
	}
	a.tblLayoutSeen = cur
	if err := a.st.SetPref(tableLayoutPref, cur); err != nil {
		a.logf("table layout: %v", err)
	}
}
