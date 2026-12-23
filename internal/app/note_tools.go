package app

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/icons"
	"gotero/internal/note"
)

type noteSwatch struct {
	name string
	hex  string
}

var (
	noteTextSwatches = []noteSwatch{
		{name: "默认", hex: ""},
		{name: "朱红", hex: "#c43c2b"},
		{name: "琥珀", hex: "#b45309"},
		{name: "松绿", hex: "#047857"},
		{name: "靛蓝", hex: "#1d4ed8"},
		{name: "紫罗兰", hex: "#6d28d9"},
		{name: "墨灰", hex: "#6b7280"},
	}
	noteHighlightSwatches = []noteSwatch{
		{name: "无高亮", hex: ""},
		{name: "暖黄", hex: "#fff3a3"},
		{name: "浅绿", hex: "#d1fae5"},
		{name: "天蓝", hex: "#dbeafe"},
		{name: "樱粉", hex: "#fce7f3"},
		{name: "淡紫", hex: "#ede9fe"},
	}
	noteCodeLanguages = []struct {
		label string
		lang  string
	}{
		{label: "纯文本", lang: ""},
		{label: "Python", lang: "python"},
		{label: "Go", lang: "go"},
		{label: "JavaScript", lang: "javascript"},
		{label: "TypeScript", lang: "typescript"},
		{label: "SQL", lang: "sql"},
		{label: "LaTeX", lang: "latex"},
		{label: "Bash", lang: "bash"},
		{label: "JSON", lang: "json"},
	}
)

type noteLinkCandidate struct {
	Key   string
	Title string
	Meta  string
}

type noteHeadingItem struct {
	Index  int
	Level  int
	Title  string
	Offset int
}

type noteFindHit struct {
	Start int
	End   int
	Para  int
}

func (e *noteEditor) applyTextColor(hex string, c *ui.Context) {
	if e == nil || e.doc == nil {
		return
	}
	var col s.Color
	if hex != "" {
		col, _ = note.ParseCSSColor(hex)
	}
	e.doc.Format(func(a *richtext.Attributes) {
		a.Color = col
	})
	e.onEditorChange(c)
}

func (e *noteEditor) applyHighlightColor(hex string, c *ui.Context) {
	if e == nil || e.doc == nil {
		return
	}
	var col s.Color
	if hex != "" {
		col, _ = note.ParseCSSColor(hex)
	}
	e.doc.Format(func(a *richtext.Attributes) {
		a.Background = col
	})
	e.onEditorChange(c)
}

func (e *noteEditor) insertHR() {
	if e == nil || e.doc == nil {
		return
	}
	att := note.NewHRAttachment()
	e.dressHRAttachment(att)
	e.doc.Edit(func(ed *richtext.Edit) {
		txt := ed.Text()
		a, z := ed.Selection()
		if a > z {
			a, z = z, a
		}
		spans := collectParaSpans(txt)
		var paraStart, paraEnd int
		var paraStyle richtext.ParagraphStyle
		for _, ps := range spans {
			if a >= ps.start && a <= ps.end {
				paraStart, paraEnd, paraStyle = ps.start, ps.end, ps.para.Style
				break
			}
		}
		hrPos := a
		if a == paraStart && z == paraEnd && paraEnd == paraStart {
			ed.ReplaceString(a, z, string(richtext.ObjectReplacement)+"\n", richtext.Attributes{Attachment: att})
			ed.FormatParagraphs(hrPos, hrPos, func(st *richtext.ParagraphStyle) {
				*st = note.HRStyle(paraStyle)
			})
			ed.FormatParagraphs(hrPos+2, hrPos+2, func(st *richtext.ParagraphStyle) {
				*st = richtext.ParagraphStyle{Quote: paraStyle.Quote, QuoteDepth: paraStyle.QuoteDepth}
			})
			ed.Select(hrPos+2, hrPos+2)
			return
		}
		if a > paraStart {
			ed.ReplaceString(a, z, "\n", richtext.Attributes{})
			hrPos = a + 1
			ed.ReplaceString(hrPos, hrPos, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
		} else {
			ed.ReplaceString(a, z, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
		}
		ed.ReplaceString(hrPos+1, hrPos+1, "\n", richtext.Attributes{})
		ed.FormatParagraphs(hrPos, hrPos, func(st *richtext.ParagraphStyle) {
			*st = note.HRStyle(paraStyle)
		})
		ed.FormatParagraphs(hrPos+2, hrPos+2, func(st *richtext.ParagraphStyle) {
			*st = richtext.ParagraphStyle{Quote: paraStyle.Quote, QuoteDepth: paraStyle.QuoteDepth}
		})
		ed.Select(hrPos+2, hrPos+2)
	})
}

func (e *noteEditor) setCodeBlock(lang string) {
	if e == nil || e.doc == nil {
		return
	}
	e.doc.FormatParagraphs(func(p *richtext.ParagraphStyle) {
		p.CodeBlock = true
		p.CodeInfo = lang
		p.Heading = 0
		p.List = richtext.NoList
		p.Row = richtext.NoRow
	})
}

func (e *noteEditor) setCallout(kind string) {
	if e == nil || e.doc == nil {
		return
	}
	e.doc.FormatParagraphs(func(p *richtext.ParagraphStyle) {
		*p = note.WithCallout(*p, kind)
	})
}

func (e *noteEditor) insertItemLink(key, title string) {
	if e == nil || e.doc == nil || strings.TrimSpace(key) == "" {
		return
	}
	label := strings.TrimSpace(title)
	if label == "" {
		label = key
	}
	href := "gotero://item/" + strings.TrimSpace(key)
	e.doc.Edit(func(ed *richtext.Edit) {
		a, z := ed.Selection()
		if a > z {
			a, z = z, a
		}
		ed.ReplaceString(a, z, label, richtext.Attributes{Link: href})
		ed.FormatParagraphs(a, a, func(st *richtext.ParagraphStyle) {
			if st.CodeBlock {
				st.CodeBlock = false
				st.CodeInfo = ""
			}
		})
		end := a + utf8.RuneCountInString(label)
		ed.Select(end, end)
	})
}

func (e *noteEditor) insertImageFromFile(path string) error {
	if e == nil || e.doc == nil {
		return fmt.Errorf("note editor not ready")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > note.MaxNoteImageBytes {
		return fmt.Errorf("图片文件为空或超过大小限制")
	}
	mimeType := http.DetectContentType(data)
	switch mimeType {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
	default:
		return fmt.Errorf("不支持的图片格式：%s", mimeType)
	}
	bmp, err := ui.DecodeBitmap(data)
	if err != nil {
		return err
	}
	bw, bh := bmp.Size()
	w, h := float32(bw), float32(bh)
	if w <= 0 || h <= 0 {
		w, h = noteImageWidth, noteImageHeight
	} else if maxW := e.cardCitationWidth(); w > maxW {
		h = h * (maxW / w)
		w = maxW
	}
	alt := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if alt == "" {
		alt = "图片"
	}
	src := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
	rawHTML := fmt.Sprintf(`<img alt="%s" src="%s">`, noteEscapeAttr(alt), src)
	atom := &note.Atom{
		Kind:   note.AtomImage,
		Label:  alt,
		HTML:   rawHTML,
		Width:  w,
		Height: h,
	}
	att := &richtext.Attachment{
		Name:   alt,
		Image:  bmp,
		Width:  w,
		Height: h,
		Data:   atom,
	}
	e.doc.Edit(func(ed *richtext.Edit) {
		a, z := ed.Selection()
		if a > z {
			a, z = z, a
		}
		ed.ReplaceString(a, z, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
		ed.Select(a+1, a+1)
	})
	return nil
}

func noteEscapeAttr(s string) string {
	return strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func tableParagraphs(rows, cols int) []richtext.Paragraph {
	if rows < 1 {
		rows = 1
	}
	if cols < 1 {
		cols = 1
	}
	colSpec := strings.Repeat("-", cols)
	sepText := strings.Repeat(string(richtext.CellSeparator), cols-1)
	out := make([]richtext.Paragraph, rows)
	for r := 0; r < rows; r++ {
		kind := richtext.BodyRow
		if r == 0 {
			kind = richtext.HeaderRow
		}
		var runs []richtext.Run
		if sepText != "" {
			runs = []richtext.Run{{Text: sepText}}
		}
		out[r] = richtext.Paragraph{
			Style: richtext.ParagraphStyle{Row: kind, Columns: colSpec},
			Runs:  runs,
		}
	}
	return out
}

func (e *noteEditor) insertTable(rows, cols int) {
	if e == nil || e.doc == nil {
		return
	}
	tbl := richtext.TextOf(tableParagraphs(rows, cols)...)
	e.doc.Edit(func(ed *richtext.Edit) {
		txt := ed.Text()
		a, z := ed.Selection()
		if a > z {
			a, z = z, a
		}
		spans := collectParaSpans(txt)
		at := a
		inNonEmpty := false
		for _, ps := range spans {
			if a >= ps.start && a <= ps.end {
				inNonEmpty = ps.end > ps.start && a > ps.start
				break
			}
		}
		if inNonEmpty {
			ed.ReplaceString(a, z, "\n", richtext.Attributes{})
			at = a + 1
			ed.Replace(at, at, tbl)
		} else {
			ed.Replace(a, z, tbl)
		}
		ed.Select(at, at)
	})
}

type tableContext struct {
	spans      []paraSpan
	tableStart int
	tableEnd   int
	curRow     int
	curCol     int
	ncols      int
}

func (e *noteEditor) caretTableContext() (tableContext, bool) {
	if e == nil || e.doc == nil {
		return tableContext{}, false
	}
	txt := ui.Untrack(e.doc.Text)
	spans := collectParaSpans(txt)
	a, _ := e.doc.Selection()
	curIdx := -1
	for i, ps := range spans {
		if a >= ps.start && a <= ps.end {
			curIdx = i
			break
		}
	}
	if curIdx < 0 || spans[curIdx].para.Style.Row == richtext.NoRow {
		return tableContext{}, false
	}
	tStart := curIdx
	for tStart > 0 && spans[tStart-1].para.Style.Row != richtext.NoRow {
		if spans[tStart].para.Style.Row == richtext.HeaderRow {
			break
		}
		tStart--
	}
	tEnd := curIdx
	for tEnd+1 < len(spans) && spans[tEnd+1].para.Style.Row == richtext.BodyRow {
		tEnd++
	}
	ncols := len(spans[tStart].para.Style.Columns)
	for i := tStart; i <= tEnd; i++ {
		if c := strings.Count(spans[i].text, string(richtext.CellSeparator)) + 1; c > ncols {
			ncols = c
		}
	}
	if ncols < 1 {
		ncols = 1
	}
	relOff := a - spans[curIdx].start
	curCol := 0
	for k, r := range []rune(spans[curIdx].text) {
		if k >= relOff {
			break
		}
		if r == richtext.CellSeparator {
			curCol++
		}
	}
	return tableContext{
		spans:      spans,
		tableStart: tStart,
		tableEnd:   tEnd,
		curRow:     curIdx - tStart,
		curCol:     curCol,
		ncols:      ncols,
	}, true
}

func splitParaCells(runs []richtext.Run, ncols int) [][]richtext.Run {
	cells := [][]richtext.Run{nil}
	sep := string(richtext.CellSeparator)
	for _, r := range runs {
		if r.Attributes.Attachment != nil {
			cells[len(cells)-1] = append(cells[len(cells)-1], r)
			continue
		}
		txt := r.Text
		for {
			part, rest, cut := strings.Cut(txt, sep)
			if part != "" {
				cells[len(cells)-1] = append(cells[len(cells)-1], richtext.Run{Text: part, Attributes: r.Attributes})
			}
			if !cut {
				break
			}
			cells = append(cells, nil)
			txt = rest
		}
	}
	for len(cells) < ncols {
		cells = append(cells, nil)
	}
	return cells
}

func joinParaCells(cells [][]richtext.Run) []richtext.Run {
	var out []richtext.Run
	for i, cell := range cells {
		if i > 0 {
			out = append(out, richtext.Run{Text: string(richtext.CellSeparator)})
		}
		out = append(out, cell...)
	}
	return out
}

func (e *noteEditor) replaceTable(ctx tableContext, rows []richtext.Paragraph, caret int) {
	startOff := ctx.spans[ctx.tableStart].start
	endOff := ctx.spans[ctx.tableEnd].end
	repl := richtext.TextOf(rows...)
	e.doc.Edit(func(ed *richtext.Edit) {
		ed.Replace(startOff, endOff, repl)
		if caret < 0 {
			caret = startOff
		}
		if maxPos := ed.Text().Len(); caret > maxPos {
			caret = maxPos
		}
		ed.Select(caret, caret)
	})
}

func (e *noteEditor) addTableRow() {
	ctx, ok := e.caretTableContext()
	if !ok {
		return
	}
	baseCols := ctx.spans[ctx.tableStart].para.Style.Columns
	if len(baseCols) < ctx.ncols {
		baseCols += strings.Repeat("-", ctx.ncols-len(baseCols))
	}
	newRow := richtext.Paragraph{
		Style: richtext.ParagraphStyle{
			Row:        richtext.BodyRow,
			Columns:    baseCols,
			Quote:      ctx.spans[ctx.tableStart].para.Style.Quote,
			QuoteDepth: ctx.spans[ctx.tableStart].para.Style.QuoteDepth,
			Indent:     ctx.spans[ctx.tableStart].para.Style.Indent,
		},
		Runs: joinParaCells(make([][]richtext.Run, ctx.ncols)),
	}
	var rows []richtext.Paragraph
	for i := ctx.tableStart; i <= ctx.tableEnd; i++ {
		rows = append(rows, ctx.spans[i].para)
		if i-ctx.tableStart == ctx.curRow {
			rows = append(rows, newRow)
		}
	}
	e.replaceTable(ctx, rows, ctx.spans[ctx.tableStart+ctx.curRow].end+1)
}

func (e *noteEditor) addTableCol() {
	ctx, ok := e.caretTableContext()
	if !ok {
		return
	}
	insertAt := ctx.curCol + 1
	var rows []richtext.Paragraph
	for i := ctx.tableStart; i <= ctx.tableEnd; i++ {
		p := ctx.spans[i].para
		cols := p.Style.Columns
		for len(cols) < ctx.ncols {
			cols += "-"
		}
		pos := min(insertAt, len(cols))
		p.Style.Columns = cols[:pos] + "-" + cols[pos:]
		cells := splitParaCells(p.Runs, ctx.ncols)
		cpos := min(insertAt, len(cells))
		next := make([][]richtext.Run, 0, len(cells)+1)
		next = append(next, cells[:cpos]...)
		next = append(next, nil)
		next = append(next, cells[cpos:]...)
		p.Runs = joinParaCells(next)
		rows = append(rows, p)
	}
	e.replaceTable(ctx, rows, ctx.spans[ctx.tableStart+ctx.curRow].start)
}

func (e *noteEditor) deleteTableRow() {
	ctx, ok := e.caretTableContext()
	if !ok || ctx.tableEnd == ctx.tableStart {
		return
	}
	var rows []richtext.Paragraph
	for i := ctx.tableStart; i <= ctx.tableEnd; i++ {
		if i-ctx.tableStart == ctx.curRow {
			continue
		}
		rows = append(rows, ctx.spans[i].para)
	}
	if ctx.curRow == 0 && len(rows) > 0 && ctx.spans[ctx.tableStart].para.Style.Row == richtext.HeaderRow {
		rows[0].Style.Row = richtext.HeaderRow
	}
	e.replaceTable(ctx, rows, ctx.spans[ctx.tableStart].start)
}

func (e *noteEditor) deleteTableCol() {
	ctx, ok := e.caretTableContext()
	if !ok || ctx.ncols <= 1 {
		return
	}
	delAt := min(ctx.curCol, ctx.ncols-1)
	var rows []richtext.Paragraph
	for i := ctx.tableStart; i <= ctx.tableEnd; i++ {
		p := ctx.spans[i].para
		cols := p.Style.Columns
		for len(cols) < ctx.ncols {
			cols += "-"
		}
		p.Style.Columns = cols[:delAt] + cols[delAt+1:]
		cells := splitParaCells(p.Runs, ctx.ncols)
		next := make([][]richtext.Run, 0, len(cells)-1)
		next = append(next, cells[:delAt]...)
		next = append(next, cells[delAt+1:]...)
		p.Runs = joinParaCells(next)
		rows = append(rows, p)
	}
	e.replaceTable(ctx, rows, ctx.spans[ctx.tableStart].start)
}

func noteHeadings(doc *richtext.Document) []noteHeadingItem {
	if doc == nil {
		return nil
	}
	var out []noteHeadingItem
	spans := collectParaSpans(ui.Untrack(doc.Text))
	for i, ps := range spans {
		if ps.para.Style.Heading <= 0 {
			continue
		}
		title := strings.TrimSpace(strings.ReplaceAll(ps.text, string(richtext.ObjectReplacement), ""))
		if title == "" {
			continue
		}
		out = append(out, noteHeadingItem{
			Index:  i,
			Level:  ps.para.Style.Heading,
			Title:  title,
			Offset: ps.start,
		})
	}
	return out
}

func (e *noteEditor) jumpToHeading(h noteHeadingItem) {
	if e == nil || e.doc == nil {
		return
	}
	e.doc.SetSelection(h.Offset, h.Offset)
	e.doc.ScrollToParagraph(h.Index, s.Start)
	e.focusEditor()
}

func findNoteMatches(txt richtext.Text, query string) []noteFindHit {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	qRunes := []rune(q)
	qLen := len(qRunes)
	var hits []noteFindHit
	spans := collectParaSpans(txt)
	for pi, ps := range spans {
		pRunes := []rune(strings.ToLower(ps.text))
		if len(pRunes) < qLen {
			continue
		}
		for i := 0; i <= len(pRunes)-qLen; i++ {
			match := true
			for k := 0; k < qLen; k++ {
				if pRunes[i+k] != qRunes[k] {
					match = false
					break
				}
			}
			if match {
				hits = append(hits, noteFindHit{
					Start: ps.start + i,
					End:   ps.start + i + qLen,
					Para:  pi,
				})
				i += qLen - 1
			}
		}
	}
	return hits
}

func (e *noteEditor) openFind() {
	if e == nil {
		return
	}
	es := e.sig()
	e.findOpen = true
	es.findOpen.Set(true)
	e.updateFindQuery(es.findQuery.Peek())
}

func (e *noteEditor) closeFind() {
	if e == nil {
		return
	}
	e.findOpen = false
	e.findHits = nil
	e.findIdx = 0
	if e.sigs != nil {
		e.sigs.findOpen.Set(false)
		e.sigs.findCount.Set(0)
		e.sigs.findIdx.Set(0)
	}
	e.focusEditor()
}

func (e *noteEditor) updateFindQuery(q string) {
	if e == nil || e.doc == nil {
		return
	}
	es := e.sig()
	e.findQuery = q
	e.findHits = findNoteMatches(ui.Untrack(e.doc.Text), q)
	if len(e.findHits) == 0 {
		e.findIdx = 0
		es.findCount.Set(0)
		es.findIdx.Set(0)
		return
	}
	if e.findIdx < 0 || e.findIdx >= len(e.findHits) {
		e.findIdx = 0
	}
	es.findCount.Set(len(e.findHits))
	es.findIdx.Set(e.findIdx)
	e.selectFindHit(e.findIdx)
}

func (e *noteEditor) stepFind(delta int) {
	if e == nil || len(e.findHits) == 0 {
		return
	}
	n := len(e.findHits)
	e.findIdx = (e.findIdx + delta%n + n) % n
	e.sig().findIdx.Set(e.findIdx)
	e.selectFindHit(e.findIdx)
}

func (e *noteEditor) selectFindHit(idx int) {
	if e == nil || e.doc == nil || idx < 0 || idx >= len(e.findHits) {
		return
	}
	h := e.findHits[idx]
	e.doc.SetSelection(h.Start, h.End)
	e.doc.ScrollToParagraph(h.Para, s.Center)
}

func noteFindBar(e *noteEditor) {
	es := e.sig()
	ui.Show(es.findOpen.Get, func() {
		ui.Row().Style(
			s.NoShrink(true), s.Padding(spaceTight, spaceGroup), s.Gap(spaceGroup), s.Align(s.Center),
			s.Background(marginStyle.Margin), s.BorderWidth(0, 0, 1, 0), s.BorderColor(marginStyle.Separator),
		).Children(func() {
			ui.Icon(icons.Get("search")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			inp := ui.TextInput(es.findQuery).
				Placeholder(tr("在笔记中查找…")).
				OnSubmit(func() { e.stepFind(1) }).
				AutoFocus().
				Style(s.Grow(1), s.MinWidth(80)).
				Label(tr("在笔记中查找")).
				OnChange(func() { e.updateFindQuery(es.findQuery.Peek()) })
			inp.OnKey(func(k ui.KeyEvent) bool {
				if k.Key == ui.KeyEscape {
					e.closeFind()
					return true
				}
				return false
			})
			ui.Text(func() string {
				cnt := es.findCount.Get()
				if cnt == 0 {
					return "0"
				}
				return fmt.Sprintf("%d / %d", es.findIdx.Get()+1, cnt)
			}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
			navBtn := func(key, tip, icon string, fn func()) {
				ui.ButtonBase().Key("note-find-"+key).
					Style(
						s.Width(22), s.Height(22), s.Radius(4), s.Justify(s.Center), s.Align(s.Center),
						s.TextColor(s.Palette.TextMuted),
						hoverFade(s.Background(marginStyle.Fill), s.TextColor(s.Palette.Text)),
					).
					Label(tip).Tooltip(tip).OnClick(fn).
					Children(func() { ui.Icon(icons.Get(icon)).Style(s.FontSize(12)) })
			}
			navBtn("prev", tr("上一个匹配"), "chevron-up", func() { e.stepFind(-1) })
			navBtn("next", tr("下一个匹配"), "chevron-down", func() { e.stepFind(1) })
			navBtn("close", tr("关闭查找"), "x", e.closeFind)
		})
	})
}

func noteColorPopover(anchor ui.Element, e *noteEditor) {
	es := e.sig()
	marginPopover(anchor, es.colorOpen, func() {
		ui.Column().Style(s.Gap(spaceTight), s.Padding(spaceTight)).Children(func() {
			ui.Text(tr("文字颜色")).Style(s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
				for _, sw := range noteTextSwatches {
					sw := sw
					bg := s.Palette.Surface
					if sw.hex != "" {
						bg = s.Hex(sw.hex)
					}
					ui.ButtonBase().Key("note-fg-"+sw.name).KeepFocus().
						Style(
							s.Width(20), s.Height(20), s.Radius(999), s.Justify(s.Center), s.Align(s.Center),
							s.Background(bg), s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
						).
						Label(tr(sw.name)).Tooltip(tr(sw.name)).
						OnClick(func() {
							e.applyTextColor(sw.hex, ui.Current())
						}).
						Children(func() {
							if sw.hex == "" {
								ui.Text("A").Style(s.FontSize(10), s.TextColor(s.Palette.Text))
							}
						})
				}
			})
			ui.Text(tr("高亮背景")).Style(s.Margin(spaceGroup, 0, 0, 0), s.FontSize(11), s.FontWeight(500), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Gap(spaceTight), s.Align(s.Center)).Children(func() {
				for _, sw := range noteHighlightSwatches {
					sw := sw
					bg := s.Palette.Surface
					if sw.hex != "" {
						bg = s.Hex(sw.hex)
					}
					ui.ButtonBase().Key("note-bg-"+sw.name).KeepFocus().
						Style(
							s.Width(20), s.Height(20), s.Radius(4), s.Justify(s.Center), s.Align(s.Center),
							s.Background(bg), s.BorderWidth(1), s.BorderColor(marginStyle.Separator),
						).
						Label(tr(sw.name)).Tooltip(tr(sw.name)).
						OnClick(func() {
							e.applyHighlightColor(sw.hex, ui.Current())
						}).
						Children(func() {
							if sw.hex == "" {
								ui.Icon(icons.Get("x")).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
							}
						})
				}
			})
		})
	})
}

func noteInsertMenu(m *ui.Menu, e *noteEditor) {
	c := ui.Current()
	m.Item(tr("待办清单")).OnClick(func() {
		e.doc.ToggleList(richtext.Tasks)
		e.onEditorChange(c)
	})
	m.Item(tr("行内代码")).OnClick(func() {
		e.doc.ToggleCode()
		e.onEditorChange(c)
	})
	m.Submenu(tr("代码块"), func(sub *ui.Menu) {
		for _, item := range noteCodeLanguages {
			lang := item.lang
			sub.Item(tr(item.label)).OnClick(func() {
				e.setCodeBlock(lang)
				e.onEditorChange(c)
			})
		}
	})
	m.Submenu(tr("提示块"), func(sub *ui.Menu) {
		for _, kind := range note.CalloutKinds {
			k := kind
			look := noteCalloutLook(k, false)
			sub.Item(look.label).OnClick(func() {
				e.setCallout(k)
				e.onEditorChange(c)
			})
		}
	})
	m.Separator()
	if _, inTable := e.caretTableContext(); inTable {
		m.Submenu(tr("表格操作"), func(sub *ui.Menu) {
			sub.Item(tr("在下方插入行")).OnClick(func() { e.addTableRow(); e.onEditorChange(c) })
			sub.Item(tr("在右侧插入列")).OnClick(func() { e.addTableCol(); e.onEditorChange(c) })
			sub.Separator()
			sub.Item(tr("删除当前行")).OnClick(func() { e.deleteTableRow(); e.onEditorChange(c) })
			sub.Item(tr("删除当前列")).OnClick(func() { e.deleteTableCol(); e.onEditorChange(c) })
		})
	} else {
		m.Item(tr("插入表格 (3×3)")).OnClick(func() {
			e.insertTable(3, 3)
			e.onEditorChange(c)
		})
	}
	m.Item(tr("分割线")).OnClick(func() {
		e.insertHR()
		e.onEditorChange(c)
	})
	if e.pickImageFn != nil {
		m.Item(tr("插入图片…")).OnClick(e.pickImageFn)
	}
	if e.searchItemsFn != nil {
		m.Item(tr("插入文献链接…")).OnClick(func() {
			es := e.sig()
			es.itemLinkQuery.Set("")
			es.itemLinkOpen.Set(true)
		})
	}
	m.Separator()
	m.Submenu(tr("对齐方式"), func(sub *ui.Menu) {
		sub.Item(tr("左对齐")).OnClick(func() { e.doc.SetAlign(richtext.AlignStart); e.onEditorChange(c) })
		sub.Item(tr("居中对齐")).OnClick(func() { e.doc.SetAlign(richtext.AlignCenter); e.onEditorChange(c) })
		sub.Item(tr("右对齐")).OnClick(func() { e.doc.SetAlign(richtext.AlignEnd); e.onEditorChange(c) })
	})
}

func noteItemLinkPopover(anchor ui.Element, e *noteEditor) {
	if e.searchItemsFn == nil {
		return
	}
	es := e.sig()
	marginPopover(anchor, es.itemLinkOpen, func() {
		ui.Column().Style(s.Width(280), s.Gap(spaceGroup)).Children(func() {
			ui.TextInput(es.itemLinkQuery).
				Placeholder(tr("搜索条目以插入链接…")).
				Label(tr("搜索条目")).
				AutoFocus().
				Style(s.Width(s.Fill))
			ui.DynamicOn(es.itemLinkQuery.Get, func(q string) {
				items := e.searchItemsFn(q)
				if len(items) == 0 {
					ui.Text(tr("没有匹配的条目")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(spaceGroup, spaceTight))
					return
				}
				ui.Column().Style(s.Gap(spaceTight), s.MaxHeight(200), s.Overflow(s.Scroll)).Children(func() {
					for _, it := range items {
						it := it
						ui.ButtonBase().Key("note-itemlink-"+it.Key).
							Style(
								s.Width(s.Fill), s.Padding(spaceTight, spaceGroup), s.Radius(5), s.Direction(s.Vertical), s.Align(s.Start), s.Gap(0),
								hoverFade(s.Background(marginStyle.Fill)),
							).
							Label(it.Title).
							OnClick(func() {
								e.insertItemLink(it.Key, it.Title)
								e.onEditorChange(ui.Current())
								es.itemLinkOpen.Set(false)
							}).
							Children(func() {
								ui.Text(it.Title).Style(s.FontSize(12.5), s.TextColor(s.Palette.Text), s.SingleLine(true))
								if it.Meta != "" {
									ui.Text(it.Meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
								}
							})
					}
				})
			})
		})
	})
}

func (a *App) pickNoteImage(e *noteEditor) {
	if e == nil {
		return
	}
	paths, err := a.openDialog(mygo.OpenDialogOptions{
		Title: tr("插入图片"),
		Filters: []mygo.FileFilter{
			{Name: tr("图片"), Extensions: []string{"png", "jpg", "jpeg", "webp", "gif"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return
	}
	if err := e.insertImageFromFile(paths[0]); err != nil {
		a.setStatus(tr("插入图片失败：") + err.Error())
		return
	}
	e.onEditorChange(ui.Current())
	a.saveNote()
}

func (a *App) searchNoteLinkCandidates(query string) []noteLinkCandidate {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []noteLinkCandidate
	for _, row := range a.all {
		if row.Type == "note" || row.Type == "attachment" || row.Type == "annotation" || a.st == nil {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(row.Title), q) && !strings.Contains(strings.ToLower(row.Creators), q) {
			continue
		}
		key, err := a.st.ItemKey(row.ID)
		if err != nil || key == "" {
			continue
		}
		meta := strings.TrimSpace(strings.Join([]string{row.Creators, row.Date}, " · "))
		meta = strings.Trim(meta, " ·")
		out = append(out, noteLinkCandidate{Key: key, Title: row.Title, Meta: meta})
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func (a *App) exportNoteMarkdown(e *noteEditor) {
	if e == nil || e.doc == nil {
		return
	}
	md := note.ToMarkdown(ui.Untrack(e.doc.Text))
	name := strings.TrimSpace(e.parentTitle)
	if name == "" {
		name = "note"
	}
	name = strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(name) + ".md"
	path, err := a.saveDialog(mygo.SaveDialogOptions{
		Title:       tr("导出为 Markdown"),
		DefaultPath: name,
		Filters:     []mygo.FileFilter{{Name: "Markdown", Extensions: []string{"md"}}},
	})
	if err != nil || path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
		a.setStatus(tr("导出失败：") + err.Error())
		return
	}
	a.setStatus(tr("已导出到 ") + path)
}
