package app

import (
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/store"
)

type matrixField struct {
	Key   string
	Label string
	Width float32
}

var matrixFields = []matrixField{
	{Key: "title", Label: "标题", Width: 220},
	{Key: "author", Label: "作者", Width: 150},
	{Key: "year", Label: "年份", Width: 80},
	{Key: "journal", Label: "期刊", Width: 170},
	{Key: "tags", Label: "标签", Width: 150},
	{Key: "abstract", Label: "摘要", Width: 260},
}

const (
	matrixItemW = 240
	matrixCellW = 160
	prefMatrix  = "matrix.columns"
)

type matrixSignals struct {
	rev      *ui.Signal[int]
	selCol   *ui.Signal[int]
	editing  *ui.Signal[bool]
	editText *ui.Signal[string]
	editingC *ui.Signal[bool]
	renaming *ui.Signal[bool]
	newName  *ui.Signal[string]
	msg      *ui.Signal[string]
	scroll   *ui.ScrollState
}

type matrixState struct {
	win     *mygo.Window
	ids     []int64
	refs    []string
	cols    []store.MatrixColumn
	details map[int64]*store.Detail
	cells   map[int64]map[int64]string
	selCol  int
	msg     string

	editing  bool
	editRow  int64
	editRef  string
	editText string
	editingC bool
	newName  string
	renaming bool

	sigs *matrixSignals
}

type matrixColDrag struct {
	ref string
}

func (m *matrixState) sig() *matrixSignals {
	if m.sigs == nil {
		m.sigs = &matrixSignals{
			rev:      ui.NewSignal(0),
			selCol:   ui.NewSignal(m.selCol),
			editing:  ui.NewSignal(m.editing),
			editText: ui.NewSignal(m.editText),
			editingC: ui.NewSignal(m.editingC),
			renaming: ui.NewSignal(m.renaming),
			newName:  ui.NewSignal(m.newName),
			msg:      ui.NewSignal(m.msg),
			scroll:   ui.NewScrollState(),
		}
	}
	return m.sigs
}

func (m *matrixState) syncSignals() {
	if m.sigs == nil {
		return
	}
	m.sigs.selCol.Set(m.selCol)
	m.sigs.editing.Set(m.editing)
	m.sigs.editText.Set(m.editText)
	m.sigs.editingC.Set(m.editingC)
	m.sigs.renaming.Set(m.renaming)
	m.sigs.newName.Set(m.newName)
	m.sigs.msg.Set(m.msg)
	bumpRev(m.sigs.rev)
}

func (a *App) openMatrix(ids []int64) {
	m := &a.mx
	if m.win != nil {
		m.win.Focus()
		return
	}
	if !a.matrixLoad(ids) {
		a.setStatus(tr("先选几条条目，再打开文献矩阵"))
		return
	}
	m.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     tr("文献矩阵"),
		Width:     1080,
		Height:    680,
		MinWidth:  760,
		MinHeight: 460,
		StateKey:  "matrix",
		Content:   ui.View(a.matrixView),
	})
	m.win.OnClosed(func() { a.mx.win = nil })
	m.win.Show()
	m.win.Focus()
}

func (a *App) matrixLoad(ids []int64) bool {
	var picked []int64
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] || !a.isRegular(id) {
			continue
		}
		seen[id] = true
		picked = append(picked, id)
	}
	if len(picked) == 0 {
		return false
	}
	m := &a.mx
	m.ids = picked
	m.details = map[int64]*store.Detail{}
	for _, id := range picked {
		if d, err := a.st.Detail(id); err == nil {
			m.details[id] = d
		}
	}
	cols, err := a.st.MatrixColumns()
	if err != nil {
		a.setStatus(trf("读取自定义列失败：%s", err.Error()))
		return false
	}
	m.cols = cols
	m.refs = a.matrixRefs(cols)
	m.cells, _ = a.st.MatrixCells(picked, matrixColIDs(cols))
	m.selCol = -1
	m.editing, m.renaming = false, false
	m.msg = trf("共 %d 条条目", len(picked))
	m.syncSignals()
	return true
}

func (a *App) matrixRefs(cols []store.MatrixColumn) []string {
	saved := strings.Split(a.st.Pref(prefMatrix, ""), ",")
	have := map[string]bool{}
	for _, c := range cols {
		have["c:"+strconv.FormatInt(c.ID, 10)] = true
	}
	var refs []string
	for _, ref := range saved {
		ref = strings.TrimSpace(ref)
		if ref == "" || refsContain(refs, ref) {
			continue
		}
		if strings.HasPrefix(ref, "c:") {
			if !have[ref] {
				continue
			}
		} else if !refsContain(matrixFieldKeys(), ref) {
			continue
		}
		refs = append(refs, ref)
	}
	if len(refs) == 0 {
		refs = []string{"title", "author", "year"}
	}
	return refs
}

func matrixFieldKeys() []string {
	out := make([]string, 0, len(matrixFields))
	for _, f := range matrixFields {
		out = append(out, f.Key)
	}
	return out
}

func refsContain(refs []string, ref string) bool {
	for _, r := range refs {
		if r == ref {
			return true
		}
	}
	return false
}

func (a *App) saveMatrixRefs() {
	if err := a.st.SetPref(prefMatrix, strings.Join(a.mx.refs, ",")); err != nil {
		a.logf("matrix prefs: %v", err)
	}
}

func matrixColIDs(cols []store.MatrixColumn) []int64 {
	out := make([]int64, 0, len(cols))
	for _, c := range cols {
		out = append(out, c.ID)
	}
	return out
}

func (m *matrixState) column(ref string) (store.MatrixColumn, bool) {
	if !strings.HasPrefix(ref, "c:") {
		return store.MatrixColumn{}, false
	}
	id, err := strconv.ParseInt(ref[2:], 10, 64)
	if err != nil {
		return store.MatrixColumn{}, false
	}
	for _, c := range m.cols {
		if c.ID == id {
			return c, true
		}
	}
	return store.MatrixColumn{}, false
}

func (a *App) matrixColLabel(ref string) string {
	for _, f := range matrixFields {
		if f.Key == ref {
			return tr(f.Label)
		}
	}
	if c, ok := a.mx.column(ref); ok {
		return c.Name
	}
	return ref
}

func (a *App) matrixColWidth(ref string) float32 {
	for _, f := range matrixFields {
		if f.Key == ref {
			return f.Width
		}
	}
	return matrixCellW
}

func matrixFieldValue(d *store.Detail, key string) string {
	if d == nil {
		return ""
	}
	switch key {
	case "title":
		return d.Title
	case "author":
		return creatorSummary(d.Creators)
	case "year":
		return rowYear(d.Date)
	case "journal":
		if v := fieldValue(d.Fields, "publicationTitle"); v != "" {
			return v
		}
		if v := fieldValue(d.Fields, "bookTitle"); v != "" {
			return v
		}
		return fieldValue(d.Fields, "proceedingsTitle")
	case "tags":
		return strings.Join(d.Tags, ", ")
	case "abstract":
		return fieldValue(d.Fields, "abstractNote")
	}
	return ""
}

func (a *App) matrixCellText(item int64, ref string) string {
	if strings.HasPrefix(ref, "c:") {
		c, ok := a.mx.column(ref)
		if !ok {
			return ""
		}
		return a.mx.cells[item][c.ID]
	}
	return matrixFieldValue(a.mx.details[item], ref)
}

func (a *App) matrixEdit(ref string, item int64) {
	m := &a.mx
	if !strings.HasPrefix(ref, "c:") {
		m.msg = tr("内置列是自动带出来的，只能改自定义列")
		m.syncSignals()
		return
	}
	m.editing = true
	m.editRow = item
	m.editRef = ref
	m.editText = a.matrixCellText(item, ref)
	m.syncSignals()
}

func (a *App) matrixCommit() {
	m := &a.mx
	c, ok := m.column(m.editRef)
	if !ok {
		m.editing = false
		m.syncSignals()
		return
	}
	if err := a.st.SetMatrixCell(m.editRow, c.ID, m.editText); err != nil {
		m.msg = trf("保存失败：%s", err.Error())
		m.syncSignals()
		return
	}
	if m.cells[m.editRow] == nil {
		m.cells[m.editRow] = map[int64]string{}
	}
	if strings.TrimSpace(m.editText) == "" {
		delete(m.cells[m.editRow], c.ID)
	} else {
		m.cells[m.editRow][c.ID] = m.editText
	}
	m.editing = false
	m.msg = tr("已保存")
	m.syncSignals()
}

func (a *App) matrixAddField(ref string) {
	m := &a.mx
	if refsContain(m.refs, ref) {
		m.msg = tr("这一列已经有了")
		m.syncSignals()
		return
	}
	m.refs = append(slices.Clone(m.refs), ref)
	a.saveMatrixRefs()
	m.syncSignals()
}

func (a *App) matrixAddCustom(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	id, err := a.st.AddMatrixColumn(name)
	if err != nil {
		a.mx.msg = trf("新建列失败：%s", err.Error())
		a.mx.syncSignals()
		return
	}
	cols, err := a.st.MatrixColumns()
	if err != nil {
		a.mx.msg = trf("新建列失败：%s", err.Error())
		a.mx.syncSignals()
		return
	}
	a.mx.cols = cols
	a.mx.refs = append(slices.Clone(a.mx.refs), "c:"+strconv.FormatInt(id, 10))
	a.saveMatrixRefs()
	a.mx.newName = ""
	a.mx.renaming = false
	a.mx.msg = trf("已添加自定义列 “%s”", name)
	a.mx.syncSignals()
}

func (a *App) matrixRemoveColumn(index int) {
	m := &a.mx
	if index < 0 || index >= len(m.refs) {
		return
	}
	ref := m.refs[index]
	refs := slices.Clone(m.refs)
	m.refs = append(refs[:index], refs[index+1:]...)
	if c, ok := m.column(ref); ok {
		if err := a.st.DeleteMatrixColumn(c.ID); err != nil {
			m.msg = trf("删除失败：%s", err.Error())
			m.syncSignals()
			return
		}
		cols, _ := a.st.MatrixColumns()
		m.cols = cols
		for id := range m.cells {
			delete(m.cells[id], c.ID)
		}
		m.msg = trf("已删除列 “%s”", c.Name)
	} else {
		m.msg = tr("已从这张表里去掉这一列")
	}
	m.selCol = -1
	a.saveMatrixRefs()
	m.syncSignals()
}

func (a *App) matrixRename(ref, name string) {
	c, ok := a.mx.column(ref)
	if !ok || strings.TrimSpace(name) == "" {
		return
	}
	if err := a.st.RenameMatrixColumn(c.ID, name); err != nil {
		a.mx.msg = trf("改名失败：%s", err.Error())
		a.mx.syncSignals()
		return
	}
	cols, _ := a.st.MatrixColumns()
	a.mx.cols = cols
	a.mx.renaming = false
	a.mx.msg = trf("已改名为 “%s”", strings.TrimSpace(name))
	a.mx.syncSignals()
}

func (a *App) matrixMoveColumn(ref string, to int) {
	m := &a.mx
	from := -1
	for i, r := range m.refs {
		if r == ref {
			from = i
		}
	}
	if from < 0 || to < 0 || to >= len(m.refs) || from == to {
		return
	}
	refs := slices.Clone(m.refs)
	moved := refs[from]
	refs = append(refs[:from], refs[from+1:]...)
	refs = append(refs[:to], append([]string{moved}, refs[to:]...)...)
	m.refs = refs
	m.selCol = to
	a.saveMatrixRefs()
	if strings.HasPrefix(ref, "c:") {
		if c, ok := m.column(ref); ok {
			if err := a.st.MoveMatrixColumn(c.ID, to); err != nil {
				m.msg = trf("移动失败：%s", err.Error())
			}
		}
	}
	m.syncSignals()
}

func (a *App) matrixView() {
	a.useTheme()
	a.langScope(func() {
		m := &a.mx
		ms := m.sig()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			ui.Row().Style(s.NoShrink(true), s.Padding(spacePair, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
				ui.Icon(icons.Get("layout-grid")).Style(s.FontSize(16), s.TextColor(s.Palette.TextMuted))
				ui.Text(tr("文献矩阵")).Style(s.FontSize(15), s.FontWeight(s.Bold))
				ui.Text(ms.msg).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1))
			})
			a.matrixToolbar()
			ui.Divider()
			ui.ScrollView().TrackScroll(ms.scroll).Style(s.Grow(1), s.Overflow(s.ScrollBoth)).Children(func() {
				a.matrixTable()
			})
			ui.Show(ms.editing.Get, a.matrixEditBar)
			ui.Show(ms.renaming.Get, a.matrixRenameBar)
			a.matrixFooter()
		})
	})
}

func (a *App) matrixToolbar() {
	m := &a.mx
	ms := m.sig()
	selectedRef := func() string {
		ms.rev.Get()
		sc := ms.selCol.Get()
		if sc >= 0 && sc < len(m.refs) {
			return m.refs[sc]
		}
		return ""
	}
	ui.Row().Style(s.NoShrink(true), s.Padding(spaceTight, spaceInset, spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Button(tr("添加列")).PopoverMenuButton(func(menu *ui.Menu) {
			for _, f := range matrixFields {
				if refsContain(m.refs, f.Key) {
					continue
				}
				ref := f.Key
				menu.Item(tr(f.Label)).OnClick(func() { a.matrixAddField(ref) })
			}
			for _, col := range m.cols {
				ref := "c:" + strconv.FormatInt(col.ID, 10)
				if refsContain(m.refs, ref) {
					continue
				}
				id := col.ID
				menu.Item(col.Name).OnClick(func() { a.matrixAddField("c:" + strconv.FormatInt(id, 10)) })
			}
			menu.Separator()
			menu.Item(tr("新建自定义列…")).OnClick(func() {
				m.newName = ""
				m.renaming = false
				m.editingC = true
				m.syncSignals()
			})
		})
		ui.Show(ms.editingC.Get, func() {
			commitNew := func() {
				m.newName = ms.newName.Peek()
				a.matrixAddCustom(m.newName)
				m.editingC = false
				m.syncSignals()
			}
			ui.TextInput(ms.newName).Placeholder(tr("新列名称")).OnSubmit(commitNew).
				Style(s.Width(160)).Label(tr("新列名称")).OnChange(func() {
				m.newName = ms.newName.Peek()
			})
			ui.Button(tr("新建")).OnClick(commitNew)
		})
		ui.Button(tr("重命名列")).Disabled(func() bool {
			sel := selectedRef()
			return sel == "" || !strings.HasPrefix(sel, "c:")
		}).OnClick(func() {
			if sel, ok := m.column(selectedRef()); ok {
				m.newName = sel.Name
				m.renaming = true
				m.syncSignals()
			}
		})
		ui.Button(tr("删除列")).Disabled(func() bool {
			return selectedRef() == ""
		}).OnClick(func() {
			a.matrixRemoveColumn(ms.selCol.Peek())
		})
		ui.Show(func() bool {
			sel := selectedRef()
			return sel != "" && strings.HasPrefix(sel, "c:")
		}, func() {
			ui.Button(tr("左移")).OnClick(func() {
				sc := ms.selCol.Peek()
				if sc >= 0 && sc < len(m.refs) {
					a.matrixMoveColumn(m.refs[sc], sc-1)
				}
			})
			ui.Button(tr("右移")).OnClick(func() {
				sc := ms.selCol.Peek()
				if sc >= 0 && sc < len(m.refs) {
					a.matrixMoveColumn(m.refs[sc], sc+1)
				}
			})
		})
		ui.Spacer()
		ui.Text(tr("拖动列标题也能换位置，点自定义列的格子改内容")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) matrixTable() {
	m := &a.mx
	ms := m.sig()
	refsFn := func() []string {
		ms.rev.Get()
		return m.refs
	}
	idsFn := func() []int64 {
		ms.rev.Get()
		return m.ids
	}
	ui.Column().Style(s.Padding(spaceGroup, spacePair), s.Gap(0)).Children(func() {
		ui.Row().Style(s.Gap(spaceLine)).Children(func() {
			ui.Row().Style(s.Width(matrixItemW), s.NoShrink(true), s.Padding(spaceGroup, spaceGroup), s.Align(s.Center), s.Background(s.Palette.Surface)).Children(func() {
				ui.Text(tr("条目")).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
			})
			ui.Box().Style(s.Width(matrixItemW), s.Height(1))
			ui.For(refsFn, func(ref string) string { return ref }, func(ref string) {
				over := ui.NewSignal(false)
				isSelected := func() bool {
					ms.rev.Get()
					sc := ms.selCol.Get()
					return sc >= 0 && sc < len(m.refs) && m.refs[sc] == ref
				}
				ui.Row().Style(
					s.Width(a.matrixColWidth(ref)), s.NoShrink(true), s.Padding(spaceGroup, spaceGroup), s.Gap(spaceTight), s.Align(s.Center),
					s.Background(func() s.Color {
						if over.Get() {
							return s.Palette.Accent.Alpha(0.2)
						}
						if isSelected() {
							return s.Palette.Selection
						}
						return s.Palette.Surface
					}),
				).Drag(matrixColDrag{ref: ref}).
					OnDragOver(func(d matrixColDrag, in bool) {
						over.Set(in && d.ref != ref)
					}).
					OnDrop(func(d matrixColDrag, _ ui.Point) {
						over.Set(false)
						if d.ref != ref {
							if to := slices.Index(m.refs, ref); to >= 0 {
								a.matrixMoveColumn(d.ref, to)
							}
						}
					}).
					OnClick(func() {
						if idx := slices.Index(m.refs, ref); idx >= 0 {
							m.selCol = idx
							ms.selCol.Set(idx)
						}
					}).
					Children(func() {
						ui.Text(func() string {
							ms.rev.Get()
							return a.matrixColLabel(ref)
						}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1))
						ui.Show(isSelected, func() {
							ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
						})
					})
			})
		})
		ui.For(idsFn, func(id int64) int64 { return id }, func(id int64) {
			d := m.details[id]
			title := ""
			if d != nil {
				title = d.Title
			}
			if title == "" {
				title = tr("(无标题)")
			}
			ui.Row().Style(s.Gap(spaceLine), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.ButtonBase().Key("mx-item-"+strconv.FormatInt(id, 10)).
					Style(
						s.Width(matrixItemW), s.NoShrink(true), s.Padding(spaceGroup, spaceGroup),
						s.Justify(s.Start), s.Align(s.Center),
						hoverFade(s.Background(s.Palette.SurfaceHover)),
					).
					Label(title).
					OnClick(func() { a.hubOpenItem(id) }).
					Children(func() {
						ui.Text(title).Style(s.FontSize(12.5), s.SingleLine(true))
					})
				ui.For(refsFn, func(ref string) string { return ref }, func(ref string) {
					cellText := func() string {
						ms.rev.Get()
						return strings.TrimSpace(a.matrixCellText(id, ref))
					}
					shownText := func() string {
						if t := cellText(); t != "" {
							return t
						}
						return "—"
					}
					ui.ButtonBase().Key("mx-"+strconv.FormatInt(id, 10)+"-"+ref).
						Style(
							s.Width(a.matrixColWidth(ref)), s.NoShrink(true), s.Padding(spaceGroup, spaceGroup),
							s.Justify(s.Start), s.Align(s.Start),
							hoverFade(s.Background(s.Palette.SurfaceHover)),
						).
						Label(shownText).
						OnClick(func() { a.matrixEdit(ref, id) }).
						Children(func() {
							ui.Text(shownText).Style(
								s.FontSize(12), s.MaxLines(4),
								s.TextColor(func() s.Color {
									if cellText() == "" {
										return s.Palette.TextMuted
									}
									return s.Palette.Text
								}),
							)
						})
				})
			})
		})
	})
}

func (a *App) hubOpenItem(id int64) {
	a.showItemInLibrary(id)
}

func (a *App) matrixEditBar() {
	m := &a.mx
	ms := m.sig()
	commit := func() {
		m.editText = ms.editText.Peek()
		a.matrixCommit()
	}
	ui.Row().Style(
		s.NoShrink(true), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Text(func() string {
			ms.rev.Get()
			return a.matrixColLabel(m.editRef)
		}).Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true))
		ui.Text(func() string {
			ms.rev.Get()
			if d := m.details[m.editRow]; d != nil {
				return d.Title
			}
			return ""
		}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		ui.TextInput(ms.editText).OnSubmit(commit).Style(s.Grow(1)).Label(tr("单元格内容")).OnChange(func() {
			m.editText = ms.editText.Peek()
		})
		ui.PrimaryButton(tr("保存")).OnClick(commit)
		ui.Button(tr("取消")).OnClick(func() {
			m.editing = false
			m.syncSignals()
		})
	})
}

func (a *App) matrixRenameBar() {
	m := &a.mx
	ms := m.sig()
	commit := func() {
		m.newName = ms.newName.Peek()
		sc := ms.selCol.Peek()
		if sc >= 0 && sc < len(m.refs) {
			a.matrixRename(m.refs[sc], m.newName)
		}
	}
	ui.Row().Style(
		s.NoShrink(true), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Text(tr("新名字")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.TextInput(ms.newName).OnSubmit(commit).Style(s.Width(260)).Label(tr("列名")).OnChange(func() {
			m.newName = ms.newName.Peek()
		})
		ui.PrimaryButton(tr("确定")).OnClick(commit)
		ui.Button(tr("取消")).OnClick(func() {
			m.renaming = false
			m.syncSignals()
		})
	})
}

func (a *App) matrixFooter() {
	m := &a.mx
	ms := m.sig()
	ui.Row().Style(
		s.NoShrink(true), s.Padding(spaceGroup, spaceInset), s.Gap(spaceGroup), s.Align(s.Center),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Text(func() string {
			ms.rev.Get()
			return trf("%d 条 × %d 列", len(m.ids), len(m.refs))
		}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		ui.Spacer()
		ui.Button(tr("导出 CSV…")).OnClick(func() { a.matrixExport("csv") })
		ui.PrimaryButton(tr("导出 Markdown…")).OnClick(func() { a.matrixExport("md") })
	})
}

func (a *App) matrixExport(kind string) {
	m := &a.mx
	table := a.matrixTableData()
	var data, name, label string
	switch kind {
	case "csv":
		data, name = matrixCSV(table), tr("文献矩阵.csv")
	default:
		data, name = matrixMarkdownTable(table), tr("文献矩阵.md")
		label = "Markdown"
	}
	if kind == "csv" {
		label = "CSV"
	}
	ext := "csv"
	if kind != "csv" {
		ext = "md"
	}
	path, err := a.saveDialog(mygo.SaveDialogOptions{
		Title:       tr("导出文献矩阵"),
		DefaultPath: name,
		Filters:     []mygo.FileFilter{{Name: label, Extensions: []string{ext}}},
	})
	if err != nil || strings.TrimSpace(path) == "" {
		return
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		m.msg = trf("导出失败：%s", err.Error())
		m.syncSignals()
		return
	}
	m.msg = trf("已导出到 %s", path)
	m.syncSignals()
}

func (a *App) matrixTableData() [][]string {
	m := &a.mx
	header := []string{tr("条目")}
	for _, ref := range m.refs {
		header = append(header, a.matrixColLabel(ref))
	}
	out := [][]string{header}
	ids := append([]int64{}, m.ids...)
	sort.SliceStable(ids, func(i, j int) bool {
		li, lj := m.details[ids[i]], m.details[ids[j]]
		if li == nil || lj == nil {
			return ids[i] < ids[j]
		}
		if li.Title != lj.Title {
			return strings.ToLower(li.Title) < strings.ToLower(lj.Title)
		}
		return ids[i] < ids[j]
	})
	for _, id := range ids {
		title := ""
		if d := m.details[id]; d != nil {
			title = d.Title
		}
		if title == "" {
			title = tr("(无标题)")
		}
		row := []string{title}
		for _, ref := range m.refs {
			row = append(row, a.matrixCellText(id, ref))
		}
		out = append(out, row)
	}
	return out
}

func matrixCSV(table [][]string) string {
	var b strings.Builder
	for _, row := range table {
		for i, cell := range row {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(csvField(cell))
		}
		b.WriteString("\r\n")
	}
	return b.String()
}

func csvField(s string) string {
	if !strings.ContainsAny(s, ",\"\n\r") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

func matrixMarkdownTable(table [][]string) string {
	if len(table) == 0 {
		return ""
	}
	var b strings.Builder
	writeRow := func(row []string) {
		b.WriteString("|")
		for _, cell := range row {
			b.WriteString(" ")
			b.WriteString(strings.ReplaceAll(strings.ReplaceAll(cell, "|", `\|`), "\n", " "))
			b.WriteString(" |")
		}
		b.WriteString("\n")
	}
	writeRow(table[0])
	b.WriteString("|")
	for range table[0] {
		b.WriteString(" --- |")
	}
	b.WriteString("\n")
	for _, row := range table[1:] {
		writeRow(row)
	}
	return b.String()
}
