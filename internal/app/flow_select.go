package app

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
	"gotero/internal/icons"
)

type flowSelPart struct {
	Block    int
	Cell     int
	Start    int
	End      int
	DocStart int
	DocEnd   int
}

type flowParaKey struct {
	Block int
	Cell  int
}

type flowSelSnap struct {
	selecting bool
	texts     []ui.SelectedText
}

func (r *flowReader) hasSelection() bool { return len(r.selRanges) > 0 }

func (r *flowReader) selectionFirstBlock() int {
	first := -1
	for key := range r.selRanges {
		if first < 0 || key.Block < first {
			first = key.Block
		}
	}
	return first
}

func (r *flowReader) selectionParts() []flowSelPart {
	if len(r.selRanges) == 0 {
		return nil
	}
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil {
		return nil
	}
	blocks := ch.doc.Blocks
	keys := make([]flowParaKey, 0, len(r.selRanges))
	for key := range r.selRanges {
		if key.Block >= 0 && key.Block < len(blocks) {
			keys = append(keys, key)
		}
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && paraKeyLess(keys[j], keys[j-1]); j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	var out []flowSelPart
	for _, key := range keys {
		rng := r.selRanges[key]
		_, docAt, ok := r.paraContent(key)
		if !ok || len(docAt) < 2 {
			continue
		}
		start := clampInt(rng[0], 0, len(docAt)-1)
		end := clampInt(rng[1], 0, len(docAt)-1)
		if end <= start {
			continue
		}
		out = append(out, flowSelPart{Block: key.Block, Cell: key.Cell, Start: start, End: end, DocStart: docAt[start], DocEnd: docAt[end]})
	}
	return out
}

func paraKeyLess(a, b flowParaKey) bool {
	if a.Block != b.Block {
		return a.Block < b.Block
	}
	return a.Cell < b.Cell
}

func (r *flowReader) paraContent(key flowParaKey) (string, []int, bool) {
	blocks := r.blocks()
	if key.Block < 0 || key.Block >= len(blocks) {
		return "", nil, false
	}
	b := blocks[key.Block]
	if key.Cell <= 0 {
		text := blockText(b)
		docAt := make([]int, 0, len([]rune(text))+1)
		off := b.Start
		docAt = append(docAt, off)
		for _, ch := range text {
			if ch > 0xFFFF {
				off += 2
			} else {
				off++
			}
			docAt = append(docAt, off)
		}
		return text, docAt, true
	}
	if key.Cell-1 >= len(b.Cells) {
		return "", nil, false
	}
	var sb strings.Builder
	docAt := []int{}
	for _, sp := range b.Cells[key.Cell-1] {
		if sp.Text == "" {
			continue
		}
		off := sp.Start
		for _, ch := range sp.Text {
			docAt = append(docAt, off)
			if ch > 0xFFFF {
				off += 2
			} else {
				off++
			}
		}
		sb.WriteString(sp.Text)
	}
	docAt = append(docAt, docEndOfCell(b.Cells[key.Cell-1]))
	return sb.String(), docAt, true
}

func docEndOfCell(cell []flowdoc.Span) int {
	end := 0
	for _, sp := range cell {
		if sp.Text == "" {
			continue
		}
		if e := sp.Start + utf16LenString(sp.Text); e > end {
			end = e
		}
	}
	return end
}

func runeOffsetToUTF16(s string, runes int) int {
	n, i := 0, 0
	for _, r := range s {
		if i >= runes {
			break
		}
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
		i++
	}
	return n
}

func runeOffsetForUTF16(s string, off int) int {
	if off <= 0 {
		return 0
	}
	units, i := 0, 0
	for _, r := range s {
		w := 1
		if r > 0xFFFF {
			w = 2
		}
		if units+w > off {
			return i
		}
		units += w
		i++
		if units == off {
			return i
		}
	}
	return i
}

func (r *flowReader) selectionPlainText() string {
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil {
		return ""
	}
	text := ch.doc.Text()
	var out []string
	for _, p := range r.selectionParts() {
		frag := strings.TrimSpace(utf16Slice(text, p.DocStart, p.DocEnd))
		if frag != "" {
			out = append(out, frag)
		}
	}
	return strings.Join(out, "\n")
}

func (r *flowReader) copySelection() {
	text := r.selectionPlainText()
	if text == "" {
		return
	}
	if r.clipboard != nil {
		r.clipboard(text)
	}
	r.setStatus(tr("已复制"))
}

func (r *flowReader) clearSelection() {
	r.selRanges = map[flowParaKey][2]int{}
	r.selSuppress = true
	bumpRev(r.sig().selRev)
}

func (r *flowReader) selectionAnchor() (ui.Rect, bool) {
	if len(r.selRanges) > 0 {
		var out ui.Rect
		have := false
		for key := range r.selRanges {
			b, ok := r.frameParaRects[key]
			if !ok || b.W <= 0 || b.H <= 0 {
				continue
			}
			if !have {
				out = b
				have = true
				continue
			}
			x0, y0 := min(out.X, b.X), min(out.Y, b.Y)
			x1, y1 := max(out.X+out.W, b.X+b.W), max(out.Y+out.H, b.Y+b.H)
			out = ui.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
		}
		if have {
			return r.clampAnchorRect(out), true
		}
	}
	block := r.selectionFirstBlock()
	if block < 0 {
		if r.active != "" {
			if a, ok := r.annotByKey(r.active); ok && a.ok && a.chapter == r.cur {
				block = a.block
			}
		}
	}
	if block < 0 {
		return ui.Rect{}, false
	}
	if b, ok := r.frameParaRects[flowParaKey{Block: block}]; ok && b.W > 0 && b.H > 0 {
		return r.clampAnchorRect(b), true
	}
	if r.layout != nil && block < len(r.layout.heights) {
		rect := r.blockRect(block)
		if blocks := r.blocks(); block < len(blocks) {
			top, _, bottom, _ := r.blockPaddingAt(block, blocks[block])
			if rect.H > top+bottom+8 {
				rect.Y += top
				rect.H -= top + bottom
			}
		}
		if rect.W > 0 && rect.H > 0 {
			return r.clampAnchorRect(rect), true
		}
	}
	if rect, ok := r.rowRects[block+1]; ok && rect.W > 0 && rect.H > 0 {
		return r.clampAnchorRect(rect), true
	}
	return ui.Rect{}, false
}

func (r *flowReader) clampAnchorRect(rect ui.Rect) ui.Rect {
	if r.listRect.H <= 0 {
		return rect
	}
	top := max(rect.Y, r.listRect.Y)
	bot := min(rect.Y+rect.H, r.listRect.Y+r.listRect.H)
	if bot <= top {
		if rect.Y < r.listRect.Y {
			return ui.Rect{X: rect.X, Y: r.listRect.Y, W: rect.W, H: min(rect.H, 20)}
		}
		h := min(rect.H, 20)
		return ui.Rect{X: rect.X, Y: r.listRect.Y + r.listRect.H - h, W: rect.W, H: h}
	}
	return ui.Rect{X: rect.X, Y: top, W: rect.W, H: bot - top}
}

const (
	flowBarW = 300
	flowBarH = 34
)

type flowBarKey struct {
	hasSel     bool
	selSig     string
	targetKey  string
	targetType string
	curHex     string
	palette    string
	editable   bool
	trEnabled  bool
	hasApp     bool
	comment    int
	note       string
}

func (r *flowReader) selectionBarPlace(winH float32) (bar ui.Rect, anchorY float32, above, ok bool) {
	if r.encrypted || r.tool != 0 || r.selDrag {
		return ui.Rect{}, 0, false, false
	}
	parts := r.selectionParts()
	if len(parts) == 0 && r.active == "" {
		return ui.Rect{}, 0, false, false
	}
	rect, ok := r.selectionAnchor()
	if !ok {
		return ui.Rect{}, 0, false, false
	}
	bw := r.selBarW
	if bw <= 0 {
		bw = flowBarW
	}
	bh := r.selBarH
	if bh <= 0 || len(parts) > 0 {
		bh = flowBarH
	}
	room := bh
	if len(parts) == 0 && r.active != "" {
		if a, ok := r.annotByKey(r.active); ok && r.editable(a) {
			room = max(bh, annotPopupRoomH)
		}
	}
	x := rect.X + rect.W/2 - bw/2
	if r.listRect.W > 0 {
		x = flowClampF(x, r.listRect.X+8, max(r.listRect.X+8, r.listRect.X+r.listRect.W-8-bw))
	}
	y := rect.Y + rect.H + 8
	viewTop := float32(4)
	viewBot := winH - 6
	if r.listRect.H > 0 {
		viewTop = r.listRect.Y + 4
		viewBot = r.listRect.Y + r.listRect.H - 6
	}
	if len(parts) > 0 {
		if r.listRect.H > 0 && y+flowBarH > viewBot {
			y = max(viewTop, rect.Y-flowBarH-8)
		}
		return ui.Rect{X: x, Y: y, W: bw, H: flowBarH}, rect.Y, false, true
	}
	if viewBot > viewTop && y+room > viewBot && rect.Y-viewTop-8 > viewBot-y {
		top := max(viewTop, rect.Y-bh-8)
		return ui.Rect{X: x, Y: top, W: bw, H: bh}, rect.Y, rect.Y-bh-8 >= viewTop, true
	}
	return ui.Rect{X: x, Y: y, W: bw, H: bh}, rect.Y, false, true
}

func (r *flowReader) selectionBarRect() (ui.Rect, bool) {
	b, _, _, ok := r.selectionBarPlace(0)
	return b, ok
}

func (r *flowReader) selectionBar() {
	c := ui.Current()
	winSize := c.Size()
	sg := r.sig()
	ui.Show(func() bool {
		sg.selRev.Get()
		sg.active.Get()
		sg.tool.Get()
		sg.layoutRev.Get()
		sg.docRev.Get()
		sg.annotsRev.Get()
		r.scrollState().Y()
		r.trAutoTick()
		_, _, _, ok := r.selectionBarPlace(winSize.Get().Height)
		return ok
	}, func() {
		ui.Overlay(func() {
			panel := ui.Column().Style(
				s.Position(s.Absolute),
				s.Dynamic(func() s.Attr {
					sg.selRev.Get()
					sg.active.Get()
					sg.layoutRev.Get()
					sg.docRev.Get()
					r.scrollState().Y()
					winH := winSize.Get().Height
					b, anchorY, above, ok := r.selectionBarPlace(winH)
					if !ok {
						return s.Attr{}
					}
					if above {
						return s.Of(s.Left(b.X), s.Bottom(winH-(anchorY-8)))
					}
					return s.Of(s.Left(b.X), s.Top(b.Y))
				}),
				s.Radius(8), s.Background(s.Palette.Background),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: s.RGBA(0, 0, 0, 0.16)}),
			)
			panel.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
				if (bounds.W > 0 && absF(bounds.W-r.selBarW) > 0.5) || (bounds.H > 0 && absF(bounds.H-r.selBarH) > 0.5) {
					r.selBarW = bounds.W
					r.selBarH = bounds.H
					r.postUI(func() { bumpRev(sg.selRev) })
				}
			})
			panel.Children(func() {
				keyFn := func() flowBarKey {
					sg.selRev.Get()
					sg.active.Get()
					sg.pen.Get()
					sg.annotsRev.Get()
					parts := r.selectionParts()
					palette := r.annotColors()
					if len(parts) > 0 {
						return flowBarKey{
							hasSel:    true,
							selSig:    r.selectionSignature(),
							curHex:    annotColorHexOf(palette, r.pen),
							palette:   fmt.Sprint(palette),
							trEnabled: r.trEnabled(),
							hasApp:    r.opts.App != nil,
						}
					}
					if r.active == "" {
						return flowBarKey{}
					}
					a, ok := r.annotByKey(r.active)
					if !ok {
						return flowBarKey{}
					}
					pk := flowBarKey{
						targetKey:  a.Key,
						targetType: a.Type,
						curHex:     annotColorHexOf(palette, a.Color),
						palette:    fmt.Sprint(palette),
						editable:   r.editable(a),
					}
					switch {
					case pk.editable && (a.Comment == "" || r.popEditKey == a.Key):
						pk.comment = popCommentEdit
					case a.Comment != "":
						pk.comment = popCommentShow
						pk.note = a.Comment
					}
					return pk
				}
				ui.DynamicOn(keyFn, func(pk flowBarKey) {
					if pk.hasSel {
						ui.Row().Style(s.Height(flowBarH-2), s.Padding(0, spaceGroup), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
							r.overlaySelectionActions(r.selectionParts())
						})
						return
					}
					if pk.targetKey == "" {
						return
					}
					var colStyle s.Attr
					if pk.comment != popCommentNone {
						colStyle = s.MinWidth(flowBarW)
					}
					ui.Column().Style(colStyle).Children(func() {
						ui.Row().Style(s.Height(flowBarH-2), s.Padding(0, spaceGroup), s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
							r.overlayAnnotActions(pk)
						})
						switch pk.comment {
						case popCommentEdit:
							ui.Divider()
							ui.Row().Style(s.Padding(spaceGroup, spaceGroup), s.Width(flowBarW)).Children(func() {
								a, _ := r.annotByKey(pk.targetKey)
								r.popupCommentArea(pk.targetKey, a.Comment)
							})
						case popCommentShow:
							ui.Divider()
							draft := sg.commentDraft
							note := ui.ButtonBase().Key("flow-apop-comment-note").Label(tr("批注评论")).Disabled(!pk.editable).
								Style(s.Margin(spaceTight), s.Padding(spaceTight, spaceGroup), s.Gap(spaceTight), s.Radius(6), s.Align(s.Start), s.Width(flowBarW-2*spaceTight))
							if pk.editable {
								note.Style(hoverFade(s.Background(s.Palette.SurfaceHover)))
								note.OnClick(func() {
									r.popEditKey, r.popFocusKey = pk.targetKey, pk.targetKey
									bumpRev(sg.selRev)
								})
							}
							note.Children(func() {
								ui.Icon(icons.Get("pencil")).Style(s.FontSize(11), s.TextColor(marginStyle.Mark), s.Margin(spaceHair, 0, 0, 0), s.NoShrink(true))
								ui.DynamicOn(func() string {
									if d := draft.Get(); r.commentFocus && r.commentKey == pk.targetKey {
										return d
									}
									return pk.note
								}, func(src string) {
									renderCommentMarkdown(src, marginStyle.Mark)
								})
							})
						}
					})
				})
			})
		})
	})
}

func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (r *flowReader) popupCommentArea(key, comment string) {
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
	area.OnTextKey(func(k ui.TextKey) bool {
		if k.Key != ui.KeyEscape {
			return false
		}
		commit(k.Text())
		r.popEditKey = ""
		r.wantBodyFocus()
		bumpRev(sg.selRev)
		return true
	})
	el := area.Element
	if r.opts.App != nil {
		r.opts.App.trackReaderTextInput(el)
	}
	el.OnFocus(func(on bool) {
		r.popCommentFocus = on
		r.commentFocus = r.popCommentFocus || r.cardCommentFocus
		if on {
			r.popEditKey = key
			return
		}
		commit(draft.Peek())
		if r.popEditKey == key {
			r.popEditKey = ""
		}
		bumpRev(sg.selRev)
	})
	if r.popFocusKey == key {
		r.popFocusKey = ""
		end := len([]rune(draft.Peek()))
		el.AutoFocus()
		c.Post(func() {
			if el.Valid() {
				el.Focus()
				area.SetTextSelection(end, end)
			}
		})
	}
	r.popCommentEl = el
	ui.OnCleanup(func() {
		stop()
		if r.popCommentEl == el {
			r.popCommentEl = ui.Element{}
		}
	})
	el.Key("flow-apop-comment-field").Style(s.Width(s.Fill), s.MinHeight(0), s.FontSize(13), s.LineHeight(1.46)).Label(tr("批注评论"))
}

func (r *flowReader) overlaySelectionActions(parts []flowSelPart) {
	annotColorDots(r.annotColors(), r.pen, 16, tr("标记颜色"), true, r.opts.EditColors, func(hex string) {
		r.applyColor(hex, parts, nil)
	})
	ui.Box().Style(s.Width(1), s.Height(18), s.Background(s.Palette.Border), s.Margin(0, spaceTight))
	flowIconButton("underline", tr("下划线")).OnClick(func() {
		r.createAnnotation("underline", r.pen, parts, false)
	})
	barTextButton(tr("加笔记")).OnClick(func() {
		r.createAnnotation("highlight", r.pen, parts, true)
	})
	barTextButton(tr("复制")).OnClick(func() {
		r.copySelection()
	})
	if r.trEnabled() {
		trButton().OnClick(r.translateSelection)
	}
	if r.opts.App != nil {
		barTextButton(tr("加入生词本")).OnClick(r.addToVocab)
	}
}

func (r *flowReader) overlayAnnotActions(pk flowBarKey) {
	target, ok := r.annotByKey(pk.targetKey)
	if !ok {
		return
	}
	edit := r.opts.EditColors
	if !pk.editable {
		edit = nil
	}
	annotColorDots(r.annotColors(), target.Color, 16, tr("标记颜色"), true, edit, func(hex string) {
		if pk.editable {
			r.applyColor(hex, nil, target)
		}
	})
	ui.Box().Style(s.Width(1), s.Height(18), s.Background(s.Palette.Border), s.Margin(0, spaceTight))
	del := barTextButton(tr("删除")).Disabled(!pk.editable)
	if pk.editable {
		del.OnClick(func() {
			r.askDelete(target.Key)
		})
	}
}

func (r *flowReader) applyColor(col string, parts []flowSelPart, target *flowAnnot) {
	r.pickPen(col)
	r.sig().pen.Set(r.pen)
	if target != nil {
		r.setAnnotColor(target.Key, col)
		return
	}
	if len(parts) > 0 {
		r.createAnnotation("highlight", col, parts, false)
	}
}

func barTextButton(label string) ui.Element {
	return ui.ButtonBase().Style(
		s.Padding(spaceTight, spaceGroup), s.Radius(6),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(label).Tooltip(label).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
	})
}

func (r *flowReader) blockAt(x, y float32) (int, bool) {
	if r.listRect.W <= 0 || r.listRect.H <= 0 {
		return -1, false
	}
	winY := r.listRect.Y + y
	for row, rect := range r.rowRects {
		if winY >= rect.Y && winY < rect.Y+rect.H && row >= 1 {
			block := row - 1
			if block >= 0 && block < len(r.blocks()) {
				return block, true
			}
		}
	}
	return -1, false
}

func (r *flowReader) paraAtWindow(winX, winY float32) (flowParaKey, bool) {
	var best flowParaKey
	found := false
	pt := ui.Point{X: winX, Y: winY}
	for key, el := range r.frameParas {
		rect := el.Bounds()
		if rect.W <= 0 || rect.H <= 0 {
			continue
		}
		if rect.Contains(pt) {
			if !found || paraKeyLess(key, best) {
				best, found = key, true
			}
		}
	}
	return best, found
}

func (r *flowReader) paraAtPointer() (flowParaKey, bool) {
	if !r.pointerIn {
		return flowParaKey{}, false
	}
	return r.paraAtWindow(r.listRect.X+r.pointerX, r.listRect.Y+r.pointerY)
}

func (r *flowReader) caretAtWindow(key flowParaKey, winX, winY float32) (int, bool) {
	el, ok := r.frameParas[key]
	if !ok {
		return 0, false
	}
	rect := el.Bounds()
	if rect.W <= 0 || rect.H <= 0 {
		return 0, false
	}
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil || key.Block < 0 || key.Block >= len(ch.doc.Blocks) {
		return 0, false
	}
	b := ch.doc.Blocks[key.Block]
	fg := r.pageForeground()
	var spans []ui.Span
	var align s.Alignment
	var rtl bool
	lineHeight := r.lineHeight()
	if key.Cell > 0 {
		spans, _ = r.tableCellSpans(key.Block, key.Cell-1, b, fg, 1)
		align = r.blockAlign(b)
	} else {
		if b.Kind == flowdoc.KindHeading {
			lineHeight = 1.27
		}
		pieces, _, docAt := r.blockPieces(ch, key.Block, b, fg)
		if b.Marker != "" {
			pieces, _ = r.applyMarker(b, pieces, docAt, nil, fg)
		}
		for _, p := range pieces {
			spans = append(spans, p.spans...)
		}
		align = r.blockAlign(b)
		rtl = b.RTL
	}
	if len(spans) == 0 {
		return 0, false
	}
	lay := ui.ShapeRichTextWith(spans, s.Of(s.Font(flowSerif), s.FontSize(r.fontSize), s.LineHeight(lineHeight)), ui.TextShape{
		Width: rect.W,
		Align: align,
		RTL:   rtl,
	})
	if lay == nil {
		return 0, false
	}
	idx := lay.IndexAt(winX-rect.X, winY-rect.Y)
	if key.Cell == 0 && b.Marker != "" && !b.RTL {
		idx -= len([]rune(b.Marker + " "))
		if idx < 0 {
			idx = 0
		}
	}
	return idx, true
}

func (r *flowReader) annotAtPointer() *flowAnnot {
	key, ok := r.paraAtPointer()
	if !ok {
		return nil
	}
	caret, hasCaret := r.caretAtWindow(key, r.listRect.X+r.pointerX, r.listRect.Y+r.pointerY)
	if !hasCaret {
		return nil
	}
	return r.annotAtCaret(key.Block, caret)
}

func (r *flowReader) annotAtCaret(block, caret int) *flowAnnot {
	blocks := r.blocks()
	if block < 0 || block >= len(blocks) {
		return nil
	}
	blk := blocks[block]
	base := blk.Start
	text := blockText(blk)
	var best *flowAnnot
	bestDist := 1 << 30
	for i := range r.annots {
		a := &r.annots[i]
		r.resolveAnnot(a)
		if !a.ok || a.chapter != r.cur {
			continue
		}
		if a.start == a.end {
			if a.block != block {
				continue
			}
		} else if a.start >= blk.End || a.end <= blk.Start {
			continue
		}
		start := runeOffsetForUTF16(text, max(a.start, base)-base)
		end := runeOffsetForUTF16(text, min(a.end, blk.End)-base)
		if caret >= start && caret <= end {
			return a
		}
		d := start - caret
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			bestDist, best = d, a
		}
	}
	return best
}

func (r *flowReader) bodyContextMenu(m *ui.Menu) {
	if parts := r.selectionParts(); len(parts) > 0 {
		m.Item(tr("复制")).OnClick(func() { r.copySelection() })
		m.Item(tr("高亮")).OnClick(func() { r.createAnnotation("highlight", r.pen, parts, false) })
		m.Item(tr("下划线")).OnClick(func() { r.createAnnotation("underline", r.pen, parts, false) })
		m.Item(tr("加笔记")).OnClick(func() { r.createAnnotation("highlight", r.pen, parts, true) })
		if r.opts.SearchLibrary != nil {
			if text := strings.TrimSpace(r.selectionPlainText()); text != "" {
				m.Item(trf("在文库中搜索「%s」", flowClipText(text, 24))).OnClick(func() {
					r.opts.SearchLibrary(text)
				})
			}
		}
		m.Separator()
	}
	a := r.annotAtPointer()
	if a == nil {
		return
	}
	key := a.Key
	r.postUI(func() { r.setActive(key) })
	if r.canWrite() && !a.External {
		r.annotColorMenu(m, []*flowAnnot{a})
		m.Item(tr("加/改评论")).OnClick(func() {
			r.setActive(key)
			r.beginComment(key)
		})
		m.Item(tr("删除批注")).OnClick(func() {
			r.askDelete(key)
		})
	}
	m.Item(tr("复制摘录")).OnClick(func() {
		if r.clipboard != nil {
			r.clipboard(a.Text)
		}
		r.setStatus(tr("已复制"))
	})
}

func (r *flowReader) pickTool(id int, on bool) {
	r.setStatus("")
	if !on {
		r.setTool(0)
		return
	}
	if parts := r.selectionParts(); len(parts) > 0 {
		switch id {
		case toolHighlight:
			r.createAnnotation("highlight", r.pen, parts, false)
			return
		case toolUnderline:
			r.createAnnotation("underline", r.pen, parts, false)
			return
		}
	}
	r.setTool(id)
	if id == toolNote {
		r.setStatus(tr("点一下正文，在那里放一条便签"))
	}
}

func (r *flowReader) attachBodySelection(root, scrollEl ui.Element) {
	scrollEl.OnPointerMove(func(x, y float32) {
		r.pointerX, r.pointerY, r.pointerIn = x, y, true
	})
	scrollEl.OnHover(func(in bool) {
		if !in {
			r.pointerIn = false
		}
	})
	root.ObserveInput(func(ev ui.InputEvent) {
		switch ev.Kind {
		case ui.InputPointerDown:
			rb := root.Bounds()
			winX, winY := rb.X+ev.X, rb.Y+ev.Y
			if !r.listRect.Contains(ui.Point{X: winX, Y: winY}) {
				return
			}
			r.pointerX, r.pointerY, r.pointerIn = winX-r.listRect.X, winY-r.listRect.Y, true
			if ev.Button == 0 {
				r.onBodyPress()
			}
		case ui.InputPointerUp:
			if ev.Button != 0 {
				return
			}
			rb := root.Bounds()
			winX, winY := rb.X+ev.X, rb.Y+ev.Y
			if ev.Canceled {
				r.cancelBodyPress()
				return
			}
			if r.selDrag {
				r.onBodyRelease(winX, winY)
			}
		}
	})
	ui.WatchFunc(func() flowSelSnap {
		return flowSelSnap{
			selecting: scrollEl.Selecting(),
			texts:     scrollEl.SelectedTexts(),
		}
	}, func(snap, prev flowSelSnap) {
		r.handleSelectionWatch(snap, prev)
	}, nil)
}

func (r *flowReader) onBodyRelease(winX, winY float32) {
	r.releaseSeen = true
	if !r.hasSelection() {
		r.onBodyPressDone(winX, winY)
	}
}

func (r *flowReader) cancelBodyPress() {
	r.pressCanceled = true
	r.pendingPress = 0
	r.releaseSeen = false
	r.selDrag = false
	r.liveTool = 0
	r.liveSig = ""
	r.lastSelSig = ""
	r.discardDraft()
	r.clearSelection()
}

func flowToolKind(tool int) string {
	if tool == toolUnderline {
		return "underline"
	}
	return "highlight"
}

func (r *flowReader) onBodyPress() {
	r.pressCanceled = false
	r.selSuppress = false
	r.selRanges = map[flowParaKey][2]int{}
	r.selDrag = true
	r.setActive("")
	if r.liveKey != "" {
		r.commitDraft()
		r.liveTool = 0
		r.liveSig = ""
	}
	r.releaseSeen = false
	bumpRev(r.sig().selRev)
}

func (r *flowReader) handleSelectionWatch(snap, prev flowSelSnap) {
	if r.pressCanceled {
		return
	}
	r.selDrag = snap.selecting
	if !r.selSuppress {
		if len(snap.texts) > 0 {
			seen := make(map[flowParaKey]bool, len(snap.texts))
			for _, st := range snap.texts {
				key, ok := r.paraKeyByID[st.Element.ID()]
				if !ok || st.End <= st.Start {
					continue
				}
				r.selRanges[key] = [2]int{st.Start, st.End}
				seen[key] = true
			}
			if snap.selecting {
				for key := range r.selRanges {
					if _, mounted := r.frameParas[key]; mounted && !seen[key] {
						delete(r.selRanges, key)
					}
				}
			}
		} else if snap.selecting || (prev.selecting && !snap.selecting) {
			r.selRanges = map[flowParaKey][2]int{}
		}
	}
	sig := r.selectionSignature()
	if sig != r.lastSelSig {
		r.lastSelSig = sig
	}
	if r.releaseSeen || (prev.selecting && !snap.selecting) {
		r.releaseSeen = false
		r.selDrag = false
		if r.liveKey == "" && (r.tool == toolHighlight || r.tool == toolUnderline) && r.hasSelection() {
			if parts := r.selectionParts(); len(parts) > 0 {
				r.liveKey = r.startDraft(flowToolKind(r.tool), r.pen, parts)
			}
		}
		if r.liveKey != "" {
			r.commitDraft()
			r.clearSelection()
			r.liveTool = 0
			r.liveSig = ""
			return
		}
		if !r.hasSelection() && r.pointerIn {
			r.onBodyPressDone(r.listRect.X+r.pointerX, r.listRect.Y+r.pointerY)
		}
		bumpRev(r.sig().selRev)
		return
	}
	if r.tool == 0 || r.tool == toolNote {
		bumpRev(r.sig().selRev)
		return
	}
	if r.selDrag && r.liveTool == 0 {
		r.liveTool = r.tool
	}
	if r.liveTool == 0 || !r.hasSelection() {
		return
	}
	parts := r.selectionParts()
	if len(parts) == 0 {
		return
	}
	if r.liveSig == sig {
		return
	}
	r.liveSig = sig
	if r.liveKey == "" {
		r.liveKey = r.startDraft(flowToolKind(r.liveTool), r.pen, parts)
		return
	}
	r.updateDraft(r.liveKey, parts)
}

func (r *flowReader) onBodyPressDone(winX, winY float32) {
	if r.tool == toolNote {
		if key, ok := r.paraAtWindow(winX, winY); ok {
			caret, _ := r.caretAtWindow(key, winX, winY)
			r.noteAtKey(key, caret)
			r.setTool(0)
		}
		r.selDrag = false
		return
	}
	if r.hasSelection() {
		return
	}
	if key, ok := r.paraAtWindow(winX, winY); ok {
		if caret, ok2 := r.caretAtWindow(key, winX, winY); ok2 {
			if a := r.annotAtCaret(key.Block, caret); a != nil {
				r.revealAnnotCard(a.Key)
				r.setActive(a.Key)
				r.clearFlowAnnotSel()
				r.wantBodyFocus()
			}
		}
	}
}

func (r *flowReader) selectionSignature() string {
	if len(r.selRanges) == 0 {
		return ""
	}
	keys := make([]flowParaKey, 0, len(r.selRanges))
	for key := range r.selRanges {
		keys = append(keys, key)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && paraKeyLess(keys[j], keys[j-1]); j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	var sb strings.Builder
	for _, key := range keys {
		sb.WriteString(strconv.Itoa(key.Block))
		sb.WriteByte('.')
		sb.WriteString(strconv.Itoa(key.Cell))
		sb.WriteByte(':')
		sb.WriteString(strconv.Itoa(r.selRanges[key][0]))
		sb.WriteByte('-')
		sb.WriteString(strconv.Itoa(r.selRanges[key][1]))
		sb.WriteByte(';')
	}
	return sb.String()
}

func (r *flowReader) noteAtKey(key flowParaKey, caret int) {
	text, docAt, ok := r.paraContent(key)
	if !ok || len(docAt) == 0 {
		return
	}
	r.clearSelection()
	at := clampInt(caret, 0, len([]rune(text)))
	off := docAt[clampInt(at, 0, len(docAt)-1)]
	part := flowSelPart{Block: key.Block, Cell: key.Cell, Start: at, End: at, DocStart: off, DocEnd: off}
	r.createAnnotation("note", r.pen, []flowSelPart{part}, true)
}
