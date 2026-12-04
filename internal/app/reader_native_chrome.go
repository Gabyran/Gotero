package app

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
)

const (
	toolSelect = iota
	toolInk
	toolEraser
	toolImage
	toolHighlight
	toolUnderline
	toolNote
	toolText
)

var readerTools = []struct {
	id   int
	icon string
	name string
}{
	{toolHighlight, "highlighter", "高亮"},
	{toolUnderline, "underline", "下划线"},
	{toolNote, "sticky-note", "便签"},
	{toolText, "type", "新增文字"},
	{toolImage, "square-dashed", "图片区域"},
	{toolInk, "pen-line", "墨迹"},
	{toolEraser, "eraser", "橡皮擦"},
}

func iconButton(c *ui.Context, icon, label string) ui.Element {
	return ui.Button(c, "").Label(label).Tooltip(label).Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(16)
	})
}

func flatIcon(c *ui.Context, icon, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Padding(4).Radius(5).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(t.TextMuted)
	})
	return b
}

func (r *nativeReader) toolbar(c *ui.Context) {
	t := c.Theme()
	bar := r.titleBar(c)
	ui.Toolbar(c, func() {
		side := r.sideOpen
		if ui.Toggle(c, &side, "").Label(tr("侧栏")).Tooltip(tr("侧栏")).Children(func() {
			ui.Icon(c, icons.Get("panel-left")).FontSize(16)
		}).Changed() {
			r.sideOpen = side
		}
		ui.Box(c).Size(1, 18).Background(t.Border).Margin(0, 4)
		if iconButton(c, "zoom-out", tr("缩小")).Clicked() {
			r.zoomBy(1/1.25, r.viewW/2, r.viewH/2)
		}
		if iconButton(c, "zoom-in", tr("放大")).Clicked() {
			r.zoomBy(1.25, r.viewW/2, r.viewH/2)
		}
		ui.Text(c, fmt.Sprintf("%d%%", int(r.zoom*100+0.5))).FontSize(11).TextColor(t.TextMuted).Width(38)
		if iconButton(c, "arrow-left-right", tr("适应宽度")).Clicked() {
			r.setScale(scalePageWidth)
		}
		spread := ui.Button(c.Key("reader-spread"), "").Label(tr("平铺")).Tooltip(tr("平铺")).Padding(2, 4).Radius(4)
		if spread.Hovered() {
			spread.Background(t.SurfaceHover)
		}
		spread.Children(func() {
			ui.Icon(c, icons.Get("layout-grid")).FontSize(14).TextColor(t.TextMuted)
			ui.Icon(c, icons.Get("chevron-down")).FontSize(9).TextColor(t.TextMuted)
		})
		spread.PopoverMenuButton(func(m *ui.Menu) {
			wrapped := r.scrollMode == nreader.ScrollWrapped
			for _, it := range []struct {
				mode  int
				label string
			}{
				{nreader.SpreadNone, "不平铺"},
				{nreader.SpreadOdd, "奇数页起始（无封面）"},
				{nreader.SpreadEven, "偶数页起始（有封面）"},
			} {
				if m.Item(tr(it.label)).Radio(r.spread == it.mode).Disabled(wrapped).Chosen() {
					r.setSpread(it.mode)
				}
			}
			m.Separator()
			for _, it := range []struct {
				mode  int
				label string
			}{
				{nreader.ScrollVertical, "竖向"},
				{nreader.ScrollHorizontal, "横向"},
				{nreader.ScrollWrapped, "多页"},
			} {
				if m.Item(tr(it.label)).Radio(r.scrollMode == it.mode).Chosen() {
					r.setScroll(it.mode)
				}
			}
			m.Separator()
			m.Submenu(tr("拆分视图"), func(sm *ui.Menu) { r.splitMenu(sm) })
		})
		r.themeMenu(c)
		if r.opts.App != nil {
			if iconButton(c, "printer", tr("打印")).Clicked() {
				r.opts.App.printReader()
			}
		}
		ui.Box(c).Size(1, 18).Background(t.Border).Margin(0, 4)
		if iconButton(c, "chevron-up", tr("上一页")).Clicked() {
			r.turnPage(-1)
		}
		if iconButton(c, "chevron-down", tr("下一页")).Clicked() {
			r.turnPage(1)
		}
		r.pageBox(c, t)
		r.attachMenu(c)
		ui.Spacer(c)
		ui.ToggleGroup(c, func() {
			for _, tool := range readerTools {
				on := r.tool == tool.id
				name := tr(tool.name)
				if ui.Toggle(c, &on, "").Label(name).Tooltip(name).Children(func() {
					ui.Icon(c, icons.Get(tool.icon)).FontSize(16)
				}).Changed() {
					r.pickTool(tool.id, on)
				}
			}
		}).Label(tr("批注工具"))
		ui.Row(c).Gap(5).Padding(0, 8).AlignItems(ui.Center).Children(func() {
			annotColorDots(c, r.annotColors(), r.pen, 14, tr("颜色"), true, r.opts.EditColors, func(hex string) {
				if r.active != "" {
					r.setColor(r.active, hex)
				}
				r.pickPen(hex)
			})
		})
		ui.Spacer(c)
		search := ui.SearchField(c, &r.query).Width(150).Placeholder(tr("在文档中查找")).Label(tr("在文档中查找"))
		if r.focusSearch {
			r.focusSearch = false
			search.Focus()
		}
		if search.Changed() {
			r.runSearch()
		}
		r.findOptions(c)
		if len(r.hits) > 0 {
			ui.Text(c, fmt.Sprintf("%d/%d", r.hitIdx+1, len(r.hits))).FontSize(11).TextColor(t.TextMuted)
			if iconButton(c, "chevron-up", tr("上一个")).Clicked() {
				r.stepHit(-1)
			}
			if iconButton(c, "chevron-down", tr("下一个")).Clicked() {
				r.stepHit(1)
			}
		}
		if r.opts.Notes != nil {
			pane := r.notes.open
			if ui.Toggle(c, &pane, "").Label(tr("开/合内容窗格")).Tooltip(tr("开/合内容窗格")).Children(func() {
				ui.Icon(c, icons.Get("panel-right")).FontSize(16)
			}).Changed() {
				r.toggleContext()
			}
		}
	}).Height(max(bar.Height, 44)).Padding(0, bar.Right+10, 0, bar.Left+10).DragWindow().Label(tr("阅读器工具栏"))
}

func (r *nativeReader) pickTool(id int, on bool) {
	r.status = ""
	if !on {
		r.tool = toolSelect
		return
	}
	r.setHand(false)
	if !r.sel.Empty() {
		switch id {
		case toolHighlight:
			r.addAnnotation(nreader.TypeHighlight)
			r.sel = nreader.Selection{}
			return
		case toolUnderline:
			r.addAnnotation(nreader.TypeUnderline)
			r.sel = nreader.Selection{}
			return
		}
	}
	r.tool = id
}

func (r *nativeReader) statusbar(c *ui.Context) {
	if r.status == "" {
		return
	}
	t := c.Theme()
	ui.Row(c).Height(22).Padding(0, 12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, r.status).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

func (r *nativeReader) titleBar(c *ui.Context) ui.TitleBar {
	if r.embedded {
		return ui.TitleBar{}
	}
	return c.TitleBar()
}
