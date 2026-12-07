//go:build mygo_v0_pending

package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	prefRecursiveCollections = "recursiveCollections"
	prefUIDensity            = "uiDensity"
	prefFontSize             = "fontSize"
	prefNoteFontSize         = "note.fontSize"

	densityComfortable = "comfortable"
	densityCompact     = "compact"

	viewSpacingWide    = 3
	viewSpacingCompact = 2.5
	viewFontBase       = 12.5
	viewFontSizeReset  = "1.00"

	noteFontSizeDefault = 14
)

var viewFontSizes = []string{"0.77", "0.85", "0.92", "1.00", "1.08", "1.15", "1.23", "1.38", "1.54", "1.85"}

var noteFontSizes = []int{11, 12, 13, 14, 15, 16, 18, 24, 36, 48, 64, 72, 96}

type viewOptions struct {
	recursive bool
	density   string
	fontSize  string
	noteFont  int
}

func normalizeFontSize(v string) (string, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || f <= 0 {
		return "", false
	}
	if f < 0.77 || f > 1.85 {
		return "", false
	}
	return strconv.FormatFloat(f, 'f', 2, 64), true
}

func (a *App) loadViewOptions() {
	a.vopts.recursive = a.st.PrefBool(prefRecursiveCollections, false)
	a.vopts.density = densityComfortable
	switch strings.TrimSpace(a.st.Pref(prefUIDensity, "")) {
	case densityCompact:
		a.vopts.density = densityCompact
	case densityRoomy:
		a.vopts.density = densityRoomy
	}
	a.vopts.fontSize = viewFontSizeReset
	if v, ok := normalizeFontSize(a.st.Pref(prefFontSize, "")); ok {
		a.vopts.fontSize = v
	}
	a.vopts.noteFont = noteFontSizeFromPref(a.st.Pref(prefNoteFontSize, ""))
}

func noteFontSizeFromPref(v string) int {
	v = strings.TrimSpace(v)
	if v == "" {
		return noteFontSizeDefault
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return noteFontSizeDefault
	}
	if n < 6 {
		return 11
	}
	return n
}

func (a *App) noteEditorFontSize() float32 {
	if a.vopts.noteFont <= 0 {
		return noteFontSizeDefault
	}
	return float32(a.vopts.noteFont)
}

func (a *App) noteFontSizeMenu() []*mygo.MenuItem {
	items := make([]*mygo.MenuItem, 0, len(noteFontSizes)+2)
	for _, n := range noteFontSizes {
		size := n
		items = append(items, &mygo.MenuItem{ID: "view-note-font-size-" + strconv.Itoa(size),
			Label: strconv.Itoa(size), Type: mygo.MenuItemCheckbox, Checked: a.vopts.noteFont == size,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.setNoteFontSize(size) }})
	}
	return append(items, mygo.Separator(),
		&mygo.MenuItem{ID: "view-note-font-size-reset", Label: tr("重置"),
			Disabled: a.vopts.noteFont == noteFontSizeDefault,
			Click:    func(*mygo.MenuItem, *mygo.Window) { a.setNoteFontSize(noteFontSizeDefault) }})
}

func (a *App) setNoteFontSize(size int) {
	if size < 6 || size == a.vopts.noteFont {
		return
	}
	a.vopts.noteFont = size
	if err := a.st.SetPref(prefNoteFontSize, strconv.Itoa(size)); err != nil {
		a.logf("note font size pref: %v", err)
	}
	a.invalidate()
	a.viewMenuChanged()
}

func (a *App) viewFontScale() float32 {
	f, err := strconv.ParseFloat(a.vopts.fontSize, 64)
	if err != nil || f <= 0 {
		return 1
	}
	return float32(f)
}

func (a *App) viewFontSize() float32 { return viewFontBase * a.viewFontScale() }

func (a *App) viewSpacing() float32 {
	switch a.vopts.density {
	case densityCompact:
		return viewSpacingCompact
	case densityRoomy:
		return viewSpacingRoomy
	}
	return viewSpacingWide
}

func (a *App) viewMenuChanged() {
	if !mygo.App.IsReady() {
		return
	}
	a.menu()
}

func (a *App) densityMenu() []*mygo.MenuItem {
	return []*mygo.MenuItem{
		{ID: "view-density-compact", Label: tr("紧凑"), Type: mygo.MenuItemRadio, Checked: a.vopts.density == densityCompact,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.setUIDensity(densityCompact) }},
		{ID: "view-density-comfortable", Label: tr("舒适"), Type: mygo.MenuItemRadio, Checked: a.vopts.density != densityCompact,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.setUIDensity(densityComfortable) }},
	}
}

func (a *App) setUIDensity(density string) {
	if density != densityCompact && density != densityComfortable && density != densityRoomy {
		return
	}
	a.vopts.density = density
	if err := a.st.SetPref(prefUIDensity, density); err != nil {
		a.logf("ui density pref: %v", err)
	}
	a.invalidate()
	a.viewMenuChanged()
}

func (a *App) fontSizeMenu() []*mygo.MenuItem {
	return []*mygo.MenuItem{
		{ID: "view-font-size-bigger", Label: tr("更大"), Disabled: !a.fontSizeCanStep(1),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.stepFontSize(1) }},
		{ID: "view-font-size-smaller", Label: tr("更小"), Disabled: !a.fontSizeCanStep(-1),
			Click: func(*mygo.MenuItem, *mygo.Window) { a.stepFontSize(-1) }},
		mygo.Separator(),
		{ID: "view-font-size-reset", Label: tr("重置"), Disabled: a.vopts.fontSize == viewFontSizeReset,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.setFontSize(viewFontSizeReset) }},
	}
}

func (a *App) fontSizeCanStep(dir int) bool {
	cur := a.viewFontScale()
	for _, s := range viewFontSizes {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		if dir > 0 && float32(f) > cur {
			return true
		}
		if dir < 0 && float32(f) < cur {
			return true
		}
	}
	return false
}

func (a *App) stepFontSize(dir int) {
	cur := a.viewFontScale()
	next := ""
	for _, s := range viewFontSizes {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		if dir > 0 && float32(f) > cur && next == "" {
			next = s
		}
		if dir < 0 && float32(f) < cur {
			next = s
		}
	}
	if next == "" {
		return
	}
	a.setFontSize(next)
}

func (a *App) setFontSize(v string) {
	n, ok := normalizeFontSize(v)
	if !ok || n == a.vopts.fontSize {
		return
	}
	a.vopts.fontSize = n
	if err := a.st.SetPref(prefFontSize, n); err != nil {
		a.logf("font size pref: %v", err)
	}
	a.invalidate()
	a.viewMenuChanged()
}

func columnMenuLabel(c libColumn) string {
	if c.Label != "" {
		return c.Label
	}
	return c.Title
}

func (a *App) columnPickerMenu() []*mygo.MenuItem {
	var shown, more []*mygo.MenuItem
	for _, c := range a.allColumnDefs() {
		label := columnMenuLabel(c)
		if label == "" {
			continue
		}
		id := c.ID
		it := &mygo.MenuItem{ID: "view-column-" + id, Label: label, Type: mygo.MenuItemCheckbox,
			Checked: a.columnVisible(id), Disabled: id == "title",
			Click: func(*mygo.MenuItem, *mygo.Window) { a.toggleColumn(id) }}
		if a.columnVisible(id) {
			shown = append(shown, it)
		} else {
			more = append(more, it)
		}
	}
	if len(more) > 0 {
		shown = append(shown, mygo.Separator(), &mygo.MenuItem{ID: "view-columns-more", Label: tr("更多列"), Submenu: more})
	}
	return shown
}

func (a *App) sortByMenu() []*mygo.MenuItem {
	primary := a.sortKeyFor(a.sort)
	var out []*mygo.MenuItem
	for _, c := range a.visibleColumns() {
		if !appSubSortedColumn(c.ID) {
			continue
		}
		id := c.ID
		out = append(out, &mygo.MenuItem{ID: "view-sort-" + id, Label: columnMenuLabel(c),
			Type: mygo.MenuItemRadio, Checked: id == primary,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.setSortColumn(id) }})
	}
	return out
}

func (a *App) setSortColumn(col string) {
	key := a.sortKeyFor(col)
	desc := false
	if key == a.sort {
		desc = !a.desc
	}
	keep := a.selID
	a.sort, a.desc = key, desc
	a.sortBy = ui.SortOrder{Column: key, Descending: desc}
	a.sortSeen = a.sortBy
	if a.subSort == key {
		a.subSort = ""
	}
	a.saveSort()
	a.reload()
	if i, ok := a.index[keep]; ok {
		a.selectItem(i)
	}
	a.viewMenuChanged()
}

func (a *App) toggleRecursiveCollections() {
	a.vopts.recursive = !a.vopts.recursive
	if err := a.st.SetPref(prefRecursiveCollections, boolPref(a.vopts.recursive)); err != nil {
		a.logf("recursive collections pref: %v", err)
	}
	keep := a.selID
	a.reload()
	if i, ok := a.index[keep]; ok {
		a.selectItem(i)
	}
	a.viewMenuChanged()
}

func (a *App) libraryViewMenu() []*mygo.MenuItem {
	return []*mygo.MenuItem{
		mygo.Separator(),
		{ID: "view-columns", Label: tr("列"), Submenu: a.columnPickerMenu()},
		{ID: "view-sort", Label: tr("排序方式"), Submenu: a.sortByMenu()},
		mygo.Separator(),
		{ID: "view-recursive-collections", Label: tr("显示子分类中的条目"), Type: mygo.MenuItemCheckbox,
			Checked: a.vopts.recursive,
			Click:   func(*mygo.MenuItem, *mygo.Window) { a.toggleRecursiveCollections() }},
	}
}

func (a *App) rearrangeViewMenu(items []*mygo.MenuItem) []*mygo.MenuItem {
	byLabel := make(map[string]*mygo.MenuItem, len(items))
	for _, it := range items {
		if it.Type != mygo.MenuItemSeparator && it.Label != "" {
			byLabel[it.Label] = it
		}
	}
	take := func(key string) *mygo.MenuItem {
		lbl := tr(key)
		it := byLabel[lbl]
		if it != nil {
			delete(byLabel, lbl)
		}
		return it
	}
	var out []*mygo.MenuItem
	add := func(it *mygo.MenuItem) {
		if it != nil {
			out = append(out, it)
		}
	}
	add(take("展开/折叠侧边栏"))
	add(take("开/合内容窗格"))
	out = append(out, mygo.Separator())
	add(take("布局"))
	add(take("密度"))
	add(take("字体大小"))
	add(take("笔记字体大小"))
	out = append(out, mygo.Separator())
	out = append(out, &mygo.MenuItem{Label: tr("阅读器"), Disabled: true})
	add(take("放大"))
	add(take("缩小"))
	add(take("重置缩放"))
	r := a.activeReader()
	scaleAutoIt := take("自动调整大小")
	scaleWidthIt := take("适应页面宽度")
	scaleFitIt := take("适应页面高度")
	if r != nil {
		mode := r.scaleMode()
		if scaleAutoIt != nil {
			scaleAutoIt.Type = mygo.MenuItemRadio
			scaleAutoIt.Checked = mode == scaleAuto
		}
		if scaleWidthIt != nil {
			scaleWidthIt.Type = mygo.MenuItemRadio
			scaleWidthIt.Checked = mode == scalePageWidth
		}
		if scaleFitIt != nil {
			scaleFitIt.Type = mygo.MenuItemRadio
			scaleFitIt.Checked = mode == scalePageFit
		}
	}
	add(scaleAutoIt)
	add(scaleWidthIt)
	add(scaleFitIt)
	out = append(out, mygo.Separator())
	add(take("手形工具"))
	add(take("滚动"))
	add(take("拆分视图"))

	colIt := take("列")
	sortIt := take("排序方式")
	recIt := take("显示子分类中的条目")
	if colIt != nil || sortIt != nil {
		out = append(out, mygo.Separator())
		add(colIt)
		add(sortIt)
	}
	if recIt != nil {
		out = append(out, mygo.Separator())
		add(recIt)
	}
	return out
}
