package app

import (
	"slices"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/tagmatch"
)

const quickTagSuggestions = 8

type quickTagSignals struct {
	open *ui.Signal[bool]
	text *ui.Signal[string]
	rev  *ui.Signal[int]
}

type quickTagState struct {
	open  bool
	text  string
	sel   int
	items []string
	sigs  *quickTagSignals
}

func (q *quickTagState) sig() *quickTagSignals {
	if q.sigs == nil {
		q.sigs = &quickTagSignals{
			open: ui.NewSignal(q.open),
			text: ui.NewSignal(q.text),
			rev:  ui.NewSignal(0),
		}
	}
	return q.sigs
}

type tagMergeSignals struct {
	open *ui.Signal[bool]
	text *ui.Signal[string]
	rev  *ui.Signal[int]
}

type tagMergeState struct {
	open  bool
	from  string
	text  string
	sel   int
	items []string
	sigs  *tagMergeSignals
}

func (m *tagMergeState) sig() *tagMergeSignals {
	if m.sigs == nil {
		m.sigs = &tagMergeSignals{
			open: ui.NewSignal(m.open),
			text: ui.NewSignal(m.text),
			rev:  ui.NewSignal(0),
		}
	}
	return m.sigs
}

func (a *App) quickTagOpen() {
	if len(a.wp2bChosenIDs()) == 0 {
		a.setStatus(tr("先在列表里选中条目，再打标签"))
		return
	}
	qt := &a.srch.tp.qt
	qs := qt.sig()
	qt.open = true
	qt.text = ""
	qt.sel = -1
	qt.items = a.tagPickerItems("")
	qs.text.Set("")
	qs.open.Set(true)
	bumpRev(qs.rev)
}

func (a *App) tagPickerNames() []string {
	tags := a.sig().tags.Peek()
	out := make([]string, 0, len(tags)+len(a.srch.tp.pinned))
	seen := map[string]bool{}
	for _, n := range a.srch.tp.pinned {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, n := range tags {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

func (a *App) tagPickerItems(q string) []string {
	q = strings.TrimSpace(q)
	if q == "" {
		names := a.tagPickerNames()
		if len(names) > quickTagSuggestions {
			names = names[:quickTagSuggestions]
		}
		return names
	}
	return tagmatch.Top(q, a.tagPickerNames(), quickTagSuggestions)
}

func (a *App) chosenTagState() (map[int64]bool, map[string]bool) {
	ids := a.wp2bChosenIDs()
	set := make(map[int64]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	has := map[string]bool{}
	first := true
	for id := range set {
		seen := map[string]bool{}
		for _, t := range a.srch.itemTags[id] {
			seen[t.Name] = true
		}
		if first {
			for n := range seen {
				has[n] = true
			}
			first = false
			continue
		}
		for n := range has {
			if !seen[n] {
				delete(has, n)
			}
		}
	}
	return set, has
}

func (a *App) refreshQuickTagItems() {
	qt := &a.srch.tp.qt
	qs := qt.sig()
	qt.text = qs.text.Peek()
	qt.items = a.tagPickerItems(qt.text)
	if qt.sel >= len(qt.items) {
		qt.sel = len(qt.items) - 1
	}
	bumpRev(qs.rev)
}

func (a *App) quickTagDialog() {
	qt := &a.srch.tp.qt
	qs := qt.sig()
	ui.Watch(qs.open.Get, func(on, _ bool) {
		qt.open = on
		if on {
			a.refreshQuickTagItems()
		}
	})
	marginModal(qs.open, func() {
		moveSel := func(delta int) {
			if delta > 0 {
				if len(qt.items) > 0 {
					qt.sel = min(qt.sel+1, len(qt.items)-1)
					bumpRev(qs.rev)
				}
			} else {
				qt.sel = max(qt.sel-1, -1)
				bumpRev(qs.rev)
			}
		}
		ui.Column().Style(s.Width(380), s.Gap(spaceGroup)).Children(func() {
			ui.Text(tr("给选中的条目打标签")).Style(s.FontWeight(s.Bold))
			ui.Text(func() string {
				qs.rev.Get()
				ids, _ := a.chosenTagState()
				return trf("已选中 %d 个条目。输入文字筛选已有标签，拼音首字母也认，回车会把匹配到的标签加上；已有该标签时再回车就取消。", len(ids))
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))

			ui.SearchField(qs.text).
				Placeholder(tr("输入标签，或从下面挑一个")).
				OnChange(func() {
					qt.sel = -1
					a.refreshQuickTagItems()
				}).
				OnSubmit(a.quickTagApply).
				OnTextKey(func(k ui.TextKey) bool {
					switch k.Key {
					case ui.KeyDown:
						moveSel(1)
						return true
					case ui.KeyUp:
						moveSel(-1)
						return true
					case ui.KeyEscape:
						qt.open = false
						qs.open.Set(false)
						return true
					}
					return false
				}).
				Style(s.Grow(1)).AutoFocus().Label(tr("标签名称"))

			ui.Column().Style(s.Gap(0)).Children(func() {
				ui.Dynamic(func() {
					qs.rev.Get()
					_, has := a.chosenTagState()
					for i, name := range qt.items {
						i, name := i, name
						a.tagPickRow(i == qt.sel, name, has[name], func() {
							qt.text = name
							qs.text.Set(name)
							qt.sel = -1
							a.quickTagApply()
						})
					}
				})
			})

			ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Text(tr("上下键选择，回车确认")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				ui.Button(tr("关闭")).OnClick(func() {
					qt.open = false
					qs.open.Set(false)
				})
			})
		})
		ui.Shortcut(0, ui.KeyEscape, func() {
			qt.open = false
			qs.open.Set(false)
		})
		ui.Shortcut(0, ui.KeyDown, func() { moveSel(1) })
		ui.Shortcut(0, ui.KeyUp, func() { moveSel(-1) })
	})
}

func (a *App) tagPickRow(sel bool, name string, has bool, pick func()) {
	ui.ButtonBase().Key("tagpick:"+name).KeepFocus().
		Style(
			s.Grow(1), s.Padding(spaceTight, spaceGroup), s.Radius(4), s.Gap(spaceGroup), s.Align(s.Center),
			s.When(sel, s.Background(s.Palette.Selection)),
			s.When(!sel, s.Hover(s.Background(s.Palette.SurfaceHover))),
		).
		Label(trf("选 %s", name)).
		OnClick(pick).
		Children(func() {
			color := a.itemTagColor(name)
			if color != "" {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Hex(color)), s.NoShrink(true))
			} else {
				ui.Icon(icons.Get("tag")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
			ui.Text(name).Style(s.FontSize(12), s.Grow(1), s.SingleLine(true))
			if has {
				ui.Text(tr("已加")).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
		})
}

func (a *App) quickTagName() string {
	qt := &a.srch.tp.qt
	text := strings.TrimSpace(qt.text)
	if qt.sel >= 0 && qt.sel < len(qt.items) {
		return qt.items[qt.sel]
	}
	if text == "" {
		return ""
	}
	for _, name := range a.sig().tags.Peek() {
		if strings.EqualFold(name, text) {
			return name
		}
	}
	if len(qt.items) > 0 && tagmatch.InitialsMatch(text, qt.items[0]) {
		return qt.items[0]
	}
	return text
}

func (a *App) quickTagApply() {
	qt := &a.srch.tp.qt
	qs := qt.sig()
	qt.text = qs.text.Peek()
	qt.items = a.tagPickerItems(qt.text)
	name := a.quickTagName()
	if name == "" {
		return
	}
	ids := a.wp2bChosenIDs()
	if len(ids) == 0 {
		a.setStatus(tr("先在列表里选中条目，再打标签"))
		return
	}
	added, err := a.st.ToggleTag(ids, name)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.noteTagUse(name)
	tags, _ := a.st.ListTags()
	a.sig().tags.Set(tags)
	a.tagsSorted = nil
	a.wp2bLoadItemTags()
	a.refreshTags()
	a.tagPanelRefresh()
	if curD := a.sig().detail.Peek(); curD != nil {
		if d, err := a.st.Detail(curD.ID); err == nil {
			a.sig().detail.Set(d)
		}
	}
	if added {
		a.setStatus(trf("已给 %d 个条目加上标签“%s”", len(ids), name))
	} else {
		a.setStatus(trf("已从 %d 个条目取消标签“%s”", len(ids), name))
	}
	qt.text, qt.sel = "", -1
	qs.text.Set("")
	qt.items = a.tagPickerItems("")
	bumpRev(qs.rev)
	if len(a.srch.tags) > 0 {
		a.wp2bRunFilter()
	}
}

func (a *App) refreshTagMergeItems() {
	m := &a.srch.tp.merge
	ms := m.sig()
	m.text = ms.text.Peek()
	items := slices.Clone(a.tagPickerItems(m.text))
	for i, n := range items {
		if n == m.from {
			items = append(items[:i:i], items[i+1:]...)
			break
		}
	}
	m.items = items
	if m.sel >= len(m.items) {
		m.sel = len(m.items) - 1
	}
	bumpRev(ms.rev)
}

func (a *App) tagMergeOpen(from string) {
	m := &a.srch.tp.merge
	ms := m.sig()
	m.open = true
	m.from = from
	m.text = ""
	m.sel = -1
	ms.text.Set("")
	a.refreshTagMergeItems()
	ms.open.Set(true)
}

func (a *App) tagMergeDialog() {
	m := &a.srch.tp.merge
	ms := m.sig()
	ui.Watch(ms.open.Get, func(on, _ bool) {
		m.open = on
		if on {
			a.refreshTagMergeItems()
		}
	})
	marginModal(ms.open, func() {
		moveSel := func(delta int) {
			if delta > 0 {
				if len(m.items) > 0 {
					m.sel = min(m.sel+1, len(m.items)-1)
					if m.sel >= 0 {
						m.text = m.items[m.sel]
						ms.text.Set(m.text)
					}
					bumpRev(ms.rev)
				}
			} else {
				m.sel = max(m.sel-1, -1)
				if m.sel >= 0 && m.sel < len(m.items) {
					m.text = m.items[m.sel]
					ms.text.Set(m.text)
				}
				bumpRev(ms.rev)
			}
		}

		ui.Column().Style(s.Width(380), s.Gap(spaceGroup)).Children(func() {
			ui.Text(tr("合并标签")).Style(s.FontWeight(s.Bold))
			ui.Text(func() string {
				ms.rev.Get()
				return trf("把所有条目里的“%s”都换成你填的标签，原来的标签之后就不存在了。", m.from)
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))

			ui.SearchField(ms.text).
				Placeholder(tr("输入目标标签")).
				OnChange(func() {
					m.sel = -1
					a.refreshTagMergeItems()
				}).
				OnSubmit(a.tagMergeApply).
				OnTextKey(func(k ui.TextKey) bool {
					switch k.Key {
					case ui.KeyDown:
						moveSel(1)
						return true
					case ui.KeyUp:
						moveSel(-1)
						return true
					case ui.KeyEscape:
						m.open = false
						ms.open.Set(false)
						return true
					}
					return false
				}).
				Style(s.Grow(1)).AutoFocus().Label(tr("目标标签"))

			ui.Column().Style(s.Gap(0)).Children(func() {
				ui.Dynamic(func() {
					ms.rev.Get()
					for i, name := range m.items {
						i, name := i, name
						a.tagPickRow(i == m.sel, name, false, func() {
							m.text = name
							ms.text.Set(name)
							m.sel = -1
							bumpRev(ms.rev)
						})
					}
				})
			})

			ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
				ui.Button(tr("取消")).OnClick(func() {
					m.open = false
					ms.open.Set(false)
				})
				ui.Spacer()
				ui.PrimaryButton(tr("合并")).
					Disabled(func() bool { return strings.TrimSpace(ms.text.Get()) == "" }).
					OnClick(a.tagMergeApply)
			})
		})
		ui.Shortcut(0, ui.KeyEscape, func() {
			m.open = false
			ms.open.Set(false)
		})
		ui.Shortcut(0, ui.KeyDown, func() { moveSel(1) })
		ui.Shortcut(0, ui.KeyUp, func() { moveSel(-1) })
	})
}

func (a *App) tagMergeApply() {
	m := &a.srch.tp.merge
	ms := m.sig()
	if ms.text.Peek() != "" {
		m.text = ms.text.Peek()
	}
	into := strings.TrimSpace(m.text)
	if into == "" || into == m.from {
		return
	}
	n, err := a.st.MergeTagAll(m.from, into)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	m.open = false
	ms.open.Set(false)
	old, intoName := m.from, into
	a.tagPinRename(old, intoName)
	m.from, m.text = "", ""
	ms.text.Set("")
	a.noteTagUse(intoName)
	tags, _ := a.st.ListTags()
	a.sig().tags.Set(tags)
	a.tagsSorted = nil
	roots := make([]string, 0, len(a.srch.tags))
	for root := range a.srch.tags {
		roots = append(roots, root)
	}
	sort.Strings(roots)
	for _, root := range roots {
		if root == old {
			delete(a.srch.tags, root)
			a.srch.tags[intoName] = true
		}
	}
	cur := a.sig().cur.Peek()
	if cur.kind == "tag" && cur.name == old {
		cur.name = intoName
		a.setCurScope(cur)
	}
	a.wp2bLoadItemTags()
	a.refreshTags()
	a.tagPanelRefresh()
	if curD := a.sig().detail.Peek(); curD != nil {
		if d, err := a.st.Detail(curD.ID); err == nil {
			a.sig().detail.Set(d)
		}
	}
	if len(a.srch.tags) > 0 || cur.kind == "tag" {
		a.wp2bRunFilter()
	}
	a.setStatus(trf("已把 %d 个条目的标签“%s”合并到“%s”", n, old, intoName))
}
