package pdfreflow

import (
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"weak"

	"gotero/internal/pdfapi"
)

var (
	reOCRDomain       = regexp.MustCompile(`(?i)(?:https?://\S+|www\.[a-z0-9-]+(?:\.[a-z0-9-]+)+(?:/\S*)?|\b[a-z0-9-]+(?:\.[a-z0-9-]+)*\.(?:com|org|net|edu|gov|io|co|info|biz|me|cc|tv|uk|de|fr|cn|jp|ru|xyz|site|online|club|vip|top|pdf)\b(?:/\S*)?)`)
	reTOCLineOCR      = regexp.MustCompile(`^(.*?\S)(?:\s*[.·•…_\-]{2,}\s*|\s{1,}|\s*…\s*)([0-9]{1,4}|[ivxlcdmIVXLCDM]{1,7})$`)
	reLeadNumHeader   = regexp.MustCompile(`^(\d{2,4})\s+(.+)$`)
	reTrailNumHeader  = regexp.MustCompile(`^(.+?)\s+(\d{2,4})$`)
	reSectionNumTitle = regexp.MustCompile(`(?i)^(chapter|part|section|appendix|book|volume|figure|fig\.|table|tab\.|act|scene|lesson|unit|module)\b`)
)

var ocrContinuationWords = map[string]bool{
	"the": true, "a": true, "an": true, "of": true, "to": true, "in": true,
	"on": true, "at": true, "for": true, "with": true, "from": true, "by": true,
	"as": true, "or": true, "and": true, "but": true, "that": true, "which": true,
	"who": true, "into": true, "onto": true, "upon": true, "is": true, "are": true,
	"was": true, "were": true, "be": true, "been": true, "has": true, "have": true,
	"had": true, "can": true, "will": true, "would": true, "should": true,
	"could": true, "this": true, "these": true, "those": true, "their": true,
	"his": true, "her": true, "its": true, "our": true, "your": true, "not": true,
	"if": true, "when": true, "where": true, "while": true, "because": true,
	"although": true, "de": true, "la": true, "el": true, "los": true, "las": true,
	"del": true, "que": true, "con": true, "por": true, "para": true, "en": true,
	"y": true,
}

type ocrColSpan struct {
	x0 float32
	x1 float32
}

type ocrWatermarkCluster struct {
	rep    string
	yFrac  float32
	global bool
}

type ocrDocProfile struct {
	watermarks      []ocrWatermarkCluster
	dominantScripts map[string]bool
	totalLetters    int
	pageSpan        []ocrColSpan
}

var ocrProfileCache sync.Map

func (b *builder) ocrProfile() *ocrDocProfile {
	wp := weak.Make(b)
	if v, ok := ocrProfileCache.Load(wp); ok {
		return v.(*ocrDocProfile)
	}
	p := buildOCRDocProfile(b.pages)
	ocrProfileCache.Store(wp, p)
	runtime.AddCleanup(b, func(k weak.Pointer[builder]) {
		ocrProfileCache.Delete(k)
	}, wp)
	return p
}

func DetectOCRWatermarks(pages []Page) []string {
	prof := buildOCRDocProfile(pages)
	out := make([]string, 0, len(prof.watermarks))
	for _, w := range prof.watermarks {
		out = append(out, w.rep)
	}
	return out
}

func buildOCRDocProfile(pages []Page) *ocrDocProfile {
	prof := &ocrDocProfile{
		dominantScripts: map[string]bool{},
		pageSpan:        make([]ocrColSpan, len(pages)),
	}
	scriptCounts := map[string]int{}
	type occ struct {
		page  int
		yFrac float32
	}
	type rawCluster struct {
		rep  string
		occs []occ
	}
	var clusters []rawCluster

	for pi, p := range pages {
		var longX0, longX1 float32
		var allX0, allX1 float32
		hasLong, hasAll := false, false
		for _, l := range p.Lines {
			t := strings.TrimSpace(l.Text)
			if t == "" {
				continue
			}
			if !inMargin(p, l.Rect) {
				for _, r := range t {
					if sc := ocrRuneScript(r); sc != "" {
						scriptCounts[sc]++
						prof.totalLetters++
					}
				}
				if !hasAll {
					allX0, allX1, hasAll = l.Rect.X0, l.Rect.X1, true
				} else {
					allX0 = min(allX0, l.Rect.X0)
					allX1 = max(allX1, l.Rect.X1)
				}
				if utf8.RuneCountInString(t) >= 20 {
					if !hasLong {
						longX0, longX1, hasLong = l.Rect.X0, l.Rect.X1, true
					} else {
						longX0 = min(longX0, l.Rect.X0)
						longX1 = max(longX1, l.Rect.X1)
					}
				}
			}
			rc := utf8.RuneCountInString(t)
			if rc < 4 || rc > 60 || rePageNum.MatchString(t) {
				continue
			}
			k := ocrNormKey(t)
			if len(k) < 4 {
				continue
			}
			yf := float32(0.5)
			if p.H > 0 {
				yf = midY(l.Rect) / p.H
			}
			matched := false
			for ci := range clusters {
				if ocrFuzzyMatch(clusters[ci].rep, k) {
					clusters[ci].occs = append(clusters[ci].occs, occ{page: pi, yFrac: yf})
					matched = true
					break
				}
			}
			if !matched {
				clusters = append(clusters, rawCluster{rep: k, occs: []occ{{page: pi, yFrac: yf}}})
			}
		}
		if hasLong {
			prof.pageSpan[pi] = ocrColSpan{x0: longX0, x1: longX1}
		} else if hasAll {
			prof.pageSpan[pi] = ocrColSpan{x0: allX0, x1: allX1}
		}
	}

	for sc, n := range scriptCounts {
		if prof.totalLetters > 0 && (n*20 >= prof.totalLetters || (prof.totalLetters < 400 && n >= 20)) {
			prof.dominantScripts[sc] = true
		}
	}

	minPages := 3
	if len(pages) < 3 {
		return prof
	}
	for _, cl := range clusters {
		allPages := map[int]bool{}
		for _, o := range cl.occs {
			allPages[o.page] = true
		}
		if len(allPages) < minPages {
			continue
		}
		bestBand := 0
		bestY := float32(0.5)
		for _, anchor := range cl.occs {
			seen := map[int]bool{}
			for _, o := range cl.occs {
				if abs32(o.yFrac-anchor.yFrac) <= 0.18 {
					seen[o.page] = true
				}
			}
			if len(seen) > bestBand {
				bestBand = len(seen)
				bestY = anchor.yFrac
			}
		}
		if bestBand >= minPages {
			prof.watermarks = append(prof.watermarks, ocrWatermarkCluster{rep: cl.rep, yFrac: bestY})
		} else if len(pages) >= 5 && len(allPages) >= 4 {
			prof.watermarks = append(prof.watermarks, ocrWatermarkCluster{rep: cl.rep, global: true})
		}
	}
	return prof
}

func ocrRuneScript(r rune) string {
	switch {
	case unicode.Is(unicode.Latin, r):
		return "Latin"
	case unicode.Is(unicode.Han, r), unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
		return "CJK"
	case unicode.Is(unicode.Hangul, r):
		return "Hangul"
	case unicode.Is(unicode.Arabic, r):
		return "Arabic"
	case unicode.Is(unicode.Cyrillic, r):
		return "Cyrillic"
	case unicode.Is(unicode.Hebrew, r):
		return "Hebrew"
	case unicode.Is(unicode.Devanagari, r):
		return "Devanagari"
	case unicode.Is(unicode.Thai, r):
		return "Thai"
	case unicode.Is(unicode.Greek, r):
		return "Greek"
	case unicode.IsLetter(r):
		return "Other"
	}
	return ""
}

func ocrNormKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func ocrEditDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	na, nb := len(ra), len(rb)
	if na == 0 {
		return nb
	}
	if nb == 0 {
		return na
	}
	prev := make([]int, nb+1)
	cur := make([]int, nb+1)
	for j := 0; j <= nb; j++ {
		prev[j] = j
	}
	for i := 1; i <= na; i++ {
		cur[0] = i
		for j := 1; j <= nb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			v := prev[j] + 1
			if cur[j-1]+1 < v {
				v = cur[j-1] + 1
			}
			if prev[j-1]+cost < v {
				v = prev[j-1] + cost
			}
			cur[j] = v
		}
		prev, cur = cur, prev
	}
	return prev[nb]
}

func ocrDigitsOnlyDiff(a, b string) bool {
	strip := func(s string) string {
		var out strings.Builder
		for _, r := range s {
			if !unicode.IsDigit(r) {
				out.WriteRune(r)
			}
		}
		return out.String()
	}
	return strip(a) == strip(b) && a != b
}

func ocrFuzzyMatch(a, b string) bool {
	if a == b {
		return true
	}
	la, lb := utf8.RuneCountInString(a), utf8.RuneCountInString(b)
	diff := la - lb
	if diff < 0 {
		diff = -diff
	}
	if la < 6 || lb < 6 || diff > 2 {
		return false
	}
	if ocrDigitsOnlyDiff(a, b) {
		return false
	}
	limit := 1
	if la >= 10 && lb >= 10 {
		limit = 2
	}
	return ocrEditDistance(a, b) <= limit
}

func isOCRDomainWatermark(text string) bool {
	t := strings.TrimSpace(text)
	if t == "" || !reOCRDomain.MatchString(t) {
		return false
	}
	rem := reOCRDomain.ReplaceAllString(t, "")
	remLetters := 0
	for _, r := range rem {
		if unicode.IsLetter(r) {
			remLetters++
		}
	}
	if remLetters < 3 {
		return true
	}
	total := utf8.RuneCountInString(t)
	remRunes := utf8.RuneCountInString(strings.TrimSpace(rem))
	return total > 0 && (total-remRunes)*5 >= total*2
}

func (b *builder) isOCRWatermark(pi int, text string, rect pdfapi.Rect) bool {
	if isOCRDomainWatermark(text) {
		return true
	}
	prof := b.ocrProfile()
	if len(prof.watermarks) == 0 {
		return false
	}
	k := ocrNormKey(text)
	if len(k) < 4 {
		return false
	}
	yf := float32(0.5)
	if pi >= 0 && pi < len(b.pages) && b.pages[pi].H > 0 {
		yf = midY(rect) / b.pages[pi].H
	}
	for _, wm := range prof.watermarks {
		if !ocrFuzzyMatch(k, wm.rep) {
			continue
		}
		if wm.global || abs32(yf-wm.yFrac) <= 0.22 {
			return true
		}
	}
	return false
}

func isOCRAllCaps(s string) bool {
	upper, lower := 0, 0
	for _, r := range s {
		if unicode.IsUpper(r) {
			upper++
		} else if unicode.IsLower(r) {
			lower++
		}
	}
	return upper >= 2 && lower == 0
}

func endsWithContinuationWord(s string) bool {
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return false
	}
	last := fields[len(fields)-1]
	first, _ := utf8.DecodeRuneInString(last)
	if !unicode.IsLower(first) {
		return false
	}
	return ocrContinuationWords[last]
}

func isOCRPageNumHeader(s string) bool {
	s = strings.TrimSpace(s)
	if m := reLeadNumHeader.FindStringSubmatch(s); m != nil {
		n, err := strconv.Atoi(m[1])
		if err == nil && n >= 20 && (n < 1900 || n > 2099) {
			return true
		}
		if err == nil && n >= 10 && isOCRAllCaps(m[2]) {
			return true
		}
	}
	if m := reTrailNumHeader.FindStringSubmatch(s); m != nil {
		if !reSectionNumTitle.MatchString(m[1]) {
			n, err := strconv.Atoi(m[2])
			if err == nil && n >= 10 && (n < 1900 || n > 2099) {
				return true
			}
		}
	}
	return false
}

func isOCRShortGarbage(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	letters, han, nonSpace := 0, 0, 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		nonSpace++
		if unicode.Is(unicode.Han, r) {
			han++
			letters++
		} else if unicode.IsLetter(r) {
			letters++
		}
	}
	if han >= 2 {
		return false
	}
	if letters < 3 {
		return true
	}
	if nonSpace <= 8 && letters*2 < nonSpace {
		return true
	}
	return false
}

func (b *builder) isOCRScriptMismatch(s string) bool {
	prof := b.ocrProfile()
	if prof.totalLetters < 40 || len(prof.dominantScripts) == 0 {
		return false
	}
	letters := 0
	matched := 0
	han := 0
	nonSpace := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		nonSpace++
		if unicode.Is(unicode.Han, r) {
			han++
		}
		sc := ocrRuneScript(r)
		if sc == "" {
			continue
		}
		letters++
		if prof.dominantScripts[sc] {
			matched++
		}
	}
	if han >= 2 && han == nonSpace {
		return false
	}
	return letters > 0 && letters <= 8 && matched == 0
}

func (b *builder) looksLikeOCRHeadingText(text string, size float32) bool {
	if isOCRDomainWatermark(text) {
		return false
	}
	if isOCRShortGarbage(text) || isOCRPageNumHeader(text) || b.isOCRScriptMismatch(text) {
		return false
	}
	if wordCount(text) >= 12 {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	if (last == '.' || last == '。' || last == '?' || last == '!') && wordCount(text) >= 8 && size < b.body*1.7 {
		return false
	}
	if endsWithContinuationWord(text) {
		return false
	}
	return true
}

func (b *builder) hasLowercaseNextLine(pi int, rect pdfapi.Rect, size float32) bool {
	if pi < 0 || pi >= len(b.pages) {
		return false
	}
	p := b.pages[pi]
	ref := max(size, b.body)
	if ref <= 0 {
		ref = 10
	}
	bestDY := float32(1e9)
	var best Line
	found := false
	for _, l := range p.Lines {
		if inMargin(p, l.Rect) {
			continue
		}
		dy := l.Rect.Y0 - rect.Y1
		if dy < -ref*0.2 || dy > ref*2.8 {
			continue
		}
		if l.Rect.X1 <= rect.X0 || l.Rect.X0 >= rect.X1 {
			continue
		}
		if dy < bestDY {
			bestDY = dy
			best = l
			found = true
		}
	}
	return found && startsLower(best.Text)
}

func (b *builder) looksLikeOCRHeadingBlock(c *para, text string, size float32) bool {
	if b.isOCRWatermark(c.page, text, c.rect) {
		return false
	}
	if !b.looksLikeSizeHeading(text, size) {
		return false
	}
	prof := b.ocrProfile()
	if c.page >= 0 && c.page < len(prof.pageSpan) {
		span := prof.pageSpan[c.page]
		bodyW := span.x1 - span.x0
		if len(c.lines) == 1 && bodyW > 0 && size < b.body*1.6 && wordCount(text) >= 6 && !isOCRAllCaps(text) && !isHeadingText(text) {
			if c.rect.W() >= bodyW*0.88 && c.rect.X0 <= span.x0+b.body*1.5 {
				return false
			}
		}
	}
	last, _ := utf8.DecodeLastRuneInString(strings.TrimSpace(text))
	if unicode.IsLower(last) && b.hasLowercaseNextLine(c.page, c.rect, size) {
		return false
	}
	return true
}

func normalizeOCRRomanRune(r rune) rune {
	switch r {
	case '\u0456', '\u0457', '\u03b9', '\u0131':
		return 'i'
	case '\u0406', '\u0407', '\u0399':
		return 'I'
	case '\u0445', '\u03c7':
		return 'x'
	case '\u0425', '\u03a7':
		return 'X'
	case '\u03bd':
		return 'v'
	case '\u0441':
		return 'c'
	case '\u0421':
		return 'C'
	case '\u043c':
		return 'm'
	case '\u041c', '\u039c':
		return 'M'
	case '\u2113':
		return 'l'
	}
	return r
}

func normalizeTOCTrailRoman(s string) string {
	trimmed := strings.TrimRightFunc(s, unicode.IsSpace)
	if trimmed == "" {
		return s
	}
	idx := strings.LastIndexAny(trimmed, " \t.·•…_-")
	tail := trimmed[idx+1:]
	if tail == "" {
		return s
	}
	var b strings.Builder
	allRoman := true
	for _, r := range tail {
		nr := normalizeOCRRomanRune(r)
		switch nr {
		case 'i', 'v', 'x', 'l', 'c', 'd', 'm', 'I', 'V', 'X', 'L', 'C', 'D', 'M':
			b.WriteRune(unicode.ToLower(nr))
		default:
			allRoman = false
		}
	}
	if !allRoman {
		return s
	}
	return trimmed[:idx+1] + b.String()
}

func matchTOCLine(s string) (string, string, bool) {
	norm := normalizeTOCTrailRoman(strings.TrimSpace(s))
	m := reTOCLineOCR.FindStringSubmatch(norm)
	if m == nil {
		return "", "", false
	}
	title := strings.TrimSpace(strings.TrimRight(m[1], ".·•… _-"))
	if title == "" {
		return "", "", false
	}
	return title, m[2], true
}

func mergeTOCLines(lines []Line) []Line {
	if len(lines) <= 1 {
		return append([]Line(nil), lines...)
	}
	sorted := append([]Line(nil), lines...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Rect.Y0 != sorted[j].Rect.Y0 {
			return sorted[i].Rect.Y0 < sorted[j].Rect.Y0
		}
		return sorted[i].Rect.X0 < sorted[j].Rect.X0
	})
	lineH := func(l Line) float32 {
		h := max(l.Rect.H(), l.Size)
		if h <= 0 {
			return 10
		}
		return h
	}
	var out []Line
	row := []Line{sorted[0]}
	rowY0 := sorted[0].Rect.Y0
	rowMid := midY(sorted[0].Rect)
	rowMinH := lineH(sorted[0])
	flush := func() {
		if len(row) == 1 {
			out = append(out, row[0])
			return
		}
		sort.SliceStable(row, func(i, j int) bool {
			return row[i].Rect.X0 < row[j].Rect.X0
		})
		merged := row[0]
		var sb strings.Builder
		sb.WriteString(strings.TrimSpace(row[0].Text))
		for i := 1; i < len(row); i++ {
			t := strings.TrimSpace(row[i].Text)
			if t == "" {
				continue
			}
			gap := row[i].Rect.X0 - row[i-1].Rect.X1
			if gap > max(lineH(row[i-1])*1.2, 10) {
				sb.WriteString("  ")
			} else {
				sb.WriteByte(' ')
			}
			sb.WriteString(t)
			merged.Rect = merged.Rect.Union(row[i].Rect)
			if row[i].Size > merged.Size {
				merged.Size = row[i].Size
			}
			merged.OCR = merged.OCR || row[i].OCR
		}
		merged.Text = sb.String()
		merged.charRects = nil
		out = append(out, merged)
	}
	for i := 1; i < len(sorted); i++ {
		l := sorted[i]
		lh := lineH(l)
		tol := max(min(rowMinH, lh)*0.6, 2)
		if abs32(l.Rect.Y0-rowY0) <= tol || abs32(midY(l.Rect)-rowMid) <= tol {
			row = append(row, l)
			rowMinH = min(rowMinH, lh)
			continue
		}
		flush()
		row = []Line{l}
		rowY0 = l.Rect.Y0
		rowMid = midY(l.Rect)
		rowMinH = lh
	}
	flush()
	return out
}
