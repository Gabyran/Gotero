package app

import (
	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

func (r *nativeReader) rotateBy(deg int) {
	r.rotate = ((r.rotate+deg)%360 + 360) % 360
	r.relayout(r.viewW)
}

func (r *nativeReader) canvasMenu(m *ui.Menu) {
	if a, ok := r.menuAnnot(); ok {
		r.annotCanvasMenu(m, a)
	} else if !r.sel.Empty() {
		r.selectionMenu(m)
	} else {
		r.viewMenu(m)
	}
	r.pluginReaderMenu(m)
}

func (r *nativeReader) annotCanvasMenu(m *ui.Menu, a nreader.Annotation) {
	if len(r.annotMenuTargets(a.Key)) == 1 {
		label := tr("添加评论…")
		if a.Comment != "" {
			label = tr("编辑评论…")
		}
		m.Item(label).Disabled(len(r.annotWritable([]nreader.Annotation{a})) == 0).OnClick(r.do(func() { r.beginComment(a.Key) }))
		m.Separator()
	}
	r.annotCardMenu(m, a)
}

func (r *nativeReader) selectionMenu(m *ui.Menu) {
	m.Item(tr("复制")).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
		if r.clipboard != nil {
			r.clipboard(r.sel.Text)
		}
		r.setStatus(trf("已复制 %d 字", len([]rune(r.sel.Text))))
	})
	m.Item(tr("高亮文本")).OnClick(r.do(func() { r.annotateSelection(nreader.TypeHighlight) }))
	m.Item(tr("下划线文本")).OnClick(r.do(func() { r.annotateSelection(nreader.TypeUnderline) }))
	canNote := r.ned != nil && !r.ned.note.ReadOnly
	m.Item(tr("添加至笔记")).Disabled(!canNote).OnClick(r.do(r.addSelectionToNote))
}

func (r *nativeReader) viewMenu(m *ui.Menu) {
	m.Item(tr("放大")).Shortcut(ui.Cmd, ui.KeyEqual).Disabled(r.zoom >= nreader.MaxZoom).OnClick(r.do(r.zoomIn))
	m.Item(tr("缩小")).Shortcut(ui.Cmd, ui.KeyMinus).Disabled(r.zoom <= nreader.MinZoom).OnClick(r.do(r.zoomOut))
	m.Separator()
	r.scaleMenuItems(m, [3]string{tr("适应页面宽度"), tr("适应页面高度"), tr("自动调整大小")})
	m.Separator()
	page := r.currentPage()
	m.Item(tr("上一页")).Disabled(page <= 0).OnClick(r.do(func() { r.turnPage(-1) }))
	m.Item(tr("下一页")).Disabled(page >= r.pages-1).OnClick(r.do(func() { r.turnPage(1) }))
	m.Separator()
	m.Item(tr("编辑页码…")).OnClick(r.do(r.focusPageBox))
}
