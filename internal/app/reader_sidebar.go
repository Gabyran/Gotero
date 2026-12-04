package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
)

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
