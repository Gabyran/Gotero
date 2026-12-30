package app

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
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
	{toolHighlight, "highlighter", "高亮", "高亮：拖选文字添加高亮（再次点击或按 Esc 回到选择模式）"},
	{toolUnderline, "underline", "下划线", "下划线：拖选文字添加下划线（再次点击或按 Esc 回到选择模式）"},
	{toolNote, "sticky-note", "便签", "便签：点击页面添加便签（再次点击或按 Esc 回到选择模式）"},
	{toolText, "type", "新增文字", "新增文字：点击或拖拽在页面上添加文字批注（再次点击或按 Esc 回到选择模式）"},
	{toolImage, "square-dashed", "图片区域", "图片区域：拖拽框选 PDF 中的图表或公式，保存为图片批注（再次点击或按 Esc 回到选择模式）"},
	{toolInk, "pen-line", "墨迹", "墨迹：在页面上自由手绘（再次点击或按 Esc 回到选择模式）"},
	{toolEraser, "eraser", "橡皮擦", "橡皮擦：点击或拖拽擦除批注（再次点击或按 Esc 回到选择模式）"},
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
		th.SurfaceHover = s.Hex("#2a2d34")
		th.SurfacePressed = s.Hex("#343841")
		th.Border = s.Hex("#3a3e47")
		th.AccentHover = s.Hex("#b4c9e6")
		th.AccentPressed = colorMix(th.Accent, s.RGB(0, 0, 0), 0.16)
		th.AccentText = s.Hex("#0f1a2b")
		th.Danger = s.Hex("#f08a7b")
		th.Selection = th.Accent.Alpha(0.35)
		th.Focus = th.Accent.Alpha(0.50)
		th.Scrollbar = s.RGBA(255, 255, 255, 0.32)
	} else {
		th.SurfaceHover = s.Hex("#f4f3ef")
		th.SurfacePressed = s.Hex("#e8e7e1")
		th.Border = s.Hex("#dcdad3")
		th.AccentHover = s.Hex("#162944")
		th.AccentPressed = colorMix(th.Accent, s.RGB(0, 0, 0), 0.16)
		th.AccentText = s.Hex("#ffffff")
		th.Danger = s.Hex("#a3271b")
		th.Selection = th.Accent.Alpha(0.25)
		th.Focus = th.Accent.Alpha(0.45)
		th.Scrollbar = s.RGBA(0, 0, 0, 0.32)
	}
	return &th
}

func iconButton(icon, label string) ui.Element {
	return ui.Button("").Label(label).Tooltip(label).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(16))
	})
}

var (
	readerHoverBg    = hoverFade(s.Background(s.Palette.SurfaceHover))
	readerActiveBg   = s.Background(s.Palette.Accent.Alpha(0.13))
	toolbarBtnLook   = s.Of(s.Width(28), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), readerHoverBg)
	toolbarMenuLook  = s.Of(s.Radius(6), s.Align(s.Center), readerHoverBg)
	toolbarLabelLook = s.Of(s.FontSize(12), s.TextColor(s.Palette.Text), s.SingleLine(true))
	toolbarSepLook   = s.Of(s.Width(1), s.Height(18), s.Background(s.Palette.Border), s.Margin(0, spaceTight))
)

func flatIcon(icon, label string) ui.Element {
	return ui.ButtonBase().Style(s.Padding(spaceTight), s.Radius(5), readerHoverBg).Label(label).Tooltip(label).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func activeTint(active func() bool) s.Attr {
	return s.TextColor(func() s.Color {
		if active != nil && active() {
			return s.Palette.Accent
		}
		return s.Palette.TextMuted
	})
}

func toolbarIconBtn(key, icon, label string, active, disabled func() bool) ui.Element {
	hovered := ui.NewSignal(false)
	b := ui.ButtonBase().Key(key).Style(toolbarBtnLook).Label(label).Tooltip(label).OnHover(hovered.Set)
	if active != nil {
		b.Style(s.When(active, readerActiveBg))
	}
	if disabled != nil {
		b.Disabled(disabled)
	}
	canHover := func() bool {
		return hovered.Get() && (disabled == nil || !disabled())
	}
	return b.Children(func() {
		icons.Animated(icon, icons.AnimOptions{
			Size:    15,
			Hovered: canHover,
			ColorFunc: func() s.Color {
				if active != nil && active() {
					return s.Palette.Accent
				}
				if canHover() {
					return s.Palette.Text
				}
				return s.Palette.TextMuted
			},
		})
	})
}

func (r *nativeReader) do(fn func()) func() {
	return func() {
		fn()
		r.changed()
	}
}

func rememberOpen(set func(key, value string) error, key string, open bool) {
	if set != nil {
		_ = set(key, strconv.FormatBool(open))
	}
}

func (r *nativeReader) toggleSidebar() {
	r.sideOpen = !r.sideOpen
	rememberOpen(r.opts.PrefSet, prefReaderSidebar, r.sideOpen)
}

func (r *nativeReader) toolbar() {
	sg := r.sig()
	bar := r.titleBar()
	ui.Toolbar(func() {
		toolbarIconBtn("reader-side", "panel-left", tr("侧栏"), sg.sideOpen.Get, nil).OnClick(r.do(r.toggleSidebar))
		ui.Box().Style(toolbarSepLook)

		toolbarIconBtn("reader-prev-page", "chevron-up", tr("上一页"), nil, func() bool {
			return sg.page.Get() <= 0
		}).OnClick(r.do(func() { r.turnPage(-1) }))
		toolbarIconBtn("reader-next-page", "chevron-down", tr("下一页"), nil, func() bool {
			sg.rev.Get()
			return sg.page.Get() >= r.pages-1
		}).OnClick(r.do(func() { r.turnPage(1) }))
		r.pageBox()
		ui.Box().Style(toolbarSepLook)

		toolbarIconBtn("reader-zoom-out", "zoom-out", tr("缩小"), nil, func() bool {
			return sg.zoom.Get() <= nreader.MinZoom
		}).OnClick(r.do(func() { r.zoomBy(1/1.25, r.viewW/2, r.viewH/2) }))
		r.zoomPresetMenu()
		toolbarIconBtn("reader-zoom-in", "zoom-in", tr("放大"), nil, func() bool {
			return sg.zoom.Get() >= nreader.MaxZoom
		}).OnClick(r.do(func() { r.zoomBy(1.25, r.viewW/2, r.viewH/2) }))
		r.colFocusChip()

		ui.Box().Style(toolbarSepLook)
		r.themeOverlays(r.displayMenu())
		r.attachMenu()

		ui.Spacer()

		ui.Row().Style(s.Padding(spaceHair), s.Gap(spaceHair), s.Radius(8), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center)).Label(tr("批注工具")).Children(func() {
			r.selectToolButton()
			ui.Box().Style(s.Width(1), s.Height(14), s.Background(s.Palette.Border), s.Margin(0, spaceHair))
			for _, tool := range readerTools {
				tool := tool
				on := func() bool { return sg.tool.Get() == tool.id }
				hovered := ui.NewSignal(false)
				name := tr(tool.name)
				ui.ButtonBase().Key("reader-tool-"+tool.icon).
					Style(s.Width(28), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), readerHoverBg, s.When(on, readerActiveBg)).
					Label(name).Tooltip(tr(tool.tip)).
					OnHover(hovered.Set).
					Children(func() {
						icons.Animated(tool.icon, icons.AnimOptions{
							Size:    15,
							Hovered: hovered.Get,
							ColorFunc: func() s.Color {
								if on() {
									return s.Palette.Accent
								}
								if hovered.Get() {
									return s.Palette.Text
								}
								return s.Palette.TextMuted
							},
						})
					}).
					OnClick(r.do(func() { r.pickTool(tool.id, r.tool != tool.id) }))
				if tool.id == toolEraser {
					r.eraserMenuButton(on)
				}
			}
		})
		ui.Row().Style(s.Padding(0, 0, 0, spaceGroup), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(func() string {
				sg.rev.Get()
				return r.pen + "|" + fmt.Sprint(r.annotColors())
			}, func(string) {
				annotCurrentColorButton(r.annotColors(), r.pen, tr("当前颜色"), r.opts.EditColors, func(hex string) {
					if r.active != "" {
						r.setColor(r.active, hex)
					}
					r.pickPen(hex)
					r.changed()
				})
			})
		})

		ui.Spacer()
		if r.opts.ToolbarExtra != nil {
			r.opts.ToolbarExtra()
		}

		toolbarIconBtn("reader-find-btn", "search", tr("页内查找"), func() bool {
			sg.rev.Get()
			return r.isFindOpen()
		}, nil).OnClick(r.do(func() { r.setFindOpen(!r.isFindOpen()) }))

		ui.Show(func() bool {
			sg.rev.Get()
			return r.aiEnabled()
		}, func() {
			aiOn := func() bool { return sg.ctxOpen.Get() && sg.ctxTab.Get() == paneAIChat }
			hovered := ui.NewSignal(false)
			ui.ButtonBase().Key("reader-ai-btn").
				Style(s.Padding(spaceTight, spaceGroup), s.Gap(spaceTight), toolbarMenuLook, s.When(aiOn, readerActiveBg)).
				Label(tr("AI 问答")).Tooltip(tr("打开 AI 问答窗格，围绕当前文献提问")).
				OnHover(hovered.Set).
				Children(func() {
					icons.Animated("message-square-text", icons.AnimOptions{
						Size:    14,
						Hovered: hovered.Get,
						ColorFunc: func() s.Color {
							if aiOn() {
								return s.Palette.Accent
							}
							if hovered.Get() {
								return s.Palette.Text
							}
							return s.Palette.TextMuted
						},
					})
					ui.Text(tr("AI 问答")).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(func() s.Color {
						if aiOn() {
							return s.Palette.Accent
						}
						return s.Palette.Text
					}))
				}).
				OnClick(r.do(r.toggleAIChat))
		})

		if r.opts.Notes != nil {
			toolbarIconBtn("reader-context-pane", "panel-right", tr("开/合内容窗格"), sg.ctxOpen.Get, nil).OnClick(r.do(r.toggleContext))
		}

		toolbarIconBtn("reader-more-btn", "ellipsis", tr("更多工具"), nil, nil).PopoverMenuButton(func(m *ui.Menu) {
			m.Item(tr("手形工具")).Checked(r.hand).OnClick(r.do(r.toggleHand))
			m.Separator()
			m.Item(tr("顺时针旋转")).OnClick(r.do(func() { r.rotateBy(90) }))
			m.Item(tr("逆时针旋转")).OnClick(r.do(func() { r.rotateBy(-90) }))
			m.Separator()
			m.Item(tr("编辑页码…")).OnClick(r.do(r.focusPageBox))
			if r.opts.App != nil {
				m.Separator()
				m.Item(tr("打印")).Shortcut(ui.Cmd, ui.KeyP).OnClick(r.opts.App.printReader)
			}
		})
	}).Style(s.Background(s.Palette.Background), s.Dynamic(func() s.Attr {
		b := bar()
		return s.Of(s.Height(max(b.Height, 44)), s.Padding(0, b.Right+spaceGroup, 0, b.Left+spaceGroup))
	})).DragWindow().Label(tr("阅读器工具栏"))
	r.findBar()
}

func (r *nativeReader) scaleMenuItems(m *ui.Menu, labels [3]string) {
	mode := r.scaleMode()
	for i, it := range [3]string{scalePageWidth, scalePageFit, scaleAuto} {
		m.Item(tr(labels[i])).Radio(mode == it).OnClick(r.do(func() { r.setScale(it) }))
	}
}

func (r *nativeReader) zoomPresetMenu() {
	sg := r.sig()
	ui.ButtonBase().Key("reader-zoom-menu").Style(s.Padding(spaceTight), s.Gap(spaceTight), toolbarMenuLook).
		Label(tr("缩放")).Tooltip(tr("缩放")).
		Children(func() {
			ui.Text(func() string {
				return fmt.Sprintf("%d%%", int(sg.zoom.Get()*100+0.5))
			}).Style(toolbarLabelLook, s.FontFeatures("tnum"))
			ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		}).
		PopoverMenuButton(func(m *ui.Menu) {
			r.scaleMenuItems(m, [3]string{"适应宽度", "适应整页", "自动调整大小"})
			m.Separator()
			mode := r.scaleMode()
			for _, pct := range []int{50, 75, 100, 125, 150, 200} {
				z := float32(pct) / 100
				cur := mode == "" && r.zoom-z > -0.01 && r.zoom-z < 0.01
				m.Item(fmt.Sprintf("%d%%", pct)).Radio(cur).OnClick(r.do(func() {
					r.fit = false
					r.fitMode = ""
					r.zoom = z
					r.relayout(r.viewW)
				}))
			}
		})
}

func (r *nativeReader) displayMenu() ui.Element {
	c := ui.Current()
	btn := ui.ButtonBase().Key("reader-display-menu").Style(s.Padding(spaceTight), s.Gap(spaceTight), toolbarMenuLook).
		Label(tr("显示")).Tooltip(tr("显示")).
		Children(func() {
			ui.Icon(icons.Get("book-open")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
			ui.Text(tr("显示")).Style(toolbarLabelLook)
			ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
	btn.PopoverMenuButton(func(m *ui.Menu) {
		r.scaleMenuItems(m, [3]string{"适应宽度", "适应整页", "自动调整大小"})
		m.Separator()
		for _, it := range []struct {
			mode  int
			label string
		}{
			{nreader.ScrollVertical, "竖向滚动"},
			{nreader.ScrollHorizontal, "横向滚动"},
			{nreader.ScrollWrapped, "多页滚动"},
		} {
			m.Item(tr(it.label)).Radio(r.scrollMode == it.mode).OnClick(r.do(func() { r.setScroll(it.mode) }))
		}
		m.Separator()
		wrapped := r.scrollMode == nreader.ScrollWrapped
		for _, it := range []struct {
			mode  int
			label string
		}{
			{nreader.SpreadNone, "单页视图"},
			{nreader.SpreadOdd, "双页视图（无封面）"},
			{nreader.SpreadEven, "双页视图（有封面）"},
		} {
			mi := m.Item(tr(it.label)).Radio(r.spread == it.mode).Disabled(wrapped)
			if wrapped {
				mi.Subtitle(tr("多页滚动模式下不可用"))
			}
			mi.OnClick(r.do(func() { r.setSpread(it.mode) }))
		}
		m.Separator()
		m.Item(tr("阅读主题")).Trailing(r.currentThemeDisplayName()).OnClick(r.do(func() {
			r.openThemePanel(c.Theme().Dark)
		}))
		m.Separator()
		m.Submenu(tr("拆分视图"), func(sm *ui.Menu) { r.splitMenu(sm) })
		if r.opts.App != nil {
			m.Separator()
			m.Item(tr("打印")).Shortcut(ui.Cmd, ui.KeyP).OnClick(r.opts.App.printReader)
		}
	})
	return btn
}

func (r *nativeReader) eraserMenuButton(on func() bool) {
	ui.ButtonBase().Key("reader-eraser-menu").
		Style(s.Width(16), s.Height(24), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), readerHoverBg).
		Label(tr("橡皮擦选项")).Tooltip(tr("橡皮擦选项")).
		Children(func() {
			ui.Icon(icons.Get("chevron-down")).Style(s.FontSize(10), activeTint(on))
		}).
		PopoverMenuButton(func(m *ui.Menu) {
			pick := func(mode int) func() {
				return r.do(func() {
					r.eraserMode = mode
					r.pickTool(toolEraser, true)
				})
			}
			m.Item(tr("按元素删除")).Radio(r.eraserMode == eraserModeElement).OnClick(pick(eraserModeElement))
			m.Item(tr("局部擦除墨迹")).Radio(r.eraserMode == eraserModeStroke).OnClick(pick(eraserModeStroke))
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
				m.Item(tr(item.label)).Checked(mask&item.bit != 0).Disabled(!elemMode).OnClick(r.do(func() {
					r.toggleEraserTarget(item.bit)
					r.pickTool(toolEraser, true)
				}))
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
			r.annotateSelection(nreader.TypeHighlight)
			return
		case toolUnderline:
			r.annotateSelection(nreader.TypeUnderline)
			return
		}
	}
	r.tool = id
}

func (r *nativeReader) statusbar() {
	sg := r.sig()
	ui.Show(func() bool { return sg.status.Get() != "" }, func() {
		ui.Row().Style(s.Height(22), s.Padding(0, spacePair), s.Align(s.Center)).Children(func() {
			ui.Text(sg.status).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	})
}

func (r *nativeReader) titleBar() func() ui.TitleBar {
	if r.embedded {
		return func() ui.TitleBar { return ui.TitleBar{} }
	}
	return ui.Current().TitleBar().Get
}
