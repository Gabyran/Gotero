package app

import (
	"encoding/json"
	"errors"
	"strings"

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
		r.status = "这条批注找不到原位置"
		return
	}
	r.recordPos()
	r.annotSel = a.Key
	r.active = a.Key
	r.annotScrollTo = a.Key
	r.applyPos(flowPos{Chapter: a.chapter, Block: a.block})
}

func (r *flowReader) annotList(c *ui.Context) {
	t := c.Theme()
	if len(r.annots) == 0 {
		ui.Text(c, "还没有批注").FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, "拖选文字，或者用工具栏上的批注工具").FontSize(11).TextColor(t.TextMuted)
		return
	}
	if r.commentKey != "" && r.commentKey != r.active && r.commentFocus {
		r.commitComment()
	}
	q := strings.ToLower(strings.TrimSpace(r.annotQ))
	palette := r.annotColors()
	r.pruneFlowAnnotSel()
	shown := 0
	for i := range r.annots {
		a := &r.annots[i]
		if q != "" && !strings.Contains(strings.ToLower(a.Text+" "+a.Comment), q) {
			continue
		}
		if !annotColorMatches(r.annotSelColors, palette, a.Color) {
			continue
		}
		shown++
		r.resolveAnnot(a)
		col := flowAnnotColor(a.Color, t.Dark)
		card := ui.Column(c).Radius(8).Border(1, t.Border).Background(t.Background).Focusable().Label("批注 " + a.Key)
		if r.annotSel == a.Key || r.active == a.Key || r.flowAnnotSelected(a.Key) {
			card.Border(2, t.Accent)
		}
		if r.annotScrollTo == a.Key {
			card.ScrollIntoView()
		}
		editable := r.editable(a)
		card.PopoverMenu(func(m *ui.Menu) { r.annotCardMenu(m, a) })
		card.Children(func() {
			ui.Row(c).Padding(4, 8).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Get(flowAnnotIcon(a.Type))).FontSize(14).TextColor(col)
				ui.Text(c, annotKindName(a.Type)).FontSize(11).TextColor(t.TextMuted)
				ui.Spacer(c)
				if barTextButton(c, "定位").Clicked() {
					r.annotJump(a)
				}
				if editable && flatIcon(c, "x", "删除批注").Clicked() {
					r.askDelete(a.Key)
				}
			})
			ui.Divider(c)
			ui.Column(c).Padding(8, 10).Gap(6).Children(func() {
				if a.Text != "" {
					ui.Row(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
						ui.Box(c).Width(3).Radius(1.5).Background(col)
						ui.Text(c, clipText(collapseSpace(a.Text), 320)).FontSize(12).Grow(1)
					})
				}
				if a.Type == "note" {
					ui.Text(c, "便签").FontSize(12).TextColor(t.TextMuted)
				}
				if a.outside {
					ui.Text(c, "在正文以外的区域").FontSize(11).TextColor(t.TextMuted)
				} else if !a.ok {
					ui.Text(c, "找不到原位置").FontSize(11).TextColor(t.TextMuted)
				}
				if editable {
					if r.commentKey != a.Key {
						r.commentKey, r.commentDraft = a.Key, a.Comment
					}
					field := ui.TextInput(c, &r.commentDraft).Grow(1).Placeholder("添加评论…").Label("批注评论")
					if r.commentWant {
						r.commentWant = false
						field.Focus()
					}
					if field.Submitted() {
						r.setAnnotComment(a.Key, r.commentDraft)
						r.commentKey = ""
						r.commentFocus = false
					}
					if field.Focused() {
						r.commentFocus = true
					} else if r.commentFocus {
						r.setAnnotComment(a.Key, r.commentDraft)
						r.commentKey = ""
						r.commentFocus = false
					}
				} else if a.Comment != "" {
					ui.Text(c, clipText(a.Comment, 320)).FontSize(12).TextColor(t.Text)
				}
				if editable || (r.canWrite() && !a.External && r.flowAnnotSelected(a.Key)) {
					ui.Row(c).Wrap().Gap(5).AlignItems(ui.Center).Children(func() {
						annotColorDots(c, palette, a.Color, 14, "批注颜色", false, nil, func(hex string) {
							keys := []string{a.Key}
							if r.flowAnnotSelected(a.Key) && len(r.annotSelKeys) > 1 {
								keys = append([]string(nil), r.annotSelKeys...)
							}
							r.recolorAnnots(keys, hex)
							r.pickPen(hex)
						})
					})
				}
				r.tagRow(c, a, editable)
			})
		})
		if card.Clicked() {
			if mods := card.ClickModifiers(); mods&(ui.Cmd|ui.Ctrl) != 0 {
				r.toggleFlowAnnotSel(a.Key)
			} else {
				r.annotSelKeys = nil
				if r.annotSel != a.Key {
					r.annotJump(a)
				}
				if r.active != a.Key {
					r.active = a.Key
					r.annotSel = a.Key
				}
			}
		}
	}
	r.annotScrollTo = ""
	if shown == 0 {
		ui.Text(c, "没有符合条件的批注").FontSize(12).TextColor(t.TextMuted)
	}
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
		return "高亮"
	case "underline":
		return "下划线"
	case "note":
		return "便签"
	}
	return kind
}

func (r *flowReader) tagRow(c *ui.Context, a *flowAnnot, editable bool) {
	t := c.Theme()
	if editable && r.tagKey != a.Key {
		r.tagKey, r.tagDraft = a.Key, ""
	}
	if len(a.Tags) > 0 {
		ui.Row(c).Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
			for _, tag := range a.Tags {
				chip := ui.Row(c).Padding(1, 5).Gap(3).Radius(4).Background(t.SurfaceHover).AlignItems(ui.Center)
				chip.Children(func() {
					ui.Icon(c, icons.Get("tag")).FontSize(9).TextColor(t.TextMuted)
					ui.Text(c, tag).FontSize(11).TextColor(t.TextMuted).SingleLine()
					if !editable {
						return
					}
					rm := ui.ButtonBase(c).Padding(0).Size(12, 12).Radius(6).Label("移除标签 " + tag).Tooltip("移除标签 " + tag)
					hovered := rm.Hovered()
					if hovered {
						rm.Background(t.SurfacePressed)
					}
					hoverFade(rm, hovered)
					rm.Children(func() {
						ui.Icon(c, icons.Get("x")).FontSize(8).TextColor(t.TextMuted)
					})
					if rm.Clicked() {
						out := make([]string, 0, len(a.Tags))
						for _, cur := range a.Tags {
							if cur != tag {
								out = append(out, cur)
							}
						}
						r.setAnnotTags(a.Key, out)
					}
				})
			}
		})
	}
	if !editable {
		return
	}
	ui.Row(c).Children(func() {
		field := ui.TextInput(c, &r.tagDraft).Grow(1).FontSize(11).Placeholder("添加标签").Label("添加标签")
		if field.Submitted() {
			tag := strings.TrimSpace(r.tagDraft)
			r.tagDraft = ""
			if tag != "" {
				r.setAnnotTags(a.Key, append(append([]string{}, a.Tags...), tag))
			}
		}
	})
}

func (r *flowReader) annotCardMenu(m *ui.Menu, a *flowAnnot) {
	r.active = a.Key
	r.annotSel = a.Key
	targets := r.annotTargets(a.Key)
	if r.canWrite() && !a.External && len(targets) > 0 {
		r.annotColorMenu(m, targets)
		if m.Item("加/改评论").Chosen() {
			r.beginComment(a.Key)
		}
		if m.Item("删除批注").Chosen() {
			r.askDelete(a.Key)
		}
	}
	if m.Item("复制摘录").Chosen() {
		if r.clipboard != nil {
			r.clipboard(a.Text)
		}
		r.status = "已复制"
	}
}

func (r *flowReader) tocList(c *ui.Context) {
	t := c.Theme()
	if len(r.toc) == 0 {
		ui.Text(c, "这本书没有目录").FontSize(11).TextColor(t.TextMuted)
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.tocQ))
	active := r.activeTOC()
	for i, e := range r.toc {
		if q != "" && !strings.Contains(strings.ToLower(e.Title), q) {
			continue
		}
		row := ui.Box(c).Padding(4, 6).Radius(5).Focusable().Label("目录 " + e.Title)
		row.Padding(0, 0, 0, float32(e.Level)*10)
		if i == active {
			row.Background(t.SurfaceHover)
		}
		row.Children(func() {
			ui.Text(c, e.Title).FontSize(12).SingleLine().TextColor(t.Text)
		})
		if row.Clicked() {
			r.tocJump(i)
		}
	}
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
		r.cur = e.Chapter
		r.marksDirty = true
		r.applyPos(flowPos{Chapter: e.Chapter, Block: e.Block})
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
