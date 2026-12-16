package zotero

import (
	"context"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"gotero/internal/pdf"
	"gotero/internal/pdf/text"
)

type TOCEntry struct {
	Title       string
	Level       int
	PrintedPage int
}

var (
	ocChapterCJK = regexp.MustCompile(`^第[一二三四五六七八九十百千零〇两0-9]+[章编部篇卷]`)
	ocChapterEN  = regexp.MustCompile(`(?i)^chapter\s+(\d+|[ivxlc]+)\b`)
	ocChapterES  = regexp.MustCompile(`(?i)^cap[ií]tulo\s`)
	ocSectionCJK = regexp.MustCompile(`^第[一二三四五六七八九十百千零〇两0-9]+节`)
	ocNumThree   = regexp.MustCompile(`^\d+\.\d+\.\d+`)
	ocNumTwo     = regexp.MustCompile(`^\d+\.\d+`)
	ocNumOne     = regexp.MustCompile(`^\d+[.、\s]`)
	ocDigitsOnly = regexp.MustCompile(`^\d+$`)
	ocTOCHeader  = regexp.MustCompile(`(?i)^(table\s+of\s+)?contents$|^目\s*录$|^目\s*次$`)
	ocTOCDomain  = regexp.MustCompile(`(?i)(?:https?://\S+|www\.[a-z0-9-]+(?:\.[a-z0-9-]+)+(?:/\S*)?|\b[a-z0-9-]+(?:\.[a-z0-9-]+)*\.(?:com|org|net|edu|gov|io|co|info|biz|me|cc|tv|uk|de|fr|cn|jp|ru|xyz|site|online|club|vip|top|pdf)\b(?:/\S*)?)`)
	ocPartHead   = regexp.MustCompile(`(?i)^(part|section|book|volume|appendix)\s+([a-z0-9]+|[ivxlc]+)\b|(?i)^(part|section|book|volume)\s*[:：\-—]|^第[一二三四五六七八九十百千零〇两0-9]+[编部篇卷]`)
)

func outlineNumberLevel(s string) (int, bool) {
	switch {
	case ocChapterCJK.MatchString(s), ocChapterEN.MatchString(s), ocChapterES.MatchString(s):
		return 1, true
	case ocSectionCJK.MatchString(s):
		return 2, true
	case ocNumThree.MatchString(s):
		return 3, true
	case ocNumTwo.MatchString(s):
		return 2, true
	case ocNumOne.MatchString(s):
		return 1, true
	}
	return 0, false
}

const ocrFontName = "GoteroOCR"

type detectLine struct {
	baseline  float64
	size      float64
	rect      [4]float64
	text      string
	bold      bool
	chars     int
	boldChars int
	lastSpace bool
	lastX1    float64
	ocr       bool
}

func ocLineTolerance(size float64) float64 {
	if t := size * 0.25; t > 1 {
		return t
	}
	return 1
}

func ocCanJoin(l *detectLine, c text.Char) bool {
	if math.Abs(l.baseline-c.Baseline) > ocLineTolerance(l.size) {
		return false
	}
	if math.Abs(l.size-c.FontSize) > 0.5 {
		return false
	}
	return c.Rect[0]-l.lastX1 <= 2*l.size
}

func ocCharBold(c text.Char) bool {
	if c.Bold {
		return true
	}
	name := strings.ToLower(c.FontName)
	for _, k := range []string{"bold", "black", "heavy", "medi", "demi", "semibold", "hei"} {
		if strings.Contains(name, k) {
			return true
		}
	}
	return false
}

func ocNewLine(c text.Char) detectLine {
	l := detectLine{
		baseline:  c.Baseline,
		size:      c.FontSize,
		rect:      c.Rect,
		text:      c.C,
		lastX1:    c.Rect[2],
		lastSpace: c.SpaceAfter,
		ocr:       strings.Contains(c.FontName, ocrFontName),
	}
	if strings.TrimSpace(c.C) != "" {
		l.chars = 1
		if ocCharBold(c) {
			l.boldChars = 1
		}
	}
	return l
}

func ocAddChar(l *detectLine, c text.Char) {
	if l.text != "" {
		if l.lastSpace || c.Rect[0]-l.lastX1 > 0.25*l.size {
			if last, _ := utf8.DecodeLastRuneInString(l.text); !unicode.IsSpace(last) {
				l.text += " "
			}
		}
	}
	l.text += c.C
	if c.Rect[0] < l.rect[0] {
		l.rect[0] = c.Rect[0]
	}
	if c.Rect[1] < l.rect[1] {
		l.rect[1] = c.Rect[1]
	}
	if c.Rect[2] > l.rect[2] {
		l.rect[2] = c.Rect[2]
	}
	if c.Rect[3] > l.rect[3] {
		l.rect[3] = c.Rect[3]
	}
	if strings.TrimSpace(c.C) != "" {
		l.chars++
		if ocCharBold(c) {
			l.boldChars++
		}
	}
	l.lastSpace = c.SpaceAfter
	l.lastX1 = c.Rect[2]
}

func detectLines(chars []text.Char) []detectLine {
	cps := make([]text.Char, 0, len(chars))
	for _, c := range chars {
		if c.Ignorable || c.C == "" || c.FontSize <= 0 || c.Rotation != 0 || c.Diagonal {
			continue
		}
		cps = append(cps, c)
	}
	sort.SliceStable(cps, func(i, j int) bool {
		if cps[i].Baseline != cps[j].Baseline {
			return cps[i].Baseline > cps[j].Baseline
		}
		return cps[i].Rect[0] < cps[j].Rect[0]
	})
	out := make([]detectLine, 0, len(cps)/8+1)
	for _, c := range cps {
		if n := len(out); n > 0 && ocCanJoin(&out[n-1], c) {
			ocAddChar(&out[n-1], c)
			continue
		}
		out = append(out, ocNewLine(c))
	}
	for i := range out {
		out[i].text = jsTrim(wsRun.ReplaceAllString(out[i].text, " "))
		out[i].bold = out[i].chars > 0 && float64(out[i].boldChars) >= 0.8*float64(out[i].chars)
	}
	return out
}

func ocSizeBucket(size float64) float64 {
	return math.Round(size*2) / 2
}

func ocSizePercentile(hist map[float64]int, q float64) float64 {
	sizes := make([]float64, 0, len(hist))
	total := 0
	for size, n := range hist {
		sizes = append(sizes, size)
		total += n
	}
	sort.Float64s(sizes)
	seen := 0
	for _, size := range sizes {
		seen += hist[size]
		if float64(seen) >= q*float64(total) {
			return size
		}
	}
	return 0
}

func ocBodySize(hist map[float64]int) float64 {
	best := 0.0
	bestN := 0
	for size, n := range hist {
		if n > bestN || n == bestN && size < best {
			best, bestN = size, n
		}
	}
	return best
}

func ocTitleText(s string) bool {
	han := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			han++
		}
	}
	if han >= 2 {
		return true
	}
	for _, w := range strings.Fields(s) {
		letters := 0
		for _, r := range w {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		if letters >= 3 {
			return true
		}
	}
	return false
}

func ocKey(s string) string {
	return strings.Join(strings.Fields(s), "")
}

func ocInBand(l detectLine, v [4]float64, frac float64) bool {
	h := v[3] - v[1]
	if h <= 0 {
		return false
	}
	return l.rect[1] >= v[3]-frac*h || l.rect[3] <= v[1]+frac*h
}

func ocView(views [][4]float64, i int) [4]float64 {
	if i >= 0 && i < len(views) {
		return views[i]
	}
	return [4]float64{}
}

func ocMergeLines(a, b detectLine) detectLine {
	m := a
	first, _ := utf8.DecodeRuneInString(b.text)
	last, _ := utf8.DecodeLastRuneInString(a.text)
	sep := " "
	if unicode.Is(unicode.Han, first) && unicode.Is(unicode.Han, last) {
		sep = ""
	}
	m.text = a.text + sep + b.text
	if b.rect[0] < m.rect[0] {
		m.rect[0] = b.rect[0]
	}
	if b.rect[1] < m.rect[1] {
		m.rect[1] = b.rect[1]
	}
	if b.rect[2] > m.rect[2] {
		m.rect[2] = b.rect[2]
	}
	if b.rect[3] > m.rect[3] {
		m.rect[3] = b.rect[3]
	}
	m.chars += b.chars
	m.boldChars += b.boldChars
	m.bold = m.bold && b.bold
	return m
}

func outlineFromLines(lines [][]detectLine, views [][4]float64) []OutlineItem {
	hist := map[float64]int{}
	ocrChars, allChars := 0, 0
	for _, ls := range lines {
		for _, l := range ls {
			if l.chars <= 0 {
				continue
			}
			hist[ocSizeBucket(l.size)] += l.chars
			allChars += l.chars
			if l.ocr {
				ocrChars += l.chars
			}
		}
	}
	body := ocBodySize(hist)
	if body <= 0 {
		return []OutlineItem{}
	}
	minSize := body * 1.15
	clusterGap := func(float64) float64 { return 0.5 }
	if ocrChars*2 > allChars {
		if f := ocSizePercentile(hist, 0.98) * 1.1; f > minSize {
			minSize = f
		}
		clusterGap = func(size float64) float64 { return size * 0.12 }
	}
	seen := map[string]map[int]bool{}
	band := make([][]bool, len(lines))
	for i, ls := range lines {
		band[i] = make([]bool, len(ls))
		v := ocView(views, i)
		for j, l := range ls {
			if !ocInBand(l, v, 0.12) {
				continue
			}
			band[i][j] = true
			k := ocKey(l.text)
			if k == "" {
				continue
			}
			m := seen[k]
			if m == nil {
				m = map[int]bool{}
				seen[k] = m
			}
			m[i] = true
		}
	}
	type candidate struct {
		page int
		line detectLine
	}
	var cands []candidate
	for i, ls := range lines {
		v := ocView(views, i)
		type at struct {
			idx  int
			line detectLine
		}
		var pageCands []at
		for j, l := range ls {
			t := jsTrim(l.text)
			if utf8.RuneCountInString(t) < 2 || utf8.RuneCountInString(t) > 120 {
				continue
			}
			if ocDigitsOnly.MatchString(t) {
				continue
			}
			bySize := ocSizeBucket(l.size) >= minSize
			byBold := l.bold && ocSizeBucket(l.size) >= body && utf8.RuneCountInString(t) <= 60
			if !bySize && !byBold {
				continue
			}
			if ocInBand(l, v, 0.06) {
				continue
			}
			if band[i][j] && len(seen[ocKey(t)]) >= 3 {
				continue
			}
			if !ocTitleText(t) {
				continue
			}
			pageCands = append(pageCands, at{idx: j, line: l})
		}
		var groups [][]at
		for _, c := range pageCands {
			if n := len(groups); n > 0 {
				prev := groups[n-1][len(groups[n-1])-1]
				if c.idx == prev.idx+1 && ocSizeBucket(c.line.size) == ocSizeBucket(prev.line.size) &&
					math.Abs(c.line.baseline-prev.line.baseline) <= 1.6*prev.line.size {
					groups[n-1] = append(groups[n-1], c)
					continue
				}
			}
			groups = append(groups, []at{c})
		}
		for _, g := range groups {
			if len(g) >= 3 {
				continue
			}
			m := g[0].line
			if len(g) == 2 {
				m = ocMergeLines(g[0].line, g[1].line)
				t := jsTrim(m.text)
				if utf8.RuneCountInString(t) < 2 || utf8.RuneCountInString(t) > 120 || !ocTitleText(t) {
					continue
				}
			}
			cands = append(cands, candidate{page: i, line: m})
		}
	}
	if len(cands) == 0 {
		return []OutlineItem{}
	}
	sizes := make([]float64, 0, len(cands))
	for _, c := range cands {
		sizes = append(sizes, c.line.size)
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(sizes)))
	var reps []float64
	for _, s := range sizes {
		if len(reps) == 0 || reps[len(reps)-1]-s > clusterGap(reps[len(reps)-1]) {
			reps = append(reps, s)
		}
	}
	cluster := func(size float64) int {
		for i, rep := range reps {
			if rep-size <= clusterGap(rep) {
				return i
			}
		}
		return len(reps) - 1
	}
	sizeLevel := func(cl int) int {
		switch {
		case cl <= 0:
			return 1
		case cl == 1:
			return 2
		}
		return 3
	}
	levels := make([]int, len(cands))
	counts := map[int]map[int]int{}
	for i, c := range cands {
		lv, ok := outlineNumberLevel(jsTrim(c.line.text))
		if !ok {
			continue
		}
		levels[i] = lv
		cl := cluster(c.line.size)
		m := counts[cl]
		if m == nil {
			m = map[int]int{}
			counts[cl] = m
		}
		m[lv]++
	}
	for i, c := range cands {
		if levels[i] != 0 {
			continue
		}
		cl := cluster(c.line.size)
		best, bestN := 0, 0
		for lv, n := range counts[cl] {
			if n > bestN || n == bestN && lv < best {
				best, bestN = lv, n
			}
		}
		if bestN > 0 {
			levels[i] = best
			continue
		}
		levels[i] = sizeLevel(cl)
	}
	type node struct {
		level int
		item  OutlineItem
		kids  []*node
	}
	root := &node{}
	stack := []*node{root}
	for i, c := range cands {
		n := &node{level: levels[i], item: OutlineItem{
			Title:    jsTrim(c.line.text),
			Items:    []OutlineItem{},
			Location: &Location{Position: DestPosition{PageIndex: c.page, Rect: c.line.rect}},
		}}
		for len(stack) > 1 && stack[len(stack)-1].level >= n.level {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		parent.kids = append(parent.kids, n)
		stack = append(stack, n)
	}
	var build func(n *node) []OutlineItem
	build = func(n *node) []OutlineItem {
		out := make([]OutlineItem, 0, len(n.kids))
		for _, k := range n.kids {
			it := k.item
			it.Items = build(k)
			out = append(out, it)
		}
		return out
	}
	return build(root)
}

func DetectOutline(ctx context.Context, doc *pdf.Document) ([]OutlineItem, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if doc == nil || doc.NumPages() == 0 {
		return []OutlineItem{}, nil
	}
	n := doc.NumPages()
	lines := make([][]detectLine, n)
	views := make([][4]float64, n)
	for i := 0; i < n; i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p, err := doc.Page(i); err == nil {
			views[i] = p.View()
		}
		chars, err := pageChars(ctx, doc, i)
		if err != nil {
			return nil, err
		}
		lines[i] = detectLines(chars)
	}
	return outlineFromLines(lines, views), nil
}

func ParseTOC(lines []string) []TOCEntry {
	return ParseTOCWithNoise(lines, nil)
}

func ParseTOCWithNoise(lines []string, noise []string) []TOCEntry {
	cleaned := make([]string, 0, len(lines))
	for _, raw := range lines {
		s := stripTOCDomain(raw)
		if strings.TrimSpace(s) == "" {
			continue
		}
		cleaned = append(cleaned, s)
	}
	wmKeys := detectTOCWatermarks(cleaned, noise)
	filtered := make([]string, 0, len(cleaned))
	for _, s := range cleaned {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || ocTOCHeader.MatchString(trimmed) {
			continue
		}
		if matchesTOCWatermark(trimmed, wmKeys) {
			continue
		}
		if prefix, num, ok := splitTrailingSpaceNumber(trimmed); ok && matchesTOCWatermark(prefix, wmKeys) {
			filtered = append(filtered, num)
			continue
		}
		filtered = append(filtered, s)
	}

	entries := []TOCEntry{}
	indents := []int{}
	isPart := []bool{}
	var pending []int
	add := func(title string, printed int, indent int) {
		level, ok := outlineNumberLevel(title)
		if !ok {
			level = 0
		}
		entries = append(entries, TOCEntry{Title: title, Level: level, PrintedPage: printed})
		indents = append(indents, indent)
		isPart = append(isPart, isTOCPartHeading(title) || isTOCAllCapsHeading(title))
	}
	backfill := func(printed int) {
		for _, idx := range pending {
			entries[idx].PrintedPage = printed
		}
		pending = pending[:0]
	}
	for i := 0; i < len(filtered); i++ {
		if strings.TrimSpace(filtered[i]) == "" {
			continue
		}
		title, printed, ok := parseTOCLine(filtered[i])
		if ok {
			add(title, printed, tocIndent(filtered[i]))
			backfill(printed)
			continue
		}
		if i+1 < len(filtered) {
			if n, ok := parseTOCNumber(strings.TrimSpace(filtered[i+1])); ok && n != 0 {
				t := cleanTOCTitle(filtered[i])
				if t != "" {
					add(t, n, tocIndent(filtered[i]))
					backfill(n)
					i++
					continue
				}
			}
		}
		t := cleanTOCTitle(filtered[i])
		if t != "" && utf8.RuneCountInString(t) <= 90 && (isTOCPartHeading(t) || isTOCAllCapsHeading(t)) {
			pending = append(pending, len(entries))
			add(t, 0, tocIndent(filtered[i]))
		}
	}
	if len(pending) > 0 {
		keepE := entries[:0]
		keepI := indents[:0]
		keepP := isPart[:0]
		for i, e := range entries {
			if e.PrintedPage == 0 {
				continue
			}
			keepE = append(keepE, e)
			keepI = append(keepI, indents[i])
			keepP = append(keepP, isPart[i])
		}
		entries, indents, isPart = keepE, keepI, keepP
	}

	hasPart, hasNormal := false, false
	for i := range entries {
		if isPart[i] {
			hasPart = true
		} else {
			hasNormal = true
		}
	}
	if hasPart && hasNormal {
		minNormal := math.MaxInt
		for i := range entries {
			if !isPart[i] && entries[i].Level == 0 && indents[i] < minNormal {
				minNormal = indents[i]
			}
		}
		if minNormal == math.MaxInt {
			minNormal = 0
		}
		for i := range entries {
			if entries[i].Level != 0 {
				continue
			}
			switch {
			case isPart[i]:
				entries[i].Level = 1
			case indents[i] > minNormal:
				entries[i].Level = 3
			default:
				entries[i].Level = 2
			}
		}
		return entries
	}

	levels := map[int]int{}
	for _, in := range indents {
		levels[in] = 1
	}
	sorted := make([]int, 0, len(levels))
	for in := range levels {
		sorted = append(sorted, in)
	}
	sort.Ints(sorted)
	for i, in := range sorted {
		switch {
		case i == 0:
			levels[in] = 1
		case i == 1:
			levels[in] = 2
		default:
			levels[in] = 3
		}
	}
	for i := range entries {
		if entries[i].Level == 0 {
			if lv, ok := levels[indents[i]]; ok {
				entries[i].Level = lv
			} else {
				entries[i].Level = 1
			}
		}
	}
	return entries
}

func stripTOCDomain(line string) string {
	if !ocTOCDomain.MatchString(line) {
		return line
	}
	lead := line[:len(line)-len(strings.TrimLeftFunc(line, unicode.IsSpace))]
	rest := line[len(lead):]
	cleaned := ocTOCDomain.ReplaceAllString(rest, " ")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return ""
	}
	if _, ok := parseTOCNumber(cleaned); ok {
		return cleaned
	}
	return lead + cleaned
}

func tocNormKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func splitTrailingSpaceNumber(s string) (string, string, bool) {
	idx := strings.LastIndexAny(s, " \t")
	if idx <= 0 || idx+1 >= len(s) {
		return "", "", false
	}
	num := strings.TrimSpace(s[idx+1:])
	if _, ok := parseTOCNumber(num); !ok {
		return "", "", false
	}
	prefix := strings.TrimSpace(s[:idx])
	if prefix == "" {
		return "", "", false
	}
	return prefix, num, true
}

func tocEditDistance(a, b string) int {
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

func tocDigitsOnlyDiff(a, b string) bool {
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

func tocFuzzyMatch(a, b string) bool {
	if a == b {
		return true
	}
	if len(a) < 10 || len(b) < 10 {
		return false
	}
	if ocAbs(len(a)-len(b)) > 2 {
		return false
	}
	if tocDigitsOnlyDiff(a, b) {
		return false
	}
	return tocEditDistance(a, b) <= 2
}

func detectTOCWatermarks(lines []string, noise []string) []string {
	var keys []string
	seen := map[string]bool{}
	addKey := func(k string) {
		if len(k) < 4 || seen[k] {
			return
		}
		seen[k] = true
		keys = append(keys, k)
	}
	for _, n := range noise {
		addKey(tocNormKey(n))
	}
	type cluster struct {
		rep   string
		count int
	}
	var clusters []cluster
	record := func(s string) {
		t := cleanTOCTitle(s)
		if t == "" || ocTOCHeader.MatchString(t) || isTOCPartHeading(t) {
			return
		}
		if _, ok := outlineNumberLevel(t); ok {
			return
		}
		k := tocNormKey(t)
		if len(k) < 4 {
			return
		}
		for i := range clusters {
			if tocFuzzyMatch(clusters[i].rep, k) {
				clusters[i].count++
				return
			}
		}
		clusters = append(clusters, cluster{rep: k, count: 1})
	}
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || ocTOCHeader.MatchString(trimmed) {
			continue
		}
		if _, _, ok := parseTOCLine(raw); ok {
			continue
		}
		if _, ok := parseTOCNumber(trimmed); ok {
			continue
		}
		record(trimmed)
		if prefix, _, ok := splitTrailingSpaceNumber(trimmed); ok {
			record(prefix)
		}
	}
	for _, c := range clusters {
		if c.count >= 2 {
			addKey(c.rep)
		}
	}
	return keys
}

func matchesTOCWatermark(s string, wmKeys []string) bool {
	if len(wmKeys) == 0 {
		return false
	}
	k := tocNormKey(s)
	if len(k) < 4 {
		return false
	}
	for _, wk := range wmKeys {
		if tocFuzzyMatch(k, wk) {
			return true
		}
	}
	return false
}

func isTOCPartHeading(title string) bool {
	return ocPartHead.MatchString(strings.TrimSpace(title))
}

func isTOCAllCapsHeading(title string) bool {
	upper, lower := 0, 0
	for _, r := range title {
		if unicode.IsUpper(r) {
			upper++
		} else if unicode.IsLower(r) {
			lower++
		}
	}
	return upper >= 3 && lower == 0
}

func tocIndent(line string) int {
	n := 0
	for _, r := range line {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

func tocSeparator(r rune) bool {
	switch r {
	case '.', '·', '…', '⋯', '・', '‧', '•', '．', '･':
		return true
	}
	return false
}

func cleanTOCTitle(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || tocSeparator(r)
	})
}

func parseTOCLine(line string) (string, int, bool) {
	rs := []rune(strings.TrimRightFunc(line, unicode.IsSpace))
	end := len(rs)
	i := end
	for i > 0 && rs[i-1] >= '0' && rs[i-1] <= '9' {
		i--
	}
	if i == end {
		for i > 0 && isRomanRune(rs[i-1]) {
			i--
		}
		if i == end || i == 0 {
			return "", 0, false
		}
		if !unicode.IsSpace(rs[i-1]) && !tocSeparator(rs[i-1]) {
			return "", 0, false
		}
	}
	printed, ok := parseTOCNumber(string(rs[i:]))
	if !ok {
		return "", 0, false
	}
	j := i
	dots, spaces := 0, 0
	ellipsis := false
	for j > 0 {
		r := rs[j-1]
		switch {
		case tocSeparator(r):
			dots++
			if r == '…' {
				ellipsis = true
			}
		case unicode.IsSpace(r):
			spaces++
		default:
			goto done
		}
		j--
	}
done:
	if j == 0 {
		return "", 0, false
	}
	if !ellipsis && dots < 2 && spaces < 2 {
		return "", 0, false
	}
	title := cleanTOCTitle(string(rs[:j]))
	if title == "" {
		return "", 0, false
	}
	return title, printed, true
}

func normalizeRomanRune(r rune) rune {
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

func normalizeRomanToken(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		b.WriteRune(normalizeRomanRune(r))
	}
	return b.String()
}

func isRomanRune(r rune) bool {
	switch normalizeRomanRune(r) {
	case 'i', 'v', 'x', 'l', 'c', 'd', 'm', 'I', 'V', 'X', 'L', 'C', 'D', 'M':
		return true
	}
	return false
}

func parseTOCNumber(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	digits := true
	for _, r := range s {
		if r < '0' || r > '9' {
			digits = false
			break
		}
	}
	if digits {
		sv := strings.TrimLeft(s, "0")
		if sv == "" {
			return 0, true
		}
		if len(sv) > 9 {
			return 0, false
		}
		n := 0
		for _, r := range sv {
			n = n*10 + int(r-'0')
		}
		return n, true
	}
	norm := normalizeRomanToken(s)
	upper := strings.ToUpper(norm)
	if upper != norm && strings.ToLower(norm) != norm {
		return 0, false
	}
	v, ok := romanValue(upper)
	if !ok {
		return 0, false
	}
	return -v, true
}

func romanValue(s string) (int, bool) {
	vals := map[rune]int{'I': 1, 'V': 5, 'X': 10, 'L': 50, 'C': 100, 'D': 500, 'M': 1000}
	total := 0
	prev := 0
	for i := len(s) - 1; i >= 0; i-- {
		v, ok := vals[rune(s[i])]
		if !ok {
			return 0, false
		}
		if v < prev {
			total -= v
		} else {
			total += v
			prev = v
		}
	}
	if total <= 0 {
		return 0, false
	}
	return total, true
}

func BestPageOffset(entries []TOCEntry, numPages int, pageText func(int) string) int {
	type probe struct {
		printed int
		want    string
	}
	var probes []probe
	for _, e := range entries {
		if e.PrintedPage <= 0 {
			continue
		}
		r := []rune(strings.Join(strings.Fields(e.Title), ""))
		if len(r) == 0 {
			continue
		}
		if len(r) > 12 {
			r = r[:12]
		}
		probes = append(probes, probe{printed: e.PrintedPage, want: strings.ToLower(string(r))})
	}
	if len(probes) == 0 || numPages <= 0 || pageText == nil {
		return 0
	}
	cache := map[int]string{}
	textAt := func(i int) string {
		if t, ok := cache[i]; ok {
			return t
		}
		t := strings.ToLower(strings.Join(strings.Fields(pageText(i)), ""))
		cache[i] = t
		return t
	}
	best, bestHits := 0, 0
	for off := -30; off <= 100; off++ {
		hits := 0
		for _, p := range probes {
			idx := p.printed + off - 1
			if idx < 0 || idx >= numPages {
				continue
			}
			if strings.Contains(textAt(idx), p.want) {
				hits++
			}
		}
		if hits == 0 {
			continue
		}
		if hits > bestHits || hits == bestHits && ocAbs(off) < ocAbs(best) {
			best, bestHits = off, hits
		}
	}
	return best
}

func ocAbs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func TOCOutline(entries []TOCEntry, offset, numPages int) []OutlineItem {
	type node struct {
		level int
		item  OutlineItem
		kids  []*node
	}
	root := &node{}
	stack := []*node{root}
	for _, e := range entries {
		level := e.Level
		if level < 1 {
			level = 1
		}
		idx := 0
		switch {
		case e.PrintedPage > 0:
			idx = e.PrintedPage + offset - 1
		case e.PrintedPage < 0:
			idx = -e.PrintedPage - 1
		}
		if numPages > 0 {
			idx = ocClamp(idx, 0, numPages-1)
		} else {
			idx = 0
		}
		n := &node{level: level, item: OutlineItem{
			Title:    e.Title,
			Items:    []OutlineItem{},
			Location: &Location{Position: DestPosition{PageIndex: idx}},
		}}
		for len(stack) > 1 && stack[len(stack)-1].level >= level {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		parent.kids = append(parent.kids, n)
		stack = append(stack, n)
	}
	var build func(n *node) []OutlineItem
	build = func(n *node) []OutlineItem {
		out := make([]OutlineItem, 0, len(n.kids))
		for _, k := range n.kids {
			it := k.item
			it.Items = build(k)
			out = append(out, it)
		}
		return out
	}
	return build(root)
}

func ocClamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
