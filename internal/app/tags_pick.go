//go:build mygo_v0_pending

package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/tagmatch"
)

const quickTagSuggestions = 8

type quickTagState struct {
	open  bool
	text  string
	sel   int
	items []string
}

type tagMergeState struct {
	open  bool
	from  string
	text  string
	sel   int
	items []string
}

func (a *App) quickTagOpen() {
	if len(a.chosenIDs()) == 0 {
		a.setStatus("先在列表里选中条目，再打标签")
		return
	}
	a.srch.tp.qt = quickTagState{open: true, sel: -1}
}

func (a *App) tagPickerNames() []string {
	out := make([]string, 0, len(a.tags)+len(a.srch.tp.pinned))
	seen := map[string]bool{}
	for _, n := range a.srch.tp.pinned {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for _, n := range a.tags {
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
	ids := a.chosenIDs()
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

func (a *App) quickTagDialog(c *ui.Context) {
	qt := &a.srch.tp.qt
	t := c.Theme()
	marginModal(c, &qt.open, func() {
		ids, has := a.chosenTagState()
		qt.items = a.tagPickerItems(qt.text)
		if qt.sel >= len(qt.items) {
			qt.sel = len(qt.items) - 1
		}
		ui.Column(c).Width(380).Gap(8).Children(func() {
			ui.Text(c, "给选中的条目打标签").Bold()
			ui.Text(c, fmt.Sprintf("已选中 %d 个条目。输入文字筛选已有标签，拼音首字母也认，回车会把匹配到的标签加上；已有该标签时再回车就取消。", len(ids))).
				FontSize(11.5).TextColor(t.TextMuted)
			field := ui.SearchField(c, &qt.text).Grow(1).AutoFocus().Label("标签名称").Placeholder("输入标签，或从下面挑一个")
			if field.Changed() {
				qt.sel = -1
			}
			submitted := field.Submitted()
			ui.Column(c).Gap(1).Children(func() {
				for i, name := range qt.items {
					a.tagPickRow(c, t, i == qt.sel, name, has[name], func() {
						qt.text = name
						qt.sel = -1
						a.quickTagApply()
					})
				}
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "上下键选择，回车确认").FontSize(11).TextColor(t.TextMuted).Grow(1)
				if ui.Button(c, "关闭").Clicked() {
					qt.open = false
				}
			})
			if submitted {
				a.quickTagApply()
			}
		})
		if c.Shortcut(0, ui.KeyEscape) {
			qt.open = false
		}
		if c.Shortcut(0, ui.KeyDown) && len(qt.items) > 0 {
			qt.sel = min(qt.sel+1, len(qt.items)-1)
		}
		if c.Shortcut(0, ui.KeyUp) {
			qt.sel = max(qt.sel-1, -1)
		}
	})
}

func (a *App) tagPickRow(c *ui.Context, t *ui.Theme, sel bool, name string, has bool, pick func()) {
	b := ui.ButtonBase(c.Key("tagpick:"+name)).Grow(1).Padding(3, 7).Radius(4).Gap(6).AlignItems(ui.Center).Label("选 " + name)
	switch {
	case sel:
		b.Background(t.Selection)
	case b.Hovered():
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		color := a.itemTagColor(name)
		if color != "" {
			ui.Box(c).Size(8, 8).Radius(4).Background(ui.Hex(color)).Shrink(0)
		} else {
			ui.Icon(c, icons.Get("tag")).FontSize(11).TextColor(t.TextMuted).Shrink(0)
		}
		ui.Text(c, name).FontSize(12).Grow(1).SingleLine()
		if has {
			ui.Text(c, "已加").FontSize(10.5).TextColor(t.TextMuted).Shrink(0)
		}
	})
	if b.Clicked() {
		pick()
	}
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
	for _, name := range a.tags {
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
	name := a.quickTagName()
	if name == "" {
		return
	}
	ids := a.chosenIDs()
	if len(ids) == 0 {
		a.setStatus("先在列表里选中条目，再打标签")
		return
	}
	added, err := a.st.ToggleTag(ids, name)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.noteTagUse(name)
	a.tags, _ = a.st.ListTags()
	a.tagsSorted = nil
	a.loadItemTags()
	a.refreshTags()
	if a.detail != nil {
		if d, err := a.st.Detail(a.detail.ID); err == nil {
			a.detail = d
		}
	}
	if added {
		a.setStatus(fmt.Sprintf("已给 %d 个条目加上标签“%s”", len(ids), name))
	} else {
		a.setStatus(fmt.Sprintf("已从 %d 个条目取消标签“%s”", len(ids), name))
	}
	qt.text, qt.sel = "", -1
	if len(a.srch.tags) > 0 {
		a.runFilter()
	}
}

func (a *App) tagMergeOpen(from string) {
	a.srch.tp.merge = tagMergeState{open: true, from: from, sel: -1}
}

func (a *App) tagMergeDialog(c *ui.Context) {
	m := &a.srch.tp.merge
	t := c.Theme()
	marginModal(c, &m.open, func() {
		m.items = a.tagPickerItems(m.text)
		for i, n := range m.items {
			if n == m.from {
				m.items = append(m.items[:i:i], m.items[i+1:]...)
				break
			}
		}
		if m.sel >= len(m.items) {
			m.sel = len(m.items) - 1
		}
		ui.Column(c).Width(380).Gap(8).Children(func() {
			ui.Text(c, "合并标签").Bold()
			ui.Text(c, "把所有条目里的“"+m.from+"”都换成你填的标签，原来的标签之后就不存在了。").
				FontSize(11.5).TextColor(t.TextMuted)
			field := ui.SearchField(c, &m.text).Grow(1).AutoFocus().Label("目标标签").Placeholder("输入目标标签")
			if field.Changed() {
				m.sel = -1
			}
			ui.Column(c).Gap(1).Children(func() {
				for i, name := range m.items {
					a.tagPickRow(c, t, i == m.sel, name, false, func() {
						m.text = name
						m.sel = -1
					})
				}
			})
			ui.Row(c).Gap(8).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					m.open = false
				}
				ui.Spacer(c)
				if ui.PrimaryButton(c, "合并").Disabled(strings.TrimSpace(m.text) == "").Clicked() {
					a.tagMergeApply()
				}
			})
			if field.Submitted() {
				a.tagMergeApply()
			}
		})
		if c.Shortcut(0, ui.KeyEscape) {
			m.open = false
		}
		if c.Shortcut(0, ui.KeyDown) && len(m.items) > 0 {
			m.sel = min(m.sel+1, len(m.items)-1)
			if m.sel >= 0 {
				m.text = m.items[m.sel]
			}
		}
		if c.Shortcut(0, ui.KeyUp) {
			m.sel = max(m.sel-1, -1)
			if m.sel >= 0 && m.sel < len(m.items) {
				m.text = m.items[m.sel]
			}
		}
	})
}

func (a *App) tagMergeApply() {
	m := &a.srch.tp.merge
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
	old, intoName := m.from, into
	a.tagPinRename(old, intoName)
	m.from, m.text = "", ""
	a.noteTagUse(intoName)
	a.tags, _ = a.st.ListTags()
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
	if a.cur.kind == "tag" && a.cur.name == old {
		a.cur.name = intoName
	}
	a.loadItemTags()
	a.refreshTags()
	if a.detail != nil {
		if d, err := a.st.Detail(a.detail.ID); err == nil {
			a.detail = d
		}
	}
	if len(a.srch.tags) > 0 || a.cur.kind == "tag" {
		a.runFilter()
	}
	a.setStatus(fmt.Sprintf("已把 %d 个条目的标签“%s”合并到“%s”", n, old, intoName))
}
