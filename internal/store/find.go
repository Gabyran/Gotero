package store

import (
	"encoding/json"
	"fmt"
	"runtime"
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

const corpusIdleTTL = 45 * time.Second

type finder struct {
	mu      sync.Mutex
	gen     int64
	c       *corpus
	evict   *time.Timer
	ftMu    sync.Mutex
	ftReady bool
}

type cfield struct {
	name     string
	off, end uint32
}

type citem struct {
	id, parent      int64
	topID           int64
	topDeleted      bool
	topIsAnnotation bool
	key             string
	typ             string
	deleted         bool
	added           string
	modified        string
	date            string
	year            string
	fields          []cfield
	all             string
	tcy             string
	creators        string
	tags            []string
	tagsJoined      string
	note            string
	annText         string
	annComment      string
	ctype           string
	colls           []int64
	kids            []int64
	annKids         []int64
}

func (it *citem) field(name string) (string, bool) {
	for i := range it.fields {
		if it.fields[i].name == name {
			return it.all[it.fields[i].off:it.fields[i].end], true
		}
	}
	return "", false
}

type corpus struct {
	items      []*citem
	byID       map[int64]*citem
	collByKey  map[string]int64
	collKey    map[int64]string
	collName   map[int64]string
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

func (s *Store) HasWarmCorpus() bool {
	if s == nil {
		return false
	}
	f := &s.fnd
	f.mu.Lock()
	ok := f.c != nil && f.gen == s.dataGen.Load()
	f.mu.Unlock()
	return ok
}

func (s *Store) corpus() (*corpus, error) {
	f := &s.fnd
	f.mu.Lock()
	defer f.mu.Unlock()
	g := s.dataGen.Load()
	if f.c != nil && f.gen == g {
		s.touchCorpusLocked()
		return f.c, nil
	}
	c, err := s.buildCorpus()
	if err != nil {
		return nil, err
	}
	f.c, f.gen = c, g
	s.touchCorpusLocked()
	return c, nil
}

func (s *Store) touchCorpusLocked() {
	f := &s.fnd
	if f.evict != nil {
		f.evict.Reset(corpusIdleTTL)
		return
	}
	f.evict = time.AfterFunc(corpusIdleTTL, func() {
		s.ReleaseSearchCache()
		s.ShrinkMemory()
	})
}

func (s *Store) ReleaseSearchCache() {
	f := &s.fnd
	f.mu.Lock()
	if f.evict != nil {
		f.evict.Stop()
		f.evict = nil
	}
	f.c = nil
	f.mu.Unlock()
}

func (s *Store) WarmFind() {
	s.EnsureFulltextIndex()
	s.ShrinkMemory()
	debug.FreeOSMemory()
}

var tcyFieldSetOnce sync.Once
var tcyFieldSet map[string]bool

func isTCYField(name string) bool {
	tcyFieldSetOnce.Do(func() {
		tcyFieldSet = map[string]bool{"shortTitle": true, "court": true}
		for _, n := range mappedFields("title") {
			tcyFieldSet[n] = true
		}
		for _, n := range mappedFields("publicationTitle") {
			tcyFieldSet[n] = true
		}
	})
	return tcyFieldSet[name]
}

func (s *Store) buildCorpus() (*corpus, error) {
	c := &corpus{
		byID:       map[int64]*citem{},
		collByKey:  map[string]int64{},
		collKey:    map[int64]string{},
		collName:   map[int64]string{},
		collParent: map[int64]int64{},
	}
	intern := map[string]string{}
	internStr := func(v string) string {
		if existing, ok := intern[v]; ok {
			return existing
		}
		intern[v] = v
		return v
	}

	ir, err := s.Query(`SELECT id, key, parent, type, deleted, added, modified FROM items ORDER BY id`)
	if err != nil {
		return nil, err
	}
	c.items = make([]*citem, 0, ir.Len())
	c.byID = make(map[int64]*citem, ir.Len())
	for ir.Next() {
		id := ir.Int("id")
		it := &citem{
			id:       id,
			key:      Fold(ir.Str("key")),
			parent:   ir.Int("parent"),
			typ:      internStr(ir.Str("type")),
			deleted:  ir.Int("deleted") != 0,
			added:    ir.Str("added"),
			modified: ir.Str("modified"),
		}
		c.items = append(c.items, it)
		c.byID[id] = it
	}
	for _, it := range c.items {
		if p, ok := c.byID[it.parent]; ok {
			if it.typ == "annotation" {
				p.annKids = append(p.annKids, it.id)
			} else {
				p.kids = append(p.kids, it.id)
			}
		}
	}
	for _, it := range c.items {
		top := c.top(it.id)
		if top != nil {
			it.topID = top.id
			it.topDeleted = top.deleted
			it.topIsAnnotation = top.typ == "annotation"
		}
	}

	type foldedField struct{ name, val string }
	flushFields := func(it *citem, list []foldedField) {
		if it == nil || len(list) == 0 {
			return
		}
		n := len(list) - 1
		for _, f := range list {
			n += len(f.val)
		}
		var b strings.Builder
		b.Grow(n)
		fields := make([]cfield, len(list))
		off := uint32(0)
		for i, f := range list {
			if i > 0 {
				b.WriteByte(0)
				off++
			}
			b.WriteString(f.val)
			end := off + uint32(len(f.val))
			fields[i] = cfield{name: f.name, off: off, end: end}
			off = end
		}
		it.all = b.String()
		it.fields = fields
	}

	const fieldChunk = 2000
	for start := 0; start < len(c.items); start += fieldChunk {
		end := min(start+fieldChunk, len(c.items))
		lo := c.items[start].id
		hi := c.items[end-1].id
		fr, err := s.Query(`SELECT item, name, CASE WHEN val_fold<>'' THEN val_fold ELSE val END AS vf, CASE WHEN val_fold='' AND val<>'' THEN 1 ELSE 0 END AS nf FROM fields WHERE item >= ? AND item <= ? ORDER BY item`, lo, hi)
		if err != nil {
			return nil, err
		}
		var cur *citem
		var list []foldedField
		for fr.Next() {
			id := fr.Int("item")
			it := c.byID[id]
			if it == nil {
				continue
			}
			if cur != it {
				flushFields(cur, list)
				cur = it
				list = list[:0]
			}
			name, vf := internStr(fr.Str("name")), fr.Str("vf")
			if fr.Int("nf") != 0 {
				vf = Fold(vf)
			}
			if name == "date" || (it.date == "" && (name == "issueDate" || name == "dateDecided" || name == "dateEnacted")) {
				d := sqlDatePart(vf)
				if d != "" {
					it.date = d
					if len(d) >= 4 && d[:4] != "0000" {
						it.year = d[:4]
					}
				}
			}
			list = append(list, foldedField{name, vf})
		}
		flushFields(cur, list)
	}

	cr, err := s.Query(`SELECT item, first, last, first_fold, last_fold FROM creators ORDER BY item, ord`)
	if err != nil {
		return nil, err
	}
	var cCur *citem
	var cBuf strings.Builder
	flushCreators := func() {
		if cCur != nil && cBuf.Len() > 0 {
			cCur.creators = cBuf.String()
		}
		cBuf.Reset()
	}
	for cr.Next() {
		it := c.byID[cr.Int("item")]
		if it == nil {
			continue
		}
		if cCur != it {
			flushCreators()
			cCur = it
		}
		ff := strings.TrimSpace(cr.Str("first_fold"))
		lf := strings.TrimSpace(cr.Str("last_fold"))
		if ff == "" {
			if raw := strings.TrimSpace(cr.Str("first")); raw != "" {
				ff = Fold(raw)
			}
		}
		if lf == "" {
			if raw := strings.TrimSpace(cr.Str("last")); raw != "" {
				lf = Fold(raw)
			}
		}
		if ff == "" && lf == "" {
			continue
		}
		appendPart := func(p string) {
			if p == "" {
				return
			}
			if cBuf.Len() > 0 {
				cBuf.WriteByte(0)
			}
			cBuf.WriteString(p)
		}
		if ff != "" && lf != "" {
			appendPart(ff + " " + lf)
			appendPart(lf + " " + ff)
			appendPart(lf + ", " + ff)
			appendPart(lf)
			if ff != lf {
				appendPart(ff)
			}
		} else if lf != "" {
			appendPart(lf)
		} else {
			appendPart(ff)
		}
	}
	flushCreators()

	tr, err := s.Query(`SELECT item, name FROM tags`)
	if err != nil {
		return nil, err
	}
	for tr.Next() {
		if it := c.byID[tr.Int("item")]; it != nil {
			it.tags = append(it.tags, internStr(Fold(tr.Str("name"))))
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
			it.ctype = internStr(strings.ToLower(atr.Str("content_type")))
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

	clr, err := s.Query(`SELECT id, key, name, parent FROM collections`)
	if err != nil {
		return nil, err
	}
	for clr.Next() {
		id := clr.Int("id")
		key := clr.Str("key")
		c.collByKey[key] = id
		c.collKey[id] = key
		c.collName[id] = Fold(clr.Str("name"))
		c.collParent[id] = clr.Int("parent")
	}

	var tb strings.Builder
	for _, it := range c.items {
		if len(it.tags) == 1 {
			it.tagsJoined = it.tags[0]
		} else if len(it.tags) > 1 {
			it.tagsJoined = strings.Join(it.tags, "\x00")
		}
		tb.Reset()
		if it.creators != "" {
			tb.WriteString(it.creators)
		}
		if it.year != "" {
			if tb.Len() > 0 {
				tb.WriteByte(0)
			}
			tb.WriteString(it.year)
		}
		for i := range it.fields {
			f := it.fields[i]
			if isTCYField(f.name) {
				v := it.all[f.off:f.end]
				if v != "" {
					if tb.Len() > 0 {
						tb.WriteByte(0)
					}
					tb.WriteString(v)
				}
			}
		}
		it.tcy = tb.String()
	}

	return c, nil
}

func sqlDatePart(v string) string {
	v = strings.TrimSpace(v)
	v = strings.Trim(v, "[]?")
	head, _, _ := strings.Cut(strings.TrimSpace(v), " ")
	head, _, _ = strings.Cut(head, "T")
	if len(head) == 10 && head[4] == '-' && head[7] == '-' {
		return head
	}
	if d := parseDateValue(head); d != "" {
		return d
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
		pr, err := s.condPred(c, cd, &p, opts, ft, seen)
		if err != nil {
			return nil, err
		}
		if pr != nil {
			p.preds = append(p.preds, pr)
		}
	}
	res := &Result{Match: map[int64]bool{}}
	tops := map[int64]bool{}
	if len(c.items) >= 2048 {
		workers := runtime.GOMAXPROCS(0)
		if workers > 8 {
			workers = 8
		}
		if workers > 1 {
			chunk := (len(c.items) + workers - 1) / workers
			type hitPair struct {
				id       int64
				topID    int64
				topIsAnn bool
			}
			perW := make([][]hitPair, workers)
			var wg sync.WaitGroup
			for w := 0; w < workers; w++ {
				lo := w * chunk
				if lo >= len(c.items) {
					break
				}
				hi := lo + chunk
				if hi > len(c.items) {
					hi = len(c.items)
				}
				wg.Add(1)
				go func(w, lo, hi int) {
					defer wg.Done()
					var local []hitPair
					for _, it := range c.items[lo:hi] {
						if p.noKids && it.parent != 0 {
							continue
						}
						if it.topID == 0 {
							continue
						}
						if !opts.Deleted && (it.deleted || it.topDeleted) {
							continue
						}
						if !p.eval(it) {
							continue
						}
						id := it.id
						if it.typ == "annotation" {
							id = it.parent
						}
						local = append(local, hitPair{id: id, topID: it.topID, topIsAnn: it.topIsAnnotation})
					}
					perW[w] = local
				}(w, lo, hi)
			}
			wg.Wait()
			for _, local := range perW {
				for _, h := range local {
					res.Match[h.id] = true
					if !p.withKin && !h.topIsAnn {
						tops[h.topID] = true
					}
				}
			}
		} else {
			for _, it := range c.items {
				if p.noKids && it.parent != 0 {
					continue
				}
				if it.topID == 0 {
					continue
				}
				if !opts.Deleted && (it.deleted || it.topDeleted) {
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
				if !p.withKin && !it.topIsAnnotation {
					tops[it.topID] = true
				}
			}
		}
	} else {
		for _, it := range c.items {
			if p.noKids && it.parent != 0 {
				continue
			}
			if it.topID == 0 {
				continue
			}
			if !opts.Deleted && (it.deleted || it.topDeleted) {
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
			if !p.withKin && !it.topIsAnnotation {
				tops[it.topID] = true
			}
		}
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
		for id := range res.Match {
			if it := c.byID[id]; it != nil && it.topID != 0 && !it.topIsAnnotation {
				tops[it.topID] = true
			}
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
	case "isLessThan", "isGreaterThan", "<", ">", "<=", ">=":
		n, err := strconv.ParseFloat(val, 64)
		return func(s string) bool {
			m, e := strconv.ParseFloat(strings.TrimSpace(s), 64)
			if err != nil || e != nil {
				return false
			}
			switch op {
			case "isLessThan", "<":
				return m < n
			case "<=":
				return m <= n
			case ">=":
				return m >= n
			default:
				return m > n
			}
		}
	}
	return func(s string) bool { return strings.Contains(s, val) }
}

func anyPart(joined string, m func(string) bool) bool {
	if joined == "" {
		return false
	}
	for {
		part, rest, found := strings.Cut(joined, "\x00")
		if m(part) {
			return true
		}
		if !found {
			return false
		}
		joined = rest
	}
}

func fieldPred(names []string, m func(string) bool) pred {
	return func(it *citem) bool {
		if it.typ == "annotation" || it.typ == "note" {
			return false
		}
		for _, n := range names {
			if v, ok := it.field(n); ok && m(v) {
				return true
			}
		}
		return false
	}
}

func (s *Store) condPred(c *corpus, cd Condition, p *plan, opts FindOptions, ft map[string]map[int64]bool, seen map[string]bool) (pred, error) {
	op := cd.Operator
	val := Fold(strings.TrimSpace(cd.Value))
	m := textMatch(op, val)
	switch cd.Condition {
	case "joinMode", "recursive", "noChildren", "includeParentsAndChildren", "deleted", "libraryID", "blockStart", "blockEnd", "retracted", "publications", "feed":
		return nil, nil
	case "quicksearch-titleCreatorYear", "quicksearch-fields", "quicksearch-everything", "quicksearch-titleCreatorYearNote":
		if parsed := ParseQuickSearch(cd.Value); parsed.HasSyntax && parsed.Root != nil {
			return s.syntaxPred(c, cd.Condition, parsed.Root, opts, ft)
		}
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
	case "unfiled":
		if !flagOn(cd) {
			return nil, nil
		}
		return func(it *citem) bool { return it.parent == 0 && len(it.colls) == 0 }, nil
	}
	if IsDateField(cd.Condition) {
		return dateCond(cd.Condition, op, strings.TrimSpace(cd.Value)), nil
	}
	if strings.HasPrefix(cd.Condition, "num") {
		return nil, nil
	}
	return negate(op, fieldPred(mappedFields(cd.Condition), m)), nil
}

func isItemKey(w string) bool {
	if len(w) != 8 {
		return false
	}
	for i := 0; i < 8; i++ {
		c := w[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) {
			return false
		}
	}
	return true
}

func quickPred(cond, q string, ft map[string]map[int64]bool) pred {
	type wordPred struct {
		word     string
		isKey    bool
		hasNull  bool
		ft       map[int64]bool
	}
	var words []wordPred
	for _, w := range SplitWords(q) {
		raw := strings.TrimPrefix(w, `"`)
		f := Fold(raw)
		wp := wordPred{
			word:    f,
			isKey:   !strings.HasPrefix(w, `"`) && isItemKey(raw),
			hasNull: strings.IndexByte(f, 0) >= 0,
		}
		if cond == "quicksearch-everything" {
			wp.ft = ft["q:"+w]
		}
		words = append(words, wp)
	}
	if cond == "quicksearch-titleCreatorYear" {
		return func(it *citem) bool {
			if it.typ == "annotation" || it.typ == "note" {
				for _, w := range words {
					if !(w.isKey && it.key != "" && it.key == w.word) {
						return false
					}
				}
				return true
			}
			for _, w := range words {
				if w.isKey && it.key != "" && it.key == w.word {
					continue
				}
				if w.hasNull {
					if !anyPart(it.tcy, func(s string) bool { return strings.Contains(s, w.word) }) {
						return false
					}
				} else if !strings.Contains(it.tcy, w.word) {
					return false
				}
			}
			return true
		}
	}
	return func(it *citem) bool {
		for _, w := range words {
			if !quickWordFast(cond, it, w.word, w.isKey, w.hasNull) && !w.ft[it.id] {
				return false
			}
		}
		return true
	}
}

func quickContains(joined, word string, hasNull bool) bool {
	if joined == "" {
		return false
	}
	if !hasNull {
		return strings.Contains(joined, word)
	}
	return anyPart(joined, func(s string) bool { return strings.Contains(s, word) })
}

func quickWord(cond string, it *citem, word string, isKey bool, _ func(string) bool, _ []string) bool {
	return quickWordFast(cond, it, word, isKey, strings.IndexByte(word, 0) >= 0)
}

func quickWordFast(cond string, it *citem, word string, isKey, hasNull bool) bool {
	if isKey && it.key != "" && it.key == word {
		return true
	}
	switch it.typ {
	case "annotation":
		return cond == "quicksearch-everything" && (strings.Contains(it.annText, word) || strings.Contains(it.annComment, word))
	case "note":
		if cond == "quicksearch-titleCreatorYear" {
			return false
		}
		if strings.Contains(it.note, word) {
			return true
		}
	}
	if cond == "quicksearch-titleCreatorYear" || cond == "quicksearch-titleCreatorYearNote" {
		if quickContains(it.tcy, word, hasNull) {
			return true
		}
		return cond == "quicksearch-titleCreatorYearNote" && it.typ == "note" && strings.Contains(it.note, word)
	}
	if quickContains(it.creators, word, hasNull) {
		return true
	}
	if quickContains(it.all, word, hasNull) {
		return true
	}
	return quickContains(it.tagsJoined, word, hasNull)
}

func extraDateAliases(name string) []string {
	switch name {
	case "originalDate":
		return []string{"original date", "original-date", "originaldate"}
	case "priorityDate":
		return []string{"priority date", "priority-date", "prioritydate", "original date", "original-date"}
	case "filingDate":
		return []string{"filing date", "filing-date", "filingdate", "submitted"}
	case "issueDate":
		return []string{"issue date", "issue-date", "issuedate", "issued"}
	case "accessDate":
		return []string{"access date", "access-date", "accessdate", "accessed"}
	case "dateDecided":
		return []string{"date decided", "date-decided", "datedecided"}
	case "dateEnacted":
		return []string{"date enacted", "date-enacted", "dateenacted"}
	case "eventDate":
		return []string{"event date", "event-date", "eventdate"}
	case "date":
		return []string{"issued", "date"}
	}
	return nil
}

func extraKeyLookup(it *citem, keys ...string) string {
	if len(keys) == 0 {
		return ""
	}
	extra, ok := it.field("extra")
	if !ok || extra == "" {
		return ""
	}
	for _, line := range strings.Split(extra, "\n") {
		k, v, hasColon := strings.Cut(line, ":")
		if !hasColon {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		normKey := strings.Join(strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(k)), " ")
		for _, want := range keys {
			normWant := strings.Join(strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(want)), " ")
			if k == want || normKey == normWant {
				return v
			}
		}
	}
	return ""
}

func itemDateValue(it *citem, name string) string {
	switch name {
	case "dateAdded":
		return it.added
	case "dateModified":
		return it.modified
	case "date":
		if it.date != "" {
			return it.date
		}
		for _, fn := range mappedFields("date") {
			if v, ok := it.field(fn); ok && v != "" {
				if d := sqlDatePart(v); d != "" {
					return d
				}
			}
		}
	default:
		if v, ok := it.field(name); ok && v != "" {
			if d := sqlDatePart(v); d != "" {
				return d
			}
		}
	}
	if ev := extraKeyLookup(it, extraDateAliases(name)...); ev != "" {
		return sqlDatePart(ev)
	}
	return ""
}

func datePartPrefix(d string) string {
	return strings.TrimSuffix(strings.TrimSuffix(d, "-00"), "-00")
}

func datePartBefore(v, d string) bool {
	return v < d
}

func datePartAfter(v, d string) bool {
	return v > d && !strings.HasPrefix(v, datePartPrefix(d))
}

func dateCond(name, op, val string) pred {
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
		limFull := since.Format("2006-01-02 15:04:05")
		limDay := limFull[:10]
		return func(it *citem) bool {
			v := itemDateValue(it, name)
			if v == "" {
				return false
			}
			if len(v) <= 10 {
				return v >= limDay
			}
			return v >= limFull
		}
	}
	d := parseDateValue(val)
	pr := func(it *citem) bool {
		v := itemDateValue(it, name)
		if v == "" || d == "" {
			return false
		}
		if len(v) > 10 {
			v = v[:10]
		}
		switch op {
		case "isBefore":
			return datePartBefore(v, d)
		case "isAfter":
			return datePartAfter(v, d)
		}
		return strings.HasPrefix(v, datePartPrefix(d))
	}
	if op == "isNot" {
		return func(it *citem) bool {
			if (it.typ == "note" || it.typ == "annotation") && name != "dateAdded" && name != "dateModified" {
				return false
			}
			return !pr(it)
		}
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
	if len(parts) == 0 || len(parts) > 3 || len(parts[0]) != 4 {
		return ""
	}
	if yr, err := strconv.Atoi(parts[0]); err != nil || yr < 1 || yr > 9999 {
		return ""
	}
	out := parts[0]
	for i := 1; i < 3; i++ {
		p := "00"
		if i < len(parts) {
			n, err := strconv.Atoi(parts[i])
			if err != nil || n < 0 || n > 31 {
				return ""
			}
			p = fmt.Sprintf("%02d", n)
		}
		out += "-" + p
	}
	return out
}
