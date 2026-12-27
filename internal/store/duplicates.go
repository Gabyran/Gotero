package store

import (
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"gotero/model"
)

type dupItem struct {
	id       int64
	typ      string
	title    string
	year     string
	isbns    []string
	dois     []string
	creators []dupCreator
}

type dupCreator struct {
	first string
	last  string
}

type dupUnion struct {
	p map[int64]int64
}

func (u *dupUnion) find(x int64) int64 {
	for u.p[x] != x {
		u.p[x] = u.p[u.p[x]]
		x = u.p[x]
	}
	return x
}

func (u *dupUnion) union(a, b int64) {
	ra, rb := u.find(a), u.find(b)
	if ra == rb {
		return
	}
	if ra < rb {
		u.p[rb] = ra
	} else {
		u.p[ra] = rb
	}
}

func (s *Store) FindDuplicates(lib int) ([][]int64, error) {
	top := `i.deleted=0 AND i.parent=0 AND i.type NOT IN ('note','attachment','annotation')`
	var args []any
	if lib > 0 {
		top = `i.library=? AND ` + top
		args = []any{lib}
	}
	recs := map[int64]*dupItem{}
	ir, err := s.Query(`SELECT i.id AS id, i.type AS type FROM items i WHERE `+top, args...)
	if err != nil {
		return nil, err
	}
	for ir.Next() {
		id := ir.Int("id")
		recs[id] = &dupItem{id: id, typ: ir.Str("type")}
	}
	fr, err := s.Query(`SELECT f.item AS item, f.name AS name, f.val AS val FROM fields f JOIN items i ON i.id=f.item WHERE f.name IN ('title','date','ISBN','DOI','extra') AND `+top, args...)
	if err != nil {
		return nil, err
	}
	for fr.Next() {
		rec := recs[fr.Int("item")]
		if rec == nil {
			continue
		}
		switch fr.Str("name") {
		case "title":
			if t := dupTitle(fr.Str("val")); len(t) >= 3 {
				rec.title = t
			}
		case "date":
			rec.year = dupYear(fr.Str("val"))
		case "ISBN":
			if rec.typ == "book" {
				rec.isbns = dupISBNs(fr.Str("val"))
			}
		case "DOI":
			if d := dupDOI(fr.Str("val")); d != "" {
				rec.dois = append(rec.dois, d)
			}
		case "extra":
			rec.dois = append(rec.dois, dupExtraDOIs(fr.Str("val"))...)
		}
	}
	cr, err := s.Query(`SELECT c.item AS item, c.first AS first, c.last AS last FROM creators c JOIN items i ON i.id=c.item WHERE `+top+` ORDER BY c.item, c.ord`, args...)
	if err != nil {
		return nil, err
	}
	for cr.Next() {
		if rec := recs[cr.Int("item")]; rec != nil {
			rec.creators = append(rec.creators, dupCreator{first: cr.Str("first"), last: cr.Str("last")})
		}
	}
	u := &dupUnion{p: map[int64]int64{}}
	for id := range recs {
		u.p[id] = id
	}
	byISBN := map[string][]int64{}
	byDOI := map[string][]int64{}
	byTitle := map[string][]int64{}
	for id, rec := range recs {
		for _, isbn := range rec.isbns {
			byISBN[isbn] = append(byISBN[isbn], id)
		}
		for _, doi := range rec.dois {
			byDOI[doi] = append(byDOI[doi], id)
		}
		if rec.title != "" {
			byTitle[rec.title] = append(byTitle[rec.title], id)
		}
	}
	for _, ids := range byISBN {
		for _, id := range ids[1:] {
			u.union(ids[0], id)
		}
	}
	for _, ids := range byDOI {
		for _, id := range ids[1:] {
			u.union(ids[0], id)
		}
	}
	for _, ids := range byTitle {
		for i := 0; i < len(ids); i++ {
			for j := i + 1; j < len(ids); j++ {
				if dupTitlePair(recs[ids[i]], recs[ids[j]]) {
					u.union(ids[i], ids[j])
				}
			}
		}
	}
	groups := map[int64][]int64{}
	for id := range recs {
		r := u.find(id)
		groups[r] = append(groups[r], id)
	}
	var out [][]int64
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		sort.Slice(g, func(i, j int) bool { return g[i] < g[j] })
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out, nil
}

func dupTitlePair(a, b *dupItem) bool {
	if a.typ != b.typ {
		return false
	}
	if len(a.dois) > 0 && len(b.dois) > 0 && !dupOverlap(a.dois, b.dois) {
		return false
	}
	if a.typ == "book" && len(a.isbns) > 0 && len(b.isbns) > 0 && !dupOverlap(a.isbns, b.isbns) {
		return false
	}
	if a.year != "" && b.year != "" {
		ya, errA := strconv.Atoi(a.year)
		yb, errB := strconv.Atoi(b.year)
		if errA == nil && errB == nil {
			if d := ya - yb; d > 1 || d < -1 {
				return false
			}
		}
	}
	return dupCreatorsMatch(a.creators, b.creators)
}

func dupOverlap(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

func dupCreatorsMatch(a, b []dupCreator) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	for _, x := range a {
		xl := dupTitle(x.last)
		if xl == "" {
			continue
		}
		for _, y := range b {
			if dupTitle(y.last) != xl {
				continue
			}
			xi, yi := dupInitial(x.first), dupInitial(y.first)
			if xi == "" || yi == "" || xi == yi {
				return true
			}
		}
	}
	return false
}

func dupTitle(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(model.StripHTML(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func dupInitial(s string) string {
	n := dupTitle(s)
	if n == "" {
		return ""
	}
	return string([]rune(n)[0])
}

func dupYear(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
			if b.Len() == 4 {
				return b.String()
			}
			continue
		}
		b.Reset()
	}
	return ""
}

func dupISBNs(s string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(isbn string) {
		if isbn == "" || seen[isbn] {
			return
		}
		seen[isbn] = true
		out = append(out, isbn)
	}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '/' || r == '|'
	}) {
		cleaned := dupStripISBNNoise(part)
		if isbn := dupISBN(cleaned); isbn != "" {
			add(isbn)
			continue
		}
		for _, tok := range strings.Fields(cleaned) {
			if isbn := dupISBN(tok); isbn != "" {
				add(isbn)
			}
		}
	}
	return out
}

func dupStripISBNNoise(s string) string {
	s = strings.TrimSpace(s)
	for {
		low := strings.ToLower(s)
		switch {
		case strings.HasPrefix(low, "isbn-13:"):
			s = strings.TrimSpace(s[len("isbn-13:"):])
		case strings.HasPrefix(low, "isbn-10:"):
			s = strings.TrimSpace(s[len("isbn-10:"):])
		case strings.HasPrefix(low, "isbn13:"):
			s = strings.TrimSpace(s[len("isbn13:"):])
		case strings.HasPrefix(low, "isbn10:"):
			s = strings.TrimSpace(s[len("isbn10:"):])
		case strings.HasPrefix(low, "isbn:"):
			s = strings.TrimSpace(s[len("isbn:"):])
		case strings.HasPrefix(low, "isbn "):
			s = strings.TrimSpace(s[len("isbn "):])
		default:
			goto donePrefix
		}
	}
donePrefix:
	for strings.HasSuffix(s, ")") {
		open := strings.LastIndexByte(s, '(')
		if open < 0 {
			break
		}
		s = strings.TrimSpace(s[:open])
	}
	return s
}

func dupISBN(s string) string {
	s = dupStripISBNNoise(s)
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if unicode.IsSpace(r) || r == '-' || (r >= '\u2010' && r <= '\u2015') || r == '\u2212' {
			continue
		}
		b.WriteRune(r)
	}
	isbn := b.String()
	switch len(isbn) {
	case 13:
		if !strings.HasPrefix(isbn, "978") && !strings.HasPrefix(isbn, "979") {
			return ""
		}
		sum := 0
		for i, r := range isbn {
			if r < '0' || r > '9' {
				return ""
			}
			d := int(r - '0')
			if i%2 == 0 {
				sum += d
			} else {
				sum += d * 3
			}
		}
		if sum%10 != 0 {
			return ""
		}
		return isbn
	case 10:
		sum10 := 0
		for i, r := range isbn {
			var v int
			if r == 'X' && i == 9 {
				v = 10
			} else if r >= '0' && r <= '9' {
				v = int(r - '0')
			} else {
				return ""
			}
			sum10 += v * (10 - i)
		}
		if sum10%11 != 0 {
			return ""
		}
		body := "978" + isbn[:9]
		sum13 := 0
		for i, r := range body {
			d := int(r - '0')
			if i%2 == 0 {
				sum13 += d
			} else {
				sum13 += d * 3
			}
		}
		return body + strconv.Itoa((10-sum13%10)%10)
	}
	return ""
}

func dupDOI(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, p := range []string{"https://doi.org/", "http://doi.org/", "https://dx.doi.org/", "http://dx.doi.org/", "doi:", "doi "} {
		s = strings.TrimPrefix(s, p)
	}
	return strings.TrimSpace(s)
}

func dupExtraDOIs(extra string) []string {
	var out []string
	for _, line := range strings.Split(extra, "\n") {
		l := strings.TrimSpace(line)
		if len(l) < 4 || !strings.EqualFold(l[:4], "DOI:") {
			continue
		}
		if d := dupDOI(l[4:]); d != "" {
			out = append(out, d)
		}
	}
	return out
}

func (s *Store) rowsInOrder(ids []int64) ([]Row, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	r, err := s.Query(`SELECT i.id, i.type, i.title, i.creators_sort, i.date, i.added, i.modified FROM items i WHERE i.id IN (` + strings.Join(parts, ",") + `)`)
	if err != nil {
		return nil, err
	}
	byID := map[int64]Row{}
	for r.Next() {
		row := rowOf(r)
		byID[row.ID] = row
	}
	out := make([]Row, 0, len(ids))
	for _, id := range ids {
		if row, ok := byID[id]; ok {
			out = append(out, row)
		}
	}
	return out, nil
}
