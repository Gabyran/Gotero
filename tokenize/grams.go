package tokenize

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type gram struct {
	text string
	han  bool
}

func segments(s string) []gram {
	s = norm.NFKC.String(s)
	var out []gram
	var word []byte
	var han []rune
	flushWord := func() {
		if len(word) > 0 {
			out = append(out, gram{text: string(word)})
			word = word[:0]
		}
	}
	flushHan := func() {
		if len(han) > 0 {
			out = append(out, gram{text: string(han), han: true})
			han = han[:0]
		}
	}
	for _, r := range s {
		if isHan(r) {
			flushWord()
			han = append(han, r)
			continue
		}
		if unicode.IsSpace(r) && len(han) > 0 && len(word) == 0 {
			continue
		}
		if isWordRune(r) {
			flushHan()
			if r < 128 {
				word = append(word, byte(unicode.ToLower(r)))
			} else {
				word = append(word, fold(r)...)
			}
			continue
		}
		flushWord()
		flushHan()
	}
	flushWord()
	flushHan()
	return out
}

func Grams(s string) (uni, bi string) {
	var u, b strings.Builder
	for _, g := range segments(s) {
		if !g.han {
			b.WriteString(g.text)
			b.WriteByte(' ')
			continue
		}
		rs := []rune(g.text)
		for i, r := range rs {
			u.WriteRune(r)
			u.WriteByte(' ')
			if i+1 < len(rs) {
				b.WriteRune(r)
				b.WriteRune(rs[i+1])
				b.WriteByte(' ')
			}
		}
	}
	return strings.TrimSpace(u.String()), strings.TrimSpace(b.String())
}

func GramQuery(s string) string {
	var parts, seq []string
	prefix := false
	for _, g := range segments(s) {
		if !g.han {
			seq = append(seq, g.text)
			prefix = true
			continue
		}
		rs := []rune(g.text)
		if len(rs) == 1 {
			parts = append(parts, `uni:"`+g.text+`"`)
			continue
		}
		for i := 0; i+1 < len(rs); i++ {
			seq = append(seq, string(rs[i:i+2]))
		}
		prefix = false
	}
	if len(seq) > 0 {
		q := `bi:"` + strings.Join(seq, " ") + `"`
		if prefix {
			q += "*"
		}
		parts = append(parts, q)
	}
	return strings.Join(parts, " AND ")
}
