package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type collPathRow struct {
	ID     int64
	Name   string
	Depth  int
	Direct bool
}

func (a *App) libCollSection(t *ui.Theme) {
	ui.Dynamic(func() {
		d := a.sig().detail.Get()
		a.sig().colls.Get()
		if d == nil || a.st == nil {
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
		a.libCollRow("lib", "library-big", libName, 0, false, 0, d.ID)
		for _, r := range a.collPathRows(direct) {
			a.libCollRow(fmt.Sprintf("%d", r.ID), "folder", r.Name, r.Depth, r.Direct, r.ID, d.ID)
		}
	})
}

func (a *App) libCollRow(key, icon, name string, depth int, direct bool, coll, item int64) {
	hovered := ui.NewSignal(false)
	row := ui.Row().Key("libcollrow:"+key).
		Style(s.Padding(0, spaceTight), s.Radius(5), s.Gap(spaceTight), s.Align(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).
		OnHover(hovered.Set)
	row.Children(func() {
		if depth > 0 {
			ui.Box().Style(s.Width(float32(depth*16)), s.NoShrink(true))
		}
		ui.ButtonBase().Key("libcoll:"+key).
			Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Padding(spaceTight, spaceTight), s.Radius(4), s.Gap(spaceGroup), s.Align(s.Center)).
			Label(name).
			OnClick(func() { a.openLibCollItem(coll, item) }).
			Children(func() {
				ui.Icon(icons.Get(icon)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				tx := ui.Text(name).Style(s.FontSize(12.5), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				if !direct {
					tx.Style(s.TextColor(s.Palette.TextMuted))
				}
			})
		if coll > 0 && direct {
			a.tinyButtonWhen(fmt.Sprintf("libcollrm:%d", coll), "minus", "从分类中移除", "从分类中移除", hovered.Get).
				OnClick(func() { a.removeItemFromColl(coll, item) })
		}
	})
}

func (a *App) collPathRows(direct map[int64]bool) []collPathRow {
	colls := a.sig().colls.Peek()
	keep := a.collPathKeep(direct)
	var out []collPathRow
	var walk func(parent int64, depth int)
	walk = func(parent int64, depth int) {
		for _, c := range colls {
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
	colls := a.sig().colls.Peek()
	keep := map[int64]bool{}
	var mark func(id int64) bool
	mark = func(id int64) bool {
		ok := direct[id]
		for _, c := range colls {
			if c.Parent == id && mark(c.ID) {
				ok = true
			}
		}
		keep[id] = ok
		return ok
	}
	for _, c := range colls {
		if c.Parent == 0 {
			mark(c.ID)
		}
	}
	return keep
}

func (a *App) openLibCollItem(coll, item int64) {
	k := "lib"
	if coll > 0 {
		k = fmt.Sprintf("coll:%d", coll)
	}
	a.goNav(k)
	if len(sectionIcons) == 0 {
		if coll > 0 {
			name := ""
			for _, c := range a.sig().colls.Peek() {
				if c.ID == coll {
					name = c.Name
					break
				}
			}
			a.selectScope("coll", coll, name)
		} else {
			a.selectScope("lib", 0, tr(libName))
		}
	}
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
	a.wp2bRefreshLibrary(item)
}
