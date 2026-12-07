package app

import (
	"fmt"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type creatorDrag struct {
	item int64
	from int
}

func (a *App) creatorCanDrag(n int) bool {
	return n > 1 && a.canEditTarget()
}

func (a *App) creatorGrip(i int) {
	es := a.ed.sig()
	canDrag := func() bool { return a.creatorCanDrag(len(es.creators.Get())) }
	ui.Show(canDrag, func() {
		ui.ButtonBase().Key(fmt.Sprintf("crg%d", i)).
			Style(s.Width(14), s.Height(20), s.NoShrink(true), s.Radius(4),
				s.Justify(s.Center), s.Align(s.Center), s.Cursor(s.CursorGrab)).
			Label(fmt.Sprintf("第 %d 个创建者拖动柄", i+1)).
			Tooltip("拖动以调整创建者顺序").
			DragFrom(func() any {
				if !a.creatorCanDrag(len(a.ed.creators)) {
					return nil
				}
				return creatorDrag{item: a.ed.item, from: i}
			}).
			Children(func() {
				ui.Icon(icons.Get("grip-vertical")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
	})
}

func (a *App) creatorRowDrag(row ui.Element, i int) {
	es := a.ed.sig()
	overSig := ui.NewSignal(false)
	canDrag := func() bool { return a.creatorCanDrag(len(es.creators.Get())) }
	row.Style(
		s.When(canDrag, s.Cursor(s.CursorGrab)),
		s.When(overSig, s.Background(s.Palette.Accent.Alpha(0.18)), s.Radius(4)),
	).DragFrom(func() any {
		if !a.creatorCanDrag(len(a.ed.creators)) {
			return nil
		}
		return creatorDrag{item: a.ed.item, from: i}
	}).OnDragOver(func(d creatorDrag, over bool) {
		overSig.Set(over && d.item == a.ed.item && d.from != i)
	}).OnDrop(func(d creatorDrag, _ ui.Point) {
		overSig.Set(false)
		if d.item == a.ed.item {
			a.dropCreator(d.item, d.from, i)
		}
	})
}

func (a *App) dropCreator(item int64, from, to int) {
	if !a.canEditTarget() || a.ed.item != item {
		return
	}
	if a.ed.key != "" {
		a.commitEdit(false)
	}
	cs := slices.Clone(a.ed.creators)
	if from < 0 || from >= len(cs) || to < 0 || to >= len(cs) || from == to {
		return
	}
	moved := cs[from]
	cs = slices.Delete(cs, from, from+1)
	cs = slices.Insert(cs, to, moved)
	a.ed.creators = cs
	a.ed.sig().creators.Set(slices.Clone(cs))
	a.saveCreators()
}
