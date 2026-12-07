package app

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"sort"
	"strings"

	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
	"gotero/internal/reader"
)

func (r *nativeReader) pageH(page int) float32 {
	if r.doc != nil {
		if sz, err := r.doc.Size(page); err == nil {
			return sz.H
		}
	}
	return 792
}

func (r *nativeReader) loadAnnotations() {
	if r.opts.Store == nil || r.opts.Key == "" {
		return
	}
	list, err := r.opts.Store.Annotations(context.Background(), r.opts.Key)
	if err != nil {
		r.status = "读取批注失败：" + err.Error()
		r.wp3bBump()
		return
	}
	r.annots = r.annots[:0]
	r.resetAnnotHist()
	for _, a := range list {
		r.annots = append(r.annots, r.fromReader(a))
	}
	sort.SliceStable(r.annots, func(i, j int) bool {
		if r.annots[i].SortIndex != r.annots[j].SortIndex {
			return r.annots[i].SortIndex < r.annots[j].SortIndex
		}
		return r.annots[i].Key < r.annots[j].Key
	})
	r.rebuildGroups()
	r.wp3bBump()
}

func (r *nativeReader) fillTexts() {
	if r.fillStarted {
		return
	}
	r.fillStarted = true
	var jobs []nreader.Annotation
	for _, a := range r.annots {
		if a.Text == "" && len(a.Rects) > 0 && (a.Type == nreader.TypeHighlight || a.Type == nreader.TypeUnderline) {
			jobs = append(jobs, a)
		}
	}
	if len(jobs) == 0 || r.tl == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.fillStop = cancel
	notify := r.onResult
	app := r.opts.App
	r.fillWG.Add(1)
	go func() {
		defer r.fillWG.Done()
		changed := false
		for _, a := range jobs {
			if ctx.Err() != nil {
				return
			}
			p, err := r.tl.Page(ctx, a.Page)
			if err != nil {
				continue
			}
			s := p.TextIn(a.Rects)
			if s == "" {
				continue
			}
			r.fillMu.Lock()
			if r.filled == nil {
				r.filled = map[string]string{}
			}
			r.filled[a.Key] = s
			r.fillMu.Unlock()
			changed = true
		}
		if changed {
			if app != nil {
				app.onUI(func() { r.wp3bBump() })
			}
			if notify != nil {
				notify()
			}
		}
	}()
}

func (r *nativeReader) filledText(key string) string {
	r.fillMu.Lock()
	defer r.fillMu.Unlock()
	return r.filled[key]
}

func (r *nativeReader) fromReader(a reader.Annotation) nreader.Annotation {
	page, rects, _ := nreader.ParsePosition(a.Data.AnnotationPosition, float32(0))
	out := nreader.Annotation{
		Key:          a.Key,
		Type:         a.Data.AnnotationType,
		Text:         a.Data.AnnotationText,
		Comment:      a.Data.AnnotationComment,
		Color:        a.Data.AnnotationColor,
		AuthorName:   a.Data.AnnotationAuthorName,
		Page:         page,
		PageLabel:    a.Data.AnnotationPageLabel,
		SortIndex:    a.Data.AnnotationSortIndex,
		Position:     a.Data.AnnotationPosition,
		DateAdded:    a.Data.DateAdded,
		DateModified: a.Data.DateModified,
		External:     a.Data.AnnotationIsExternal,
	}
	for _, t := range a.Data.Tags {
		out.Tags = append(out.Tags, t.Tag)
	}
	if len(rects) > 0 {
		if _, flipped, err := nreader.ParsePosition(a.Data.AnnotationPosition, r.pageH(page)); err == nil {
			out.Rects = flipped
		}
	}
	if out.Type == nreader.TypeInk {
		if _, paths, err := nreader.ParseInkPosition(a.Data.AnnotationPosition, r.pageH(page)); err == nil {
			out.Paths = paths
		}
	}
	if out.Type == nreader.TypeText {
		if tp, err := nreader.ParseTextPosition(a.Data.AnnotationPosition, r.pageH(page)); err == nil {
			out.FontSize, out.Rotation = tp.FontSize, tp.Rotation
			if len(tp.Rects) > 0 {
				out.Rects = tp.Rects
			}
		}
	}
	return out
}

func (r *nativeReader) toReader(a nreader.Annotation) reader.Annotation {
	position := a.Position
	if position == "" {
		switch {
		case len(a.Paths) > 0:
			position = string(nreader.InkPositionJSON(a.Page, a.Paths, r.pageH(a.Page)))
		case len(a.Rects) > 0:
			position = string(nreader.PositionJSON(a.Page, a.Rects, r.pageH(a.Page)))
		default:
			position = `{"pageIndex":0,"rects":[]}`
		}
	}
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
			AnnotationColor:      nreader.ColorHex(a.Color),
			AnnotationPageLabel:  a.PageLabel,
			AnnotationSortIndex:  a.SortIndex,
			AnnotationPosition:   position,
			AnnotationAuthorName: a.AuthorName,
			Tags:                 tags,
			DateAdded:            a.DateAdded,
			DateModified:         a.DateModified,
		},
	}
}

func (r *nativeReader) selectionTarget() (int, []pdfapi.Rect, string, int) {
	if r.sel.Empty() {
		return -1, nil, "", 0
	}
	page := r.sel.From.Page
	rects := r.sel.Rects[page]
	if len(rects) == 0 {
		for p, rs := range r.sel.Rects {
			page, rects = p, rs
			break
		}
	}
	if len(rects) == 0 {
		return -1, nil, "", 0
	}
	return page, rects, r.sel.Text, r.sel.From.Offset
}

func (r *nativeReader) addAnnotation(kind string) {
	r.addAnnotationComment(kind, "")
}

func (r *nativeReader) pageLabelSafe(page int) string {
	if page >= 0 && page < len(r.labels) && r.labels[page] != "" {
		return r.labels[page]
	}
	return fmt.Sprint(page + 1)
}

func (r *nativeReader) addAnnotationComment(kind, comment string) bool {
	if r.opts.ReadOnly {
		r.status = "文档只读"
		r.wp3bBump()
		return false
	}
	if r.opts.Store == nil || r.opts.Key == "" {
		r.status = "没有可写的数据库"
		r.wp3bBump()
		return false
	}
	page, rects, text, offset := r.selectionTarget()
	if page < 0 {
		r.status = "先在页面上拖选文字"
		r.wp3bBump()
		return false
	}
	now := wp3bIsoNow()
	a := nreader.Annotation{
		Key:          reader.GenerateKey(),
		Type:         kind,
		Text:         text,
		Comment:      comment,
		Color:        r.pen,
		AuthorName:   r.opts.Author,
		Page:         page,
		PageLabel:    r.pageLabelSafe(page),
		Rects:        rects,
		DateAdded:    now,
		DateModified: now,
	}
	a.SortIndex = nreader.SortIndex(page, offset, rects)
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		r.status = "保存批注失败: " + err.Error()
		r.wp3bBump()
		return false
	}
	r.annots = append(r.annots, a)
	r.annotRecordCreated(a.Key)
	sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
	r.rebuildGroups()
	r.selectSingleAnnot(a.Key)
	if (kind == nreader.TypeHighlight || kind == nreader.TypeUnderline) && r.wp3bAutoDisableTool(prefAutoDisableTextTool) {
		r.tool = toolSelect
	}
	r.invalidatePage(page)
	r.status = fmt.Sprintf("%s 已写入第 %s 页", kindName(kind), a.PageLabel)
	r.wp3bBump()
	return true
}

func markupAt(annots []nreader.Annotation, page int, pt nreader.Point) (nreader.Annotation, bool) {
	for i := len(annots) - 1; i >= 0; i-- {
		a := annots[i]
		if a.Page != page || (a.Type != nreader.TypeHighlight && a.Type != nreader.TypeUnderline) || len(a.Rects) == 0 {
			continue
		}
		if textRectHit(nreader.MergeLineRects(a.Rects), pt) {
			return a, true
		}
	}
	return nreader.Annotation{}, false
}

func (r *nativeReader) deleteActiveAnnotation() bool {
	if r.active == "" || r.opts.ReadOnly || r.opts.Store == nil || r.annotMenu.delAsk {
		return false
	}
	targets := make([]nreader.Annotation, 0, 1)
	seen := map[string]bool{}
	for _, k := range r.expandCardKeys([]string{r.active}) {
		if a, ok := r.annotationByKey(k); ok && !seen[k] {
			seen[k] = true
			targets = append(targets, a)
		}
	}
	writable := r.annotWritable(targets)
	if len(writable) == 0 {
		return false
	}
	return r.deleteAnnots(annotKeys(writable)) > 0
}

func (r *nativeReader) deleteAnnotation(key string) bool {
	if key == "" {
		return false
	}
	prev := r.annotBefore(key)
	page := -1
	for _, a := range r.annots {
		if a.Key == key {
			page = a.Page
		}
	}
	if r.opts.Store != nil {
		if err := r.opts.Store.DeleteAnnotation(context.Background(), key); err != nil {
			r.status = "删除失败: " + err.Error()
			r.wp3bBump()
			return false
		}
	}
	out := r.annots[:0]
	for _, a := range r.annots {
		if a.Key == key {
			continue
		}
		out = append(out, a)
	}
	r.annots = out
	if r.active == key {
		r.active = ""
	}
	if r.commentKey == key {
		r.commentKey, r.commentDraft, r.commentFocus = "", "", false
	}
	if r.textEditKey == key {
		r.textEditKey, r.textEditDraft = "", ""
		r.textEditFocus, r.textEditShown = false, false
		r.wp3bSigs().textEditDraft.Set("")
	}
	if r.annotMenu.textKey == key {
		r.annotMenu.textKey, r.annotMenu.textDraft = "", ""
		r.annotMenu.textFocus, r.annotMenu.textShown = false, false
		r.wp3bSigs().annotTextDraft.Set("")
	}
	r.annotSel.remove(key)
	r.rebuildGroups()
	r.invalidatePage(page)
	r.status = "批注已删除"
	r.annotRecord(prev)
	r.wp3bBump()
	return true
}

func (r *nativeReader) setComment(key, comment string) {
	for i := range r.annots {
		if r.annots[i].Key == key {
			if r.annots[i].Comment == comment {
				return
			}
			prev := r.annotBefore(key)
			old := r.annots[i]
			r.annots[i].Comment = comment
			r.annots[i].DateModified = wp3bIsoNow()
			if r.opts.Store != nil {
				if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r.annots[i])); err != nil {
					r.annots[i] = old
					r.status = "保存失败: " + err.Error()
					r.wp3bBump()
					return
				}
			}
			r.invalidatePage(r.annots[i].Page)
			r.status = "批注已更新"
			r.annotRecord(prev)
			r.wp3bBump()
			return
		}
	}
}

func (r *nativeReader) setTags(key string, tags []string) {
	clean := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		clean = append(clean, tag)
	}
	prev := r.annotBefore(key)
	for i := range r.annots {
		if r.annots[i].Key == key {
			old := r.annots[i]
			r.annots[i].Tags = clean
			r.annots[i].DateModified = wp3bIsoNow()
			if r.opts.Store != nil {
				if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r.annots[i])); err != nil {
					r.annots[i] = old
					r.status = "保存失败: " + err.Error()
					r.wp3bBump()
					return
				}
			}
			r.invalidatePage(r.annots[i].Page)
			r.status = "标签已更新"
			r.annotRecord(prev)
			r.wp3bBump()
			return
		}
	}
}

func (r *nativeReader) setColor(key, color string) {
	for _, k := range r.cardMemberKeys(key) {
		r.setColorOne(k, color)
	}
	r.wp3bBump()
}

func (r *nativeReader) setColorOne(key, color string) {
	prev := r.annotBefore(key)
	for i := range r.annots {
		if r.annots[i].Key == key {
			if nreader.ColorHex(r.annots[i].Color) == nreader.ColorHex(color) {
				return
			}
			old := r.annots[i]
			r.annots[i].Color = color
			r.annots[i].DateModified = wp3bIsoNow()
			if r.opts.Store != nil {
				if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(r.annots[i])); err != nil {
					r.annots[i] = old
					r.status = "保存失败: " + err.Error()
					return
				}
			}
			r.invalidatePage(r.annots[i].Page)
			r.annotRecord(prev)
			return
		}
	}
}

func kindName(kind string) string {
	switch kind {
	case nreader.TypeHighlight:
		return "高亮"
	case nreader.TypeUnderline:
		return "下划线"
	case nreader.TypeNote:
		return "便签"
	case nreader.TypeImage:
		return "图片区域"
	case nreader.TypeInk:
		return "墨迹"
	case nreader.TypeText:
		return "文本批注"
	}
	return strings.TrimSpace(kind)
}

func (r *nativeReader) annotationByKey(key string) (nreader.Annotation, bool) {
	for _, a := range r.annots {
		if a.Key == key {
			return a, true
		}
	}
	return nreader.Annotation{}, false
}

type imageStore interface {
	SaveAnnotationImage(ctx context.Context, key string, png []byte) error
}

func (r *nativeReader) saveInk(page int, paths [][]nreader.Point) {
	if r.opts.Store == nil || r.opts.Key == "" || r.opts.ReadOnly {
		r.status = "没有可写的数据库"
		r.wp3bBump()
		return
	}
	now := wp3bIsoNow()
	a := nreader.Annotation{
		Key:          reader.GenerateKey(),
		Type:         nreader.TypeInk,
		Color:        r.pen,
		AuthorName:   r.opts.Author,
		Page:         page,
		PageLabel:    r.pageLabelSafe(page),
		Paths:        paths,
		Position:     string(inkPositionWidth(nreader.Annotation{Page: page, Paths: paths}, r.pageH(page), r.inkWidthDefault())),
		DateAdded:    now,
		DateModified: now,
	}
	bounds := a.InkBounds()
	a.SortIndex = nreader.SortIndex(page, 0, []pdfapi.Rect{bounds})
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		r.status = "保存墨迹失败: " + err.Error()
		r.wp3bBump()
		return
	}
	r.annots = append(r.annots, a)
	r.annotRecordCreated(a.Key)
	sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
	r.rebuildGroups()
	r.active = a.Key
	r.invalidatePage(page)
	r.status = "墨迹已保存"
	r.wp3bBump()
}

func (r *nativeReader) saveImageRegion(page int, rect pdfapi.Rect) {
	if r.opts.Store == nil || r.opts.Key == "" || r.opts.ReadOnly {
		r.status = "没有可写的数据库"
		r.wp3bBump()
		return
	}
	img, err := pdfapi.RenderTo(context.Background(), r.doc, pdfapi.RenderRequest{Page: page, Scale: 2, Area: rect})
	if err != nil {
		r.status = "截取失败: " + err.Error()
		r.wp3bBump()
		return
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		r.status = "编码失败: " + err.Error()
		r.wp3bBump()
		return
	}
	key := reader.GenerateKey()
	if is, ok := r.opts.Store.(imageStore); ok {
		if err := is.SaveAnnotationImage(context.Background(), key, buf.Bytes()); err != nil {
			r.status = "图片保存失败: " + err.Error()
			r.wp3bBump()
			return
		}
	}
	now := wp3bIsoNow()
	a := nreader.Annotation{
		Key:          key,
		Type:         nreader.TypeImage,
		Color:        r.pen,
		AuthorName:   r.opts.Author,
		Page:         page,
		PageLabel:    r.pageLabelSafe(page),
		Rects:        []pdfapi.Rect{rect},
		DateAdded:    now,
		DateModified: now,
	}
	a.SortIndex = nreader.SortIndex(page, 0, a.Rects)
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		r.status = "保存图片批注失败: " + err.Error()
		r.wp3bBump()
		return
	}
	r.annots = append(r.annots, a)
	r.annotRecordCreated(a.Key)
	sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
	r.rebuildGroups()
	r.active = a.Key
	if r.wp3bAutoDisableTool(prefAutoDisableImageTool) {
		r.tool = toolSelect
	}
	r.status = fmt.Sprintf("已截取 %.0f×%.0f 的区域", rect.W(), rect.H())
	r.wp3bBump()
}

func (r *nativeReader) addNoteAt(page int, pt nreader.Point) {
	if r.opts.Store == nil || r.opts.Key == "" || r.opts.ReadOnly {
		r.status = "没有可写的数据库"
		r.wp3bBump()
		return
	}
	now := wp3bIsoNow()
	rect := pdfapi.Rect{X0: pt.X - 11, Y0: pt.Y - 11, X1: pt.X + 11, Y1: pt.Y + 11}
	a := nreader.Annotation{
		Key:          reader.GenerateKey(),
		Type:         nreader.TypeNote,
		Color:        r.pen,
		AuthorName:   r.opts.Author,
		Page:         page,
		PageLabel:    r.pageLabelSafe(page),
		Rects:        []pdfapi.Rect{rect},
		DateAdded:    now,
		DateModified: now,
	}
	a.SortIndex = nreader.SortIndex(page, 0, a.Rects)
	if err := r.opts.Store.SaveAnnotation(context.Background(), r.toReader(a)); err != nil {
		r.status = "保存便签失败: " + err.Error()
		r.wp3bBump()
		return
	}
	r.annots = append(r.annots, a)
	r.annotRecordCreated(a.Key)
	sort.SliceStable(r.annots, func(i, j int) bool { return r.annots[i].SortIndex < r.annots[j].SortIndex })
	r.rebuildGroups()
	r.active = a.Key
	r.sideOpen, r.sideTab = true, 2
	if r.wp3bAutoDisableTool(prefAutoDisableNoteTool) {
		r.tool = toolSelect
	}
	r.status = "便签已加在第 " + a.PageLabel + " 页"
	r.wp3bBump()
}
