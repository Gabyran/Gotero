//go:build mygo_v0_pending

package app

import (
	"fmt"
	"sort"
	"strings"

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

func (a *App) view(c *ui.Context) {
	if !a.painted {
		a.painted = true
		fmt.Println("first frame:", elapsed())
		tracef("first frame")
	}
	th := a.styledTheme(c.Theme())
	c.SetTheme(th)
	t := th
	m := margin(t)
	c.OnShortcut(ui.Cmd, ui.KeyK, a.openCommands)
	c.OnShortcut(ui.Cmd, ui.KeyF, func() { a.srch.focus = true })
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyF, func() { a.openAdvanced("") })
	c.OnShortcut(ui.Cmd|ui.Alt, ui.KeyF, a.togglePanel)
	c.OnShortcut(ui.Cmd, ui.KeyO, a.openSelected)
	a.bindKeyShortcuts(c)
	a.xpiFrame(c)

	a.tabChrome(c, func() {
		ui.Row(c).Height(46).MinWidth(0).Padding(0, 12, 0, 16).Gap(4).AlignItems(ui.Center).
			Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(m.Separator).DragWindow().Children(func() {
			ui.Row(c).AlignItems(ui.Baseline).Gap(8).Margin(0, 14, 0, 0).Shrink(1).MinWidth(0).Children(func() {
				ui.Text(c, a.cur.name).Font(settingsTitleFont).FontSize(15).FontWeight(600).LineHeight(1.2).
					TextColor(t.Text).SingleLine().Shrink(1).MinWidth(48)
				ui.Text(c, trf("%d 个条目", len(a.items))).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
			})
			a.libToolbar(c)
			a.noteButton(c)
			a.notesHubButton(c)
			ui.Spacer(c)
			a.quickSearchBar(c)
		})

		if a.graph.open {
			a.graphView(c)
			a.statusbar(c)
			return
		}

		ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			content := func() {
				if a.layout.item {
					if a.layout.stacked {
						ui.SplitVerticalPercent(c, &splitStackedPct, func() { a.table(c) }, func() { a.detailPane(c) }).Grow(1)
						return
					}
					ui.SplitPercent(c, &splitPct, func() { a.table(c) }, func() { a.detailPane(c) }).Grow(1).MinWidth(0)
					return
				}
				a.table(c)
			}
			if a.layout.collections {
				if a.sideW <= 0 {
					a.sideW = sidebarDefaultW
				}
				ui.Split(c, &a.sideW, func() { a.sidebar(c) }, content).
					SplitLimits(ui.SplitLimits{FirstMin: sidebarMinW, FirstMax: sidebarMaxW, SecondMin: 360}).
					SplitReset(sidebarDefaultW).
					Grow(1).MinWidth(0)
				return
			}
			content()
		})
		a.trackSplitPrefs()
		a.statusbar(c)
		a.libDialogs(c)
		a.styleInstallDialog(c)
	})
	a.searchModals(c)
	a.trEditDialog(c)
	a.updateToast(c)
}

func (a *App) sidebar(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	ui.Column(c).Fill().MinWidth(0).Background(m.Margin).Children(func() {
		ui.Row(c).Padding(14, 16, 6, 16).Children(func() {
			ui.Text(c, tr("文库")).FontSize(11).FontWeight(600).LineHeight(1.3).TextColor(t.TextMuted)
		})
		a.navTree.List.Selected = &a.navRow
		a.navTree.List.SelectionColor = t.Accent.Alpha(0.13)
		a.navTree.List.SelectionTextColor = t.Accent
		a.navTree.Indent = 14
		a.navTree.Prefix = func(r ui.OutlineRow) {
			if r.Depth == 0 {
				return
			}
			if r.Depth == 1 {
				if !r.Branch {
					return
				}
				ui.Box(c).Width(12).Shrink(0)
			} else {
				ui.Box(c).Width(12 + float32(r.Depth-1)*14).Shrink(0)
			}
			if r.Branch {
				arr := r.Arrow().Size(14, 28).Radius(4)
				arr.Children(func() {
					ui.Row(c).Fill().Center().Children(func() {
						icon := "chevron-right"
						if r.Open {
							icon = "chevron-down"
						}
						ui.Icon(c, icons.Get(icon)).FontSize(11).TextColor(t.TextMuted)
					})
				})
			} else {
				ui.Box(c).Width(14).Shrink(0)
			}
			ui.Box(c).Width(4).Shrink(0)
		}
		nav := ui.Outline(c, &a.navTree, []string{"lib"}, a.navKids, func(k string) {
			icon, name, count := a.navInfo(k)
			selected := k == a.nav && a.cur.kind != "tag" && a.navRow >= 0 && a.navRow < a.navTree.Rows() && a.navTree.Item(a.navRow) == k
			sys := k == "duplicates" || k == "unfiled" || k == "trash"
			hasSubColl := strings.HasPrefix(k, "coll:") && len(a.navKids(k)) > 0
			deepColl := strings.HasPrefix(k, "coll:") && a.collParent(navColl(k)) != 0

			padL := float32(8)
			switch {
			case hasSubColl || deepColl:
				padL = 0
			case strings.HasPrefix(k, "coll:"), strings.HasPrefix(k, "search:"):
				padL = 30
			}

			iconColor := t.TextMuted
			textColor := t.Text
			countColor := t.TextMuted
			if sys {
				textColor = t.TextMuted
			}
			if selected {
				iconColor = t.Accent
				textColor = t.Accent
				countColor = t.Accent
			}
			ui.Row(c).Height(28).Grow(1).Shrink(1).MinWidth(0).Padding(0, 8, 0, padL).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Get(icon)).FontSize(15).TextColor(iconColor).Shrink(0)
				a.navLabelStyled(c, k, name, count, textColor, countColor, selected)
			})
		}).Grow(1).Padding(0, 8).Label(tr("分类")).Ref(&a.navFocus)
		if nav.Changed() && a.navRow >= 0 && a.navRow < a.navTree.Rows() {
			a.goNav(a.navTree.Item(a.navRow))
		}
		if a.layout.tags {
			a.tagSelector(c)
		}
	})
}

func (a *App) goNav(k string) {
	a.nav = k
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
}

func (a *App) syncNavRow(k string) {
	for i := 0; i < a.navTree.Rows(); i++ {
		if a.navTree.Item(i) == k {
			a.navRow = i
			return
		}
	}
}

func (a *App) navKids(k string) []string {
	if k == "lib" {
		if a.navLib == nil {
			for _, c := range a.colls {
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
		for _, c := range a.colls {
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
		return "library-big", tr(libName), a.cAll
	case "duplicates":
		return "copy", tr(dupName), a.dupCount()
	case "unfiled":
		return "inbox", tr(unfiledName), a.cUnfiled
	case "trash":
		return "trash-2", tr(trashName), a.cTrash
	}
	if ss := a.savedByNav(k); ss != nil && strings.HasPrefix(k, "search:") {
		return "search", ss.Name, 0
	}
	var id int64
	fmt.Sscanf(k, "coll:%d", &id)
	for _, c := range a.colls {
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
	for _, c := range a.colls {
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
	for _, c := range a.colls {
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
	a.items = rows
	a.roots = make([]int64, len(rows))
	a.index = make(map[int64]int, len(rows))
	for i, r := range rows {
		a.roots[i] = r.ID
		a.index[r.ID] = i
	}
}

func (a *App) clearSelection() {
	a.sel, a.row, a.selID, a.focusKid = -1, -1, 0, 0
	a.selDirty = false
	a.detail = nil
}

func (a *App) rowOf(id int64) int {
	n := 0
	for _, r := range a.items {
		if r.ID == id {
			return n
		}
		n++
		if a.rows.Open.Has(r.ID) {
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

func (a *App) itemKids(id int64) []int64 { return a.kids[id] }

func (a *App) table(c *ui.Context) {
	t := c.Theme()
	a.tblCols = a.visibleColumns()
	a.saveTableLayout()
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
	a.rows.List.Selected = &a.row
	a.rows.Indent = 12
	a.rows.List.HeaderCell = func(_ ui.Element, col int) {
		if col >= 0 && col < len(a.tblCols) && a.tblCols[col].Kind == "att" {
			ui.Icon(c, icons.Get("paperclip")).FontSize(12).TextColor(t.TextMuted)
		}
	}
	a.libPrepare()
	if a.isDuplicates() {
		a.rows.List.Sort = nil
		a.sortSeen = a.sortBy
	} else {
		a.rows.List.Sort = &a.sortBy
		if a.sortBy != a.sortSeen {
			a.sortSeen = a.sortBy
			a.applySort()
		}
	}
	if a.selDirty {
		a.selDirty = false
		a.row = a.rowOf(a.selID)
		if a.row >= 0 {
			a.rows.List.ScrollIntoView(a.row)
		}
	}
	var tbl ui.Element
	wrap := a.tableDrop(c, ui.Column(c).Grow(1).MinWidth(0))
	tblRef := ui.Local(wrap, "tableFocusRef", func() ui.Handle { return ui.Handle{} })
	if tblRef.FocusWithin(c) {
		a.rows.List.SelectionColor = t.Accent.Alpha(0.12)
	} else {
		a.rows.List.SelectionColor = t.Text.Alpha(0.06)
	}
	a.rows.List.SelectionTextColor = ui.Transparent
	wrap.Children(func() {
		tbl = ui.OutlineTable(c, &a.rows, cols, a.roots, a.itemKids, func(id int64, col int) {
			a.libCell(c, id, col, func() { a.cell(c, t, id, col) })
		}).Grow(1).MinWidth(0).Label(tr("条目")).Ref(tblRef)
		a.colorKeys(tbl)
		if a.mig.totalItems == 0 && len(a.items) == 0 {
			ui.Column(c).Absolute().Fill().Center().Children(func() {
				if ui.PrimaryButton(c, tr("从 Zotero 迁移…")).Clicked() {
					a.openMigration()
				}
			})
		}
		a.dropHint(c)
	})
	if a.row >= 0 && a.row < a.rows.Rows() {
		if id := a.rows.Item(a.row); id != a.selID {
			a.choose(id)
		}
	}
	if tbl.Submitted() && !a.ess.skipOpen && a.ess.remID == 0 {
		a.openSelected()
	}
	a.ess.skipOpen = false
	a.libTable(c, tbl)
}

func (a *App) cell(c *ui.Context, t *ui.Theme, id int64, col int) {
	a.rowDrop(c, id)
	on := id == a.selID || a.lib.chosen.Has(id)
	text, muted := t.Text, t.TextMuted
	if a.dimmed(id) {
		text = muted
	}
	kind := "title"
	if col >= 0 && col < len(a.tblCols) {
		kind = a.tblCols[col].Kind
	}
	if kind == "plugin" {
		a.pluginCell(c, t, id, col, muted)
		return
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
			a.heatTitleBand(c, t, id, false)
			ui.Icon(c, icon).FontSize(13).TextColor(muted).Margin(0, 6, 0, 0)
			ui.Text(c, title).TextColor(text).SingleLine()
			a.colorDots(c, id)
		case "att":
			if !k.Note {
				a.attIcon(c, t, k.ContentType, on)
			}
		}
		return
	}
	i, ok := a.index[id]
	if !ok {
		return
	}
	it := a.items[i]
	switch kind {
	case "title":
		title, color := it.Title, text
		if title == "" {
			title, color = tr("(无标题)"), muted
		}
		a.heatTitleBand(c, t, it.ID, false)
		ui.Icon(c, icons.ItemType(it.Type)).FontSize(13).TextColor(muted).Margin(0, 6, 0, 0)
		a.titleText(c, t, it.ID, title, color, on)
		a.colorDots(c, it.ID)
	case "creators":
		who := a.who[it.ID]
		if who == "" {
			who = it.Creators
		}
		ui.Text(c, who).TextColor(text).SingleLine()
	case "date":
		ui.Text(c, displayDate(it.Date)).TextColor(muted).SingleLine()
	case "type":
		ui.Text(c, typeName(it.Type)).TextColor(muted).SingleLine()
	case "field":
		name := ""
		if col >= 0 && col < len(a.tblCols) {
			name = a.tblCols[col].Field
		}
		ui.Text(c, a.columnExtra(it.ID).Fields[name]).TextColor(muted).SingleLine()
	case "trtitle":
		ui.Text(c, columnTitleTranslation(a.columnExtra(it.ID).Fields["extra"])).TextColor(muted).SingleLine()
	case "fielddate":
		ui.Text(c, displayDate(a.columnExtra(it.ID).Fields[a.columnFieldName(col)])).TextColor(muted).SingleLine()
	case "year":
		ui.Text(c, rowYear(it.Date)).TextColor(muted).SingleLine()
	case jrankKindRank, jrankKindIF, jrankKindCAS, jrankKindJCR:
		a.jrankCell(c, t, it, kind, muted, on)
	case progressKind:
		a.progressCell(c, t, it.ID, on)
	case heatTimeKind:
		a.heatTimeCell(c, t, it.ID, false)
	case citedKind:
		a.citedCell(c, t, it, muted)
	case "added":
		ui.Text(c, displayDate(it.Added)).TextColor(muted).SingleLine()
	case "modified":
		ui.Text(c, displayDate(it.Modified)).TextColor(muted).SingleLine()
	case "tags":
		a.tagsCell(c, t, it.ID, muted, on)
	case essTagTextKind:
		a.tagTextCell(c, t, it.ID, muted, on)
	case essStatusKind:
		a.statusCell(c, t, it.ID, on)
	case essRatingKind:
		a.ratingCell(c, t, it.ID, on)
	case essRemarkKind:
		a.remarkCell(c, t, it.ID, on)
	case "notes":
		n := a.columnExtra(it.ID).Notes
		if n > 0 {
			ui.Text(c, fmt.Sprint(n)).TextColor(muted).SingleLine()
		}
	case "att":
		if ct, ok := a.best[it.ID]; ok {
			a.attIcon(c, t, ct, on)
		}
	}
}

func (a *App) attIcon(c *ui.Context, t *ui.Theme, ct string, _ bool) {
	ui.Icon(c, icons.Attachment(ct)).FontSize(14).TextColor(t.TextMuted).Label(trf("附件 %s", attKind(ct)))
}

func (a *App) choose(id int64) {
	if g := a.dupGroupOf(id); len(g) > 0 {
		if i, ok := a.index[id]; ok {
			a.selectItem(i)
			a.lib.chosen.Clear()
			for _, gid := range g {
				a.lib.chosen.Add(gid)
			}
			a.lib.seen = a.selID
		}
		return
	}
	if k, ok := a.kid[id]; ok {
		if i, ok := a.index[k.Parent]; ok {
			a.selectItem(i)
		}
		a.selID, a.focusKid, a.selDirty = id, id, false
		if !k.Note {
			a.selectAttachment(id)
		}
		return
	}
	if i, ok := a.index[id]; ok {
		a.selectItem(i)
		a.selDirty = false
	}
}

func (a *App) showItemInLibrary(id int64) {
	if id == 0 {
		return
	}
	if a.tabs().cur != nil {
		a.selectTab(nil)
	}
	if !a.inMyLibrary() {
		a.goNav("lib")
	}
	a.choose(id)
	if a.selID != id {
		a.goNav("lib")
		a.choose(id)
	}
	a.selDirty = true
	a.invalidate()
}

func (a *App) selectAttachment(id int64) {
	if a.detail != nil && a.detail.ID == id {
		return
	}
	d, err := a.st.Detail(id)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	a.detail = d
	a.loadBacklinks(d.ID)
	a.previewWant(d.ID)
	a.plugins.Emit("itemSelected", map[string]any{"id": d.ID, "key": d.Key, "title": d.Title})
}

func (a *App) applySort() {
	key := a.sortKeyFor(a.sortSeen.Column)
	if key == a.sort && a.sortSeen.Descending == a.desc {
		return
	}
	keep := a.selID
	a.sort = key
	a.desc = a.sortSeen.Descending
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

type statusStatsCache struct {
	key             string
	notes, anns, at int
	err             string
}

func (a *App) statusbar(c *ui.Context) {
	t := c.Theme()
	m := margin(t)
	a.mu.Lock()
	msg := a.status
	a.mu.Unlock()
	bar := ui.Row(c).Height(26).Padding(0, 14).Gap(16).AlignItems(ui.Center).Background(m.Margin).
		BorderWidth(1, 0, 0, 0).BorderColor(m.Separator)
	cache := ui.Local(bar, "statusStats", func() statusStatsCache { return statusStatsCache{} })
	bar.Children(func() {
		ui.Text(c, trf("%d 个条目", len(a.items))).FontSize(11).TextColor(t.TextMuted)
		if msg != "" {
			ui.Text(c, msg).FontSize(11).TextColor(t.TextMuted).SingleLine().Grow(1)
		} else {
			ui.Spacer(c)
		}
		if done, total, running := attachBatchRunning(); running && total > 0 {
			ui.Text(c, trf("附件 %d/%d", done, total)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			if barTextButton(c, tr("取消")).Clicked() {
				a.cancelImportAttachments()
			}
		}
		if done, total, running := a.citedBatchRunning(); running && total > 0 {
			ui.Text(c, trf("被引 %d/%d", done, total)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			if barTextButton(c, tr("取消")).Clicked() {
				a.cited.CancelBatch()
				a.setStatus(tr("已停下，可以随时再点更新"))
			}
		}
		if done, total, running := a.trBatchRunning(); running && total > 0 {
			ui.Text(c, trf("翻译 %d/%d", done, total)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			if barTextButton(c, tr("取消")).Clicked() {
				a.trCancelBatch()
			}
		}
		line := a.statsLine()
		if cache.key != line {
			if _, notes, anns, atts, err := a.st.Stats(); err == nil {
				cache.notes, cache.anns, cache.at, cache.err = notes, anns, atts, ""
			} else {
				cache.err = err.Error()
			}
			cache.key = line
		}
		if cache.err != "" {
			ui.Text(c, cache.err).FontSize(11).TextColor(t.TextMuted).SingleLine()
		} else {
			ui.Row(c).AlignItems(ui.Center).Gap(0).Shrink(0).Children(func() {
				ui.Text(c, trf("%d 条笔记", cache.notes)).FontSize(11).TextColor(t.TextMuted).SingleLine()
				ui.Text(c, "·").FontSize(11).TextColor(t.TextMuted).Padding(0, 5).SingleLine()
				annCol := t.TextMuted
				if cache.anns > 0 {
					annCol = m.Mark
				}
				ui.Text(c, trf("%d 条批注", cache.anns)).FontSize(11).TextColor(annCol).SingleLine()
				ui.Text(c, "·").FontSize(11).TextColor(t.TextMuted).Padding(0, 5).SingleLine()
				ui.Text(c, trf("%d 个附件", cache.at)).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
		}
		ui.Row(c).AlignItems(ui.Center).Gap(10).Shrink(0).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
				ui.Text(c, cmdHint("K")).FontSize(11).TextColor(m.InkSecondary).SingleLine()
				ui.Text(c, tr("命令")).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
			ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
				ui.Text(c, cmdShiftHint("F")).FontSize(11).TextColor(m.InkSecondary).SingleLine()
				ui.Text(c, tr("快速搜索")).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
		})
	})
}

func (a *App) openSelected() {
	if k, ok := a.kid[a.selID]; ok {
		if !k.Note {
			a.openAttachment(k.ID, k.ContentType)
		}
		return
	}
	if a.sel >= 0 && a.sel < len(a.items) {
		a.openFile(a.items[a.sel].ID)
	}
}

func (a *App) openSelectedExternal() {
	if k, ok := a.kid[a.selID]; ok {
		if !k.Note {
			a.openExternal(k.ID)
		}
		return
	}
	if a.sel >= 0 && a.sel < len(a.items) {
		a.openFileExternal(a.items[a.sel].ID)
	}
}
