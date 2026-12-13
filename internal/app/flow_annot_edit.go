package app

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"golang.org/x/net/html"
	"gotero/internal/epub"
	"gotero/internal/flowdoc"
	"gotero/internal/reader"
)

const flowCFIConformsTo = "http://www.idpf.org/epub/linking/cfi/epub-cfi.html"

type flowFragmentSelector struct {
	Type       string `json:"type"`
	ConformsTo string `json:"conformsTo"`
	Value      string `json:"value"`
}

func (r *flowReader) canWrite() bool {
	return !r.opts.ReadOnly && r.opts.Store != nil
}

func (r *flowReader) editable(a *flowAnnot) bool {
	return r.canWrite() && a != nil && a.Key == r.active && !a.External
}

func (r *flowReader) toReaderAnnot(a *flowAnnot) reader.Annotation {
	tags := make([]reader.Tag, 0, len(a.Tags))
	for _, t := range a.Tags {
		tags = append(tags, reader.Tag{Tag: t})
	}
	return reader.Annotation{
		Key:     a.Key,
		Version: 0,
		Library: reader.Library{Type: r.opts.LibraryType, ID: r.opts.LibraryID},
		Data: reader.AnnotationData{
			Key:                  a.Key,
			ItemType:             "annotation",
			ParentItem:           r.opts.Key,
			AnnotationType:       a.Type,
			AnnotationText:       a.Text,
			AnnotationComment:    a.Comment,
			AnnotationColor:      a.Color,
			AnnotationPageLabel:  a.Page,
			AnnotationSortIndex:  a.SortIndex,
			AnnotationPosition:   a.Raw,
			AnnotationAuthorName: a.Author,
			AnnotationIsExternal: a.External,
			Tags:                 tags,
			DateAdded:            a.DateAdded,
			DateModified:         a.DateModified,
		},
	}
}

func (r *flowReader) positionForParts(parts []flowSelPart) (position, sortIndex, pageLabel string, ok bool) {
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil || len(parts) == 0 {
		return "", "", "", false
	}
	first, last := parts[0], parts[len(parts)-1]
	from, to := first.DocStart, last.DocEnd
	if to < from {
		from, to = to, from
	}
	if r.kind == flowPDF {
		if r.opts.Reflow != nil && r.opts.Reflow.Position != nil {
			return r.opts.Reflow.Position(parts)
		}
		return "", "", "", false
	}
	if r.kind == flowEPUB {
		if r.book == nil {
			return "", "", "", false
		}
		sn, so, ok1 := ch.doc.NodeAt(from)
		en, eo, ok2 := ch.doc.NodeAt(to)
		if !ok1 || !ok2 {
			return "", "", "", false
		}
		var cfi string
		if from == to {
			cfi = r.book.CFIFromPosition(ch.spine, ch.node, sn, so)
		} else {
			cfi = r.book.CFIFromRange(ch.spine, ch.node, sn, so, en, eo)
		}
		if cfi == "" {
			return "", "", "", false
		}
		raw, err := json.Marshal(flowFragmentSelector{Type: "FragmentSelector", ConformsTo: flowCFIConformsTo, Value: cfi})
		if err != nil {
			return "", "", "", false
		}
		charOff, ok := bodyCharOffset(ch.node, sn, so)
		if !ok {
			charOff = from
		}
		return string(raw), epub.SortIndex(ch.spine, charOff), r.pageLabelFor(ch, from), true
	}
	root := ch.body
	if root == nil {
		root = ch.node
	}
	rng := flowdoc.Range{Start: from, End: to}
	sel, err := ch.doc.SelectorFromRange(root, rng)
	if err != nil {
		return "", "", "", false
	}
	return string(sel), flowdoc.SnapshotSortIndex(root, ch.doc, from), "", true
}

func (r *flowReader) pageLabelFor(ch *flowChapter, docOff int) string {
	if r.book == nil || ch == nil || ch.doc == nil {
		return ""
	}
	pages := r.book.PageList()
	if len(pages) == 0 {
		return ""
	}
	best, bestOff := "", -1
	for _, item := range pages {
		if r.book.SpineIndex(item.Href) != ch.spine {
			continue
		}
		off := 0
		if frag := hrefFragment(item.Href); frag != "" {
			if b := ch.doc.BlockByID(frag); b >= 0 {
				off = ch.doc.Blocks[b].Start
			}
		}
		if off <= docOff && off >= bestOff {
			bestOff, best = off, strings.TrimSpace(item.Title)
		}
	}
	return best
}

func (r *flowReader) annotatedText(parts []flowSelPart) string {
	ch := r.currentChapter()
	if ch == nil || ch.doc == nil {
		return ""
	}
	text := ch.doc.Text()
	sep := "\n\n"
	if r.kind == flowSnapshot {
		sep = "\n"
	}
	var out []string
	for _, p := range parts {
		raw := utf16Slice(text, p.DocStart, p.DocEnd)
		var frag string
		if r.kind == flowSnapshot {
			frag = innerTextFragment(raw)
		} else {
			frag = strings.TrimSpace(collapseSpace(raw))
		}
		if frag == "" {
			continue
		}
		out = append(out, frag)
	}
	return strings.Join(out, sep)
}

func bodyCharOffset(root, target *html.Node, targetOff int) (int, bool) {
	if root == nil || target == nil {
		return 0, false
	}
	count, found := 0, false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found || n == nil {
			return
		}
		if n.Type == html.ElementNode {
			switch strings.ToLower(n.Data) {
			case "head", "script", "style", "template":
				return
			}
		}
		if n.Type == html.TextNode {
			if n == target {
				off := targetOff
				if l := utf16LenString(n.Data); off > l {
					off = l
				}
				if off < 0 {
					off = 0
				}
				count += off
				found = true
				return
			}
			count += utf16LenString(n.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if found {
			return
		}
		switch strings.ToLower(n.Data) {
		case "p", "div", "br", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6":
			count++
		}
	}
	walk(root)
	if !found && target.Type != html.TextNode {
		if first := firstTextNode(target); first != nil {
			return bodyCharOffset(root, first, 0)
		}
	}
	return count, found
}

func firstTextNode(n *html.Node) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.TextNode {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if got := firstTextNode(c); got != nil {
			return got
		}
	}
	return nil
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func innerTextFragment(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = collapseSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

func (r *flowReader) startDraft(kind, color string, parts []flowSelPart) string {
	if !r.canWrite() || len(parts) == 0 {
		return ""
	}
	position, sortIndex, pageLabel, ok := r.positionForParts(parts)
	if !ok {
		return ""
	}
	a := flowAnnot{
		Key:          reader.GenerateKey(),
		Type:         kind,
		Color:        nreaderColorHex(color),
		Raw:          position,
		SortIndex:    sortIndex,
		Page:         pageLabel,
		Author:       r.opts.Author,
		DateAdded:    flowIsoNow(),
		DateModified: flowIsoNow(),
		chapter:      -1,
		draft:        true,
	}
	if kind == "highlight" || kind == "underline" {
		a.Text = r.annotatedText(parts)
	}
	r.annots = append(r.annots, a)
	r.sortAnnots()
	if cur, ok := r.annotByKey(a.Key); ok {
		r.resolveAnnot(cur)
	}
	r.marksDirty = true
	r.ensureMarks()
	r.notifyAnnotsChanged()
	return a.Key
}

func (r *flowReader) updateDraft(key string, parts []flowSelPart) {
	a, ok := r.annotByKey(key)
	if !ok || !a.draft || len(parts) == 0 {
		return
	}
	position, sortIndex, pageLabel, ok := r.positionForParts(parts)
	if !ok {
		return
	}
	a.Raw = position
	a.SortIndex = sortIndex
	a.Page = pageLabel
	if a.Type == "highlight" || a.Type == "underline" {
		a.Text = r.annotatedText(parts)
	}
	a.resolved = false
	a.ok = false
	r.resolveAnnot(a)
	r.marksDirty = true
	r.ensureMarks()
	r.notifyAnnotsChanged()
}

func (r *flowReader) discardDraft() {
	if r.liveKey == "" {
		return
	}
	out := r.annots[:0]
	for _, a := range r.annots {
		if a.Key != r.liveKey {
			out = append(out, a)
		}
	}
	r.annots = out
	r.liveKey = ""
	r.marksDirty = true
	r.ensureMarks()
	r.notifyAnnotsChanged()
}

func (r *flowReader) commitDraft() bool {
	key := r.liveKey
	if key == "" {
		return false
	}
	a, ok := r.annotByKey(key)
	if !ok {
		r.liveKey = ""
		return false
	}
	if !r.canWrite() {
		r.discardDraft()
		return false
	}
	a.draft = false
	a.DateModified = flowIsoNow()
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReaderAnnot(a)); err != nil {
		r.setStatus("保存批注失败：" + err.Error())
		r.discardDraft()
		return false
	}
	r.annotRecord(map[string]*flowAnnot{key: nil})
	r.setActive(key)
	r.liveKey = ""
	r.marksDirty = true
	r.ensureMarks()
	r.notifyAnnotsChanged()
	return true
}

func (r *flowReader) createAnnotationLive(kind, color string, parts []flowSelPart) (string, bool) {
	if !r.canWrite() || len(parts) == 0 {
		return "", false
	}
	position, sortIndex, pageLabel, ok := r.positionForParts(parts)
	if !ok {
		return "", false
	}
	text := ""
	if kind == "highlight" || kind == "underline" {
		text = r.annotatedText(parts)
	}
	a := &flowAnnot{
		Key:          reader.GenerateKey(),
		Type:         kind,
		Color:        nreaderColorHex(color),
		Text:         text,
		Raw:          position,
		SortIndex:    sortIndex,
		Page:         pageLabel,
		Author:       r.opts.Author,
		DateAdded:    flowIsoNow(),
		DateModified: flowIsoNow(),
		chapter:      -1,
	}
	prev := r.annotBefore(a.Key)
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReaderAnnot(a)); err != nil {
		r.setStatus("保存批注失败：" + err.Error())
		return "", false
	}
	r.annots = append(r.annots, *a)
	r.sortAnnots()
	r.resolveAnnot(&r.annots[len(r.annots)-1])
	r.marksDirty = true
	r.ensureMarks()
	r.annotRecord(prev)
	r.notifyAnnotsChanged()
	return a.Key, true
}

func (r *flowReader) updateAnnotationRange(key string, parts []flowSelPart) {
	a, ok := r.annotByKey(key)
	if !ok || !r.canWrite() || a.External {
		return
	}
	position, sortIndex, pageLabel, ok := r.positionForParts(parts)
	if !ok {
		return
	}
	a.Raw = position
	a.SortIndex = sortIndex
	a.Page = pageLabel
	a.DateModified = flowIsoNow()
	if a.Type == "highlight" || a.Type == "underline" {
		a.Text = r.annotatedText(parts)
	}
	a.resolved = false
	a.ok = false
	r.resolveAnnot(a)
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReaderAnnot(a)); err != nil {
		r.setStatus("保存失败：" + err.Error())
		return
	}
	r.marksDirty = true
	r.ensureMarks()
	r.notifyAnnotsChanged()
}

func (r *flowReader) createAnnotation(kind, color string, parts []flowSelPart, withComment bool) bool {
	if !r.canWrite() {
		r.setStatus("这里只能看，不能改批注")
		return false
	}
	if len(parts) == 0 {
		return false
	}
	position, sortIndex, pageLabel, ok := r.positionForParts(parts)
	if !ok {
		r.setStatus("这段文字定位不了")
		return false
	}
	text := ""
	if kind == "highlight" || kind == "underline" {
		text = r.annotatedText(parts)
		if text == "" {
			return false
		}
	}
	a := &flowAnnot{
		Key:          reader.GenerateKey(),
		Type:         kind,
		Color:        nreaderColorHex(color),
		Text:         text,
		Raw:          position,
		SortIndex:    sortIndex,
		Page:         pageLabel,
		Author:       r.opts.Author,
		DateAdded:    flowIsoNow(),
		DateModified: flowIsoNow(),
		chapter:      -1,
	}
	prev := r.annotBefore(a.Key)
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReaderAnnot(a)); err != nil {
		r.setStatus("保存批注失败：" + err.Error())
		return false
	}
	r.annots = append(r.annots, *a)
	r.sortAnnots()
	r.resolveAnnot(&r.annots[len(r.annots)-1])
	r.setActive(a.Key)
	r.clearFlowAnnotSel()
	r.clearSelection()
	r.marksDirty = true
	r.ensureMarks()
	r.annotRecord(prev)
	r.revealAnnotCard(a.Key)
	if withComment {
		r.beginComment(a.Key)
	} else {
		r.wantBodyFocus()
	}
	r.setStatus(fmt.Sprintf("%s已保存", kindName(kind)))
	r.notifyAnnotsChanged()
	r.wake()
	return true
}

func nreaderColorHex(c string) string {
	if hex, ok := reader.ParseAnnotColorHex(c); ok {
		return hex
	}
	return reader.DefaultAnnotColors[0].Value
}

func (r *flowReader) sortAnnots() {
	sort.SliceStable(r.annots, func(i, j int) bool {
		if r.annots[i].SortIndex != r.annots[j].SortIndex {
			return r.annots[i].SortIndex < r.annots[j].SortIndex
		}
		return r.annots[i].Key < r.annots[j].Key
	})
}

func (r *flowReader) annotByKey(key string) (*flowAnnot, bool) {
	for i := range r.annots {
		if r.annots[i].Key == key {
			return &r.annots[i], true
		}
	}
	return nil, false
}

func (r *flowReader) setAnnotColor(key, color string) bool {
	a, ok := r.annotByKey(key)
	if !ok || !r.canWrite() || a.External {
		return false
	}
	prev := r.annotBefore(key)
	a.Color = color
	a.DateModified = flowIsoNow()
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReaderAnnot(a)); err != nil {
		r.setStatus("保存失败：" + err.Error())
		return false
	}
	r.marksDirty = true
	r.ensureMarks()
	r.annotRecord(prev)
	r.notifyAnnotsChanged()
	return true
}

func (r *flowReader) setAnnotComment(key, comment string) bool {
	a, ok := r.annotByKey(key)
	if !ok || !r.canWrite() || a.External {
		return false
	}
	if a.Comment == comment {
		return true
	}
	prev := r.annotBefore(key)
	a.Comment = comment
	a.DateModified = flowIsoNow()
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReaderAnnot(a)); err != nil {
		r.setStatus("保存失败：" + err.Error())
		return false
	}
	r.annotRecord(prev)
	r.notifyAnnotsChanged()
	return true
}

func (r *flowReader) setAnnotTags(key string, tags []string) bool {
	a, ok := r.annotByKey(key)
	if !ok || !r.canWrite() || a.External {
		return false
	}
	clean := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		clean = append(clean, t)
	}
	prev := r.annotBefore(key)
	a.Tags = clean
	a.DateModified = flowIsoNow()
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReaderAnnot(a)); err != nil {
		r.setStatus("保存失败：" + err.Error())
		return false
	}
	r.annotRecord(prev)
	r.notifyAnnotsChanged()
	return true
}

func flowDeleteKey(k ui.KeyEvent) bool {
	return k.Mods == 0 && (k.Key == ui.KeyBackspace || k.Key == ui.KeyDelete)
}

func (r *flowReader) clearFlowAnnotSel() {
	if len(r.annotSelKeys) == 0 {
		return
	}
	r.annotSelKeys = nil
	bumpRev(flowAnnotRevFor(r))
}

func (r *flowReader) wantBodyFocus() {
	r.focusBody = true
	if r.listEl.Valid() {
		r.focusBody = false
		r.listEl.Focus(ui.FocusOptions{PreventScroll: true})
	}
}

func (r *flowReader) deleteSelectedAnnots() bool {
	if !r.canWrite() || r.delAsk {
		return false
	}
	selected := r.annotSelKeys
	if len(selected) == 0 {
		key := r.active
		if key == "" {
			key = r.annotSel
		}
		if key != "" {
			selected = []string{key}
		}
	}
	if len(selected) == 0 {
		return false
	}
	keys := make([]string, 0, len(selected))
	seen := map[string]bool{}
	for _, key := range selected {
		if seen[key] {
			continue
		}
		seen[key] = true
		if a, ok := r.annotByKey(key); ok && !a.External {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return false
	}
	if len(selected) > 1 && len(keys) > 1 {
		r.askDelete(keys...)
		return true
	}
	return r.deleteAnnots(keys) > 0
}

func (r *flowReader) deleteAnnots(keys []string) int {
	if !r.canWrite() {
		r.setStatus("这里只能看，不能改批注")
		return 0
	}
	prev := make(map[string]*flowAnnot, len(keys))
	for _, key := range keys {
		if a, ok := r.annotByKey(key); ok && !a.External {
			prev[key] = flowCloneAnnot(a)
		}
	}
	n := 0
	for _, key := range keys {
		a, ok := r.annotByKey(key)
		if !ok || a.External {
			continue
		}
		if err := r.opts.Store.DeleteAnnotation(context.Background(), key); err != nil {
			r.setStatus("删除失败：" + err.Error())
			delete(prev, key)
			continue
		}
		out := r.annots[:0]
		for _, cur := range r.annots {
			if cur.Key != key {
				out = append(out, cur)
			}
		}
		r.annots = out
		if r.active == key {
			r.setActive("")
		} else if r.annotSel == key {
			r.annotSel = ""
			r.sig().annotSel.Set("")
		}
		if r.commentKey == key {
			r.commentKey = ""
			r.commentDraft = ""
			r.commentFocus = false
			r.popCommentFocus = false
			r.cardCommentFocus = false
			r.sig().commentKey.Set("")
			r.sig().commentDraft.Set("")
		}
		if r.popEditKey == key {
			r.popEditKey = ""
		}
		if r.popFocusKey == key {
			r.popFocusKey = ""
		}
		r.marksDirty = true
		r.ensureMarks()
		n++
	}
	r.pruneFlowAnnotSel()
	if n > 0 {
		r.annotRecord(prev)
		r.setStatus("批注已删除")
		r.notifyAnnotsChanged()
	}
	return n
}

func (r *flowReader) askDelete(keys ...string) {
	if !r.canWrite() || len(keys) == 0 {
		return
	}
	r.delKeys = keys
	r.delAsk = true
	r.sig().delAsk.Set(true)
}

func (r *flowReader) deleteConfirm() {
	sg := r.sig()
	marginAlert(sg.delAsk, "删除批注", "确定要删除选中的批注吗？",
		ui.AlertButton{Label: "取消", OnClick: func() {
			r.delKeys = nil
			r.delAsk = false
		}},
		ui.AlertButton{Label: "删除", Destructive: true, OnClick: func() {
			keys := r.delKeys
			r.delKeys = nil
			r.delAsk = false
			r.deleteAnnots(keys)
		}},
	)
}

func flowCloneAnnot(a *flowAnnot) *flowAnnot {
	if a == nil {
		return nil
	}
	cp := *a
	cp.Tags = append([]string(nil), a.Tags...)
	return &cp
}

func flowAnnotEqual(a, b *flowAnnot) bool {
	x, y := flowCloneAnnot(a), flowCloneAnnot(b)
	if x != nil {
		x.DateModified = ""
	}
	if y != nil {
		y.DateModified = ""
	}
	return reflect.DeepEqual(x, y)
}

func (r *flowReader) annotBefore(key string) map[string]*flowAnnot {
	prev := map[string]*flowAnnot{key: nil}
	if a, ok := r.annotByKey(key); ok {
		prev[key] = flowCloneAnnot(a)
	}
	return prev
}

func (r *flowReader) annotRecord(prev map[string]*flowAnnot) {
	if r.hist.off || !r.canWrite() || len(prev) == 0 {
		return
	}
	changed := false
	for key, old := range prev {
		now, ok := r.annotByKey(key)
		switch {
		case old == nil && ok, old != nil && !ok:
			changed = true
		case old != nil && ok && !flowAnnotEqual(old, now):
			changed = true
		}
		if changed {
			break
		}
	}
	if !changed {
		return
	}
	r.hist.undo = append(r.hist.undo, flowAnnotChange{before: prev})
	if len(r.hist.undo) > 100 {
		r.hist.undo = r.hist.undo[1:]
	}
	r.hist.redo = nil
}

func (r *flowReader) undoAnnot() {
	r.stepAnnotHistory(true)
}

func (r *flowReader) redoAnnot() {
	r.stepAnnotHistory(false)
}

func (r *flowReader) stepAnnotHistory(back bool) {
	if !r.canWrite() {
		return
	}
	from, to := &r.hist.undo, &r.hist.redo
	if !back {
		from, to = to, from
	}
	if len(*from) == 0 {
		return
	}
	point := (*from)[len(*from)-1]
	*from = (*from)[:len(*from)-1]
	keys := make([]string, 0, len(point.before))
	for key := range point.before {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	next := flowAnnotChange{before: map[string]*flowAnnot{}}
	failed := false
	for _, key := range keys {
		next.before[key] = r.annotBefore(key)[key]
		if !r.applyAnnotState(key, point.before[key]) {
			failed = true
		}
	}
	*to = append(*to, next)
	r.sortAnnots()
	r.marksDirty = true
	r.ensureMarks()
	if !failed {
		if back {
			r.setStatus("已撤销")
		} else {
			r.setStatus("已重做")
		}
	}
	r.notifyAnnotsChanged()
}

func (r *flowReader) applyAnnotState(key string, want *flowAnnot) bool {
	if want == nil {
		if _, ok := r.annotByKey(key); !ok {
			return true
		}
		r.hist.off = true
		n := r.deleteAnnots([]string{key})
		r.hist.off = false
		return n > 0
	}
	a := flowCloneAnnot(want)
	a.DateModified = flowIsoNow()
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReaderAnnot(a)); err != nil {
		r.setStatus("撤销失败：" + err.Error())
		return false
	}
	if cur, ok := r.annotByKey(key); ok {
		*cur = *a
	} else {
		r.annots = append(r.annots, *a)
	}
	if r.commentKey == key {
		r.commentDraft = a.Comment
		if r.sigs != nil {
			r.sigs.commentDraft.Set(a.Comment)
		}
	}
	r.setActive(a.Key)
	r.marksDirty = true
	return true
}

func (r *flowReader) revealAnnotCard(key string) {
	if !r.sideOpen || key == "" {
		return
	}
	r.annotScrollTo = key
	r.setSideTab(1)
	if el, ok := r.cardEls[key]; ok && el.Valid() {
		el.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
}

func (r *flowReader) beginComment(key string) {
	a, ok := r.annotByKey(key)
	if !ok {
		return
	}
	if r.active != key {
		r.setActive(key)
	}
	r.resolveAnnot(a)
	sg := r.sig()
	r.commentKey = key
	r.commentDraft = a.Comment
	sg.commentKey.Set(key)
	sg.commentDraft.Set(a.Comment)
	r.revealAnnotCard(key)
	if a.ok && a.chapter == r.cur {
		r.popEditKey, r.popFocusKey = key, key
		if r.popCommentEl.Valid() {
			r.popFocusKey = ""
			r.popCommentEl.Focus()
			r.postUI(func() {
				if r.popCommentEl.Valid() && r.active == key {
					r.popCommentEl.Focus()
				}
			})
		}
		bumpRev(sg.selRev)
	} else {
		r.commentWant = true
		if r.cardCommentEl.Valid() {
			r.commentWant = false
			r.cardCommentEl.Focus()
		}
		bumpRev(sg.annotsRev)
	}
}

func (r *flowReader) commitComment() {
	key := r.commentKey
	if key == "" {
		return
	}
	draft := r.commentDraft
	if r.sigs != nil && r.sigs.commentKey.Peek() == key {
		draft = r.sigs.commentDraft.Peek()
	}
	r.setAnnotComment(key, draft)
	if a, ok := r.annotByKey(key); ok {
		r.commentDraft = a.Comment
		if r.sigs != nil && r.sigs.commentKey.Peek() == key {
			r.sigs.commentDraft.Set(a.Comment)
		}
	}
}
