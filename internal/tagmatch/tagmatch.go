package tagmatch

import (
	"sort"
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

func pinyinArgs() pinyin.Args {
	a := pinyin.NewArgs()
	a.Style = pinyin.FirstLetter
	a.Fallback = func(r rune, _ pinyin.Args) []string { return []string{string(r)} }
	return a
}

func Initials(s string) string {
	args := pinyinArgs()
	var b strings.Builder
	word := false
	for _, r := range s {
		switch {
		case unicode.Is(unicode.Han, r):
			for _, p := range pinyin.LazyPinyin(string(r), args) {
				for _, c := range strings.ToLower(p) {
					if unicode.IsLetter(c) || unicode.IsDigit(c) {
						b.WriteRune(c)
						break
					}
				}
			}
			word = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if !word {
				b.WriteRune(unicode.ToLower(r))
			}
			word = true
		default:
			word = false
		}
	}
	return b.String()
}

func fold(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func segments(name string) []string {
	out := strings.FieldsFunc(name, func(r rune) bool {
		switch r {
		case '/', '\\', ':', '|', '>', '-', '_', ' ', '\t':
			return true
		}
		return false
	})
	for i, s := range out {
		out[i] = fold(s)
	}
	return out
}

func commonPrefix(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

func scoreName(q, name string) (int, bool) {
	n := fold(name)
	if n == "" {
		return 0, false
	}
	if q == n {
		return 1000, true
	}
	if strings.HasPrefix(n, q) {
		return 900 - len(n), true
	}
	if i := strings.Index(n, q); i >= 0 {
		return 800 - i, true
	}
	if i := strings.Index(n, " "+q); i >= 0 {
		return 790 - i, true
	}
	init := Initials(name)
	if init != "" {
		if init == q {
			return 700, true
		}
		if strings.HasPrefix(init, q) {
			return 600 - len(init), true
		}
		for _, seg := range segments(name) {
			si := Initials(seg)
			if si == "" {
				continue
			}
			if si == q {
				return 500, true
			}
			if strings.HasPrefix(si, q) {
				return 480, true
			}
		}
		if p := commonPrefix(init, q); p >= 2 {
			return 300 + p, true
		}
		if subsequence(q, init) {
			return 200, true
		}
	}
	for _, seg := range segments(name) {
		if strings.HasPrefix(seg, q) {
			return 450, true
		}
	}
	return 0, false
}

func subsequence(q, s string) bool {
	j := 0
	for i := 0; i < len(s) && j < len(q); i++ {
		if s[i] == q[j] {
			j++
		}
	}
	return j == len(q)
}

func Score(query, name string) (int, bool) {
	q := fold(query)
	if q == "" {
		return 1, true
	}
	return scoreName(q, name)
}

func InitialsMatch(query, name string) bool {
	q := fold(query)
	if q == "" {
		return false
	}
	init := Initials(name)
	if init == "" {
		return false
	}
	if strings.HasPrefix(init, q) {
		return true
	}
	for _, seg := range segments(name) {
		if si := Initials(seg); si != "" && strings.HasPrefix(si, q) {
			return true
		}
	}
	return subsequence(q, init)
}

func Rank(query string, names []string) []string {
	q := fold(query)
	type hit struct {
		name  string
		score int
	}
	var hits []hit
	for _, n := range names {
		s, ok := Score(q, n)
		if !ok {
			continue
		}
		hits = append(hits, hit{name: n, score: s})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		a, b := fold(hits[i].name), fold(hits[j].name)
		if a != b {
			return a < b
		}
		return hits[i].name < hits[j].name
	})
	out := make([]string, 0, len(hits))
	for _, h := range hits {
		out = append(out, h.name)
	}
	return out
}

func Top(query string, names []string, limit int) []string {
	out := Rank(query, names)
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
