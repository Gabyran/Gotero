//go:build mygo_v0_pending

package app

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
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

	scroll ui.ScrollState
}

type matrixColDrag struct {
	ref string
}

func (a *App) openMatrix(ids []int64) {
	m := &a.mx
	if m.win != nil {
		m.win.Focus()
		return
	}
	if !a.matrixLoad(ids) {
		a.setStatus("先选几条条目，再打开文献矩阵")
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
		a.setStatus("读取自定义列失败：" + err.Error())
		return false
	}
	m.cols = cols
	m.refs = a.matrixRefs(cols)
	m.cells, _ = a.st.MatrixCells(picked, matrixColIDs(cols))
	m.selCol = -1
	m.editing, m.renaming = false, false
	m.msg = fmt.Sprintf("共 %d 条条目", len(picked))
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
			return f.Label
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
		m.msg = "内置列是自动带出来的，只能改自定义列"
		return
	}
	m.editing = true
	m.editRow = item
	m.editRef = ref
	m.editText = a.matrixCellText(item, ref)
}

func (a *App) matrixCommit() {
	m := &a.mx
	c, ok := m.column(m.editRef)
	if !ok {
		m.editing = false
		return
	}
	if err := a.st.SetMatrixCell(m.editRow, c.ID, m.editText); err != nil {
		m.msg = "保存失败：" + err.Error()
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
	m.msg = "已保存"
	if m.win != nil {
		m.win.Invalidate()
	}
}

func (a *App) matrixAddField(ref string) {
	m := &a.mx
	if refsContain(m.refs, ref) {
		m.msg = "这一列已经有了"
		return
	}
	m.refs = append(m.refs, ref)
	a.saveMatrixRefs()
}

func (a *App) matrixAddCustom(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	id, err := a.st.AddMatrixColumn(name)
	if err != nil {
		a.mx.msg = "新建列失败：" + err.Error()
		return
	}
	cols, err := a.st.MatrixColumns()
	if err != nil {
		a.mx.msg = "新建列失败：" + err.Error()
		return
	}
	a.mx.cols = cols
	a.mx.refs = append(a.mx.refs, "c:"+strconv.FormatInt(id, 10))
	a.saveMatrixRefs()
	a.mx.newName = ""
	a.mx.renaming = false
	a.mx.msg = "已添加自定义列 “" + name + "”"
}

func (a *App) matrixRemoveColumn(index int) {
	m := &a.mx
	if index < 0 || index >= len(m.refs) {
		return
	}
	ref := m.refs[index]
	m.refs = append(m.refs[:index], m.refs[index+1:]...)
	if c, ok := m.column(ref); ok {
		if err := a.st.DeleteMatrixColumn(c.ID); err != nil {
			m.msg = "删除失败：" + err.Error()
			return
		}
		cols, _ := a.st.MatrixColumns()
		m.cols = cols
		for id := range m.cells {
			delete(m.cells[id], c.ID)
		}
		m.msg = "已删除列 “" + c.Name + "”"
	} else {
		m.msg = "已从这张表里去掉这一列"
	}
	m.selCol = -1
	a.saveMatrixRefs()
}

func (a *App) matrixRename(ref, name string) {
	c, ok := a.mx.column(ref)
	if !ok || strings.TrimSpace(name) == "" {
		return
	}
	if err := a.st.RenameMatrixColumn(c.ID, name); err != nil {
		a.mx.msg = "改名失败：" + err.Error()
		return
	}
	cols, _ := a.st.MatrixColumns()
	a.mx.cols = cols
	a.mx.renaming = false
	a.mx.msg = "已改名为 “" + strings.TrimSpace(name) + "”"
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
	refs := append([]string{}, m.refs...)
	moved := refs[from]
	refs = append(refs[:from], refs[from+1:]...)
	refs = append(refs[:to], append([]string{moved}, refs[to:]...)...)
	m.refs = refs
	m.selCol = to
	a.saveMatrixRefs()
	if strings.HasPrefix(ref, "c:") {
		if c, ok := m.column(ref); ok {
			if err := a.st.MoveMatrixColumn(c.ID, to); err != nil {
				m.msg = "移动失败：" + err.Error()
			}
		}
	}
}

func (a *App) matrixView(c *ui.Context) {
	t := c.Theme()
	m := &a.mx
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		ui.Row(c).Shrink(0).Padding(12, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get("layout-grid")).FontSize(16).TextColor(t.TextMuted)
			ui.Text(c, "文献矩阵").FontSize(15).Bold()
			ui.Text(c, m.msg).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Grow(1)
		})
		a.matrixToolbar(c, t)
		ui.Divider(c)
		ui.ScrollBoth(c).Grow(1).Children(func() {
			a.matrixTable(c, t)
		})
		if m.editing {
			a.matrixEditBar(c, t)
		}
		if m.renaming {
			a.matrixRenameBar(c, t)
		}
		a.matrixFooter(c, t)
	})
}

func (a *App) matrixToolbar(c *ui.Context, t *ui.Theme) {
	m := &a.mx
	ui.Row(c).Shrink(0).Padding(4, 16, 8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Button(c.Key("mx-add"), "添加列").PopoverMenuButton(func(menu *ui.Menu) {
			for _, f := range matrixFields {
				if refsContain(m.refs, f.Key) {
					continue
				}
				ref := f.Key
				if menu.Item(f.Label).Chosen() {
					a.matrixAddField(ref)
				}
			}
			for _, col := range m.cols {
				ref := "c:" + strconv.FormatInt(col.ID, 10)
				if refsContain(m.refs, ref) {
					continue
				}
				id := col.ID
				if menu.Item(col.Name).Chosen() {
					a.matrixAddField("c:" + strconv.FormatInt(id, 10))
				}
			}
			menu.Separator()
			if menu.Item("新建自定义列…").Chosen() {
				m.newName = ""
				m.renaming = false
				m.editingC = true
			}
		})
		if m.editingC {
			in := ui.TextInput(c.Key("mx-new-name"), &m.newName).Width(160).Placeholder("新列名称").Label("新列名称")
			if in.Submitted() || ui.Button(c.Key("mx-new-ok"), "新建").Clicked() {
				a.matrixAddCustom(m.newName)
				m.editingC = false
				if m.win != nil {
					m.win.Invalidate()
				}
			}
		}
		selected := ""
		if m.selCol >= 0 && m.selCol < len(m.refs) {
			selected = m.refs[m.selCol]
		}
		if ui.Button(c.Key("mx-rename"), "重命名列").Disabled(selected == "" || !strings.HasPrefix(selected, "c:")).Clicked() {
			if sel, ok := m.column(selected); ok {
				m.newName = sel.Name
				m.renaming = true
			}
		}
		if ui.Button(c.Key("mx-del"), "删除列").Disabled(selected == "").Clicked() {
			a.matrixRemoveColumn(m.selCol)
		}
		if selected != "" && strings.HasPrefix(selected, "c:") {
			if ui.Button(c.Key("mx-left"), "左移").Clicked() {
				a.matrixMoveColumn(selected, m.selCol-1)
			}
			if ui.Button(c.Key("mx-right"), "右移").Clicked() {
				a.matrixMoveColumn(selected, m.selCol+1)
			}
		}
		ui.Spacer(c)
		ui.Text(c, "拖动列标题也能换位置，点自定义列的格子改内容").FontSize(11).TextColor(t.TextMuted)
	})
}

func (a *App) matrixTable(c *ui.Context, t *ui.Theme) {
	m := &a.mx
	ui.Column(c).Padding(8, 12).Gap(0).Children(func() {
		ui.Row(c).Gap(1).Children(func() {
			head := ui.Row(c).Width(matrixItemW).Shrink(0).Padding(6, 8).AlignItems(ui.Center).Background(t.Surface)
			head.Children(func() {
				ui.Text(c, "条目").FontSize(12).Bold().TextColor(t.TextMuted)
			})
			ui.Box(c).Width(matrixItemW).Height(1)
			for i, ref := range m.refs {
				ref := ref
				idx := i
				cell := ui.Row(c).Width(a.matrixColWidth(ref)).Shrink(0).Padding(6, 8).Gap(4).AlignItems(ui.Center)
				if i == m.selCol {
					cell.Background(t.Selection)
				} else {
					cell.Background(t.Surface)
				}
				cell.Children(func() {
					ui.Text(c, a.matrixColLabel(ref)).FontSize(12).Bold().SingleLine().Grow(1)
					if i == m.selCol {
						ui.Icon(c, icons.Get("chevron-down")).FontSize(10).TextColor(t.TextMuted)
					}
				})
				cell.Drag(matrixColDrag{ref: ref})
				if v, ok := ui.DragOver[any](cell); ok {
					if d, ok := v.(matrixColDrag); ok && d.ref != ref {
						cell.Background(t.Accent.Alpha(0.2))
					}
				}
				if v, ok := ui.Drop[any](cell); ok {
					if d, ok := v.(matrixColDrag); ok && d.ref != ref {
						a.matrixMoveColumn(d.ref, idx)
					}
				}
				if cell.Clicked() {
					m.selCol = idx
				}
			}
		})
		for _, id := range m.ids {
			id := id
			d := m.details[id]
			title := ""
			if d != nil {
				title = d.Title
			}
			if title == "" {
				title = "(无标题)"
			}
			ui.Row(c).Gap(1).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
				row := ui.ButtonBase(c.Key("mx-item-"+strconv.FormatInt(id, 10))).Width(matrixItemW).Shrink(0).Padding(6, 8).
					Justify(ui.Start).AlignItems(ui.Center).Label(title)
				hovered := row.Hovered()
				if hovered {
					row.Background(t.SurfaceHover)
				}
				hoverFade(row, hovered)
				row.Children(func() {
					ui.Text(c, title).FontSize(12.5).SingleLine()
				})
				if row.Clicked() {
					a.hubOpenItem(id)
				}
				for _, ref := range m.refs {
					ref := ref
					text := strings.TrimSpace(a.matrixCellText(id, ref))
					show := text
					if show == "" {
						show = "—"
					}
					key := "mx-" + strconv.FormatInt(id, 10) + "-" + ref
					cell := ui.ButtonBase(c.Key(key)).Width(a.matrixColWidth(ref)).Shrink(0).Padding(6, 8).
						Justify(ui.Start).AlignItems(ui.Start).Label(show)
					hovered := cell.Hovered()
					if hovered {
						cell.Background(t.SurfaceHover)
					}
					hoverFade(cell, hovered)
					cell.Children(func() {
						color := t.Text
						if text == "" {
							color = t.TextMuted
						}
						ui.Text(c, show).FontSize(12).TextColor(color).MaxLines(4)
					})
					if cell.Clicked() {
						a.matrixEdit(ref, id)
					}
				}
			})
		}
	})
}

func (a *App) hubOpenItem(id int64) {
	a.showItemInLibrary(id)
}

func (a *App) matrixEditBar(c *ui.Context, t *ui.Theme) {
	m := &a.mx
	title := ""
	if d := m.details[m.editRow]; d != nil {
		title = d.Title
	}
	ui.Row(c).Shrink(0).Padding(8, 16).Gap(8).AlignItems(ui.Center).Background(t.Surface).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, a.matrixColLabel(m.editRef)).FontSize(12).Bold().SingleLine()
		if title != "" {
			ui.Text(c, title).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		}
		in := ui.TextInput(c.Key("mx-edit"), &m.editText).Grow(1).Label("单元格内容")
		if in.Submitted() || ui.PrimaryButton(c.Key("mx-save"), "保存").Clicked() {
			a.matrixCommit()
		}
		if ui.Button(c.Key("mx-cancel"), "取消").Clicked() {
			m.editing = false
		}
	})
}

func (a *App) matrixRenameBar(c *ui.Context, t *ui.Theme) {
	m := &a.mx
	ui.Row(c).Shrink(0).Padding(8, 16).Gap(8).AlignItems(ui.Center).Background(t.Surface).
		BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, "新名字").FontSize(12).TextColor(t.TextMuted)
		in := ui.TextInput(c.Key("mx-rename-name"), &m.newName).Width(260).Label("列名")
		if in.Submitted() || ui.PrimaryButton(c.Key("mx-rename-ok"), "确定").Clicked() {
			if m.selCol >= 0 && m.selCol < len(m.refs) {
				a.matrixRename(m.refs[m.selCol], m.newName)
			}
		}
		if ui.Button(c.Key("mx-rename-cancel"), "取消").Clicked() {
			m.renaming = false
		}
	})
}

func (a *App) matrixFooter(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Shrink(0).Padding(8, 16).Gap(8).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, fmt.Sprintf("%d 条 × %d 列", len(a.mx.ids), len(a.mx.refs))).FontSize(11.5).TextColor(t.TextMuted)
		ui.Spacer(c)
		if ui.Button(c.Key("mx-csv"), "导出 CSV…").Clicked() {
			a.matrixExport("csv")
		}
		if ui.PrimaryButton(c.Key("mx-md"), "导出 Markdown…").Clicked() {
			a.matrixExport("md")
		}
	})
}

func (a *App) matrixExport(kind string) {
	m := &a.mx
	table := a.matrixTableData()
	var data, name, label string
	switch kind {
	case "csv":
		data, name = matrixCSV(table), "文献矩阵.csv"
	default:
		data, name = matrixMarkdownTable(table), "文献矩阵.md"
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
		Title:       "导出文献矩阵",
		DefaultPath: name,
		Filters:     []mygo.FileFilter{{Name: label, Extensions: []string{ext}}},
	})
	if err != nil || strings.TrimSpace(path) == "" {
		return
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		m.msg = "导出失败：" + err.Error()
		return
	}
	m.msg = "已导出到 " + path
	if m.win != nil {
		m.win.Invalidate()
	}
}

func (a *App) matrixTableData() [][]string {
	m := &a.mx
	header := []string{"条目"}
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
			title = "(无标题)"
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
