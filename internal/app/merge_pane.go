//go:build mygo_v0_pending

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
		if a.isDuplicates() && len(a.items) == 0 {
			a.mergeEmptyState(c)
			return true
		}
		return false
	}
	if !slices.Equal(a.merge.group, group) {
		a.loadMerge(group)
	}
	m := &a.merge
	t := c.Theme()
	mt := margin(t)

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		ui.Column(c).Shrink(0).Padding(16, 16, 12, 16).Gap(8).
			BorderWidth(0, 0, 1, 0).BorderColor(mt.Separator).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, tr("合并重复")).Font(settingsTitleFont).FontSize(17).FontWeight(600).LineHeight(1.25).TextColor(t.Text)
				ui.Spacer(c)
				heading := trf("%d 个重复条目", len(group))
				if len(a.dupAdhoc) > 1 {
					heading = trf("%d 个条目", len(group))
				}
				ui.Box(c).Padding(2, 8).Radius(999).Background(mt.Fill).Border(1, mt.Separator).Children(func() {
					ui.Text(c, heading).FontSize(11).TextColor(t.TextMuted).SingleLine()
				})
			})
			ui.Text(c, tr("主条目")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Margin(2, 0, 0, 0)
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				for _, id := range group {
					on := id == m.master
					title := m.titles[id]
					if title == "" {
						title = tr("(无标题)")
					}
					b := ui.ButtonBase(c.Key(fmt.Sprintf("merge%d", id))).
						FillWidth().Padding(8, 10).Radius(8).Gap(8).AlignItems(ui.Center).Label(title)
					if on {
						b.Background(mt.AccentSoft).Border(1, t.Accent.Alpha(0.45))
					} else {
						b.Background(t.Surface).Border(1, t.Border)
						if b.Hovered() {
							b.Background(t.SurfaceHover)
						}
					}
					b.Children(func() {
						radio := ui.Row(c).Size(14, 14).Radius(7).Center().Shrink(0).Background(t.Surface)
						if on {
							radio.Border(1.5, t.Accent).Children(func() {
								ui.Box(c).Size(6, 6).Radius(3).Background(t.Accent)
							})
						} else {
							radio.Border(1.5, mt.SeparatorStrong)
						}
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
							weight := 400
							if on {
								weight = 600
							}
							ui.Text(c, title).FontSize(12.5).FontWeight(weight).TextColor(t.Text).SingleLine()
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								ui.Text(c, mergeDate(m.added[id])).FontSize(11).TextColor(t.TextMuted).SingleLine()
								if on {
									ui.Text(c, tr("保留")).FontSize(10.5).FontWeight(600).TextColor(t.Accent).SingleLine()
								}
							})
						})
					})
					if b.Clicked() && !on {
						m.master = id
						m.pick = map[string]string{}
					}
				}
			})
		})

		ui.Scroll(c).Grow(1).Padding(12, 16, 16, 16).Children(func() {
			ui.Text(c, tr("字段")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Margin(0, 0, 8, 0)
			a.mergeFields(c, t)
		})

		ui.Row(c).Shrink(0).Padding(10, 16).Gap(8).AlignItems(ui.Center).
			Background(mt.Margin).BorderWidth(1, 0, 0, 0).BorderColor(mt.Separator).Children(func() {
			ui.Text(c, tr("非主条目将移入回收站")).FontSize(11).TextColor(t.TextMuted).Grow(1).Shrink(1).SingleLine()
			if ui.PrimaryButton(c.Key("merge-commit"), trf("合并 %d 个条目", len(group))).Clicked() {
				a.doMerge()
			}
		})
	})
	return true
}

func (a *App) mergeEmptyState(c *ui.Context) {
	t := c.Theme()
	mt := margin(t)
	ui.Column(c).Fill().Center().Background(t.Background).Padding(24).Gap(10).Children(func() {
		ui.Row(c).Size(44, 44).Radius(22).Center().Background(mt.Fill).Border(1, mt.Separator).Children(func() {
			ui.Icon(c, icons.Get("check")).FontSize(20).TextColor(mt.OK)
		})
		ui.Text(c, tr("没有重复条目")).Font(settingsTitleFont).FontSize(16).FontWeight(600).TextColor(t.Text)
		ui.Text(c, tr("当前文库中没有检测到重复条目。")).
			FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).TextAlign(ui.Center).MaxWidth(240)
	})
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
	mt := margin(t)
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
	if len(names) == 0 {
		return
	}
	a.settingsCard(c, func() {
		for idx, name := range names {
			if idx > 0 {
				a.settingsRowSep(c)
			}
			label := fieldName(name)
			val := mergeValue(m.fields[m.master], name)
			if v, ok := m.pick[name]; ok {
				val = v
			}
			shown := mergeFieldValue(name, val)
			if shown == "" {
				shown = "—"
			}
			opts := values[name]
			ui.Row(c).FillWidth().Padding(8, 12).Gap(8).AlignItems(ui.Start).Children(func() {
				ui.Text(c, label).Width(68).Shrink(0).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				ui.Text(c, shown).Grow(1).Shrink(1).MinWidth(0).FontSize(12.5).LineHeight(1.38).TextColor(t.Text).Selectable().MaxLines(3)
				if len(opts) < 2 {
					return
				}
				open := m.openName == name
				_, overridden := m.pick[name]
				b := ui.ButtonBase(c.Key("mrg"+name)).Height(22).Padding(0, 6).Radius(5).Gap(3).
					AlignItems(ui.Center).Justify(ui.Center).Shrink(0).
					Label("选择" + label).Tooltip(tr("选择其他版本的值"))
				col := t.TextMuted
				if overridden {
					col = t.Accent
					b.Background(mt.AccentSoft).Border(1, t.Accent.Alpha(0.35))
				} else {
					b.Background(mt.Fill).Border(1, mt.Separator)
				}
				if b.Hovered() {
					b.Background(t.SurfaceHover)
				}
				b.Children(func() {
					ui.Text(c, trf("%d 项", len(opts))).FontSize(10.5).TextColor(col).SingleLine()
					ui.Icon(c, icons.Get("chevron-down")).FontSize(11).TextColor(col)
				})
				if b.Clicked() {
					open = !open
					if open {
						m.openName = name
					} else {
						m.openName = ""
					}
				}
				marginPopover(c, b, &open, func() {
					for _, o := range opts {
						it := ui.ButtonBase(c.Key("mrgv"+name+o.shown)).Padding(4, 10).Radius(5).Label("使用 " + o.shown)
						hovered := it.Hovered()
						if hovered {
							it.Background(t.SurfaceHover)
						}
						hoverFade(it, hovered)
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
			})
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
