//go:build mygo_v0_pending

package app

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

const searchDebounceDelay = 150 * time.Millisecond

type quickMode struct {
	id, label string
}

var quickModes = []quickMode{
	{store.ModeTitleCreatorYear, "标题、创建者、年份"},
	{store.ModeFields, "所有字段和标签"},
	{store.ModeEverything, "所有内容"},
}

type scopeTag struct {
	name  string
	auto  bool
	color string
	in    bool
	count int
	pin   bool
	path  string
}

type searchState struct {
	text       string
	focus      bool
	mode       string
	seq        int
	match      map[int64]bool
	scopeMatch map[int64]bool
	opened     []int64
	tags       map[string]bool
	showAuto   bool
	allTags    bool
	colors     []store.TagColor
	itemTags   map[int64][]store.ItemTag
	shown      []scopeTag
	saved      []store.SavedSearch
	renaming   bool
	renameKey  string
	renameName string
	deleting   bool
	deleteKey  string
	adv        advState
	advWin     *mygo.Window
	tagOp      tagselState
	tp         tagPanelState

	debounceMu    sync.Mutex
	debounceSeq   int
	debounceTimer *time.Timer
	debounceAfter func(time.Duration, func()) *time.Timer
	findFn        func([]store.Condition, store.FindOptions) (*store.Result, error)
}

type filterResult struct {
	top   map[int64]bool
	match map[int64]bool
	err   error
}

func (a *App) loadSearch() {
	s := &a.srch
	s.mode = a.st.Pref("search.quicksearchMode", store.ModeFields)
	s.showAuto = a.st.Pref("tagSelector.showAutomatic", "true") == "true"
	s.allTags = a.st.Pref("tagSelector.displayAllTags", "false") == "true"
	s.colors, _ = a.st.TagColors()
	a.loadTagPanel()
	a.loadItemTags()
	a.loadSaved()
}

func (a *App) loadItemTags() {
	a.srch.itemTags = map[int64][]store.ItemTag{}
	tags, err := a.st.ItemTags()
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	for _, t := range tags {
		a.srch.itemTags[t.Item] = append(a.srch.itemTags[t.Item], t)
	}
}

func (a *App) loadSaved() {
	list, err := a.st.SavedSearches()
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.srch.saved = list
	a.navLib = nil
}

func modeLabel(id string) string {
	for _, m := range quickModes {
		if m.id == id {
			return tr(m.label)
		}
	}
	return tr(quickModes[1].label)
}

func (a *App) setQuickMode(id string) {
	if a.srch.mode == id {
		return
	}
	a.srch.mode = id
	a.st.SetPref("search.quicksearchMode", id)
	if strings.TrimSpace(a.srch.text) != "" {
		a.runFilter()
	}
}

func (a *App) quickSearchBar(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	box := ui.Row(c).Width(248).MinWidth(130).Shrink(1).Height(30).Padding(0, 8, 0, 9).Gap(6).
		Radius(6).Border(1, m.Separator).Background(t.Surface).AlignItems(ui.Center)
	box.Children(func() {
		b := ui.ButtonBase(c.Key("quick-search-mode")).Padding(2, 3).Radius(4).Gap(2).AlignItems(ui.Center).
			Label(tr("快速搜索模式")).Tooltip(modeLabel(a.srch.mode))
		hovered := b.Hovered()
		hoverFade(b, hovered)
		if hovered {
			b.Background(m.Fill)
		}
		b.Children(func() {
			ui.Icon(c, icons.Get("search")).FontSize(14).TextColor(t.TextMuted)
			ui.Icon(c, icons.Get("chevron-down")).FontSize(11).TextColor(t.TextMuted)
		})
		b.PopoverMenuButton(func(menu *ui.Menu) {
			for _, md := range quickModes {
				if menu.Item(tr(md.label)).Radio(a.srch.mode == md.id).Chosen() {
					a.setQuickMode(md.id)
				}
			}
		})
		in := ui.TextInputBase(c.Key("quick-search-input"), &a.srch.text).Grow(1).Shrink(1).MinWidth(0).
			FontSize(12).Placeholder(modeLabel(a.srch.mode)).Label(tr("快速搜索"))
		if a.srch.focus {
			a.srch.focus = false
			in.Focus()
			in.SetTextSelection(0, len([]rune(a.srch.text)))
		}
		if in.Changed() {
			a.runFilterSoon()
		}
		if a.srch.text != "" {
			x := ui.ButtonBase(c.Key("quick-search-clear")).Padding(2).Radius(8).Label(tr("清除搜索"))
			x.Children(func() { ui.Icon(c, icons.Get("x")).FontSize(11).TextColor(t.TextMuted) })
			if x.Clicked() {
				a.srch.text = ""
				a.runFilter()
			}
		} else {
			ui.Row(c).Padding(3, 5).Radius(4).Background(m.Fill).Shrink(0).Children(func() {
				ui.Text(c, cmdHint("F")).FontSize(10.5).FontWeight(500).LineHeight(1).TextColor(t.TextMuted).SingleLine()
			})
		}
	})
}

func (a *App) clearFilter() {
	a.srch.text = ""
	a.srch.tags = nil
	a.srch.match = nil
}

func (a *App) tagFilterGroups() [][]string {
	roots := make([]string, 0, len(a.srch.tags))
	for n := range a.srch.tags {
		roots = append(roots, n)
	}
	sort.Strings(roots)
	sep := ""
	if a.srch.tp.nest {
		sep = a.srch.tp.sep
	}
	groups := make([][]string, 0, len(roots))
	for _, root := range roots {
		names := tagFilterNames(root, sep, a.tags)
		if len(names) == 0 {
			names = []string{root}
		}
		groups = append(groups, names)
	}
	return groups
}

func (a *App) cancelFilterDebounce() {
	s := &a.srch
	s.debounceMu.Lock()
	s.debounceSeq++
	if s.debounceTimer != nil {
		s.debounceTimer.Stop()
		s.debounceTimer = nil
	}
	s.debounceMu.Unlock()
}

func (a *App) runFilterSoon() {
	s := &a.srch
	s.debounceMu.Lock()
	s.debounceSeq++
	seq := s.debounceSeq
	if s.debounceTimer != nil {
		s.debounceTimer.Stop()
	}
	after := s.debounceAfter
	if after == nil {
		after = time.AfterFunc
	}
	s.debounceTimer = after(searchDebounceDelay, func() {
		s.debounceMu.Lock()
		cur := s.debounceSeq
		s.debounceMu.Unlock()
		if seq != cur {
			return
		}
		a.onUI(func() {
			s.debounceMu.Lock()
			cur := s.debounceSeq
			s.debounceMu.Unlock()
			if seq == cur {
				a.runFilter()
			}
		})
	})
	s.debounceMu.Unlock()
}

func (a *App) runFilter() {
	a.cancelFilterDebounce()
	a.srch.seq++
	seq := a.srch.seq
	tags := a.tagFilterGroups()
	quick := store.QuickConditions(a.srch.mode, a.srch.text)
	if len(quick) == 0 && len(tags) == 0 && a.ess.filter == 0 {
		a.applyFilter(nil)
		return
	}
	opts := store.FindOptions{Deleted: a.cur.kind == "lib" && a.cur.id == store.CollTrash}
	st := a.st
	find := a.srch.findFn
	if find == nil {
		find = st.Find
	}
	run := func() *filterResult {
		r := &filterResult{}
		if len(quick) > 0 {
			res, err := find(quick, opts)
			if err != nil {
				return &filterResult{err: err}
			}
			r.top = idSet(res.Top)
			r.match = res.Match
		}
		for _, names := range tags {
			union := map[int64]bool{}
			for _, name := range names {
				res, err := find([]store.Condition{{Condition: "tag", Operator: "is", Value: name}}, opts)
				if err != nil {
					return &filterResult{err: err}
				}
				for _, id := range res.Top {
					union[id] = true
				}
			}
			if r.top == nil {
				r.top = union
				continue
			}
			for id := range r.top {
				if !union[id] {
					delete(r.top, id)
				}
			}
		}
		return r
	}
	if a.win == nil {
		a.applyFilter(run())
		return
	}
	go func() {
		r := run()
		a.win.Update(func() {
			if seq == a.srch.seq {
				a.applyFilter(r)
			}
		})
	}()
}

func idSet(ids []int64) map[int64]bool {
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

func containsID(sorted []int64, id int64) bool {
	i := sort.Search(len(sorted), func(i int) bool { return sorted[i] >= id })
	return i < len(sorted) && sorted[i] == id
}

func (a *App) applyFilter(r *filterResult) {
	if r != nil && r.err != nil {
		a.setStatus(r.err.Error())
		return
	}
	for _, id := range a.srch.opened {
		a.rows.Open.Remove(id)
	}
	a.srch.opened = nil
	keep := a.selID
	if r == nil || r.top == nil {
		a.srch.match = a.srch.scopeMatch
		a.setItems(a.all)
	} else {
		a.srch.match = r.match
		rows := make([]store.Row, 0, len(r.top))
		for _, row := range a.all {
			if r.top[row.ID] {
				rows = append(rows, row)
			}
		}
		a.setItems(rows)
	}
	if a.ess.filter != 0 {
		kept := make([]store.Row, 0, len(a.items))
		for _, row := range a.items {
			if a.ratingMatch(row.ID) {
				kept = append(kept, row)
			}
		}
		a.setItems(kept)
	}
	if a.srch.match != nil {
		for _, row := range a.items {
			if a.rows.Open.Has(row.ID) {
				continue
			}
			for _, k := range a.kids[row.ID] {
				if a.srch.match[k] {
					a.rows.Open.Add(row.ID)
					a.srch.opened = append(a.srch.opened, row.ID)
					break
				}
			}
		}
	}
	a.refreshTags()
	if keep != 0 {
		if k, ok := a.kid[keep]; ok {
			if i, ok := a.index[k.Parent]; ok {
				a.sel, a.selID, a.selDirty = i, keep, true
				return
			}
		} else if i, ok := a.index[keep]; ok {
			a.sel, a.selID, a.selDirty = i, keep, true
			return
		}
	}
	a.clearSelection()
}

func (a *App) dimmed(id int64) bool {
	return a.srch.match != nil && !a.srch.match[id]
}

func (a *App) refreshTags() {
	a.tagPanelRefresh()
}

func (a *App) setTagPref(key string, on *bool, v bool) {
	*on = v
	a.st.SetPref(key, fmt.Sprint(v))
	a.refreshTags()
}

func (a *App) colorKeys(e ui.Element) {
	for i := range a.srch.colors {
		if i >= 9 {
			break
		}
		n := i
		e.OnShortcut(0, ui.Key1+ui.Key(n), func() { a.toggleColorTag(n) })
	}
}

func (a *App) toggleColorTag(n int) {
	if n < 0 || n >= len(a.srch.colors) || a.selID == 0 {
		return
	}
	tag := a.srch.colors[n].Name
	added, err := a.st.ToggleTag(a.chosenIDs(), tag)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.loadItemTags()
	a.noteTagUse(tag)
	a.refreshTags()
	if a.detail != nil {
		if d, err := a.st.Detail(a.detail.ID); err == nil {
			a.detail = d
		}
	}
	if added {
		a.setStatus("已添加标签“" + tag + "”")
	} else {
		a.setStatus("已移除标签“" + tag + "”")
	}
	if len(a.srch.tags) > 0 {
		a.runFilter()
	}
}

func (a *App) colorDots(c *ui.Context, id int64) {
	if len(a.srch.colors) == 0 {
		return
	}
	tags := a.srch.itemTags[id]
	if len(tags) == 0 {
		return
	}
	for _, tc := range a.srch.colors {
		for _, t := range tags {
			if t.Name == tc.Name {
				ui.Box(c).Size(8, 8).Radius(4).Background(ui.Hex(tc.Color)).Margin(0, 0, 0, 4).Shrink(0)
				break
			}
		}
	}
}
