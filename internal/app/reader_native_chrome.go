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
	tip  string
}{
	{toolHighlight, "highlighter", "高亮", "高亮：拖选文字添加高亮"},
	{toolUnderline, "underline", "下划线", "下划线：拖选文字添加下划线"},
	{toolNote, "sticky-note", "便签", "便签：点击页面添加便签"},
	{toolText, "type", "新增文字", "新增文字：点击或拖拽在页面上添加文字批注"},
	{toolImage, "square-dashed", "图片区域", "图片区域：拖拽框选 PDF 中的图表或公式，保存为图片批注"},
	{toolInk, "pen-line", "墨迹", "墨迹：在页面上自由手绘"},
	{toolEraser, "eraser", "橡皮擦", "橡皮擦：点击或拖拽擦除批注"},
}

func readerStyledTheme(a *App, base *ui.Theme) *ui.Theme {
	if a != nil && a.st != nil {
		return a.styledTheme(base)
	}
	var th ui.Theme
	if base != nil {
		th = *base
	} else {
		th = *ui.LightTheme()
	}
	m := margin(&th)
	th.Background = m.Paper
	th.Surface = m.Card
	th.Text = m.Ink
	th.TextMuted = m.InkTertiary
	th.Accent = m.Accent
	th.Warning = m.Warn
	th.Success = m.OK
	if th.Dark {
		th.SurfaceHover = ui.Hex("#2a2d34")
		th.SurfacePressed = ui.Hex("#343841")
		th.Border = ui.Hex("#3a3e47")
		th.AccentHover = ui.Hex("#b4c9e6")
		th.AccentPressed = colorMix(th.Accent, ui.RGB(0, 0, 0), 0.16)
		th.AccentText = ui.Hex("#0f1a2b")
		th.Danger = ui.Hex("#f08a7b")
		th.Selection = th.Accent.Alpha(0.35)
		th.Focus = th.Accent.Alpha(0.50)
		th.Scrollbar = ui.RGBA(255, 255, 255, 0.32)
	} else {
		th.SurfaceHover = ui.Hex("#f4f3ef")
		th.SurfacePressed = ui.Hex("#e8e7e1")
		th.Border = ui.Hex("#dcdad3")
		th.AccentHover = ui.Hex("#162944")
		th.AccentPressed = colorMix(th.Accent, ui.RGB(0, 0, 0), 0.16)
		th.AccentText = ui.Hex("#ffffff")
		th.Danger = ui.Hex("#a3271b")
		th.Selection = th.Accent.Alpha(0.25)
		th.Focus = th.Accent.Alpha(0.45)
		th.Scrollbar = ui.RGBA(0, 0, 0, 0.32)
	}
	return &th
}

func iconButton(c *ui.Context, icon, label string) ui.Element {
	return ui.Button(c, "").Label(label).Tooltip(label).Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(16)
	})
}

func flatIcon(c *ui.Context, icon, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Padding(4).Radius(5).Label(label).Tooltip(label)
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(t.TextMuted)
	})
	return b
}

func toolbarIconBtn(c *ui.Context, key, icon, label string, active, disabled bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Size(28, 26).Radius(6).
		AlignItems(ui.Center).Justify(ui.Center).Label(label).Tooltip(label).Disabled(disabled)
	iconCol := t.TextMuted
	switch {
	case active:
		b.Background(t.Accent.Alpha(0.13))
		iconCol = t.Accent
	case b.Hovered() && !disabled:
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(15).TextColor(iconCol)
	})
	return b
}

func (r *nativeReader) toolbar(c *ui.Context) {
	t := readerStyledTheme(r.opts.App, c.Theme())
	c.SetTheme(t)
	bar := r.titleBar(c)
	ui.Toolbar(c, func() {
		if toolbarIconBtn(c, "reader-side", "panel-left", tr("侧栏"), r.sideOpen, false).Clicked() {
			r.sideOpen = !r.sideOpen
		}
		ui.Box(c).Size(1, 18).Background(t.Border).Margin(0, 4)

		cur := r.currentPage()
		if toolbarIconBtn(c, "reader-prev-page", "chevron-up", tr("上一页"), false, cur <= 0).Clicked() {
			r.turnPage(-1)
		}
		if toolbarIconBtn(c, "reader-next-page", "chevron-down", tr("下一页"), false, cur >= r.pages-1).Clicked() {
			r.turnPage(1)
		}
		r.pageBox(c, t)

		if toolbarIconBtn(c, "reader-zoom-out", "zoom-out", tr("缩小"), false, r.zoom <= nreader.MinZoom).Clicked() {
			r.zoomBy(1/1.25, r.viewW/2, r.viewH/2)
		}
		r.zoomPresetMenu(c, t)
		if toolbarIconBtn(c, "reader-zoom-in", "zoom-in", tr("放大"), false, r.zoom >= nreader.MaxZoom).Clicked() {
			r.zoomBy(1.25, r.viewW/2, r.viewH/2)
		}

		displayBtn := r.displayMenu(c, t)
		r.themeOverlays(c, displayBtn)
		r.attachMenu(c)

		ui.Spacer(c)

		ui.Row(c).Padding(3).Gap(2).Radius(8).Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center).Label(tr("批注工具")).Children(func() {
			for _, tool := range readerTools {
				on := r.tool == tool.id
				name := tr(tool.name)
				btn := ui.ButtonBase(c.Key("reader-tool-"+tool.icon)).Size(28, 24).Radius(6).
					AlignItems(ui.Center).Justify(ui.Center).Label(name).Tooltip(tr(tool.tip))
				iconCol := t.TextMuted
				switch {
				case on:
					btn.Background(t.Accent.Alpha(0.13))
					iconCol = t.Accent
				case btn.Hovered():
					btn.Background(t.SurfaceHover)
				}
				btn.Children(func() {
					ui.Icon(c, icons.Get(tool.icon)).FontSize(15).TextColor(iconCol)
				})
				if btn.Clicked() {
					r.pickTool(tool.id, !on)
				}
				if tool.id == toolEraser {
					r.eraserMenuButton(c, t)
				}
			}
		})
		ui.Row(c).Padding(0, 0, 0, 6).AlignItems(ui.Center).Children(func() {
			annotCurrentColorButton(c, r.annotColors(), r.pen, tr("当前颜色"), r.opts.EditColors, func(hex string) {
				if r.active != "" {
					r.setColor(r.active, hex)
				}
				r.pickPen(hex)
			})
		})

		ui.Spacer(c)
		if r.opts.ToolbarExtra != nil {
			r.opts.ToolbarExtra(c)
		}

		findOpen := r.isFindOpen()
		if toolbarIconBtn(c, "reader-find-btn", "search", tr("页内查找"), findOpen, false).Clicked() {
			r.setFindOpen(!findOpen)
		}

		if r.aiEnabled() {
			aiOn := r.notes.open && r.contextTab() == paneAIChat
			aiBtn := ui.ButtonBase(c.Key("reader-ai-btn")).Padding(4, 8).Radius(6).Gap(5).AlignItems(ui.Center).
				Label(tr("问答")).Tooltip(tr("问答"))
			aiIconCol, aiTextCol := t.TextMuted, t.Text
			switch {
			case aiOn:
				aiBtn.Background(t.Accent.Alpha(0.13))
				aiIconCol, aiTextCol = t.Accent, t.Accent
			case aiBtn.Hovered():
				aiBtn.Background(t.SurfaceHover)
			}
			aiBtn.Children(func() {
				ui.Icon(c, icons.Get("message-square-text")).FontSize(14).TextColor(aiIconCol)
				ui.Text(c, tr("问答")).FontSize(12).TextColor(aiTextCol).SingleLine()
			})
			if aiBtn.Clicked() {
				r.toggleAIChat()
			}
		}

		if r.opts.Notes != nil {
			if toolbarIconBtn(c, "reader-context-pane", "panel-right", tr("开/合内容窗格"), r.notes.open, false).Clicked() {
				r.toggleContext()
			}
		}

		moreBtn := toolbarIconBtn(c, "reader-more-btn", "ellipsis", tr("更多工具"), false, false)
		moreBtn.PopoverMenuButton(func(m *ui.Menu) {
			if m.Item(tr("手形工具")).Checked(r.hand).Chosen() {
				r.toggleHand()
			}
			m.Separator()
			if m.Item(tr("顺时针旋转")).Chosen() {
				r.rotateBy(90)
			}
			if m.Item(tr("逆时针旋转")).Chosen() {
				r.rotateBy(-90)
			}
			m.Separator()
			if m.Item(tr("编辑页码…")).Chosen() {
				r.focusPageBox()
			}
			if r.opts.App != nil {
				m.Separator()
				if m.Item(tr("打印")).Shortcut(ui.Cmd, ui.KeyP).Chosen() {
					r.opts.App.printReader()
				}
			}
		})
	}).Height(max(bar.Height, 44)).Padding(0, bar.Right+10, 0, bar.Left+10).Background(t.Background).DragWindow().Label(tr("阅读器工具栏"))
	r.findBar(c)
}

func (r *nativeReader) zoomPresetMenu(c *ui.Context, t *ui.Theme) {
	btn := ui.ButtonBase(c.Key("reader-zoom-menu")).Padding(3, 6).Radius(6).Gap(3).AlignItems(ui.Center).
		Label(tr("缩放")).Tooltip(tr("缩放"))
	hovered := btn.Hovered()
	if hovered {
		btn.Background(t.SurfaceHover)
	}
	hoverFade(btn, hovered)
	btn.Children(func() {
		ui.Text(c, fmt.Sprintf("%d%%", int(r.zoom*100+0.5))).FontSize(12).FontFeatures("tnum").TextColor(t.Text).SingleLine()
		ui.Icon(c, icons.Get("chevron-down")).FontSize(10).TextColor(t.TextMuted)
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		mode := r.scaleMode()
		if m.Item(tr("适应宽度")).Radio(mode == scalePageWidth).Chosen() {
			r.setScale(scalePageWidth)
		}
		if m.Item(tr("适应整页")).Radio(mode == scalePageFit).Chosen() {
			r.setScale(scalePageFit)
		}
		if m.Item(tr("自动调整大小")).Radio(mode == scaleAuto).Chosen() {
			r.setScale(scaleAuto)
		}
		m.Separator()
		for _, pct := range []int{50, 75, 100, 125, 150, 200} {
			z := float32(pct) / 100
			cur := mode == "" && r.zoom-z > -0.01 && r.zoom-z < 0.01
			if m.Item(fmt.Sprintf("%d%%", pct)).Radio(cur).Chosen() {
				r.fit = false
				r.fitMode = ""
				r.zoom = z
				r.relayout(r.viewW)
			}
		}
	})
}

func (r *nativeReader) displayMenu(c *ui.Context, t *ui.Theme) ui.Element {
	btn := ui.ButtonBase(c.Key("reader-display-menu")).Padding(4, 8).Radius(6).Gap(5).AlignItems(ui.Center).
		Label(tr("显示")).Tooltip(tr("显示"))
	hovered := btn.Hovered()
	if hovered {
		btn.Background(t.SurfaceHover)
	}
	hoverFade(btn, hovered)
	btn.Children(func() {
		ui.Icon(c, icons.Get("book-open")).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, tr("显示")).FontSize(12).TextColor(t.Text).SingleLine()
		ui.Icon(c, icons.Get("chevron-down")).FontSize(10).TextColor(t.TextMuted)
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		mode := r.scaleMode()
		if m.Item(tr("适应宽度")).Radio(mode == scalePageWidth).Chosen() {
			r.setScale(scalePageWidth)
		}
		if m.Item(tr("适应整页")).Radio(mode == scalePageFit).Chosen() {
			r.setScale(scalePageFit)
		}
		if m.Item(tr("自动调整大小")).Radio(mode == scaleAuto).Chosen() {
			r.setScale(scaleAuto)
		}
		m.Separator()
		for _, it := range []struct {
			mode  int
			label string
		}{
			{nreader.ScrollVertical, "竖向滚动"},
			{nreader.ScrollHorizontal, "横向滚动"},
			{nreader.ScrollWrapped, "多页滚动"},
		} {
			if m.Item(tr(it.label)).Radio(r.scrollMode == it.mode).Chosen() {
				r.setScroll(it.mode)
			}
		}
		m.Separator()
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
		if m.Item(tr("阅读主题")).Trailing(r.currentThemeDisplayName()).Chosen() {
			r.openThemePanel(t.Dark)
		}
		m.Separator()
		m.Submenu(tr("拆分视图"), func(sm *ui.Menu) { r.splitMenu(sm) })
		if r.opts.App != nil {
			m.Separator()
			if m.Item(tr("打印")).Shortcut(ui.Cmd, ui.KeyP).Chosen() {
				r.opts.App.printReader()
			}
		}
	})
	return btn
}

func (r *nativeReader) eraserMenuButton(c *ui.Context, t *ui.Theme) {
	btn := ui.ButtonBase(c.Key("reader-eraser-menu")).Size(16, 24).Radius(5).
		AlignItems(ui.Center).Justify(ui.Center).Label(tr("橡皮擦选项")).Tooltip(tr("橡皮擦选项"))
	iconCol := t.TextMuted
	switch {
	case r.tool == toolEraser:
		iconCol = t.Accent
		if btn.Hovered() {
			btn.Background(t.Accent.Alpha(0.13))
		}
	case btn.Hovered():
		btn.Background(t.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, icons.Get("chevron-down")).FontSize(10).TextColor(iconCol)
	})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		if m.Item(tr("按元素删除")).Radio(r.eraserMode == eraserModeElement).Chosen() {
			r.eraserMode = eraserModeElement
			r.pickTool(toolEraser, true)
		}
		if m.Item(tr("局部擦除墨迹")).Radio(r.eraserMode == eraserModeStroke).Chosen() {
			r.eraserMode = eraserModeStroke
			r.pickTool(toolEraser, true)
		}
		m.Separator()
		mask := r.eraserTargetMask()
		elemMode := r.eraserMode == eraserModeElement
		for _, item := range []struct {
			bit   uint8
			label string
		}{
			{eraseTargetHighlight, "擦除高亮"},
			{eraseTargetUnderline, "擦除下划线"},
			{eraseTargetInk, "擦除墨迹"},
			{eraseTargetText, "擦除文本批注"},
			{eraseTargetNote, "擦除便签"},
			{eraseTargetImage, "擦除图片区域"},
		} {
			if m.Item(tr(item.label)).Checked(mask&item.bit != 0).Disabled(!elemMode).Chosen() {
				r.toggleEraserTarget(item.bit)
				r.pickTool(toolEraser, true)
			}
		}
	})
}

func (r *nativeReader) pickTool(id int, on bool) {
	r.status = ""
	r.annotPopupKey = ""
	if !on {
		r.tool = toolSelect
		r.clearHoverCursors()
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
