package app

import (
	"context"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode"
	"weak"

	"gotero/internal/flowdoc"
	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
	"gotero/internal/pdfreflow"
)

const biPrintedTOCScanPages = 25

var reBiTOCHead = regexp.MustCompile(`(?i)^(table\s+of\s+)?contents$|^目\s*录$|^目\s*次$`)

type biTOCCacheEntry struct {
	doc   pdfapi.Document
	items []pdfapi.OutlineItem
}

var biTOCCache sync.Map

func (d *biDoc) buildFlowTOC() []flowTOC {
	if d == nil || d.flowDoc == nil {
		return nil
	}
	blockPage := d.tocBlockPages()
	totalPages := d.res.Pages
	if d.doc != nil && d.doc.PageCount() > totalPages {
		totalPages = d.doc.PageCount()
	}
	if items := d.resolveOutlineItems(); len(items) > 0 {
		out := make([]flowTOC, 0, len(items))
		for _, it := range items {
			title := strings.TrimSpace(it.Title)
			if title == "" {
				continue
			}
			out = append(out, flowTOC{
				Title:   title,
				Level:   max(0, it.Depth),
				Chapter: 0,
				Block:   biMapPageToBlock(it.Page, blockPage, totalPages),
			})
		}
		if len(out) > 0 {
			return out
		}
	}
	return biHeadingTOC(d.flowDoc)
}

func (d *biDoc) tocBlockPages() []int {
	if d.flowDoc == nil {
		return nil
	}
	if len(d.blockPage) == len(d.flowDoc.Blocks) && len(d.blockPage) > 0 {
		return d.blockPage
	}
	blocks := d.flowDoc.Blocks
	byID := make(map[string]int, len(d.res.Blocks))
	for k, b := range d.res.Blocks {
		byID[b.ID] = k
	}
	bp := make([]int, len(blocks))
	cur := -1
	for i, b := range blocks {
		for _, id := range b.IDs {
			if k, ok := byID[id]; ok {
				cur = k
				break
			}
		}
		if cur >= 0 {
			bp[i] = d.res.Blocks[cur].Page
		}
	}
	return bp
}

func (d *biDoc) resolveOutlineItems() []pdfapi.OutlineItem {
	if d.doc == nil {
		return nil
	}
	wp := weak.Make(d)
	if v, ok := biTOCCache.Load(wp); ok {
		if ce, ok := v.(*biTOCCacheEntry); ok && ce.doc == d.doc {
			return ce.items
		}
	}
	ctx := d.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	items := biResolveDocOutline(ctx, d.doc)
	biTOCCache.Store(wp, &biTOCCacheEntry{doc: d.doc, items: items})
	runtime.AddCleanup(d, func(k weak.Pointer[biDoc]) {
		biTOCCache.Delete(k)
	}, wp)
	return items
}

func biResolveDocOutline(ctx context.Context, doc pdfapi.Document) []pdfapi.OutlineItem {
	if outline, err := doc.Outline(ctx); err == nil && len(outline) > 0 {
		clean := make([]pdfapi.OutlineItem, 0, len(outline))
		for _, it := range outline {
			if strings.TrimSpace(it.Title) != "" {
				clean = append(clean, it)
			}
		}
		if len(clean) > 0 {
			return clean
		}
	}
	return biDetectPrintedTOC(ctx, doc)
}

func biDetectPrintedTOC(ctx context.Context, doc pdfapi.Document) []pdfapi.OutlineItem {
	numPages := doc.PageCount()
	if numPages <= 0 {
		return nil
	}
	scanEnd := min(biPrintedTOCScanPages, numPages)
	quadsByPage := make([][]pdfapi.Quad, scanEnd)
	sizes := make([]pdfapi.Size, scanEnd)
	scanPages := make([]pdfreflow.Page, scanEnd)
	for i := 0; i < scanEnd; i++ {
		if ctx.Err() != nil {
			return nil
		}
		sz, err := doc.Size(i)
		if err == nil {
			sizes[i] = sz
		}
		qs, err := doc.Text(ctx, i)
		if err != nil {
			continue
		}
		quadsByPage[i] = qs
		pg := pdfreflow.Page{W: sz.W, H: sz.H}
		for _, q := range qs {
			r, ok := biQuadRect(q)
			if !ok {
				continue
			}
			szVal := q.Size
			if szVal <= 0 {
				szVal = r.H()
			}
			pg.Lines = append(pg.Lines, pdfreflow.Line{
				Text: strings.TrimSpace(q.Text),
				Rect: r,
				Size: szVal,
				OCR:  q.OCR,
			})
		}
		scanPages[i] = pg
	}
	noise := pdfreflow.DetectOCRWatermarks(scanPages)

	var allTOCLines []string
	inTOC := false
	gap := 0
	for i := 0; i < scanEnd; i++ {
		qs := quadsByPage[i]
		if len(qs) == 0 {
			if inTOC {
				gap++
				if gap >= 2 {
					break
				}
			}
			continue
		}
		lines, hasHeader := biTOCLinesFromQuads(qs, sizes[i].W, sizes[i].H)
		if len(lines) == 0 {
			if inTOC {
				gap++
				if gap >= 2 {
					break
				}
			}
			continue
		}
		entries := zotero.ParseTOCWithNoise(lines, noise)
		nonEmpty := 0
		for _, ln := range lines {
			t := strings.TrimSpace(ln)
			if t != "" && !reBiTOCHead.MatchString(t) {
				nonEmpty++
			}
		}
		isPage := false
		switch {
		case hasHeader && len(entries) >= 3:
			isPage = true
		case inTOC && len(entries) >= 3 && len(entries)*2 >= max(nonEmpty, 1):
			isPage = true
		case !inTOC && len(entries) >= 6 && len(entries)*2 >= max(nonEmpty, 1) && biTOCMonotonic(entries):
			isPage = true
		}
		if isPage {
			inTOC = true
			gap = 0
			allTOCLines = append(allTOCLines, lines...)
		} else if inTOC {
			gap++
			if gap >= 2 {
				break
			}
		}
	}
	if len(allTOCLines) == 0 {
		return nil
	}
	entries := zotero.ParseTOCWithNoise(allTOCLines, noise)
	if len(entries) < 3 {
		return nil
	}
	offset := zotero.BestPageOffset(entries, numPages, func(i int) string {
		if ctx.Err() != nil || i < 0 || i >= numPages {
			return ""
		}
		var qs []pdfapi.Quad
		if i < scanEnd {
			qs = quadsByPage[i]
		} else {
			var err error
			qs, err = doc.Text(ctx, i)
			if err != nil {
				return ""
			}
		}
		var sb strings.Builder
		for _, q := range qs {
			sb.WriteString(q.Text)
			sb.WriteByte(' ')
		}
		return sb.String()
	})
	nested := zotero.TOCOutline(entries, offset, numPages)
	return biFlattenZoteroOutline(nested)
}

func biQuadRect(q pdfapi.Quad) (pdfapi.Rect, bool) {
	if strings.TrimSpace(q.Text) == "" || len(q.Rects) == 0 {
		return pdfapi.Rect{}, false
	}
	r := q.Rects[0]
	for _, rc := range q.Rects[1:] {
		r = r.Union(rc)
	}
	return r, true
}

func biTOCLinesFromQuads(quads []pdfapi.Quad, pageW, pageH float32) ([]string, bool) {
	type frag struct {
		text string
		rect pdfapi.Rect
		h    float32
	}
	frags := make([]frag, 0, len(quads))
	maxX1 := float32(0)
	maxY1 := float32(0)
	for _, q := range quads {
		t := strings.TrimSpace(q.Text)
		r, ok := biQuadRect(q)
		if !ok || t == "" {
			continue
		}
		h := max(r.H(), q.Size)
		if h <= 0 {
			h = 10
		}
		if r.X1 > maxX1 {
			maxX1 = r.X1
		}
		if r.Y1 > maxY1 {
			maxY1 = r.Y1
		}
		frags = append(frags, frag{text: t, rect: r, h: h})
	}
	if len(frags) == 0 {
		return nil, false
	}
	if pageW <= 0 {
		pageW = maxX1
	}
	if pageH <= 0 {
		pageH = maxY1
	}
	sort.SliceStable(frags, func(i, j int) bool {
		if frags[i].rect.Y0 != frags[j].rect.Y0 {
			return frags[i].rect.Y0 < frags[j].rect.Y0
		}
		return frags[i].rect.X0 < frags[j].rect.X0
	})

	type row struct {
		text string
		x0   float32
		y0   float32
		h    float32
	}
	var rows []row
	cur := []frag{frags[0]}
	curY0 := frags[0].rect.Y0
	curMid := (frags[0].rect.Y0 + frags[0].rect.Y1) / 2
	curMinH := frags[0].h
	flush := func() {
		sort.SliceStable(cur, func(i, j int) bool {
			return cur[i].rect.X0 < cur[j].rect.X0
		})
		var sb strings.Builder
		sb.WriteString(cur[0].text)
		maxH := cur[0].h
		for i := 1; i < len(cur); i++ {
			gap := cur[i].rect.X0 - cur[i-1].rect.X1
			if gap > max(cur[i-1].h*1.2, 10) {
				sb.WriteString("  ")
			} else {
				sb.WriteByte(' ')
			}
			sb.WriteString(cur[i].text)
			if cur[i].h > maxH {
				maxH = cur[i].h
			}
		}
		rows = append(rows, row{
			text: sb.String(),
			x0:   cur[0].rect.X0,
			y0:   cur[0].rect.Y0,
			h:    maxH,
		})
	}
	for i := 1; i < len(frags); i++ {
		f := frags[i]
		mid := (f.rect.Y0 + f.rect.Y1) / 2
		tol := max(min(curMinH, f.h)*0.6, 2)
		if outlineAbsF(f.rect.Y0-curY0) <= tol || outlineAbsF(mid-curMid) <= tol {
			cur = append(cur, f)
			if f.h < curMinH {
				curMinH = f.h
			}
			continue
		}
		flush()
		cur = []frag{f}
		curY0 = f.rect.Y0
		curMid = mid
		curMinH = f.h
	}
	flush()

	hasHeader := false
	minX := float32(1e9)
	for _, r := range rows {
		trimmed := strings.TrimSpace(r.text)
		if reBiTOCHead.MatchString(trimmed) {
			if pageH <= 0 || r.y0 <= pageH*0.35 {
				hasHeader = true
			}
			continue
		}
		if biIsPurePageNum(trimmed) {
			continue
		}
		if pageW > 0 && r.x0 > pageW*0.55 {
			continue
		}
		if r.x0 < minX {
			minX = r.x0
		}
	}
	if minX >= 1e8 {
		minX = 0
	}

	out := make([]string, 0, len(rows))
	for _, r := range rows {
		trimmed := strings.TrimSpace(r.text)
		if trimmed == "" {
			continue
		}
		if reBiTOCHead.MatchString(trimmed) || biIsPurePageNum(trimmed) {
			out = append(out, trimmed)
			continue
		}
		indent := 0
		dx := r.x0 - minX
		if minX > 0 && dx >= max(10, r.h*0.8) && (pageW <= 0 || r.x0 <= pageW*0.55) {
			indent = 2
			if dx >= max(36, r.h*3.0) {
				indent = 4
			}
		}
		if indent > 0 {
			out = append(out, strings.Repeat(" ", indent)+trimmed)
		} else {
			out = append(out, trimmed)
		}
	}
	return out, hasHeader
}

func biIsPurePageNum(s string) bool {
	if s == "" {
		return false
	}
	digits := true
	for _, r := range s {
		if r < '0' || r > '9' {
			digits = false
			break
		}
	}
	if digits {
		return true
	}
	for _, r := range strings.ToLower(s) {
		switch r {
		case 'i', 'v', 'x', 'l', 'c', 'd', 'm', '\u0456', '\u0445', '\u03bd':
		default:
			if !unicode.IsSpace(r) {
				return false
			}
		}
	}
	return true
}

func biTOCMonotonic(entries []zotero.TOCEntry) bool {
	pairs, nonDec := 0, 0
	prev := 0
	hasPrev := false
	for _, e := range entries {
		if e.PrintedPage <= 0 {
			continue
		}
		if hasPrev {
			pairs++
			if e.PrintedPage >= prev {
				nonDec++
			}
		}
		prev = e.PrintedPage
		hasPrev = true
	}
	return pairs >= 3 && nonDec*4 >= pairs*3
}

func biFlattenZoteroOutline(items []zotero.OutlineItem) []pdfapi.OutlineItem {
	var out []pdfapi.OutlineItem
	var walk func(its []zotero.OutlineItem, depth int)
	walk = func(its []zotero.OutlineItem, depth int) {
		for _, it := range its {
			page := -1
			if it.Location != nil {
				page = it.Location.Position.PageIndex
			}
			out = append(out, pdfapi.OutlineItem{
				Title: strings.TrimSpace(it.Title),
				Page:  page,
				Depth: depth,
			})
			walk(it.Items, depth+1)
		}
	}
	walk(items, 0)
	return out
}

func biMapPageToBlock(page int, blockPage []int, totalPages int) int {
	if page < 0 || len(blockPage) == 0 {
		return -1
	}
	minPage := blockPage[0]
	maxPage := blockPage[0]
	firstGT := -1
	for i, p := range blockPage {
		if p == page {
			return i
		}
		if p < minPage {
			minPage = p
		}
		if p > maxPage {
			maxPage = p
		}
		if p > page && firstGT < 0 {
			firstGT = i
		}
	}
	if page >= minPage && page <= maxPage {
		if firstGT >= 0 {
			return firstGT
		}
		return len(blockPage) - 1
	}
	if page < minPage {
		if minPage <= 3 {
			return 0
		}
		return -1
	}
	if totalPages > 0 && maxPage >= totalPages-3 {
		return len(blockPage) - 1
	}
	return -1
}

func biHeadingTOC(doc *flowdoc.Doc) []flowTOC {
	if doc == nil {
		return nil
	}
	var out []flowTOC
	for i, b := range doc.Blocks {
		if b.Kind != flowdoc.KindHeading {
			continue
		}
		title := strings.TrimSpace(blockText(b))
		if title == "" {
			continue
		}
		out = append(out, flowTOC{
			Title:   title,
			Level:   max(0, b.Level-1),
			Chapter: 0,
			Block:   i,
		})
	}
	return out
}
