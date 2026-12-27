package app

import (
	"context"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/icons"
	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
)

const (
	outlineEditWidth    = 880
	outlineEditHeight   = 620
	outlineIndentWidth  = 18
	outlineManualRowH   = 32
	outlineFontRowH     = 29
	outlinePreviewWidth = 250
	outlinePreviewPx    = 460
	outlineTOCDelay     = 300 * time.Millisecond
)

type outlineDraft struct {
	Title    string
	Page     string
	Depth    int
	Rect     [4]float64
	URL      string
	NoDest   bool
	origPage string
}

func (d outlineDraft) hasPage() bool { return d.URL == "" && !d.NoDest }

func (d outlineDraft) pageText() string {
	switch {
	case d.URL != "":
		return tr("网址")
	case d.NoDest:
		return "-"
	}
	return d.Page
}

type outlineRowDrag struct {
	idx int
}

type outlineEditState struct {
	open   bool
	tab    int
	drafts []outlineDraft
	sel    int
	focus  bool
	err    string

	found     []pdfapi.OutlineItem
	checked   []bool
	detected  bool
	detecting bool
	detectErr string
	detectGen int

	from          string
	to            string
	tocText       string
	tocEntries    []zotero.TOCEntry
	tocResult     []pdfapi.OutlineItem
	tocNote       string
	tocAuto       string
	tocDirty      bool
	tocDue        time.Time
	tocCancel     func()
	offset        string
	offsetTouched bool

	preview     int
	previewFor  int
	previewBmp  *ui.Bitmap
	previewPage int
	previewRend int
	previewGen  int
	previewStop context.CancelFunc
}

func normalizeOutlineDrafts(ds []outlineDraft) {
	prev := -1
	for i := range ds {
		if ds[i].Depth < 0 {
			ds[i].Depth = 0
		}
		if i == 0 {
			ds[i].Depth = 0
		} else if ds[i].Depth > prev+1 {
			ds[i].Depth = prev + 1
		}
		prev = ds[i].Depth
	}
}

func outlineDraftSubtreeEnd(ds []outlineDraft, i int) int {
	if i < 0 || i >= len(ds) {
		return i
	}
	j := i + 1
	for j < len(ds) && ds[j].Depth > ds[i].Depth {
		j++
	}
	return j
}

func outlineDraftIndent(ds []outlineDraft, i int) bool {
	if i <= 0 || i >= len(ds) {
		return false
	}
	if ds[i].Depth > ds[i-1].Depth {
		return false
	}
	end := outlineDraftSubtreeEnd(ds, i)
	for j := i; j < end; j++ {
		ds[j].Depth++
	}
	normalizeOutlineDrafts(ds)
	return true
}

func outlineDraftOutdent(ds []outlineDraft, i int) bool {
	if i <= 0 || i >= len(ds) || ds[i].Depth <= 0 {
		return false
	}
	end := outlineDraftSubtreeEnd(ds, i)
	for j := i; j < end; j++ {
		if ds[j].Depth > 0 {
			ds[j].Depth--
		}
	}
	normalizeOutlineDrafts(ds)
	return true
}

func outlineDraftInsert(ds []outlineDraft, sel int, d outlineDraft) ([]outlineDraft, int) {
	if sel < 0 || sel >= len(ds) {
		ds = append(ds, d)
		normalizeOutlineDrafts(ds)
		return ds, len(ds) - 1
	}
	at := outlineDraftSubtreeEnd(ds, sel)
	d.Depth = ds[sel].Depth
	ds = append(ds, outlineDraft{})
	copy(ds[at+1:], ds[at:])
	ds[at] = d
	normalizeOutlineDrafts(ds)
	return ds, at
}

func outlineDraftRemove(ds []outlineDraft, sel int) ([]outlineDraft, int) {
	if len(ds) == 0 {
		return ds, -1
	}
	if sel < 0 || sel >= len(ds) {
		return ds, sel
	}
	ds = append(ds[:sel], ds[sel+1:]...)
	normalizeOutlineDrafts(ds)
	switch {
	case len(ds) == 0:
		return ds, -1
	case sel >= len(ds):
		return ds, len(ds) - 1
	}
	return ds, sel
}

func outlineDraftMove(ds []outlineDraft, from, to int) ([]outlineDraft, int, bool) {
	if from < 0 || from >= len(ds) || to < 0 || to >= len(ds) {
		return ds, from, false
	}
	end := outlineDraftSubtreeEnd(ds, from)
	if to == from || (to > from && to < end) {
		return ds, from, false
	}
	block := make([]outlineDraft, end-from)
	copy(block, ds[from:end])
	rest := make([]outlineDraft, 0, len(ds))
	rest = append(rest, ds[:from]...)
	rest = append(rest, ds[end:]...)
	at := to
	if to > from {
		at = to - (end - from)
	}
	if at < 0 {
		at = 0
	}
	if at > len(rest) {
		at = len(rest)
	}
	delta := ds[to].Depth - ds[from].Depth
	for i := range block {
		block[i].Depth += delta
	}
	out := make([]outlineDraft, 0, len(ds))
	out = append(out, rest[:at]...)
	out = append(out, block...)
	out = append(out, rest[at:]...)
	normalizeOutlineDrafts(out)
	return out, at, true
}

func outlineDraftSetPage(d *outlineDraft, page string) {
	d.Page = page
	if page != d.origPage {
		d.Rect = [4]float64{}
	}
}

func outlineDraftPage(d outlineDraft) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(d.Page))
	if err != nil {
		return 0, false
	}
	return n, true
}

func outlineDraftIssue(ds []outlineDraft, pages int) (int, string) {
	for i, d := range ds {
		if d.hasPage() {
			n, ok := outlineDraftPage(d)
			if !ok || n < 1 || n > pages {
				return i + 1, trf("第 %d 条页码超出范围（共 %d 页）", i+1, pages)
			}
		}
		if strings.TrimSpace(d.Title) == "" {
			return i + 1, trf("第 %d 条标题是空的", i+1)
		}
	}
	return 0, ""
}

func outlineDraftsFromItems(items []pdfapi.OutlineItem) []outlineDraft {
	out := make([]outlineDraft, 0, len(items))
	for _, it := range items {
		d := outlineDraft{Title: it.Title, Depth: it.Depth, Rect: it.Rect}
		switch {
		case it.URL != "":
			d.URL = it.URL
			d.Page = tr("网址")
		case it.Page < 0:
			d.NoDest = true
			d.Page = "-"
		default:
			d.Page = strconv.Itoa(it.Page + 1)
		}
		d.origPage = d.Page
		out = append(out, d)
	}
	normalizeOutlineDrafts(out)
	return out
}

func outlineDraftItems(ds []outlineDraft) []pdfapi.OutlineItem {
	out := make([]pdfapi.OutlineItem, 0, len(ds))
	for _, d := range ds {
		item := pdfapi.OutlineItem{Title: strings.TrimSpace(d.Title), Depth: d.Depth, URL: d.URL}
		if d.URL == "" && !d.NoDest {
			n, ok := outlineDraftPage(d)
			if !ok {
				n = 1
			}
			item.Page = n - 1
			item.Rect = d.Rect
		} else {
			item.Page = -1
		}
		out = append(out, item)
	}
	return out
}

func outlineRoman(n int) string {
	if n <= 0 {
		return "-"
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}

func outlinePrintedPage(n int) string {
	switch {
	case n < 0:
		return outlineRoman(-n)
	case n > 0:
		return strconv.Itoa(n)
	}
	return "-"
}

func outlineTOCLines(quads []pdfapi.Quad) []string {
	var out []string
	line := ""
	center := float32(0)
	for _, q := range quads {
		text := strings.TrimSpace(q.Text)
		if text == "" || len(q.Rects) == 0 {
			continue
		}
		r := q.Rects[0]
		y := (r.Y0 + r.Y1) / 2
		h := r.H()
		if line == "" {
			line, center = text, y
			continue
		}
		if outlineAbsF(y-center) > h/2 {
			out = append(out, line)
			line, center = text, y
			continue
		}
		line += " " + text
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

func outlineAbsF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func (r *nativeReader) outlineItemsForEdit() []pdfapi.OutlineItem {
	if ed, ok := r.doc.(interface {
		EditableOutline(context.Context) ([]pdfapi.OutlineItem, error)
	}); ok {
		if items, err := ed.EditableOutline(context.Background()); err == nil {
			return items
		}
	}
	return r.outline
}

func (r *nativeReader) openOutlineEdit(tab int) {
	s := &r.outlineEdit
	if s.open {
		s.tab = tab
		return
	}
	r.stopOutlinePreview()
	*s = outlineEditState{
		open:        true,
		tab:         tab,
		drafts:      outlineDraftsFromItems(r.outlineItemsForEdit()),
		sel:         -1,
		from:        "1",
		to:          "1",
		preview:     -1,
		previewFor:  -1,
		previewPage: -1,
		previewRend: -1,
	}
	if len(s.drafts) > 0 {
		s.sel = 0
	}
	r.outlinePreviewSync()
}

var (
	outlineRowLook     = style.Of(style.Height(outlineManualRowH), style.Padding(0, spaceGroup), style.Gap(spaceGroup), style.Align(style.Center), style.Radius(5))
	outlineRowSelLook  = style.Background(style.Palette.Selection)
	outlineRowOverLook = style.Of(style.BorderWidth(1), style.BorderColor(style.Palette.Accent))
	outlineFieldLook   = style.Of(style.Height(24), style.FontSize(12))
	outlineMutedLook   = style.Of(style.FontSize(11), style.TextColor(style.Palette.TextMuted))
	outlineHeadLook    = style.Of(style.BorderColor(style.Palette.Border), style.BorderWidth(0, 0, 1, 0))
	outlineFrameLook   = style.Of(style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Radius(6), style.Overflow(style.Clip))
	outlineStepLook    = style.Of(style.Width(22), style.Height(22), style.Radius(5), readerHoverBg)
)

func outlineFollow[T comparable](r *nativeReader, get func() T) *ui.Signal[T] {
	v := ui.NewSignal(get())
	ui.Watch(r.sig().rev.Get, func(int, int) { v.Set(get()) })
	return v
}

func outlineTone(danger func() bool) style.Attr {
	return style.TextColor(func() style.Color {
		if danger() {
			return style.Palette.Danger
		}
		return style.Palette.TextMuted
	})
}

type outlineRowItem struct {
	idx      int
	selected bool
	hasPage  bool
	title    string
	page     string
}

func (r *nativeReader) outlineRowItems() []outlineRowItem {
	r.sig().rev.Get()
	s := &r.outlineEdit
	out := make([]outlineRowItem, len(s.drafts))
	for i, d := range s.drafts {
		out[i] = outlineRowItem{idx: i, selected: s.sel == i, hasPage: d.hasPage()}
		if !out[i].selected {
			out[i].title, out[i].page = d.Title, d.pageText()
		}
	}
	return out
}

func (r *nativeReader) outlineManualRow(it outlineRowItem) {
	s := &r.outlineEdit
	sg := r.sig()
	i := it.idx
	draft := func() outlineDraft {
		if i < len(s.drafts) {
			return s.drafts[i]
		}
		return outlineDraft{}
	}
	over := ui.NewSignal(false)
	row := ui.Row().Key(fmt.Sprintf("outline-row-%d", i)).Style(outlineRowLook, style.When(over, outlineRowOverLook)).Focusable().Label(func() string {
		sg.rev.Get()
		return trf("目录第 %d 条 %s", i+1, draft().Title)
	})
	if it.selected {
		row.Style(outlineRowSelLook)
	} else {
		row.Style(readerHoverBg)
	}
	row.Drag(outlineRowDrag{idx: i})
	row.OnDragOver(func(_ outlineRowDrag, in bool) { over.Set(in) })
	row.OnDrop(func(drag outlineRowDrag, _ ui.Point) {
		over.Set(false)
		r.moveOutlineRow(drag.idx, i)
		r.changed()
	})
	row.Children(func() {
		ui.Icon(icons.Get("grip-vertical")).Style(style.FontSize(12), style.TextColor(style.Palette.TextMuted))
		ui.Box().Style(style.Width(func() float32 {
			sg.rev.Get()
			return float32(draft().Depth) * outlineIndentWidth
		}))
		if !it.selected {
			ui.Text(it.title).Style(style.FontSize(12), style.SingleLine(true), style.Grow(1), style.Shrink(1))
			ui.Text(it.page).Style(style.FontSize(12), style.Width(52), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.End))
			return
		}
		indent, outdent := r.do(r.indentOutlineRow), r.do(r.outdentOutlineRow)
		title := outlineFollow(r, func() string { return draft().Title })
		in := ui.TextInput(title).OnChange(func() {
			if i < len(s.drafts) {
				s.drafts[i].Title = title.Peek()
				normalizeOutlineDrafts(s.drafts)
			}
			r.changed()
		}).Style(style.Grow(1), style.Shrink(1), outlineFieldLook).Label(tr("标题"))
		if r.opts.App != nil {
			r.opts.App.trackReaderTextInput(in)
		}
		if s.focus {
			s.focus = false
			in.AutoFocus()
		}
		in.OnShortcut(0, ui.KeyTab, indent).OnShortcut(ui.Shift, ui.KeyTab, outdent)
		page := outlineFollow(r, func() string { return draft().Page })
		if !it.hasPage {
			ui.TextInput(page).ReadOnly(true).Style(style.Width(52), outlineFieldLook).Label(tr("PDF 页码"))
			return
		}
		pageIn := ui.TextInput(page).OnChange(func() {
			if i < len(s.drafts) {
				outlineDraftSetPage(&s.drafts[i], page.Peek())
				normalizeOutlineDrafts(s.drafts)
			}
			r.changed()
		}).Style(style.Width(52), outlineFieldLook).Label(tr("PDF 页码")).
			OnShortcut(0, ui.KeyTab, indent).OnShortcut(ui.Shift, ui.KeyTab, outdent)
		if r.opts.App != nil {
			r.opts.App.trackReaderTextInput(pageIn)
		}
	})
	row.OnClick(r.do(func() { s.sel = i }))
}

func outlineToolButton(icon, label string) ui.Element {
	return ui.ButtonBase().Style(style.Height(26), style.Padding(0, spaceGroup), style.Radius(5), style.Gap(spaceTight), style.Align(style.Center), readerHoverBg).Label(label).Tooltip(label).Children(func() {
		ui.Icon(icons.Get(icon)).Style(style.FontSize(14), style.TextColor(style.Palette.Text))
		ui.Text(label).Style(style.FontSize(12))
	})
}

func (r *nativeReader) outlineManualBody() {
	s := &r.outlineEdit
	sg := r.sig()
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Basis(0), outlineFrameLook).Children(func() {
		ui.Row().Style(style.Height(36), style.Padding(0, spaceGroup), style.Gap(spaceTight), style.Align(style.Center), style.Background(style.Palette.Surface), outlineHeadLook).Children(func() {
			outlineToolButton("plus", tr("新增")).OnClick(r.do(r.addOutlineRow))
			outlineToolButton("indent-increase", tr("降一级")).OnClick(r.do(r.indentOutlineRow))
			outlineToolButton("indent-decrease", tr("升一级")).OnClick(r.do(r.outdentOutlineRow))
			outlineToolButton("trash-2", tr("删除")).OnClick(r.do(r.deleteOutlineRow))
			ui.Spacer()
			ui.Text(func() string {
				sg.rev.Get()
				return strings.Replace(trCtx("outline", "共 %d 条"), "%d", strconv.Itoa(len(s.drafts)), 1)
			}).Style(outlineMutedLook, style.Padding(0, spaceGroup))
		})
		ui.Row().Style(style.Padding(spaceGroup, spacePair, spaceGroup, spaceSection)).Children(func() {
			ui.Text(tr("标题")).Style(outlineMutedLook, style.Grow(1))
			ui.Text(tr("PDF 页")).Style(outlineMutedLook, style.Width(60), style.TextAlign(style.End))
		})
		ui.ScrollView().Style(style.Grow(1), style.Padding(spaceTight)).Children(func() {
			ui.Column().Children(func() {
				ui.For(r.outlineRowItems, func(it outlineRowItem) int { return it.idx }, r.outlineManualRow)
			})
		})
	})
	ui.Column().Style(style.Width(outlinePreviewWidth), style.Basis(outlinePreviewWidth)).Children(func() {
		r.outlinePreviewPane()
	})
}

func (r *nativeReader) outlineManualHint() (string, bool) {
	s := &r.outlineEdit
	_, issue := outlineDraftIssue(s.drafts, r.pages)
	switch {
	case s.err != "":
		return s.err, true
	case issue != "":
		return issue, true
	}
	return tr("Tab 降一级，Shift+Tab 升一级，拖动换位置。保存会替换原 PDF，批注不受影响。"), false
}

func (r *nativeReader) outlineManualFooter() {
	s := &r.outlineEdit
	sg := r.sig()
	ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center)).Children(func() {
		ui.Text(func() string {
			sg.rev.Get()
			hint, _ := r.outlineManualHint()
			return hint
		}).Style(style.FontSize(11), style.Grow(1), style.Shrink(1), style.SingleLine(true), outlineTone(func() bool {
			sg.rev.Get()
			_, danger := r.outlineManualHint()
			return danger
		}))
		ui.Button(tr("取消")).OnClick(r.do(func() { s.open = false }))
		ui.PrimaryButton(tr("保存目录")).Disabled(func() bool {
			sg.rev.Get()
			_, issue := outlineDraftIssue(s.drafts, r.pages)
			return issue != "" || r.opts.ReadOnly
		}).OnClick(r.do(r.requestOutlineSave))
	})
}

func (r *nativeReader) outlineDetectHint() (string, bool) {
	s := &r.outlineEdit
	switch {
	case s.detecting:
		return tr("正在检测…"), false
	case s.detectErr != "":
		return s.detectErr, true
	case len(s.found) == 0:
		if s.detected {
			return tr("没找到像标题的文字。这份 PDF 可能是扫描件，先识别文字再试"), false
		}
	case s.detected:
		return trf("按字号找到 %d 条标题。这是草稿，可能认错，把不是标题的取消勾选", len(s.found)), false
	}
	return "", false
}

type outlineFoundItem struct {
	idx  int
	item pdfapi.OutlineItem
}

func (r *nativeReader) outlineFoundItems() []outlineFoundItem {
	r.sig().rev.Get()
	s := &r.outlineEdit
	out := make([]outlineFoundItem, 0, len(s.found))
	for i, it := range s.found {
		if i >= len(s.checked) {
			break
		}
		out = append(out, outlineFoundItem{idx: i, item: it})
	}
	return out
}

func (r *nativeReader) outlineFoundRow(row outlineFoundItem) {
	s := &r.outlineEdit
	i, it := row.idx, row.item
	on := outlineFollow(r, func() bool { return i < len(s.checked) && s.checked[i] })
	ui.Row().Key(fmt.Sprintf("outline-found-%d", i)).Style(style.Height(outlineFontRowH), style.Padding(0, spaceGroup), style.Gap(spaceGroup), style.Align(style.Center), style.Radius(5)).Children(func() {
		ui.Checkbox(on, "").OnChange(func() {
			if i < len(s.checked) {
				s.checked[i] = on.Peek()
			}
			r.changed()
		}).Label(it.Title)
		ui.Box().Style(style.Width(float32(it.Depth) * outlineIndentWidth))
		ui.Text(it.Title).Style(style.FontSize(12), style.SingleLine(true), style.Grow(1), style.Shrink(1), style.TextColor(func() style.Color {
			if on.Get() {
				return style.Palette.Text
			}
			return style.Palette.TextMuted
		}))
		ui.Text(strconv.Itoa(it.Page+1)).Style(style.FontSize(12), style.Width(60), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.End))
	})
}

func (r *nativeReader) outlineFontBody() {
	s := &r.outlineEdit
	sg := r.sig()
	if !s.detected && !s.detecting {
		r.startOutlineDetect()
	}
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Basis(0), style.Gap(spacePair)).Children(func() {
		ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center), style.Padding(spaceGroup, spacePair), style.Radius(6), style.Background(style.Palette.Surface)).Children(func() {
			ui.Text(func() string {
				sg.rev.Get()
				text, _ := r.outlineDetectHint()
				return text
			}).Style(style.FontSize(12), style.Grow(1), style.Shrink(1), style.SingleLine(true), outlineTone(func() bool {
				sg.rev.Get()
				_, danger := r.outlineDetectHint()
				return danger
			}))
			ui.Button(tr("重新检测")).Style(style.Height(24)).Disabled(func() bool {
				sg.rev.Get()
				return s.detecting
			}).OnClick(r.do(r.startOutlineDetect))
		})
		ui.Column().Style(style.Grow(1), outlineFrameLook).Children(func() {
			ui.Row().Style(style.Padding(spaceGroup, spacePair), style.Gap(spaceGroup), style.Align(style.Center), outlineHeadLook).Children(func() {
				ui.Box().Style(style.Width(16))
				ui.Text(tr("标题")).Style(outlineMutedLook, style.Grow(1))
				ui.Text(tr("PDF 页")).Style(outlineMutedLook, style.Width(60), style.TextAlign(style.End))
			})
			ui.ScrollView().Style(style.Grow(1), style.Padding(spaceHair, spaceTight)).Children(func() {
				ui.Column().Children(func() {
					ui.For(r.outlineFoundItems, func(it outlineFoundItem) int { return it.idx }, r.outlineFoundRow)
				})
			})
		})
	})
}

func (r *nativeReader) outlinePickHint() (string, bool, int) {
	s := &r.outlineEdit
	n := 0
	if s.tab == 1 {
		for _, on := range s.checked {
			if on {
				n++
			}
		}
	} else {
		n = len(s.tocResult)
	}
	hint := trf("已选 %d 条，会替换当前的目录", n)
	if s.tab == 2 {
		hint = trf("共 %d 条，会替换当前的目录", n)
	}
	if s.err != "" {
		return s.err, true, n
	}
	return hint, false, n
}

func (r *nativeReader) outlinePickFooter() {
	s := &r.outlineEdit
	sg := r.sig()
	ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center)).Children(func() {
		ui.Text(func() string {
			sg.rev.Get()
			hint, _, _ := r.outlinePickHint()
			return hint
		}).Style(style.FontSize(11), style.Grow(1), style.Shrink(1), style.SingleLine(true), outlineTone(func() bool {
			sg.rev.Get()
			_, danger, _ := r.outlinePickHint()
			return danger
		}))
		ui.Button(tr("取消")).OnClick(r.do(func() { s.open = false }))
		ui.PrimaryButton(tr("用这份，继续改")).Disabled(func() bool {
			sg.rev.Get()
			_, _, n := r.outlinePickHint()
			return n == 0
		}).OnClick(r.do(func() {
			if s.tab == 1 {
				r.applyOutlineDetected()
			} else {
				r.applyOutlineTOC()
			}
		}))
	})
}

type outlineTOCItem struct {
	idx     int
	item    pdfapi.OutlineItem
	printed string
}

func (r *nativeReader) outlineTOCItems() []outlineTOCItem {
	r.sig().rev.Get()
	s := &r.outlineEdit
	printed := s.tocEntries
	if len(printed) != len(s.tocResult) {
		printed = nil
	}
	out := make([]outlineTOCItem, len(s.tocResult))
	for i, it := range s.tocResult {
		out[i] = outlineTOCItem{idx: i, item: it, printed: "-"}
		if i < len(printed) {
			out[i].printed = outlinePrintedPage(printed[i].PrintedPage)
		}
	}
	return out
}

func (r *nativeReader) outlineTOCBody() {
	s := &r.outlineEdit
	sg := r.sig()
	ui.Column().Style(style.Width(340), style.Basis(340), style.Gap(spacePair)).Children(func() {
		ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center)).Children(func() {
			ui.Text(tr("目录在第"))
			fromIn := ui.TextInput(bind(r, &s.from)).Style(style.Width(44), outlineFieldLook).Label(tr("起始页"))
			ui.Text(tr("到"))
			toIn := ui.TextInput(bind(r, &s.to)).Style(style.Width(44), outlineFieldLook).Label(tr("结束页"))
			ui.Text(tr("页"))
			ui.Spacer()
			ui.Button(tr("读取")).Style(style.Height(24)).OnClick(r.do(r.readOutlineTOC))
			if r.opts.App != nil {
				r.opts.App.trackReaderTextInput(fromIn)
				r.opts.App.trackReaderTextInput(toIn)
			}
		})
		ui.Column().Style(style.Gap(spaceTight), style.Grow(1)).Children(func() {
			ui.Text(tr("读出来的文字，可以直接改，也可以自己粘贴")).Style(outlineMutedLook)
			text := bind(r, &s.tocText)
			tocIn := ui.TextArea(text).OnChange(func() {
				s.tocText = text.Peek()
				r.scheduleOutlineTOC()
				r.changed()
			}).Style(style.FontSize(12), style.Grow(1)).Label(tr("印刷目录文字"))
			if r.opts.App != nil {
				r.opts.App.trackReaderTextInput(tocIn)
			}
		})
		ui.Row().Style(style.Gap(spaceGroup), style.Align(style.Center)).Children(func() {
			ui.Text(tr("页码偏移"))
			offset := bind(r, &s.offset)
			offIn := ui.TextInput(offset).OnChange(func() {
				s.offset = offset.Peek()
				s.offsetTouched = true
				s.tocAuto = ""
				r.scheduleOutlineTOC()
				r.changed()
			}).Style(style.Width(52), outlineFieldLook).Label(tr("页码偏移"))
			if r.opts.App != nil {
				r.opts.App.trackReaderTextInput(offIn)
			}
			ui.Text(func() string {
				sg.rev.Get()
				if s.tocNote != "" {
					return s.tocNote
				}
				return s.tocAuto
			}).Style(outlineMutedLook, style.Grow(1), style.Shrink(1), style.SingleLine(true))
		})
	})
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Basis(0), outlineFrameLook).Children(func() {
		ui.Row().Style(style.Padding(spaceGroup, spacePair), outlineHeadLook).Children(func() {
			ui.Text(tr("生成结果")).Style(outlineMutedLook, style.Grow(1))
			ui.Text(tr("印刷页")).Style(outlineMutedLook, style.Width(56), style.TextAlign(style.End))
			ui.Text(tr("PDF 页")).Style(outlineMutedLook, style.Width(56), style.TextAlign(style.End))
		})
		ui.ScrollView().Style(style.Grow(1), style.Padding(spaceTight)).Children(func() {
			ui.Column().Children(func() {
				ui.For(r.outlineTOCItems, func(it outlineTOCItem) int { return it.idx }, func(row outlineTOCItem) {
					it := row.item
					ui.Row().Key(fmt.Sprintf("outline-toc-%d", row.idx)).Style(style.Height(outlineManualRowH), style.Padding(0, spaceGroup)).Children(func() {
						ui.Box().Style(style.Width(float32(it.Depth) * outlineIndentWidth))
						ui.Text(it.Title).Style(style.FontSize(12), style.SingleLine(true), style.Grow(1), style.Shrink(1))
						ui.Text(row.printed).Style(style.FontSize(12), style.Width(56), style.TextColor(style.Palette.TextMuted), style.TextAlign(style.End))
						ui.Text(strconv.Itoa(it.Page+1)).Style(style.FontSize(12), style.Width(56), style.TextAlign(style.End))
					})
				})
			})
		})
	})
}

func (r *nativeReader) outlinePreviewPane() {
	s := &r.outlineEdit
	sg := r.sig()
	step := func(icon, label string, dir int) {
		ui.ButtonBase().Style(outlineStepLook).Label(label).Tooltip(label).Children(func() {
			ui.Icon(icons.Get(icon)).Style(style.FontSize(13), style.TextColor(style.Palette.TextMuted))
		}).OnClick(r.do(func() { r.stepOutlinePreview(dir) }))
	}
	ui.Column().Style(style.Grow(1), style.Gap(spaceGroup), style.Padding(spacePair), style.Radius(6), style.Background(style.Palette.Surface)).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			ui.Text(func() string {
				sg.rev.Get()
				r.outlinePreviewSync()
				return r.outlinePreviewLabel()
			}).Style(outlineMutedLook)
			ui.Row().Style(style.Gap(spaceTight)).Children(func() {
				step("chevron-left", tr("上一页"), -1)
				step("chevron-right", tr("下一页"), 1)
			})
		})
		ui.Box().Style(style.Grow(1), style.Overflow(style.Clip), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Background)).Children(func() {
			ui.DynamicOn(func() *ui.Bitmap {
				sg.rev.Get()
				r.outlinePreviewSync()
				if s.previewPage != s.preview {
					return nil
				}
				return s.previewBmp
			}, func(bmp *ui.Bitmap) {
				if bmp != nil {
					ui.Image(bmp).Fit(ui.Contain).Style(style.Width(style.Fill), style.Height(style.Fill)).Label(tr("目录预览"))
				}
			})
		})
		ui.Button(tr("设为这条目录的页码")).Style(style.Height(26)).Disabled(func() bool {
			sg.rev.Get()
			r.outlinePreviewSync()
			return !r.outlinePreviewValid()
		}).OnClick(r.do(r.setOutlinePreviewPage))
	})
}

func (r *nativeReader) outlineSelectedDraft() (outlineDraft, bool) {
	s := &r.outlineEdit
	if s.sel < 0 || s.sel >= len(s.drafts) {
		return outlineDraft{}, false
	}
	return s.drafts[s.sel], true
}

func (r *nativeReader) outlinePreviewValid() bool {
	s := &r.outlineEdit
	if d, ok := r.outlineSelectedDraft(); !ok || !d.hasPage() {
		return false
	}
	return s.preview >= 0 && s.preview < r.pages
}

func (r *nativeReader) outlinePreviewLabel() string {
	s := &r.outlineEdit
	if d, ok := r.outlineSelectedDraft(); ok {
		switch {
		case d.URL != "":
			return tr("这条是网址，没有对应页面")
		case d.NoDest:
			return tr("这条没有跳转位置")
		}
	}
	if s.preview < 0 || s.preview >= r.pages {
		return tr("页码无效")
	}
	return trf("第 %d 页 · 印刷页码 %s", s.preview+1, r.pageLabelAt(s.preview))
}

func (r *nativeReader) outlinePreviewSync() {
	s := &r.outlineEdit
	if s.sel == s.previewFor {
		return
	}
	s.previewFor = s.sel
	s.preview = -1
	if d, ok := r.outlineSelectedDraft(); ok && d.hasPage() {
		if n, ok := outlineDraftPage(d); ok && n >= 1 && n <= r.pages {
			s.preview = n - 1
		}
	}
	s.previewBmp = nil
	s.previewPage = -1
}

func (r *nativeReader) stepOutlinePreview(dir int) {
	s := &r.outlineEdit
	if d, ok := r.outlineSelectedDraft(); !ok || !d.hasPage() {
		return
	}
	page := s.preview
	if page < 0 || page >= r.pages {
		page = r.currentPage()
	} else {
		page += dir
	}
	if page < 0 {
		page = 0
	}
	if page >= r.pages {
		page = r.pages - 1
	}
	if page < 0 {
		return
	}
	s.preview = page
}

func (r *nativeReader) stopOutlinePreview() {
	s := &r.outlineEdit
	if s.previewStop != nil {
		s.previewStop()
		s.previewStop = nil
	}
	s.previewGen++
	s.previewRend = -1
	s.previewPage = -1
	s.previewBmp = nil
}

func (r *nativeReader) requestOutlinePreview(page int) {
	s := &r.outlineEdit
	if page < 0 || page >= r.pages {
		return
	}
	if s.previewBmp != nil && s.previewPage == page {
		return
	}
	if s.previewRend == page {
		return
	}
	if app := r.opts.App; app == nil {
		return
	}
	if s.previewStop != nil {
		s.previewStop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.previewStop = cancel
	s.previewGen++
	gen := s.previewGen
	s.previewRend = page
	doc := r.doc
	app := r.opts.App
	go func() {
		var img *image.RGBA
		var err error
		if size, serr := doc.Size(page); serr != nil {
			err = serr
		} else if size.W > 0 {
			scale := outlinePreviewPx / size.W
			w := outlinePreviewPx
			h := max(1, int(size.H*scale+0.5))
			img = image.NewRGBA(image.Rect(0, 0, w, h))
			err = doc.Render(ctx, pdfapi.RenderRequest{Page: page, Scale: scale}, img)
		}
		app.onUI(func() {
			if r.outlineEdit.previewGen != gen {
				return
			}
			r.outlineEdit.previewRend = -1
			if err != nil || img == nil || ctx.Err() != nil {
				return
			}
			r.outlineEdit.previewBmp = ui.NewBitmap(img)
			r.outlineEdit.previewPage = page
			r.changed()
		})
	}()
}

func (r *nativeReader) setOutlinePreviewPage() {
	s := &r.outlineEdit
	if !r.outlinePreviewValid() {
		return
	}
	d := &s.drafts[s.sel]
	d.Page = strconv.Itoa(s.preview + 1)
	d.Rect = [4]float64{}
}

func (r *nativeReader) addOutlineRow() {
	s := &r.outlineEdit
	d := outlineDraft{Title: tr("新条目"), Page: strconv.Itoa(r.currentPage() + 1)}
	s.drafts, s.sel = outlineDraftInsert(s.drafts, s.sel, d)
	s.focus = true
}

func (r *nativeReader) deleteOutlineRow() {
	s := &r.outlineEdit
	s.drafts, s.sel = outlineDraftRemove(s.drafts, s.sel)
}

func (r *nativeReader) indentOutlineRow() {
	s := &r.outlineEdit
	outlineDraftIndent(s.drafts, s.sel)
}

func (r *nativeReader) outdentOutlineRow() {
	s := &r.outlineEdit
	outlineDraftOutdent(s.drafts, s.sel)
}

func (r *nativeReader) moveOutlineRow(from, to int) {
	s := &r.outlineEdit
	drafts, sel, ok := outlineDraftMove(s.drafts, from, to)
	if !ok {
		return
	}
	s.drafts, s.sel = drafts, sel
}

func (r *nativeReader) startOutlineDetect() {
	s := &r.outlineEdit
	if s.detecting {
		return
	}
	app := r.opts.App
	if app == nil {
		s.detected, s.detectErr = true, tr("阅读器不可用")
		return
	}
	s.detecting, s.detectErr = true, ""
	s.detectGen++
	gen := s.detectGen
	key := r.opts.Key
	go func() {
		var items []pdfapi.OutlineItem
		var err error
		doc, dispose, derr := app.openNativeDocument(key)
		if derr != nil {
			err = derr
		} else {
			if ed, ok := doc.(pdfapi.OutlineEditor); ok {
				items, err = ed.DetectOutline(context.Background())
			} else {
				err = pdfapi.ErrUnsupported
			}
			doc.Close()
			if dispose != nil {
				dispose()
			}
		}
		app.onUI(func() {
			if r.outlineEdit.detectGen != gen {
				return
			}
			defer r.changed()
			r.outlineEdit.detecting = false
			r.outlineEdit.detected = true
			if err != nil {
				r.outlineEdit.detectErr = err.Error()
				return
			}
			r.outlineEdit.found = items
			r.outlineEdit.checked = make([]bool, len(items))
			for i := range r.outlineEdit.checked {
				r.outlineEdit.checked[i] = true
			}
		})
	}()
}

func (r *nativeReader) applyOutlineDetected() {
	s := &r.outlineEdit
	items := make([]pdfapi.OutlineItem, 0, len(s.found))
	for i, it := range s.found {
		if i < len(s.checked) && s.checked[i] {
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		return
	}
	s.drafts = outlineDraftsFromItems(items)
	s.sel = 0
	s.tab = 0
	s.previewFor = -1
	r.stopOutlinePreview()
	r.outlinePreviewSync()
}

func (r *nativeReader) applyOutlineTOC() {
	s := &r.outlineEdit
	if len(s.tocResult) == 0 {
		return
	}
	s.drafts = outlineDraftsFromItems(s.tocResult)
	s.sel = 0
	s.tab = 0
	s.previewFor = -1
	r.stopOutlinePreview()
	r.outlinePreviewSync()
}

func (r *nativeReader) readOutlineTOC() {
	s := &r.outlineEdit
	from, err := strconv.Atoi(strings.TrimSpace(s.from))
	if err != nil || from < 1 {
		s.tocNote = tr("起始页不对")
		return
	}
	to, err := strconv.Atoi(strings.TrimSpace(s.to))
	if err != nil || to < from {
		s.tocNote = tr("结束页不对")
		return
	}
	if to > r.pages {
		to = r.pages
	}
	ctx := context.Background()
	var lines []string
	for i := from - 1; i < to; i++ {
		quads, err := r.doc.Text(ctx, i)
		if err != nil {
			continue
		}
		lines = append(lines, outlineTOCLines(quads)...)
	}
	s.tocText = strings.Join(lines, "\n")
	s.tocNote = ""
	s.tocResult = nil
	s.tocEntries = nil
	s.offsetTouched = false
	if strings.TrimSpace(s.tocText) == "" {
		s.tocNote = tr("这几页没有文字，可能是扫描件。先识别文字，或者自己把目录粘贴进来")
		return
	}
	r.runOutlineTOC()
}

func (r *nativeReader) outlineNow() time.Time {
	r.uiMu.Lock()
	c := r.uiCtx
	r.uiMu.Unlock()
	if c == nil {
		return time.Now()
	}
	return c.Now()
}

func (r *nativeReader) scheduleOutlineTOC() {
	s := &r.outlineEdit
	if s.tocCancel != nil {
		s.tocCancel()
		s.tocCancel = nil
	}
	s.tocDirty = true
	s.tocDue = r.outlineNow().Add(outlineTOCDelay)
	r.uiMu.Lock()
	c := r.uiCtx
	r.uiMu.Unlock()
	if c == nil {
		return
	}
	s.tocCancel = c.After(outlineTOCDelay, func() {
		r.outlineEdit.tocCancel = nil
		r.changed()
	})
}

func (r *nativeReader) applyOutlineTOCQuery() bool {
	s := &r.outlineEdit
	if !s.tocDirty || r.outlineNow().Before(s.tocDue) {
		return false
	}
	s.tocDirty = false
	r.runOutlineTOC()
	return true
}

func (r *nativeReader) runOutlineTOC() {
	s := &r.outlineEdit
	ed, ok := r.doc.(pdfapi.OutlineEditor)
	if !ok {
		s.tocNote = tr("这个文档不支持从印刷目录生成")
		return
	}
	lines := strings.Split(s.tocText, "\n")
	var offset *int
	if s.offsetTouched {
		v, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s.offset), "+")))
		if err == nil {
			offset = &v
		}
	}
	items, off, err := ed.OutlineFromTOC(context.Background(), lines, offset)
	if err != nil {
		s.tocNote = err.Error()
		return
	}
	s.tocResult = items
	s.tocEntries = zotero.ParseTOC(lines)
	if !s.offsetTouched {
		s.offset = fmt.Sprintf("%+d", off)
		s.tocAuto = trf("已自动算出：印刷第 1 页是 PDF 第 %d 页", off+1)
	}
}

func (r *nativeReader) requestOutlineSave() {
	if r.opts.ReadOnly {
		r.status = tr("文档只读")
		return
	}
	s := &r.outlineEdit
	if _, issue := outlineDraftIssue(s.drafts, r.pages); issue != "" {
		return
	}
	r.writeOutline()
}

func (r *nativeReader) writeOutline() {
	s := &r.outlineEdit
	items := outlineDraftItems(s.drafts)
	page := r.currentPage()
	err := r.rewritePageFile(func(ctx context.Context, ed pdfapi.Editor) ([]byte, error) {
		oe, ok := ed.(pdfapi.OutlineEditor)
		if !ok {
			return nil, pdfapi.ErrUnsupported
		}
		return oe.WriteOutline(ctx, items)
	})
	if err != nil {
		s.err = trf("保存失败：%s", err.Error())
		return
	}
	if err := r.reopenDocument(); err != nil {
		s.err = trf("保存后重新打开失败：%s", err.Error())
		return
	}
	r.reopenAttachmentTabs()
	r.openPage = page
	r.status = trf("已保存目录，共 %d 条", len(items))
	s.err = ""
	s.open = false
	r.stopOutlinePreview()
}

func (r *nativeReader) outlineEditUpkeep() {
	s := &r.outlineEdit
	if !s.open {
		if s.previewStop != nil || s.previewBmp != nil || s.previewRend >= 0 {
			r.stopOutlinePreview()
		}
		return
	}
	r.outlinePreviewSync()
	if s.tab == 0 && s.preview >= 0 {
		r.requestOutlinePreview(s.preview)
	}
	if s.tab == 2 && r.applyOutlineTOCQuery() {
		r.changed()
	}
}

func (r *nativeReader) outlineEditDialog() {
	s := &r.outlineEdit
	ui.Watch(r.sig().rev.Get, func(int, int) { r.outlineEditUpkeep() })
	marginModal(bind(r, &s.open), func() {
		tab := bind(r, &s.tab)
		ui.Column().Style(style.Width(outlineEditWidth), style.MaxWidth(style.Percent(100)), style.Height(outlineEditHeight), style.MaxHeight(style.Percent(100)), style.Gap(spacePair)).Children(func() {
			ui.Row().Style(style.Gap(spacePair), style.Align(style.Center)).Children(func() {
				ui.Text(tr("编辑目录")).Style(style.FontWeight(style.Bold))
				ui.Segmented(tab, tr("手动"), tr("按字号生成"), tr("从印刷目录")).Label(tr("编辑方式"))
			})
			ui.Row().Style(style.Grow(1), style.Gap(spacePair), style.Align(style.Stretch)).Children(func() {
				ui.DynamicOn(tab.Get, func(tab int) {
					switch tab {
					case 1:
						r.outlineFontBody()
					case 2:
						r.outlineTOCBody()
					default:
						r.outlineManualBody()
					}
				})
			})
			ui.Show(func() bool { return tab.Get() == 0 }, r.outlineManualFooter, r.outlinePickFooter)
		})
	})
}
