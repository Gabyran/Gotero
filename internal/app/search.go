package app

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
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
	once sync.Once
	v    *searchView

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

	acList   []quickSuggestItem
	acIdx    int
	acClosed bool
	acLastQ  string
}

type searchView struct {
	text     *ui.Signal[string]
	mode     *ui.Signal[string]
	input    *ui.TextInputElement
	hits     *ui.Signal[[]store.Hit]
	hitKey   *ui.Signal[int64]
	cmdKey   *ui.Signal[string]
	focused  *ui.Signal[bool]
	acItems  *ui.Signal[[]quickSuggestItem]
	acIdx    *ui.Signal[int]
	acClosed *ui.Signal[bool]
}

func (a *App) sv() *searchView {
	a.srch.once.Do(func() {
		a.srch.acIdx = -1
		a.srch.v = &searchView{
			text:     ui.NewSignal(a.srch.text),
			mode:     ui.NewSignal(a.srch.mode),
			hits:     ui.NewSignalFunc[[]store.Hit](nil, nil),
			hitKey:   ui.NewSignal(int64(0)),
			cmdKey:   ui.NewSignal(""),
			focused:  ui.NewSignal(false),
			acItems:  ui.NewSignalFunc[[]quickSuggestItem](nil, nil),
			acIdx:    ui.NewSignal(-1),
			acClosed: ui.NewSignal(false),
		}
	})
	return a.srch.v
}

func (a *App) setQuickText(text string) {
	a.srch.text = text
	a.sv().text.Set(text)
	a.updateQuickSuggestions(text)
}

func (a *App) focusSearch() {
	a.srch.focus = false
	in := a.sv().input
	if in == nil || !in.Valid() {
		return
	}
	in.Focus()
	in.SetTextSelection(0, len([]rune(a.srch.text)))
}

type filterResult struct {
	top   map[int64]bool
	match map[int64]bool
	err   error
}

func (a *App) loadSearch() {
	s := &a.srch
	s.mode = a.winPref("search.quicksearchMode", store.ModeFields)
	a.sv().mode.Set(s.mode)
	s.showAuto = a.winPref("tagSelector.showAutomatic", "true") == "true"
	s.allTags = a.winPref("tagSelector.displayAllTags", "false") == "true"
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
	bumpRev(a.lv().navRev)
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
	a.sv().mode.Set(id)
	_ = a.setWinPref("search.quicksearchMode", id)
	if strings.TrimSpace(a.srch.text) != "" {
		a.runFilter()
	}
}

var (
	quickBoxLook = style.Of(style.Width(248), style.MinWidth(130), style.Shrink(1), style.Height(30), style.Padding(0, spaceGroup, 0, spaceGroup), style.Gap(spaceGroup), style.Radius(6),
		style.BorderWidth(1), style.BorderColor(marginStyle.Separator), style.Background(style.Palette.Surface), style.Align(style.Center))
	quickModeLook = style.Of(style.Padding(spaceHair, spaceTight), style.Radius(4), style.Gap(spaceTight), style.Align(style.Center), hoverFade(style.Background(marginStyle.Fill)))
	quickHintLook = style.Of(style.Padding(spaceTight, spaceTight), style.Radius(4), style.Background(marginStyle.Fill), style.NoShrink(true))
)

func (a *App) quickSearchBar() {
	renderBox := func() {
		sv := a.sv()
		mode := func() string { return modeLabel(sv.mode.Get()) }
		box := ui.Row().Style(quickBoxLook)
		box.Children(func() {
			b := ui.ButtonBase().Key("quick-search-mode").Style(quickModeLook).Label(tr("快速搜索模式")).Tooltip(mode)
			b.Children(func() {
				ui.Icon(icons.Get("search")).Style(style.FontSize(14), style.TextColor(style.Palette.TextMuted))
				ui.Icon(icons.Get("chevron-down")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
			})
			b.PopoverMenuButton(func(menu *ui.Menu) {
				for _, md := range quickModes {
					menu.Item(tr(md.label)).Radio(a.srch.mode == md.id).OnClick(func() { a.setQuickMode(md.id) })
				}
			})
			in := ui.TextInputBase(sv.text).
				Placeholder(mode).
				TextRanges(func() []ui.TextRange {
					return quickSyntaxTextRanges(sv.text.Get())
				}).
				OnChange(func() {
					txt := sv.text.Peek()
					a.srch.text = txt
					a.updateQuickSuggestions(txt)
					a.runFilterSoon()
				}).
				OnTextKey(a.onQuickTextKey)
			in.Key("quick-search-input").
				Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.FontSize(12)).
				Label(tr("快速搜索")).
				OnFocus(func(on bool) {
					sv.focused.Set(on)
					if on && sv.text.Peek() != "" {
						a.refreshQuickSuggestions(sv.text.Peek())
					}
				})
			sv.input = in
			ui.OnCleanup(func() {
				if sv.input == in {
					sv.input = nil
				}
			})
			ui.Show(func() bool { return sv.text.Get() != "" }, func() {
				x := ui.ButtonBase().Key("quick-search-clear").Style(style.Padding(spaceHair), style.Radius(8)).Label(tr("清除搜索")).Tooltip(tr("清除搜索"))
				x.Children(func() { ui.Icon(icons.Get("x")).Style(style.FontSize(11), style.TextColor(style.Palette.TextMuted)) })
				x.OnClick(func() {
					a.setQuickText("")
					a.runFilter()
				})
			}, func() {
				ui.Row().Style(quickHintLook).Children(func() {
					ui.Text(cmdHint("F")).Style(style.FontSize(10.5), style.FontWeight(500), style.LineHeight(1), style.TextColor(style.Palette.TextMuted), style.SingleLine(true))
				})
			})
		})
		a.quickSearchOverlay(box)
	}
	if len(quickSearchTrailing) == 0 {
		renderBox()
		return
	}
	ui.Row().Style(style.Gap(spaceTight), style.Align(style.Center), style.Shrink(1), style.MinWidth(0)).Children(func() {
		renderBox()
		for _, fn := range quickSearchTrailing {
			if fn != nil {
				fn(a)
			}
		}
	})
}

func (a *App) clearFilter() {
	a.setQuickText("")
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
		names := tagFilterNames(root, sep, a.sig().tags.Peek())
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
	if sv := a.sv(); sv.text.Peek() != a.srch.text {
		sv.text.Set(a.srch.text)
	}
	a.srch.seq++
	seq := a.srch.seq
	tags := a.tagFilterGroups()
	quick := store.QuickConditions(a.srch.mode, a.srch.text)
	if len(quick) == 0 && len(tags) == 0 && a.ess.filter == 0 {
		a.applyFilter(nil)
		return
	}
	opts := store.FindOptions{Deleted: a.sig().cur.Peek().kind == "lib" && a.sig().cur.Peek().id == store.CollTrash}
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
	if a.windowPtr() == nil || (a.st != nil && a.st.HasWarmCorpus() && a.srch.findFn == nil && a.srch.mode != store.ModeEverything) {
		if a.isWindowClosed() {
			return
		}
		a.applyFilter(run())
		return
	}
	go func() {
		r := run()
		if a.isWindowClosed() {
			return
		}
		a.onUI(func() {
			if a.isWindowClosed() || a.st == nil {
				return
			}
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
	a.pinChoice()
	open := a.lv().open
	for _, id := range a.srch.opened {
		open.Delete(id)
	}
	a.srch.opened = nil
	a.lv().foldersShut.Clear()
	keep := a.sig().selID.Peek()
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
		kept := make([]store.Row, 0, len(a.sig().items.Peek()))
		for _, row := range a.sig().items.Peek() {
			if a.ratingMatch(row.ID) {
				kept = append(kept, row)
			}
		}
		a.setItems(kept)
	}
	if a.srch.match != nil {
		for _, row := range a.sig().items.Peek() {
			if open.PeekHas(row.ID) {
				continue
			}
			for _, k := range a.kids[row.ID] {
				if a.srch.match[k] {
					open.Add(row.ID)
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
				a.sel = i
				a.setSelection(keep)
				a.openFoldersToChosen(keep)
				a.revealRow()
				return
			}
		} else if i, ok := a.index[keep]; ok {
			a.sel = i
			a.setSelection(keep)
			a.openFoldersToChosen(keep)
			a.revealRow()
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
	_ = a.setWinPref(key, fmt.Sprint(v))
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
	if n < 0 || n >= len(a.srch.colors) || a.sig().selID.Peek() == 0 {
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
	if a.sig().detail.Peek() != nil {
		if d, err := a.st.Detail(a.sig().detail.Peek().ID); err == nil {
			a.sig().detail.Set(d)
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

func (a *App) colorDots(id int64) {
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
				ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(style.Hex(tc.Color)), style.Margin(0, 0, 0, spaceTight), style.NoShrink(true)).Label(tc.Name).Tooltip(tc.Name)
				break
			}
		}
	}
}
