package app

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/store"
)

const (
	colsPref    = "table.columns"
	attColWideW = 56
)

type libColumn struct {
	ID       string
	Title    string
	Label    string
	Width    float32
	MinWidth float32
	Sortable bool
	Fixed    bool
	Align    s.Alignment
	Kind     string
	Field    string
}

var libColumnDefs = []libColumn{
	{ID: "title", Title: "标题", Label: "标题", MinWidth: 140, Sortable: true, Kind: "title"},
	{ID: "creators", Title: "创建者", Label: "创建者", Width: 150, MinWidth: 60, Sortable: true, Kind: "creators"},
	{ID: "date", Title: "日期", Label: "日期", Width: 90, MinWidth: 40, Sortable: true, Kind: "date"},
	{ID: "type", Title: "条目类型", Label: "条目类型", Width: 78, MinWidth: 40, Sortable: true, Kind: "type"},
	{ID: progressKind, Title: "阅读进度", Label: "阅读进度", Width: 94, MinWidth: 60, Sortable: true, Kind: progressKind},
	{ID: heatTimeKind, Title: "阅读时长", Label: "阅读时长", Width: 96, MinWidth: 64, Sortable: true, Kind: heatTimeKind},
	{ID: "publicationTitle", Title: "出版物", Label: "出版物", Width: 120, MinWidth: 60, Sortable: true, Kind: "field", Field: "publicationTitle"},
	{ID: "publisher", Title: "出版社", Label: "出版社", Width: 110, MinWidth: 60, Sortable: true, Kind: "field", Field: "publisher"},
	{ID: "language", Title: "语言", Label: "语言", Width: 70, MinWidth: 40, Sortable: true, Kind: "field", Field: "language"},
	{ID: "ISBN", Title: "ISBN", Label: "ISBN", Width: 120, MinWidth: 60, Sortable: true, Kind: "field", Field: "ISBN"},
	{ID: "DOI", Title: "DOI", Label: "DOI", Width: 120, MinWidth: 60, Sortable: true, Kind: "field", Field: "DOI"},
	{ID: "year", Title: "年", Label: "年", Width: 60, MinWidth: 40, Sortable: true, Kind: "year"},
	{ID: "volume", Title: "卷次", Label: "卷次", Width: 56, MinWidth: 36, Sortable: true, Kind: "field", Field: "volume"},
	{ID: "issue", Title: "期号", Label: "期号", Width: 56, MinWidth: 36, Sortable: true, Kind: "field", Field: "issue"},
	{ID: "pages", Title: "页码", Label: "页码", Width: 70, MinWidth: 40, Sortable: true, Kind: "field", Field: "pages"},
	{ID: "series", Title: "系列", Label: "系列", Width: 100, MinWidth: 50, Sortable: true, Kind: "field", Field: "series"},
	{ID: "seriesNumber", Title: "系列编号", Label: "系列编号", Width: 80, MinWidth: 50, Sortable: true, Kind: "field", Field: "seriesNumber"},
	{ID: "journalAbbreviation", Title: "刊名简称", Label: "刊名简称", Width: 100, MinWidth: 50, Sortable: true, Kind: "field", Field: "journalAbbreviation"},
	{ID: "citationKey", Title: "引用关键词", Label: "引用关键词", Width: 90, MinWidth: 50, Sortable: true, Kind: "field", Field: "citationKey"},
	{ID: "libraryCatalog", Title: "文库编目", Label: "文库编目", Width: 110, MinWidth: 60, Sortable: true, Kind: "field", Field: "libraryCatalog"},
	{ID: "callNumber", Title: "索书号", Label: "索书号", Width: 90, MinWidth: 50, Sortable: true, Kind: "field", Field: "callNumber"},
	{ID: "accessDate", Title: "访问时间", Label: "访问时间", Width: 90, MinWidth: 50, Sortable: true, Kind: "fielddate", Field: "accessDate"},
	{ID: "rights", Title: "版权", Label: "版权", Width: 100, MinWidth: 50, Sortable: true, Kind: "field", Field: "rights"},
	{ID: "extra", Title: "其他", Label: "其他", Width: 120, MinWidth: 60, Sortable: true, Kind: "field", Field: "extra"},
	{ID: "titleTranslation", Title: "标题译文", Label: "标题译文", Width: 160, MinWidth: 60, Kind: "trtitle"},
	{ID: "ISSN", Title: "ISSN", Label: "ISSN", Width: 100, MinWidth: 60, Sortable: true, Kind: "field", Field: "ISSN"},
	{ID: "shortTitle", Title: "短标题", Label: "短标题", Width: 100, MinWidth: 60, Sortable: true, Kind: "field", Field: "shortTitle"},
	{ID: "dateAdded", Title: "添加日期", Label: "添加日期", Width: 90, MinWidth: 50, Sortable: true, Kind: "added"},
	{ID: "dateModified", Title: "修改日期", Label: "修改日期", Width: 90, MinWidth: 50, Sortable: true, Kind: "modified"},
	{ID: "collections", Title: "分类", Label: "分类", Width: 130, MinWidth: 60, Sortable: true, Kind: "collections"},
	{ID: "tags", Title: "标签", Label: "标签", Width: 120, MinWidth: 60, Kind: "tags"},
	{ID: essTagTextKind, Title: "#标签", Label: "#标签", Width: 100, MinWidth: 50, Sortable: true, Kind: essTagTextKind},
	{ID: essStatusKind, Title: "状态", Label: "状态", Width: 84, MinWidth: 50, Sortable: true, Kind: essStatusKind},
	{ID: essRatingKind, Title: "评级", Label: "评级", Width: 78, MinWidth: 60, Sortable: true, Kind: essRatingKind},
	{ID: essRemarkKind, Title: "简记", Label: "简记", Width: 160, MinWidth: 60, Sortable: true, Kind: essRemarkKind},
	{ID: "notes", Title: "笔记", Label: "笔记", Width: 52, MinWidth: 40, Sortable: true, Kind: "notes"},
	{ID: "journalRank", Title: "期刊分区", Label: "期刊分区", Width: 152, MinWidth: 60, Sortable: true, Kind: jrankKindRank},
	{ID: "impactFactor", Title: "影响因子", Label: "影响因子", Width: 66, MinWidth: 50, Sortable: true, Align: s.End, Kind: jrankKindIF},
	{ID: "casRank", Title: "中科院分区", Label: "中科院分区", Width: 84, MinWidth: 56, Sortable: true, Kind: jrankKindCAS},
	{ID: "jcrRank", Title: "JCR 分区", Label: "JCR 分区", Width: 72, MinWidth: 52, Sortable: true, Kind: jrankKindJCR},
	{ID: "citedCount", Title: "被引次数", Label: "被引次数", Width: 78, MinWidth: 56, Sortable: true, Align: s.End, Kind: citedKind},
	{ID: "att", Title: "", Label: "附件", Width: attColW, Fixed: true, Align: s.Center, Kind: "att"},
}

var defaultColumnIDs = []string{"title", "creators", "date", "type", progressKind, "att"}

func (a *App) loadColumns() {
	shown := map[string]bool{}
	if v := strings.TrimSpace(a.winPref(colsPref, "")); v != "" {
		for _, id := range strings.Split(v, ",") {
			if id = strings.TrimSpace(id); id != "" {
				shown[id] = true
			}
		}
	} else {
		for _, id := range defaultColumnIDs {
			shown[id] = true
		}
	}
	if !shown[progressKind] && a.st != nil && a.winPref(prefProgressCol, "1") != "0" {
		shown[progressKind] = true
	}
	shown["title"] = true
	a.colOn = shown
}

func (a *App) columnDefs() []libColumn {
	return a.allColumnDefs()
}

func (a *App) columnVisible(id string) bool {
	return id == "title" || a.colOn[id]
}

func (a *App) visibleColumns() []libColumn {
	defs := a.columnDefs()
	out := make([]libColumn, 0, len(defs))
	for _, c := range defs {
		if a.columnVisible(c.ID) {
			out = append(out, c)
		}
	}
	return out
}

func (a *App) saveColumns() {
	_ = a.setWinPref(colsPref, a.columnsPrefString())
	if a.usesWindowConf() {
		v := "1"
		if !a.columnVisible(progressKind) {
			v = "0"
		}
		_ = a.setWinPref(prefProgressCol, v)
		return
	}
	a.saveProgressColumn(a.columnVisible(progressKind))
}

func (a *App) toggleColumn(id string) {
	if id == "title" {
		return
	}
	if a.colOn[id] {
		delete(a.colOn, id)
	} else {
		if jrankSortKey(id) && !a.colOn["journalRank"] && !a.colOn["impactFactor"] {
			delete(a.colOn, "type")
		}
		a.colOn[id] = true
	}
	a.saveColumns()
	a.dropHiddenSubSort()
	a.tblCols = a.visibleColumns()
	a.invalidateLibCache()
	a.loadRowExtras(a.sig().items.Peek())
	a.columnsChanged()
	a.viewMenuChanged()
}

func (a *App) headerMenu(m *ui.Menu, col int) {
	defs := a.columnDefs()
	count := make(map[string]int, len(defs))
	for _, c := range defs {
		count[columnLabel(c)]++
	}
	ratingCol := col >= 0 && col < len(a.tblCols) && a.tblCols[col].Kind == essRatingKind
	sep := false
	for _, c := range defs {
		label := columnLabel(c)
		if c.Kind == "plugin" {
			if !sep {
				m.Separator()
				sep = true
			}
			if count[label] > 1 {
				if name := a.xcolsPluginName(c.ID); name != "" {
					label = label + "（" + name + "）"
				}
			}
		}
		needKey := isJRankKind(c.Kind) && !a.jrankReady()
		if needKey && !a.columnVisible(c.ID) {
			label += tr("（要先填密钥）")
		}
		m.Item(label).Checked(a.columnVisible(c.ID)).Disabled(c.ID == "title").OnClick(func() {
			a.toggleColumn(c.ID)
			if needKey && a.columnVisible(c.ID) {
				a.openJournalRankSettings()
			}
		})
	}
	m.Separator()
	if ratingCol {
		a.ratingFilterMenu(m)
		m.Separator()
	}
	a.subSortMenu(m, a.sortKeyFor(a.sort))
	m.Separator()
	a.moveColumnMenu(m)
	m.Item(tr("恢复列顺序")).OnClick(func() { a.restoreColumnOrder() })
	m.Separator()
	a.viewGroupMenu(m)
}

func (a *App) sortKeyFor(col string) string {
	if col == "" {
		return "title"
	}
	for _, c := range a.columnDefs() {
		if strings.EqualFold(c.ID, col) && (c.Sortable || c.Kind == "plugin") {
			return c.ID
		}
	}
	return "title"
}

func (a *App) tableColumns() []ui.TableColumn {
	cols := make([]ui.TableColumn, len(a.tblCols))
	icon := a.attHeaderIcon()
	for i, c := range a.tblCols {
		if c.Kind == "att" && !icon {
			c.Title, c.Width = c.Label, attColWideW
		}
		cols[i] = ui.TableColumn{Title: c.Title, ID: c.ID, Width: c.Width, MinWidth: c.MinWidth,
			Sortable: c.Sortable || c.Kind == "plugin", Fixed: c.Fixed, Align: c.Align}
	}
	return cols
}

func (a *App) attHeaderIcon() bool {
	n := len(a.tblCols)
	if n == 0 || a.tblCols[n-1].Kind != "att" {
		return false
	}
	for _, c := range a.tblCols {
		if !slices.Contains(defaultColumnIDs, c.ID) {
			return false
		}
	}
	return true
}

type extraLoadedState struct {
	fields map[string]bool
	tags   bool
	kids   bool
	colls  bool
}

func (a *App) loadRowExtras(rows []store.Row) {
	a.loadProgress(rows)
	a.loadHeat(rows)
	a.invalidateSortCache()
	names := make([]string, 0, 5)
	wantTags, wantKids, wantColls := false, false, false
	names = append(names, "extra")
	for _, c := range a.visibleColumns() {
		switch c.Kind {
		case "field", "fielddate":
			names = append(names, store.ColumnFieldNames(c.Field)...)
		case "trtitle":
			names = append(names, "extra")
		case jrankKindRank, jrankKindIF, jrankKindCAS, jrankKindJCR:
			names = append(names, jrankVenueFields...)
		case citedKind:
			names = append(names, citedField)
		case "collections":
			wantColls = true
		case "tags":
			wantTags = true
		case essTagTextKind:
			names = append(names, "extra")
			wantTags = true
		case essStatusKind:
			names = append(names, "extra")
			wantTags = true
		case essRatingKind:
			names = append(names, "extra")
			wantTags = true
		case essRemarkKind:
			names = append(names, "extra")
		case "notes":
			wantKids = true
		}
	}
	switch a.sort {
	case essTagTextKind, essStatusKind, essRatingKind, essRemarkKind:
		names = append(names, "extra")
	case "collections":
		wantColls = true
	}
	if a.subSort == "collections" {
		wantColls = true
	}
	if a.sort == essStatusKind || a.sort == essRatingKind {
		wantTags = true
	}
	if a.ess.filter != 0 {
		names = append(names, "extra")
		wantTags = true
	}
	if a.jrankAutoLookupWanted() {
		names = append(names, jrankVenueFields...)
	}
	if a.citedReady() {
		names = append(names, citedField)
	}
	if len(names) == 0 && !wantTags && !wantKids && !wantColls {
		a.rowExtra = nil
		a.extraLoaded = extraLoadedState{}
		return
	}
	if len(names) > 1 {
		seen := make(map[string]bool, len(names))
		uniq := names[:0]
		for _, name := range names {
			if !seen[name] {
				seen[name] = true
				uniq = append(uniq, name)
			}
		}
		names = uniq
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	extras, err := a.st.RowExtras(ids, names, wantTags, wantKids)
	if err != nil {
		a.setStatus(err.Error())
		return
	}
	if wantColls {
		colls, err := a.st.RowCollections(ids)
		if err != nil {
			a.setStatus(err.Error())
			return
		}
		for id, list := range colls {
			e := extras[id]
			e.Collections = list
			extras[id] = e
		}
	}
	a.rowExtra = extras
	fm := make(map[string]bool, len(names))
	for _, name := range names {
		fm[name] = true
	}
	a.extraLoaded = extraLoadedState{fields: fm, tags: wantTags, kids: wantKids, colls: wantColls}
}

func (a *App) columnExtra(id int64) store.RowExtra {
	return a.rowExtra[id]
}
