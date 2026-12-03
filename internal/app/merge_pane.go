package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/model"
)

type mergeState struct {
	group    []int64
	master   int64
	added    map[int64]string
	titles   map[int64]string
	fields   map[int64][]model.Field
	pick     map[string]string
	openName string
}

func (a *App) mergePane(c *ui.Context) bool {
	group := a.mergeGroupOf(a.selID)
	if len(group) < 2 {
		return false
	}
	if !slices.Equal(a.merge.group, group) {
		a.loadMerge(group)
	}
	m := &a.merge
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		ui.Column(c).Shrink(0).Padding(12, 16, 10, 16).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				heading := "%d 个重复条目"
				if len(a.dupAdhoc) > 1 {
					heading = "%d 个条目"
				}
				ui.Text(c, fmt.Sprintf(heading, len(group))).FontSize(15).Bold()
				ui.Spacer(c)
				if ui.PrimaryButton(c, fmt.Sprintf("合并 %d 个条目", len(group))).Clicked() {
					a.doMerge()
				}
			})
			ui.Text(c, "主条目").FontSize(12).TextColor(t.TextMuted).Margin(4, 0, 0, 0)
			for _, id := range group {
				on := id == m.master
				title := m.titles[id]
				if title == "" {
					title = "(无标题)"
				}
				b := ui.ButtonBase(c.Key(fmt.Sprintf("merge%d", id))).Padding(2, 6).Gap(8).AlignItems(ui.Center).Label(title)
				if b.Hovered() && !on {
					b.Background(t.SurfaceHover)
				}
				b.Children(func() {
					col := t.TextMuted
					if on {
						col = t.Accent
					}
					ui.Text(c, title).TextColor(col).SingleLine().Grow(1).Shrink(1)
					ui.Text(c, mergeDate(m.added[id])).FontSize(11).TextColor(t.TextMuted)
				})
				if b.Clicked() && !on {
					m.master = id
					m.pick = map[string]string{}
				}
			}
		})
		ui.Scroll(c).Grow(1).Padding(6, 16, 16, 16).Children(func() {
			ui.Text(c, "字段").Bold().FontSize(12.5).Margin(0, 0, 6, 0)
			a.mergeFields(c, t)
		})
	})
	return true
}

func (a *App) loadMerge(group []int64) {
	m := &a.merge
	m.group = append([]int64{}, group...)
	m.added = map[int64]string{}
	m.titles = map[int64]string{}
	m.fields = map[int64][]model.Field{}
	m.pick = map[string]string{}
	for _, id := range group {
		d, err := a.st.Detail(id)
		if err != nil {
			continue
		}
		m.titles[id] = d.Title
		m.fields[id] = d.Fields
	}
	parts := make([]string, len(group))
	for i, id := range group {
		parts[i] = fmt.Sprint(id)
	}
	if r, err := a.st.Query(`SELECT id, added FROM items WHERE id IN (` + strings.Join(parts, ",") + `)`); err == nil {
		for r.Next() {
			m.added[r.Int("id")] = r.Str("added")
		}
	}
	m.master = group[0]
	for _, id := range group {
		if m.added[id] != "" && (m.added[m.master] == "" || m.added[id] < m.added[m.master]) {
			m.master = id
		}
	}
}

func (a *App) mergeFields(c *ui.Context, t *ui.Theme) {
	m := &a.merge
	var names []string
	seen := map[string]bool{}
	for _, id := range append([]int64{m.master}, m.group...) {
		for _, f := range m.fields[id] {
			if f.Value == "" || seen[f.Name] {
				continue
			}
			seen[f.Name] = true
			names = append(names, f.Name)
		}
	}
	type mergeOpt struct{ raw, shown string }
	values := map[string][]mergeOpt{}
	for _, name := range names {
		for _, id := range m.group {
			for _, f := range m.fields[id] {
				if f.Name != name || f.Value == "" {
					continue
				}
				shown := mergeFieldValue(name, f.Value)
				found := false
				for _, o := range values[name] {
					if o.shown == shown {
						found = true
						break
					}
				}
				if !found {
					values[name] = append(values[name], mergeOpt{raw: f.Value, shown: shown})
				}
			}
		}
	}
	ui.Grid(c).ColumnTracks(ui.Fixed(infoLabelColWidth()), ui.Fr(1), ui.Fixed(26)).GapX(8).GapY(4).Children(func() {
		for _, name := range names {
			label := fieldName(name)
			ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).TextAlign(ui.End).JustifySelf(ui.End)
			val := mergeValue(m.fields[m.master], name)
			if v, ok := m.pick[name]; ok {
				val = v
			}
			shown := mergeFieldValue(name, val)
			if shown == "" {
				shown = "—"
			}
			ui.Text(c, shown).FontSize(12.5).Selectable().MaxLines(3)
			opts := values[name]
			if len(opts) < 2 {
				ui.Text(c, "").FontSize(11)
				continue
			}
			open := m.openName == name
			b := ui.ButtonBase(c.Key("mrg" + name)).Width(22).Height(22).AlignItems(ui.Center).Justify(ui.Center).
				Label("选择" + label).Tooltip("选择其他版本的值")
			b.Children(func() {
				ui.Icon(c, icons.Get("chevron-down")).FontSize(12).TextColor(t.TextMuted)
			})
			if b.Clicked() {
				open = !open
				if open {
					m.openName = name
				} else {
					m.openName = ""
				}
			}
			ui.Popover(c, b, &open, func() {
				for _, o := range opts {
					it := ui.ButtonBase(c.Key("mrgv"+name+o.shown)).Padding(3, 10).Label("使用 " + o.shown)
					if it.Hovered() {
						it.Background(t.SurfaceHover)
					}
					it.Children(func() {
						ui.Text(c, o.shown).FontSize(12).SingleLine().Tooltip(o.shown)
					})
					if it.Clicked() {
						m.pick[name] = o.raw
						open = false
					}
				}
			})
			if open {
				m.openName = name
			} else if m.openName == name {
				m.openName = ""
			}
		}
	})
}

func (a *App) doMerge() {
	group := a.mergeGroupOf(a.selID)
	if len(group) < 2 {
		return
	}
	master := a.merge.master
	var others []int64
	for _, id := range group {
		if id != master {
			others = append(others, id)
		}
	}
	if err := a.st.MergeItems(master, others, a.merge.pick); err != nil {
		a.setStatus(err.Error())
		return
	}
	a.merge = mergeState{}
	a.dupAdhoc = nil
	a.dupNoSelect = true
	a.refreshLibrary(0)
}

func mergeFieldValue(name, val string) string {
	if name == "date" {
		return displayDate(val)
	}
	return val
}

func mergeValue(fields []model.Field, name string) string {
	for _, f := range fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func mergeDate(added string) string {
	if len(added) >= 10 {
		return added[:10]
	}
	return added
}
