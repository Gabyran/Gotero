package app

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
	"gotero/internal/icons"
)

type flowAnnot struct {
	Key          string
	Type         string
	Color        string
	Text         string
	Comment      string
	Author       string
	Page         string
	Raw          string
	SortIndex    string
	DateAdded    string
	DateModified string
	External     bool
	Tags         []string
	draft        bool
	resolved     bool
	ok           bool
	outside      bool
	chapter      int
	start        int
	end          int
	block        int
}

func (r *flowReader) resolveAnnot(a *flowAnnot) {
	if a.resolved {
		return
	}
	a.resolved = true
	raw := strings.TrimSpace(a.Raw)
	if raw == "" {
		return
	}
	if r.kind == flowPDF {
		if r.opts.Reflow != nil && r.opts.Reflow.Resolve != nil {
			if start, end, block, ok := r.opts.Reflow.Resolve(a); ok {
				a.ok = true
				a.chapter = 0
				a.start, a.end, a.block = start, end, block
			}
		}
		return
	}
	if r.kind == flowEPUB {
		r.resolveEPUBAnnot(a, raw)
		return
	}
	r.resolveSnapshotAnnot(a, raw)
}

func (r *flowReader) resolveEPUBAnnot(a *flowAnnot, raw string) {
	cfi := raw
	var sel struct {
		Type  string `json:"type"`
		Value string `json:"value"`
	}
	if json.Unmarshal([]byte(raw), &sel) == nil && sel.Value != "" {
		cfi = sel.Value
	}
	if !strings.HasPrefix(cfi, "epubcfi(") || r.book == nil {
		return
	}
	spine, start, end, err := r.book.ResolveCFI(cfi)
	if err != nil {
		return
	}
	ci := r.chapterIndexOfSpine(spine)
	if ci < 0 {
		return
	}
	ch := r.chapterAt(ci)
	if ch == nil || ch.doc == nil {
		return
	}
	off, ok := ch.doc.OffsetOf(start.Node, start.Offset)
	if !ok {
		return
	}
	last := off
	if end.Node != nil {
		if e, ok := ch.doc.OffsetOf(end.Node, end.Offset); ok {
			last = e
		}
	}
	if last <= off {
		last = off + utf16LenString(a.Text)
	}
	if last > utf16LenString(ch.doc.Text()) {
		last = utf16LenString(ch.doc.Text())
	}
	b := ch.doc.BlockAt(off)
	if b < 0 {
		return
	}
	a.ok = true
	a.chapter = ci
	a.start, a.end, a.block = off, last, b
}

func (r *flowReader) resolveSnapshotAnnot(a *flowAnnot, raw string) {
	ch := r.snap
	if ch == nil || ch.doc == nil {
		return
	}
	root := ch.body
	if root == nil {
		root = ch.node
	}
	rng, err := ch.doc.RangeFromSelector(root, []byte(raw))
	if errors.Is(err, flowdoc.ErrOutsideContent) {
		a.outside = true
		return
	}
	if err != nil || rng.End <= rng.Start {
		return
	}
	b := ch.doc.BlockAt(rng.Start)
	if b < 0 {
		return
	}
	a.ok = true
	a.chapter = 0
	a.start, a.end, a.block = rng.Start, rng.End, b
}

func (r *flowReader) annotJump(a *flowAnnot) {
	r.resolveAnnot(a)
	if !a.ok {
		r.setStatus(tr("这条批注找不到原位置"))
		return
	}
	r.recordPos()
	r.annotScrollTo = a.Key
	r.setActive(a.Key)
	r.applyPos(flowPos{Chapter: a.chapter, Block: a.block})
}

type flowAnnotCardRow struct {
	key      string
	kind     string
	color    string
	text     string
	outside  bool
	ok       bool
	selected bool
	editable bool
	multiSel bool
	comment  string
	tagsKey  string
	dark     bool
}

func (r *flowReader) annotList() {
	sg := r.sig()
	rev := flowAnnotRevFor(r)
	rows := ui.NewMemoFunc(func() []flowAnnotCardRow {
		sg.annotsRev.Get()
		sg.themeDark.Get()
		sg.active.Get()
		sg.annotSel.Get()
		rev.Get()
		q := strings.ToLower(strings.TrimSpace(sg.annotQ.Get()))
		if len(r.annots) == 0 {
			return nil
		}
		dark := sg.themeDark.Peek()
		palette := r.annotColors()
		r.pruneFlowAnnotSel()
		var out []flowAnnotCardRow
		for i := range r.annots {
			a := &r.annots[i]
			if q != "" && !strings.Contains(strings.ToLower(a.Text+" "+a.Comment), q) {
				continue
			}
			if !annotColorMatches(r.annotSelColors, palette, a.Color) {
				continue
			}
			r.resolveAnnot(a)
			editable := r.editable(a)
			row := flowAnnotCardRow{
				key:      a.Key,
				kind:     a.Type,
				color:    a.Color,
				text:     a.Text,
				outside:  a.outside,
				ok:       a.ok,
				selected: r.annotSel == a.Key || r.active == a.Key || r.flowAnnotSelected(a.Key),
				editable: editable,
				multiSel: r.canWrite() && !a.External && r.flowAnnotSelected(a.Key) && len(r.annotSelKeys) > 1,
				tagsKey:  strings.Join(a.Tags, "\x00"),
				dark:     dark,
			}
			if !editable {
				row.comment = a.Comment
			}
			out = append(out, row)
		}
		return out
	}, slices.Equal)

	ui.Show(func() bool {
		sg.annotsRev.Get()
		return len(r.annots) == 0
	}, func() {
		ui.Text(tr("还没有批注")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Text(tr("拖选文字，或者用工具栏上的批注工具")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	}, func() {
		ui.For(rows.Get, func(row flowAnnotCardRow) string { return row.key }, r.flowAnnotCard)
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			ui.Text(tr("没有符合条件的批注")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (r *flowReader) flowAnnotCard(row flowAnnotCardRow) {
	sg := r.sig()
	rev := flowAnnotRevFor(r)
	key := row.key
	cur := func() *flowAnnot {
		a, _ := r.annotByKey(key)
		return a
	}
	palette := r.annotColors()
	col := flowAnnotColor(row.color, row.dark)
	card := ui.Column().Key("flow-annot-card-"+key).Style(
		s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Background),
	).Focusable().Label(trf("批注 %s", key))
	if row.selected {
		card.Style(s.BorderWidth(2), s.BorderColor(s.Palette.Accent))
	}
	if r.cardEls == nil {
		r.cardEls = map[string]ui.Element{}
	}
	r.cardEls[key] = card
	ui.OnCleanup(func() {
		if r.cardEls[key] == card {
			delete(r.cardEls, key)
		}
	})
	if r.annotScrollTo == key {
		r.annotScrollTo = ""
		card.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	pick := func() {
		if r.sideEl.Valid() {
			r.sideEl.Focus(ui.FocusOptions{PreventScroll: true})
		}
		if mods := ui.Current().Modifiers(); mods&(ui.Cmd|ui.Ctrl) != 0 {
			r.toggleFlowAnnotSel(key)
			bumpRev(rev)
			bumpRev(sg.annotsRev)
		} else {
			r.clearFlowAnnotSel()
			if a := cur(); a != nil {
				if r.annotSel != a.Key {
					r.annotJump(a)
				}
				if r.active != a.Key {
					r.setActive(a.Key)
				}
			}
		}
	}
	card.OnClick(pick)
	card.ContextMenu(func(m *ui.Menu) {
		if a := cur(); a != nil {
			r.annotCardMenu(m, a)
		}
	})
	card.Children(func() {
		ui.Row().KeepFocus().OnClick(pick).Style(s.Padding(spaceTight, spaceGroup), s.Gap(spaceGroup), s.Align(s.Center)).Children(func() {
			ui.Icon(icons.Get(flowAnnotIcon(row.kind))).Style(s.FontSize(14), s.TextColor(col))
			ui.Text(annotKindName(row.kind)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			ui.Spacer()
			barTextButton(tr("定位")).OnClick(func() {
				if a := cur(); a != nil {
					r.annotJump(a)
				}
			})
			if row.editable {
				flowFlatIcon("x", tr("删除批注")).OnClick(func() { r.askDelete(key) })
			}
		})
		ui.Divider()
		ui.Column().Style(s.Padding(spaceGroup, spacePair), s.Gap(spaceGroup)).Children(func() {
			if row.text != "" {
				ui.Row().KeepFocus().OnClick(pick).Style(s.Gap(spaceGroup), s.Align(s.Stretch)).Children(func() {
					ui.Box().Style(s.Width(3), s.Radius(1.5), s.Background(col))
					ui.Text(flowClipText(collapseSpace(row.text), 320)).Style(s.FontSize(12), s.Grow(1))
				})
			}
			if row.kind == "note" {
				ui.Text(tr("便签")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
			if row.outside {
				ui.Text(tr("在正文以外的区域")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			} else if !row.ok {
				ui.Text(tr("找不到原位置")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
			if row.editable {
				comment := ""
				if a := cur(); a != nil {
					comment = a.Comment
				}
				r.cardCommentArea(key, comment)
			} else if row.comment != "" {
				renderCommentMarkdown(row.comment, s.Palette.Text)
			}
			if row.editable || row.multiSel {
				ui.Row().Style(s.Wrap(true), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
					annotColorDots(palette, row.color, 14, tr("批注颜色"), false, nil, func(hex string) {
						keys := []string{key}
						if r.flowAnnotSelected(key) && len(r.annotSelKeys) > 1 {
							keys = append([]string(nil), r.annotSelKeys...)
						}
						r.recolorAnnots(keys, hex)
						r.pickPen(hex)
					})
				})
			}
			if a := cur(); a != nil {
				r.tagRow(a, row.editable)
			}
		})
	})
}

func (r *flowReader) cardCommentArea(key, comment string) {
	c := ui.Current()
	sg := r.sig()
	draft := sg.commentDraft
	var cancel func()
	stop := func() {
		if cancel != nil {
			cancel()
			cancel = nil
		}
	}
	commit := func(text string) {
		stop()
		if r.commentKey != key {
			return
		}
		r.commentDraft = text
		r.commitComment()
	}
	area := ui.TextArea(draft).Lines(1, 6).Placeholder(tr("添加评论…"))
	var autosave func()
	autosave = func() {
		if r.closed {
			return
		}
		if area.Composing() {
			cancel = c.After(commentSaveDelay, autosave)
			return
		}
		commit(draft.Peek())
	}
	area.OnChange(func() {
		r.commentDraft = draft.Peek()
		stop()
		cancel = c.After(commentSaveDelay, autosave)
	})
	area.OnSubmit(func() {
		commit(draft.Peek())
	})
	el := area.Element
	el.Key("flow-card-comment-"+key).Style(s.Width(s.Fill), s.MinHeight(0)).Label(tr("批注评论"))
	if r.opts.App != nil {
		r.opts.App.trackReaderTextInput(el)
	}
	if r.commentWant {
		r.commentWant = false
		el.AutoFocus()
	}
	el.OnFocus(func(focused bool) {
		r.cardCommentFocus = focused
		r.commentFocus = r.popCommentFocus || r.cardCommentFocus
		if !focused && r.commentKey == key {
			commit(draft.Peek())
		}
	})
	r.cardCommentEl = el
	ui.OnCleanup(func() {
		stop()
		if r.cardCommentEl == el {
			r.cardCommentEl = ui.Element{}
		}
	})
}

func flowAnnotIcon(kind string) string {
	switch kind {
	case "underline":
		return "underline"
	case "note":
		return "sticky-note"
	}
	return "highlighter"
}

func annotKindName(kind string) string {
	switch kind {
	case "highlight":
		return tr("高亮")
	case "underline":
		return tr("下划线")
	case "note":
		return tr("便签")
	}
	return kind
}

func (r *flowReader) tagRow(a *flowAnnot, editable bool) {
	if len(a.Tags) > 0 {
		ui.Row().Style(s.Wrap(true), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
			for _, tag := range a.Tags {
				tag := tag
				ui.Row().Style(s.Padding(spaceHair, spaceTight), s.Gap(spaceTight), s.Radius(4), s.Background(s.Palette.SurfaceHover), s.Align(s.Center)).Children(func() {
					ui.Icon(icons.Get("tag")).Style(s.FontSize(9), s.TextColor(s.Palette.TextMuted))
					ui.Text(tag).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					if !editable {
						return
					}
					ui.ButtonBase().Style(
						s.Padding(0), s.Width(12), s.Height(12), s.Radius(6),
						hoverFade(s.Background(s.Palette.SurfacePressed)),
					).Label(trf("移除标签 %s", tag)).Tooltip(trf("移除标签 %s", tag)).OnClick(func() {
						out := make([]string, 0, len(a.Tags))
						for _, cur := range a.Tags {
							if cur != tag {
								out = append(out, cur)
							}
						}
						r.setAnnotTags(a.Key, out)
					}).Children(func() {
						ui.Icon(icons.Get("x")).Style(s.FontSize(8), s.TextColor(s.Palette.TextMuted))
					})
				})
			}
		})
	}
	if !editable {
		return
	}
	tagDraft := ui.NewSignal("")
	ui.Row().Children(func() {
		field := ui.TextInput(tagDraft).Placeholder(tr("添加标签")).OnSubmit(func() {
			tag := strings.TrimSpace(tagDraft.Peek())
			tagDraft.Set("")
			if tag != "" {
				r.setAnnotTags(a.Key, append(append([]string{}, a.Tags...), tag))
			}
		})
		field.Style(s.Grow(1), s.FontSize(11)).Label(tr("添加标签"))
		if r.opts.App != nil {
			r.opts.App.trackReaderTextInput(field.Element)
		}
	})
}

func (r *flowReader) annotCardMenu(m *ui.Menu, a *flowAnnot) {
	r.setActive(a.Key)
	targets := r.annotTargets(a.Key)
	if r.canWrite() && !a.External && len(targets) > 0 {
		r.annotColorMenu(m, targets)
		m.Item(tr("加/改评论")).OnClick(func() {
			r.beginComment(a.Key)
		})
		m.Item(tr("删除批注")).OnClick(func() {
			r.askDelete(a.Key)
		})
	}
	m.Item(tr("复制摘录")).OnClick(func() {
		if r.clipboard != nil {
			r.clipboard(a.Text)
		}
		r.setStatus(tr("已复制"))
	})
}

func (r *flowReader) tocList() {
	sg := r.sig()
	ui.Dynamic(func() {
		sg.docRev.Get()
		sg.cur.Get()
		r.scrollState().Y()
		q := strings.ToLower(strings.TrimSpace(sg.tocQ.Get()))
		if len(r.toc) == 0 {
			ui.Text(tr("这本书没有目录")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			return
		}
		active := r.activeTOC()
		for i, e := range r.toc {
			if q != "" && !strings.Contains(strings.ToLower(e.Title), q) {
				continue
			}
			i, e := i, e
			row := ui.Box().Style(
				s.Padding(spaceTight, spaceGroup, spaceTight, spaceGroup+float32(e.Level)*spacePair),
				s.Radius(5),
			).Focusable().Label(trf("目录 %s", e.Title)).OnClick(func() {
				r.tocJump(i)
			})
			if i == active {
				row.Style(s.Background(s.Palette.SurfaceHover))
			}
			row.Children(func() {
				ui.Text(e.Title).Style(s.FontSize(12), s.SingleLine(true), s.TextColor(s.Palette.Text))
			})
		}
	})
}

func (r *flowReader) activeTOC() int {
	active := -1
	top := 0
	if block, _, ok := r.topBlock(); ok {
		top = block
	}
	for i, e := range r.toc {
		if e.Chapter != r.cur {
			continue
		}
		if e.Block >= 0 && e.Block > top {
			continue
		}
		if active < 0 || r.toc[active].Chapter != r.cur {
			active = i
		} else if e.Block >= 0 {
			active = i
		}
	}
	return active
}

func (r *flowReader) tocJump(i int) {
	if i < 0 || i >= len(r.toc) {
		return
	}
	e := r.toc[i]
	r.recordPos()
	if e.Block >= 0 {
		if r.cur != e.Chapter {
			r.cur = e.Chapter
			r.sig().cur.Set(e.Chapter)
		}
		r.marksDirty = true
		r.ensureMarks()
		r.applyPos(flowPos{Chapter: e.Chapter, Block: e.Block})
		bumpRev(r.sig().docRev)
	} else if e.Chapter != r.cur {
		r.setChapter(e.Chapter, e.Anchor)
	} else if e.Anchor != "" {
		ch := r.currentChapter()
		if ch != nil && ch.doc != nil {
			if b := ch.doc.BlockByID(e.Anchor); b >= 0 {
				r.applyPos(flowPos{Chapter: r.cur, Block: b})
			}
		}
	} else {
		r.applyPos(flowPos{Chapter: e.Chapter})
	}
	r.saveState()
}

func (r *flowReader) followLink(href string) {
	href = strings.TrimSpace(href)
	if href == "" {
		return
	}
	if isExternalFlowLink(href) {
		if r.opts.OpenURL != nil {
			r.opts.OpenURL(href)
		}
		return
	}
	if r.kind.singlePage() {
		if strings.HasPrefix(href, "#") {
			ch := r.currentChapter()
			if ch != nil && ch.doc != nil {
				if b := ch.doc.BlockByID(href[1:]); b >= 0 {
					r.recordPos()
					r.applyPos(flowPos{Chapter: 0, Block: b})
				}
			}
			return
		}
		r.openMarkdownLink(href)
		return
	}
	if r.book == nil {
		return
	}
	ch := r.currentChapter()
	base := ""
	if ch != nil {
		base = ch.href
	}
	resolved := r.book.Resolve(base, href)
	spine := r.book.SpineIndexFrom(base, href)
	ci := r.chapterIndexOfSpine(spine)
	anchor := hrefFragment(resolved)
	if ci < 0 {
		if anchor != "" && ch != nil && ch.doc != nil {
			if b := ch.doc.BlockByID(anchor); b >= 0 {
				r.recordPos()
				r.applyPos(flowPos{Chapter: r.cur, Block: b})
			}
		}
		return
	}
	r.setChapter(ci, anchor)
}

func isExternalFlowLink(href string) bool {
	low := strings.ToLower(href)
	if strings.HasPrefix(low, "#") {
		return false
	}
	for _, p := range []string{"http://", "https://", "mailto:", "tel:", "ftp://", "//"} {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}

func (r *flowReader) annotIcon(kind string) string {
	switch kind {
	case "underline":
		return "underline"
	case "note":
		return "sticky-note"
	}
	return "highlighter"
}
