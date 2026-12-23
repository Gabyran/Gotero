package app

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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

var (
	mergeHeadLook  = s.Of(s.NoShrink(true), s.Padding(spaceInset, spaceInset, spacePair, spaceInset), s.Gap(spaceGroup), s.BorderColor(marginStyle.Separator), s.BorderWidth(0, 0, 1, 0))
	mergeCountLook = s.Of(s.Padding(spaceHair, spaceGroup), s.Radius(999), s.Background(marginStyle.Fill), s.BorderWidth(1), s.BorderColor(marginStyle.Separator))
	mergeRowLook   = s.Of(s.Width(s.Fill), s.Padding(spaceGroup, spacePair), s.Radius(8), s.Gap(spaceGroup), s.Align(s.Center), s.BorderWidth(1))
	mergeRowOn     = s.Of(s.Background(marginStyle.AccentSoft), s.BorderColor(s.Palette.Accent.Alpha(0.45)))
	mergeRowOff    = s.Of(s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border), s.Hover(s.Background(s.Palette.SurfaceHover)))
	mergeRadioLook = s.Of(s.Width(14), s.Height(14), s.Radius(7), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Background(s.Palette.Surface), s.BorderWidth(1.5))
	mergeFootLook  = s.Of(s.NoShrink(true), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Center), s.Background(marginStyle.Margin), s.BorderColor(marginStyle.Separator), s.BorderWidth(1, 0, 0, 0))
	mergeEmptyLook = s.Of(s.Width(44), s.Height(44), s.Radius(22), s.Align(s.Center), s.Justify(s.Center), s.Background(marginStyle.Fill), s.BorderWidth(1), s.BorderColor(marginStyle.Separator))
	mergePickLook  = s.Of(s.Height(22), s.Padding(0, spaceGroup), s.Radius(5), s.Gap(spaceTight), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.BorderWidth(1), s.Hover(s.Background(s.Palette.SurfaceHover)))
	mergePickOn    = s.Of(s.Background(marginStyle.AccentSoft), s.BorderColor(s.Palette.Accent.Alpha(0.35)))
	mergePickOff   = s.Of(s.Background(marginStyle.Fill), s.BorderColor(marginStyle.Separator))
	mergeOptLook   = s.Of(s.Padding(spaceTight, spaceGroup), s.Radius(5), hoverFade(s.Background(s.Palette.SurfaceHover)))
)

func (a *App) mergePane() bool {
	group := a.mergeGroupOf(a.sig().selID.Peek())
	if len(group) < 2 {
		if a.isDuplicates() && len(a.sig().items.Peek()) == 0 {
			a.mergeEmptyState()
			return true
		}
		return false
	}
	if !slices.Equal(a.merge.group, group) {
		a.loadMerge(group)
	}
	m := &a.merge
	rev := ui.NewSignal(0)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Column().Style(mergeHeadLook).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(spaceGroup), s.Align(s.Baseline)).Children(func() {
				ui.Text(tr("合并重复")).Style(s.Font(settingsTitleFont), s.FontSize(17), s.FontWeight(600), s.LineHeight(1.25), s.TextColor(s.Palette.Text))
				ui.Spacer()
				heading := trf("%d 个重复条目", len(group))
				if len(a.dupAdhoc) > 1 {
					heading = trf("%d 个条目", len(group))
				}
				ui.Box().Style(mergeCountLook).Children(func() {
					ui.Text(heading).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
			})
			ui.Text(tr("主条目")).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Margin(spaceHair, 0, 0, 0))
			ui.Column().Style(s.Width(s.Fill), s.Gap(spaceGroup)).Children(func() {
				for _, id := range group {
					on := func() bool {
						rev.Get()
						return id == m.master
					}
					title := m.titles[id]
					if title == "" {
						title = tr("(无标题)")
					}
					b := ui.ButtonBase().Key(fmt.Sprintf("merge%d", id)).Label(title).Style(mergeRowLook, s.Dynamic(func() s.Attr {
						if on() {
							return mergeRowOn
						}
						return mergeRowOff
					}))
					b.Children(func() {
						ui.Row().Style(mergeRadioLook, s.BorderColor(func() s.Color {
							if on() {
								return s.Palette.Accent
							}
							return marginStyle.SeparatorStrong
						})).Children(func() {
							ui.Show(on, func() {
								ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(s.Palette.Accent))
							})
						})
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceTight)).Children(func() {
							ui.Text(title).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.SingleLine(true), s.FontWeight(func() s.Weight {
								if on() {
									return 600
								}
								return 400
							}))
							ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
								ui.Text(mergeDate(m.added[id])).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
								ui.Show(on, func() {
									ui.Text(tr("保留")).Style(s.FontSize(10.5), s.FontWeight(600), s.TextColor(s.Palette.Accent), s.SingleLine(true))
								})
							})
						})
					})
					b.OnClick(func() {
						if id == m.master {
							return
						}
						m.master = id
						m.pick = map[string]string{}
						bumpRev(rev)
					})
				}
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Padding(spacePair, spaceInset, spaceInset, spaceInset)).Children(func() {
			ui.Text(tr("字段")).Style(s.FontSize(11.5), s.FontWeight(600), s.TextColor(s.Palette.TextMuted), s.Margin(0, 0, spaceGroup, 0))
			ui.DynamicOn(rev.Get, func(int) { a.mergeFields(func() { bumpRev(rev) }) })
		})

		ui.Row().Style(mergeFootLook).Children(func() {
			ui.Text(tr("非主条目将移入回收站")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.Shrink(1), s.SingleLine(true))
			ui.PrimaryButton(trf("合并 %d 个条目", len(group))).Key("merge-commit").OnClick(a.doMerge)
		})
	})
	return true
}

func (a *App) mergeEmptyState() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Background(s.Palette.Background), s.Padding(spaceSection), s.Gap(spaceGroup)).Children(func() {
		ui.Row().Style(mergeEmptyLook).Children(func() {
			ui.Icon(icons.Get("check")).Style(s.FontSize(20), s.TextColor(marginStyle.OK))
		})
		ui.Text(tr("没有重复条目")).Style(s.Font(settingsTitleFont), s.FontSize(16), s.FontWeight(600), s.TextColor(s.Palette.Text))
		ui.Text(tr("当前文库中没有检测到重复条目。")).
			Style(s.FontSize(12), s.LineHeight(1.45), s.TextColor(s.Palette.TextMuted), s.TextAlign(s.Center), s.MaxWidth(240))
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

func (a *App) mergeFields(changed func()) {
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
	if len(names) == 0 {
		return
	}
	a.settingsCard(func() {
		for idx, name := range names {
			if idx > 0 {
				a.settingsRowSep()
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
			ui.Row().Style(s.Width(s.Fill), s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup), s.Align(s.Start)).Children(func() {
				ui.Text(label).Style(s.Width(68), s.NoShrink(true), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				ui.Text(shown).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(12.5), s.LineHeight(1.38), s.TextColor(s.Palette.Text), s.MaxLines(3)).Selectable()
				if len(opts) < 2 {
					return
				}
				open := ui.NewSignal(false)
				look, col := mergePickOff, s.Palette.TextMuted
				if _, overridden := m.pick[name]; overridden {
					look, col = mergePickOn, s.Palette.Accent
				}
				b := ui.ButtonBase().Key("mrg"+name).Style(mergePickLook, look).Label("选择" + label).Tooltip(tr("选择其他版本的值"))
				b.Children(func() {
					ui.Text(trf("%d 项", len(opts))).Style(s.FontSize(10.5), s.TextColor(col), s.SingleLine(true))
					ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(11), s.TextColor(col))
				})
				b.OnClick(func() { open.Set(!open.Peek()) })
				marginPopover(b, open, func() {
					for _, o := range opts {
						it := ui.ButtonBase().Key("mrgv" + name + o.shown).Style(mergeOptLook).Label("使用 " + o.shown)
						it.Children(func() {
							ui.Text(o.shown).Style(s.FontSize(12), s.SingleLine(true)).Tooltip(o.shown)
						})
						it.OnClick(func() {
							m.pick[name] = o.raw
							open.Set(false)
							changed()
						})
					}
				})
			})
		}
	})
}

func (a *App) doMerge() {
	group := a.mergeGroupOf(a.sig().selID.Peek())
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
