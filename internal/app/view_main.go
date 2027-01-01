package app

import (
	"fmt"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
	"gotero/model"
)

const (
	libName     = "我的文库"
	unfiledName = "未分类条目"
	trashName   = "回收站"
	attColW     = 30
)

var (
	splitPct        float32 = 64
	splitStackedPct float32 = 60
)

func (a *App) view() {
	if !a.painted {
		a.painted = true
		fmt.Println("first frame:", elapsed())
		tracef("first frame")
	}
	a.useTheme()
	a.langScope(func() {
		ui.Shortcut(ui.Cmd, ui.KeyK, a.openCommands)
		ui.Shortcut(ui.Cmd, ui.KeyF, a.focusSearch)
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyF, func() { a.openAdvanced("") })
		ui.Shortcut(ui.Cmd|ui.Alt, ui.KeyF, a.togglePanel)
		ui.Shortcut(ui.Cmd, ui.KeyO, a.openSelected)
		a.bindKeyShortcuts()
		a.xpiFrame()
		a.tabChrome(a.mainBody)
		a.searchModals()
		a.trEditDialog()
		a.updateToast()
	})
}

var (
	mainHeaderLook = s.Of(
		s.Height(48), s.MinWidth(0), s.Padding(0, spaceInset), s.Gap(spaceTight), s.Align(s.Center),
		s.Background(s.Palette.Background), s.BorderColor(marginStyle.Separator), s.BorderWidth(0, 0, 1, 0),
	)
	statusLook = s.Of(
		s.Height(28), s.Padding(0, spaceInset), s.Gap(spaceInset), s.Align(s.Center),
		s.Background(marginStyle.Margin), s.BorderColor(marginStyle.Separator), s.BorderWidth(1, 0, 0, 0),
	)
	statusText = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	statusKey  = s.Of(s.FontSize(11), s.TextColor(marginStyle.InkSecondary), s.SingleLine(true))
	statusMark = s.Of(s.FontSize(11), s.TextColor(marginStyle.Mark), s.SingleLine(true))
)

func (a *App) mainBody() {
	sg, lv := a.sig(), a.lv()
	ui.Row().Style(mainHeaderLook).DragWindow().Children(func() {
		ui.Row().Style(s.Align(s.Baseline), s.Gap(spaceGroup), s.Margin(0, spaceInset, 0, 0), s.Shrink(1), s.MinWidth(0)).Children(func() {
			ui.Text(func() string { return sg.cur.Get().name }).Style(s.Font(settingsTitleFont), s.FontSize(15), s.FontWeight(600), s.LineHeight(1.2), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(48))
			ui.Text(func() string { return trf("%d 个条目", a.listedCount()) }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.NoShrink(true))
		})
		a.libToolbar()
		a.noteButton()
		a.notesHubButton()
		ui.Spacer()
		a.quickSearchBar()
	})
	ui.DynamicOn(lv.main.Get, func(int) {
		if a.graph.open {
			a.graphView()
			return
		}
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Stretch)).ObserveInput(a.observeCollectionHighlightInput).Children(func() {
			content := func() {
				if a.layout.item {
					if a.layout.stacked {
						ui.SplitVerticalPercent(lv.splitStacked, a.table, a.detailPane).Style(s.Grow(1))
						return
					}
					ui.SplitPercent(lv.split, a.table, a.detailPane).Style(s.Grow(1), s.MinWidth(0))
					return
				}
				a.table()
			}
			if a.layout.collections {
				ui.Split(sg.sideW, a.sidebar, content).
					Limits(ui.SplitLimits{FirstMin: sidebarMinW, FirstMax: sidebarMaxW, SecondMin: 360}).
					Reset(sidebarDefaultW).
					Style(s.Grow(1), s.MinWidth(0))
				return
			}
			content()
		})
	})
	a.bindCollectionHighlight()
	a.trackSplitPrefs()
	a.statusbar()
	a.libDialogs()
	a.styleInstallDialog()
}

func (a *App) navIndex() map[string][]string {
	out := map[string][]string{}
	var top []string
	for _, c := range a.sig().colls.Peek() {
		k := fmt.Sprintf("coll:%d", c.ID)
		if c.Parent == 0 {
			top = append(top, k)
			continue
		}
		p := fmt.Sprintf("coll:%d", c.Parent)
		out[p] = append(out[p], k)
	}
	for _, ss := range a.srch.saved {
		top = append(top, fmt.Sprintf("search:%d", ss.ID))
	}
	out["lib"] = append(top, "duplicates", "unfiled", "trash")
	return out
}

func navPrefix(r ui.TreeRow) {
	depth, branch := r.Depth(), r.HasChildren()
	if depth == 0 {
		return
	}
	if depth == 1 {
		if !branch {
			return
		}
		ui.Box().Style(s.Width(spaceTight), s.NoShrink(true))
	} else {
		ui.Box().Style(s.Width(spaceTight+float32(depth-1)*spaceInset), s.NoShrink(true))
	}
	if branch {
		right, down := icons.Get("chevron-right"), icons.Get("chevron-down")
		r.Arrow().Style(s.Width(spaceInset), s.Height(28), s.Radius(4), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			ui.Icon(func() *ui.SVG {
				if r.Expanded() {
					return down
				}
				return right
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	} else {
		ui.Box().Style(s.Width(spaceInset), s.NoShrink(true))
	}
	ui.Box().Style(s.Width(spaceTight), s.NoShrink(true))
}

func (a *App) navRowView(k string, r ui.TreeRow) {
	sg, lv := a.sig(), a.lv()
	isColl := strings.HasPrefix(k, "coll:")
	sys := k == "duplicates" || k == "unfiled" || k == "trash"
	padL := float32(0)
	switch {
	case isColl && (r.HasChildren() || r.Depth() > 1):
		padL = 0
	case isColl, strings.HasPrefix(k, "search:"):
		padL = spaceSection
	}
	info := func() (string, string, int) {
		sg.colls.Get()
		sg.counts.Get()
		lv.navRev.Get()
		return a.navInfo(k)
	}
	highlighted := a.collHighlighted(k)
	tint := func(rest s.Color) func() s.Color {
		return func() s.Color {
			if r.Selected() || highlighted() {
				return s.Palette.Accent
			}
			return rest
		}
	}
	text := s.Palette.Text
	if sys {
		text = s.Palette.TextMuted
	}
	icon, _, _ := a.navInfo(k)
	hovered := ui.NewSignal(false)
	ui.Row().OnHover(hovered.Set).Style(
		s.Height(28), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Padding(0, spaceGroup, 0, padL), s.Gap(spaceGroup), s.Align(s.Center),
		s.Radius(6), s.BorderWidth(1),
		s.BorderColor(func() s.Color {
			if highlighted() {
				return s.Palette.Accent.Alpha(0.6)
			}
			return s.Transparent
		}),
		s.Background(func() s.Color {
			if highlighted() {
				return s.Palette.Accent.Alpha(0.18)
			}
			return s.Transparent
		}),
	).Children(func() {
		box := ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			icons.Animated(icon, icons.AnimOptions{
				Size:    15,
				Hovered: hovered.Get,
				ColorFunc: func() s.Color {
					if r.Selected() || highlighted() {
						return s.Palette.Accent
					}
					if hovered.Get() {
						return s.Palette.Text
					}
					return s.Palette.TextMuted
				},
			})
			ui.Text(func() string {
				_, name, _ := info()
				return name
			}).Style(s.FontSize(13), s.TextColor(tint(text)), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.FontWeight(func() s.Weight {
				if r.Selected() || highlighted() {
					return 600
				}
				return 400
			}))
			ui.Text(func() string {
				if _, _, n := info(); n > 0 {
					return fmt.Sprint(n)
				}
				return ""
			}).Style(s.FontSize(12), s.TextColor(tint(s.Palette.TextMuted)))
		})
		if isColl {
			id := navColl(k)
			box.DragFrom(func() any { return libCollDrag{id: id} })
			box.OnClick(func() { a.lv().navSel.Set(k) })
		}
		a.navTarget(box, k)
	})
}

func (a *App) sidebar() {
	sg, lv := a.sig(), a.lv()
	navQuery := ui.NewSignal("")
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Background(marginStyle.Margin)).Children(func() {
		ui.Row().Style(s.Padding(spaceInset, spaceInset, spaceGroup, spaceInset)).Children(func() {
			ui.Text(tr("文库")).Style(s.FontSize(11), s.FontWeight(600), s.LineHeight(1.3), s.TextColor(s.Palette.TextMuted))
		})
		ui.Row().Style(s.Padding(0, spaceGroup, spaceGroup, spaceGroup)).Children(func() {
			ui.SearchField(navQuery).
				Placeholder(tr("筛选分类")).
				Key("nav-filter").
				Style(
					s.Grow(1), s.Height(28), s.Padding(0, spaceGroup),
					s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(marginStyle.Separator), s.Radius(6),
				).
				Label(tr("筛选分类"))
		})
		index := ui.NewMemoFunc(func() map[string][]string {
			sg.colls.Get()
			lv.navRev.Get()
			idx, _ := a.filteredNavIndex(navQuery.Get())
			return idx
		}, nil)
		ui.Watch(navQuery.Get, func(q, _ string) {
			_, expand := a.filteredNavIndex(q)
			for _, k := range expand {
				lv.navOpen.Add(k)
			}
		})
		tree := ui.Tree([]string{"lib"}, func(k string) string { return k }, func(k string) []string { return index.Get()[k] }, a.navRowView).
			Expanded(lv.navOpen).Select(lv.navSel).Indent(spaceInset).Prefix(navPrefix)
		tree.SelectionColor(s.Palette.Accent.Alpha(0.13))
		tree.SelectionTextColor(s.Palette.Accent)
		tree.Style(s.Grow(1), s.Padding(0, spaceGroup)).Label(tr("分类")).Ref(&a.set.libraryPane)
		lv.nav = tree.Element
		ui.OnCleanup(func() {
			lv.nav = ui.Element{}
			if a.set.libraryPane == tree.Element {
				a.set.libraryPane = ui.Element{}
			}
		})
		ui.Watch(func() string {
			if sg.cur.Get().kind == "tag" {
				return ""
			}
			return sg.nav.Get()
		}, func(k, _ string) { lv.navSel.Set(k) })
		ui.Watch(lv.navSel.Get, func(k, _ string) {
			if k == "" || k == sg.nav.Peek() && sg.cur.Peek().kind != "tag" {
				return
			}
			a.goNav(k)
		})
		if a.layout.tags {
			a.tagSelector()
		}
	})
}

func (a *App) goNav(k string) {
	a.sig().nav.Set(k)
	a.syncNavRow(k)
	switch {
	case k == "lib":
		a.selectScope("lib", store.CollAll, tr(libName))
	case k == "duplicates":
		a.selectScope("lib", store.CollDuplicates, tr(dupName))
	case k == "unfiled":
		a.selectScope("lib", store.CollUnfiled, tr(unfiledName))
	case k == "trash":
		a.selectScope("lib", store.CollTrash, tr(trashName))
	case strings.HasPrefix(k, "coll:"):
		var id int64
		fmt.Sscanf(k, "coll:%d", &id)
		a.selectScope("coll", id, a.collName(id))
	case strings.HasPrefix(k, "search:"):
		if ss := a.savedByNav(k); ss != nil {
			a.selectScope("search", ss.ID, ss.Name)
		}
	}
	a.syncActiveLibraryTabMeta()
}

func (a *App) syncNavRow(k string) {
	a.lv().navSel.Set(k)
}

func (a *App) navKids(k string) []string {
	if k == "lib" {
		if a.navLib == nil {
			for _, c := range a.sig().colls.Peek() {
				if c.Parent == 0 {
					a.navLib = append(a.navLib, fmt.Sprintf("coll:%d", c.ID))
				}
			}
			for _, ss := range a.srch.saved {
				a.navLib = append(a.navLib, fmt.Sprintf("search:%d", ss.ID))
			}
			a.navLib = append(a.navLib, "duplicates", "unfiled", "trash")
		}
		return a.navLib
	}
	if !strings.HasPrefix(k, "coll:") {
		return nil
	}
	if a.navSubs == nil {
		a.navSubs = map[string][]string{}
		for _, c := range a.sig().colls.Peek() {
			if c.Parent != 0 {
				p := fmt.Sprintf("coll:%d", c.Parent)
				a.navSubs[p] = append(a.navSubs[p], fmt.Sprintf("coll:%d", c.ID))
			}
		}
	}
	return a.navSubs[k]
}

func (a *App) navInfo(k string) (icon, name string, count int) {
	switch k {
	case "lib":
		return "library-big", tr(libName), a.sig().counts.Peek().all
	case "duplicates":
		return "copy", tr(dupName), a.dupCount()
	case "unfiled":
		return "inbox", tr(unfiledName), a.sig().counts.Peek().unfiled
	case "trash":
		return "trash-2", tr(trashName), a.sig().counts.Peek().trash
	}
	if ss := a.savedByNav(k); ss != nil && strings.HasPrefix(k, "search:") {
		return "search", ss.Name, 0
	}
	var id int64
	fmt.Sscanf(k, "coll:%d", &id)
	for _, c := range a.sig().colls.Peek() {
		if c.ID == id {
			return "folder", c.Name, c.Count
		}
	}
	return "folder", k, 0
}

type treeRow struct {
	C     store.Collection
	Depth int
}

func (a *App) tree() []treeRow {
	byParent := map[int64][]store.Collection{}
	for _, c := range a.sig().colls.Peek() {
		byParent[c.Parent] = append(byParent[c.Parent], c)
	}
	var out []treeRow
	var walk func(parent int64, depth int)
	walk = func(parent int64, depth int) {
		for _, c := range byParent[parent] {
			out = append(out, treeRow{C: c, Depth: depth})
			walk(c.ID, depth+1)
		}
	}
	walk(0, 0)
	return out
}

func (a *App) collName(id int64) string {
	for _, c := range a.sig().colls.Peek() {
		if c.ID == id {
			return c.Name
		}
	}
	return tr("分类")
}

func (a *App) loadChildren() {
	go zhLocale()
	a.kids = map[int64][]int64{}
	a.kid = map[int64]store.ChildRow{}
	a.best = map[int64]string{}
	if rows, err := a.st.ChildRows(); err == nil {
		for _, r := range rows {
			a.kids[r.Parent] = append(a.kids[r.Parent], r.ID)
			a.kid[r.ID] = r
			if r.Note {
				continue
			}
			if cur, ok := a.best[r.Parent]; !ok || attRank(r.ContentType) > attRank(cur) {
				a.best[r.Parent] = r.ContentType
			}
		}
	}
	a.rebuildCreatorSummaries()
}

func (a *App) rebuildCreatorSummaries() {
	if a == nil || a.st == nil {
		return
	}
	a.who = map[int64]string{}
	if rows, err := a.st.AllCreators(); err == nil {
		var cur []model.Creator
		for i, r := range rows {
			cur = append(cur, r.Creator)
			if i == len(rows)-1 || rows[i+1].Item != r.Item {
				a.who[r.Item] = creatorSummary(cur)
				cur = cur[:0]
			}
		}
	}
}

func attRank(ct string) int {
	switch {
	case ct == "application/pdf":
		return 4
	case ct == "application/epub+zip", ct == "application/caj":
		return 3
	case strings.HasPrefix(ct, "text/html"):
		return 2
	case ct != "":
		return 1
	}
	return 0
}

func creatorSummary(cs []model.Creator) string {
	var pick []model.Creator
	for _, role := range []string{"author", "editor", ""} {
		for _, c := range cs {
			if role == "" || c.Role == role {
				pick = append(pick, c)
			}
		}
		if len(pick) > 0 {
			break
		}
	}
	name := func(c model.Creator) string {
		if c.Last != "" {
			return c.Last
		}
		return c.First
	}
	switch len(pick) {
	case 0:
		return ""
	case 1:
		return name(pick[0])
	case 2:
		return trf("%s 和 %s", name(pick[0]), name(pick[1]))
	}
	return trf("%s 等", name(pick[0]))
}

func displayDate(d string) string {
	d = strings.TrimSpace(d)
	head, _, _ := strings.Cut(d, " ")
	if len(head) != 10 || head[4] != '-' || head[7] != '-' {
		return d
	}
	y, m, day := head[:4], head[5:7], head[8:]
	switch {
	case y == "0000":
		return d
	case m == "00":
		return y
	case day == "00":
		return y + "-" + m
	}
	return head
}

func humanDate(d string) string {
	head, rest, ok := strings.Cut(strings.TrimSpace(d), " ")
	if ok && len(head) == 10 && head[4] == '-' && strings.TrimSpace(rest) != "" {
		return strings.TrimSpace(rest)
	}
	return d
}

func sortByType(rows []store.Row, desc bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		x, y := typeName(rows[i].Type), typeName(rows[j].Type)
		if desc {
			return x > y
		}
		return x < y
	})
}

func (a *App) setItems(rows []store.Row) {
	a.roots = make([]int64, len(rows))
	a.index = make(map[int64]int, len(rows))
	for i, r := range rows {
		a.roots[i] = r.ID
		a.index[r.ID] = i
	}
	if a.kids != nil {
		a.loadTrashKids()
	}
	a.sig().items.Set(rows)
	a.refreshRows()
}

func (a *App) clearSelection() {
	sg := a.sig()
	a.sel, a.row, a.focusKid = -1, -1, 0
	a.selDirty = false
	a.lib.seen = 0
	sg.selID.Set(0)
	sg.detail.Set(nil)
	if chosen := a.lv().chosen; chosen.PeekLen() > 0 {
		chosen.Clear()
	}
}

func (a *App) rowOf(id int64) int {
	if a.folders != nil {
		return rowByKey(a.libRows(0), id)
	}
	open := a.lv().open
	n := 0
	for _, r := range a.sig().items.Peek() {
		if r.ID == id {
			return n
		}
		n++
		if open.PeekHas(r.ID) {
			for _, k := range a.kids[r.ID] {
				if k == id {
					return n
				}
				n++
			}
		}
	}
	return -1
}

type libRow struct {
	key    int64
	id     int64
	kid    bool
	kids   int
	rev    int
	folder int64
	home   int64
	depth  int
	count  int
}

type libTableKey struct {
	cols int
	dup  bool
}

func (a *App) itemKids(id int64) []int64 { return a.kids[id] }

func (a *App) libRows(rev int) []libRow {
	if a.folders != nil {
		return a.folderRows(rev)
	}
	items := a.sig().items.Peek()
	out := make([]libRow, 0, len(items))
	for _, r := range items {
		out = a.appendItemRows(out, libRow{key: r.ID, id: r.ID, rev: rev})
	}
	return out
}

func (a *App) appendItemRows(out []libRow, r libRow) []libRow {
	kids := a.kids[r.id]
	r.kids = len(kids)
	out = append(out, r)
	if len(kids) > 0 && a.lv().open.PeekHas(r.id) {
		for _, k := range kids {
			out = append(out, libRow{key: k, id: k, kid: true, home: r.home, depth: r.depth, rev: r.rev})
		}
	}
	return out
}

func (a *App) shownItems() []int64 {
	var out []int64
	for _, r := range a.libRows(0) {
		if r.folder == 0 && !r.kid {
			out = append(out, r.id)
		}
	}
	return out
}

func (a *App) table() {
	c := ui.Current()
	sg, lv := a.sig(), a.lv()
	n := 0
	rows := ui.NewMemoFunc(func() []libRow {
		c.Theme()
		sg.lookRev.Get()
		sg.items.Get()
		lv.cells.Get()
		lv.open.Keys()
		lv.foldersOpen.Keys()
		lv.foldersShut.Keys()
		n++
		a.lib.rows = a.libRows(n)
		return a.lib.rows
	}, nil)
	wrap := ui.Column().Style(s.Grow(1), s.MinWidth(0))
	a.tableDrop(wrap)
	var dragRestoreActive bool
	var dragRestoreSel int64
	var dragRestoreChosen []int64
	wrap.Children(func() {
		ui.DynamicOn(func() libTableKey {
			cur := sg.cur.Get()
			return libTableKey{cols: lv.cols.Get(), dup: cur.kind == "lib" && cur.id == store.CollDuplicates}
		}, func(k libTableKey) {
			a.tblCols = a.visibleColumns()
			cols := a.tableColumns()
			for i := range cols {
				if cols[i].ID == "citedCount" {
					cols[i].Title = tr("被引")
				}
				if cols[i].ID == "att" {
					cols[i].Title = ""
					cols[i].Width = attColW
				}
			}
			tblCols := a.tblCols
			var pendingRowID int64
			var anchorRowID int64
			tbl := ui.Table(rows, func(r libRow) int64 { return r.key }, cols, func(r libRow, col int) {
				if r.folder != 0 {
					a.folderCell(r, col)
					return
				}
				rowID, rowKey := r.id, r.key
				cellWrap := ui.Row().Style(
					s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill),
					s.Margin(0, -mygoTableCellPadX), s.Padding(0, mygoTableCellPadX),
					s.Align(s.Center),
				)
				cellWrap.DragFrom(func() any {
					pendingRowID = 0
					a.noteHome(r)
					dragRestoreActive = true
					dragRestoreSel = sg.selID.Peek()
					dragRestoreChosen = lv.chosen.PeekKeys()
					if lv.chosen.PeekHas(rowID) && lv.chosen.PeekLen() > 1 {
						list := ui.Untrack(rows.Get)
						var ids []int64
						for _, lr := range list {
							if lr.key == lr.id && lv.chosen.PeekHas(lr.id) {
								ids = append(ids, lr.id)
							}
						}
						if len(ids) > 0 {
							return libItemsDrag{ids: ids}
						}
					}
					return libItemsDrag{ids: []int64{rowID}}
				})
				if rowKey != rowID {
					cellWrap.OnDragging(func(on bool) {
						if !on {
							a.refreshRows()
						}
					})
				}
				cellWrap.OnPointer(func(ev ui.PointerEvent) {
					if ev.Button != 0 {
						return
					}
					switch ev.Kind {
					case ui.PointerCancel:
						if pendingRowID == rowID {
							pendingRowID = 0
						}
					case ui.PointerPress:
						dragRestoreActive = false
						if ev.Mods&ui.Shift != 0 {
							pendingRowID = 0
							a.selectTableRange(ui.Untrack(rows.Get), anchorRowID, rowKey)
							return
						}
						if ev.Mods&ui.Cmd != 0 {
							pendingRowID = 0
							anchorRowID = rowID
							a.settleHome(r)
							a.toggleTableRowSelection(ui.Untrack(rows.Get), rowID)
							return
						}
						if ev.Clicks == 2 || a.tappedAgain(r) {
							pendingRowID = 0
							anchorRowID = rowID
							a.choose(rowID)
							lv.chosen.Replace(rowID)
							if a.ess.remID == 0 {
								a.openSelected()
							}
							return
						}
						pendingRowID = rowID
					case ui.PointerRelease:
						if pendingRowID != rowID {
							return
						}
						pendingRowID = 0
						anchorRowID = rowID
						a.noteTap(r)
						a.settleHome(r)
						a.choose(rowID)
						lv.chosen.Replace(rowID)
					}
				})
				cellWrap.Children(func() {
					a.libCell(r, col, func() {
						if col == 0 {
							a.rowIndent(r)
							a.rowArrow(r)
						}
						a.cell(themeSnap(c), r.id, col)
					})
				})
			})
			tbl.Select(sg.selID).SelectMany(lv.chosen).Columns(lv.columns).
				HeaderMenu(func(m *ui.Menu, col int) { a.headerMenu(m, col) }).
				HeaderCell(func(_ ui.Element, col int) {
					if col >= 0 && col < len(tblCols) && tblCols[col].Kind == "att" {
						ui.Icon(icons.Get("paperclip")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Tooltip(tr("附件"))
					}
				}).
				DragRows(func(idx []int) any {
					list := ui.Untrack(rows.Get)
					var ids []int64
					for _, i := range idx {
						if i >= 0 && i < len(list) && list[i].folder == 0 {
							ids = append(ids, list[i].id)
						}
					}
					if len(ids) == 0 {
						return nil
					}
					return libItemsDrag{ids: ids}
				}).
				OnActivate(func(libRow) {
					if a.ess.remID == 0 {
						a.openSelected()
					}
				})
			if !k.dup {
				tbl.Sort(lv.order)
			}
			tbl.RowHeight(32)
			tbl.Rows.MenuKeepsSelection()
			a.copyMenu(tbl.Rows.Element)
			tbl.Rows.SelectionColor(s.Palette.Accent.Alpha(0.12))
			tbl.Style(s.Grow(1), s.MinWidth(0)).Label(tr("条目"))
			lv.table = tbl
			ui.OnCleanup(func() {
				if lv.table == tbl {
					lv.table = nil
				}
			})
			a.bindColorTagShortcuts(tbl.Element)
			a.libTable(tbl.Element)
		})
		a.tableEmptyState()
		a.dropHint()
	})
	ui.Watch(lv.order.Get, func(o, _ ui.SortOrder) {
		a.sortBy = o
		if a.isDuplicates() || o == a.sortSeen {
			a.sortSeen = o
			return
		}
		a.sortSeen = o
		a.applySort()
	})
	ui.WatchFunc(lv.columns.Get, func(ui.TableLayout, ui.TableLayout) { a.saveTableLayout() }, ui.TableLayout.Equal)
	ui.WatchFunc(func() int64 {
		rows.Get()
		lv.reveal.Get()
		return sg.selID.Get()
	}, func(id, _ int64) {
		if id < 0 {
			a.settleRowKey(ui.Untrack(rows.Get), id)
			return
		}
		if dragRestoreActive {
			dragRestoreActive = false
			if id == dragRestoreSel && dragRestoreSel != 0 && len(dragRestoreChosen) > 1 {
				var kept []int64
				for _, cid := range dragRestoreChosen {
					if _, ok := a.index[cid]; ok {
						kept = append(kept, cid)
					} else if _, ok := a.kid[cid]; ok {
						kept = append(kept, cid)
					}
				}
				if len(kept) > 1 {
					lv.chosen.Replace(kept...)
				}
			}
		}
		if !a.lib.choosing && id != a.lib.seen {
			a.lib.seen = id
			if id == 0 {
				a.sel, a.focusKid = -1, 0
				if sg.detail.Peek() != nil {
					sg.detail.Set(nil)
				}
			} else {
				dirty := a.selDirty
				a.choose(id)
				a.selDirty = dirty
			}
			id = sg.selID.Peek()
		}
		a.syncChosen(id)
		if !a.selDirty {
			return
		}
		a.selDirty = false
		if a.rowOf(id) < 0 {
			a.pinChoice()
			a.openFoldersTo(id)
		}
		if i := a.rowOf(id); i >= 0 && lv.table != nil {
			lv.table.Rows.ScrollTo(i, 0)
		}
	}, nil)
	ui.Watch(a.choiceHasRowKeys, func(on, _ bool) {
		if on {
			a.dropRowKeysFromChoice(ui.Untrack(rows.Get))
		}
	})
	ui.Effect(func() {
		sg.selID.Get()
		sg.cur.Get()
		sg.items.Get()
		lv.chosen.Len()
		a.syncFileMenu()
		a.syncEditMenu()
	})
}

func (a *App) selectTableRange(list []libRow, anchorID, targetKey int64) {
	if anchorID == 0 {
		anchorID = a.sig().selID.Peek()
	}
	ai, ti := -1, -1
	for i, lr := range list {
		if lr.key == anchorID {
			ai = i
		}
		if lr.key == targetKey {
			ti = i
		}
	}
	if ti < 0 {
		return
	}
	lv, targetID := a.lv(), list[ti].id
	if ai < 0 {
		a.settleHome(list[ti])
		a.choose(targetID)
		lv.chosen.Replace(targetID)
		return
	}
	lo, hi := min(ai, ti), max(ai, ti)
	ids, taken := make([]int64, 0, hi-lo+1), make(map[int64]bool, hi-lo+1)
	for i := lo; i <= hi; i++ {
		if id := list[i].id; list[i].folder == 0 && !taken[id] {
			taken[id] = true
			ids = append(ids, list[i].id)
		}
	}
	a.settleRange(list[lo : hi+1])
	lv.chosen.Replace(ids...)
	a.choose(targetID)
}

const doubleTapGap = 500 * time.Millisecond

func (a *App) noteTap(r libRow) {
	a.lib.tapped = rowTap{}
	if r.key != r.id {
		a.lib.tapped = rowTap{id: r.id, home: r.home, at: ui.Current().Now()}
	}
}

func (a *App) tappedAgain(r libRow) bool {
	t := a.lib.tapped
	a.lib.tapped = rowTap{}
	return t.id == r.id && t.home == r.home && t.id != 0 && ui.Current().Now().Sub(t.at) < doubleTapGap
}

func (a *App) toggleTableRowSelection(list []libRow, rowID int64) {
	sg, lv := a.sig(), a.lv()
	if lv.chosen.PeekHas(rowID) {
		lv.chosen.Delete(rowID)
		if sg.selID.Peek() == rowID {
			var nextID int64
			for _, lr := range list {
				if lv.chosen.PeekHas(lr.id) {
					nextID = lr.id
					break
				}
			}
			if nextID != 0 {
				a.choose(nextID)
			} else {
				a.clearSelection()
			}
		}
		return
	}
	lv.chosen.Add(rowID)
	a.choose(rowID)
}

var libArrowLook = s.Of(s.Width(16), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))

func (a *App) rowArrow(r libRow) {
	if r.kid {
		ui.Box().Style(s.Width(28), s.NoShrink(true))
		return
	}
	if r.kids == 0 {
		ui.Box().Style(s.Width(16), s.NoShrink(true))
		return
	}
	open := a.lv().open
	right, down := icons.Get("chevron-right"), icons.Get("chevron-down")
	ui.ButtonBase().Style(libArrowLook).TabStop(false).
		Expanded(func() bool { return open.Has(r.id) }).
		OnClick(func() { a.toggleItem(r.id) }).Children(func() {
		ui.Icon(func() *ui.SVG {
			if open.Has(r.id) {
				return down
			}
			return right
		}).Style(s.FontSize(11))
	})
}

func (a *App) rowSelected(id int64) func() bool {
	sg, chosen := a.sig(), a.lv().chosen
	return func() bool { return sg.selID.Get() == id || chosen.Has(id) }
}

func (a *App) cell(t *ui.Theme, id int64, col int) {
	text, muted := s.Palette.Text, s.Palette.TextMuted
	if a.dimmed(id) {
		text = muted
	}
	kind := "title"
	if col >= 0 && col < len(a.tblCols) {
		kind = a.tblCols[col].Kind
	}
	if kind == "plugin" {
		a.pluginCell(t, id, col, muted)
		return
	}
	plain := func(v string, color s.Color) {
		ui.Text(v).Style(s.TextColor(color), s.SingleLine(true))
	}
	if k, ok := a.kid[id]; ok {
		switch kind {
		case "title":
			icon, title := icons.Attachment(k.ContentType), k.Title
			if k.Note {
				icon = icons.Get("notebook-pen")
				if title == "" {
					title = tr("笔记")
				}
			} else {
				title = a.attachmentDisplayName(title, k.File)
				if title == "" {
					title = tr("附件")
				}
			}
			a.heatTitleBand(t, id, false)
			ui.Icon(icon).Style(s.FontSize(13), s.TextColor(muted), s.Margin(0, spaceTight, 0, 0))
			plain(title, text)
			a.colorDots(id)
		case "att":
			if !k.Note {
				a.attIcon(t, k.ContentType, false)
			}
		}
		return
	}
	i, ok := a.index[id]
	items := a.sig().items.Peek()
	if !ok || i >= len(items) {
		return
	}
	it := items[i]
	switch kind {
	case "title":
		title, color := it.Title, text
		if title == "" {
			title, color = tr("(无标题)"), muted
		}
		a.heatTitleBand(t, it.ID, false)
		ui.Icon(icons.ItemType(it.Type)).Style(s.FontSize(13), s.TextColor(muted), s.Margin(0, spaceTight, 0, 0))
		a.titleText(t, it.ID, title, color, false)
		a.colorDots(it.ID)
	case "creators":
		who := a.who[it.ID]
		if who == "" {
			who = it.Creators
		}
		plain(who, text)
	case "date":
		plain(displayDate(it.Date), muted)
	case "type":
		plain(typeName(it.Type), muted)
	case "field":
		plain(a.columnFieldValue(it, a.columnFieldName(col)), muted)
	case "trtitle":
		plain(columnTitleTranslation(a.columnExtra(it.ID).Fields["extra"]), muted)
	case "fielddate":
		plain(displayDate(a.columnFieldValue(it, a.columnFieldName(col))), muted)
	case "year":
		plain(rowYear(it.Date), muted)
	case jrankKindRank, jrankKindIF, jrankKindCAS, jrankKindJCR:
		ui.DynamicOn(a.rowSelected(id), func(on bool) { a.jrankCell(t, it, kind, muted, on) })
	case progressKind:
		a.progressCell(t, it.ID, false)
	case heatTimeKind:
		a.heatTimeCell(t, it.ID, false)
	case citedKind:
		a.citedCell(t, it, muted)
	case "added":
		plain(displayDate(it.Added), muted)
	case "modified":
		plain(displayDate(it.Modified), muted)
	case "collections":
		plain(strings.Join(a.columnExtra(it.ID).Collections, ", "), muted)
	case "tags":
		a.tagsCell(t, it.ID, muted, false)
	case essTagTextKind:
		a.tagTextCell(t, it.ID, muted, false)
	case essStatusKind:
		a.statusCell(t, it.ID, false)
	case essRatingKind:
		a.ratingCell(t, it.ID, false)
	case essRemarkKind:
		a.remarkCell(t, it.ID, false)
	case "notes":
		if n := a.columnExtra(it.ID).Notes; n > 0 {
			plain(fmt.Sprint(n), muted)
		}
	case "att":
		if ct, ok := a.best[it.ID]; ok {
			a.attIcon(t, ct, false)
		}
	}
}

func (a *App) attIcon(_ *ui.Theme, ct string, _ bool) {
	ui.Icon(icons.Attachment(ct)).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted)).Label(trf("附件 %s", attKind(ct))).Tooltip(trf("附件：%s", attKind(ct)))
}

func (a *App) choose(id int64) {
	sg, lv := a.sig(), a.lv()
	was := a.lib.choosing
	a.lib.choosing = true
	defer func() {
		a.lib.choosing = was
		a.lib.seen = sg.selID.Peek()
	}()
	if g := a.dupGroupOf(id); len(g) > 0 {
		if i, ok := a.index[id]; ok {
			a.selectItem(i)
			lv.chosen.Replace(g...)
		}
		return
	}
	if k, ok := a.kid[id]; ok {
		if i, ok := a.index[k.Parent]; ok {
			a.selectItem(i)
		}
		a.focusKid, a.selDirty = id, false
		sg.selID.Set(id)
		if !k.Note {
			a.selectAttachment(id)
		}
		a.syncChosen(id)
		return
	}
	if i, ok := a.index[id]; ok {
		a.selectItem(i)
		a.selDirty = false
		a.syncChosen(id)
	}
}

func (a *App) showItemInLibrary(id int64) {
	if id == 0 {
		return
	}
	if target := a.liveTargetApp(); target != nil && target != a {
		target.showItemInLibrary(id)
		target.focusMainWindow()
		return
	}
	if a.tabs().cur != nil || a.tabs().noHome {
		a.selectTab(nil)
	}
	if !a.inMyLibrary() {
		a.goNav("lib")
	}
	a.choose(id)
	if a.sig().selID.Peek() != id {
		a.goNav("lib")
		a.choose(id)
	}
	a.revealRow()
}

func (a *App) selectAttachment(id int64) {
	sg := a.sig()
	if d := sg.detail.Peek(); d != nil && d.ID == id {
		return
	}
	d, err := a.st.Detail(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	sg.detail.Set(d)
	a.loadBacklinks(d.ID)
	a.previewWant(d.ID)
	if a.plugins != nil {
		a.plugins.Emit("itemSelected", map[string]any{"id": d.ID, "key": d.Key, "title": d.Title})
	}
}

func (a *App) applySort() {
	key := a.sortKeyFor(a.sortSeen.Column)
	if key == a.sort && a.sortSeen.Descending == a.desc {
		return
	}
	keep := a.sig().selID.Peek()
	a.sort = key
	a.desc = a.sortSeen.Descending
	if a.subSort == key {
		a.subSort = ""
	}
	a.saveSort()
	a.resortAfterSortChange(keep)
	a.viewMenuChanged()
}

func (a *App) setSortOrder(o ui.SortOrder) {
	a.sortBy, a.sortSeen = o, o
	a.lv().order.Set(o)
}

type statusStats struct {
	notes, anns, at int
	err             string
}

func (a *App) refreshStatusbar() { bumpRev(a.lv().status) }

func (a *App) statusbar() {
	sg, lv := a.sig(), a.lv()
	key, cache := "", statusStats{}
	stats := ui.NewMemo(func() statusStats {
		sg.items.Get()
		sg.langRev.Get()
		line := a.statsLine()
		if line == key {
			return cache
		}
		key = line
		if _, notes, anns, atts, err := a.st.Stats(); err == nil {
			cache = statusStats{notes: notes, anns: anns, at: atts}
		} else {
			cache = statusStats{err: err.Error()}
		}
		return cache
	})
	ui.Row().Style(statusLook).Children(func() {
		ui.Text(func() string { return trf("%d 个条目", a.listedCount()) }).Style(statusText)
		ui.Text(sg.status).Style(statusText, s.Grow(1))
		ui.Dynamic(func() {
			sg.status.Get()
			lv.status.Get()
			batch := func(label string, done, total int, cancel func()) {
				ui.Text(trf(label, done, total)).Style(statusText, s.FontFeatures("tnum"))
				barTextButton(tr("取消")).OnClick(cancel)
			}
			if done, total, running := attachBatchRunning(); running && total > 0 {
				batch("附件 %d/%d", done, total, a.cancelImportAttachments)
			}
			if done, total, running := a.citedBatchRunning(); running && total > 0 {
				batch("被引 %d/%d", done, total, func() {
					a.cited.CancelBatch()
					a.setStatus(tr("已停下，可以随时再点更新"))
				})
			}
			if done, total, running := a.trBatchRunning(); running && total > 0 {
				batch("翻译 %d/%d", done, total, a.trCancelBatch)
			}
		})
		ui.Show(func() bool { return stats.Get().err != "" }, func() {
			ui.Text(func() string { return stats.Get().err }).Style(statusText)
		}, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(0), s.NoShrink(true)).Children(func() {
				ui.Text(func() string { return trf("%d 条笔记", stats.Get().notes) }).Style(statusText)
				ui.Text("·").Style(statusText, s.Padding(0, spaceTight))
				ui.Show(func() bool { return stats.Get().anns > 0 }, func() {
					ui.Text(func() string { return trf("%d 条批注", stats.Get().anns) }).Style(statusMark)
				}, func() {
					ui.Text(trf("%d 条批注", 0)).Style(statusText)
				})
				ui.Text("·").Style(statusText, s.Padding(0, spaceTight))
				ui.Text(func() string { return trf("%d 个附件", stats.Get().at) }).Style(statusText)
			})
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(spacePair), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(spaceTight)).Children(func() {
				ui.Text(cmdHint("K")).Style(statusKey)
				ui.Text(tr("命令")).Style(statusText)
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(spaceTight)).Children(func() {
				ui.Text(cmdShiftHint("F")).Style(statusKey)
				ui.Text(tr("高级搜索")).Style(statusText)
			})
		})
	})
}

func (a *App) openSelected() {
	if k, ok := a.kid[a.sig().selID.Peek()]; ok {
		if !k.Note {
			a.openAttachment(k.ID, k.ContentType)
		}
		return
	}
	if a.sel >= 0 && a.sel < len(a.sig().items.Peek()) {
		a.openFile(a.sig().items.Peek()[a.sel].ID)
	}
}

func (a *App) openSelectedExternal() {
	if k, ok := a.kid[a.sig().selID.Peek()]; ok {
		if !k.Note {
			a.openExternal(k.ID)
		}
		return
	}
	if a.sel >= 0 && a.sel < len(a.sig().items.Peek()) {
		a.openFileExternal(a.sig().items.Peek()[a.sel].ID)
	}
}
