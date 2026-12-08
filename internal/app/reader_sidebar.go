package app

import (
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
)

var iconListFilter = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M7 12h10"/><path d="M10 18h4"/></svg>`))

type readerSidebarUIState struct {
	filterOpen      bool
	commentFocusKey string
	tagFocusKey     string
	popupW          float32
	popupH          float32
	annotPopupW     float32
	annotPopupH     float32
	commentEl       ui.Element
	popCommentEl    ui.Element
	tagEl           ui.Element
	annotScroll     ui.Element
	revealKey       string
	cards           map[string]ui.Element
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

var (
	sideTabLook = s.Of(
		s.Grow(1), s.Padding(4, 4), s.Gap(4), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, 0)), readerHoverBg,
	)
	sideTabOn    = s.Of(s.Background(s.Palette.Surface), s.BorderColor(s.Palette.Border))
	sideSwitcher = s.Of(
		s.Width(s.Fill), s.Padding(2), s.Radius(8), s.Background(marginStyle.Fill),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center),
	)
	annotCardOn = s.Of(
		s.Background(s.Palette.Accent.Alpha(0.06)), s.BorderWidth(1.5),
		s.BorderColor(s.Palette.Accent.Alpha(0.55)), s.Radius(2),
	)
	annotTagChip   = s.Of(s.Padding(1, 5), s.Gap(3), s.Radius(4), s.Background(marginStyle.Fill), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Align(s.Center))
	cardActionLook = s.Of(s.Padding(3, 4), s.Gap(2), s.Radius(5), s.Shrink(1), s.MinWidth(0), s.Align(s.Center), readerHoverBg)
)

func (r *nativeReader) sidebar() {
	c := ui.Current()
	sg := r.sig()
	st := sidebarUI(r)
	filterOpen := bind(r, &st.filterOpen)
	filtering := func() bool {
		sg.rev.Get()
		return filterOpen.Get() || r.annotFilterCriteriaActive()
	}
	ui.Column().Style(s.Width(s.Fill), s.Basis(260), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(s.Padding(8, 10, 6, 10)).Children(func() {
			ui.Row().Style(sideSwitcher).Label(tr("侧栏视图")).Children(func() {
				for id, label := range []string{"目录", "缩略图", "批注"} {
					on := func() bool { return sg.sideTab.Get() == id }
					name := tr(label)
					ui.ButtonBase().Key(fmt.Sprintf("side-tab-%d", id)).Style(sideTabLook, s.When(on, sideTabOn)).
						Label(name).Tooltip(name).
						Children(func() {
							ui.Text(name).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.TextMuted),
								s.When(on, s.TextColor(s.Palette.Text), s.FontWeight(s.Weight(500))))
							if id == 2 {
								ui.Text(func() string {
									sg.rev.Get()
									r.ensureGroups()
									return fmt.Sprint(len(r.groups))
								}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true))
							}
						}).
						OnClick(r.do(func() { r.sideTab = id }))
				}
			})
		})
		ui.DynamicOn(sg.sideTab.Get, func(tab int) {
			if tab != 0 && tab != 2 {
				return
			}
			ui.Row().Style(s.Padding(0, 10, 8, 10), s.Gap(6), s.Align(s.Center)).Children(func() {
				if tab == 2 {
					ui.SearchField(sg.annotQ).Placeholder(tr("搜索批注")).OnChange(func() {
						r.annotQ = sg.annotQ.Peek()
						r.changed()
					}).Key("side-annot-search").Style(s.Grow(1)).Label(tr("搜索批注"))
					ui.ButtonBase().Key("side-annot-filter").
						Style(s.Width(28), s.Height(28), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), readerHoverBg, s.When(filtering, readerActiveBg)).
						Label(tr("筛选批注")).Tooltip(tr("筛选批注")).
						Children(func() {
							ui.Icon(iconListFilter).Style(s.FontSize(15), activeTint(filtering))
						}).
						OnClick(r.do(func() { st.filterOpen = !st.filterOpen }))
					return
				}
				ui.SearchField(sg.outlineQ).Placeholder(tr("搜索目录")).OnChange(func() {
					r.outlineQ = sg.outlineQ.Peek()
					r.changed()
				}).Key("side-outline-search").Style(s.Grow(1)).Label(tr("搜索大纲"))
				if !r.opts.ReadOnly {
					flatIcon("pencil", tr("编辑目录")).OnClick(r.do(func() { r.openOutlineEdit(0) }))
				}
			})
		})
		ui.Show(func() bool { return sg.sideTab.Get() == 2 && filtering() }, func() {
			ui.Divider()
			r.annotFilterBar()
		})
		ui.Divider()
		if r.opts.App != nil {
			r.opts.App.readerHeatPDF(c.Theme(), r)
		}
		ui.DynamicOn(sg.sideTab.Get, func(tab int) {
			switch tab {
			case 1:
				r.thumbs()
			case 2:
				ui.ScrollView().Key("annot-scroll").Focusable().TabStop(false).FocusRing(false).Ref(&sidebarUI(r).annotScroll).
					Style(s.Grow(1), s.Background(s.Palette.Surface)).Children(r.annotList).
					OnShortcut(ui.Cmd, ui.KeyA, r.do(r.selectAllAnnots)).
					OnShortcut(0, ui.KeyBackspace, r.do(func() { r.deleteSelectedAnnotations() })).
					OnShortcut(0, ui.KeyDelete, r.do(func() { r.deleteSelectedAnnotations() }))
			default:
				ui.ScrollView().Key("outline-scroll").Style(s.Grow(1), s.Padding(6), s.Gap(1)).Children(r.outlineList)
			}
		})
	})
}

const thumbW = 150

func (r *nativeReader) thumbH(page int) float32 {
	if r.layout == nil || page < 0 || page >= len(r.layout.Pages) {
		return thumbW * 1.414
	}
	box := r.layout.Pages[page]
	return thumbW * box.H / box.W
}

func (r *nativeReader) wantThumbs() {
	r.postUI(&r.wantQueued, func() {
		if r.sched != nil {
			r.sched.Want(r.allWants())
		}
	})
}

func (r *nativeReader) thumbs() {
	c := ui.Current()
	sg := r.sig()
	if r.layout == nil {
		r.relayout(r.viewW)
	}
	ui.List(func() []int {
		sg.rev.Get()
		pages := make([]int, r.pages)
		for i := range pages {
			pages[i] = i
		}
		return pages
	}, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		cell := ui.Box().Style(s.Height(func() float32 {
			sg.rev.Get()
			return r.thumbH(i) + 26
		})).Focusable().Label(func() string {
			sg.rev.Get()
			return tr("缩略图 ") + r.pageLabelAt(i)
		})
		r.thumbShown[i]++
		r.thumbEls[i] = cell
		r.wantThumbs()
		ui.OnCleanup(func() {
			if r.thumbShown[i]--; r.thumbShown[i] <= 0 {
				delete(r.thumbShown, i)
				delete(r.thumbEls, i)
			}
		})
		cell.PopoverMenu(func(m *ui.Menu) { r.thumbPageMenu(m, i) })
		cell.Draw(func(p *ui.Painter, rect ui.Rect) {
			if r.layout == nil || i >= len(r.layout.Pages) {
				return
			}
			h := r.thumbH(i)
			dst := ui.Rect{X: rect.X + (rect.W-thumbW)/2, Y: rect.Y + 6, W: thumbW, H: h}
			p.Fill(dst, s.RGBA(255, 255, 255, 1), 2)
			if !r.drawTile(p, r.thumbRequest(i).Key(), dst) {
				r.wantThumbs()
			}
			cur := r.currentPage()
			rowEnd := cur
			if r.scrollMode != nreader.ScrollHorizontal {
				cur, rowEnd = r.layout.RowRange(cur)
			}
			if r.thumbSel.Has(i) || i >= cur && i <= rowEnd {
				p.Border(ui.Rect{X: dst.X - 3, Y: dst.Y - 3, W: dst.W + 6, H: dst.H + 6}, p.Theme().Accent, 2.5, 4)
			} else {
				p.Border(dst, s.RGBA(0, 0, 0, 0.15), 1, 2)
			}
			label := r.pageLabelAt(i)
			p.Text(p.ShapeText(label, s.FontSize(11), 0), rect.X+rect.W/2-float32(len(label))*3, dst.Y+h+5, p.Theme().TextMuted)
		})
		cell.OnClick(r.do(func() { r.thumbClick(i, c.Modifiers()) }))
	}).EstimatedRowHeight(thumbW*1.414 + 26).Style(s.Grow(1)).Label(tr("缩略图"))
}

type annotCardRow struct {
	key      string
	kind     string
	color    string
	text     string
	comment  string
	page     string
	group    string
	selected bool
	editable bool
	textEdit bool
	hasTags  bool
	external bool
}

func (r *nativeReader) annotRows() []annotCardRow {
	if len(r.annots) == 0 {
		return nil
	}
	r.fillTexts()
	r.ensureGroups()
	r.pruneAnnotSel()
	palette := r.annotColors()
	selected := r.selectedMembers()
	rows := make([]annotCardRow, 0, len(r.groups))
	var images []nreader.Annotation
	for _, g := range r.groups {
		a, ok := r.annotationByKey(g.key)
		if !ok || !r.groupMatches(g) {
			continue
		}
		row := annotCardRow{
			key: a.Key, kind: a.Type, color: annotColorHexOf(palette, a.Color),
			text: r.groupText(g), page: r.groupPageText(g), group: strings.Join(g.keys, "\x00"),
			selected: selected[a.Key],
			textEdit: r.annotMenu.textKey == a.Key, hasTags: len(a.Tags) > 0, external: a.External,
		}
		row.editable = row.selected && r.editable(a)
		if !row.editable {
			row.comment = a.Comment
		}
		rows = append(rows, row)
		if a.Type == nreader.TypeImage {
			images = append(images, a)
		}
	}
	r.imgThumbs.order = images
	return rows
}

func (r *nativeReader) groupByKey(key string) annotGroup {
	r.ensureGroups()
	for _, g := range r.groups {
		if g.key == key {
			return g
		}
	}
	return annotGroup{key: key, keys: []string{key}}
}

func (r *nativeReader) settleComment() {
	if r.commentKey != "" && r.commentKey != r.active {
		r.commentFocus = false
		r.commitComment()
		r.commentKey = ""
	}
}

func (r *nativeReader) annotList() {
	sg := r.sig()
	rows := func() []annotCardRow {
		sg.rev.Get()
		return r.annotRows()
	}
	ui.Show(func() bool {
		sg.rev.Get()
		return len(r.annots) == 0
	}, func() {
		ui.Column().Style(s.Padding(16, 12), s.Gap(4)).Children(func() {
			ui.Text(tr("还没有批注")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Text(tr("选一个批注工具，或者拖选文字后点高亮")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
	}, func() {
		ui.For(rows, func(row annotCardRow) string { return row.key }, r.annotCard)
		ui.Show(func() bool { return len(rows()) == 0 && r.annotFiltering() }, func() {
			ui.Text(tr("没有符合筛选条件的批注")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(12))
		})
	})
}

func (r *nativeReader) annotCard(row annotCardRow) {
	c := ui.Current()
	st := sidebarUI(r)
	key := row.key
	cur := func() nreader.Annotation {
		a, _ := r.annotationByKey(key)
		return a
	}
	col := s.Hex(row.color)
	card := ui.Column().Key("annot-card-"+key).Style(s.Width(s.Fill), s.Background(s.Palette.Surface), s.When(row.selected, annotCardOn)).
		Focusable().Label(tr("批注 ") + key)
	card.PopoverMenu(func(m *ui.Menu) { r.annotCardMenu(m, cur()) })
	if st.cards == nil {
		st.cards = map[string]ui.Element{}
	}
	st.cards[key] = card
	ui.OnCleanup(func() {
		if st.cards[key] == card {
			delete(st.cards, key)
		}
	})
	if st.revealKey == key {
		st.revealKey = ""
		card.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	card.Children(func() {
		ui.Row().Style(s.Padding(8, 12, 4, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Get(annotIcon(row.kind))).Style(s.FontSize(13), s.TextColor(col))
			ui.Text(tr(kindName(row.kind))).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			ui.Text(row.page).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"))
		})
		hasBody := row.text != "" || row.comment != "" || row.hasTags || row.selected || row.textEdit ||
			row.kind == nreader.TypeImage || row.kind == nreader.TypeInk || row.kind == nreader.TypeText
		if !hasBody {
			return
		}
		ui.Column().Style(s.Padding(2, 12, 8, 12), s.Gap(6)).Children(func() {
			switch {
			case row.textEdit:
				r.annotTextEditor()
			case row.text != "":
				ui.Row().Style(s.Gap(8), s.Align(s.Stretch)).Children(func() {
					ui.Box().Style(s.Width(3), s.Radius(1.5), s.Background(col))
					ui.Text(clipText(row.text, 320)).Style(s.FontSize(12), s.LineHeight(1.42), s.Grow(1))
				})
			case row.kind == nreader.TypeImage:
				r.imageThumbCard(cur())
			case row.kind == nreader.TypeInk:
				ui.Row().Style(s.Gap(8), s.Align(s.Stretch)).Children(func() {
					ui.Box().Style(s.Width(3), s.Radius(1.5), s.Background(col))
					ui.Text(tr("[墨迹]")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			}
			switch {
			case row.editable:
				_, el := r.commentField(key, cur().Comment, &st.commentEl)
				el.Key("annot-comment-" + key).Style(s.Grow(1)).Label(tr("批注评论"))
			case row.comment != "":
				ui.Row().Style(s.Gap(5), s.Align(s.Start)).Children(func() {
					ui.Icon(icons.Get("pencil")).Style(s.FontSize(11), s.TextColor(marginStyle.Mark), s.Margin(2, 0, 0, 0), s.NoShrink(true))
					ui.Text(clipText(row.comment, 320)).Style(s.FontSize(12), s.LineHeight(1.42), s.TextColor(marginStyle.Mark), s.Grow(1))
				})
			}
			r.tagRow(key, row.editable)
			if row.selected {
				r.annotCardActions(row)
			}
		})
	})
	if r.opts.Notes != nil && !row.external {
		card.Drag(annotDrag{key: key})
	}
	card.OnClick(r.do(func() {
		if st.annotScroll.Valid() {
			st.annotScroll.Focus()
		} else {
			card.Focus()
		}
		r.selectAnnotCard(cur(), c.Modifiers())
	}))
	if !row.selected {
		ui.Divider()
	}
}

func cardActionBtn(key, icon, text, label string) ui.Element {
	return ui.ButtonBase().Key(key).Style(cardActionLook).Label(label).Children(func() {
		ui.Icon(icons.Get(icon)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		ui.Text(text).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
	})
}

func menuIconItem(m *ui.Menu, icon, label string) *ui.MenuItem {
	it := m.Item(label)
	it.Content(func(ui.MenuItemContent) {
		ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Get(icon)).Style(s.FontSize(13))
			ui.Text(label).Style(s.FontSize(12.5))
		})
	})
	return it
}

func (r *nativeReader) annotCardActions(row annotCardRow) {
	sg := r.sig()
	st := sidebarUI(r)
	key := row.key
	writable := func() []nreader.Annotation { return r.annotWritable(r.annotMenuTargets(key)) }
	locked := func() bool {
		sg.rev.Get()
		return len(writable()) == 0
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(2, 0, 0, 0), s.Gap(2), s.Align(s.Center)).Children(func() {
		ui.ButtonBase().Key("annot-color-"+key).
			Style(s.Width(18), s.Height(18), s.Radius(9), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), readerHoverBg).
			Label(tr("改颜色")).Tooltip(tr("改颜色")).Disabled(locked).
			Children(func() {
				ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Background(s.Hex(row.color)), s.BorderWidth(1), s.BorderColor(s.Palette.Text.Alpha(0.18)))
			}).
			PopoverMenuButton(func(m *ui.Menu) {
				list := writable()
				if len(list) == 0 {
					return
				}
				palette := r.annotColors()
				single := len(r.annotMenuTargets(key)) == 1
				keys := annotKeys(list)
				for _, item := range palette {
					annotColorMenuItem(m, palette, item.Value, item.Name).Radio(single && row.color == item.Value).
						OnClick(r.do(func() { r.recolorAnnots(keys, item.Value) }))
				}
				annotColorEditItem(m, true, r.opts.EditColors)
			})
		if r.opts.Notes != nil && r.groupWritable(r.groupByKey(key)) {
			cardActionBtn("annot-add-note-"+key, "notebook-pen", tr("加到笔记"), tr("添加至笔记")).OnClick(r.do(func() {
				r.addToNote(r.groupByKey(key).keys...)
			}))
		}
		cardActionBtn("annot-copy-quote-"+key, "quote", tr("复制引用"), tr("复制引用")).OnClick(func() {
			if r.clipboard != nil {
				r.clipboard(r.quoteGroup(key))
			}
			r.setStatus(tr("已复制引用"))
		})
		if row.editable {
			cardActionBtn("annot-tag-btn-"+key, "tag", tr("标签"), tr("标签")).OnClick(r.do(func() { st.tagFocusKey = key }))
		}
		ui.Spacer()
		ui.ButtonBase().Key("annot-more-"+key).
			Style(s.Width(20), s.Height(20), s.Radius(5), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), readerHoverBg).
			Label(tr("更多操作")).Tooltip(tr("更多操作")).
			Children(func() {
				ui.Icon(icons.Get("ellipsis")).Style(s.FontSize(14), s.TextColor(s.Palette.TextMuted))
			}).
			PopoverMenuButton(func(m *ui.Menu) {
				a, _ := r.annotationByKey(key)
				list := writable()
				off := len(list) == 0
				single := len(r.annotMenuTargets(key)) == 1
				menuIconItem(m, "palette", tr("改颜色")).Disabled(off).OnClick(r.do(func() {
					r.openAnnotColorDialog(annotKeys(list))
				}))
				if single && (a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline) {
					menuIconItem(m, "square-pen", tr("编辑原文")).Disabled(off).OnClick(r.do(func() {
						r.beginAnnotTextEdit(key)
					}))
				}
				if a.Type == nreader.TypeText && r.editable(a) {
					m.Submenu(tr("字号"), func(sm *ui.Menu) {
						sm.Item(tr("增大字号")).OnClick(r.do(func() {
							r.setTextFontSize(key, textFontSizeStep(textFontSize(a), 1))
						}))
						sm.Item(tr("减小字号")).OnClick(r.do(func() {
							r.setTextFontSize(key, textFontSizeStep(textFontSize(a), -1))
						}))
					})
				}
				m.Separator()
				menuIconItem(m, "trash-2", tr("删除批注…")).Danger().Disabled(off).OnClick(r.do(func() {
					r.annotMenu.delKeys = annotKeys(list)
					r.annotMenu.delAsk = true
				}))
			})
	})
}

func (r *nativeReader) tagRow(key string, editing bool) {
	sg := r.sig()
	st := sidebarUI(r)
	tags := func() []string {
		sg.rev.Get()
		a, _ := r.annotationByKey(key)
		return a.Tags
	}
	ui.Show(func() bool { return len(tags()) > 0 }, func() {
		ui.Row().Style(s.Wrap(true), s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.For(tags, func(tag string) string { return tag }, func(tag string) {
				ui.Row().Style(annotTagChip).Children(func() {
					ui.Text(tag).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					if !editing {
						return
					}
					ui.ButtonBase().Key("annot-tag-rm-"+key+"-"+tag).
						Style(s.Padding(0), s.Radius(6), s.Width(12), s.Height(12), hoverFade(s.Background(s.Palette.SurfacePressed))).
						Label(tr("移除标签 ") + tag).Tooltip(tr("移除标签 ") + tag).
						Children(func() {
							ui.Icon(icons.Get("x")).Style(s.FontSize(8), s.TextColor(s.Palette.TextMuted))
						}).
						OnClick(r.do(func() { r.removeTag(key, tag) }))
				})
			})
		})
	})
	if !editing {
		return
	}
	if r.tagKey != key {
		r.tagKey, r.tagDraft = key, ""
	}
	ui.Row().Children(func() {
		draft := mirrorOf(r, &r.tagDraft)
		field := ui.TextInput(draft).Placeholder(tr("添加标签"))
		field.OnChange(func() { r.tagDraft = draft.Peek() })
		field.OnSubmit(r.do(func() { r.addTag(key, draft.Peek()) }))
		el := field.Key("annot-tag-"+key).Style(s.Grow(1), s.FontSize(11)).Label(tr("添加标签"))
		if st.tagFocusKey == key {
			st.tagFocusKey = ""
			el.AutoFocus()
		}
		st.tagEl = el
		ui.OnCleanup(func() { st.tagEl = ui.Element{} })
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

func (r *nativeReader) commentField(key, comment string, slot *ui.Element) (*ui.TextInputElement, ui.Element) {
	c := ui.Current()
	st := sidebarUI(r)
	draft := mirrorOf(r, &r.commentDraft)
	if r.commentKey != key {
		r.commentKey, r.commentDraft = key, comment
	}
	field := ui.TextInput(draft).Placeholder(tr("添加评论…"))
	field.OnChange(func() { r.commentDraft = draft.Peek() })
	field.OnSubmit(func() {
		r.commentDraft = draft.Peek()
		r.commitComment()
		r.changed()
	})
	el := field.Element
	el.OnFocus(func(on bool) {
		r.commentFocus = on
		if !on && r.commentKey == key {
			r.commentDraft = draft.Peek()
			r.commitComment()
			r.changed()
		}
	})
	if st.commentFocusKey == key {
		st.commentFocusKey = ""
		el.AutoFocus()
		c.Post(func() {
			if el.Valid() {
				el.Focus()
			}
		})
	}
	*slot = el
	ui.OnCleanup(func() { *slot = ui.Element{} })
	return field, el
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
