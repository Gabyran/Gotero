package jrank

import (
	"strconv"
	"strings"
)

type Tone int

const (
	ToneNormal Tone = iota
	ToneTop
	ToneWarn
)

type Badge struct {
	Text  string
	Short string
	Tone  Tone
	Src   string
}

const maxValueRunes = 18

const (
	keyWarn   = "sciwarn"
	keyCustom = "custom"
)

var allSpecs = func() []Spec {
	out := make([]Spec, 0, len(officialSpecs)+len(schoolSpecs))
	out = append(out, officialSpecs...)
	return append(out, schoolSpecs...)
}()

func clip(s string) string {
	r := []rune(s)
	if len(r) > maxValueRunes {
		return string(r[:maxValueRunes]) + "…"
	}
	return s
}

func (r Rank) selected(key string) bool {
	for _, k := range r.Selected {
		if k == key {
			return true
		}
	}
	return false
}

func (r Rank) Warned() bool {
	return r.Official[keyWarn] != ""
}

func allowField(sel Selection, key string) bool {
	return sel == nil || sel[key]
}

func renderSpec(sp Spec, v string) (Badge, bool) {
	switch sp.Key {
	case "sciif", "sciif5", "jci", "ami", "ajg", "fms":
		return Badge{Text: valueText(sp.Label, v)}, true
	case "sci":
		return jcrBadge("JCR", v, true), true
	case "ssci":
		return jcrBadge("SSCI", v, true), true
	case "ccf":
		return ccfBadge(v), true
	case keyWarn:
		return Badge{Text: sp.Label, Short: "预警", Tone: ToneWarn}, true
	}
	text := flagText(sp.Key, sp.Label, v)
	if sp.Kind == KindValue {
		text = valueText(sp.Label, v)
	}
	b := Badge{Text: text}
	if sp.Short {
		b.Short = text
	}
	return b, true
}

func badges(r Rank, sel Selection) []Badge {
	var out []Badge
	if allowField(sel, keyWarn) && r.Warned() {
		out = append(out, Badge{Text: "中科院预警", Short: "预警", Tone: ToneWarn})
	}
	for _, sp := range allSpecs {
		if sp.Key == keyWarn || sp.Key == keyCustom {
			continue
		}
		if sp.Follow && !r.selected(sp.Key) {
			continue
		}
		if !allowField(sel, sp.Key) {
			continue
		}
		v := strings.TrimSpace(r.Official[sp.Key])
		if v == "" {
			continue
		}
		if sp.Key == "sciBase" && r.Official["sciUp"] != "" {
			continue
		}
		var b Badge
		var ok bool
		switch sp.Key {
		case "sciUp":
			b, ok = casBadge(v), true
			if isTop(r.Official["sciUpTop"]) {
				b.Text += " Top"
				if sp.Short {
					b.Short = b.Text
				}
			}
		case "sciBase":
			b, ok = casBadge(v), true
		default:
			b, ok = renderSpec(sp, v)
		}
		if ok {
			out = append(out, b)
		}
	}
	if allowField(sel, keyCustom) {
		for _, c := range r.Custom {
			text := clip(c.Name) + " " + clip(c.Level)
			out = append(out, Badge{Text: text, Short: text})
		}
	}
	return out
}

func Badges(r Rank) []Badge {
	return badges(r, nil)
}

func BadgesSel(r Rank, sel Selection) []Badge {
	return badges(r, sel)
}

const shortLimit = 2

func ShortSel(r Rank, sel Selection) string {
	var parts []string
	n := 0
	for _, b := range BadgesSel(r, sel) {
		if b.Short == "" {
			continue
		}
		if b.Tone == ToneWarn {
			parts = append(parts, b.Short)
			continue
		}
		if n == shortLimit {
			continue
		}
		parts = append(parts, b.Short)
		n++
	}
	return strings.Join(parts, " · ")
}

func Short(r Rank) string {
	return ShortSel(r, nil)
}

func ImpactFactor(r Rank) (float64, bool) {
	m := reNumber.FindString(r.Official["sciif"])
	if m == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(m, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func IsTopCAS(r Rank) bool {
	return r.Official["sciUp"] != "" && isTop(r.Official["sciUpTop"])
}

func CASQuartile(r Rank) (int, bool) {
	return tier(casValue(r))
}

func JCRQuartile(r Rank) (int, bool) {
	for _, key := range []string{"sci", "ssci"} {
		if n, ok := quartile(r.Official[key]); ok {
			return n, true
		}
	}
	return 0, false
}

func Score(r Rank) int {
	best := 0
	take := func(n int) {
		if best == 0 || n < best {
			best = n
		}
	}
	if n, ok := tier(casValue(r)); ok {
		s := n * 2
		if r.Official["sciUp"] != "" && isTop(r.Official["sciUpTop"]) {
			s--
		}
		take(s)
	}
	for _, key := range []string{"sci", "ssci"} {
		if n, ok := quartile(r.Official[key]); ok {
			take(n * 2)
		}
	}
	switch strings.ToUpper(strings.TrimSpace(reCCF.ReplaceAllString(r.Official["ccf"], ""))) {
	case "A":
		take(2)
	case "B":
		take(4)
	case "C":
		take(6)
	}
	if r.Official["cssci"] != "" {
		take(3)
	}
	if r.Official["pku"] != "" || r.Official["cscd"] != "" {
		take(5)
	}
	if r.Official["eii"] != "" || r.Official["zhongguokejihexin"] != "" {
		take(7)
	}
	if best == 0 && !r.Empty() {
		take(9)
	}
	return best
}
