package app

import (
	"math"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
)

type flowWindow struct {
	ch    int
	first int
	last  int
}

type flowBodyKey struct {
	ch      int
	missing bool
	failed  string
	empty   bool
	appRev  int
	bodyRev int
}

func (r *flowReader) view() {
	r.viewWith(true)
}

func (r *flowReader) toolbarOnlyView() {
	r.sig()
	r.toolbar()
}

func (r *flowReader) bodyOnlyView() {
	r.viewWith(false)
}

func (r *flowReader) viewWith(showToolbar bool) {
	c := ui.Current()
	r.uiMu.Lock()
	r.uiCtx = c
	r.uiMu.Unlock()
	ui.OnCleanup(func() {
		r.uiMu.Lock()
		if r.uiCtx == c {
			r.uiCtx = nil
		}
		if r.watchCtx == c {
			r.watchCtx = nil
		}
		r.uiMu.Unlock()
		r.saveState()
	})

	initTheme := ui.Untrack(func() *ui.Theme { return c.Theme() })
	r.accent = initTheme.Accent
	r.selectionColor = initTheme.Selection
	r.syncTheme(initTheme.Dark)
	r.clipboard = c.Clipboard().SetText
	c.Post(r.applyPendingFind)
	r.ensureMarks()
	r.shortcuts()

	ui.Watch(func() bool { return c.Theme().Dark }, func(dark, _ bool) {
		t := c.Theme()
		r.accent = t.Accent
		r.selectionColor = t.Selection
		r.applyThemeSignals(dark)
	})
	ui.Watch(func() bool {
		r.colorPick.init()
		return r.colorPick.openSig.Get()
	}, func(open, _ bool) {
		if !open && r.status != r.sig().status.Peek() {
			r.sig().status.Set(r.status)
		}
	})

	sg := r.sig()
	root := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background))
	root.Children(func() {
		if showToolbar {
			r.toolbar()
			ui.Divider()
		}
		if x := r.opts.Extras; x != nil && x.Strip != nil {
			x.Strip()
		}
		ui.Row().Style(s.Grow(1), s.Align(s.Stretch)).Children(func() {
			ui.Show(sg.sideOpen.Get, func() {
				r.sidebar()
				ui.Box().Style(s.Width(1), s.Background(s.Palette.Border))
			})
			r.content(root)
		})
		r.statusbar()
		r.deleteConfirm()
		r.annotColorPicker()
		r.selectionBar()
		r.translationCard()
		r.imageZoom()
	})
	ui.Watch(func() float32 {
		sg.cur.Get()
		return r.scrollState().Y()
	}, func(float32, float32) {
		r.autosave()
	})
	r.framed = true
}

func (r *flowReader) toolbar() {
	c := ui.Current()
	sg := r.sig()
	bar := c.TitleBar()
	tb := ui.Toolbar(func() {
		ui.Toggle(sg.sideOpen, "").Label(tr("侧栏")).Tooltip(tr("侧栏")).OnChange(func() {
			r.sideOpen = sg.sideOpen.Peek()
			rememberOpen(r.opts.PrefSet, prefReaderSidebar, r.sideOpen)
		}).Children(func() {
			ui.Icon(icons.Get("panel-left")).Style(s.FontSize(16))
		})
		ui.Box().Style(s.Width(1), s.Height(18), s.Background(s.Palette.Border), s.Margin(0, spaceTight))
		ui.Show(func() bool {
			sg.docRev.Get()
			return r.kind == flowEPUB && !r.encrypted
		}, func() {
			flowIconButton("chevron-left", tr("上一章")).OnClick(r.prevChapter)
			flowIconButton("chevron-right", tr("下一章")).OnClick(r.nextChapter)
		})
		ui.Show(func() bool {
			sg.navRev.Get()
			return r.canBack()
		}, func() {
			flatTextButton(tr("后退")).OnClick(r.goBack)
		})
		ui.Show(func() bool {
			sg.navRev.Get()
			return r.canForward()
		}, func() {
			flatTextButton(tr("前进")).OnClick(r.goForward)
		})
		ui.Show(func() bool {
			sg.cur.Get()
			sg.docRev.Get()
			return r.chapterName() != ""
		}, func() {
			ui.Text(func() string {
				sg.cur.Get()
				sg.docRev.Get()
				return r.chapterName()
			}).Style(s.FontSize(12), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		})
		ui.Show(func() bool {
			sg.cur.Get()
			sg.docRev.Get()
			sg.lensRev.Get()
			r.scrollState().Y()
			return r.progressText() != ""
		}, func() {
			ui.Text(func() string {
				sg.cur.Get()
				sg.docRev.Get()
				sg.lensRev.Get()
				r.scrollState().Y()
				return r.progressText()
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
		ui.Spacer()
		r.annotTools()
		ui.Spacer()
		if x := r.opts.Extras; x != nil && x.Toolbar != nil {
			x.Toolbar()
		}
		var aa ui.Element
		ui.Button("").Label(tr("外观")).Tooltip(tr("外观")).Style(
			s.Padding(spaceHair, spaceGroup), s.Gap(0),
			s.Dynamic(func() s.Attr {
				if sg.appearance.Get() {
					return s.Background(s.Palette.SurfaceHover)
				}
				return s.Attr{}
			}),
			hoverFade(s.Background(s.Palette.SurfaceHover)),
		).OnClick(func() {
			next := !sg.appearance.Peek()
			r.appearance = next
			sg.appearance.Set(next)
		}).Ref(&aa).Children(func() {
			ui.Text("A").Style(s.FontSize(15), s.Font(flowSerif))
			ui.Text("a").Style(s.FontSize(11), s.Font(flowSerif))
		})
		marginPopoverBase(aa, sg.appearance, func(panel ui.Element) {
			panel.Style(
				s.Width(276), s.Margin(spaceGroup, 0, 0, 0), s.Padding(spacePair), s.Gap(spacePair),
				s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Radius(10), s.Shadow(s.BoxShadow{Y: 10, Blur: 30, Color: s.RGBA(0, 0, 0, 0.18)}),
			)
			panel.Children(r.appearancePanel)
		})
		r.findBar()
		r.findOptions()
	})
	tb.Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Height(max(b.Height, 44)), s.Padding(0, b.Right+spaceGroup, 0, b.Left+spaceGroup))
	})).DragWindow().Label(tr("阅读器工具栏"))
}

func (r *flowReader) annotTools() {
	sg := r.sig()
	ui.ToggleGroup(func() {
		for _, tool := range []struct {
			id   int
			icon string
			name string
		}{
			{toolHighlight, "highlighter", "高亮"},
			{toolUnderline, "underline", "下划线"},
			{toolNote, "sticky-note", "便签"},
		} {
			tool := tool
			name := tr(tool.name)
			on := ui.NewSignal(r.tool == tool.id)
			ui.Watch(sg.tool.Get, func(cur, _ int) {
				on.Set(cur == tool.id)
			})
			ui.Toggle(on, "").Label(name).Tooltip(name).OnChange(func() {
				r.pickTool(tool.id, on.Peek())
				on.Set(r.tool == tool.id)
			}).Children(func() {
				ui.Icon(icons.Get(tool.icon)).Style(s.FontSize(16))
			})
		}
	}).Label(tr("批注工具"))
	ui.Row().Style(s.Gap(spaceTight), s.Padding(0, spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Dynamic(func() {
			pen := sg.pen.Get()
			pick := func(hex string) {
				r.pickPen(hex)
				sg.pen.Set(r.pen)
				if a, ok := r.annotByKey(r.active); ok {
					r.setAnnotColor(a.Key, hex)
				}
			}
			if r.kind == flowPDF {
				annotCurrentColorButton(r.annotColors(), pen, tr("当前颜色"), r.opts.EditColors, pick)
				return
			}
			annotColorDots(r.annotColors(), pen, 14, tr("颜色"), true, r.opts.EditColors, pick)
		})
	})
}

func flatTextButton(label string) ui.Element {
	return ui.ButtonBase().Style(
		s.Padding(spaceTight, spaceGroup), s.Radius(5),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(label).Tooltip(label).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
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

func (r *flowReader) sidebar() {
	sg := r.sig()
	ui.Column().Style(s.Width(260), s.Basis(260), s.Height(s.Fill), s.Background(s.Palette.Surface)).Children(func() {
		ui.Row().Style(s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.ToggleGroup(func() {
				for i, tab := range []struct{ icon, name string }{{"list-tree", "目录"}, {"highlighter", "批注"}} {
					i, tab := i, tab
					name := tr(tab.name)
					on := ui.NewSignal(r.sideTab == i)
					ui.Watch(sg.sideTab.Get, func(cur, _ int) {
						on.Set(cur == i)
					})
					ui.Toggle(on, "").Label(name).Tooltip(name).OnChange(func() {
						r.setSideTab(i)
						on.Set(true)
					}).Children(func() {
						ui.Icon(icons.Get(tab.icon)).Style(s.FontSize(15))
					})
				}
			}).Label(tr("侧栏视图"))
			ui.Show(func() bool { return sg.sideTab.Get() == 1 }, func() {
				qEl := ui.SearchField(sg.annotQ).Placeholder(tr("搜索批注")).Style(s.Grow(1)).Label(tr("搜索批注"))
				if r.opts.App != nil {
					r.opts.App.trackReaderTextInput(qEl)
				}
			}, func() {
				qEl := ui.SearchField(sg.tocQ).Placeholder(tr("搜索目录")).Style(s.Grow(1)).Label(tr("搜索目录"))
				if r.opts.App != nil {
					r.opts.App.trackReaderTextInput(qEl)
				}
			})
		})
		ui.Divider()
		if r.opts.App != nil {
			t := ui.Untrack(func() *ui.Theme { return ui.Current().Theme() })
			r.opts.App.readerHeatFlow(t, r)
		}
		ui.Show(func() bool { return sg.sideTab.Get() == 1 }, func() {
			r.flowAnnotFilterBar()
		})
		ui.ScrollView().Focusable().TabStop(false).FocusRing(false).Ref(&r.sideEl).Style(s.Grow(1), s.Padding(spaceGroup), s.Gap(spaceGroup)).Children(func() {
			ui.Show(func() bool { return sg.sideTab.Get() == 1 }, r.annotList, r.tocList)
		}).OnKey(func(k ui.KeyEvent) bool {
			if r.sideTab != 1 || !flowDeleteKey(k) {
				return false
			}
			r.deleteSelectedAnnots()
			return true
		})
	})
}

func (r *flowReader) content(root ui.Element) {
	sg := r.sig()
	ui.Column().Style(
		s.Grow(1), s.Shrink(1), s.Width(s.Fill), s.Height(s.Fill),
		s.Dynamic(func() s.Attr {
			sg.themeID.Get()
			sg.themeDark.Get()
			return s.Background(r.pageBackground())
		}),
	).Children(func() {
		if r.kind == flowSnapshot {
			r.snapshotBanner()
		}
		ui.Show(func() bool {
			sg.docRev.Get()
			return r.failure != nil
		}, r.failureNotice, func() {
			ui.Show(func() bool {
				sg.docRev.Get()
				return r.encrypted
			}, r.encryptedNotice, func() {
				r.body(root)
			})
		})
	})
}

func (r *flowReader) snapshotBanner() {
	ui.Row().Style(
		s.Height(36), s.Padding(0, spaceGroup, 0, spacePair), s.Gap(spaceGroup), s.Align(s.Center),
		s.Background(s.Palette.Surface), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Icon(icons.Get("globe")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Grow(1), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			message := tr("这里只留了正文，排版和原网页不一样")
			if r.fallbackAll {
				message = tr("没找到正文，显示的是全部内容")
			}
			ui.Text(message).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.Text))
			if meta := r.sourceMeta(); meta != "" {
				ui.Text(meta).Style(s.FontSize(11), s.SingleLine(true), s.Shrink(1), s.TextColor(s.Palette.TextMuted))
			}
		})
		ui.Button(tr("用浏览器看原样")).OnClick(func() {
			if r.opts.External != nil {
				r.opts.External()
			}
		})
	})
}

func (r *flowReader) failureNotice() {
	sg := r.sig()
	ui.Dynamic(func() {
		sg.docRev.Get()
		f := r.failure
		if f == nil {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(spaceGroup)).Children(func() {
			ui.Icon(icons.Get("circle-alert")).Style(s.FontSize(26), s.TextColor(s.Palette.TextMuted))
			ui.Text(f.Title).Style(s.FontSize(14))
			if f.Detail != "" {
				ui.Text(f.Detail).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(3), s.Ellipsis("…"))
			}
			ui.Row().Style(s.Gap(spaceGroup)).Children(func() {
				ui.Button(tr("用系统默认应用打开")).OnClick(func() {
					if r.opts.External != nil {
						r.opts.External()
					}
				})
				if r.opts.Reveal != nil {
					ui.Button(revealLabel()).OnClick(func() {
						r.opts.Reveal()
					})
				}
			})
		})
	})
}

func (r *flowReader) encryptedNotice() {
	title, author := r.bookTitleAuthor()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(spaceGroup)).Children(func() {
		ui.Icon(icons.Get("lock")).Style(s.FontSize(28), s.TextColor(s.Palette.TextMuted))
		if title != "" {
			ui.Text(title).Style(s.FontSize(15), s.SingleLine(true))
		}
		if author != "" {
			ui.Text(author).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		}
		ui.Text(tr("这本书有版权保护，打不开")).Style(s.FontSize(13))
		ui.Text(tr("可以试试用系统里的阅读应用打开")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Button(tr("用系统默认应用打开")).OnClick(func() {
			if r.opts.External != nil {
				r.opts.External()
			}
		})
	})
}

func (r *flowReader) body(root ui.Element) {
	c := ui.Current()
	sg := r.sig()
	appRev := ui.NewMemo(func() int {
		sg.fontSize.Get()
		sg.lineMode.Get()
		sg.widthMode.Get()
		sg.justify.Get()
		return int(r.fontSize*100) ^ (r.lineMode << 12) ^ (r.widthMode << 16) ^ (boolInt(r.justify) << 20)
	})
	bodyKey := ui.NewMemo(func() flowBodyKey {
		chIdx := sg.cur.Get()
		sg.docRev.Get()
		ar := appRev.Get()
		br := sg.bodyRev.Get()
		ch := r.currentChapter()
		if ch == nil {
			return flowBodyKey{ch: chIdx, missing: true, appRev: ar, bodyRev: br}
		}
		if ch.failed != "" {
			return flowBodyKey{ch: chIdx, failed: ch.failed, appRev: ar, bodyRev: br}
		}
		if ch.doc == nil || len(ch.doc.Blocks) == 0 {
			return flowBodyKey{ch: chIdx, empty: true, appRev: ar, bodyRev: br}
		}
		return flowBodyKey{ch: chIdx, appRev: ar, bodyRev: br}
	})

	ui.DynamicOn(bodyKey.Get, func(bk flowBodyKey) {
		if bk.missing {
			ui.Text(tr("这一章打不开")).Style(s.FontSize(12), s.Dynamic(func() s.Attr {
				sg.themeID.Get()
				sg.themeDark.Get()
				return s.TextColor(r.pageForeground())
			}))
			return
		}
		if bk.failed != "" {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(tr("这一章读不出来")).Style(s.FontSize(13))
				ui.Text(bk.failed).Style(s.FontSize(11), s.Dynamic(func() s.Attr {
					sg.themeID.Get()
					sg.themeDark.Get()
					return s.TextColor(r.pageForeground())
				}))
			})
			return
		}
		if bk.empty {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(tr("这一章没有正文")).Style(s.FontSize(12), s.Dynamic(func() s.Attr {
					sg.themeID.Get()
					sg.themeDark.Get()
					return s.TextColor(r.pageForeground())
				}))
			})
			return
		}
		ch := r.currentChapter()
		if ch == nil || ch.doc == nil || len(ch.doc.Blocks) == 0 {
			return
		}
		n := len(ch.doc.Blocks)
		r.rowRects = map[int]ui.Rect{}
		r.rowEls = map[int]ui.Element{}
		r.extraEls = map[int]ui.Element{}
		r.extraRects = map[int]ui.Rect{}
		r.frameParas = map[flowParaKey]ui.Element{}
		r.paraKeyByID = map[uint64]flowParaKey{}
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

		el := ui.ScrollView().Style(s.Grow(1), s.SelectionColor(s.Transparent)).
			TrackScroll(r.scrollState()).Focusable().FocusRing(false).Selectable().Label(tr("正文"))
		r.listEl = el
		if r.focusBody {
			r.focusBody = false
			el.AutoFocus(ui.FocusOptions{PreventScroll: true})
		}
		el.OnKey(func(k ui.KeyEvent) bool {
			if !flowDeleteKey(k) {
				return false
			}
			r.deleteSelectedAnnots()
			return true
		})
		r.attachBodySelection(root, el)

		all := r.layout == nil
		var curFirst, curLast int
		el.Children(func() {
			ui.Row().Style(s.Align(s.Start)).Children(func() {
				ui.Spacer()
				ui.Column().Style(s.Width(colW), s.Basis(colW)).Children(func() {
					if all {
						curFirst, curLast = 0, n-1
						ui.Box().Style(s.Height(flowTopInset), s.NoShrink(true))
						for i := 0; i < n; i++ {
							r.blockRow(ch, i)
						}
						ui.Box().Style(s.Height(flowBottomInset), s.NoShrink(true))
						r.builtBlocks = n
						return
					}
					winSize := c.Size()
					winMemo := ui.NewMemo(func() flowWindow {
						sg.layoutRev.Get()
						y := r.scrollState().Y()
						viewH := r.listRect.H
						if viewH <= 0 {
							viewH = winSize.Get().Height
						}
						if viewH <= 0 {
							viewH = 900
						}
						f, l := r.window(y, viewH)
						return flowWindow{ch: bk.ch, first: f, last: l}
					})
					visibleBlocks := ui.NewMemoFunc(func() []int {
						w := winMemo.Get()
						curFirst, curLast = w.first, w.last
						if w.last < w.first {
							return nil
						}
						out := make([]int, 0, w.last-w.first+1)
						for i := w.first; i <= w.last; i++ {
							out = append(out, i)
						}
						return out
					}, slices.Equal)
					ui.Watch(winMemo.Get, func(w, _ flowWindow) {
						curFirst, curLast = w.first, w.last
						if w.last >= w.first {
							r.builtBlocks = w.last - w.first + 1
						} else {
							r.builtBlocks = 0
						}
						if x := r.opts.Extras; x != nil && x.OnViewport != nil && w.first <= w.last {
							x.OnViewport(w.first, w.last)
						}
					})
					ui.Box().Style(s.Dynamic(func() s.Attr {
						sg.layoutRev.Get()
						w := winMemo.Get()
						return s.Height(s.Px(r.blockTop(w.first)))
					}), s.NoShrink(true))
					ui.For(visibleBlocks, func(i int) flowBlockKey {
						return flowBlockKey{ch: bk.ch, i: i}
					}, func(i int) {
						r.blockRow(ch, i)
					})
					ui.Box().Style(s.Dynamic(func() s.Attr {
						sg.layoutRev.Get()
						w := winMemo.Get()
						rest := r.contentHeight() - (r.blockTop(w.last) + r.blockHeight(w.last))
						if rest < 0 {
							rest = 0
						}
						return s.Height(s.Px(rest))
					}), s.NoShrink(true))
				})
				ui.Spacer()
			})
		})

		el.DrawOver(func(_ *ui.Painter, rect ui.Rect) {
			r.listRect = rect
			for idx, rowEl := range r.rowEls {
				r.rowRects[idx+1] = rowEl.Bounds()
			}
			for idx, exEl := range r.extraEls {
				r.extraRects[idx] = exEl.Bounds()
			}
			for pk, pEl := range r.frameParas {
				pb := pEl.Bounds()
				r.frameParaRects[pk] = pb
				if pk.Cell == 0 {
					r.paraRects[pk.Block] = pb
				}
			}
			if r.layout == nil && r.measuring != nil {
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
					heights := append([]float32(nil), r.measuring.heights...)
					r.layout = newFlowLayout(key, heights, colW)
					r.measuring = nil
					r.postUI(func() {
						bumpRev(sg.layoutRev)
					})
					return
				}
			}
			if r.layout != nil {
				r.patchMeasuredHeights(curFirst, curLast)
				if r.jump != nil {
					r.postUI(func() { r.applyJump() })
				}
			}
		})
	})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (r *flowReader) statusbar() {
	sg := r.sig()
	ui.Show(func() bool { return sg.status.Get() != "" }, func() {
		ui.Row().Style(s.Height(22), s.Padding(0, spacePair), s.Align(s.Center)).Children(func() {
			ui.Text(sg.status).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
		})
	})
}

func (r *flowReader) shortcuts() {
	sg := r.sig()
	ui.Shortcut(ui.Cmd, ui.KeyF, func() {
		r.focusSearch = true
		sg.focusSearch.Set(true)
		if r.searchEl != nil {
			r.searchEl.Focus()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyG, func() { r.stepHit(1) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyG, func() { r.stepHit(-1) })
	ui.Shortcut(0, ui.KeyEscape, r.escape)
	ui.Shortcut(ui.Cmd, ui.KeyEqual, func() { r.setFontSize(r.fontSize + 1) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { r.setFontSize(r.fontSize + 1) })
	ui.Shortcut(ui.Cmd, ui.KeyMinus, func() { r.setFontSize(r.fontSize - 1) })
	ui.Shortcut(ui.Cmd, ui.Key0, func() { r.setFontSize(flowFontDef) })
	ui.Shortcut(0, ui.KeyDown, func() { r.scrollByLine(1) })
	ui.Shortcut(0, ui.KeyUp, func() { r.scrollByLine(-1) })
	ui.Shortcut(0, ui.KeyPageDown, func() { r.flipPage(1) })
	ui.Shortcut(0, ui.KeyPageUp, func() { r.flipPage(-1) })
	ui.Shortcut(0, ui.KeyHome, func() { r.scrollState().ScrollTo(0, 0) })
	ui.Shortcut(0, ui.KeyEnd, func() { r.scrollState().ScrollTo(0, math.MaxFloat32) })
	ui.Shortcut(ui.Cmd, ui.KeyBracketLeft, r.goBack)
	ui.Shortcut(ui.Cmd, ui.KeyBracketRight, r.goForward)
	ui.Shortcut(ui.Cmd, ui.KeyC, func() {
		if r.hasSelection() {
			r.copySelection()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyZ, r.undoAnnot)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyZ, r.redoAnnot)
	ui.Shortcut(0, ui.KeySpace, func() { r.flipPage(1) })
	ui.Show(func() bool { return sg.pageMode.Get() == 1 }, func() {
		ui.Shortcut(0, ui.KeyRight, func() { r.flipPage(1) })
		ui.Shortcut(0, ui.KeyLeft, func() { r.flipPage(-1) })
	})
}

func (r *flowReader) scrollByLine(dir int) {
	step := r.fontSize * r.lineHeight() * 3
	target := flowClampF(r.scrollY()+float32(dir)*step, 0, r.scrollMaxY())
	r.scrollState().ScrollTo(0, target)
}

func (r *flowReader) escape() {
	switch {
	case r.zoomSrc != "":
		r.closeImageZoom()
	case r.query != "" || r.focusSearch:
		r.query = ""
		r.focusSearch = false
		r.sig().focusSearch.Set(false)
		r.runSearch()
	case r.tool != 0:
		r.setTool(0)
	case r.hasSelection():
		r.clearSelection()
	case r.active != "":
		r.setActive("")
	}
}

func (r *flowReader) imageZoom() {
	c := ui.Current()
	sg := r.sig()
	size := c.Size()
	ui.Watch(sg.zoomOpen.Get, func(open, _ bool) {
		if !open && r.zoomSrc != "" {
			r.zoomSrc = ""
			sg.zoomSrc.Set("")
		}
	})
	marginDialog(sg.zoomOpen, 0.6, func(back, panel ui.Element) {
		back.Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center))
		src := sg.zoomSrc.Peek()
		img := r.imageFor(r.currentChapter(), src, "")
		if img == nil || img.bmp == nil {
			r.postUI(r.closeImageZoom)
			return
		}
		panel.Style(
			s.Radius(8), s.Background(s.Palette.Background),
			s.Align(s.Center), s.Justify(s.Center),
			s.Dynamic(func() s.Attr {
				sz := size.Get()
				maxW, maxH := sz.Width*0.86, sz.Height*0.86
				bw, bh := sz.Width, sz.Height
				if img.nativeW > 0 && img.nativeH > 0 {
					bw, bh = float32(img.nativeW), float32(img.nativeH)
				}
				if bw > maxW && bw > 0 {
					bh = bh * maxW / bw
					bw = maxW
				}
				if bh > maxH && bh > 0 {
					bw = bw * maxH / bh
					bh = maxH
				}
				return s.Of(s.Width(bw+8), s.Height(bh+8))
			}),
		)
		panel.Children(func() {
			ui.Image(img.bmp).Fit(ui.Contain).Style(s.Dynamic(func() s.Attr {
				sz := size.Get()
				maxW, maxH := sz.Width*0.86, sz.Height*0.86
				bw, bh := sz.Width, sz.Height
				if img.nativeW > 0 && img.nativeH > 0 {
					bw, bh = float32(img.nativeW), float32(img.nativeH)
				}
				if bw > maxW && bw > 0 {
					bh = bh * maxW / bw
					bw = maxW
				}
				if bh > maxH && bh > 0 {
					bw = bw * maxH / bh
					bh = maxH
				}
				return s.Of(s.Width(bw), s.Height(bh))
			}))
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
	target := flowClampF(r.scrollY()+float32(float64(dir)*step), 0, r.scrollMaxY())
	r.scrollState().ScrollTo(0, target)
}

func (r *flowReader) appearancePanel() {
	sg := r.sig()
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(tr("字号")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(44))
		ui.Button("A-").Label(tr("缩小字号")).Tooltip(tr("缩小字号")).Style(s.Width(34), s.Height(26), s.FontSize(12), s.Font(flowSerif)).OnClick(func() {
			r.setFontSize(r.fontSize - 1)
		})
		ui.Slider(sg.fontSize, flowFontMin, flowFontMax).Style(s.Grow(1)).OnChange(func() {
			r.setFontSize(float32(sg.fontSize.Peek()))
		})
		ui.Button("A+").Label(tr("增大字号")).Tooltip(tr("增大字号")).Style(s.Width(34), s.Height(26), s.FontSize(17), s.Font(flowSerif)).OnClick(func() {
			r.setFontSize(r.fontSize + 1)
		})
	})
	r.segment(tr("行距"), []string{tr("紧凑"), tr("适中"), tr("宽松")}, sg.lineMode, func(i int) {
		r.changeAppearance(func() {
			r.lineMode = i
			r.setPref(prefFlowLine, strconv.Itoa(i))
		})
	})
	r.segment(tr("页宽"), []string{tr("窄"), tr("适中"), tr("宽")}, sg.widthMode, func(i int) {
		r.changeAppearance(func() {
			r.widthMode = i
			r.setPref(prefFlowWidth, strconv.Itoa(i))
		})
	})
	r.segment(tr("翻页"), []string{tr("上下滚动"), tr("一屏一翻")}, sg.pageMode, func(i int) {
		r.changeAppearance(func() {
			r.pageMode = i
			r.setPref(prefFlowMode, strconv.Itoa(i))
		})
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(tr("对齐")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(44))
		ui.Toggle(sg.justify, "").Label(tr("两端对齐")).Tooltip(tr("两端对齐")).OnChange(func() {
			on := sg.justify.Peek()
			r.changeAppearance(func() {
				r.justify = on
				val := "0"
				if on {
					val = "1"
				}
				r.setPref(prefFlowJustify, val)
			})
		}).Children(func() {
			ui.Text(tr("两端对齐")).Style(s.FontSize(12))
		})
	})
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(tr("主题")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(44))
		for _, id := range r.themeChoices() {
			id := id
			def, ok := r.themeDefFor(id)
			if !ok {
				continue
			}
			b := def.fg
			fg := s.RGB(b[0], b[1], b[2])
			themeLabel := tr(def.label)
			ui.Box().Style(
				s.Width(34), s.Height(26), s.Radius(6),
				s.Background(def.background()),
				s.Align(s.Center), s.Justify(s.Center),
				s.Dynamic(func() s.Attr {
					if strings.EqualFold(sg.themeID.Get(), id) {
						return s.Of(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
					}
					return s.Of(s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				}),
			).Focusable().Label(tr("主题") + " " + themeLabel).Tooltip(themeLabel).OnClick(func() {
				if !strings.EqualFold(r.themeID, id) {
					r.chooseTheme(id)
					r.marksDirty = true
					r.ensureMarks()
					bumpRev(sg.docRev)
				}
			}).Children(func() {
				ui.Text("A").Style(s.Font(flowSerif), s.FontSize(13), s.TextColor(fg))
			})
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

func (r *flowReader) themeDefFor(id string) (flowThemeDef, bool) {
	if def, ok := flowThemeLookup(id); ok {
		return def, true
	}
	if ct, ok := r.customTheme(id); ok {
		return flowCustomThemeDef(ct), true
	}
	return flowThemeDef{}, false
}

func (r *flowReader) segment(label string, options []string, cur *ui.Signal[int], pick func(int)) {
	ui.Row().Style(s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(44))
		ui.ToggleGroup(func() {
			for i, name := range options {
				i, name := i, name
				on := ui.NewSignal(cur.Peek() == i)
				ui.Watch(cur.Get, func(v, _ int) {
					on.Set(v == i)
				})
				ui.Toggle(on, "").Label(name).Style(s.Grow(1)).OnChange(func() {
					pick(i)
					on.Set(cur.Peek() == i)
				}).Children(func() {
					ui.Text(name).Style(s.FontSize(12))
				})
			}
		}).Style(s.Grow(1)).Label(label)
	})
}

func (r *flowReader) setFontSize(v float32) {
	v = flowClampF(v, flowFontMin, flowFontMax)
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
	if r.jump != nil {
		top = *r.jump
	}
	fn()
	r.rowRects = map[int]ui.Rect{}
	r.rowEls = map[int]ui.Element{}
	r.extraEls = map[int]ui.Element{}
	r.extraRects = map[int]ui.Rect{}
	r.layout = nil
	r.measuring = nil
	r.justifyCache = nil
	r.jump = &flowPos{Chapter: top.Chapter, Block: top.Block, Offset: top.Offset}
	if r.sigs != nil {
		r.sigs.fontSize.Set(float64(r.fontSize))
		r.sigs.lineMode.Set(r.lineMode)
		r.sigs.widthMode.Set(r.widthMode)
		r.sigs.pageMode.Set(r.pageMode)
		r.sigs.justify.Set(r.justify)
		bumpRev(r.sigs.bodyRev)
		bumpRev(r.sigs.docRev)
		bumpRev(r.sigs.layoutRev)
	}
	r.saveState()
}

func (r *flowReader) applyJump() {
	if r.jump == nil || r.layout == nil {
		return
	}
	if target, ok := r.jumpTarget(r.jump); ok {
		maxY := r.scrollMaxY()
		if maxY > 0 && target > maxY {
			target = maxY
		}
		r.scrollState().ScrollTo(0, max(0, target))
	}
	r.jump = nil
}
