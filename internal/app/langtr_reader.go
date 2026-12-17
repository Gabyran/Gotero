package app

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/nreader"
	"gotero/internal/vocab"
)

func (r *nativeReader) trEnabled() bool {
	return r.opts.Translate != nil && prefFuncFeatureOn(r.opts.Pref, prefTranslateOn, true)
}

func (r *nativeReader) vocabEnabled() bool {
	if r.opts.App != nil {
		return r.opts.App.vocabOn()
	}
	return prefFuncFeatureOn(r.opts.Pref, prefVocabOn, true)
}

func (r *nativeReader) trAutoPref() bool {
	if r.opts.Pref == nil {
		return false
	}
	return prefBool(r.opts.Pref(prefTrAuto, ""), false)
}

func (r *nativeReader) canSetTrAuto() bool {
	return (r.opts.App != nil && r.opts.App.st != nil) || r.opts.PrefSet != nil
}

func (r *nativeReader) setTrAutoPref(on bool) {
	if r.opts.App != nil && r.opts.App.st != nil {
		r.opts.App.setBoolPref(prefTrAuto, on)
	} else if r.opts.PrefSet != nil {
		_ = r.opts.PrefSet(prefTrAuto, strconv.FormatBool(on))
	}
	r.tr.bump()
	r.changed()
}

func (r *nativeReader) trFontScalePref() float32 {
	if r.opts.Pref == nil {
		return 1.0
	}
	return trFontScaleFactor(r.opts.Pref(prefTrFontScale, ""))
}

func (r *nativeReader) pageBodyFontPt(page int) float32 {
	if r.tl == nil || page < 0 || page >= r.pages {
		return 11.5
	}
	pt, err := r.tl.Page(context.Background(), page)
	if err != nil || len(pt.Chars) == 0 {
		return 11.5
	}
	step := max(1, len(pt.Chars)/256)
	heights := make([]float32, 0, min(len(pt.Chars), 256))
	for i := 0; i < len(pt.Chars); i += step {
		ch := pt.Chars[i]
		if ch.R <= 32 {
			continue
		}
		if h := ch.Rect.H(); h > 2 {
			heights = append(heights, h)
		}
	}
	if len(heights) == 0 {
		return 11.5
	}
	sort.Slice(heights, func(i, j int) bool { return heights[i] < heights[j] })
	return clampF(heights[len(heights)/2], 9.5, 13.5)
}

func (r *nativeReader) trCardFontSize() float32 {
	pane := r.selectionPane()
	docSize := trFontDef
	if pane != nil && pane.layout != nil && pane.layout.Zoom > 0 {
		page := r.currentPage()
		for pg, rects := range r.sel.Rects {
			if len(rects) > 0 {
				page = pg
				break
			}
		}
		docSize = r.pageBodyFontPt(page) * pane.layout.Zoom * 1.08
	}
	return trScaleFontSize(docSize, r.trFontScalePref())
}

func (r *nativeReader) trCardWidth() float32 {
	pane := r.selectionPane()
	var availW float32
	if pane != nil {
		availW = pane.viewW
	}
	return trCardWidthFor(r.trCardFontSize(), availW)
}

func (r *nativeReader) trCardLayoutNow() trCardLayout {
	pane := r.selectionPane()
	var availW, availH float32
	if pane != nil {
		availW, availH = pane.viewW, pane.viewH
	}
	fs := r.trCardFontSize()
	return trCardLayout{
		FontSize: fs,
		Width:    trCardWidthFor(fs, availW),
		MaxBodyH: trCardMaxBodyHeight(fs, availH),
		AutoOn:   r.trAutoPref(),
	}
}

func (r *nativeReader) translateSelection() {
	text := strings.TrimSpace(r.sel.Text)
	if text == "" {
		r.setStatus(tr("先在页面上拖选文字"))
		return
	}
	r.tr.start(text, false, r.opts.Translate, r.opts.Wake)
}

func (r *nativeReader) trCardRect() (ui.Rect, bool) {
	pane := r.selectionPane()
	at, ok := r.selectionAnchor()
	if !ok || pane == nil {
		return ui.Rect{}, false
	}
	cw := r.trCardWidth()
	ch := r.tr.height()
	x := clampF(at.X+at.W/2-cw/2, 6, max(6, pane.viewW-cw-6))
	p, hasPop := r.popupRect()
	belowY := at.Y + at.H + 8
	aboveTop := at.Y
	if hasPop {
		if p.Y >= at.Y+at.H {
			belowY = p.Y + p.H + 6
		} else if p.Y+p.H <= at.Y {
			aboveTop = p.Y
		}
	}
	y := belowY
	if hasPop && p.Y+p.H <= at.Y {
		if aboveTop-ch-6 >= 6 {
			y = aboveTop - ch - 6
		} else if belowY+ch <= pane.viewH-6 {
			y = belowY
		} else {
			y = max(6, aboveTop-ch-6)
		}
	} else if y+ch > pane.viewH-6 {
		y = max(6, aboveTop-ch-6)
	}
	return ui.Rect{X: x, Y: y, W: cw}, true
}

func (r *nativeReader) trCardAt() (ui.Point, bool) {
	if !r.trEnabled() {
		return ui.Point{}, false
	}
	pane := r.selectionPane()
	rect, ok := r.trCardRect()
	if !ok || pane == nil {
		return ui.Point{}, false
	}
	return ui.Point{X: rect.X + pane.canvasX, Y: rect.Y + pane.canvasY}, true
}

func (r *nativeReader) translationCard() {
	c := ui.Current()
	sg := r.sig()
	at := func() (ui.Point, bool) {
		sg.rev.Get()
		sg.zoom.Get()
		if r.opts.App != nil {
			r.opts.App.sig().prefsRev.Get()
		}
		return r.trCardAt()
	}
	layout := func() trCardLayout {
		sg.rev.Get()
		sg.zoom.Get()
		if r.opts.App != nil {
			r.opts.App.sig().prefsRev.Get()
		}
		return r.trCardLayoutNow()
	}
	trCardMount(&r.tr, at, layout, func(st trSnapshot, lay trCardLayout) trCardOpts {
		src := st.Src
		app := r.opts.App
		o := trCardOpts{
			Target:   r.trTargetPref(),
			CanAnnot: !r.opts.ReadOnly,
			FontSize: lay.FontSize,
			MaxBodyH: lay.MaxBodyH,
			AutoOn:   lay.AutoOn,
			Toggle:   r.tr.toggle,
			Close:    r.tr.close,
			Offset:   r.tr.offset,
			Height:   r.tr.setHeight,
			Vocab:    r.addToVocab,
			Copy: func(text string) {
				c.Clipboard().SetText(text)
				r.setStatus(tr("已复制译文"))
			},
			Redo: func() { r.tr.start(src, false, r.opts.Translate, r.opts.Wake) },
			Next: func() { r.tr.start(src, true, r.opts.Translate, r.opts.Wake) },
			Annot: func() {
				if r.saveTranslatedComment(r.tr.text()) {
					r.tr.close()
				}
			},
		}
		if r.canSetTrAuto() {
			o.ToggleAuto = func() { r.setTrAutoPref(!r.trAutoPref()) }
		}
		if app != nil {
			o.Terms = app.cardTerms(st.Src, st.Dst, st.Detected, o.Target)
			o.Settings = app.openTranslateSettings
		}
		if app == nil || !r.vocabEnabled() {
			o.Vocab = nil
		}
		return o
	})
	type trSelWatch struct {
		text string
		drag bool
		tool int
	}
	ui.Watch(func() trSelWatch {
		sg.rev.Get()
		return trSelWatch{text: r.sel.Text, drag: r.drag, tool: r.tool}
	}, func(trSelWatch, trSelWatch) { r.trAutoTick() })
}

func (r *nativeReader) trTargetPref() string {
	if r.opts.Pref == nil {
		return trDefaultTo
	}
	v := strings.TrimSpace(r.opts.Pref(prefTrTo, trDefaultTo))
	if v == "" {
		return trDefaultTo
	}
	return v
}

func (r *nativeReader) saveTranslatedComment(comment string) bool {
	if strings.TrimSpace(comment) == "" {
		return false
	}
	if r.opts.ReadOnly {
		r.setStatus(tr("文档只读，存不了批注"))
		return false
	}
	page, _, text, _ := r.selectionTarget()
	if page < 0 || strings.TrimSpace(text) == "" {
		r.setStatus(tr("选区已经没了，重新选一次再存"))
		return false
	}
	if !r.addAnnotationComment(nreader.TypeHighlight, comment) {
		return false
	}
	r.setStatus(tr("已存为批注评论"))
	return true
}

func (r *nativeReader) trAutoTick() {
	if !r.trEnabled() {
		return
	}
	c := r.tr.context()
	if r.tool != toolSelect || r.drag {
		r.tr.cancelAuto()
		return
	}
	if strings.TrimSpace(r.sel.Text) == "" {
		r.tr.forget()
		if _, open := r.tr.snap(); open && c != nil {
			c.Post(r.tr.close)
		}
		return
	}
	r.tr.auto(c, r.sel.Text, r.trAutoPref(), r.opts.Translate, r.opts.Wake)
}

func (r *flowReader) trEnabled() bool {
	return r.opts.Translate != nil && prefFuncFeatureOn(r.opts.Pref, prefTranslateOn, true)
}

func (r *flowReader) trAutoPref() bool {
	if r.opts.Pref == nil {
		return false
	}
	return prefBool(r.opts.Pref(prefTrAuto, ""), false)
}

func (r *flowReader) canSetTrAuto() bool {
	return (r.opts.App != nil && r.opts.App.st != nil) || r.opts.PrefSet != nil
}

func (r *flowReader) setTrAutoPref(on bool) {
	if r.opts.App != nil && r.opts.App.st != nil {
		r.opts.App.setBoolPref(prefTrAuto, on)
	} else if r.opts.PrefSet != nil {
		_ = r.opts.PrefSet(prefTrAuto, strconv.FormatBool(on))
	}
	r.tr.bump()
	bumpRev(r.sig().selRev)
}

func (r *flowReader) trFontScalePref() float32 {
	if r.opts.Pref == nil {
		return 1.0
	}
	return trFontScaleFactor(r.opts.Pref(prefTrFontScale, ""))
}

func (r *flowReader) trCardFontSize() float32 {
	return trScaleFontSize(r.fontSize, r.trFontScalePref())
}

func (r *flowReader) trCardWidth() float32 {
	return trCardWidthFor(r.trCardFontSize(), r.listRect.W)
}

func (r *flowReader) trCardLayoutNow() trCardLayout {
	fs := r.trCardFontSize()
	return trCardLayout{
		FontSize: fs,
		Width:    trCardWidthFor(fs, r.listRect.W),
		MaxBodyH: trCardMaxBodyHeight(fs, r.listRect.H),
		AutoOn:   r.trAutoPref(),
	}
}

func (r *flowReader) trTargetPref() string {
	if r.opts.Pref == nil {
		return trDefaultTo
	}
	v := strings.TrimSpace(r.opts.Pref(prefTrTo, trDefaultTo))
	if v == "" {
		return trDefaultTo
	}
	return v
}

func (r *flowReader) translateSelection() {
	text := strings.TrimSpace(r.selectionPlainText())
	if text == "" {
		r.setStatus(tr("先选中一段文字"))
		return
	}
	r.tr.start(text, false, r.opts.Translate, r.opts.Wake)
}

func (r *flowReader) trAutoTick() {
	if !r.trEnabled() || r.tool != 0 {
		r.tr.cancelAuto()
		return
	}
	if r.selDrag {
		r.tr.cancelAuto()
		return
	}
	text := r.selectionPlainText()
	if strings.TrimSpace(text) == "" {
		r.tr.forget()
		if _, open := r.tr.snap(); open {
			r.postUI(r.tr.close)
		}
		return
	}
	r.tr.auto(r.uiCtx, text, r.trAutoPref(), r.opts.Translate, r.opts.Wake)
}

func (r *flowReader) trCardRect() (ui.Rect, bool) {
	rect, ok := r.selectionAnchor()
	if !ok {
		return ui.Rect{}, false
	}
	w := r.trCardWidth()
	ch := r.tr.height()
	x := rect.X + rect.W/2 - w/2
	if r.listRect.W > 0 {
		x = flowClampF(x, r.listRect.X+8, max(r.listRect.X+8, r.listRect.X+r.listRect.W-8-w))
	}
	bar, hasBar := r.selectionBarRect()
	belowY := rect.Y + rect.H + 8
	aboveTop := rect.Y
	if hasBar {
		if bar.Y >= rect.Y+rect.H {
			belowY = bar.Y + bar.H + 6
		} else if bar.Y+bar.H <= rect.Y {
			aboveTop = bar.Y
		}
	}
	y := belowY
	if hasBar && bar.Y+bar.H <= rect.Y {
		if aboveTop-ch-6 >= r.listRect.Y+4 {
			y = aboveTop - ch - 6
		} else if r.listRect.H <= 0 || belowY+ch <= r.listRect.Y+r.listRect.H-6 {
			y = belowY
		} else {
			y = max(r.listRect.Y+4, aboveTop-ch-6)
		}
	} else if r.listRect.H > 0 && y+ch > r.listRect.Y+r.listRect.H-6 {
		y = max(r.listRect.Y+4, aboveTop-ch-6)
	}
	return ui.Rect{X: x, Y: y, W: w}, true
}

func (r *flowReader) translationCard() {
	if !r.trEnabled() {
		return
	}
	sg := r.sig()
	at := func() (ui.Point, bool) {
		sg.selRev.Get()
		sg.active.Get()
		sg.layoutRev.Get()
		sg.docRev.Get()
		sg.fontSize.Get()
		if r.opts.App != nil {
			r.opts.App.sig().prefsRev.Get()
		}
		rect, ok := r.trCardRect()
		return ui.Point{X: rect.X, Y: rect.Y}, ok
	}
	layout := func() trCardLayout {
		sg.selRev.Get()
		sg.layoutRev.Get()
		sg.fontSize.Get()
		if r.opts.App != nil {
			r.opts.App.sig().prefsRev.Get()
		}
		return r.trCardLayoutNow()
	}
	trCardMount(&r.tr, at, layout, func(st trSnapshot, lay trCardLayout) trCardOpts {
		src := st.Src
		app := r.opts.App
		o := trCardOpts{
			Target:   r.trTargetPref(),
			CanAnnot: r.canWrite(),
			FontSize: lay.FontSize,
			MaxBodyH: lay.MaxBodyH,
			AutoOn:   lay.AutoOn,
			Toggle:   r.tr.toggle,
			Close:    r.tr.close,
			Offset:   r.tr.offset,
			Height:   r.tr.setHeight,
			Copy: func(text string) {
				if r.clipboard != nil {
					r.clipboard(text)
				}
				r.setStatus(tr("已复制译文"))
			},
			Redo: func() { r.tr.start(src, false, r.opts.Translate, r.opts.Wake) },
			Next: func() { r.tr.start(src, true, r.opts.Translate, r.opts.Wake) },
			Annot: func() {
				if r.saveTranslatedComment(r.tr.text()) {
					r.tr.close()
				}
			},
		}
		if r.canSetTrAuto() {
			o.ToggleAuto = func() { r.setTrAutoPref(!r.trAutoPref()) }
		}
		if app != nil {
			o.Vocab = r.addToVocab
			o.Terms = app.cardTerms(st.Src, st.Dst, st.Detected, o.Target)
			o.Settings = app.openTranslateSettings
		}
		return o
	})
}

func (r *flowReader) saveTranslatedComment(comment string) bool {
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return false
	}
	if !r.canWrite() {
		r.setStatus(tr("这里只能看，不能改批注"))
		return false
	}
	parts := r.selectionParts()
	if len(parts) == 0 {
		r.setStatus(tr("选区已经没了，重新选一次再存"))
		return false
	}
	key, ok := r.createAnnotationLive("highlight", r.pen, parts)
	if !ok {
		return false
	}
	if !r.setAnnotComment(key, comment) {
		return false
	}
	r.setStatus(tr("已存为批注评论"))
	return true
}

func trButton() ui.Element {
	return ui.ButtonBase().Style(
		s.Padding(4), s.Radius(5),
		hoverFade(s.Background(s.Palette.SurfaceHover)),
	).Label(tr("翻译")).Tooltip(tr("翻译")).Children(func() {
		ui.Icon(icons.Get("globe")).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	})
}

func (r *nativeReader) vocabEntry() (vocabAdd, bool) {
	page, _, text, offset := r.selectionTarget()
	text = strings.TrimSpace(text)
	if page < 0 || text == "" {
		return vocabAdd{}, false
	}
	ctxText := text
	if r.tl != nil {
		if pt, err := r.tl.Page(context.Background(), page); err == nil {
			ctxText = vocab.Sentence(pt.Text, offset, offset+len([]rune(text)))
		}
	}
	label := ""
	if page >= 0 && page < len(r.labels) {
		label = strings.TrimSpace(r.labels[page])
	}
	if label == "" {
		label = trf("第 %d 页", page+1)
	}
	return vocabAdd{
		Term:      text,
		Lemma:     vocab.GuessLemma(text),
		Context:   ctxText,
		Key:       r.opts.Key,
		Pos:       fmt.Sprintf("page:%d", page),
		PosLabel:  label,
		LibraryID: r.opts.LibraryID,
	}, true
}

func (r *nativeReader) addToVocab() {
	v, ok := r.vocabEntry()
	if !ok {
		r.setStatus(tr("先在页面上拖选文字"))
		return
	}
	if st, open := r.tr.snap(); open && strings.TrimSpace(st.Src) == v.Term {
		v.Translation = st.Dst
	}
	if r.opts.App == nil {
		r.setStatus(tr("生词本打不开"))
		return
	}
	if err := r.opts.App.vocabAddFromReader(v); err != nil {
		r.setStatus(err.Error())
		return
	}
	r.setStatus(tr("已加入生词本"))
}

func (r *flowReader) vocabEntry() (vocabAdd, bool) {
	text := strings.TrimSpace(r.selectionPlainText())
	if text == "" {
		return vocabAdd{}, false
	}
	ctxText := text
	if parts := r.selectionParts(); len(parts) > 0 {
		p := parts[0]
		if para, _, ok := r.paraContent(flowParaKey{Block: p.Block, Cell: p.Cell}); ok {
			ctxText = vocab.Sentence(para, p.Start, p.End)
		}
	}
	label := strings.TrimSpace(r.chapterTitle(r.cur))
	if label == "" {
		label = trf("第 %d 章", r.cur+1)
	}
	return vocabAdd{
		Term:      text,
		Lemma:     vocab.GuessLemma(text),
		Context:   ctxText,
		Key:       r.opts.Key,
		Pos:       fmt.Sprintf("chapter:%d", r.cur),
		PosLabel:  label,
		LibraryID: r.opts.LibraryID,
	}, true
}

func (r *flowReader) addToVocab() {
	v, ok := r.vocabEntry()
	if !ok {
		r.setStatus(tr("先选中一段文字"))
		return
	}
	if st, open := r.tr.snap(); open && strings.TrimSpace(st.Src) == v.Term {
		v.Translation = st.Dst
	}
	if r.opts.App == nil {
		r.setStatus(tr("生词本打不开"))
		return
	}
	if err := r.opts.App.vocabAddFromReader(v); err != nil {
		r.setStatus(err.Error())
		return
	}
	r.setStatus(tr("已加入生词本"))
}
