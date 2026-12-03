package text

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

const punctuation = "?.,;!¡¿。、·(){}[]/$:"

type lineMetric struct {
	start, end  int
	top, bottom float64
	height      float64
	rect        [4]float64
	font        string
	hasFont     bool
}

type structurer struct {
	chars  []Char
	hasRTL bool
	breaks []int
	lines  []lineMetric

	cur     []Char
	order   []int32
	lineBuf []Char
	idxSort timSorter[int32]
	numSort timSorter[float64]

	tops, bottoms []float64
	vals          []float64
	heights       []float64
	baselines     []float64
	centers       []float64
	hasH, hasC    []bool
	normB, normC  []float64
	normCOK       []bool

	fonts fontCounter
	bidi  bidiState
}

func newStructurer(chars []Char) *structurer {
	s := &structurer{chars: chars}
	s.idxSort.cmp = s.cmpIndex
	s.numSort.cmp = jsNumCmp
	return s
}

func sign(d float64) int {
	if d < 0 {
		return -1
	}
	if d > 0 {
		return 1
	}
	return 0
}

func jsNumCmp(a, b float64) int {
	return sign(a - b)
}

func jsMax(a, b float64) float64 {
	if a != a || b != b {
		return math.NaN()
	}
	return math.Max(a, b)
}

func (s *structurer) cmpIndex(x, y int32) int {
	return visualCmp(&s.cur[x], &s.cur[y])
}

func visualCmp(a, b *Char) int {
	x1 := a.Rect[0] + a.Rect[2]
	x2 := b.Rect[0] + b.Rect[2]
	y1 := a.Rect[1] + a.Rect[3]
	y2 := b.Rect[1] + b.Rect[3]
	switch a.Rotation {
	case 0:
		return sign(x1 - x2)
	case 90:
		return sign(y1 - y2)
	case 180:
		return sign(x2 - x1)
	case 270:
		return sign(y2 - y1)
	}
	return 0
}

func spaceBetween(a, b *Char) float64 {
	var v float64
	switch a.Rotation {
	case 0:
		v = b.Rect[0] - a.Rect[2]
	case 90:
		v = b.Rect[1] - a.Rect[3]
	case 180:
		v = a.Rect[0] - b.Rect[2]
	case 270:
		return a.Rect[1] - b.Rect[3]
	default:
		return 0
	}
	if v != v {
		return 0
	}
	return v
}

func overlaps(r1, r2 [4]float64, rotation int) bool {
	if rotation == 0 || rotation == 180 {
		return r1[1] <= r2[1] && r2[1] <= r1[3] || r2[1] <= r1[1] && r1[1] <= r2[3]
	}
	return r1[0] <= r2[0] && r2[0] <= r1[2] || r2[0] <= r1[0] && r1[0] <= r2[2]
}

func charHeight(c *Char) (float64, bool) {
	switch c.Rotation {
	case 0, 180:
		h := c.Rect[3] - c.Rect[1]
		if h == 0 || h != h {
			return 0, false
		}
		return h, true
	case 90, 270:
		return c.Rect[2] - c.Rect[0], true
	}
	return 0, false
}

func perpCenter(c *Char) (float64, bool) {
	switch c.Rotation {
	case 0, 180:
		v := (c.Rect[1] + c.Rect[3]) / 2
		if v == 0 || v != v {
			return 0, false
		}
		return v, true
	case 90, 270:
		return (c.Rect[0] + c.Rect[2]) / 2, true
	}
	return 0, false
}

func ascentBaseline(c *Char) float64 {
	if c.Rotation == 0 || c.Rotation == 270 {
		return c.Baseline
	}
	return c.Baseline * -1
}

func isLineBreakHyphen(c string) bool {
	switch c {
	case "-", "֊", "᐀", "᠆", "‐", "⸗", "⸚", "゠", "﹣", "－":
		return true
	}
	return false
}

func (s *structurer) split() {
	chars := s.chars
	n := len(chars)
	for i := range chars {
		if isRTL(chars[i].C) {
			s.hasRTL = true
			break
		}
	}

	s.breaks = append(s.breaks[:0], 0)
	last := -1
	for i := 1; i < n; i++ {
		if s.lineBreak(&chars[i-1], &chars[i], last == i-1) {
			s.breaks = append(s.breaks, i)
			last = i
		}
	}
	s.breaks = append(s.breaks, n)
	breaks := s.breaks

	for i := 0; i+1 < len(breaks); i++ {
		s.orderLine(breaks[i], breaks[i+1]-1)
	}
	for i := 0; i+1 < len(breaks); i++ {
		s.classifySupSub(breaks[i], breaks[i+1]-1)
	}
	for i := 0; i+1 < len(breaks); i++ {
		s.words(breaks[i], breaks[i+1]-1)
	}

	s.lines = make([]lineMetric, 0, len(breaks)-1)
	for i := 1; i < len(breaks); i++ {
		start, end := breaks[i-1], breaks[i]-1
		chars[end].LineBreakAfter = true
		m := s.lineMetrics(start, end)
		s.lines = append(s.lines, m)
		r := chars[start].Rotation
		vertical := r == 90 || r == 270
		for j := start; j <= end; j++ {
			c := &chars[j]
			c.InlineRect = c.Rect
			if vertical {
				c.InlineRect[0] = m.rect[0]
				c.InlineRect[2] = m.rect[2]
			} else {
				c.InlineRect[1] = m.rect[1]
				c.InlineRect[3] = m.rect[3]
			}
		}
	}

	for i := range chars {
		if chars[i].LineBreakAfter && isLineBreakHyphen(chars[i].C) {
			chars[i].Ignorable = true
		}
	}
}

func (s *structurer) lineBreak(a, b *Char, afterBreak bool) bool {
	d := math.Abs(a.Baseline - b.Baseline)
	if !s.hasRTL && d > 0.01 && (b.Rotation == 0 && a.Rect[0]-10 > b.Rect[0] ||
		b.Rotation == 90 && a.Rect[1] > b.Rect[1] ||
		b.Rotation == 180 && a.Rect[0] < b.Rect[0] ||
		b.Rotation == 270 && a.Rect[1] < b.Rect[1]) {
		return true
	}
	if s.hasRTL && d > 0.01 {
		return true
	}
	if a.Rotation != b.Rotation || !overlaps(a.Rect, b.Rect, b.Rotation) {
		return true
	}
	fs := b.FontSize
	if fs == 0 || fs != fs {
		fs = a.FontSize
	}
	if d > jsMax(a.FontSize, fs)*0.8 {
		return true
	}
	if afterBreak {
		ha, _ := charHeight(a)
		hb, _ := charHeight(b)
		return ha > hb*2
	}
	return false
}

func (s *structurer) orderLine(from, to int) {
	chars := s.chars
	sorted := true
	for j := from + 1; j <= to; j++ {
		if visualCmp(&chars[j-1], &chars[j]) > 0 {
			sorted = false
			break
		}
	}
	if sorted && !s.hasRTL {
		return
	}
	line := chars[from : to+1]
	if !sorted {
		s.order = s.order[:0]
		for i := range line {
			s.order = append(s.order, int32(i))
		}
		s.cur = line
		s.idxSort.sort(s.order)
		s.cur = nil
		s.lineBuf = append(s.lineBuf[:0], line...)
		for i, k := range s.order {
			line[i] = s.lineBuf[k]
		}
	}
	if s.hasRTL {
		s.bidi.reorder(line)
	}
}

func (s *structurer) medianFinite(values []float64, ok []bool) float64 {
	arr := s.vals[:0]
	for i, v := range values {
		if (ok == nil || ok[i]) && finite(v) {
			arr = append(arr, v)
		}
	}
	s.vals = arr
	s.numSort.sort(arr)
	if len(arr) == 0 {
		return math.NaN()
	}
	half := len(arr) / 2
	if len(arr)%2 != 0 {
		return arr[half]
	}
	return (arr[half-1] + arr[half]) / 2
}

func (s *structurer) median(values []float64) float64 {
	if len(values) == 0 {
		return math.NaN()
	}
	s.numSort.sort(values)
	half := len(values) / 2
	if len(values)%2 != 0 {
		return values[half]
	}
	return (values[half-1] + values[half]) / 2
}

func (s *structurer) classifySupSub(from, to int) {
	const (
		normalHeightBand = 0.15
		smallMaxRatio    = 0.85
		supMinOffset     = 0.25
		subMinOffset     = 0.20
	)
	chars := s.chars
	s.heights, s.baselines, s.centers = s.heights[:0], s.baselines[:0], s.centers[:0]
	s.hasH, s.hasC = s.hasH[:0], s.hasC[:0]
	for i := from; i <= to; i++ {
		ch := &chars[i]
		h, hok := charHeight(ch)
		c, cok := perpCenter(ch)
		s.heights = append(s.heights, h)
		s.hasH = append(s.hasH, hok)
		s.baselines = append(s.baselines, ascentBaseline(ch))
		s.centers = append(s.centers, c)
		s.hasC = append(s.hasC, cok)
	}
	heights, baselines, centers := s.heights, s.baselines, s.centers

	hMed := s.medianFinite(heights, s.hasH)
	if !finite(hMed) || hMed <= 0 {
		for i := from; i <= to; i++ {
			chars[i].Sup = false
			chars[i].Sub = false
		}
		return
	}
	lo := (1 - normalHeightBand) * hMed
	hi := (1 + normalHeightBand) * hMed

	s.normB, s.normC, s.normCOK = s.normB[:0], s.normC[:0], s.normCOK[:0]
	for i, h := range heights {
		if h >= lo && h <= hi {
			s.normB = append(s.normB, baselines[i])
			s.normC = append(s.normC, centers[i])
			s.normCOK = append(s.normCOK, s.hasC[i])
		}
	}
	var baselineRef, centerRef float64
	if len(s.normB) >= 3 {
		baselineRef = s.medianFinite(s.normB, nil)
	} else {
		baselineRef = s.medianFinite(baselines, nil)
	}
	if len(s.normC) >= 3 {
		centerRef = s.medianFinite(s.normC, s.normCOK)
	} else {
		centerRef = s.medianFinite(centers, s.hasC)
	}

	for i := range heights {
		ch := &chars[from+i]
		sizeRatio := heights[i] / hMed
		baselineOffset := (baselines[i] - baselineRef) / hMed
		centerOffset := (centers[i] - centerRef) / hMed
		supOffset := centerOffset
		if ch.Rotation == 0 {
			supOffset = baselineOffset
		}
		small := sizeRatio <= smallMaxRatio
		sup := small && supOffset >= supMinOffset
		ch.Sup = sup
		ch.Sub = !sup && small && centerOffset <= -subMinOffset
	}
}

func wordSpacingThreshold(chars []Char, from, to int) float64 {
	const (
		uniformSpacing = 0.07
		wordSpacing    = 0.1
	)
	avgFontSize := 0.0
	minGap, maxGap := 0.0, 0.0
	minAdjGap, minSpGap := 1.0, 1.0
	maxAdjGap, maxSpGap := 0.0, 0.0
	length := to - from + 1
	for i := from; i <= to; i++ {
		c := &chars[i]
		avgFontSize += c.FontSize
		if i >= to {
			continue
		}
		gap := spaceBetween(c, &chars[i+1])
		if c.SpaceAfter {
			if minSpGap > maxSpGap {
				minSpGap, maxSpGap = gap, gap
			} else if gap < minSpGap {
				minSpGap = gap
			} else if gap > maxSpGap {
				maxSpGap = gap
			}
		} else if minAdjGap > maxAdjGap {
			minAdjGap, maxAdjGap = gap, gap
		} else if gap < minAdjGap {
			minAdjGap = gap
		} else if gap > maxAdjGap {
			maxAdjGap = gap
		}
		if i == from || gap < minGap {
			minGap = gap
		}
		if gap > maxGap {
			maxGap = gap
		}
	}
	avgFontSize /= float64(length)
	if minGap < 0 {
		minGap = 0
	}
	uniform := float64(uniformSpacing * avgFontSize)
	word := float64(wordSpacing * avgFontSize)
	if maxGap-minGap < uniform {
		if minAdjGap <= maxAdjGap && minSpGap <= maxSpGap && minSpGap-maxAdjGap > 0.01 {
			return 0.5 * (maxAdjGap + minSpGap)
		}
		return maxGap + 1
	}
	if maxGap-minGap < word {
		return 0.5 * (minGap + maxGap)
	}
	if minAdjGap <= maxAdjGap && minSpGap <= maxSpGap && minSpGap-maxAdjGap > uniform {
		gap2 := 0.5 * (minSpGap - minGap)
		if word < gap2 {
			return minGap + word
		}
		return minGap + gap2
	}
	return minGap + word
}

func (s *structurer) words(from, to int) {
	chars := s.chars
	wsp := wordSpacingThreshold(chars, from, to)
	for j := from + 1; j <= to; j++ {
		a, b := &chars[j-1], &chars[j]
		var sp float64
		if s.hasRTL && isRTL(a.C) && isRTL(b.C) {
			sp = a.Rect[0] - b.Rect[2]
		} else {
			sp = spaceBetween(a, b)
		}
		if sp > wsp || sp < -a.FontSize {
			a.SpaceAfter = true
			a.WordBreakAfter = true
			continue
		}
		if math.Abs(a.Baseline-b.Baseline) > 0.01 || strings.Contains(punctuation, a.C) || strings.Contains(punctuation, b.C) {
			a.WordBreakAfter = true
		}
	}
	if to < len(chars)-1 {
		chars[to].WordBreakAfter = true
	}
}

func (s *structurer) lineMetrics(start, end int) lineMetric {
	chars := s.chars
	tops, bottoms := s.tops[:0], s.bottoms[:0]
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	s.fonts.reset()
	for i := start; i <= end; i++ {
		c := &chars[i]
		r := c.Rect
		if r[0] < x0 {
			x0 = r[0]
		}
		if r[1] < y0 {
			y0 = r[1]
		}
		if r[2] > x1 {
			x1 = r[2]
		}
		if r[3] > y1 {
			y1 = r[3]
		}
		switch c.Rotation {
		case 0:
			bottoms = append(bottoms, r[1])
			tops = append(tops, r[3])
		case 90:
			bottoms = append(bottoms, r[2])
			tops = append(tops, r[0])
		case 180:
			bottoms = append(bottoms, r[3])
			tops = append(tops, r[1])
		case 270:
			bottoms = append(bottoms, r[0])
			tops = append(tops, r[2])
		}
		if i < end {
			s.fonts.add(c.FontName)
		}
	}
	s.tops, s.bottoms = tops, bottoms
	font, ok := s.fonts.mostCommon()
	top := s.median(tops)
	bottom := s.median(bottoms)
	return lineMetric{
		start:   start,
		end:     end,
		top:     top,
		bottom:  bottom,
		height:  top - bottom,
		rect:    [4]float64{x0, y0, x1, y1},
		font:    font,
		hasFont: ok,
	}
}

func gapValid(g float64) bool {
	return g >= -2 && g <= 5
}

func (s *structurer) paragraphBreaks() {
	chars := s.chars
	lines := s.lines
	for i := range chars {
		chars[i].ParagraphBreakAfter = false
	}
	for i := 0; i+1 < len(lines); i++ {
		cur, next := &lines[i], &lines[i+1]
		curSp := cur.bottom - next.top
		nextSp := math.NaN()
		if i+2 < len(lines) {
			nextSp = next.bottom - lines[i+2].top
		}
		allow := false
		if gapValid(curSp) && !gapValid(nextSp) {
			allow = true
		} else if gapValid(curSp) && gapValid(nextSp) {
			if math.Abs(curSp-nextSp) < 2 || curSp < nextSp {
				allow = true
			}
		}
		fontDiff := cur.hasFont != next.hasFont || cur.font != next.font
		if !allow || !(cur.rect[1] > next.rect[3]) ||
			fontDiff && cur.rect[2] < next.rect[2]-10 ||
			math.Abs(cur.height-next.height) > 2 {
			chars[cur.end].ParagraphBreakAfter = true
		}
	}
	chars[len(chars)-1].ParagraphBreakAfter = true
}

type fontCounter struct {
	names  []string
	counts []int
	index  map[string]int
	order  [][2]uint64
}

func (f *fontCounter) reset() {
	f.names = f.names[:0]
	f.counts = f.counts[:0]
	f.index = nil
}

func (f *fontCounter) add(name string) {
	if f.index != nil {
		if i, ok := f.index[name]; ok {
			f.counts[i]++
			return
		}
	} else {
		for i, n := range f.names {
			if n == name {
				f.counts[i]++
				return
			}
		}
	}
	f.names = append(f.names, name)
	f.counts = append(f.counts, 1)
	if f.index != nil {
		f.index[name] = len(f.names) - 1
	} else if len(f.names) > 16 {
		f.index = make(map[string]int, len(f.names)*2)
		for i, n := range f.names {
			f.index[n] = i
		}
	}
}

func arrayIndex(s string) (uint64, bool) {
	if s == "" || len(s) > 10 || s[0] == '0' && len(s) > 1 {
		return 0, false
	}
	var v uint64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + uint64(c-'0')
	}
	return v, v <= 4294967294
}

func (f *fontCounter) mostCommon() (string, bool) {
	best, maxCount := -1, 0
	f.order = f.order[:0]
	for i, n := range f.names {
		if v, ok := arrayIndex(n); ok {
			f.order = append(f.order, [2]uint64{v, uint64(i)})
		}
	}
	if len(f.order) > 0 {
		slices.SortFunc(f.order, func(a, b [2]uint64) int { return cmp.Compare(a[0], b[0]) })
		for _, o := range f.order {
			if i := int(o[1]); f.counts[i] > maxCount {
				best, maxCount = i, f.counts[i]
			}
		}
	}
	for i, n := range f.names {
		if _, ok := arrayIndex(n); ok {
			continue
		}
		if f.counts[i] > maxCount {
			best, maxCount = i, f.counts[i]
		}
	}
	if best < 0 {
		return "", false
	}
	return f.names[best], true
}
