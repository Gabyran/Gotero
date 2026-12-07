//go:build mygo_v0_pending

package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

func (r *nativeReader) rotateBy(deg int) {
	r.rotate = ((r.rotate+deg)%360 + 360) % 360
	r.relayout(r.viewW)
}

func (r *nativeReader) canvasMenu(c *ui.Context, m *ui.Menu) {
	if !r.sel.Empty() {
		r.selectionMenu(c, m)
	} else {
		r.viewMenu(m)
	}
	r.pluginReaderMenu(m)
}

func (r *nativeReader) selectionMenu(c *ui.Context, m *ui.Menu) {
	if m.Item("复制").Shortcut(ui.Cmd, ui.KeyC).Chosen() {
		c.WriteClipboard(r.sel.Text)
		r.status = fmt.Sprintf("已复制 %d 字", len([]rune(r.sel.Text)))
	}
	if m.Item("高亮文本").Chosen() {
		r.annotateSelection(nreader.TypeHighlight)
	}
	if m.Item("下划线文本").Chosen() {
		r.annotateSelection(nreader.TypeUnderline)
	}
	canNote := r.ned != nil && !r.ned.note.ReadOnly
	if m.Item("添加至笔记").Disabled(!canNote).Chosen() {
		r.addSelectionToNote()
	}
}

func (r *nativeReader) viewMenu(m *ui.Menu) {
	if m.Item("放大").Shortcut(ui.Cmd, ui.KeyEqual).Disabled(r.zoom >= nreader.MaxZoom).Chosen() {
		r.zoomIn()
	}
	if m.Item("缩小").Shortcut(ui.Cmd, ui.KeyMinus).Disabled(r.zoom <= nreader.MinZoom).Chosen() {
		r.zoomOut()
	}
	m.Separator()
	mode := r.scaleMode()
	if m.Item("自动调整大小").Radio(mode == scaleAuto).Chosen() {
		r.setScale(scaleAuto)
	}
	if m.Item("适应页面宽度").Radio(mode == scalePageWidth).Chosen() {
		r.setScale(scalePageWidth)
	}
	if m.Item("适应页面高度").Radio(mode == scalePageFit).Chosen() {
		r.setScale(scalePageFit)
	}
	m.Separator()
	page := r.currentPage()
	if m.Item("上一页").Disabled(page <= 0).Chosen() {
		r.turnPage(-1)
	}
	if m.Item("下一页").Disabled(page >= r.pages-1).Chosen() {
		r.turnPage(1)
	}
	m.Separator()
	if m.Item("编辑页码…").Chosen() {
		r.focusPageBox()
	}
}
