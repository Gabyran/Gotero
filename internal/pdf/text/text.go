package text

import "math"

type Char struct {
	C, U                      string
	Rect                      [4]float64
	Quad                      [8]float64
	FontSize                  float64
	FontName                  string
	Bold, Italic, IsMonospace bool
	GlyphWidth                float64
	Baseline                  float64
	Rotation                  int
	Diagonal                  bool
	Invisible                 bool

	InlineRect                                                                            [4]float64
	Offset                                                                                int
	Sup, Sub                                                                              bool
	SpaceAfter, WordBreakAfter, LineBreakAfter, ParagraphBreakAfter, Ignorable, Monospace bool
}

func Structure(chars []Char, view [4]float64) []Char {
	out := collect(chars, view)
	if len(out) == 0 {
		return out
	}
	s := newStructurer(out)
	s.split()
	s.paragraphBreaks()
	validateMonospace(out)
	for i := range out {
		out[i].Offset = i
		if out[i].IsMonospace {
			out[i].Monospace = true
		}
	}
	return out
}

type dedupKey struct {
	c string
	r [4]uint64
}

func floatKey(f float64) uint64 {
	if f != f {
		return 0x7ff8000000000000
	}
	if f == 0 {
		return 0
	}
	return math.Float64bits(f)
}

func finite(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0)
}

func allFinite(r [4]float64) bool {
	return finite(r[0]) && finite(r[1]) && finite(r[2]) && finite(r[3])
}

func intersects(r, view [4]float64) bool {
	return !(view[0] > r[2] || view[2] < r[0] || view[1] > r[3] || view[3] < r[1])
}

func collect(chars []Char, view [4]float64) []Char {
	filter := allFinite(view)
	out := make([]Char, 0, len(chars))
	seen := make(map[dedupKey]struct{}, len(chars))
	for i := range chars {
		c := &chars[i]
		if filter && allFinite(c.Rect) && !intersects(c.Rect, view) {
			continue
		}
		k := dedupKey{c.C, [4]uint64{floatKey(c.Rect[0]), floatKey(c.Rect[1]), floatKey(c.Rect[2]), floatKey(c.Rect[3])}}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, *c)
		d := &out[len(out)-1]
		d.InlineRect = [4]float64{}
		d.Offset = 0
		d.Sup, d.Sub = false, false
		d.SpaceAfter, d.WordBreakAfter, d.LineBreakAfter = false, false, false
		d.ParagraphBreakAfter, d.Ignorable, d.Monospace = false, false, false
	}
	return out
}

func jsRound(x float64) float64 {
	if !finite(x) {
		return x
	}
	f := math.Floor(x)
	if x-f >= 0.5 {
		f++
	}
	return f
}

func jsSpace(r rune) bool {
	switch r {
	case 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func jsBlank(s string) bool {
	for _, r := range s {
		if !jsSpace(r) {
			return false
		}
	}
	return true
}

type widthStats struct {
	widths []float64
	counts []int
	index  map[uint64]int
	total  int
}

func validateMonospace(chars []Char) {
	var fonts map[string]*widthStats
	for i := range chars {
		ch := &chars[i]
		if !ch.IsMonospace || jsBlank(ch.C) || ch.FontSize == 0 || ch.FontSize != ch.FontSize {
			continue
		}
		w := jsRound((ch.Rect[2]-ch.Rect[0])/ch.FontSize*1000) / 1000
		if w <= 0 {
			continue
		}
		if fonts == nil {
			fonts = make(map[string]*widthStats)
		}
		st := fonts[ch.FontName]
		if st == nil {
			st = &widthStats{index: make(map[uint64]int)}
			fonts[ch.FontName] = st
		}
		k := floatKey(w)
		if j, ok := st.index[k]; ok {
			st.counts[j]++
		} else {
			st.index[k] = len(st.widths)
			st.widths = append(st.widths, w)
			st.counts = append(st.counts, 1)
		}
		st.total++
	}
	var nonMono map[string]bool
	for name, st := range fonts {
		if st.total < 10 {
			continue
		}
		mode, modeCount := 0.0, 0
		for j, c := range st.counts {
			if c > modeCount {
				mode, modeCount = st.widths[j], c
			}
		}
		tol := mode * 0.15
		match := 0
		for j, c := range st.counts {
			if math.Abs(st.widths[j]-mode) <= tol {
				match += c
			}
		}
		if float64(match)/float64(st.total) < 0.7 {
			if nonMono == nil {
				nonMono = make(map[string]bool)
			}
			nonMono[name] = true
		}
	}
	if len(nonMono) == 0 {
		return
	}
	for i := range chars {
		if nonMono[chars[i].FontName] {
			chars[i].IsMonospace = false
		}
	}
}
