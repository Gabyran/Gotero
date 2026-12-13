package pdfreflow

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"gotero/internal/pdfapi"
)

type LineSpan struct {
	Page      int
	Start     int
	End       int
	Rect      pdfapi.Rect
	CharRects []pdfapi.Rect
}

type PageRect struct {
	Page int
	Rect pdfapi.Rect
}

func repeatPage(page, n int) []int {
	if n <= 0 {
		return nil
	}
	out := make([]int, n)
	for i := range out {
		out[i] = page
	}
	return out
}

func trimLineWithRects(l Line) (string, []pdfapi.Rect) {
	runes := []rune(l.Text)
	lo, hi := 0, len(runes)
	for lo < hi && unicode.IsSpace(runes[lo]) {
		lo++
	}
	for hi > lo && unicode.IsSpace(runes[hi-1]) {
		hi--
	}
	if lo >= hi {
		return "", nil
	}
	var crs []pdfapi.Rect
	if len(l.charRects) == len(runes) {
		crs = append([]pdfapi.Rect(nil), l.charRects[lo:hi]...)
	}
	return string(runes[lo:hi]), crs
}

func joinLinesWithSpans(lines []Line, pages []int) (string, []LineSpan) {
	s := ""
	runeCount := 0
	var spans []LineSpan
	prevHyphen := false
	for i, l := range lines {
		t, crs := trimLineWithRects(l)
		page := 0
		if i < len(pages) {
			page = pages[i]
		}
		if t == "" {
			prevHyphen = l.Hyphen
			continue
		}
		tRunes := utf8.RuneCountInString(t)
		if s == "" {
			s = t
			spans = append(spans, LineSpan{Page: page, Start: 0, End: tRunes, Rect: l.Rect, CharRects: crs})
			runeCount = tRunes
			prevHyphen = l.Hyphen
			continue
		}
		start := runeCount
		joined := false
		if prevHyphen {
			last, _ := utf8.DecodeLastRuneInString(s)
			first, _ := utf8.DecodeRuneInString(t)
			if unicode.IsLetter(last) && unicode.IsLower(first) {
				s += t
				runeCount += tRunes
				joined = true
			} else if unicode.IsLetter(last) && unicode.IsLetter(first) {
				s += "-" + t
				start = runeCount + 1
				runeCount += 1 + tRunes
				joined = true
			}
		}
		if !joined {
			last, lastSz := utf8.DecodeLastRuneInString(s)
			first, _ := utf8.DecodeRuneInString(t)
			if isHyphenRune(last) && len(s) > lastSz {
				head := s[:len(s)-lastSz]
				before, _ := utf8.DecodeLastRuneInString(head)
				words := strings.Fields(s)
				compound := len(words) > 0 && strings.Count(words[len(words)-1], "-") > 1
				if unicode.IsLetter(before) && unicode.IsLower(first) && !compound {
					s = head + t
					runeCount--
					if len(spans) > 0 && spans[len(spans)-1].End > spans[len(spans)-1].Start {
						prev := &spans[len(spans)-1]
						prev.End--
						if n := prev.End - prev.Start; len(prev.CharRects) > n {
							prev.CharRects = prev.CharRects[:n]
						}
					}
					start = runeCount
					runeCount += tRunes
					joined = true
				} else if unicode.IsLetter(before) && unicode.IsLetter(first) {
					s += t
					runeCount += tRunes
					joined = true
				}
			}
		}
		if !joined {
			last, _ := utf8.DecodeLastRuneInString(s)
			first, _ := utf8.DecodeRuneInString(t)
			if isCJK(last) || isCJK(first) {
				s += t
				runeCount += tRunes
			} else {
				s += " " + t
				start = runeCount + 1
				runeCount += 1 + tRunes
			}
		}
		spans = append(spans, LineSpan{Page: page, Start: start, End: runeCount, Rect: l.Rect, CharRects: crs})
		prevHyphen = l.Hyphen
	}
	return s, spans
}

func (b Block) RectsForRange(startRune, endRune int) []PageRect {
	if endRune <= startRune {
		return nil
	}
	if len(b.Spans) == 0 {
		if b.Rect.Empty() {
			return nil
		}
		return []PageRect{{Page: b.Page, Rect: b.Rect}}
	}
	var out []PageRect
	for _, sp := range b.Spans {
		lo := max(startRune, sp.Start)
		hi := min(endRune, sp.End)
		if lo >= hi || sp.End <= sp.Start {
			continue
		}
		var rc pdfapi.Rect
		if len(sp.CharRects) == sp.End-sp.Start {
			rc = sp.CharRects[lo-sp.Start]
			for j := lo - sp.Start + 1; j < hi-sp.Start; j++ {
				rc = rc.Union(sp.CharRects[j])
			}
		} else {
			n := float32(sp.End - sp.Start)
			w := sp.Rect.W()
			rc = pdfapi.Rect{
				X0: sp.Rect.X0 + w*float32(lo-sp.Start)/n,
				Y0: sp.Rect.Y0,
				X1: sp.Rect.X0 + w*float32(hi-sp.Start)/n,
				Y1: sp.Rect.Y1,
			}
		}
		if !rc.Empty() {
			out = append(out, PageRect{Page: sp.Page, Rect: rc})
		}
	}
	return out
}

func (b Block) PointAt(runeIdx int) (int, pdfapi.Rect, bool) {
	if len(b.Spans) == 0 {
		if b.Rect.Empty() {
			return 0, pdfapi.Rect{}, false
		}
		return b.Page, b.Rect, true
	}
	if runeIdx < 0 {
		runeIdx = 0
	}
	chosen := b.Spans[len(b.Spans)-1]
	for _, sp := range b.Spans {
		if runeIdx <= sp.End {
			chosen = sp
			break
		}
	}
	n := chosen.End - chosen.Start
	if n <= 0 {
		return chosen.Page, chosen.Rect, !chosen.Rect.Empty()
	}
	rel := runeIdx - chosen.Start
	if rel < 0 {
		rel = 0
	}
	if len(chosen.CharRects) == n {
		if rel < n {
			return chosen.Page, chosen.CharRects[rel], true
		}
		last := chosen.CharRects[n-1]
		return chosen.Page, pdfapi.Rect{X0: last.X1, Y0: last.Y0, X1: last.X1, Y1: last.Y1}, true
	}
	if rel > n {
		rel = n
	}
	x := chosen.Rect.X0 + chosen.Rect.W()*float32(rel)/float32(n)
	return chosen.Page, pdfapi.Rect{X0: x, Y0: chosen.Rect.Y0, X1: x, Y1: chosen.Rect.Y1}, true
}

func (b Block) RangeForRects(page int, rects []pdfapi.Rect) (int, int, bool) {
	if len(rects) == 0 || len(b.Spans) == 0 {
		return 0, 0, false
	}
	found := false
	minStart, maxEnd := 0, 0
	for _, sp := range b.Spans {
		if sp.Page != page || sp.End <= sp.Start || sp.Rect.Empty() {
			continue
		}
		spH := sp.Rect.H()
		spW := sp.Rect.W()
		n := sp.End - sp.Start
		for _, r := range rects {
			if r.Empty() {
				continue
			}
			yOver := min(r.Y1, sp.Rect.Y1) - max(r.Y0, sp.Rect.Y0)
			minH := min(r.H(), spH)
			if yOver <= 0 || (minH > 0 && yOver < minH*0.3) {
				continue
			}
			x0 := max(r.X0, sp.Rect.X0)
			x1 := min(r.X1, sp.Rect.X1)
			if x1 <= x0 {
				continue
			}
			var lo, hi int
			matched := false
			if len(sp.CharRects) == n {
				for ci, cr := range sp.CharRects {
					cw := cr.W()
					cx := cr.X0 + cw/2
					over := min(r.X1, cr.X1) - max(r.X0, cr.X0)
					if (cx >= r.X0 && cx <= r.X1) || (cw > 0 && over >= cw*0.35) {
						if !matched {
							lo = sp.Start + ci
							matched = true
						}
						hi = sp.Start + ci + 1
					}
				}
			} else if spW > 0 {
				relLo := int(math.Round(float64((x0 - sp.Rect.X0) / spW * float32(n))))
				relHi := int(math.Round(float64((x1 - sp.Rect.X0) / spW * float32(n))))
				relLo = max(0, min(relLo, n))
				relHi = max(0, min(relHi, n))
				if relHi <= relLo && x1-x0 > 0 {
					if relLo < n {
						relHi = relLo + 1
					} else if relLo > 0 {
						relLo--
					}
				}
				if relHi > relLo {
					lo, hi = sp.Start+relLo, sp.Start+relHi
					matched = true
				}
			}
			if !matched {
				continue
			}
			if !found {
				minStart, maxEnd, found = lo, hi, true
			} else {
				if lo < minStart {
					minStart = lo
				}
				if hi > maxEnd {
					maxEnd = hi
				}
			}
		}
	}
	return minStart, maxEnd, found
}

func (b Block) CaretForPoint(page int, x, y float32) (int, float32, bool) {
	if len(b.Spans) == 0 {
		if b.Page != page || b.Rect.Empty() {
			return 0, 0, false
		}
		return 0, pointRectDist(x, y, b.Rect), true
	}
	bestRune := 0
	bestDist := float32(math.MaxFloat32)
	found := false
	for _, sp := range b.Spans {
		if sp.Page != page || sp.Rect.Empty() {
			continue
		}
		d := pointRectDist(x, y, sp.Rect)
		if !found || d < bestDist {
			bestDist = d
			found = true
			n := sp.End - sp.Start
			if n <= 0 {
				bestRune = sp.Start
				continue
			}
			if len(sp.CharRects) == n {
				bestCI := 0
				bestDX := float32(math.MaxFloat32)
				for ci, cr := range sp.CharRects {
					dx := abs32(x - (cr.X0 + cr.W()/2))
					if dx < bestDX {
						bestDX = dx
						bestCI = ci
					}
				}
				last := sp.CharRects[n-1]
				if abs32(x-last.X1) < bestDX {
					bestCI = n
				}
				bestRune = sp.Start + bestCI
			} else if sp.Rect.W() > 0 {
				rel := int(math.Round(float64((x - sp.Rect.X0) / sp.Rect.W() * float32(n))))
				bestRune = sp.Start + max(0, min(rel, n))
			} else {
				bestRune = sp.Start
			}
		}
	}
	return bestRune, bestDist, found
}

func pointRectDist(x, y float32, r pdfapi.Rect) float32 {
	var dx, dy float32
	if x < r.X0 {
		dx = r.X0 - x
	} else if x > r.X1 {
		dx = x - r.X1
	}
	if y < r.Y0 {
		dy = r.Y0 - y
	} else if y > r.Y1 {
		dy = y - r.Y1
	}
	return float32(math.Hypot(float64(dx), float64(dy)))
}
