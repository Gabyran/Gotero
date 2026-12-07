package app

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"gotero/internal/flowdoc"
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

func (r *flowReader) captureSelection(key flowParaKey, el ui.Element) {
	anchor, caret := el.TextAnchorCaret()
	if anchor == caret {
		r.frameCaret[key] = anchor
		if r.selDrag {
			delete(r.selRanges, key)
		}
		return
	}
	if anchor > caret {
		anchor, caret = caret, anchor
	}
	r.frameSel[key] = [2]int{anchor, caret}
	if r.selSuppress {
		return
	}
	r.selRanges[key] = [2]int{anchor, caret}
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
	r.status = "已复制"
}

func (r *flowReader) clearSelection() {
	r.selRanges = map[flowParaKey][2]int{}
	r.selSuppress = true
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

func (r *flowReader) selectionBarRect() (ui.Rect, bool) {
	if r.encrypted || r.tool != 0 || r.selDrag {
		return ui.Rect{}, false
	}
	parts := r.selectionParts()
	if len(parts) == 0 && r.active == "" {
		return ui.Rect{}, false
	}
	rect, ok := r.selectionAnchor()
	if !ok {
		return ui.Rect{}, false
	}
	bw := r.selBarW
	if bw <= 0 {
		bw = flowBarW
	}
	x := rect.X + rect.W/2 - bw/2
	if r.listRect.W > 0 {
		x = clampF(x, r.listRect.X+8, max(r.listRect.X+8, r.listRect.X+r.listRect.W-8-bw))
	}
	y := rect.Y + rect.H + 8
	if r.listRect.H > 0 && y+flowBarH > r.listRect.Y+r.listRect.H-6 {
		y = max(r.listRect.Y+4, rect.Y-flowBarH-8)
	}
	return ui.Rect{X: x, Y: y, W: bw, H: flowBarH}, true
}

func (r *flowReader) selectionBar(c *ui.Context) {
	r.trAutoTick(c)
	bar, ok := r.selectionBarRect()
	if !ok {
		return
	}
	parts := r.selectionParts()
	ui.Overlay(c, func() {
		panel := ui.Row(c).Absolute().Left(bar.X).Top(bar.Y).Height(flowBarH).Padding(0, 6).Gap(4).
			AlignItems(ui.Center).Radius(8).Background(c.Theme().Background).
			Border(1, c.Theme().Border).Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.16))
		panel.DrawOver(func(_ *ui.Painter, bounds ui.Rect) {
			if bounds.W > 0 {
				r.selBarW = bounds.W
			}
		})
		panel.Children(func() {
			r.overlayActions(c, parts)
		})
	})
}

func (r *flowReader) overlayActions(c *ui.Context, parts []flowSelPart) {
	var target *flowAnnot
	if len(parts) == 0 && r.active != "" {
		target, _ = r.annotByKey(r.active)
	}
	cur := r.pen
	if target != nil {
		cur = target.Color
	}
	annotColorDots(c, r.annotColors(), cur, 16, "标记颜色", true, r.opts.EditColors, func(hex string) {
		r.applyColor(hex, parts, target)
	})
	ui.Box(c).Size(1, 18).Background(c.Theme().Border).Margin(0, 3)
	if len(parts) > 0 {
		if iconButton(c, "underline", "下划线").Clicked() {
			r.createAnnotation("underline", r.pen, parts, false)
		}
		if barTextButton(c, "加笔记").Clicked() {
			r.createAnnotation("highlight", r.pen, parts, true)
			return
		}
		if barTextButton(c, "复制").Clicked() {
			r.copySelection()
		}
		if r.trEnabled() && trButton(c).Clicked() {
			r.translateSelection()
		}
		if r.opts.App != nil && barTextButton(c, "加入生词本").Clicked() {
			r.addToVocab()
		}
		return
	}
	if target == nil {
		return
	}
	if iconButton(c, "notebook-pen", "评论").Clicked() {
		r.beginComment(target.Key)
		r.sideOpen, r.sideTab = true, 1
	}
	if barTextButton(c, "删除").Clicked() {
		r.askDelete(target.Key)
	}
}

func (r *flowReader) applyColor(col string, parts []flowSelPart, target *flowAnnot) {
	r.pickPen(col)
	if target != nil {
		r.setAnnotColor(target.Key, col)
		return
	}
	if len(parts) > 0 {
		r.createAnnotation("highlight", col, parts, false)
	}
}

func barTextButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Padding(4, 8).Radius(6).Label(label).Tooltip(label)
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.Text)
	})
	return b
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

func (r *flowReader) paraAtPointer() (flowParaKey, bool) {
	if !r.pointerIn {
		return flowParaKey{}, false
	}
	winX, winY := r.listRect.X+r.pointerX, r.listRect.Y+r.pointerY
	var best flowParaKey
	found := false
	for key, el := range r.frameParas {
		rect := el.Bounds()
		if rect.W <= 0 || rect.H <= 0 {
			continue
		}
		if winX >= rect.X && winX < rect.X+rect.W && winY >= rect.Y && winY < rect.Y+rect.H {
			if !found || paraKeyLess(key, best) {
				best, found = key, true
			}
		}
	}
	return best, found
}

func (r *flowReader) annotAtPointer() *flowAnnot {
	key, ok := r.paraAtPointer()
	if !ok {
		return nil
	}
	caret, hasCaret := r.frameCaret[key]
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
	base := blocks[block].Start
	text := blockText(blocks[block])
	var best *flowAnnot
	bestDist := 1 << 30
	for i := range r.annots {
		a := &r.annots[i]
		r.resolveAnnot(a)
		if !a.ok || a.chapter != r.cur || a.block != block {
			continue
		}
		start := runeOffsetForUTF16(text, a.start-base)
		end := runeOffsetForUTF16(text, a.end-base)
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
		if m.Item("复制").Chosen() {
			r.copySelection()
		}
		if m.Item("高亮").Chosen() {
			r.createAnnotation("highlight", r.pen, parts, false)
		}
		if m.Item("下划线").Chosen() {
			r.createAnnotation("underline", r.pen, parts, false)
		}
		if m.Item("加笔记").Chosen() {
			r.createAnnotation("highlight", r.pen, parts, true)
		}
		if r.opts.SearchLibrary != nil {
			if text := strings.TrimSpace(r.selectionPlainText()); text != "" {
				if m.Item("在文库中搜索「" + clipText(text, 24) + "」").Chosen() {
					r.opts.SearchLibrary(text)
				}
			}
		}
		m.Separator()
	}
	a := r.annotAtPointer()
	if a == nil {
		return
	}
	r.active = a.Key
	r.annotSel = a.Key
	if r.canWrite() && !a.External {
		r.annotColorMenu(m, []*flowAnnot{a})
		if m.Item("加/改评论").Chosen() {
			r.beginComment(a.Key)
			r.sideOpen, r.sideTab = true, 1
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

func (r *flowReader) pickTool(id int, on bool) {
	r.status = ""
	if !on {
		r.tool = 0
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
	r.tool = id
	if id == toolNote {
		r.status = "点一下正文，在那里放一条便签"
	}
}

func (r *flowReader) autoScrollBody() {
	if !r.selDrag || !r.pointerIn || r.listRect.H <= 0 {
		return
	}
	const edge = 30
	y := r.pointerY
	var dy float32
	switch {
	case y < edge:
		dy = -max(4, (edge-y)*0.6)
	case y > r.listRect.H-edge:
		dy = max(4, (y-(r.listRect.H-edge))*0.6)
	}
	if dy != 0 {
		r.scroll.Y = clampF(r.scroll.Y+dy, 0, r.scroll.MaxY)
	}
}

func (r *flowReader) attachInput(c *ui.Context, el ui.Element) {
	el.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown:
			if ev.Button == 0 {
				r.onBodyPress(c, ev)
			}
		case ui.InputPointerMove:
			if ev.Button < 0 && r.selDrag {
				r.onBodyRelease()
			}
		}
		return false
	})
}

func (r *flowReader) onBodyRelease() { r.releaseSeen = true }

func (r *flowReader) cancelBodyPress() {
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

func (r *flowReader) onBodyPress(c *ui.Context, ev ui.InputEvent) {
	if r.hasSelection() {
		r.releaseSeen = true
	}
	r.selSuppress = false
	r.selRanges = map[flowParaKey][2]int{}
	r.selDrag = true
	r.active = ""
	r.annotSel = ""
	if r.liveKey != "" {
		r.commitDraft()
		r.liveTool = 0
		r.liveSig = ""
	}
	r.pendingPress = 2
	r.releaseSeen = false
}

func (r *flowReader) bodyPointerTick(c *ui.Context, el ui.Element) {
	x, y, over := el.PointerPosition()
	r.pointerX, r.pointerY, r.pointerIn = x, y, over
	if r.pendingPress > 0 {
		r.pendingPress--
		if r.pendingPress == 0 {
			r.onBodyPressDone(c)
		}
		return
	}
	sig := r.selectionSignature()
	if sig != r.lastSelSig {
		r.lastSelSig = sig
	}
	if r.releaseSeen {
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
	}
	if r.tool == 0 || r.tool == toolNote {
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

func (r *flowReader) onBodyPressDone(c *ui.Context) {
	if r.tool == toolNote {
		if key, ok := r.paraAtPointer(); ok {
			caret, ok2 := r.frameCaret[key]
			if !ok2 {
				caret = 0
			}
			r.noteAtKey(key, caret)
			r.tool = 0
		}
		r.selDrag = false
		return
	}
	if r.hasSelection() {
		return
	}
	if key, ok := r.paraAtPointer(); ok {
		if caret, ok2 := r.frameCaret[key]; ok2 {
			if a := r.annotAtCaret(key.Block, caret); a != nil {
				r.active = a.Key
				r.annotSel = a.Key
				r.annotSelKeys = nil
				r.annotScrollTo = a.Key
				r.sideOpen, r.sideTab = true, 1
				r.focusBody = true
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
