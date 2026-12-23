package app

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

type changeParentSignals struct {
	open  *ui.Signal[bool]
	query *ui.Signal[string]
	stand *ui.Signal[string]
	rows  *ui.Signal[[]store.Row]
}

type changeParentState struct {
	open  bool
	ids   []int64
	query string
	seen  string
	rows  []store.Row
	stand string
	sigs  *changeParentSignals
}

func (d *changeParentState) sig() *changeParentSignals {
	if d.sigs == nil {
		d.sigs = &changeParentSignals{
			open:  ui.NewSignal(d.open),
			query: ui.NewSignal(d.query),
			stand: ui.NewSignal(d.stand),
			rows:  ui.NewSignalFunc[[]store.Row](d.rows, nil),
		}
	}
	return d.sigs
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
	cs := d.sig()
	d.open, d.ids = true, append([]int64{}, ids...)
	d.query, d.seen, d.rows, d.stand = "", "\x00", nil, ""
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
	cs.query.Set("")
	cs.stand.Set(d.stand)
	cs.rows.Set(a.changeParentCandidates())
	cs.open.Set(true)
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

func (a *App) changeParentDialog() {
	d := &a.cpar
	cs := d.sig()
	ui.Watch(cs.open.Get, func(on, _ bool) {
		d.open = on
	})
	marginModal(cs.open, func() {
		ui.Column().Style(s.Width(420), s.Gap(spaceGroup)).Children(func() {
			ui.Text("选择条目").Style(s.FontWeight(s.Bold))
			ui.TextInput(cs.query).Placeholder("搜索条目").OnChange(func() {
				d.query = cs.query.Peek()
				d.seen = "\x00"
				cs.rows.Set(a.changeParentCandidates())
			}).AutoFocus().Label("搜索条目")
			ui.ScrollView().Style(s.Height(300)).Children(func() {
				ui.Column().Style(s.Gap(spaceTight)).Children(func() {
					ui.Show(func() bool { return len(cs.rows.Get()) == 0 }, func() {
						ui.Text("没有匹配的条目").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					})
					ui.For(cs.rows, func(r store.Row) int64 { return r.ID }, func(r store.Row) {
						title := r.Title
						if title == "" {
							title = "(无标题)"
						}
						ui.ButtonBase().Key(fmt.Sprintf("cparpick:%d", r.ID)).
							Style(s.Padding(spaceTight, spaceGroup), s.Radius(5), s.Gap(spaceGroup), s.Align(s.Center), hoverFade(s.Background(s.Palette.SurfaceHover))).
							Label(title).
							OnClick(func() { a.changeParent(d.ids, r.ID) }).
							Children(func() {
								ui.Icon(icons.ItemType(r.Type)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
								ui.Text(title).Style(s.FontSize(12.5), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
							})
					})
				})
			})
			ui.Row().Style(s.Gap(spaceGroup), s.Justify(s.End)).Children(func() {
				ui.Show(func() bool { return cs.stand.Get() != "" }, func() {
					ui.Button(cs.stand).OnClick(func() { a.changeParent(d.ids, 0) })
				})
				ui.Button("取消").OnClick(func() {
					d.open = false
					cs.open.Set(false)
				})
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
	a.cpar.sig().open.Set(false)
	if parent == 0 {
		a.setStatus(fmt.Sprintf("将 %d 个条目转换为独立条目", len(ids)))
	} else {
		a.setStatus(fmt.Sprintf("为 %d 个条目改变上级条目", len(ids)))
	}
	a.wp2bRefreshLibrary(ids[0])
}
