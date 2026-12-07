//go:build mygo_v0_pending

package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type collPathRow struct {
	ID     int64
	Name   string
	Depth  int
	Direct bool
}

func (a *App) libCollSection(c *ui.Context, t *ui.Theme) {
	d := a.detail
	if d == nil {
		return
	}
	ids, err := a.st.ItemCollections(d.ID)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	direct := make(map[int64]bool, len(ids))
	for _, id := range ids {
		direct[id] = true
	}
	a.libCollRow(c, t, "lib", "library-big", libName, 0, false, 0, d.ID)
	for _, r := range a.collPathRows(direct) {
		a.libCollRow(c, t, fmt.Sprintf("%d", r.ID), "folder", r.Name, r.Depth, r.Direct, r.ID, d.ID)
	}
}

func (a *App) libCollRow(c *ui.Context, t *ui.Theme, key, icon, name string, depth int, direct bool, coll, item int64) {
	row := ui.Row(c).Padding(0, 4).Radius(5).Gap(2).AlignItems(ui.Center)
	hover := row.Hovered()
	if hover {
		row.Background(t.SurfaceHover)
	}
	hoverFade(row, hover)
	row.Children(func() {
		if depth > 0 {
			ui.Box(c).Width(float32(depth * 16)).Shrink(0)
		}
		label := ui.ButtonBase(c.Key("libcoll:"+key)).Grow(1).Padding(3, 2).Radius(4).Gap(7).AlignItems(ui.Center).Label(name)
		label.Children(func() {
			ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(t.TextMuted)
			text := ui.Text(c, name).FontSize(12.5).SingleLine().Grow(1).Shrink(1)
			if !direct {
				text.TextColor(t.TextMuted)
			}
		})
		if label.Clicked() {
			a.afterBuild(func() { a.openLibCollItem(coll, item) })
		}
		if coll > 0 && direct {
			if a.tinyButton(c, t, fmt.Sprintf("libcollrm:%d", coll), "minus", "从分类中移除", "从分类中移除", hover).Clicked() {
				a.afterBuild(func() { a.removeItemFromColl(coll, item) })
			}
		}
	})
}

func (a *App) collPathRows(direct map[int64]bool) []collPathRow {
	keep := a.collPathKeep(direct)
	var out []collPathRow
	var walk func(parent int64, depth int)
	walk = func(parent int64, depth int) {
		for _, c := range a.colls {
			if c.Parent != parent || !keep[c.ID] {
				continue
			}
			out = append(out, collPathRow{ID: c.ID, Name: c.Name, Depth: depth, Direct: direct[c.ID]})
			walk(c.ID, depth+1)
		}
	}
	walk(0, 0)
	return out
}

func (a *App) collPathKeep(direct map[int64]bool) map[int64]bool {
	keep := map[int64]bool{}
	var mark func(id int64) bool
	mark = func(id int64) bool {
		ok := direct[id]
		for _, c := range a.colls {
			if c.Parent == id && mark(c.ID) {
				ok = true
			}
		}
		keep[id] = ok
		return ok
	}
	for _, c := range a.colls {
		if c.Parent == 0 {
			mark(c.ID)
		}
	}
	return keep
}

func (a *App) navRowOf(k string) int {
	for i := 0; i < a.navTree.Rows(); i++ {
		if a.navTree.Item(i) == k {
			return i
		}
	}
	return -1
}

func (a *App) openLibCollItem(coll, item int64) {
	k := "lib"
	if coll > 0 {
		k = fmt.Sprintf("coll:%d", coll)
	}
	if i := a.navRowOf(k); i >= 0 {
		a.navRow = i
	}
	a.goNav(k)
	if i, ok := a.index[item]; ok {
		a.selectItem(i)
		a.selDirty = true
	}
	if a.win != nil {
		a.win.Update(func() {})
		a.win.Focus()
	}
}

func (a *App) removeItemFromColl(coll, item int64) {
	if err := a.st.RemoveFromCollection(coll, []int64{item}); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.refreshLibrary(item)
}
