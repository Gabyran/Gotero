//go:build mygo_v0_pending

package app

import (
	"fmt"
	"slices"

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

func (a *App) creatorGrip(c *ui.Context, t *ui.Theme, i, n int) {
	if !a.creatorCanDrag(n) {
		return
	}
	b := ui.ButtonBase(c.Key(fmt.Sprintf("crg%d", i))).Width(14).Height(20).Shrink(0).Radius(4).
		Justify(ui.Center).AlignItems(ui.Center).Cursor(ui.CursorGrab).
		Label(fmt.Sprintf("第 %d 个创建者拖动柄", i+1)).Tooltip("拖动以调整创建者顺序")
	b.Drag(creatorDrag{item: a.ed.item, from: i})
	b.Children(func() {
		ui.Icon(c, icons.Get("grip-vertical")).FontSize(11).TextColor(t.TextMuted)
	})
}

func (a *App) creatorRowDrag(c *ui.Context, t *ui.Theme, row ui.Element, i, n int) {
	if !a.creatorCanDrag(n) {
		return
	}
	row.Cursor(ui.CursorGrab)
	row.Drag(creatorDrag{item: a.ed.item, from: i})
	if d, over := ui.DragOver[creatorDrag](row); over && d.item == a.ed.item && d.from != i {
		row.Background(t.Accent.Alpha(0.18)).Radius(4)
	}
	if d, ok := ui.Drop[creatorDrag](row); ok && d.item == a.ed.item {
		a.afterBuild(func() { a.dropCreator(d.item, d.from, i) })
	}
}

func (a *App) dropCreator(item int64, from, to int) {
	if !a.canEditTarget() || a.ed.item != item {
		return
	}
	if a.ed.key != "" {
		a.commitEdit(false)
	}
	cs := a.ed.creators
	if from < 0 || from >= len(cs) || to < 0 || to >= len(cs) || from == to {
		return
	}
	moved := cs[from]
	cs = slices.Delete(cs, from, from+1)
	cs = slices.Insert(cs, to, moved)
	a.ed.creators = cs
	a.saveCreators()
}
