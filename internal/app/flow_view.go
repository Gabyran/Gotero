package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

func (r *flowReader) view(c *ui.Context) {
	t := c.Theme()
	r.syncTheme(t.Dark)
	r.accent = t.Accent
	r.selectionColor = c.Theme().Selection
	r.clipboard = c.WriteClipboard
	r.applyPendingFind()
	r.ensureMarks()
	r.shortcuts(c)
	root := ui.Column(c).Fill().Background(t.Background)
	root.Children(func() {
		r.toolbar(c)
		ui.Divider(c)
		if x := r.opts.Extras; x != nil && x.Strip != nil {
			x.Strip(c)
		}
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			if r.sideOpen {
				r.sidebar(c)
				ui.Box(c).Width(1).Background(t.Border)
			}
			r.content(c)
		})
		r.statusbar(c)
		r.deleteConfirm(c)
		r.annotColorPicker(c)
		r.selectionBar(c)
		r.translationCard(c)
		r.imageZoom(c)
	})
	root.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind != ui.InputPointerUp || ev.Button != 0 {
			return
		}
		if ev.Canceled {
			r.cancelBodyPress()
			return
		}
		r.onBodyRelease()
	})
	r.autosave()
	r.framed = true
}

func (r *flowReader) toolbar(c *ui.Context) {
	t := c.Theme()
	bar := ui.TitleBar{}
	ui.Toolbar(c, func() {
		side := r.sideOpen
		if ui.Toggle(c, &side, "").Label("侧栏").Tooltip("侧栏").Children(func() {
			ui.Icon(c, icons.Get("panel-left")).FontSize(16)
		}).Changed() {
			r.sideOpen = side
		}
		ui.Box(c).Size(1, 18).Background(t.Border).Margin(0, 4)
		if r.kind == flowEPUB && !r.encrypted {
			if iconButton(c, "chevron-left", "上一章").Clicked() {
				r.prevChapter()
			}
			if iconButton(c, "chevron-right", "下一章").Clicked() {
				r.nextChapter()
			}
		}
		if r.canBack() {
			if flatTextButton(c, "后退").Clicked() {
				r.goBack()
			}
		}
		if r.canForward() {
			if flatTextButton(c, "前进").Clicked() {
				r.goForward()
			}
		}
		if name := r.chapterName(); name != "" {
			ui.Text(c, name).FontSize(12).SingleLine()
		}
		if p := r.progressText(); p != "" {
			ui.Text(c, p).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
		ui.Spacer(c)
		if r.kind != flowPDF {
			r.annotTools(c)
		}
		ui.Spacer(c)
		if x := r.opts.Extras; x != nil && x.Toolbar != nil {
			x.Toolbar(c)
		}
		aa := ui.Button(c, "").Label("外观").Tooltip("外观").Padding(2, 8).Gap(1)
		if r.appearance {
			aa.Background(t.SurfaceHover)
		} else if aa.Hovered() {
			aa.Background(t.SurfaceHover)
		}
		aa.Children(func() {
			ui.Text(c, "A").FontSize(15).Font(flowSerif)
			ui.Text(c, "a").FontSize(11).Font(flowSerif)
		})
		if aa.Clicked() {
			r.appearance = !r.appearance
		}
		marginPopoverBase(c, aa, &r.appearance, func(panel ui.Element) {
			panel.Width(276).Margin(8, 0, 0, 0).Padding(12).Gap(10).Background(t.Background).Border(1, t.Border).Radius(10).
				Shadow(0, 10, 30, 0, ui.RGBA(0, 0, 0, 0.18))
			panel.Children(func() { r.appearancePanel(c) })
		})
		r.findBar(c)
		r.findOptions(c)
	}).Height(max(bar.Height, 44)).Padding(0, bar.Right+10, 0, bar.Left+10).DragWindow().Label("阅读器工具栏")
}

func (r *flowReader) annotTools(c *ui.Context) {
	ui.ToggleGroup(c, func() {
		for _, tool := range []struct {
			id   int
			icon string
			name string
		}{
			{toolHighlight, "highlighter", "高亮"},
			{toolUnderline, "underline", "下划线"},
			{toolNote, "sticky-note", "便签"},
		} {
			on := r.tool == tool.id
			if ui.Toggle(c, &on, "").Label(tool.name).Tooltip(tool.name).Children(func() {
				ui.Icon(c, icons.Get(tool.icon)).FontSize(16)
			}).Changed() {
				r.pickTool(tool.id, on)
			}
		}
	}).Label("批注工具")
	ui.Row(c).Gap(5).Padding(0, 8).AlignItems(ui.Center).Children(func() {
		annotColorDots(c, r.annotColors(), r.pen, 14, "颜色", true, r.opts.EditColors, func(hex string) {
			r.pickPen(hex)
			if a, ok := r.annotByKey(r.active); ok {
				r.setAnnotColor(a.Key, hex)
			}
		})
	})
}

func flatTextButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Padding(3, 7).Radius(5).Label(label).Tooltip(label)
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
	})
	return b
}

func (r *flowReader) bookTitleAuthor() (string, string) {
	if r.book == nil {
		return "", ""
	}
	md := r.book.Metadata()
	title := strings.TrimSpace(md.Title)
	author := strings.Join(md.Authors, "、")
	return title, author
}

func (r *flowReader) chapterName() string {
	if r.encrypted {
		if title, _ := r.bookTitleAuthor(); title != "" {
			return title
		}
		return r.title
	}
	ch := r.currentChapter()
	if ch != nil && ch.title != "" {
		return ch.title
	}
	if t := r.chapterTitle(r.cur); t != "" {
		return t
	}
	return r.title
}

func (r *flowReader) prevChapter() { r.setChapter(r.cur-1, "") }

func (r *flowReader) nextChapter() { r.setChapter(r.cur+1, "") }

func (r *flowReader) sidebar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(260).Basis(260).Fill().Background(t.Surface).Children(func() {
		ui.Row(c).Padding(8, 10).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.ToggleGroup(c, func() {
				for i, tab := range []struct{ icon, name string }{{"list-tree", "目录"}, {"highlighter", "批注"}} {
					on := r.sideTab == i
					if ui.Toggle(c, &on, "").Label(tab.name).Tooltip(tab.name).Children(func() {
						ui.Icon(c, icons.Get(tab.icon)).FontSize(15)
					}).Changed() {
						r.sideTab = i
					}
				}
			}).Label("侧栏视图")
			if r.sideTab == 1 {
				ui.SearchField(c, &r.annotQ).Grow(1).Placeholder("搜索批注").Label("搜索批注")
			} else {
				ui.SearchField(c, &r.tocQ).Grow(1).Placeholder("搜索目录").Label("搜索目录")
			}
		})
		ui.Divider(c)
		if r.opts.App != nil {
			r.opts.App.readerHeatFlow(c, t, r)
		}
		if r.sideTab == 1 {
			r.flowAnnotFilterBar(c)
		}
		scroll := ui.Scroll(c.Key("flow-side-scroll")).Grow(1).Padding(8).Gap(6).Children(func() {
			if r.sideTab == 1 {
				r.annotList(c)
			} else {
				r.tocList(c)
			}
		})
		if r.sideTab == 1 {
			scroll.OnShortcut(0, ui.KeyBackspace, func() { r.deleteSelectedAnnots() })
			scroll.OnShortcut(0, ui.KeyDelete, func() { r.deleteSelectedAnnots() })
		}
	})
}

func (r *flowReader) content(c *ui.Context) {
	bg := r.pageBackground()
	ui.Column(c).Grow(1).Shrink(1).Fill().Background(bg).Children(func() {
		if r.kind == flowSnapshot {
			r.snapshotBanner(c)
		}
		if r.failure != nil {
			r.failureNotice(c)
			return
		}
		if r.encrypted {
			r.encryptedNotice(c)
			return
		}
		r.body(c)
	})
}

func (r *flowReader) snapshotBanner(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Height(36).Padding(0, 8, 0, 12).Gap(8).AlignItems(ui.Center).Background(t.Surface).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Icon(c, icons.Get("globe")).FontSize(14).TextColor(t.TextMuted)
		ui.Row(c).Grow(1).Gap(6).AlignItems(ui.Center).Children(func() {
			message := "这里只留了正文，排版和原网页不一样"
			if r.fallbackAll {
				message = "没找到正文，显示的是全部内容"
			}
			ui.Text(c, message).FontSize(12).SingleLine().TextColor(t.Text)
			if meta := r.sourceMeta(); meta != "" {
				ui.Text(c, meta).FontSize(11).SingleLine().Shrink(1).TextColor(t.TextMuted)
			}
		})
		if ui.Button(c, "用浏览器看原样").Clicked() {
			if r.opts.External != nil {
				r.opts.External()
			}
		}
	})
}

func (r *flowReader) failureNotice(c *ui.Context) {
	t := c.Theme()
	f := r.failure
	ui.Column(c).Fill().Center().Gap(10).Children(func() {
		ui.Icon(c, icons.Get("circle-alert")).FontSize(26).TextColor(t.TextMuted)
		ui.Text(c, f.Title).FontSize(14)
		if f.Detail != "" {
			ui.Text(c, f.Detail).FontSize(11).TextColor(t.TextMuted).MaxLines(3).Ellipsis("…")
		}
		ui.Row(c).Gap(8).Children(func() {
			if ui.Button(c, "用系统默认应用打开").Clicked() {
				if r.opts.External != nil {
					r.opts.External()
				}
			}
			if r.opts.Reveal != nil {
				if ui.Button(c, revealLabel()).Clicked() {
					r.opts.Reveal()
				}
			}
		})
	})
}

func (r *flowReader) encryptedNotice(c *ui.Context) {
	t := c.Theme()
	title, author := r.bookTitleAuthor()
	ui.Column(c).Fill().Center().Gap(10).Children(func() {
		ui.Icon(c, icons.Get("lock")).FontSize(28).TextColor(t.TextMuted)
		if title != "" {
			ui.Text(c, title).FontSize(15).SingleLine()
		}
		if author != "" {
			ui.Text(c, author).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
		ui.Text(c, "这本书有版权保护，打不开").FontSize(13)
		ui.Text(c, "可以试试用系统里的阅读应用打开").FontSize(11).TextColor(t.TextMuted)
		if ui.Button(c, "用系统默认应用打开").Clicked() {
			if r.opts.External != nil {
				r.opts.External()
			}
		}
	})
}

func (r *flowReader) body(c *ui.Context) {
	ch := r.currentChapter()
	if ch == nil {
		ui.Text(c, "这一章打不开").FontSize(12).TextColor(r.pageForeground())
		return
	}
	if ch.failed != "" {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "这一章读不出来").FontSize(13)
			ui.Text(c, ch.failed).FontSize(11).TextColor(r.pageForeground())
		})
		return
	}
	n := len(ch.doc.Blocks)
	if n == 0 {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "这一章没有正文").FontSize(12).TextColor(r.pageForeground())
		})
		return
	}
	fg := r.pageForeground()
	r.rowRects = map[int]ui.Rect{}
	r.extraRects = map[int]ui.Rect{}
	r.frameParas = map[flowParaKey]ui.Element{}
	r.frameParaRects = map[flowParaKey]ui.Rect{}
	r.frameSel = map[flowParaKey][2]int{}
	r.frameCaret = map[flowParaKey]int{}
	key := r.layoutKey(n)
	colW := r.columnWidth()
	if r.layout != nil && r.layout.key != key {
		r.layout = nil
		r.measuring = nil
	}
	if r.layout == nil {
		if n > 40 || r.kind == flowPDF {
			r.layout = newFlowLayout(key, r.estimateHeights(ch.doc.Blocks, colW), colW)
			r.measuring = nil
		} else if r.measuring == nil || r.measuring.key != key || len(r.measuring.heights) != n {
			r.measuring = &flowMeasure{key: key, heights: make([]float32, n)}
		}
	}
	if r.layout != nil && r.jump != nil {
		r.applyJump()
	}
	all := r.layout == nil
	first, last := 0, -1
	el := ui.Scroll(c).Grow(1)
	el.TrackScroll(&r.scroll).Focusable().FocusRing(false).Selectable().SelectionColor(ui.RGBA(0, 0, 0, 0)).Label("正文")
	if r.focusBody {
		r.focusBody = false
		el.Focus()
	}
	el.OnShortcut(0, ui.KeyBackspace, func() { r.deleteSelectedAnnots() })
	el.OnShortcut(0, ui.KeyDelete, func() { r.deleteSelectedAnnots() })
	el.Children(func() {
		ui.Row(c).AlignItems(ui.Start).Children(func() {
			ui.Spacer(c)
			ui.Column(c).Width(colW).Basis(colW).Children(func() {
				if all {
					ui.Box(c).Height(flowTopInset).Shrink(0)
					for i := 0; i < n; i++ {
						r.blockRow(c, ch, i, fg)
					}
					ui.Box(c).Height(flowBottomInset).Shrink(0)
					r.builtBlocks = n
					return
				}
				viewH := r.listRect.H
				if viewH <= 0 {
					viewH = 900
				}
				first, last = r.window(r.scroll.Y, viewH)
				ui.Box(c).Height(r.blockTop(first)).Shrink(0)
				for i := first; i <= last; i++ {
					r.blockRow(c, ch, i, fg)
				}
				rest := r.contentHeight() - (r.blockTop(last) + r.blockHeight(last))
				if rest > 0 {
					ui.Box(c).Height(rest).Shrink(0)
				}
				r.builtBlocks = last - first + 1
			})
			ui.Spacer(c)
		})
	})
	r.listRect = el.Bounds()
	if !all {
		r.patchMeasuredHeights(first, last)
		if x := r.opts.Extras; x != nil && x.OnViewport != nil && first <= last {
			x.OnViewport(first, last)
		}
	}
	if all {
		complete := true
		for i := 0; i < n; i++ {
			h := r.rowRects[i+1].H
			if h <= 0 {
				complete = false
				break
			}
			r.measuring.heights[i] = h
		}
		if complete {
			r.layout = newFlowLayout(key, r.measuring.heights, colW)
			r.measuring = nil
		}
	}
	r.attachInput(c, el)
	r.applyJump()
	r.bodyPointerTick(c, el)
}

func (r *flowReader) statusbar(c *ui.Context) {
	if r.status == "" {
		return
	}
	t := c.Theme()
	ui.Row(c).Height(22).Padding(0, 12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, r.status).FontSize(11).TextColor(t.TextMuted).SingleLine()
	})
}

func (r *flowReader) shortcuts(c *ui.Context) {
	c.OnShortcut(ui.Cmd, ui.KeyF, func() { r.focusSearch = true })
	c.OnShortcut(ui.Cmd, ui.KeyG, func() { r.stepHit(1) })
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyG, func() { r.stepHit(-1) })
	c.OnShortcut(0, ui.KeyEscape, r.escape)
	c.OnShortcut(ui.Cmd, ui.KeyEqual, func() { r.setFontSize(r.fontSize + 1) })
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { r.setFontSize(r.fontSize + 1) })
	c.OnShortcut(ui.Cmd, ui.KeyMinus, func() { r.setFontSize(r.fontSize - 1) })
	c.OnShortcut(ui.Cmd, ui.Key0, func() { r.setFontSize(flowFontDef) })
	c.OnShortcut(0, ui.KeyDown, func() { r.scrollByLine(1) })
	c.OnShortcut(0, ui.KeyUp, func() { r.scrollByLine(-1) })
	c.OnShortcut(0, ui.KeyPageDown, func() { r.flipPage(1) })
	c.OnShortcut(0, ui.KeyPageUp, func() { r.flipPage(-1) })
	c.OnShortcut(0, ui.KeyHome, func() { r.scroll.Y = 0 })
	c.OnShortcut(0, ui.KeyEnd, func() { r.scroll.Y = r.scroll.MaxY })
	c.OnShortcut(ui.Cmd, ui.KeyBracketLeft, r.goBack)
	c.OnShortcut(ui.Cmd, ui.KeyBracketRight, r.goForward)
	c.OnShortcut(ui.Cmd, ui.KeyC, func() {
		if r.hasSelection() {
			r.copySelection()
		}
	})
	c.OnShortcut(ui.Cmd, ui.KeyZ, r.undoAnnot)
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyZ, r.redoAnnot)
	c.OnShortcut(0, ui.KeySpace, func() {
		if r.pageMode == 1 {
			r.flipPage(1)
			return
		}
		r.flipPage(1)
	})
	if r.pageMode == 1 {
		c.OnShortcut(0, ui.KeyRight, func() { r.flipPage(1) })
		c.OnShortcut(0, ui.KeyLeft, func() { r.flipPage(-1) })
	}
}

func (r *flowReader) scrollByLine(dir int) {
	step := r.fontSize * r.lineHeight() * 3
	r.scroll.Y = clampF(r.scroll.Y+float32(dir)*step, 0, r.scroll.MaxY)
}

func (r *flowReader) escape() {
	switch {
	case r.zoomSrc != "":
		r.zoomSrc = ""
	case r.query != "" || r.focusSearch:
		r.query = ""
		r.runSearch()
	case r.tool != 0:
		r.tool = 0
	case r.hasSelection():
		r.clearSelection()
	case r.active != "":
		r.active = ""
	}
}

func (r *flowReader) imageZoom(c *ui.Context) {
	if r.zoomSrc == "" {
		return
	}
	img := r.imageFor(r.currentChapter(), r.zoomSrc, "")
	if img == nil || img.bmp == nil {
		r.zoomSrc = ""
		return
	}
	w, h := c.Size()
	maxW, maxH := w*0.86, h*0.86
	bw, bh := w, h
	if img.nativeW > 0 && img.nativeH > 0 {
		bw, bh = float32(img.nativeW), float32(img.nativeH)
	}
	if bw > maxW {
		bh = bh * maxW / bw
		bw = maxW
	}
	if bh > maxH {
		bw = bw * maxH / bh
		bh = maxH
	}
	ui.Overlay(c, func() {
		back := ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Background(ui.RGBA(0, 0, 0, 0.6)).Center()
		if back.Clicked() {
			r.zoomSrc = ""
		}
		back.Children(func() {
			panel := ui.Box(c).Width(bw + 8).Height(bh + 8).Radius(8).Background(c.Theme().Background)
			panel.Children(func() {
				ui.Image(c, img.bmp).Width(bw).Height(bh).Fit(ui.Contain)
			})
		})
	})
}

func (r *flowReader) flipPage(dir int) {
	h := float64(r.listRect.H)
	if h <= 0 {
		return
	}
	line := float64(r.fontSize) * float64(r.lineHeight())
	step := h - line
	if step < line {
		step = h
	}
	r.scroll.Y = clampF(r.scroll.Y+float32(float64(dir)*step), 0, r.scroll.MaxY)
}

func (r *flowReader) appearancePanel(c *ui.Context) {
	t := c.Theme()
	size := float64(r.fontSize)
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "字号").FontSize(12).TextColor(t.TextMuted).Width(44)
		if ui.Button(c, "A").Width(34).Height(26).FontSize(12).Font(flowSerif).Clicked() {
			r.setFontSize(r.fontSize - 1)
		}
		slider := ui.Slider(c, &size, flowFontMin, flowFontMax).Grow(1)
		if slider.Changed() {
			r.setFontSize(float32(size))
		}
		if ui.Button(c, "A").Width(34).Height(26).FontSize(17).Font(flowSerif).Clicked() {
			r.setFontSize(r.fontSize + 1)
		}
	})
	r.segment(c, "行距", []string{"紧凑", "适中", "宽松"}, r.lineMode, func(i int) {
		r.changeAppearance(func() {
			r.lineMode = i
			r.setPref(prefFlowLine, strconv.Itoa(i))
		})
	})
	r.segment(c, "页宽", []string{"窄", "适中", "宽"}, r.widthMode, func(i int) {
		r.changeAppearance(func() {
			r.widthMode = i
			r.setPref(prefFlowWidth, strconv.Itoa(i))
		})
	})
	r.segment(c, "翻页", []string{"上下滚动", "一屏一翻"}, r.pageMode, func(i int) {
		r.changeAppearance(func() {
			r.pageMode = i
			r.setPref(prefFlowMode, strconv.Itoa(i))
		})
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "对齐").FontSize(12).TextColor(t.TextMuted).Width(44)
		on := r.justify
		if ui.Toggle(c, &on, "").Label("两端对齐").Tooltip("两端对齐").Children(func() {
			ui.Text(c, "两端对齐").FontSize(12)
		}).Changed() {
			r.changeAppearance(func() {
				r.justify = on
				val := "0"
				if on {
					val = "1"
				}
				r.setPref(prefFlowJustify, val)
			})
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "主题").FontSize(12).TextColor(t.TextMuted).Width(44)
		for _, id := range r.themeChoices() {
			def, ok := r.themeDefFor(id)
			if !ok {
				continue
			}
			sw := ui.Box(c).Size(34, 26).Radius(6).Background(def.background()).Center().Focusable().Label("主题 " + def.label).Tooltip(def.label)
			if strings.EqualFold(r.themeID, id) {
				sw.Border(2, t.Accent)
			} else {
				sw.Border(1, t.Border)
			}
			sw.Children(func() {
				ui.Text(c, "A").Font(flowSerif).FontSize(13).TextColor(func() ui.Color {
					b := def.fg
					return ui.RGB(b[0], b[1], b[2])
				}())
			})
			if sw.Clicked() && !strings.EqualFold(r.themeID, id) {
				r.chooseTheme(id)
				r.marksDirty = true
			}
		}
	})
}

func (r *flowReader) themeChoices() []string {
	out := []string{"", "snow", "sepia", "dark", "black"}
	for _, ct := range r.custom {
		out = append(out, ct.ID)
	}
	return out
}

func (r *flowReader) themeDefFor(id string) (readerThemeDef, bool) {
	if def, ok := readerThemeLookup(id); ok {
		return def, true
	}
	if ct, ok := r.customTheme(id); ok {
		return customThemeDef(ct), true
	}
	return readerThemeDef{}, false
}

func (r *flowReader) segment(c *ui.Context, label string, options []string, cur int, pick func(int)) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Width(44)
		ui.ToggleGroup(c, func() {
			for i, name := range options {
				on := i == cur
				if ui.Toggle(c, &on, "").Label(name).Grow(1).Children(func() {
					ui.Text(c, name).FontSize(12)
				}).Changed() {
					pick(i)
				}
			}
		}).Grow(1).Label(label)
	})
}

func (r *flowReader) setFontSize(v float32) {
	v = clampF(v, flowFontMin, flowFontMax)
	if v == r.fontSize {
		return
	}
	r.changeAppearance(func() {
		r.fontSize = v
		r.setPref(prefFlowFont, strconv.Itoa(int(v)))
	})
}

func (r *flowReader) changeAppearance(fn func()) {
	top := r.currentPos()
	fn()
	r.rowRects = map[int]ui.Rect{}
	r.layout = nil
	r.measuring = nil
	r.jump = &flowPos{Chapter: top.Chapter, Block: top.Block, Offset: top.Offset}
	r.saveState()
}

func (r *flowReader) applyJump() {
	if r.jump == nil || r.layout == nil {
		return
	}
	if target, ok := r.jumpTarget(r.jump); ok {
		if r.scroll.MaxY > 0 && target > r.scroll.MaxY {
			target = r.scroll.MaxY
		}
		r.scroll.Y = max(0, target)
	}
	r.jump = nil
}
