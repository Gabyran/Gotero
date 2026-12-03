package app

import (
	"fmt"
	"slices"
	"strings"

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

func (r *nativeReader) sidebar(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Width(260).Basis(260).Fill().Background(t.Surface).Children(func() {
		ui.Row(c).Padding(8, 10).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.ToggleGroup(c, func() {
				for i, tab := range []struct{ icon, name string }{{"list-tree", "目录"}, {"layout-grid", "缩略图"}, {"highlighter", "批注"}} {
					on := r.sideTab == i
					name := tr(tab.name)
					if ui.Toggle(c, &on, "").Label(name).Tooltip(name).Children(func() {
						ui.Icon(c, icons.Get(tab.icon)).FontSize(15)
					}).Changed() {
						r.sideTab = i
					}
				}
			}).Label(tr("侧栏视图"))
			if r.sideTab == 2 {
				ui.SearchField(c, &r.annotQ).Grow(1).Placeholder(tr("搜索批注")).Label(tr("搜索批注"))
			}
			if r.sideTab == 0 {
				ui.SearchField(c, &r.outlineQ).Grow(1).Placeholder(tr("搜索大纲")).Label(tr("搜索大纲"))
				if !r.opts.ReadOnly {
					if flatIcon(c, "pencil", tr("编辑目录")).Clicked() {
						r.openOutlineEdit(0)
					}
				}
			}
		})
		ui.Divider(c)
		if r.opts.App != nil {
			r.opts.App.readerHeatPDF(c, t, r)
		}
		switch r.sideTab {
		case 1:
			r.thumbs(c)
		case 2:
			ui.Scroll(c).Grow(1).Padding(8).Gap(8).Children(func() { r.annotList(c) }).
				OnShortcut(ui.Cmd, ui.KeyA, r.selectAllAnnots)
			r.annotFilterBar(c)
		default:
			ui.Scroll(c).Grow(1).Padding(6).Gap(1).Children(func() { r.outlineList(c) })
		}
	})
}

func (r *nativeReader) thumbs(c *ui.Context) {
	t := c.Theme()
	if r.layout == nil {
		r.relayout(r.viewW)
	}
	if r.layout == nil {
		return
	}
	cur, rowEnd := r.currentPage(), r.currentPage()
	if r.layout != nil && r.scrollMode != nreader.ScrollHorizontal {
		cur, rowEnd = r.layout.RowRange(cur)
	}
	ui.List(c, &r.thumbList, r.pages, func(i int) {
		if r.layout == nil || i < 0 || i >= len(r.layout.Pages) {
			return
		}
		want := r.thumbRequest(i)
		r.thumbKeys = append(r.thumbKeys, want.Key())
		if r.bmps[want.Key()] == nil {
			r.wants = append(r.wants, want)
		}
		box := r.layout.Pages[i]
		h := 150 * box.H / box.W
		label := fmt.Sprint(i + 1)
		if i < len(r.labels) {
			label = r.labels[i]
		}
		cell := ui.Box(c).Height(h + 26).Focusable().Label(tr("缩略图 ") + label)
		cell.PopoverMenu(func(m *ui.Menu) { r.thumbPageMenu(m, i) })
		cell.Draw(func(p *ui.Painter, rect ui.Rect) {
			dst := ui.Rect{X: rect.X + (rect.W-150)/2, Y: rect.Y + 6, W: 150, H: h}
			p.Fill(dst, ui.RGBA(255, 255, 255, 1), 2)
			r.drawTile(p, want.Key(), dst)
			switch {
			case r.thumbSel.Has(i) || i >= cur && i <= rowEnd:
				p.Stroke(ui.Rect{X: dst.X - 3, Y: dst.Y - 3, W: dst.W + 6, H: dst.H + 6}, t.Accent, 4, 2.5)
			default:
				p.Stroke(dst, ui.RGBA(0, 0, 0, 0.15), 2, 1)
			}
			p.Text(rect.X+rect.W/2-float32(len(label))*3, dst.Y+h+5, label, 11, t.TextMuted)
		})
		if cell.Clicked() {
			r.thumbClick(i, cell.ClickModifiers())
		}
	}).Grow(1).Label(tr("缩略图"))
}

func (r *nativeReader) annotList(c *ui.Context) {
	t := c.Theme()
	if len(r.annots) == 0 {
		ui.Text(c, tr("还没有批注")).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, tr("选一个批注工具，或者拖选文字后点高亮")).FontSize(11).TextColor(t.TextMuted)
		return
	}
	if r.commentKey != "" && r.commentKey != r.active {
		r.commentFocus = false
		r.commitComment()
		r.commentKey = ""
	}
	r.fillTexts()
	r.ensureGroups()
	r.pruneAnnotSel()
	palette := r.annotColors()
	shown := 0
	for _, g := range r.groups {
		a, ok := r.annotationByKey(g.key)
		if !ok || !r.groupMatches(g) {
			continue
		}
		text := r.groupText(g)
		shown++
		col := ui.Hex(annotColorHexOf(palette, a.Color))
		card := ui.Column(c).Radius(8).Border(1, t.Border).Background(t.Background).Focusable().Label(tr("批注 ") + a.Key)
		if r.annotSel.has(a.Key) || a.Key == r.active {
			card.Border(2, t.Accent)
		}
		card.PopoverMenu(func(m *ui.Menu) { r.annotCardMenu(m, a) })
		card.Children(func() {
			ui.Row(c).Padding(4, 8).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Get(annotIcon(a.Type))).FontSize(14).TextColor(col)
				ui.Text(c, r.groupPageText(g)).FontSize(11).TextColor(t.TextMuted)
				ui.Spacer(c)
				if r.opts.Notes != nil && r.groupWritable(g) && flatIcon(c, "notebook-pen", tr("添加至笔记")).Clicked() {
					r.addToNote(g.keys...)
				}
				if flatIcon(c, "quote", tr("复制引用")).Clicked() {
					c.WriteClipboard(r.quoteGroup(a.Key))
					r.status = tr("已复制引用")
				}
				if a.Type == nreader.TypeText && r.editable(a) {
					if flatIcon(c, "minus", tr("减小字号")).Clicked() {
						r.setTextFontSize(a.Key, textFontSizeStep(textFontSize(a), -1))
					}
					if flatIcon(c, "plus", tr("增大字号")).Clicked() {
						r.setTextFontSize(a.Key, textFontSizeStep(textFontSize(a), 1))
					}
				}
				if flatIcon(c, "x", tr("删除批注")).Clicked() {
					r.deleteAnnots(g.keys)
				}
			})
			if text == "" && a.Comment == "" && len(a.Tags) == 0 && a.Key != r.active && a.Type != nreader.TypeImage && a.Type != nreader.TypeInk && a.Type != nreader.TypeText {
				return
			}
			ui.Divider(c)
			ui.Column(c).Padding(8, 10).Gap(6).Children(func() {
				if r.annotMenu.textKey == a.Key {
					r.annotTextEditor(c)
				} else {
					switch {
					case text != "":
						ui.Row(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
							ui.Box(c).Width(3).Radius(1.5).Background(col)
							ui.Text(c, clipText(text, 320)).FontSize(12).Grow(1)
						})
					case a.Type == nreader.TypeImage:
						r.imageThumbCard(c, a)
					case a.Type == nreader.TypeInk:
						ui.Text(c, tr("[墨迹]")).FontSize(12).TextColor(t.TextMuted)
					}
				}
				if r.editable(a) {
					if r.commentKey != a.Key {
						r.commentKey, r.commentDraft = a.Key, a.Comment
					}
					field := ui.TextInput(c, &r.commentDraft).Grow(1).Placeholder(tr("添加评论…")).Label(tr("批注评论"))
					if field.Submitted() {
						r.commitComment()
					}
					if field.Focused() {
						r.commentFocus = true
					} else if r.commentFocus {
						r.commentFocus = false
						r.commitComment()
					}
				} else if a.Comment != "" {
					ui.Text(c, clipText(a.Comment, 320)).FontSize(12).TextColor(t.Text)
				}
				r.tagRow(c, a)
				r.cardColors(c, a, palette)
			})
		})
		if r.opts.Notes != nil && !a.External {
			card.Drag(annotDrag{key: a.Key})
		}
		if card.Clicked() {
			r.selectAnnotCard(a, card.ClickModifiers())
		}
	}
	if shown == 0 && r.annotFiltering() {
		ui.Text(c, tr("没有符合筛选条件的批注")).FontSize(12).TextColor(t.TextMuted)
	}
}

func (r *nativeReader) tagRow(c *ui.Context, a nreader.Annotation) {
	t := c.Theme()
	editing := r.editable(a)
	if editing && r.tagKey != a.Key {
		r.tagKey, r.tagDraft = a.Key, ""
	}
	if len(a.Tags) > 0 {
		ui.Row(c).Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
			for _, tag := range a.Tags {
				chip := ui.Row(c).Padding(1, 5).Gap(3).Radius(4).Background(t.SurfaceHover).AlignItems(ui.Center)
				chip.Children(func() {
					ui.Icon(c, icons.Get("tag")).FontSize(9).TextColor(t.TextMuted)
					ui.Text(c, tag).FontSize(11).TextColor(t.TextMuted).SingleLine()
					if !editing {
						return
					}
					rm := ui.ButtonBase(c).Padding(0).Size(12, 12).Radius(6).Label(tr("移除标签 ") + tag).Tooltip(tr("移除标签 ") + tag)
					if rm.Hovered() {
						rm.Background(t.SurfacePressed)
					}
					rm.Children(func() {
						ui.Icon(c, icons.Get("x")).FontSize(8).TextColor(t.TextMuted)
					})
					if rm.Clicked() {
						r.removeTag(a.Key, tag)
					}
				})
			}
		})
	}
	if !editing {
		return
	}
	ui.Row(c).Children(func() {
		field := ui.TextInput(c, &r.tagDraft).Grow(1).FontSize(11).Placeholder(tr("添加标签")).Label(tr("添加标签"))
		if field.Submitted() {
			r.addTag(a.Key, r.tagDraft)
		}
	})
}

func (r *nativeReader) removeTag(key, tag string) {
	a, ok := r.annotationByKey(key)
	if !ok {
		return
	}
	out := make([]string, 0, len(a.Tags))
	for _, current := range a.Tags {
		if current != tag {
			out = append(out, current)
		}
	}
	r.setTags(key, out)
}

func (r *nativeReader) addTag(key, tag string) {
	a, ok := r.annotationByKey(key)
	if !ok {
		return
	}
	r.tagDraft = ""
	tag = strings.TrimSpace(tag)
	if tag == "" || slices.Contains(a.Tags, tag) {
		return
	}
	r.setTags(key, append(append([]string{}, a.Tags...), tag))
}

func (r *nativeReader) editable(a nreader.Annotation) bool {
	return a.Key == r.active && !a.External && !r.opts.ReadOnly && r.opts.Store != nil
}

func (r *nativeReader) commitComment() {
	key := r.commentKey
	if key == "" {
		return
	}
	r.setComment(key, r.commentDraft)
	if a, ok := r.annotationByKey(key); ok {
		r.commentDraft = a.Comment
	}
}

func annotIcon(kind string) string {
	switch kind {
	case nreader.TypeUnderline:
		return "underline"
	case nreader.TypeNote:
		return "sticky-note"
	case nreader.TypeImage:
		return "square-dashed"
	case nreader.TypeInk:
		return "pen-line"
	case nreader.TypeText:
		return "type"
	}
	return "highlighter"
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
