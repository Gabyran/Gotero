package termbase

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type Term struct {
	ID   int64
	Src  string
	Dst  string
	Pair string
	Note string
}

type Options struct {
	IgnoreAccent bool
}

func Fold(s string, ignoreAccent bool) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !space && b.Len() > 0 {
				b.WriteByte(' ')
				space = true
			}
			continue
		}
		space = false
		r = unicode.ToLower(r)
		if ignoreAccent {
			r = stripMark(r)
		}
		b.WriteRune(r)
	}
	return strings.TrimRight(b.String(), " ")
}

func stripMark(r rune) rune {
	if r < 0x80 {
		return r
	}
	d := norm.NFD.String(string(r))
	for _, c := range d {
		if unicode.Is(unicode.Mn, c) {
			continue
		}
		return c
	}
	return r
}

type Hit struct {
	Term  Term
	Start int
	End   int
}

func Find(text string, terms []Term, opt Options) []Hit {
	rs := []rune(text)
	if len(rs) == 0 {
		return nil
	}
	list := make([]Term, len(terms))
	copy(list, terms)
	sortTerms(list, opt)
	folded, at := foldRunes(rs, opt.IgnoreAccent)
	taken := make([]bool, len(rs))
	var hits []Hit
	for _, t := range list {
		src := strings.TrimSpace(t.Src)
		if src == "" {
			continue
		}
		want := []rune(Fold(src, opt.IgnoreAccent))
		if len(want) == 0 || len(want) > len(folded) {
			continue
		}
		for i := 0; i+len(want) <= len(folded); i++ {
			if !runeEqual(folded[i:i+len(want)], want) {
				continue
			}
			start, end := at[i], at[i+len(want)-1]+1
			ok := true
			for j := start; j < end; j++ {
				if taken[j] {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			for j := start; j < end; j++ {
				taken[j] = true
			}
			hits = append(hits, Hit{Term: t, Start: start, End: end})
			i += len(want) - 1
		}
	}
	sortHits(hits)
	return hits
}

func sortTerms(list []Term, opt Options) {
	width := func(t Term) int { return len([]rune(Fold(t.Src, opt.IgnoreAccent))) }
	for i := 1; i < len(list); i++ {
		for j := i; j > 0 && width(list[j]) > width(list[j-1]); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
}

func sortHits(h []Hit) {
	for i := 1; i < len(h); i++ {
		for j := i; j > 0 && h[j].Start < h[j-1].Start; j-- {
			h[j], h[j-1] = h[j-1], h[j]
		}
	}
}

func foldRunes(rs []rune, ignoreAccent bool) ([]rune, []int) {
	out := make([]rune, 0, len(rs))
	at := make([]int, 0, len(rs))
	space := false
	for i, r := range rs {
		if unicode.IsSpace(r) {
			if !space && len(out) > 0 {
				out = append(out, ' ')
				at = append(at, i)
				space = true
			}
			continue
		}
		space = false
		f := Fold(string(r), ignoreAccent)
		if f == "" {
			f = string(r)
		}
		for _, c := range f {
			out = append(out, c)
			at = append(at, i)
		}
	}
	return out, at
}

func runeEqual(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

const tokenOpen = "⟦"
const tokenClose = "⟧"

type Plan struct {
	Text   string
	tokens []string
	dsts   []string
}

func NewPlan(text string, hits []Hit) Plan {
	var b strings.Builder
	p := Plan{}
	last := 0
	rs := []rune(text)
	for i, h := range hits {
		if h.Start < last || h.End > len(rs) {
			continue
		}
		b.WriteString(string(rs[last:h.Start]))
		tok := fmt.Sprintf("%s%d%s", tokenOpen, i+1, tokenClose)
		p.tokens = append(p.tokens, tok)
		p.dsts = append(p.dsts, h.Term.Dst)
		b.WriteString(tok)
		last = h.End
	}
	if len(p.tokens) == 0 {
		p.Text = text
		return p
	}
	b.WriteString(string(rs[last:]))
	p.Text = b.String()
	return p
}

func (p Plan) Restore(out string) (string, bool) {
	if len(p.tokens) == 0 {
		return out, false
	}
	for i, tok := range p.tokens {
		if !strings.Contains(out, tok) {
			return out, false
		}
		out = strings.ReplaceAll(out, tok, p.dsts[i])
	}
	return out, true
}

func PairMatches(pair, from, to string) bool {
	from = strings.ToLower(strings.TrimSpace(from))
	to = strings.ToLower(strings.TrimSpace(to))
	a, b := SplitPair(pair)
	return SideMatches(a, from) && SideMatches(b, to)
}

func SplitPair(pair string) (string, string) {
	pair = strings.TrimSpace(pair)
	if pair == "" {
		return "", ""
	}
	for _, sep := range []string{"→", "->", "=>", ">", "|", "/", ",", ":"} {
		if i := strings.Index(pair, sep); i >= 0 {
			return strings.ToLower(strings.TrimSpace(pair[:i])), strings.ToLower(strings.TrimSpace(pair[i+len(sep):]))
		}
	}
	return strings.ToLower(pair), ""
}

func SideMatches(want, got string) bool {
	want = strings.ToLower(strings.TrimSpace(want))
	got = strings.ToLower(strings.TrimSpace(got))
	if want == "" || want == "*" || want == "auto" {
		return true
	}
	if got == "" {
		return false
	}
	return want == got || strings.HasPrefix(got, want+"-")
}

func CSV(terms []Term) []byte {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"原文", "译文", "语言对", "备注"})
	for _, t := range terms {
		_ = w.Write([]string{t.Src, t.Dst, t.Pair, t.Note})
	}
	w.Flush()
	return b.Bytes()
}

func ParseCSV(data []byte) ([]Term, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	var out []Term
	for i, row := range rows {
		if len(row) == 0 {
			continue
		}
		if i == 0 && len(row) > 0 && looksLikeHeader(row) {
			continue
		}
		for len(row) < 4 {
			row = append(row, "")
		}
		t := Term{
			Src:  strings.TrimSpace(row[0]),
			Dst:  strings.TrimSpace(row[1]),
			Pair: strings.TrimSpace(row[2]),
			Note: strings.TrimSpace(row[3]),
		}
		if t.Src == "" || t.Dst == "" {
			continue
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		return nil, errors.New("没有可导入的术语，每行要有原文和译文")
	}
	return out, nil
}

func looksLikeHeader(row []string) bool {
	first := strings.ToLower(strings.TrimSpace(row[0]))
	return first == "原文" || first == "source" || first == "src" || first == "term"
}
