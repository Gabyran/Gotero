package app

import (
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
	"gotero/internal/reader"
)

var iconListFilter = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M7 12h10"/><path d="M10 18h4"/></svg>`))

type readerSidebarUIState struct {
	filterOpen      bool
	commentFocusKey string
	tagFocusKey     string
	popupW          float32
	popupH          float32
}

var (
	sidebarUIMu  sync.Mutex
	sidebarUIMap = map[uintptr]*readerSidebarUIState{}
)

func sidebarUI(r *nativeReader) *readerSidebarUIState {
	if r == nil {
		return &readerSidebarUIState{}
	}
	ptr := reflect.ValueOf(r).Pointer()
	sidebarUIMu.Lock()
	defer sidebarUIMu.Unlock()
	if st, ok := sidebarUIMap[ptr]; ok {
		return st
	}
	st := &readerSidebarUIState{}
	sidebarUIMap[ptr] = st
	runtime.AddCleanup(r, func(k uintptr) {
		sidebarUIMu.Lock()
		delete(sidebarUIMap, k)
		sidebarUIMu.Unlock()
	}, ptr)
	return st
}

func (r *nativeReader) sidebar(c *ui.Context) {
	t := c.Theme()
	st := sidebarUI(r)
	r.ensureGroups()
	annotCount := len(r.groups)
	ui.Column(c).Width(260).Basis(260).Fill().Background(t.Background).Children(func() {
		ui.Row(c).Padding(8, 10, 6, 10).Children(func() {
			ui.Row(c).FillWidth().Padding(2).Radius(8).Background(marginColor(t)).Border(1, t.Border).AlignItems(ui.Center).
				Label(tr("侧栏视图")).Children(func() {
				tabs := []struct {
					id    int
					name  string
					count int
					hasN  bool
				}{
					{0, "目录", 0, false},
					{1, "缩略图", 0, false},
					{2, "批注", annotCount, true},
				}
				for _, tab := range tabs {
					on := r.sideTab == tab.id
					name := tr(tab.name)
					btn := ui.ButtonBase(c.Key(fmt.Sprintf("side-tab-%d", tab.id))).
						Grow(1).Padding(4, 4).Gap(4).Radius(6).
						AlignItems(ui.Center).Justify(ui.Center).
						Label(name).Tooltip(name)
					switch {
					case on:
						btn.Background(t.Surface).Border(1, t.Border)
					case btn.Hovered():
						btn.Background(t.SurfaceHover)
					}
					btn.Children(func() {
						fg := t.TextMuted
						weight := 400
						if on {
							fg = t.Text
							weight = 500
						}
						ui.Text(c, name).FontSize(12).FontWeight(weight).TextColor(fg).SingleLine()
						if tab.hasN {
							ui.Text(c, fmt.Sprint(tab.count)).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
						}
					})
					if btn.Clicked() {
						r.sideTab = tab.id
					}
				}
			})
		})
		if r.sideTab == 2 || r.sideTab == 0 {
			ui.Row(c).Padding(0, 10, 8, 10).Gap(6).AlignItems(ui.Center).Children(func() {
				if r.sideTab == 2 {
					ui.SearchField(c.Key("side-annot-search"), &r.annotQ).Grow(1).Placeholder(tr("搜索批注")).Label(tr("搜索批注"))
					active := st.filterOpen || r.annotFilterCriteriaActive()
					fb := ui.ButtonBase(c.Key("side-annot-filter")).Size(28, 28).Radius(6).
						AlignItems(ui.Center).Justify(ui.Center).
						Label(tr("筛选批注")).Tooltip(tr("筛选批注"))
					ic := t.TextMuted
					switch {
					case active:
						fb.Background(t.Accent.Alpha(0.13))
						ic = t.Accent
					case fb.Hovered():
						fb.Background(t.SurfaceHover)
					}
					fb.Children(func() {
						ui.Icon(c, iconListFilter).FontSize(15).TextColor(ic)
					})
					if fb.Clicked() {
						st.filterOpen = !st.filterOpen
					}
				}
				if r.sideTab == 0 {
					ui.SearchField(c.Key("side-outline-search"), &r.outlineQ).Grow(1).Placeholder(tr("搜索目录")).Label(tr("搜索大纲"))
					if !r.opts.ReadOnly {
						if flatIcon(c, "pencil", tr("编辑目录")).Clicked() {
							r.openOutlineEdit(0)
						}
					}
				}
			})
		}
		if r.sideTab == 2 && (st.filterOpen || r.annotFilterCriteriaActive()) {
			ui.Divider(c)
			r.annotFilterBar(c)
		}
		ui.Divider(c)
		if r.opts.App != nil {
			r.opts.App.readerHeatPDF(c, t, r)
		}
		switch r.sideTab {
		case 1:
			r.thumbs(c)
		case 2:
			ui.Scroll(c.Key("annot-scroll")).Grow(1).Background(t.Surface).Children(func() { r.annotList(c) }).
				OnShortcut(ui.Cmd, ui.KeyA, r.selectAllAnnots).
				OnShortcut(0, ui.KeyBackspace, func() { r.deleteSelectedAnnotations() }).
				OnShortcut(0, ui.KeyDelete, func() { r.deleteSelectedAnnotations() })
		default:
			ui.Scroll(c.Key("outline-scroll")).Grow(1).Padding(6).Gap(1).Children(func() { r.outlineList(c) })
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
	st := sidebarUI(r)
	if len(r.annots) == 0 {
		ui.Column(c).Padding(16, 12).Gap(4).Children(func() {
			ui.Text(c, tr("还没有批注")).FontSize(12).TextColor(t.TextMuted)
			ui.Text(c, tr("选一个批注工具，或者拖选文字后点高亮")).FontSize(11).TextColor(t.TextMuted)
		})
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
		selected := r.annotSel.has(a.Key) || a.Key == r.active
		card := ui.Column(c.Key("annot-card-" + a.Key)).FillWidth().Background(t.Surface).Focusable().Label(tr("批注 ") + a.Key)
		if selected {
			card.Background(colorMix(t.Surface, t.Accent, 0.06)).Border(1.5, colorMix(t.Surface, t.Accent, 0.55)).Radius(2)
		}
		card.PopoverMenu(func(m *ui.Menu) { r.annotCardMenu(m, a) })
		card.Children(func() {
			ui.Row(c).Padding(8, 12, 4, 12).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Get(annotIcon(a.Type))).FontSize(13).TextColor(col)
				ui.Text(c, tr(kindName(a.Type))).FontSize(11.5).TextColor(t.TextMuted)
				ui.Spacer(c)
				ui.Text(c, r.groupPageText(g)).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum")
			})
			hasBody := text != "" || a.Comment != "" || len(a.Tags) > 0 || selected ||
				a.Type == nreader.TypeImage || a.Type == nreader.TypeInk || a.Type == nreader.TypeText ||
				r.annotMenu.textKey == a.Key
			if !hasBody {
				return
			}
			ui.Column(c).Padding(2, 12, 8, 12).Gap(6).Children(func() {
				if r.annotMenu.textKey == a.Key {
					r.annotTextEditor(c)
				} else {
					switch {
					case text != "":
						ui.Row(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
							ui.Box(c).Width(3).Radius(1.5).Background(col)
							ui.Text(c, clipText(text, 320)).FontSize(12).LineHeight(1.42).Grow(1)
						})
					case a.Type == nreader.TypeImage:
						r.imageThumbCard(c, a)
					case a.Type == nreader.TypeInk:
						ui.Row(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
							ui.Box(c).Width(3).Radius(1.5).Background(col)
							ui.Text(c, tr("[墨迹]")).FontSize(12).TextColor(t.TextMuted)
						})
					}
				}
				if selected && r.editable(a) {
					if r.commentKey != a.Key {
						r.commentKey, r.commentDraft = a.Key, a.Comment
					}
					field := ui.TextInput(c.Key("annot-comment-"+a.Key), &r.commentDraft).Grow(1).Placeholder(tr("添加评论…")).Label(tr("批注评论"))
					if st.commentFocusKey == a.Key {
						st.commentFocusKey = ""
						field.Focus()
					}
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
					ui.Row(c).Gap(5).AlignItems(ui.Start).Children(func() {
						ui.Icon(c, icons.Get("pencil")).FontSize(11).TextColor(margin(t).Mark).Margin(2, 0, 0, 0).Shrink(0)
						ui.Text(c, clipText(a.Comment, 320)).FontSize(12).LineHeight(1.42).TextColor(margin(t).Mark).Grow(1)
					})
				}
				r.tagRow(c, a, selected)
				if selected {
					r.annotCardActions(c, a, g, palette)
				}
			})
		})
		if r.opts.Notes != nil && !a.External {
			card.Drag(annotDrag{key: a.Key})
		}
		if card.Clicked() {
			r.selectAnnotCard(a, card.ClickModifiers())
		}
		if !selected {
			ui.Divider(c)
		}
	}
	if shown == 0 && r.annotFiltering() {
		ui.Text(c, tr("没有符合筛选条件的批注")).FontSize(12).TextColor(t.TextMuted).Padding(12)
	}
}

func cardActionBtn(c *ui.Context, key, icon, text, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Padding(3, 4).Gap(2).Radius(5).Shrink(1).MinWidth(0).AlignItems(ui.Center).Label(label)
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		ui.Text(c, text).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Ellipsis("…")
	})
	return b
}

func menuIconItem(m *ui.Menu, icon, label string) *ui.MenuItem {
	it := m.Item(label)
	it.Content(func(content ui.MenuItemContent) {
		c := content.Context
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.Get(icon)).FontSize(13).TextColor(content.Text)
			ui.Text(c, label).FontSize(12.5).TextColor(content.Text)
		})
	})
	return it
}

func (r *nativeReader) annotCardActions(c *ui.Context, a nreader.Annotation, g annotGroup, palette []reader.AnnotColor) {
	t := c.Theme()
	st := sidebarUI(r)
	curHex := annotColorHexOf(palette, a.Color)
	col := ui.Hex(curHex)
	targets := r.annotMenuTargets(a.Key)
	writable := r.annotWritable(targets)
	locked := len(writable) == 0
	single := len(targets) == 1

	ui.Row(c).FillWidth().Padding(2, 0, 0, 0).Gap(2).AlignItems(ui.Center).Children(func() {
		colorBtn := ui.ButtonBase(c.Key("annot-color-"+a.Key)).Size(18, 18).Radius(9).Shrink(0).
			AlignItems(ui.Center).Justify(ui.Center).
			Label(tr("改颜色")).Tooltip(tr("改颜色")).Disabled(locked)
		hovered := colorBtn.Hovered() && !locked
		if hovered {
			colorBtn.Background(t.SurfaceHover)
		}
		hoverFade(colorBtn, hovered)
		colorBtn.Children(func() {
			ui.Box(c).Size(12, 12).Radius(6).Background(col).Border(1, t.Text.Alpha(0.18))
		})
		if !locked {
			colorBtn.PopoverMenuButton(func(m *ui.Menu) {
				keys := annotKeys(writable)
				for _, item := range palette {
					if annotColorMenuItem(m, palette, item.Value, item.Name).Radio(single && curHex == item.Value).Chosen() {
						r.recolorAnnots(keys, item.Value)
					}
				}
				annotColorEditItem(m, true, r.opts.EditColors)
			})
		}
		if r.opts.Notes != nil && r.groupWritable(g) {
			if cardActionBtn(c, "annot-add-note-"+a.Key, "notebook-pen", tr("加到笔记"), tr("添加至笔记")).Clicked() {
				r.addToNote(g.keys...)
			}
		}
		if cardActionBtn(c, "annot-copy-quote-"+a.Key, "quote", tr("复制引用"), tr("复制引用")).Clicked() {
			c.WriteClipboard(r.quoteGroup(a.Key))
			r.status = tr("已复制引用")
		}
		if r.editable(a) {
			if cardActionBtn(c, "annot-tag-btn-"+a.Key, "tag", tr("标签"), tr("标签")).Clicked() {
				st.tagFocusKey = a.Key
			}
		}
		ui.Spacer(c)
		more := ui.ButtonBase(c.Key("annot-more-"+a.Key)).Size(20, 20).Radius(5).Shrink(0).
			AlignItems(ui.Center).Justify(ui.Center).Label(tr("更多操作")).Tooltip(tr("更多操作"))
		moreHovered := more.Hovered()
		if moreHovered {
			more.Background(t.SurfaceHover)
		}
		hoverFade(more, moreHovered)
		more.Children(func() {
			ui.Icon(c, icons.Get("ellipsis")).FontSize(14).TextColor(t.TextMuted)
		})
		more.PopoverMenuButton(func(m *ui.Menu) {
			if menuIconItem(m, "palette", tr("改颜色")).Disabled(locked).Chosen() {
				r.openAnnotColorDialog(annotKeys(writable))
			}
			if single && (a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline) {
				if menuIconItem(m, "square-pen", tr("编辑原文")).Disabled(locked).Chosen() {
					r.beginAnnotTextEdit(a.Key)
				}
			}
			if a.Type == nreader.TypeText && r.editable(a) {
				m.Submenu(tr("字号"), func(sm *ui.Menu) {
					if sm.Item(tr("增大字号")).Chosen() {
						r.setTextFontSize(a.Key, textFontSizeStep(textFontSize(a), 1))
					}
					if sm.Item(tr("减小字号")).Chosen() {
						r.setTextFontSize(a.Key, textFontSizeStep(textFontSize(a), -1))
					}
				})
			}
			m.Separator()
			if menuIconItem(m, "trash-2", tr("删除批注…")).Danger().Disabled(locked).Chosen() {
				r.annotMenu.delKeys = annotKeys(writable)
				r.annotMenu.delAsk = true
			}
		})
	})
}

func (r *nativeReader) tagRow(c *ui.Context, a nreader.Annotation, selected bool) {
	t := c.Theme()
	st := sidebarUI(r)
	editing := selected && r.editable(a)
	if editing && r.tagKey != a.Key {
		r.tagKey, r.tagDraft = a.Key, ""
	}
	if len(a.Tags) > 0 {
		ui.Row(c).Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
			for _, tag := range a.Tags {
				chip := ui.Row(c).Padding(1, 5).Gap(3).Radius(4).Background(marginColor(t)).Border(1, t.Border).AlignItems(ui.Center)
				chip.Children(func() {
					ui.Text(c, tag).FontSize(11).TextColor(t.TextMuted).SingleLine()
					if !editing {
						return
					}
					rm := ui.ButtonBase(c.Key("annot-tag-rm-"+a.Key+"-"+tag)).Padding(0).Size(12, 12).Radius(6).
						Label(tr("移除标签 ") + tag).Tooltip(tr("移除标签 ") + tag)
					hovered := rm.Hovered()
					if hovered {
						rm.Background(t.SurfacePressed)
					}
					hoverFade(rm, hovered)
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
		field := ui.TextInput(c.Key("annot-tag-"+a.Key), &r.tagDraft).Grow(1).FontSize(11).Placeholder(tr("添加标签")).Label(tr("添加标签"))
		if st.tagFocusKey == a.Key {
			st.tagFocusKey = ""
			field.Focus()
		}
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
