//go:build mygo_v0_pending

package app

import (
	"context"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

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
		return "网址"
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
				return i + 1, fmt.Sprintf("第 %d 条页码超出范围（共 %d 页）", i+1, pages)
			}
		}
		if strings.TrimSpace(d.Title) == "" {
			return i + 1, fmt.Sprintf("第 %d 条标题是空的", i+1)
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
			d.Page = "网址"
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

func (r *nativeReader) outlineManualRow(c *ui.Context, i int) {
	t := c.Theme()
	s := &r.outlineEdit
	d := &s.drafts[i]
	selected := s.sel == i
	row := ui.Row(c.Key(fmt.Sprintf("outline-row-%d", i))).Height(outlineManualRowH).Padding(0, 6).Gap(6).
		AlignItems(ui.Center).Radius(5).Focusable().Label(fmt.Sprintf("目录第 %d 条 %s", i+1, d.Title))
	switch {
	case selected:
		row.Background(t.Selection)
	case row.Hovered():
		row.Background(t.SurfaceHover)
	}
	row.Drag(outlineRowDrag{idx: i})
	if _, over := ui.DragOver[outlineRowDrag](row); over {
		row.Border(1, t.Accent)
	}
	if drag, ok := ui.Drop[outlineRowDrag](row); ok {
		r.moveOutlineRow(drag.idx, i)
	}
	row.Children(func() {
		ui.Icon(c, icons.Get("grip-vertical")).FontSize(12).TextColor(t.TextMuted)
		ui.Box(c).Width(float32(d.Depth) * outlineIndentWidth)
		if selected {
			title := ui.TextInput(c, &d.Title).Grow(1).Shrink(1).Height(24).FontSize(12).Label("标题")
			if s.focus {
				s.focus = false
				title.Focus()
			}
			if title.Changed() {
				normalizeOutlineDrafts(s.drafts)
			}
			title.OnShortcut(0, ui.KeyTab, r.indentOutlineRow).OnShortcut(ui.Shift, ui.KeyTab, r.outdentOutlineRow)
			if !d.hasPage() {
				ui.TextInput(c, &d.Page).Width(52).Height(24).FontSize(12).Label("PDF 页码").ReadOnly(true)
			} else {
				page := ui.TextInput(c, &d.Page).Width(52).Height(24).FontSize(12).Label("PDF 页码")
				page.OnShortcut(0, ui.KeyTab, r.indentOutlineRow).OnShortcut(ui.Shift, ui.KeyTab, r.outdentOutlineRow)
				if page.Changed() {
					outlineDraftSetPage(d, d.Page)
					normalizeOutlineDrafts(s.drafts)
				}
			}
		} else {
			ui.Text(c, d.Title).FontSize(12).SingleLine().Grow(1).Shrink(1)
			ui.Text(c, d.pageText()).FontSize(12).Width(52).TextColor(t.TextMuted).TextAlign(ui.End)
		}
	})
	if row.Clicked() {
		s.sel = i
	}
}

func outlineToolButton(c *ui.Context, icon, label string) bool {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(26).Padding(0, 7).Radius(5).Gap(4).AlignItems(ui.Center).Label(label).Tooltip(label)
	hovered := b.Hovered()
	if hovered {
		b.Background(t.SurfaceHover)
	}
	hoverFade(b, hovered)
	b.Children(func() {
		ui.Icon(c, icons.Get(icon)).FontSize(14).TextColor(t.Text)
		ui.Text(c, label).FontSize(12)
	})
	return b.Clicked()
}

func (r *nativeReader) outlineManualBody(c *ui.Context) {
	t := c.Theme()
	s := &r.outlineEdit
	ui.Column(c).Grow(1).Shrink(1).Basis(0).Border(1, t.Border).Radius(6).Clip().Children(func() {
		ui.Row(c).Height(36).Padding(0, 6).Gap(2).AlignItems(ui.Center).Background(t.Surface).
			BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			if outlineToolButton(c, "plus", "新增") {
				r.addOutlineRow()
			}
			if outlineToolButton(c, "indent-increase", "降一级") {
				r.indentOutlineRow()
			}
			if outlineToolButton(c, "indent-decrease", "升一级") {
				r.outdentOutlineRow()
			}
			if outlineToolButton(c, "trash-2", "删除") {
				r.deleteOutlineRow()
			}
			ui.Spacer(c)
			ui.Text(c, fmt.Sprintf("共 %d 条", len(s.drafts))).FontSize(11).TextColor(t.TextMuted).Padding(0, 6)
		})
		ui.Row(c).Padding(6, 12, 6, 28).Children(func() {
			ui.Text(c, "标题").FontSize(11).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, "PDF 页").FontSize(11).TextColor(t.TextMuted).Width(60).TextAlign(ui.End)
		})
		ui.Scroll(c).Grow(1).Padding(4).Children(func() {
			ui.Column(c).Children(func() {
				for i := range s.drafts {
					r.outlineManualRow(c, i)
				}
			})
		})
	})
	ui.Column(c).Width(outlinePreviewWidth).Basis(outlinePreviewWidth).Children(func() {
		r.outlinePreviewPane(c)
	})
}

func (r *nativeReader) outlineManualFooter(c *ui.Context) {
	t := c.Theme()
	s := &r.outlineEdit
	_, issue := outlineDraftIssue(s.drafts, r.pages)
	hint, color := "Tab 降一级，Shift+Tab 升一级，拖动换位置。保存会替换原 PDF，批注不受影响。", t.TextMuted
	switch {
	case s.err != "":
		hint, color = s.err, t.Danger
	case issue != "":
		hint, color = issue, t.Danger
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, hint).FontSize(11).TextColor(color).Grow(1).Shrink(1).SingleLine()
		if ui.Button(c, "取消").Clicked() {
			s.open = false
		}
		if ui.PrimaryButton(c, "保存目录").Disabled(issue != "" || r.opts.ReadOnly).Clicked() {
			r.requestOutlineSave()
		}
	})
}

func (r *nativeReader) outlineFontBody(c *ui.Context) {
	t := c.Theme()
	s := &r.outlineEdit
	if !s.detected && !s.detecting {
		r.startOutlineDetect()
	}
	text, color := "", t.TextMuted
	switch {
	case s.detecting:
		text = "正在检测…"
	case s.detectErr != "":
		text, color = s.detectErr, t.Danger
	case len(s.found) == 0:
		if s.detected {
			text = "没找到像标题的文字。这份 PDF 可能是扫描件，先识别文字再试"
		}
	case s.detected:
		text = fmt.Sprintf("按字号找到 %d 条标题。这是草稿，可能认错，把不是标题的取消勾选", len(s.found))
	}
	ui.Column(c).Grow(1).Shrink(1).Basis(0).Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 10).Radius(6).Background(t.Surface).Children(func() {
			ui.Text(c, text).FontSize(12).TextColor(color).Grow(1).Shrink(1).SingleLine()
			if ui.Button(c, "重新检测").Height(24).Disabled(s.detecting).Clicked() {
				r.startOutlineDetect()
			}
		})
		ui.Column(c).Grow(1).Border(1, t.Border).Radius(6).Clip().Children(func() {
			ui.Row(c).Padding(6, 12).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
				ui.Box(c).Width(16)
				ui.Text(c, "标题").FontSize(11).TextColor(t.TextMuted).Grow(1)
				ui.Text(c, "PDF 页").FontSize(11).TextColor(t.TextMuted).Width(60).TextAlign(ui.End)
			})
			ui.Scroll(c).Grow(1).Padding(2, 4).Children(func() {
				ui.Column(c).Children(func() {
					for i, it := range s.found {
						if i >= len(s.checked) {
							break
						}
						on := &s.checked[i]
						color := t.TextMuted
						if *on {
							color = t.Text
						}
						ui.Row(c.Key(fmt.Sprintf("outline-found-%d", i))).Height(outlineFontRowH).Padding(0, 8).Gap(8).
							AlignItems(ui.Center).Radius(5).Children(func() {
							ui.Checkbox(c, on, "").Label(it.Title)
							ui.Box(c).Width(float32(it.Depth) * outlineIndentWidth)
							ui.Text(c, it.Title).FontSize(12).TextColor(color).SingleLine().Grow(1).Shrink(1)
							ui.Text(c, strconv.Itoa(it.Page+1)).FontSize(12).Width(60).TextColor(t.TextMuted).TextAlign(ui.End)
						})
					}
				})
			})
		})
	})
}

func (r *nativeReader) outlinePickFooter(c *ui.Context) {
	t := c.Theme()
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
	hint, color := fmt.Sprintf("已选 %d 条，会替换当前的目录", n), t.TextMuted
	if s.tab == 2 {
		hint = fmt.Sprintf("共 %d 条，会替换当前的目录", n)
	}
	if s.err != "" {
		hint, color = s.err, t.Danger
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, hint).FontSize(11).TextColor(color).Grow(1).Shrink(1).SingleLine()
		if ui.Button(c, "取消").Clicked() {
			s.open = false
		}
		if ui.PrimaryButton(c, "用这份，继续改").Disabled(n == 0).Clicked() {
			if s.tab == 1 {
				r.applyOutlineDetected()
			} else {
				r.applyOutlineTOC()
			}
		}
	})
}

func (r *nativeReader) outlineTOCBody(c *ui.Context) {
	t := c.Theme()
	s := &r.outlineEdit
	r.applyOutlineTOCQuery(c)
	ui.Column(c).Width(340).Basis(340).Gap(10).Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "目录在第")
			ui.TextInput(c, &s.from).Width(44).Height(24).FontSize(12).Label("起始页")
			ui.Text(c, "到")
			ui.TextInput(c, &s.to).Width(44).Height(24).FontSize(12).Label("结束页")
			ui.Text(c, "页")
			ui.Spacer(c)
			if ui.Button(c, "读取").Height(24).Clicked() {
				r.readOutlineTOC()
			}
		})
		ui.Column(c).Gap(4).Grow(1).Children(func() {
			ui.Text(c, "读出来的文字，可以直接改，也可以自己粘贴").FontSize(11).TextColor(t.TextMuted)
			area := ui.TextArea(c, &s.tocText).FontSize(12).Grow(1).Label("印刷目录文字")
			if area.Changed() {
				r.scheduleOutlineTOC(c)
			}
		})
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "页码偏移")
			offset := ui.TextInput(c, &s.offset).Width(52).Height(24).FontSize(12).Label("页码偏移")
			if offset.Changed() {
				s.offsetTouched = true
				s.tocAuto = ""
				r.scheduleOutlineTOC(c)
			}
			hint := s.tocAuto
			if s.tocNote != "" {
				hint = s.tocNote
			}
			ui.Text(c, hint).FontSize(11).TextColor(t.TextMuted).Grow(1).Shrink(1).SingleLine()
		})
	})
	ui.Column(c).Grow(1).Shrink(1).Basis(0).Border(1, t.Border).Radius(6).Clip().Children(func() {
		ui.Row(c).Padding(6, 12).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
			ui.Text(c, "生成结果").FontSize(11).TextColor(t.TextMuted).Grow(1)
			ui.Text(c, "印刷页").FontSize(11).TextColor(t.TextMuted).Width(56).TextAlign(ui.End)
			ui.Text(c, "PDF 页").FontSize(11).TextColor(t.TextMuted).Width(56).TextAlign(ui.End)
		})
		ui.Scroll(c).Grow(1).Padding(4).Children(func() {
			ui.Column(c).Children(func() {
				printed := s.tocEntries
				if len(printed) != len(s.tocResult) {
					printed = nil
				}
				for i, it := range s.tocResult {
					label := "-"
					if i < len(printed) {
						label = outlinePrintedPage(printed[i].PrintedPage)
					}
					ui.Row(c.Key(fmt.Sprintf("outline-toc-%d", i))).Height(outlineManualRowH).Padding(0, 8).Children(func() {
						ui.Box(c).Width(float32(it.Depth) * outlineIndentWidth)
						ui.Text(c, it.Title).FontSize(12).SingleLine().Grow(1).Shrink(1)
						ui.Text(c, label).FontSize(12).Width(56).TextColor(t.TextMuted).TextAlign(ui.End)
						ui.Text(c, strconv.Itoa(it.Page+1)).FontSize(12).Width(56).TextAlign(ui.End)
					})
				}
			})
		})
	})
}

func (r *nativeReader) outlinePreviewPane(c *ui.Context) {
	t := c.Theme()
	s := &r.outlineEdit
	ui.Column(c).Grow(1).Gap(8).Padding(10).Radius(6).Background(t.Surface).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
			ui.Text(c, r.outlinePreviewLabel()).FontSize(11).TextColor(t.TextMuted)
			ui.Row(c).Gap(2).Children(func() {
				prev := ui.ButtonBase(c).Size(22, 22).Radius(5).Label("上一页").Tooltip("上一页")
				hovered := prev.Hovered()
				if hovered {
					prev.Background(t.SurfaceHover)
				}
				hoverFade(prev, hovered)
				prev.Children(func() {
					ui.Icon(c, icons.Get("chevron-left")).FontSize(13).TextColor(t.TextMuted)
				})
				if prev.Clicked() {
					r.stepOutlinePreview(-1)
				}
				next := ui.ButtonBase(c).Size(22, 22).Radius(5).Label("下一页").Tooltip("下一页")
				nextHovered := next.Hovered()
				if nextHovered {
					next.Background(t.SurfaceHover)
				}
				hoverFade(next, nextHovered)
				next.Children(func() {
					ui.Icon(c, icons.Get("chevron-right")).FontSize(13).TextColor(t.TextMuted)
				})
				if next.Clicked() {
					r.stepOutlinePreview(1)
				}
			})
		})
		page := ui.Box(c).Grow(1).Clip().Border(1, t.Border).Background(t.Background)
		page.Children(func() {
			if s.previewBmp != nil && s.previewPage == s.preview {
				ui.Image(c, s.previewBmp).Fit(ui.Contain).Fill().Label("目录预览")
			}
		})
		if ui.Button(c, "设为这条目录的页码").Height(26).Disabled(!r.outlinePreviewValid()).Clicked() {
			r.setOutlinePreviewPage()
		}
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
			return "这条是网址，没有对应页面"
		case d.NoDest:
			return "这条没有跳转位置"
		}
	}
	if s.preview < 0 || s.preview >= r.pages {
		return "页码无效"
	}
	return fmt.Sprintf("第 %d 页 · 印刷页码 %s", s.preview+1, r.pageLabelAt(s.preview))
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
	d := outlineDraft{Title: "新条目", Page: strconv.Itoa(r.currentPage() + 1)}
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
		s.detected, s.detectErr = true, "阅读器不可用"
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
		s.tocNote = "起始页不对"
		return
	}
	to, err := strconv.Atoi(strings.TrimSpace(s.to))
	if err != nil || to < from {
		s.tocNote = "结束页不对"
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
		s.tocNote = "这几页没有文字，可能是扫描件。先识别文字，或者自己把目录粘贴进来"
		return
	}
	r.runOutlineTOC()
}

func (r *nativeReader) scheduleOutlineTOC(c *ui.Context) {
	s := &r.outlineEdit
	s.tocDirty = true
	s.tocDue = c.Now().Add(outlineTOCDelay)
	c.After(outlineTOCDelay)
}

func (r *nativeReader) applyOutlineTOCQuery(c *ui.Context) {
	s := &r.outlineEdit
	if !s.tocDirty || c.Now().Before(s.tocDue) {
		return
	}
	s.tocDirty = false
	r.runOutlineTOC()
}

func (r *nativeReader) runOutlineTOC() {
	s := &r.outlineEdit
	ed, ok := r.doc.(pdfapi.OutlineEditor)
	if !ok {
		s.tocNote = "这个文档不支持从印刷目录生成"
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
		s.tocAuto = fmt.Sprintf("已自动算出：印刷第 1 页是 PDF 第 %d 页", off+1)
	}
}

func (r *nativeReader) requestOutlineSave() {
	if r.opts.ReadOnly {
		r.status = "文档只读"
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
		s.err = "保存失败：" + err.Error()
		return
	}
	if err := r.reopenDocument(); err != nil {
		s.err = "保存后重新打开失败：" + err.Error()
		return
	}
	r.reopenAttachmentTabs()
	r.openPage = page
	r.status = fmt.Sprintf("已保存目录，共 %d 条", len(items))
	s.err = ""
	s.open = false
	r.stopOutlinePreview()
}

func (r *nativeReader) outlineEditDialog(c *ui.Context) {
	s := &r.outlineEdit
	if s.open {
		r.outlinePreviewSync()
		marginModal(c, &s.open, func() {
			ui.Column(c).Width(outlineEditWidth).MaxWidthPercent(100).Height(outlineEditHeight).MaxHeightPercent(100).Gap(12).Children(func() {
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "编辑目录").Bold()
					ui.Segmented(c, &s.tab, "手动", "按字号生成", "从印刷目录").Label("编辑方式")
				})
				ui.Row(c).Grow(1).Gap(12).AlignItems(ui.Stretch).Children(func() {
					switch s.tab {
					case 1:
						r.outlineFontBody(c)
					case 2:
						r.outlineTOCBody(c)
					default:
						r.outlineManualBody(c)
					}
				})
				switch s.tab {
				case 1, 2:
					r.outlinePickFooter(c)
				default:
					r.outlineManualFooter(c)
				}
			})
		})
		if s.tab == 0 && s.preview >= 0 {
			r.requestOutlinePreview(s.preview)
		}
	} else {
		r.stopOutlinePreview()
	}
}
