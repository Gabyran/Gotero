package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
	"gotero/internal/pdfapi"
)

const (
	previewReaderMaxLines  = 70
	previewReaderMaxAnnots = 30
	previewReaderWait      = 20 * time.Second
)

type previewTextMatch struct {
	page     int
	from, to int
	first    pdfapi.Rect
	last     pdfapi.Rect
	rects    []pdfapi.Rect
}

func previewFoldText(s string) []rune {
	out := make([]rune, 0, len(s))
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		out = append(out, unicode.ToLower(r))
	}
	return out
}

func previewFindOnPage(pt *nreader.PageText, needle string) (int, int, bool) {
	want := previewFoldText(needle)
	if len(want) == 0 || pt == nil {
		return 0, 0, false
	}
	have := make([]rune, 0, len(pt.Chars))
	idx := make([]int, 0, len(pt.Chars))
	for i, c := range pt.Chars {
		if unicode.IsSpace(c.R) {
			continue
		}
		have = append(have, unicode.ToLower(c.R))
		idx = append(idx, i)
	}
	for i := 0; i+len(want) <= len(have); i++ {
		ok := true
		for j := range want {
			if have[i+j] != want[j] {
				ok = false
				break
			}
		}
		if ok {
			return idx[i], idx[i+len(want)-1] + 1, true
		}
	}
	return 0, 0, false
}

func previewReaderPageOrder(r *nativeReader) []int {
	seen := make(map[int]bool, r.pages)
	var order []int
	if r.layout != nil {
		for _, p := range r.layout.Visible(r.scroll, r.viewH, 0, 0) {
			if !seen[p] {
				seen[p] = true
				order = append(order, p)
			}
		}
	}
	for p := 0; p < r.pages; p++ {
		if !seen[p] {
			order = append(order, p)
		}
	}
	return order
}

func previewReaderFindText(r *nativeReader, needle string) (previewTextMatch, bool) {
	if r == nil || r.tl == nil || r.layout == nil {
		return previewTextMatch{}, false
	}
	for _, page := range previewReaderPageOrder(r) {
		pt, err := r.tl.Page(context.Background(), page)
		if err != nil {
			continue
		}
		from, to, ok := previewFindOnPage(pt, needle)
		if !ok {
			continue
		}
		return previewTextMatch{
			page:  page,
			from:  from,
			to:    to,
			first: pt.Chars[from].Rect,
			last:  pt.Chars[to-1].Rect,
			rects: pt.RectOf(nreader.Locator{Page: page, Offset: from}, nreader.Locator{Page: page, Offset: to}),
		}, true
	}
	return previewTextMatch{}, false
}

func previewReaderScreenRect(r *nativeReader, page int, rc pdfapi.Rect) ui.Rect {
	box := r.layout.Pages[page]
	dr := r.layout.DisplayRect(box, rc)
	return ui.Rect{
		X: r.canvasX + box.X - r.scrollX + dr.X0,
		Y: r.canvasY + box.Y - r.scroll + dr.Y0,
		W: dr.W(),
		H: dr.H(),
	}
}

func previewReaderOnScreen(r *nativeReader, rc ui.Rect) bool {
	return rc.Y >= r.canvasY && rc.Y+rc.H <= r.canvasY+r.viewH &&
		rc.X >= r.canvasX && rc.X+rc.W <= r.canvasX+r.viewW
}

func previewReaderToolName(tool int) string {
	switch tool {
	case toolHighlight:
		return "highlight"
	case toolUnderline:
		return "underline"
	case toolNote:
		return "note"
	case toolText:
		return "text"
	case toolInk:
		return "ink"
	case toolEraser:
		return "eraser"
	case toolImage:
		return "image"
	default:
		return "select"
	}
}

// previewReaderOutline describes what the PDF canvas shows: the accessibility
// tree stops at the canvas, so the director needs page text and annotations
// with their on-screen boxes to aim at them.
func previewReaderOutline(r *nativeReader) string {
	if r == nil || r.layout == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "PDF canvas: page %d of %d, zoom %.2f, tool=%s", r.currentPage()+1, r.pages, r.zoom, previewReaderToolName(r.tool))
	if !r.sel.Empty() {
		fmt.Fprintf(&b, ", selection=%q", truncatePreviewStr(strings.Join(strings.Fields(r.sel.Text), " "), 80))
	}
	b.WriteString("\n")

	b.WriteString("Text lines on screen (quote these words in reader_select / reader_click_text):\n")
	lines := 0
	if r.tl != nil {
	pages:
		for _, page := range r.layout.Visible(r.scroll, r.viewH, 0, 0) {
			pt, err := r.tl.Page(context.Background(), page)
			if err != nil || len(pt.Chars) == 0 {
				continue
			}
			start := 0
			for i := 1; i <= len(pt.Chars); i++ {
				if i < len(pt.Chars) && pt.Chars[i].Line == pt.Chars[start].Line {
					continue
				}
				var text strings.Builder
				rc := pt.Chars[start].Rect
				for _, c := range pt.Chars[start:i] {
					text.WriteRune(c.R)
					rc = rc.Union(c.Rect)
				}
				start = i
				s := strings.TrimSpace(text.String())
				sr := previewReaderScreenRect(r, page, rc)
				if s == "" || !previewReaderOnScreen(r, sr) {
					continue
				}
				if lines >= previewReaderMaxLines {
					b.WriteString("  … (more lines below, scroll to reach them)\n")
					break pages
				}
				lines++
				fmt.Fprintf(&b, "  p%d (%.0f,%.0f %.0fx%.0f) %q\n", page+1, sr.X, sr.Y, sr.W, sr.H, truncatePreviewStr(s, 96))
			}
		}
	}
	if lines == 0 {
		b.WriteString("  (none)\n")
	}

	b.WriteString("Annotations in this document:\n")
	if len(r.annots) == 0 {
		b.WriteString("  (none — add one with reader_annotate before showing annotation behaviour)\n")
	}
	for i, a := range r.annots {
		if i >= previewReaderMaxAnnots {
			b.WriteString("  … (truncated)\n")
			break
		}
		fmt.Fprintf(&b, "  %s %s p%d", a.Type, a.Color, a.Page+1)
		if len(a.Rects) > 0 && a.Page >= 0 && a.Page < len(r.layout.Pages) {
			sr := previewReaderScreenRect(r, a.Page, a.Rects[0])
			if previewReaderOnScreen(r, sr) {
				fmt.Fprintf(&b, " (%.0f,%.0f %.0fx%.0f)", sr.X, sr.Y, sr.W, sr.H)
			} else {
				b.WriteString(" (off screen)")
			}
		}
		if a.Text != "" {
			fmt.Fprintf(&b, " text=%q", truncatePreviewStr(strings.Join(strings.Fields(a.Text), " "), 60))
		}
		if a.Comment != "" {
			fmt.Fprintf(&b, " comment=%q", truncatePreviewStr(a.Comment, 60))
		}
		if a.Key == r.active {
			b.WriteString(" [active]")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func previewAppendReaderOutline(o previewViewOutline, r *nativeReader) previewViewOutline {
	extra := previewReaderOutline(r)
	if extra == "" {
		return o
	}
	if o.OutlineText != "" {
		o.OutlineText += "\n"
	}
	o.OutlineText += extra
	return o
}

func previewOpenReader(t *testing.T, a *App, tt *ui.Tester, attID int64) (*nativeReader, error) {
	t.Helper()
	if r := a.activeReader(); r != nil {
		waitPreviewReaderPage(t, r, tt, r.currentPage())
		return r, nil
	}
	a.openTab(attID)
	if !waitActivePage(tt, a, previewReaderWait) {
		return nil, fmt.Errorf("reader page did not render, status=%q", a.status)
	}
	r := a.activeReader()
	if r == nil {
		return nil, fmt.Errorf("no active reader after opening the PDF")
	}
	waitPreviewReaderPage(t, r, tt, 0)
	return r, nil
}

// readerReveal wheels the canvas, on camera, until the match sits comfortably
// inside the viewport.
func (rec *uiPreviewRecorder) readerReveal(tt *ui.Tester, r *nativeReader, m previewTextMatch) {
	rec.t.Helper()
	sr := previewReaderScreenRect(r, m.page, m.first)
	top := r.canvasY + 72
	bottom := r.canvasY + r.viewH - 120
	if sr.Y >= top && sr.Y+sr.H <= bottom {
		return
	}
	cx := r.canvasX + r.viewW/2
	cy := r.canvasY + r.viewH/2
	rec.glideTo(tt, cx, cy, 0)
	rec.wheelBy(tt, cx, cy, 0, sr.Y+sr.H/2-(r.canvasY+r.viewH*0.4))
	waitPreviewReaderPage(rec.t, r, tt, m.page)
	rec.hold(tt, previewAfterWheelFrames)
}

func (rec *uiPreviewRecorder) readerSelectText(tt *ui.Tester, r *nativeReader, text string) ([]byte, error) {
	rec.t.Helper()
	m, ok := previewReaderFindText(r, text)
	if !ok {
		return nil, fmt.Errorf("text %q is not in the PDF", text)
	}
	rec.readerReveal(tt, r, m)
	a := previewReaderScreenRect(r, m.page, m.first)
	b := previewReaderScreenRect(r, m.page, m.last)
	raw := rec.dragBetween(tt, a.X+1, a.Y+a.H/2, b.X+b.W+1, b.Y+b.H/2)
	if r.sel.Empty() && r.active == "" {
		return raw, fmt.Errorf("dragging over %q selected nothing", text)
	}
	return raw, nil
}

func (rec *uiPreviewRecorder) readerClickText(tt *ui.Tester, r *nativeReader, text, button string, double bool) ([]byte, error) {
	rec.t.Helper()
	m, ok := previewReaderFindText(r, text)
	if !ok {
		return nil, fmt.Errorf("text %q is not in the PDF", text)
	}
	rec.readerReveal(tt, r, m)
	rc := m.first
	if len(m.rects) > 0 {
		rc = m.rects[0]
	}
	sr := previewReaderScreenRect(r, m.page, rc)
	return rec.glideAndPressAt(tt, sr.X+sr.W/2, sr.Y+sr.H/2, button, double), nil
}

// previewSeedAnnotation writes an annotation the way the reader itself does,
// off camera: a starting state for scenes about existing annotations.
func previewSeedAnnotation(r *nativeReader, kind, text, color, comment string) error {
	m, ok := previewReaderFindText(r, text)
	if !ok {
		return fmt.Errorf("text %q is not in the PDF", text)
	}
	sel, err := r.tl.Select(context.Background(),
		nreader.Locator{Page: m.page, Offset: m.from}, nreader.Locator{Page: m.page, Offset: m.to})
	if err != nil {
		return err
	}
	prevSel, prevPen, prevTool := r.sel, r.pen, r.tool
	r.sel = sel
	if color != "" {
		r.pen = color
	}
	saved := r.addAnnotationComment(kind, comment)
	r.sel, r.pen, r.tool = prevSel, prevPen, prevTool
	r.active = ""
	if !saved {
		return fmt.Errorf("could not save the annotation: %s", r.status)
	}
	return nil
}
