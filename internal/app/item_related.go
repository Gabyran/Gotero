package app

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

type relatedSignals struct {
	open  *ui.Signal[bool]
	query *ui.Signal[string]
	rows  *ui.Signal[[]store.Row]
	rev   *ui.Signal[int]
}

type relatedState struct {
	open  bool
	item  int64
	query string
	seen  string
	rows  []store.Row
	sigs  *relatedSignals
}

func (r *relatedState) sig() *relatedSignals {
	if r.sigs == nil {
		r.sigs = &relatedSignals{
			open:  ui.NewSignal(r.open),
			query: ui.NewSignal(r.query),
			rows:  ui.NewSignalFunc[[]store.Row](r.rows, nil),
			rev:   ui.NewSignal(0),
		}
	}
	return r.sigs
}

func (a *App) relatedSection(t *ui.Theme) {
	rs := a.rel.sig()
	openSig := a.paneOpenSig(secRelated)
	rowsFn := func() []store.Row {
		rs.rev.Get()
		d := a.sig().detail.Get()
		if d == nil || a.st == nil {
			return nil
		}
		return a.relatedRows(d.ID)
	}
	var p *ui.CollapsibleParts
	ui.Row().Style(s.Align(s.Center)).Children(func() {
		p = ui.CollapsibleBase(openSig)
		p.Trigger.Key("secRelated").
			Style(s.Grow(1), s.Padding(spaceGroup, 0, spaceGroup, 0), s.Gap(spaceGroup), s.Align(s.Center)).
			Children(func() {
				ui.Icon(icons.Get("chevron-right")).Style(
					s.FontSize(11), s.TextColor(s.Palette.TextMuted),
					s.When(openSig, s.Rotate(90)),
					ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut}}),
				)
				ui.Text(tr("相关")).Style(s.FontWeight(s.Bold), s.FontSize(12.5))
			})
		a.tinyButton(t, "rel+", "plus", tr("添加相关条目"), tr("添加"), true).OnClick(func() {
			if d := a.sig().detail.Peek(); d != nil {
				a.openRelatedPicker(d.ID)
			}
		})
	})
	p.Panel(func(ui.Element) {
		ui.Column().Style(s.Gap(spaceTight), s.Padding(0, 0, spaceGroup, 0)).Children(func() {
			ui.For(rowsFn, func(r store.Row) int64 { return r.ID }, func(r store.Row) {
				a.relatedRow(r)
			})
		})
	})
	a.recordPaneSection(p.Trigger, secRelated, "相关")
	ui.Divider()
}

func (a *App) relatedRow(r store.Row) {
	title := r.Title
	if title == "" {
		title = "(无标题)"
	}
	hovered := ui.NewSignal(false)
	ui.Row().Key(fmt.Sprintf("relrow:%d", r.ID)).
		Style(s.Padding(0, spaceTight), s.Radius(5), s.Gap(spaceTight), s.Align(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).
		OnHover(hovered.Set).
		Children(func() {
			ui.ButtonBase().Key(fmt.Sprintf("rel:%d", r.ID)).
				Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Padding(spaceTight, spaceTight), s.Radius(4), s.Gap(spaceGroup), s.Align(s.Center)).
				Label(title).
				OnClick(func() {
					a.revealItem(r.ID)
					if len(condDefs()) == 0 {
						a.showInLibraryResolved(r.ID)
					}
				}).
				Children(func() {
					ui.Icon(icons.ItemType(r.Type)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					ui.Text(title).Style(s.FontSize(12.5), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				})
			a.tinyButtonWhen(fmt.Sprintf("relrm:%d", r.ID), "minus", "移除相关条目", "移除", hovered.Get).
				OnClick(func() {
					if d := a.sig().detail.Peek(); d != nil {
						a.removeRelated(d.ID, r.ID)
					}
				})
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
	rs := a.rel.sig()
	a.rel.open = true
	a.rel.item = id
	a.rel.query = ""
	a.rel.seen = "\x00"
	a.rel.rows = nil
	rs.query.Set("")
	rs.rows.Set(a.relatedCandidates())
	rs.open.Set(true)
}

func (a *App) removeRelated(id, other int64) {
	if err := a.st.RemoveRelated(id, other); err != nil {
		a.setStatus(err.Error())
		return
	}
	bumpRev(a.rel.sig().rev)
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

func (a *App) relatedDialog() {
	rs := a.rel.sig()
	ui.Watch(rs.open.Get, func(on, _ bool) {
		a.rel.open = on
	})
	marginModal(rs.open, func() {
		ui.Column().Style(s.Width(420), s.Gap(spaceGroup)).Children(func() {
			ui.Text("添加相关条目").Style(s.FontWeight(s.Bold))
			ui.TextInput(rs.query).Placeholder("搜索条目").OnChange(func() {
				a.rel.query = rs.query.Peek()
				a.rel.seen = "\x00"
				rs.rows.Set(a.relatedCandidates())
			}).AutoFocus().Label("搜索条目")
			ui.ScrollView().Style(s.Height(300)).Children(func() {
				ui.Column().Style(s.Gap(spaceTight)).Children(func() {
					ui.For(rs.rows, func(r store.Row) int64 { return r.ID }, func(r store.Row) {
						title := r.Title
						if title == "" {
							title = "(无标题)"
						}
						ui.ButtonBase().Key(fmt.Sprintf("relpick:%d", r.ID)).
							Style(s.Padding(spaceTight, spaceGroup), s.Radius(5), s.Gap(spaceGroup), s.Align(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).
							Label(title).
							OnClick(func() { a.addRelated(a.rel.item, r.ID) }).
							Children(func() {
								ui.Icon(icons.ItemType(r.Type)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
								ui.Text(title).Style(s.FontSize(12.5), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
							})
					})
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
	rs := a.rel.sig()
	rs.open.Set(false)
	bumpRev(rs.rev)
}
