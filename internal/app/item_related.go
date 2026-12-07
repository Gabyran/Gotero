//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

type relatedState struct {
	open  bool
	item  int64
	query string
	seen  string
	rows  []store.Row
}

func (a *App) relatedSection(c *ui.Context, t *ui.Theme) {
	d := a.detail
	if d == nil {
		return
	}
	rows := a.relatedRows(d.ID)
	open := !a.shut[secRelated]
	var p ui.CollapsibleParts
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		p = ui.CollapsibleBase(c.Key("secRelated"), &open)
		p.Trigger.Grow(1).Padding(9, 0, 6, 0).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("chevron-right")).FontSize(11).TextColor(t.TextMuted).Rotate(90 * p.Progress())
			ui.Text(c, tr("相关")).Bold().FontSize(12.5)
		})
		if a.tinyButton(c, t, "rel+", "plus", tr("添加相关条目"), tr("添加"), true).Clicked() {
			a.openRelatedPicker(d.ID)
		}
	})
	p.Panel(func() {
		ui.Column(c).Gap(4).Padding(0, 0, 8, 0).Children(func() {
			for _, r := range rows {
				a.relatedRow(c, t, d.ID, r)
			}
		})
	})
	a.paneSection(p.Trigger, sectionIcons[secRelated], "相关")
	a.setPaneOpen(secRelated, open)
	ui.Divider(c)
}

func (a *App) relatedRow(c *ui.Context, t *ui.Theme, id int64, r store.Row) {
	title := r.Title
	if title == "" {
		title = "(无标题)"
	}
	row := ui.Row(c).Padding(0, 4).Radius(5).Gap(2).AlignItems(ui.Center)
	hover := row.Hovered()
	if hover {
		row.Background(t.SurfaceHover)
	}
	hoverFade(row, hover)
	row.Children(func() {
		label := ui.ButtonBase(c.Key(fmt.Sprintf("rel:%d", r.ID))).Grow(1).Padding(3, 2).Radius(4).Gap(7).AlignItems(ui.Center).Label(title)
		label.Children(func() {
			ui.Icon(c, icons.ItemType(r.Type)).FontSize(13).TextColor(t.TextMuted)
			ui.Text(c, title).FontSize(12.5).SingleLine().Grow(1).Shrink(1)
		})
		if label.Clicked() {
			a.afterBuild(func() { a.revealItem(r.ID) })
		}
		if a.tinyButton(c, t, fmt.Sprintf("relrm:%d", r.ID), "minus", "移除相关条目", "移除", hover).Clicked() {
			a.afterBuild(func() { a.removeRelated(id, r.ID) })
		}
	})
}

func (a *App) relatedRows(id int64) []store.Row {
	ids, err := a.st.RelatedItems(id)
	if err != nil {
		a.setStatus(err.Error())
		return nil
	}
	rows, err := a.st.RowsByIDs(ids, "title", false)
	if err != nil {
		a.setStatus(err.Error())
		return nil
	}
	return rows
}

func (a *App) openRelatedPicker(id int64) {
	a.rel = relatedState{open: true, item: id}
}

func (a *App) removeRelated(id, other int64) {
	if err := a.st.RemoveRelated(id, other); err != nil {
		a.setStatus(err.Error())
	}
}

func (a *App) relatedCandidates() []store.Row {
	self := a.rel.item
	if a.rel.seen == a.rel.query && a.rel.rows != nil {
		return a.rel.rows
	}
	a.rel.seen = a.rel.query
	skip := map[int64]bool{self: true}
	if ids, err := a.st.RelatedItems(self); err == nil {
		for _, id := range ids {
			skip[id] = true
		}
	}
	var rows []store.Row
	var err error
	if strings.TrimSpace(a.rel.query) == "" {
		rows, err = a.st.ListItems(store.CollAll, "title", false, 60)
	} else {
		var hits []store.Hit
		hits, err = a.st.Search(a.rel.query, 50)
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
	a.rel.rows = out
	return out
}

func relatedPickable(typ string) bool {
	switch typ {
	case "note", "attachment", "annotation":
		return false
	}
	return true
}

func (a *App) relatedDialog(c *ui.Context) {
	if !a.rel.open || a.detail == nil {
		return
	}
	t := c.Theme()
	rows := a.relatedCandidates()
	marginModal(c, &a.rel.open, func() {
		ui.Column(c).Width(420).Gap(8).Children(func() {
			ui.Text(c, "添加相关条目").Bold()
			ui.TextInput(c, &a.rel.query).AutoFocus().Label("搜索条目").Placeholder("搜索条目")
			ui.Scroll(c).Height(300).Children(func() {
				ui.Column(c).Gap(2).Children(func() {
					for _, r := range rows {
						title := r.Title
						if title == "" {
							title = "(无标题)"
						}
						b := ui.ButtonBase(c.Key(fmt.Sprintf("relpick:%d", r.ID))).Padding(4, 6).Radius(5).Gap(7).AlignItems(ui.Center).Label(title)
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
							a.addRelated(a.rel.item, r.ID)
						}
					}
				})
			})
		})
	})
}

func (a *App) addRelated(id, other int64) {
	if err := a.st.AddRelated(id, other); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.rel.open = false
}
