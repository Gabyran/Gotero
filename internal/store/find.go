package store

import (
	"encoding/json"
	"fmt"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
	"gotero/internal/zschema"
	"gotero/model"
)

type Condition struct {
	Condition string
	Operator  string
	Value     string
}

type Result struct {
	Match map[int64]bool
	Top   []int64
}

type FindOptions struct {
	Deleted bool
}

const (
	ModeTitleCreatorYear = "titleCreatorYear"
	ModeFields           = "fields"
	ModeEverything       = "everything"
)

type finder struct {
	mu      sync.Mutex
	gen     int64
	c       *corpus
	ftMu    sync.Mutex
	ftReady bool
}

type citem struct {
	id, parent int64
	typ        string
	deleted    bool
	added      string
	modified   string
	date       string
	year       string
	fields     map[string]string
	all        string
	creators   string
	tags       []string
	note       string
	annText    string
	annComment string
	ctype      string
	colls      []int64
	kids       []int64
}

type corpus struct {
	items      []*citem
	byID       map[int64]*citem
	collByKey  map[string]int64
	collParent map[int64]int64
}

var baseFields struct {
	once sync.Once
	m    map[string][]string
}

func mappedFields(name string) []string {
	baseFields.once.Do(func() {
		baseFields.m = map[string][]string{}
		var raw struct {
			ItemTypes []struct {
				Fields []struct {
					Field     string `json:"field"`
					BaseField string `json:"baseField"`
				} `json:"fields"`
			} `json:"itemTypes"`
		}
		if json.Unmarshal(zschema.Raw(), &raw) != nil {
			return
		}
		seen := map[string]bool{}
		for _, t := range raw.ItemTypes {
			for _, f := range t.Fields {
				if f.BaseField != "" && !seen[f.Field] {
					seen[f.Field] = true
					baseFields.m[f.BaseField] = append(baseFields.m[f.BaseField], f.Field)
				}
			}
		}
	})
	return append([]string{name}, baseFields.m[name]...)
}

func Fold(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return strings.ToLower(s)
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range norm.NFKD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func (s *Store) corpus() (*corpus, error) {
	f := &s.fnd
	f.mu.Lock()
	defer f.mu.Unlock()
	g := s.gen.Load()
	if f.c != nil && f.gen == g {
		return f.c, nil
	}
	c, err := s.buildCorpus()
	if err != nil {
		return nil, err
	}
	f.c, f.gen = c, g
	return c, nil
}

func (s *Store) WarmFind() {
	s.corpus()
	s.EnsureFulltextIndex()
	debug.FreeOSMemory()
}

func (s *Store) buildCorpus() (*corpus, error) {
	c := &corpus{byID: map[int64]*citem{}, collByKey: map[string]int64{}, collParent: map[int64]int64{}}
	r, err := s.Query(`SELECT id, parent, type, deleted, added, modified FROM items`)
	if err != nil {
		return nil, err
	}
	c.items = make([]*citem, 0, r.Len())
	for r.Next() {
		it := &citem{id: r.Int("id"), parent: r.Int("parent"), typ: r.Str("type"), deleted: r.Int("deleted") != 0,
			added: r.Str("added"), modified: r.Str("modified"), fields: map[string]string{}}
		c.items = append(c.items, it)
		c.byID[it.id] = it
	}
	for _, it := range c.items {
		if p, ok := c.byID[it.parent]; ok && it.typ != "annotation" {
			p.kids = append(p.kids, it.id)
		}
	}
	fr, err := s.Query(`SELECT item, name, val FROM fields`)
	if err != nil {
		return nil, err
	}
	type foldedField struct{ name, val string }
	all := map[int64][]foldedField{}
	for fr.Next() {
		it := c.byID[fr.Int("item")]
		if it == nil {
			continue
		}
		name, val := fr.Str("name"), fr.Str("val")
		if name == "date" {
			it.date = sqlDatePart(val)
			if len(it.date) >= 4 && it.date[:4] != "0000" {
				it.year = it.date[:4]
			}
		}
		all[it.id] = append(all[it.id], foldedField{name, Fold(val)})
	}
	for id, list := range all {
		it := c.byID[id]
		n := len(list)
		for _, f := range list {
			n += len(f.val)
		}
		var b strings.Builder
		b.Grow(n)
		for i, f := range list {
			if i > 0 {
				b.WriteByte(0)
			}
			b.WriteString(f.val)
		}
		it.all = b.String()
		off := 0
		for _, f := range list {
			it.fields[f.name] = it.all[off : off+len(f.val)]
			off += len(f.val) + 1
		}
	}
	cr, err := s.Query(`SELECT item, first, last FROM creators ORDER BY item, ord`)
	if err != nil {
		return nil, err
	}
	for cr.Next() {
		it := c.byID[cr.Int("item")]
		if it == nil {
			continue
		}
		first, last := cr.Str("first"), cr.Str("last")
		name := strings.TrimSpace(first + " " + last)
		alt := strings.TrimSpace(last + " " + first)
		if it.creators != "" {
			it.creators += "\x00"
		}
		it.creators += Fold(name + "\x00" + alt)
	}
	tr, err := s.Query(`SELECT item, name FROM tags`)
	if err != nil {
		return nil, err
	}
	for tr.Next() {
		if it := c.byID[tr.Int("item")]; it != nil {
			it.tags = append(it.tags, Fold(tr.Str("name")))
		}
	}
	nr, err := s.Query(`SELECT item, html FROM notes`)
	if err != nil {
		return nil, err
	}
	for nr.Next() {
		if it := c.byID[nr.Int("item")]; it != nil {
			it.note = Fold(model.StripHTML(nr.Str("html")))
		}
	}
	ar, err := s.Query(`SELECT item, text, comment FROM annotations`)
	if err != nil {
		return nil, err
	}
	for ar.Next() {
		if it := c.byID[ar.Int("item")]; it != nil {
			it.annText, it.annComment = Fold(ar.Str("text")), Fold(ar.Str("comment"))
		}
	}
	atr, err := s.Query(`SELECT item, content_type FROM attachments`)
	if err != nil {
		return nil, err
	}
	for atr.Next() {
		if it := c.byID[atr.Int("item")]; it != nil {
			it.ctype = strings.ToLower(atr.Str("content_type"))
		}
	}
	cir, err := s.Query(`SELECT coll, item FROM collection_items`)
	if err != nil {
		return nil, err
	}
	for cir.Next() {
		if it := c.byID[cir.Int("item")]; it != nil {
			it.colls = append(it.colls, cir.Int("coll"))
		}
	}
	clr, err := s.Query(`SELECT id, key, parent FROM collections`)
	if err != nil {
		return nil, err
	}
	for clr.Next() {
		c.collByKey[clr.Str("key")] = clr.Int("id")
		c.collParent[clr.Int("id")] = clr.Int("parent")
	}
	return c, nil
}

func sqlDatePart(v string) string {
	head, _, _ := strings.Cut(strings.TrimSpace(v), " ")
	if len(head) == 10 && head[4] == '-' && head[7] == '-' {
		return head
	}
	if len(head) >= 4 {
		if _, err := strconv.Atoi(head[:4]); err == nil {
			return head[:4] + "-00-00"
		}
	}
	return ""
}

func (c *corpus) top(id int64) *citem {
	it := c.byID[id]
	for i := 0; it != nil && it.parent != 0 && i < 4; i++ {
		p := c.byID[it.parent]
		if p == nil {
			break
		}
		it = p
	}
	return it
}

type pred func(*citem) bool

type plan struct {
	any       bool
	recursive bool
	noKids    bool
	withKin   bool
	preds     []pred
}

func SplitWords(q string) []string {
	var out []string
	q = strings.TrimSpace(q)
	for q != "" {
		if q[0] == '"' {
			if end := strings.IndexByte(q[1:], '"'); end >= 0 {
				if w := strings.TrimSpace(q[1 : end+1]); w != "" {
					out = append(out, `"`+w)
				}
				q = strings.TrimSpace(q[end+2:])
				continue
			}
			q = q[1:]
			continue
		}
		i := strings.IndexFunc(q, unicode.IsSpace)
		if i < 0 {
			out = append(out, q)
			break
		}
		out = append(out, q[:i])
		q = strings.TrimSpace(q[i:])
	}
	return out
}

func QuickConditions(mode, q string) []Condition {
	if strings.TrimSpace(q) == "" {
		return nil
	}
	switch mode {
	case ModeFields, ModeEverything:
	default:
		mode = ModeTitleCreatorYear
	}
	return []Condition{{Condition: "quicksearch-" + mode, Operator: "contains", Value: q}}
}

func (s *Store) Find(conds []Condition, opts FindOptions) (*Result, error) {
	return s.find(conds, opts, map[string]bool{})
}

func (s *Store) find(conds []Condition, opts FindOptions, seen map[string]bool) (*Result, error) {
	c, err := s.corpus()
	if err != nil {
		return nil, err
	}
	ft, err := s.fulltextSets(conds)
	if err != nil {
		return nil, err
	}
	p := plan{}
	for _, cd := range conds {
		switch cd.Condition {
		case "joinMode":
			p.any = cd.Operator == "any" || cd.Value == "any"
			continue
		case "recursive":
			p.recursive = flagOn(cd)
			continue
		case "noChildren":
			p.noKids = flagOn(cd)
			continue
		case "includeParentsAndChildren":
			p.withKin = flagOn(cd)
			continue
		case "deleted":
			opts.Deleted = flagOn(cd)
			continue
		case "libraryID", "blockStart", "blockEnd", "retracted", "publications", "feed":
			continue
		}
	}
	for _, cd := range conds {
		pr, err := s.condPred(c, cd, &p, ft, seen)
		if err != nil {
			return nil, err
		}
		if pr != nil {
			p.preds = append(p.preds, pr)
		}
	}
	res := &Result{Match: map[int64]bool{}}
	for _, it := range c.items {
		if p.noKids && it.parent != 0 {
			continue
		}
		top := c.top(it.id)
		if top == nil {
			continue
		}
		if !opts.Deleted && (it.deleted || top.deleted) {
			continue
		}
		if !p.eval(it) {
			continue
		}
		id := it.id
		if it.typ == "annotation" {
			id = it.parent
		}
		res.Match[id] = true
	}
	if p.withKin {
		for id := range res.Match {
			it := c.byID[id]
			if it == nil {
				continue
			}
			for q := it; q != nil && q.parent != 0; q = c.byID[q.parent] {
				res.Match[q.parent] = true
			}
			for _, k := range it.kids {
				if ki := c.byID[k]; ki != nil && (opts.Deleted || !ki.deleted) {
					res.Match[k] = true
				}
			}
		}
	}
	tops := map[int64]bool{}
	for id := range res.Match {
		if t := c.top(id); t != nil && t.typ != "annotation" {
			tops[t.id] = true
		}
	}
	res.Top = make([]int64, 0, len(tops))
	for id := range tops {
		res.Top = append(res.Top, id)
	}
	sort.Slice(res.Top, func(i, j int) bool { return res.Top[i] < res.Top[j] })
	return res, nil
}

func flagOn(cd Condition) bool {
	return cd.Operator == "true" || cd.Value == "true"
}

func (p *plan) eval(it *citem) bool {
	if len(p.preds) == 0 {
		return true
	}
	if p.any {
		for _, pr := range p.preds {
			if pr(it) {
				return true
			}
		}
		return false
	}
	for _, pr := range p.preds {
		if !pr(it) {
			return false
		}
	}
	return true
}

func negate(op string, pr pred) pred {
	switch op {
	case "doesNotContain", "isNot":
		return func(it *citem) bool { return !pr(it) }
	}
	return pr
}

func textMatch(op, val string) func(string) bool {
	switch op {
	case "is", "isNot":
		return func(s string) bool { return s == val }
	case "beginsWith":
		return func(s string) bool { return strings.HasPrefix(s, val) }
	case "isLessThan", "isGreaterThan":
		n, err := strconv.ParseFloat(val, 64)
		return func(s string) bool {
			m, e := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if err != nil || e != nil {
				return false
			}
			if op == "isLessThan" {
				return m < n
			}
			return m > n
		}
	}
	return func(s string) bool { return strings.Contains(s, val) }
}

func anyPart(joined string, m func(string) bool) bool {
	if joined == "" {
		return false
	}
	if strings.IndexByte(joined, 0) < 0 {
		return m(joined)
	}
	for _, part := range strings.Split(joined, "\x00") {
		if m(part) {
			return true
		}
	}
	return false
}

func fieldPred(names []string, m func(string) bool) pred {
	return func(it *citem) bool {
		if it.typ == "annotation" || it.typ == "note" {
			return false
		}
		for _, n := range names {
			if v, ok := it.fields[n]; ok && m(v) {
				return true
			}
		}
		return false
	}
}

func (s *Store) condPred(c *corpus, cd Condition, p *plan, ft map[string]map[int64]bool, seen map[string]bool) (pred, error) {
	op := cd.Operator
	val := Fold(strings.TrimSpace(cd.Value))
	m := textMatch(op, val)
	switch cd.Condition {
	case "joinMode", "recursive", "noChildren", "includeParentsAndChildren", "deleted", "libraryID", "blockStart", "blockEnd", "retracted", "publications", "feed":
		return nil, nil
	case "quicksearch-titleCreatorYear", "quicksearch-fields", "quicksearch-everything", "quicksearch-titleCreatorYearNote":
		return quickPred(cd.Condition, cd.Value, ft), nil
	case "title":
		return negate(op, fieldPred(mappedFields("title"), m)), nil
	case "creator", "lastName", "firstName":
		return negate(op, func(it *citem) bool { return anyPart(it.creators, m) }), nil
	case "field", "anyField":
		return negate(op, func(it *citem) bool {
			return it.typ != "annotation" && it.typ != "note" && anyPart(it.all, m)
		}), nil
	case "tag":
		return negate(op, func(it *citem) bool {
			for _, t := range it.tags {
				if m(t) {
					return true
				}
			}
			return false
		}), nil
	case "note":
		return negate(op, func(it *citem) bool { return it.typ == "note" && m(it.note) }), nil
	case "childNote":
		return negate(op, func(it *citem) bool {
			for _, k := range it.kids {
				if ki := c.byID[k]; ki != nil && ki.typ == "note" && m(ki.note) {
					return true
				}
			}
			return false
		}), nil
	case "annotationText":
		return negate(op, func(it *citem) bool { return it.typ == "annotation" && m(it.annText) }), nil
	case "annotationComment":
		return negate(op, func(it *citem) bool { return it.typ == "annotation" && m(it.annComment) }), nil
	case "fulltextContent", "fulltextWord":
		set := ft["c:"+cd.Value]
		return negate(op, func(it *citem) bool { return set[it.id] }), nil
	case "fileTypeID":
		want := strings.TrimSpace(cd.Value)
		return negate(op, func(it *citem) bool { return it.typ == "attachment" && FileTypeID(it.ctype) == want }), nil
	case "itemType", "itemTypeID":
		return negate(op, func(it *citem) bool { return Fold(it.typ) == val }), nil
	case "year":
		return negate(op, func(it *citem) bool { return it.year != "" && m(it.year) }), nil
	case "collection", "collectionID":
		key := cd.Value
		if i := strings.LastIndexByte(key, '_'); i >= 0 {
			key = key[i+1:]
		}
		id, ok := c.collByKey[key]
		if !ok {
			if n, err := strconv.ParseInt(key, 10, 64); err == nil {
				id, ok = n, true
			}
		}
		set := map[int64]bool{}
		if ok {
			set[id] = true
			if p.recursive {
				for changed := true; changed; {
					changed = false
					for cid, par := range c.collParent {
						if set[par] && !set[cid] {
							set[cid], changed = true, true
						}
					}
				}
			}
		}
		return negate(op, func(it *citem) bool {
			for _, x := range it.colls {
				if set[x] {
					return true
				}
			}
			return false
		}), nil
	case "savedSearch":
		key := cd.Value
		if i := strings.LastIndexByte(key, '_'); i >= 0 {
			key = key[i+1:]
		}
		set := map[int64]bool{}
		if !seen[key] {
			seen[key] = true
			if ss, err := s.SavedSearchByKey(key); err == nil && ss != nil {
				res, err := s.find(ss.Conditions, FindOptions{}, seen)
				if err != nil {
					return nil, err
				}
				set = res.Match
			}
		}
		return negate(op, func(it *citem) bool { return set[it.id] }), nil
	case "dateAdded", "dateModified", "date", "accessDate":
		return dateCond(cd.Condition, op, strings.TrimSpace(cd.Value)), nil
	case "unfiled":
		if !flagOn(cd) {
			return nil, nil
		}
		return func(it *citem) bool { return it.parent == 0 && len(it.colls) == 0 }, nil
	}
	if strings.HasPrefix(cd.Condition, "num") {
		return nil, nil
	}
	return negate(op, fieldPred(mappedFields(cd.Condition), m)), nil
}

func quickPred(cond, q string, ft map[string]map[int64]bool) pred {
	type wordPred struct {
		m    func(string) bool
		word string
		ft   map[int64]bool
	}
	var words []wordPred
	for _, w := range SplitWords(q) {
		raw := strings.TrimPrefix(w, `"`)
		f := Fold(raw)
		wp := wordPred{m: func(s string) bool { return strings.Contains(s, f) }, word: f}
		if cond == "quicksearch-everything" {
			wp.ft = ft["q:"+w]
		}
		words = append(words, wp)
	}
	tcy := mappedFields("title")
	tcy = append(tcy, mappedFields("publicationTitle")...)
	tcy = append(tcy, "shortTitle", "court")
	return func(it *citem) bool {
		for _, w := range words {
			if !quickWord(cond, it, w.m, tcy) && !w.ft[it.id] {
				return false
			}
		}
		return true
	}
}

func quickWord(cond string, it *citem, m func(string) bool, tcy []string) bool {
	switch it.typ {
	case "annotation":
		return cond == "quicksearch-everything" && (m(it.annText) || m(it.annComment))
	case "note":
		if cond == "quicksearch-titleCreatorYear" {
			return false
		}
		if m(it.note) {
			return true
		}
	}
	if anyPart(it.creators, m) {
		return true
	}
	if cond == "quicksearch-titleCreatorYear" || cond == "quicksearch-titleCreatorYearNote" {
		if it.year != "" && m(it.year) {
			return true
		}
		for _, n := range tcy {
			if v, ok := it.fields[n]; ok && m(v) {
				return true
			}
		}
		return cond == "quicksearch-titleCreatorYearNote" && it.typ == "note" && m(it.note)
	}
	if anyPart(it.all, m) {
		return true
	}
	for _, t := range it.tags {
		if m(t) {
			return true
		}
	}
	return false
}

func dateCond(name, op, val string) pred {
	get := func(it *citem) string {
		switch name {
		case "dateAdded":
			return it.added
		case "dateModified":
			return it.modified
		case "date":
			return it.date
		}
		return sqlDatePart(it.fields[name])
	}
	if op == "isInTheLast" {
		n, unit := 0, "days"
		fmt.Sscanf(val, "%d %s", &n, &unit)
		now := time.Now().UTC()
		var since time.Time
		switch {
		case strings.HasPrefix(unit, "month"):
			since = now.AddDate(0, -n, 0)
		case strings.HasPrefix(unit, "year"):
			since = now.AddDate(-n, 0, 0)
		default:
			since = now.AddDate(0, 0, -n)
		}
		lim := since.Format("2006-01-02 15:04:05")
		if name == "date" {
			lim = lim[:10]
		}
		return func(it *citem) bool {
			v := get(it)
			return v != "" && v >= lim
		}
	}
	d := parseDateValue(val)
	pr := func(it *citem) bool {
		v := get(it)
		if v == "" || d == "" {
			return false
		}
		if len(v) > 10 {
			v = v[:10]
		}
		switch op {
		case "isBefore":
			return v < d
		case "isAfter":
			return v > d && !strings.HasPrefix(v, strings.TrimSuffix(strings.TrimSuffix(d, "-00"), "-00"))
		}
		return strings.HasPrefix(v, strings.TrimSuffix(strings.TrimSuffix(d, "-00"), "-00"))
	}
	if op == "isNot" {
		return func(it *citem) bool { return !pr(it) }
	}
	return pr
}

func parseDateValue(v string) string {
	v = strings.TrimSpace(strings.ReplaceAll(v, "/", "-"))
	switch strings.ToLower(v) {
	case "today", "今天":
		return time.Now().Format("2006-01-02")
	case "yesterday", "昨天":
		return time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	}
	parts := strings.Split(v, "-")
	if len(parts) == 0 || len(parts[0]) != 4 {
		return ""
	}
	out := parts[0]
	for i := 1; i < 3; i++ {
		p := "00"
		if i < len(parts) {
			if n, err := strconv.Atoi(parts[i]); err == nil {
				p = fmt.Sprintf("%02d", n)
			}
		}
		out += "-" + p
	}
	return out
}
