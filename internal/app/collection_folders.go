package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gotero/internal/icons"
	"gotero/internal/store"
)

const (
	prefSubcollections = "subcollections"

	subcollFolders = "folders"
	subcollMixed   = "mixed"
	subcollHidden  = "hidden"
)

type folderScope struct {
	root    int64
	kids    map[int64][]store.Collection
	members map[int64]map[int64]bool
	holders map[int64][]int64
}

func (a *App) loadSubcollections() {
	switch v := strings.TrimSpace(a.st.Pref(prefSubcollections, "")); v {
	case subcollFolders, subcollMixed, subcollHidden:
		a.vopts.subcolls = v
		return
	}
	a.vopts.subcolls = subcollFolders
	if a.st.PrefBool(prefRecursiveCollections, false) {
		a.vopts.subcolls = subcollMixed
	}
}

func (a *App) setSubcollections(mode string) {
	if mode == a.vopts.subcolls {
		return
	}
	a.vopts.subcolls = mode
	if err := a.st.SetPref(prefSubcollections, mode); err != nil {
		a.logf("subcollections pref: %v", err)
	}
	keep := a.sig().selID.Peek()
	a.reload()
	if i, ok := a.index[keep]; ok {
		a.selectItem(i)
		a.revealRow()
	}
	a.viewMenuChanged()
}

func (a *App) subcollectionsMenu() []*mygo.MenuItem {
	item := func(mode, label string) *mygo.MenuItem {
		return &mygo.MenuItem{ID: "view-subcollections-" + mode, Label: tr(label), Type: mygo.MenuItemRadio,
			Checked: a.vopts.subcolls == mode,
			Click:   func(*mygo.MenuItem, *mygo.Window) { a.setSubcollections(mode) }}
	}
	return []*mygo.MenuItem{
		item(subcollFolders, "显示为文件夹"),
		item(subcollMixed, "和条目混在一起"),
		item(subcollHidden, "不显示"),
	}
}

func (a *App) scopeFolders(cur scope) *folderScope {
	if cur.kind != "coll" || a.vopts.subcolls != subcollFolders {
		return nil
	}
	all := map[int64][]store.Collection{}
	for _, c := range a.sig().colls.Peek() {
		if c.Parent != 0 {
			all[c.Parent] = append(all[c.Parent], c)
		}
	}
	if len(all[cur.id]) == 0 {
		return nil
	}
	return &folderScope{root: cur.id, kids: all}
}

func (a *App) scopeCoversSubtree(cur scope) bool {
	return cur.kind == "coll" && (a.vopts.subcolls == subcollMixed || a.folders != nil)
}

func (a *App) fillFolderMembers(itemsOf func(coll int64) []int64) {
	fs := a.folders
	if fs == nil {
		return
	}
	fs.members, fs.holders = map[int64]map[int64]bool{}, map[int64][]int64{}
	for _, coll := range a.recursiveCollIDs(fs.root) {
		ids := itemsOf(coll)
		fs.members[coll] = idSet(ids)
		for _, id := range ids {
			fs.holders[id] = append(fs.holders[id], coll)
		}
	}
}

func (a *App) cachedCollItems(coll int64) []int64 {
	idxs := a.libCache.collItems[coll]
	ids := make([]int64, len(idxs))
	for i, idx := range idxs {
		ids[i] = a.libCache.allRows[idx].ID
	}
	return ids
}

func (a *App) listFiltered() bool {
	return strings.TrimSpace(a.srch.text) != "" || len(a.srch.tags) > 0 || a.ess.filter != 0
}

func (a *App) listedCount() int {
	items := a.sig().items.Get()
	a.lv().cells.Get()
	if a.folders == nil || a.listFiltered() {
		return len(items)
	}
	return len(a.folders.members[a.folders.root])
}

func (a *App) nothingListed() bool {
	items := a.sig().items.Get()
	a.lv().cells.Get()
	return len(items) == 0 && (a.folders == nil || a.listFiltered())
}

func (a *App) openEveryFolder() {
	if a.folders == nil {
		return
	}
	a.pinChoice()
	if a.listFiltered() {
		a.lv().foldersShut.Clear()
		return
	}
	for coll := range a.folders.members {
		if coll != a.folders.root {
			a.lv().foldersOpen.Add(coll)
		}
	}
}

func folderKey(coll int64) int64 { return -coll }

func copyKey(coll, id int64) int64 { return -(coll<<32 | id) }

func (a *App) folderOpen(coll int64) bool {
	if a.listFiltered() {
		return !a.lv().foldersShut.PeekHas(coll)
	}
	return a.lv().foldersOpen.PeekHas(coll)
}

func (a *App) toggleFolder(coll int64) {
	a.pinChoice()
	lv := a.lv()
	if a.listFiltered() {
		lv.foldersShut.Toggle(coll)
	} else {
		lv.foldersOpen.Toggle(coll)
	}
	a.forgetHiddenChoice()
	if lv.table != nil {
		lv.table.Rows.Focus()
	}
}

func (a *App) closeEveryFolder() {
	lv := a.lv()
	if !a.listFiltered() || a.folders == nil {
		lv.foldersOpen.Clear()
		return
	}
	for coll := range a.folders.members {
		if coll != a.folders.root {
			lv.foldersShut.Add(coll)
		}
	}
}

func (a *App) folderRows(rev int) []libRow {
	fs, filtered := a.folders, a.listFiltered()
	inside := make(map[int64][]int64, len(fs.members))
	for _, r := range a.sig().items.Peek() {
		for _, coll := range fs.holders[r.ID] {
			inside[coll] = append(inside[coll], r.ID)
		}
	}
	var holds func(coll int64) bool
	holds = func(coll int64) bool {
		if len(inside[coll]) > 0 {
			return true
		}
		return slices.ContainsFunc(fs.kids[coll], func(c store.Collection) bool { return holds(c.ID) })
	}
	var out []libRow
	var walk func(coll int64, depth int)
	walk = func(coll int64, depth int) {
		for _, c := range fs.kids[coll] {
			if filtered && !holds(c.ID) {
				continue
			}
			count := c.Count
			if filtered {
				count = len(inside[c.ID])
			}
			out = append(out, libRow{key: folderKey(c.ID), folder: c.ID, depth: depth, rev: rev,
				kids: len(fs.kids[c.ID]) + len(inside[c.ID]), count: count})
			if a.folderOpen(c.ID) {
				walk(c.ID, depth+1)
			}
		}
		for _, id := range inside[coll] {
			out = a.appendItemRows(out, libRow{key: id, id: id, home: coll, depth: depth, rev: rev})
		}
	}
	walk(fs.root, 0)
	a.keyRepeatedRows(out)
	return out
}

func (a *App) keyRepeatedRows(rows []libRow) {
	home := map[int64]int64{}
	for _, r := range rows {
		if r.folder != 0 {
			continue
		}
		top := a.topOf(r.id)
		if _, ok := home[top]; !ok || r.home == a.lib.homes[top] || r.home == a.folders.root && home[top] != a.lib.homes[top] {
			home[top] = r.home
		}
	}
	for i, r := range rows {
		if r.folder == 0 && home[a.topOf(r.id)] != r.home {
			rows[i].key = copyKey(r.home, r.id)
		}
	}
}

func (a *App) topOf(id int64) int64 {
	if k, ok := a.kid[id]; ok && k.Parent != 0 {
		return k.Parent
	}
	return id
}

func (a *App) noteHome(r libRow) bool {
	top := a.topOf(r.id)
	if a.folders == nil || r.home == 0 || a.lib.homes[top] == r.home {
		return false
	}
	if a.lib.homes == nil {
		a.lib.homes = map[int64]int64{}
	}
	a.lib.homes[top] = r.home
	return true
}

func (a *App) settleHome(r libRow) {
	if a.noteHome(r) && r.key != r.id {
		a.refreshRows()
	}
}

func (a *App) homeWithin(top int64) int64 {
	if home := a.lib.homes[top]; a.folders != nil && a.folders.members[home][top] {
		return home
	}
	return 0
}

func (a *App) pinChoice() {
	chosen := a.lv().chosen
	if a.folders == nil || chosen.PeekLen() == 0 {
		return
	}
	type place struct{ top, home int64 }
	listed := map[place]bool{}
	for _, r := range a.lib.rows {
		if r.folder == 0 {
			listed[place{a.topOf(r.id), r.home}] = true
		}
	}
	for _, r := range a.lib.rows {
		if top := a.topOf(r.id); r.folder == 0 && r.key == r.id && chosen.PeekHas(r.id) && !listed[place{top, a.lib.homes[top]}] {
			a.noteHome(r)
		}
	}
}

func (a *App) settleRange(rows []libRow) {
	settled := map[int64]bool{}
	for _, r := range rows {
		if r.folder == 0 && r.key == r.id {
			settled[a.topOf(r.id)] = true
			a.noteHome(r)
		}
	}
	moved := false
	for _, r := range rows {
		if top := a.topOf(r.id); r.folder == 0 && !settled[top] {
			settled[top] = true
			moved = a.noteHome(r) || moved
		}
	}
	if moved {
		a.refreshRows()
	}
}

func (a *App) movesFrom(ids []int64, to int64) bool {
	cur := a.sig().cur.Peek()
	if a.folders == nil || cur.kind != "coll" {
		return false
	}
	for from := range a.itemsByHome(ids, cur.id) {
		if from != to {
			return true
		}
	}
	return false
}

func (a *App) itemsByHome(ids []int64, coll int64) map[int64][]int64 {
	if a.folders == nil || a.folders.root != coll {
		return map[int64][]int64{coll: ids}
	}
	home := map[int64]int64{}
	for _, r := range a.libRows(0) {
		if r.folder == 0 && r.key == r.id {
			home[r.id] = r.home
		}
	}
	out := map[int64][]int64{}
	for _, id := range ids {
		from := coll
		if h := home[id]; h != 0 {
			from = h
		}
		out[from] = append(out[from], id)
	}
	return out
}

func (a *App) removeFromHomes(ids []int64, coll, except int64) error {
	for from, group := range a.itemsByHome(ids, coll) {
		if from == except {
			continue
		}
		if err := a.st.RemoveFromCollection(from, group); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) allInside(ids []int64, coll int64) bool {
	cur := a.sig().cur.Peek()
	if cur.kind != "coll" {
		return false
	}
	if a.folders == nil {
		return cur.id == coll
	}
	has := a.folders.members[coll]
	return !slices.ContainsFunc(ids, func(id int64) bool { return !has[id] })
}

func (a *App) forgetHiddenChoice() {
	if a.folders == nil {
		return
	}
	shown := map[int64]bool{}
	for _, r := range a.libRows(0) {
		if home := a.homeWithin(a.topOf(r.id)); r.folder == 0 && (home == 0 || home == r.home) {
			shown[r.id] = true
		}
	}
	lv := a.lv()
	hidden := 0
	kept := make([]int64, 0, lv.chosen.PeekLen())
	for _, id := range lv.chosen.PeekKeys() {
		if shown[id] {
			kept = append(kept, id)
		} else {
			hidden++
		}
	}
	sel := a.sig().selID.Peek()
	if hidden == 0 && (sel == 0 || shown[sel]) {
		return
	}
	if len(kept) == 0 && sel != 0 && shown[sel] {
		lv.chosen.Replace(sel)
		return
	}
	if len(kept) == 0 {
		a.clearSelection()
		return
	}
	lv.chosen.Replace(kept...)
	if !shown[sel] {
		a.choose(kept[0])
	}
}

func (a *App) openFoldersTo(id int64) bool {
	fs := a.folders
	if fs == nil {
		return false
	}
	top := a.topOf(id)
	if _, ok := a.index[top]; !ok {
		return false
	}
	open, home := a.lv().foldersOpen, a.homeWithin(top)
	var walk func(coll int64) bool
	walk = func(coll int64) bool {
		if coll == home || home == 0 && fs.members[coll][top] {
			return true
		}
		for _, c := range fs.kids[coll] {
			if walk(c.ID) {
				open.Add(c.ID)
				a.lv().foldersShut.Delete(c.ID)
				return true
			}
		}
		return false
	}
	return walk(fs.root)
}

func (a *App) openFoldersToChosen(id int64) {
	home := a.homeWithin(a.topOf(id))
	rows := a.libRows(0)
	if i := rowByKey(rows, id); i < 0 || home != 0 && rows[i].home != home {
		a.openFoldersTo(id)
	}
	a.forgetHiddenChoice()
}

func rowByKey(rows []libRow, key int64) int {
	return slices.IndexFunc(rows, func(r libRow) bool { return r.key == key })
}

func (a *App) settleRowKey(rows []libRow, key int64) {
	i := rowByKey(rows, key)
	if i < 0 {
		a.clearSelection()
		return
	}
	if r := rows[i]; r.folder == 0 {
		a.settleHome(r)
		a.chooseRow(r.id)
		return
	}
	step := 1
	if rowByKey(rows, a.lib.seen) > i {
		step = -1
	}
	for _, step := range []int{step, -step} {
		for j := i + step; j >= 0 && j < len(rows); j += step {
			if r := rows[j]; r.folder == 0 {
				a.settleHome(r)
				a.chooseRow(r.id)
				return
			}
		}
	}
	a.clearSelection()
}

func (a *App) chooseRow(id int64) {
	chosen := a.lv().chosen
	keep := slices.ContainsFunc(chosen.PeekKeys(), func(k int64) bool { return k > 0 })
	if keep {
		chosen.Add(id)
	}
	a.choose(id)
	a.selDirty = true
}

func (a *App) choiceHasRowKeys() bool {
	chosen := a.lv().chosen
	chosen.Len()
	return a.folders != nil && slices.ContainsFunc(chosen.Keys(), func(k int64) bool { return k < 0 })
}

func (a *App) dropRowKeysFromChoice(rows []libRow) {
	chosen := a.lv().chosen
	ids := map[int64]int64{}
	var picked []libRow
	for _, r := range rows {
		if r.folder == 0 {
			ids[r.key] = r.id
			if chosen.PeekHas(r.key) {
				picked = append(picked, r)
			}
		}
	}
	a.settleRange(picked)
	kept := map[int64]bool{}
	for _, k := range chosen.PeekKeys() {
		if k < 0 {
			k = ids[k]
		}
		if k != 0 {
			kept[k] = true
		}
	}
	chosen.Replace(slices.Collect(maps.Keys(kept))...)
}

func (a *App) enterFolder(coll int64) {
	open := a.lv().navOpen
	for p := a.collParent(coll); p != 0; p = a.collParent(p) {
		open.Add(fmt.Sprintf("coll:%d", p))
	}
	a.goNav(fmt.Sprintf("coll:%d", coll))
}

func (a *App) folderCell(r libRow, col int) {
	k := fmt.Sprintf("coll:%d", r.folder)
	over, hovered := a.lv().folderOver, a.lv().folderHover
	box := ui.Row().Style(
		s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill),
		s.Margin(0, -mygoTableCellPadX), s.Padding(0, mygoTableCellPadX), s.Align(s.Center),
		s.Background(func() s.Color {
			if over.Get() == r.folder {
				return s.Palette.Accent.Alpha(0.18)
			}
			return s.Transparent
		}),
	)
	box.OnHover(func(in bool) {
		if in {
			hovered.Set(r.folder)
		} else if hovered.Peek() == r.folder {
			hovered.Set(0)
		}
	})
	box.OnClick(func() { a.enterFolder(r.folder) }).TabStop(false)
	box.DragFrom(func() any { return libCollDrag{id: r.folder} })
	box.OnDragOver(func(v any, in bool) {
		if in && a.canDropNow(k, v) {
			over.Set(r.folder)
		} else if over.Peek() == r.folder {
			over.Set(0)
		}
	})
	box.OnDrop(func(v any, _ ui.Point) {
		over.Set(0)
		a.dropOnWithMove(k, v, ui.Current().Modifiers()&ui.Shift != 0)
	})
	a.navDrop(k, box)
	box.PopoverMenu(func(m *ui.Menu) {
		a.navMenu(m, k)
		a.pluginCollMenu(m, k)
	})
	if col == 0 {
		box.Children(func() { a.folderTitle(r, k) })
	}
}

func (a *App) folderTitle(r libRow, k string) {
	a.rowIndent(r)
	a.folderArrow(r)
	lit := func() bool { return a.lv().folderHover.Get() == r.folder }
	ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		icons.Animated("folder", icons.AnimOptions{Size: 15, Hovered: lit, ColorFunc: func() s.Color {
			if lit() {
				return s.Palette.Text
			}
			return s.Palette.TextMuted
		}})
		ui.Text(func() string {
			a.sig().colls.Get()
			_, name, _ := a.navInfo(k)
			return name
		}).Style(s.FontSize(13), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if r.count > 0 {
			ui.Text(fmt.Sprint(r.count)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		}
	})
}

func (a *App) rowIndent(r libRow) {
	if r.depth > 0 {
		ui.Box().Style(s.Width(float32(r.depth)*spaceInset), s.NoShrink(true))
	}
}

func (a *App) folderArrow(r libRow) {
	if r.kids == 0 {
		ui.Box().Style(s.Width(16), s.NoShrink(true))
		return
	}
	icon := "chevron-right"
	if a.folderOpen(r.folder) {
		icon = "chevron-down"
	}
	ui.ButtonBase().Style(libArrowLook).TabStop(false).Expanded(icon == "chevron-down").
		OnClick(func() { a.toggleFolder(r.folder) }).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(11))
	})
}
