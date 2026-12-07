//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

type changeParentState struct {
	open  bool
	ids   []int64
	query string
	seen  string
	rows  []store.Row
	stand string
}

func (a *App) canChangeParent(ids []int64) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if _, ok := a.kid[id]; !ok {
			return false
		}
	}
	return true
}

func (a *App) openChangeParent(ids []int64) {
	d := &a.cpar
	d.open, d.ids = true, append([]int64{}, ids...)
	d.query, d.seen, d.rows, d.stand = "", "", nil, ""
	notes, atts, parent := 0, 0, false
	for _, id := range ids {
		k, ok := a.kid[id]
		if !ok {
			continue
		}
		if k.Note {
			notes++
		} else {
			atts++
		}
		if k.Parent != 0 {
			parent = true
		}
	}
	switch {
	case notes == len(ids):
		d.stand = "转为独立笔记"
	case atts == len(ids):
		d.stand = "转为独立附件"
	default:
		d.stand = "转为独立"
	}
	if !parent || !a.canMakeStandalone(ids) {
		d.stand = ""
	}
}

func (a *App) canMakeStandalone(ids []int64) bool {
	for _, id := range ids {
		if !a.st.ChildCanBeStandalone(id) {
			return false
		}
	}
	return true
}

func (a *App) changeParentCandidates() []store.Row {
	d := &a.cpar
	if d.seen == d.query && d.rows != nil {
		return d.rows
	}
	d.seen = d.query
	skip := map[int64]bool{}
	for _, id := range d.ids {
		skip[id] = true
	}
	var rows []store.Row
	var err error
	if strings.TrimSpace(d.query) == "" {
		rows, err = a.st.ListItems(store.CollAll, "title", false, 60)
	} else {
		var hits []store.Hit
		hits, err = a.st.Search(d.query, 50)
		if err == nil {
			ids := make([]int64, 0, len(hits))
			for _, h := range hits {
				ids = append(ids, h.ID)
			}
			rows, err = a.st.RowsByIDs(ids, "title", false)
		}
	}
	if err != nil {
		a.setStatus(err.Error())
		return nil
	}
	out := make([]store.Row, 0, len(rows))
	for _, r := range rows {
		if skip[r.ID] || !relatedPickable(r.Type) {
			continue
		}
		out = append(out, r)
	}
	if len(out) > 50 {
		out = out[:50]
	}
	d.rows = out
	return out
}

func (a *App) changeParentDialog(c *ui.Context) {
	d := &a.cpar
	if !d.open {
		return
	}
	t := c.Theme()
	rows := a.changeParentCandidates()
	marginModal(c, &d.open, func() {
		ui.Column(c).Width(420).Gap(8).Children(func() {
			ui.Text(c, "选择条目").Bold()
			ui.TextInput(c, &d.query).AutoFocus().Label("搜索条目").Placeholder("搜索条目")
			ui.Scroll(c).Height(300).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					if len(rows) == 0 {
						ui.Text(c, "没有匹配的条目").FontSize(12).TextColor(t.TextMuted)
					}
					for _, r := range rows {
						title := r.Title
						if title == "" {
							title = "(无标题)"
						}
						b := ui.ButtonBase(c.Key(fmt.Sprintf("cparpick:%d", r.ID))).Padding(4, 6).Radius(5).Gap(7).AlignItems(ui.Center).Label(title)
						hovered := b.Hovered()
						if hovered {
							b.Background(t.SurfaceHover)
						}
						hoverFade(b, hovered)
						b.Children(func() {
							ui.Icon(c, icons.ItemType(r.Type)).FontSize(13).TextColor(t.TextMuted)
							ui.Text(c, title).FontSize(12.5).SingleLine().Grow(1).Shrink(1)
						})
						if b.Clicked() {
							a.changeParent(d.ids, r.ID)
						}
					}
				})
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if d.stand != "" && ui.Button(c, d.stand).Clicked() {
					a.changeParent(d.ids, 0)
				}
				if ui.Button(c, "取消").Clicked() {
					d.open = false
				}
			})
		})
	})
}

func (a *App) changeParent(ids []int64, parent int64) {
	if len(ids) == 0 {
		return
	}
	if err := a.st.ChangeParentItem(ids, parent); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.cpar.open = false
	if parent == 0 {
		a.setStatus(fmt.Sprintf("将 %d 个条目转换为独立条目", len(ids)))
	} else {
		a.setStatus(fmt.Sprintf("为 %d 个条目改变上级条目", len(ids)))
	}
	a.refreshLibrary(ids[0])
}
