package store

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"gotero/internal/zschema"
)

type SyntaxTokenKind string

const (
	TokenCondition SyntaxTokenKind = "condition"
	TokenOperator  SyntaxTokenKind = "operator"
	TokenParen     SyntaxTokenKind = "paren"
	TokenText      SyntaxTokenKind = "text"
)

type SyntaxToken struct {
	Kind     SyntaxTokenKind
	Start    int
	End      int
	Raw      string
	Field    string
	Operator string
	Value    string
	ValueEnd string
	Negated  bool
	Valid    bool
}

type SearchExprKind string

const (
	ExprAnd       SearchExprKind = "and"
	ExprOr        SearchExprKind = "or"
	ExprNot       SearchExprKind = "not"
	ExprCondition SearchExprKind = "condition"
	ExprText      SearchExprKind = "text"
)

type SearchExpr struct {
	Kind     SearchExprKind
	Field    string
	Operator string
	Value    string
	ValueEnd string
	Negated  bool
	Children []*SearchExpr
	Start    int
	End      int
}

type ParsedQuickSearch struct {
	Raw        string
	HasSyntax  bool
	Tokens     []SyntaxToken
	Conditions []SyntaxToken
	Root       *SearchExpr
}

type rawLexKind int

const (
	lexWord rawLexKind = iota
	lexParen
	lexCmpOp
)

type rawLexToken struct {
	kind        rawLexKind
	start, end  int
	raw         string
	value       string
	quoted      bool
	hasColon    bool
	negPrefix   bool
	prefix      string
	colonVal    string
	colonQuoted bool
}

type shortPrefixSpec struct {
	field string
	op    string
}

var shortPrefixMap = map[string]shortPrefixSpec{
	"by":              {field: "creator", op: "contains"},
	"author":          {field: "creator", op: "contains"},
	"creator":         {field: "creator", op: "contains"},
	"title":           {field: "title", op: "contains"},
	"tag":             {field: "tag", op: "is"},
	"tags":            {field: "numTags", op: "is"},
	"year":            {field: "year", op: "is"},
	"date":            {field: "date", op: "is"},
	"after":           {field: "date", op: "isAfter"},
	"before":          {field: "date", op: "isBefore"},
	"added":           {field: "dateAdded", op: "is"},
	"modified":        {field: "dateModified", op: "is"},
	"accessed":        {field: "accessDate", op: "is"},
	"type":            {field: "itemType", op: "is"},
	"journal":         {field: "publicationTitle", op: "contains"},
	"publication":     {field: "publicationTitle", op: "contains"},
	"venue":           {field: "publicationTitle", op: "contains"},
	"publisher":       {field: "publisher", op: "contains"},
	"place":           {field: "place", op: "contains"},
	"lang":            {field: "language", op: "contains"},
	"language":        {field: "language", op: "contains"},
	"doi":             {field: "DOI", op: "contains"},
	"isbn":            {field: "ISBN", op: "contains"},
	"issn":            {field: "ISSN", op: "contains"},
	"url":             {field: "url", op: "contains"},
	"abstract":        {field: "abstractNote", op: "contains"},
	"extra":           {field: "extra", op: "contains"},
	"collection":      {field: "collection", op: "contains"},
	"in":              {field: "collection", op: "contains"},
	"note":            {field: "note", op: "contains"},
	"notes":           {field: "numNotes", op: "is"},
	"annotation":      {field: "annotation", op: "contains"},
	"annotations":     {field: "numAnnotations", op: "is"},
	"attachments":     {field: "numAttachments", op: "is"},
	"volume":          {field: "volume", op: "is"},
	"issue":           {field: "issue", op: "is"},
	"pages":           {field: "pages", op: "contains"},
	"edition":         {field: "edition", op: "is"},
	"numpages":        {field: "numPages", op: "is"},
	"volumes":         {field: "numberOfVolumes", op: "is"},
	"numberofvolumes": {field: "numberOfVolumes", op: "is"},
	"seriesnumber":    {field: "seriesNumber", op: "is"},
	"number":          {field: "number", op: "is"},
	"has":             {field: "has", op: "is"},
	"is":              {field: "is", op: "is"},
	"key":             {field: "key", op: "is"},
}

var numericSyntaxFields = map[string]bool{
	"volume":          true,
	"issue":           true,
	"pages":           true,
	"numPages":        true,
	"numberOfVolumes": true,
	"edition":         true,
	"seriesNumber":    true,
	"number":          true,
	"section":         true,
	"partNumber":      true,
	"versionNumber":   true,
	"episodeNumber":   true,
	"session":         true,
}

var naturalSingleFields = map[string]string{
	"creator":          "creator",
	"author":           "creator",
	"editor":           "creator",
	"translator":       "creator",
	"title":            "title",
	"tag":              "tag",
	"year":             "year",
	"date":             "date",
	"added":            "dateAdded",
	"dateadded":        "dateAdded",
	"modified":         "dateModified",
	"datemodified":     "dateModified",
	"accessed":         "accessDate",
	"accessdate":       "accessDate",
	"originaldate":     "originalDate",
	"filingdate":       "filingDate",
	"issuedate":        "issueDate",
	"prioritydate":     "priorityDate",
	"datedecided":      "dateDecided",
	"dateenacted":      "dateEnacted",
	"type":             "itemType",
	"itemtype":         "itemType",
	"journal":          "publicationTitle",
	"publication":      "publicationTitle",
	"publicationtitle": "publicationTitle",
	"venue":            "publicationTitle",
	"publisher":        "publisher",
	"place":            "place",
	"language":         "language",
	"lang":             "language",
	"doi":              "DOI",
	"isbn":             "ISBN",
	"issn":             "ISSN",
	"url":              "url",
	"abstract":         "abstractNote",
	"abstractnote":     "abstractNote",
	"extra":            "extra",
	"note":             "note",
	"annotation":       "annotation",
	"collection":       "collection",
	"volume":           "volume",
	"volumes":          "numberOfVolumes",
	"numberofvolumes":  "numberOfVolumes",
	"issue":            "issue",
	"pages":            "pages",
	"numpages":         "numPages",
	"series":           "series",
	"seriesnumber":     "seriesNumber",
	"edition":          "edition",
	"number":           "number",
	"section":          "section",
	"partnumber":       "partNumber",
	"version":          "versionNumber",
	"versionnumber":    "versionNumber",
	"episode":          "episodeNumber",
	"episodenumber":    "episodeNumber",
	"session":          "session",
	"archive":          "archive",
	"key":              "key",
}

var naturalDoubleFields = map[string]string{
	"item type":          "itemType",
	"date added":         "dateAdded",
	"date modified":      "dateModified",
	"access date":        "accessDate",
	"original date":      "originalDate",
	"filing date":        "filingDate",
	"issue date":         "issueDate",
	"priority date":      "priorityDate",
	"date decided":       "dateDecided",
	"date enacted":       "dateEnacted",
	"publication title":  "publicationTitle",
	"short title":        "shortTitle",
	"call number":        "callNumber",
	"archive location":   "archiveLocation",
	"any field":          "anyField",
	"child note":         "childNote",
	"annotation text":    "annotationText",
	"annotation comment": "annotationComment",
	"fulltext content":   "fulltextContent",
	"attachment content": "fulltextContent",
	"file type":          "fileTypeID",
	"saved search":       "savedSearch",
	"tag count":          "numTags",
	"note count":         "numNotes",
	"attachment count":   "numAttachments",
	"annotation count":   "numAnnotations",
	"num pages":          "numPages",
	"page count":         "numPages",
	"series number":      "seriesNumber",
	"part number":        "partNumber",
	"version number":     "versionNumber",
	"episode number":     "episodeNumber",
}

var naturalTripleFields = map[string]string{
	"number of tags":        "numTags",
	"number of notes":       "numNotes",
	"number of attachments": "numAttachments",
	"number of annotations": "numAnnotations",
	"number of pages":       "numPages",
	"number of volumes":     "numberOfVolumes",
}

var validHasTargets = map[string]bool{
	"attachment":   true,
	"attachments":  true,
	"file":         true,
	"pdf":          true,
	"note":         true,
	"notes":        true,
	"annotation":   true,
	"annotations":  true,
	"tag":          true,
	"tags":         true,
	"doi":          true,
	"isbn":         true,
	"issn":         true,
	"url":          true,
	"abstract":     true,
	"extra":        true,
	"webpage":      true,
	"image":        true,
	"audio":        true,
	"video":        true,
	"document":     true,
	"presentation": true,
	"ebook":        true,
	"epub":         true,
}

var schemaMetaCache struct {
	once      sync.Once
	dateSet   map[string]bool
	typeNames []string
}

func ensureSchemaMeta() {
	schemaMetaCache.once.Do(func() {
		ds := map[string]bool{
			"dateAdded":    true,
			"dateModified": true,
			"date":         true,
			"accessDate":   true,
			"filingDate":   true,
			"issueDate":    true,
			"originalDate": true,
			"priorityDate": true,
			"dateDecided":  true,
			"dateEnacted":  true,
			"eventDate":    true,
		}
		var raw struct {
			Meta struct {
				Fields map[string]struct {
					Type string `json:"type"`
				} `json:"fields"`
			} `json:"meta"`
			CSL struct {
				Fields struct {
					Date map[string]any `json:"date"`
				} `json:"fields"`
			} `json:"csl"`
			ItemTypes []struct {
				ItemType string `json:"itemType"`
				Fields   []struct {
					Field     string `json:"field"`
					BaseField string `json:"baseField"`
				} `json:"fields"`
			} `json:"itemTypes"`
		}
		if json.Unmarshal(zschema.Raw(), &raw) == nil {
			for k, v := range raw.Meta.Fields {
				if v.Type == "date" {
					ds[k] = true
				}
			}
			for _, v := range raw.CSL.Fields.Date {
				switch x := v.(type) {
				case string:
					ds[x] = true
				case []any:
					for _, e := range x {
						if s, ok := e.(string); ok {
							ds[s] = true
						}
					}
				}
			}
			for _, it := range raw.ItemTypes {
				schemaMetaCache.typeNames = append(schemaMetaCache.typeNames, it.ItemType)
				for _, f := range it.Fields {
					if ds[f.BaseField] {
						ds[f.Field] = true
					}
				}
			}
		}
		schemaMetaCache.dateSet = ds
	})
}

func IsDateField(name string) bool {
	ensureSchemaMeta()
	return schemaMetaCache.dateSet[name]
}

func schemaTypeList() []string {
	ensureSchemaMeta()
	return schemaMetaCache.typeNames
}

func ParseQuickSearch(q string) ParsedQuickSearch {
	out := ParsedQuickSearch{Raw: q}
	if strings.TrimSpace(q) == "" {
		return out
	}
	runes := []rune(q)
	lexed := lexQuickSearch(runes)
	if len(lexed) == 0 {
		return out
	}
	p := &syntaxParser{runes: runes, lexed: lexed}
	root := p.parseOr()
	for _, c := range p.conditions {
		if c.Valid {
			out.HasSyntax = true
			break
		}
	}
	out.Tokens = p.tokens
	out.Conditions = p.conditions
	if out.HasSyntax {
		out.Root = root
	} else {
		filtered := out.Conditions[:0]
		for _, c := range out.Conditions {
			if !c.Valid {
				filtered = append(filtered, c)
			}
		}
		out.Conditions = filtered
	}
	return out
}

func lexQuickSearch(runes []rune) []rawLexToken {
	n := len(runes)
	var out []rawLexToken
	i := 0
	for i < n {
		if unicode.IsSpace(runes[i]) {
			i++
			continue
		}
		if runes[i] == '(' || runes[i] == ')' {
			s := string(runes[i])
			out = append(out, rawLexToken{kind: lexParen, start: i, end: i + 1, raw: s, value: s})
			i++
			continue
		}
		if cmp, w := scanCmpOp(runes, i); w > 0 {
			out = append(out, rawLexToken{kind: lexCmpOp, start: i, end: i + w, raw: cmp, value: cmp})
			i += w
			continue
		}
		if runes[i] == '"' {
			start := i
			i++
			var val strings.Builder
			for i < n {
				if runes[i] == '\\' && i+1 < n && runes[i+1] == '"' {
					val.WriteRune('"')
					i += 2
					continue
				}
				if runes[i] == '"' {
					i++
					break
				}
				val.WriteRune(runes[i])
				i++
			}
			out = append(out, rawLexToken{
				kind:   lexWord,
				start:  start,
				end:    i,
				raw:    string(runes[start:i]),
				value:  val.String(),
				quoted: true,
			})
			continue
		}
		tok, next := scanWordOrPrefix(runes, i)
		out = append(out, tok)
		i = next
	}
	return out
}

func scanCmpOp(runes []rune, i int) (string, int) {
	n := len(runes)
	if i+1 < n {
		two := string(runes[i : i+2])
		switch two {
		case ">=", "<=", "!=", "<>", "==":
			return two, 2
		}
	}
	switch runes[i] {
	case '>', '<', '=':
		return string(runes[i]), 1
	}
	return "", 0
}

func scanWordOrPrefix(runes []rune, start int) (rawLexToken, int) {
	n := len(runes)
	i := start
	colonIdx := -1
	for i < n {
		r := runes[i]
		if unicode.IsSpace(r) || r == '(' || r == ')' {
			break
		}
		if colonIdx < 0 {
			if _, w := scanCmpOp(runes, i); w > 0 {
				break
			}
			if r == ':' {
				colonIdx = i
				i++
				if i < n {
					if _, cw := scanCmpOp(runes, i); cw > 0 {
						i += cw
					}
				}
				if i < n && runes[i] == '"' {
					i++
					for i < n {
						if runes[i] == '\\' && i+1 < n && runes[i+1] == '"' {
							i += 2
							continue
						}
						if runes[i] == '"' {
							i++
							break
						}
						i++
					}
					break
				}
				continue
			}
		}
		i++
	}
	raw := string(runes[start:i])
	tok := rawLexToken{
		kind:  lexWord,
		start: start,
		end:   i,
		raw:   raw,
		value: raw,
	}
	if colonIdx > start {
		head := string(runes[start:colonIdx])
		neg := false
		if strings.HasPrefix(head, "-") && len(head) > 1 {
			neg = true
			head = head[1:]
		}
		if isIdentWord(head) {
			valRunes := runes[colonIdx+1 : i]
			cQuoted := false
			cVal := string(valRunes)
			if len(valRunes) >= 1 && valRunes[0] == '"' {
				cQuoted = true
				cVal = unquoteRunes(valRunes)
			}
			tok.hasColon = true
			tok.negPrefix = neg
			tok.prefix = head
			tok.colonVal = cVal
			tok.colonQuoted = cQuoted
		}
	}
	return tok, i
}

func isIdentWord(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

func unquoteRunes(rs []rune) string {
	if len(rs) == 0 || rs[0] != '"' {
		return string(rs)
	}
	var b strings.Builder
	for i := 1; i < len(rs); i++ {
		if rs[i] == '\\' && i+1 < len(rs) && rs[i+1] == '"' {
			b.WriteRune('"')
			i++
			continue
		}
		if rs[i] == '"' {
			break
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}

type syntaxParser struct {
	runes      []rune
	lexed      []rawLexToken
	pos        int
	tokens     []SyntaxToken
	conditions []SyntaxToken
}

func (p *syntaxParser) peek() (rawLexToken, bool) {
	if p.pos >= len(p.lexed) {
		return rawLexToken{}, false
	}
	return p.lexed[p.pos], true
}

func (p *syntaxParser) isPlainKeyword(idx int, kw string) bool {
	if idx < 0 || idx >= len(p.lexed) {
		return false
	}
	t := p.lexed[idx]
	return t.kind == lexWord && !t.quoted && !t.hasColon && strings.EqualFold(t.value, kw)
}

func (p *syntaxParser) parseOr() *SearchExpr {
	left := p.parseAnd()
	for p.isPlainKeyword(p.pos, "or") {
		orTok := p.lexed[p.pos]
		p.tokens = append(p.tokens, SyntaxToken{
			Kind:  TokenOperator,
			Start: orTok.start,
			End:   orTok.end,
			Raw:   orTok.raw,
			Value: "or",
			Valid: true,
		})
		p.pos++
		if p.pos >= len(p.lexed) {
			break
		}
		var right *SearchExpr
		if base := trailingDisjunctBase(left); base != nil && p.canInheritValueDisjunct(base) {
			vt := p.lexed[p.pos]
			p.pos++
			valid := validateConditionValue(base.Field, base.Operator, vt.value, "")
			ct := SyntaxToken{
				Kind:     TokenCondition,
				Start:    vt.start,
				End:      vt.end,
				Raw:      vt.raw,
				Field:    base.Field,
				Operator: base.Operator,
				Value:    vt.value,
				Valid:    valid,
			}
			p.tokens = append(p.tokens, ct)
			p.conditions = append(p.conditions, ct)
			right = &SearchExpr{
				Kind:     ExprCondition,
				Field:    base.Field,
				Operator: base.Operator,
				Value:    vt.value,
				Start:    vt.start,
				End:      vt.end,
			}
		} else {
			right = p.parseAnd()
		}
		left = combineExpr(ExprOr, left, right)
	}
	return left
}

func trailingDisjunctBase(e *SearchExpr) *SearchExpr {
	if e == nil {
		return nil
	}
	switch e.Kind {
	case ExprCondition:
		switch e.Operator {
		case "is", "contains", "beginsWith":
			return e
		}
	case ExprOr:
		if len(e.Children) > 0 {
			return trailingDisjunctBase(e.Children[len(e.Children)-1])
		}
	}
	return nil
}

func (p *syntaxParser) canInheritValueDisjunct(base *SearchExpr) bool {
	if p.pos >= len(p.lexed) {
		return false
	}
	vt := p.lexed[p.pos]
	if vt.kind != lexWord || vt.hasColon {
		return false
	}
	if !vt.quoted && (strings.EqualFold(vt.value, "not") || strings.EqualFold(vt.value, "and") || strings.EqualFold(vt.value, "or")) {
		return false
	}
	if _, _, ok := p.matchNaturalConditionAt(p.pos); ok {
		return false
	}
	if p.pos+1 < len(p.lexed) {
		nxt := p.lexed[p.pos+1]
		if nxt.kind == lexParen && nxt.value == ")" {
			return validateConditionValue(base.Field, base.Operator, vt.value, "")
		}
		if p.isPlainKeyword(p.pos+1, "or") || p.isPlainKeyword(p.pos+1, "and") {
			return validateConditionValue(base.Field, base.Operator, vt.value, "")
		}
		return false
	}
	return validateConditionValue(base.Field, base.Operator, vt.value, "")
}

func (p *syntaxParser) parseAnd() *SearchExpr {
	var left *SearchExpr
	for p.pos < len(p.lexed) {
		t := p.lexed[p.pos]
		if t.kind == lexParen && t.value == ")" {
			break
		}
		if p.isPlainKeyword(p.pos, "or") {
			break
		}
		if p.isPlainKeyword(p.pos, "and") {
			p.tokens = append(p.tokens, SyntaxToken{
				Kind:  TokenOperator,
				Start: t.start,
				End:   t.end,
				Raw:   t.raw,
				Value: "and",
				Valid: true,
			})
			p.pos++
			if p.pos >= len(p.lexed) || (p.lexed[p.pos].kind == lexParen && p.lexed[p.pos].value == ")") {
				break
			}
		}
		right := p.parseUnary()
		left = combineExpr(ExprAnd, left, right)
	}
	return left
}

func (p *syntaxParser) parseUnary() *SearchExpr {
	if p.isPlainKeyword(p.pos, "not") && p.pos+1 < len(p.lexed) {
		nt := p.lexed[p.pos]
		p.tokens = append(p.tokens, SyntaxToken{
			Kind:  TokenOperator,
			Start: nt.start,
			End:   nt.end,
			Raw:   nt.raw,
			Value: "not",
			Valid: true,
		})
		p.pos++
		sub := p.parseUnary()
		if sub == nil {
			return nil
		}
		return &SearchExpr{
			Kind:     ExprNot,
			Children: []*SearchExpr{sub},
			Start:    nt.start,
			End:      sub.End,
		}
	}
	return p.parsePrimary()
}

func (p *syntaxParser) parsePrimary() *SearchExpr {
	t, ok := p.peek()
	if !ok {
		return nil
	}
	if t.kind == lexParen && t.value == "(" {
		p.tokens = append(p.tokens, SyntaxToken{
			Kind:  TokenParen,
			Start: t.start,
			End:   t.end,
			Raw:   t.raw,
			Value: "(",
			Valid: true,
		})
		p.pos++
		inner := p.parseOr()
		if cl, ok := p.peek(); ok && cl.kind == lexParen && cl.value == ")" {
			p.tokens = append(p.tokens, SyntaxToken{
				Kind:  TokenParen,
				Start: cl.start,
				End:   cl.end,
				Raw:   cl.raw,
				Value: ")",
				Valid: true,
			})
			p.pos++
		}
		return inner
	}
	if ct, nextPos, ok := p.matchNaturalConditionAt(p.pos); ok {
		p.tokens = append(p.tokens, ct)
		p.conditions = append(p.conditions, ct)
		p.pos = nextPos
		if !ct.Valid {
			return nil
		}
		return &SearchExpr{
			Kind:     ExprCondition,
			Field:    ct.Field,
			Operator: ct.Operator,
			Value:    ct.Value,
			ValueEnd: ct.ValueEnd,
			Start:    ct.Start,
			End:      ct.End,
		}
	}
	if t.hasColon {
		if ct, ok := parseShortPrefixToken(t); ok {
			p.tokens = append(p.tokens, ct)
			p.conditions = append(p.conditions, ct)
			p.pos++
			if !ct.Valid {
				return nil
			}
			expr := &SearchExpr{
				Kind:     ExprCondition,
				Field:    ct.Field,
				Operator: ct.Operator,
				Value:    ct.Value,
				ValueEnd: ct.ValueEnd,
				Start:    ct.Start,
				End:      ct.End,
			}
			if ct.Negated {
				return &SearchExpr{
					Kind:     ExprNot,
					Children: []*SearchExpr{expr},
					Start:    ct.Start,
					End:      ct.End,
				}
			}
			return expr
		}
	}
	p.tokens = append(p.tokens, SyntaxToken{
		Kind:  TokenText,
		Start: t.start,
		End:   t.end,
		Raw:   t.raw,
		Value: t.value,
		Valid: true,
	})
	p.pos++
	return &SearchExpr{
		Kind:  ExprText,
		Value: t.value,
		Start: t.start,
		End:   t.end,
	}
}

func combineExpr(kind SearchExprKind, a, b *SearchExpr) *SearchExpr {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.Kind == kind {
		a.Children = append(a.Children, b)
		a.End = b.End
		return a
	}
	return &SearchExpr{
		Kind:     kind,
		Children: []*SearchExpr{a, b},
		Start:    a.Start,
		End:      b.End,
	}
}

func parseShortPrefixToken(t rawLexToken) (SyntaxToken, bool) {
	spec, ok := shortPrefixMap[strings.ToLower(t.prefix)]
	if !ok {
		return SyntaxToken{}, false
	}
	ct := SyntaxToken{
		Kind:     TokenCondition,
		Start:    t.start,
		End:      t.end,
		Raw:      t.raw,
		Field:    spec.field,
		Operator: spec.op,
		Value:    t.colonVal,
		Negated:  t.negPrefix,
	}
	if strings.TrimSpace(t.colonVal) == "" {
		ct.Valid = false
		return ct, true
	}
	val := strings.TrimSpace(t.colonVal)
	switch spec.field {
	case "year":
		if op, v1, v2, ok := parseYearShortValue(val); ok {
			ct.Operator, ct.Value, ct.ValueEnd, ct.Valid = op, v1, v2, true
		}
		return ct, true
	case "date", "dateAdded", "dateModified", "accessDate":
		if spec.op == "isAfter" || spec.op == "isBefore" {
			ct.Value = val
			ct.Valid = parseDateValue(val) != ""
			return ct, true
		}
		if op, v1, v2, ok := parseDateShortValue(val); ok {
			ct.Operator, ct.Value, ct.ValueEnd, ct.Valid = op, v1, v2, true
		}
		return ct, true
	case "numTags", "numNotes", "numAttachments", "numAnnotations":
		if op, v1, v2, ok := parseCountShortValue(val); ok {
			ct.Operator, ct.Value, ct.ValueEnd, ct.Valid = op, v1, v2, true
			return ct, true
		}
		switch strings.ToLower(t.prefix) {
		case "tags":
			ct.Field, ct.Operator, ct.Value, ct.Valid = "tag", "is", val, true
		case "notes":
			ct.Field, ct.Operator, ct.Value, ct.Valid = "note", "contains", val, true
		case "annotations":
			ct.Field, ct.Operator, ct.Value, ct.Valid = "annotation", "contains", val, true
		}
		return ct, true
	case "has":
		ct.Value = strings.ToLower(val)
		ct.Valid = validHasTargets[ct.Value]
		return ct, true
	case "is":
		low := strings.ToLower(val)
		ct.Value = low
		ct.Valid = low == "unfiled"
		return ct, true
	}
	if numericSyntaxFields[spec.field] {
		if cmp, rest := splitLeadingCmp(val); cmp != "" {
			if cmp == "is" || cmp == "isNot" {
				ct.Operator, ct.Value, ct.Valid = cmp, rest, rest != ""
				return ct, true
			}
			if isValidFloat(rest) {
				ct.Operator, ct.Value, ct.Valid = cmp, rest, true
				return ct, true
			}
			ct.Valid = false
			return ct, true
		}
		if a, b, ok := strings.Cut(val, ".."); ok && isValidFloat(a) && isValidFloat(b) {
			ct.Operator, ct.Value, ct.ValueEnd, ct.Valid = "between", a, b, true
			return ct, true
		}
		if spec.field != "pages" {
			if a, b, ok := strings.Cut(val, "-"); ok && isValidFloat(a) && isValidFloat(b) {
				ct.Operator, ct.Value, ct.ValueEnd, ct.Valid = "between", a, b, true
				return ct, true
			}
		}
	}
	ct.Value = val
	ct.Valid = true
	return ct, true
}

func parseYearShortValue(val string) (string, string, string, bool) {
	if cmp, rest := splitLeadingCmp(val); cmp != "" {
		if isFourDigitYear(rest) {
			return cmp, rest, "", true
		}
		return "", "", "", false
	}
	if a, b, ok := strings.Cut(val, ".."); ok {
		if isFourDigitYear(a) && isFourDigitYear(b) {
			return "between", a, b, true
		}
		return "", "", "", false
	}
	if a, b, ok := strings.Cut(val, "-"); ok {
		if isFourDigitYear(a) && isFourDigitYear(b) {
			return "between", a, b, true
		}
		return "", "", "", false
	}
	if isFourDigitYear(val) {
		return "is", val, "", true
	}
	return "", "", "", false
}

func parseDateShortValue(val string) (string, string, string, bool) {
	if cmp, rest := splitLeadingCmp(val); cmp != "" {
		if parseDateValue(rest) != "" {
			switch cmp {
			case ">":
				return "isAfter", rest, "", true
			case "<":
				return "isBefore", rest, "", true
			default:
				return cmp, rest, "", true
			}
		}
		return "", "", "", false
	}
	if a, b, ok := strings.Cut(val, ".."); ok {
		if parseDateValue(a) != "" && parseDateValue(b) != "" {
			return "between", a, b, true
		}
		return "", "", "", false
	}
	if parts := strings.Split(val, "-"); len(parts) == 2 && isFourDigitYear(parts[0]) && isFourDigitYear(parts[1]) {
		return "between", parts[0], parts[1], true
	}
	if parseDateValue(val) != "" {
		return "is", val, "", true
	}
	return "", "", "", false
}

func parseCountShortValue(val string) (string, string, string, bool) {
	if cmp, rest := splitLeadingCmp(val); cmp != "" {
		if isNonNegInt(rest) {
			return cmp, rest, "", true
		}
		return "", "", "", false
	}
	if a, b, ok := strings.Cut(val, ".."); ok {
		if isNonNegInt(a) && isNonNegInt(b) {
			return "between", a, b, true
		}
		return "", "", "", false
	}
	if a, b, ok := strings.Cut(val, "-"); ok {
		if isNonNegInt(a) && isNonNegInt(b) {
			return "between", a, b, true
		}
		return "", "", "", false
	}
	if isNonNegInt(val) {
		return "is", val, "", true
	}
	return "", "", "", false
}

func splitLeadingCmp(s string) (string, string) {
	for _, p := range []string{">=", "<=", "!=", "<>", "==", ">", "<", "="} {
		if strings.HasPrefix(s, p) {
			rest := strings.TrimSpace(s[len(p):])
			switch p {
			case "=", "==":
				return "is", rest
			case "!=", "<>":
				return "isNot", rest
			default:
				return p, rest
			}
		}
	}
	return "", ""
}

func isFourDigitYear(s string) bool {
	if len(s) != 4 {
		return false
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1 && n <= 9999
}

func isNonNegInt(s string) bool {
	if s == "" {
		return false
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0
}

func (p *syntaxParser) matchNaturalConditionAt(idx int) (SyntaxToken, int, bool) {
	field, fEnd, ok := p.matchNaturalField(idx)
	if !ok {
		return SyntaxToken{}, 0, false
	}
	op, opEnd, ok := p.matchNaturalOp(fEnd)
	if !ok {
		return SyntaxToken{}, 0, false
	}
	startRune := p.lexed[idx].start
	if op == "between" {
		if opEnd+2 >= len(p.lexed) {
			return SyntaxToken{}, 0, false
		}
		v1 := p.lexed[opEnd]
		v2 := p.lexed[opEnd+2]
		if v1.kind != lexWord || v1.hasColon || !p.isPlainKeyword(opEnd+1, "and") || v2.kind != lexWord || v2.hasColon {
			return SyntaxToken{}, 0, false
		}
		valid := validateConditionValue(field, "between", v1.value, v2.value)
		return SyntaxToken{
			Kind:     TokenCondition,
			Start:    startRune,
			End:      v2.end,
			Raw:      string(p.runes[startRune:v2.end]),
			Field:    field,
			Operator: "between",
			Value:    v1.value,
			ValueEnd: v2.value,
			Valid:    valid,
		}, opEnd + 3, true
	}
	if op == "isInTheLast" {
		if opEnd+1 >= len(p.lexed) {
			return SyntaxToken{}, 0, false
		}
		numTok := p.lexed[opEnd]
		unitTok := p.lexed[opEnd+1]
		if numTok.kind != lexWord || unitTok.kind != lexWord || !isNonNegInt(numTok.value) {
			return SyntaxToken{}, 0, false
		}
		val := numTok.value + " " + unitTok.value
		return SyntaxToken{
			Kind:     TokenCondition,
			Start:    startRune,
			End:      unitTok.end,
			Raw:      string(p.runes[startRune:unitTok.end]),
			Field:    field,
			Operator: "isInTheLast",
			Value:    val,
			Valid:    true,
		}, opEnd + 2, true
	}
	if opEnd >= len(p.lexed) {
		return SyntaxToken{}, 0, false
	}
	vt := p.lexed[opEnd]
	if vt.kind != lexWord || vt.hasColon {
		return SyntaxToken{}, 0, false
	}
	val := vt.value
	endIdx := opEnd
	if field == "itemType" && !vt.quoted && opEnd+1 < len(p.lexed) {
		nt := p.lexed[opEnd+1]
		if nt.kind == lexWord && !nt.quoted && !nt.hasColon {
			combined := normalizeTypeToken(vt.value + nt.value)
			if isKnownSchemaType(combined) {
				val = vt.value + " " + nt.value
				endIdx = opEnd + 1
			}
		}
	}
	endRune := p.lexed[endIdx].end
	valid := validateConditionValue(field, op, val, "")
	return SyntaxToken{
		Kind:     TokenCondition,
		Start:    startRune,
		End:      endRune,
		Raw:      string(p.runes[startRune:endRune]),
		Field:    field,
		Operator: op,
		Value:    val,
		Valid:    valid,
	}, endIdx + 1, true
}

func (p *syntaxParser) matchNaturalField(idx int) (string, int, bool) {
	plainWord := func(k int) (string, bool) {
		if k >= len(p.lexed) {
			return "", false
		}
		t := p.lexed[k]
		if t.kind != lexWord || t.quoted || t.hasColon {
			return "", false
		}
		return strings.ToLower(t.value), true
	}
	w0, ok := plainWord(idx)
	if !ok {
		return "", 0, false
	}
	if w1, ok1 := plainWord(idx + 1); ok1 {
		if w2, ok2 := plainWord(idx + 2); ok2 {
			if f, ok := naturalTripleFields[w0+" "+w1+" "+w2]; ok {
				return f, idx + 3, true
			}
		}
		if f, ok := naturalDoubleFields[w0+" "+w1]; ok {
			return f, idx + 2, true
		}
	}
	if f, ok := naturalSingleFields[w0]; ok {
		return f, idx + 1, true
	}
	return "", 0, false
}

func (p *syntaxParser) matchNaturalOp(idx int) (string, int, bool) {
	if idx >= len(p.lexed) {
		return "", 0, false
	}
	if p.lexed[idx].kind == lexCmpOp {
		switch p.lexed[idx].value {
		case "=", "==":
			return "is", idx + 1, true
		case "!=", "<>":
			return "isNot", idx + 1, true
		default:
			return p.lexed[idx].value, idx + 1, true
		}
	}
	plainWord := func(k int) (string, bool) {
		if k >= len(p.lexed) {
			return "", false
		}
		t := p.lexed[k]
		if t.kind != lexWord || t.quoted || t.hasColon {
			return "", false
		}
		return strings.ToLower(t.value), true
	}
	w0, ok := plainWord(idx)
	if !ok {
		return "", 0, false
	}
	w1, ok1 := plainWord(idx + 1)
	w2, ok2 := plainWord(idx + 2)
	w3, ok3 := plainWord(idx + 3)
	if ok1 && ok2 && ok3 && w0+" "+w1+" "+w2+" "+w3 == "is in the last" {
		return "isInTheLast", idx + 4, true
	}
	if ok1 && ok2 {
		switch w0 + " " + w1 + " " + w2 {
		case "in the last":
			return "isInTheLast", idx + 3, true
		case "does not contain":
			return "doesNotContain", idx + 3, true
		case "is less than":
			return "<", idx + 3, true
		case "is greater than":
			return ">", idx + 3, true
		}
	}
	if ok1 {
		switch w0 + " " + w1 {
		case "is not":
			return "isNot", idx + 2, true
		case "not contains":
			return "doesNotContain", idx + 2, true
		case "begins with", "starts with":
			return "beginsWith", idx + 2, true
		case "is before":
			return "isBefore", idx + 2, true
		case "is after":
			return "isAfter", idx + 2, true
		}
	}
	switch w0 {
	case "between":
		return "between", idx + 1, true
	case "is":
		return "is", idx + 1, true
	case "contains", "includes":
		return "contains", idx + 1, true
	case "before":
		return "isBefore", idx + 1, true
	case "after":
		return "isAfter", idx + 1, true
	}
	return "", 0, false
}

func isValidFloat(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	f, err := strconv.ParseFloat(s, 64)
	return err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

func isRangeOrCompareOp(op string) bool {
	switch op {
	case "between", ">", "<", ">=", "<=", "isBefore", "isAfter", "isInTheLast":
		return true
	}
	return false
}

func validateConditionValue(field, op, val, valEnd string) bool {
	if strings.TrimSpace(val) == "" {
		return false
	}
	switch field {
	case "numTags", "numNotes", "numAttachments", "numAnnotations":
		switch op {
		case "between":
			return isNonNegInt(val) && isNonNegInt(valEnd)
		case "is", "isNot", ">", "<", ">=", "<=":
			return isNonNegInt(val)
		default:
			return false
		}
	case "year":
		switch op {
		case "between":
			return isFourDigitYear(val) && isFourDigitYear(valEnd)
		case "is", "isNot", ">", "<", ">=", "<=", "isBefore", "isAfter":
			return isFourDigitYear(val)
		default:
			return false
		}
	}
	if IsDateField(field) {
		if op == "between" {
			return parseDateValue(val) != "" && parseDateValue(valEnd) != ""
		}
		if op == "isBefore" || op == "isAfter" || op == ">=" || op == "<=" || op == ">" || op == "<" {
			return parseDateValue(val) != ""
		}
		return true
	}
	if numericSyntaxFields[field] {
		switch op {
		case "between":
			return isValidFloat(val) && isValidFloat(valEnd)
		case ">", "<", ">=", "<=":
			return isValidFloat(val)
		case "isBefore", "isAfter", "isInTheLast":
			return false
		default:
			return true
		}
	}
	if isRangeOrCompareOp(op) {
		return false
	}
	return true
}

func normalizeTypeToken(s string) string {
	s = Fold(s)
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "_", "")
	s = strings.ReplaceAll(s, "-", "")
	return s
}

func isKnownSchemaType(norm string) bool {
	for _, t := range schemaTypeList() {
		if normalizeTypeToken(t) == norm {
			return true
		}
	}
	return norm == "attachment" || norm == "note" || norm == "annotation"
}

func (s *Store) collectSyntaxFulltext(modeCond string, expr *SearchExpr, out map[string]map[int64]bool) error {
	if expr == nil {
		return nil
	}
	add := func(key, word string) error {
		if _, ok := out[key]; ok {
			return nil
		}
		set, err := s.fulltextIDs(word)
		if err != nil {
			return err
		}
		out[key] = set
		return nil
	}
	switch expr.Kind {
	case ExprText:
		if modeCond == "quicksearch-everything" {
			w := strings.TrimSpace(expr.Value)
			if r := []rune(w); len(r) > 0 && !(len(r) == 1 && !unicode.Is(unicode.Han, r[0])) {
				if err := add("sx:"+w, w); err != nil {
					return err
				}
			}
		}
	case ExprCondition:
		if expr.Field == "fulltextContent" && strings.TrimSpace(expr.Value) != "" {
			w := strings.TrimSpace(expr.Value)
			if err := add("sxc:"+w, w); err != nil {
				return err
			}
		}
	default:
		for _, ch := range expr.Children {
			if err := s.collectSyntaxFulltext(modeCond, ch, out); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) syntaxPred(c *corpus, modeCond string, root *SearchExpr, opts FindOptions, ft map[string]map[int64]bool) (pred, error) {
	if err := s.collectSyntaxFulltext(modeCond, root, ft); err != nil {
		return nil, err
	}
	tcy := mappedFields("title")
	tcy = append(tcy, mappedFields("publicationTitle")...)
	tcy = append(tcy, "shortTitle", "court")

	matched := map[int64]bool{}
	for _, top := range c.items {
		if top.parent != 0 || top.typ == "annotation" {
			continue
		}
		if !opts.Deleted && top.deleted {
			continue
		}
		var childHits []int64
		if evalSyntaxFamily(c, modeCond, root, top, opts.Deleted, ft, tcy, &childHits) {
			if len(childHits) > 0 {
				for _, cid := range childHits {
					matched[cid] = true
				}
			} else {
				matched[top.id] = true
			}
		}
	}
	return func(it *citem) bool {
		return matched[it.id]
	}, nil
}

func evalSyntaxFamily(c *corpus, modeCond string, expr *SearchExpr, top *citem, allowDeleted bool, ft map[string]map[int64]bool, tcy []string, childHits *[]int64) bool {
	if expr == nil {
		return true
	}
	switch expr.Kind {
	case ExprAnd:
		for _, ch := range expr.Children {
			if !evalSyntaxFamily(c, modeCond, ch, top, allowDeleted, ft, tcy, childHits) {
				return false
			}
		}
		return true
	case ExprOr:
		for _, ch := range expr.Children {
			var branchHits []int64
			if evalSyntaxFamily(c, modeCond, ch, top, allowDeleted, ft, tcy, &branchHits) {
				*childHits = append(*childHits, branchHits...)
				return true
			}
		}
		return false
	case ExprNot:
		if len(expr.Children) == 0 {
			return true
		}
		var ignored []int64
		return !evalSyntaxFamily(c, modeCond, expr.Children[0], top, allowDeleted, ft, tcy, &ignored)
	case ExprText:
		return evalSyntaxFreeText(c, modeCond, expr.Value, top, allowDeleted, ft, tcy, childHits)
	case ExprCondition:
		return evalSyntaxCondition(c, expr, top, allowDeleted, ft, childHits)
	}
	return false
}

func liveKidsOf(c *corpus, top *citem, allowDeleted bool) []*citem {
	var out []*citem
	for _, id := range top.kids {
		if ki := c.byID[id]; ki != nil && (allowDeleted || !ki.deleted) {
			out = append(out, ki)
		}
	}
	return out
}

func liveAnnsOf(c *corpus, top *citem, kids []*citem, allowDeleted bool) []*citem {
	var out []*citem
	for _, id := range top.annKids {
		if an := c.byID[id]; an != nil && (allowDeleted || !an.deleted) {
			out = append(out, an)
		}
	}
	for _, ki := range kids {
		for _, id := range ki.annKids {
			if an := c.byID[id]; an != nil && (allowDeleted || !an.deleted) {
				out = append(out, an)
			}
		}
	}
	return out
}

func evalSyntaxFreeText(c *corpus, modeCond, raw string, top *citem, allowDeleted bool, ft map[string]map[int64]bool, tcy []string, childHits *[]int64) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	f := Fold(raw)
	isKey := isItemKey(raw)
	m := func(s string) bool { return strings.Contains(s, f) }
	ftSet := ft["sx:"+raw]
	if quickWord(modeCond, top, f, isKey, m, tcy) || (modeCond == "quicksearch-everything" && ftSet[top.id]) {
		return true
	}
	kids := liveKidsOf(c, top, allowDeleted)
	for _, ki := range kids {
		if quickWord(modeCond, ki, f, isKey, m, tcy) || (modeCond == "quicksearch-everything" && ftSet[ki.id]) {
			*childHits = append(*childHits, ki.id)
			return true
		}
	}
	for _, an := range liveAnnsOf(c, top, kids, allowDeleted) {
		if quickWord(modeCond, an, f, isKey, m, tcy) {
			*childHits = append(*childHits, an.parent)
			return true
		}
	}
	return false
}

func negateBool(op string, v bool) bool {
	if op == "isNot" || op == "doesNotContain" {
		return !v
	}
	return v
}

func evalSyntaxCondition(c *corpus, expr *SearchExpr, top *citem, allowDeleted bool, ft map[string]map[int64]bool, childHits *[]int64) bool {
	op := expr.Operator
	rawVal := strings.TrimSpace(expr.Value)
	val := Fold(rawVal)
	m := textMatch(op, val)
	kids := liveKidsOf(c, top, allowDeleted)

	switch expr.Field {
	case "creator":
		return negateBool(op, anyPart(top.creators, m))
	case "tag":
		found := false
		for _, t := range top.tags {
			if m(t) {
				found = true
				break
			}
		}
		if !found {
			for _, ki := range kids {
				for _, t := range ki.tags {
					if m(t) {
						found = true
						break
					}
				}
				if found {
					break
				}
			}
		}
		return negateBool(op, found)
	case "itemType":
		want := normalizeTypeToken(rawVal)
		got := normalizeTypeToken(top.typ)
		return negateBool(op, got == want)
	case "year":
		return evalYearCondition(top.year, op, rawVal, expr.ValueEnd)
	case "numTags", "numNotes", "numAttachments", "numAnnotations":
		cnt := familyCount(c, top, kids, allowDeleted, expr.Field)
		return evalIntCondition(cnt, op, rawVal, expr.ValueEnd)
	case "has":
		return evalHasCondition(c, top, kids, allowDeleted, rawVal)
	case "is":
		if strings.EqualFold(rawVal, "unfiled") {
			return len(top.colls) == 0
		}
		return false
	case "collection":
		found := false
		for _, cid := range top.colls {
			if m(c.collName[cid]) || strings.EqualFold(c.collKey[cid], rawVal) {
				found = true
				break
			}
		}
		return negateBool(op, found)
	case "note", "childNote":
		if top.typ == "note" && m(top.note) {
			return negateBool(op, true)
		}
		for _, ki := range kids {
			if ki.typ == "note" && m(ki.note) {
				if op != "isNot" && op != "doesNotContain" {
					*childHits = append(*childHits, ki.id)
				}
				return negateBool(op, true)
			}
		}
		return negateBool(op, false)
	case "annotation", "annotationText", "annotationComment":
		for _, an := range liveAnnsOf(c, top, kids, allowDeleted) {
			hit := false
			switch expr.Field {
			case "annotationText":
				hit = m(an.annText)
			case "annotationComment":
				hit = m(an.annComment)
			default:
				hit = m(an.annText) || m(an.annComment)
			}
			if hit {
				if op != "isNot" && op != "doesNotContain" {
					*childHits = append(*childHits, an.parent)
				}
				return negateBool(op, true)
			}
		}
		return negateBool(op, false)
	case "fulltextContent":
		set := ft["sxc:"+rawVal]
		if set[top.id] {
			return negateBool(op, true)
		}
		for _, ki := range kids {
			if set[ki.id] {
				if op != "isNot" && op != "doesNotContain" {
					*childHits = append(*childHits, ki.id)
				}
				return negateBool(op, true)
			}
		}
		return negateBool(op, false)
	case "key":
		if m(top.key) {
			return negateBool(op, true)
		}
		for _, ki := range kids {
			if m(ki.key) {
				if op != "isNot" && op != "doesNotContain" {
					*childHits = append(*childHits, ki.id)
				}
				return negateBool(op, true)
			}
		}
		for _, an := range liveAnnsOf(c, top, kids, allowDeleted) {
			if m(an.key) {
				if op != "isNot" && op != "doesNotContain" {
					*childHits = append(*childHits, an.parent)
				}
				return negateBool(op, true)
			}
		}
		return negateBool(op, false)
	case "DOI":
		clean := trimDOIPrefix(val)
		cm := textMatch(op, clean)
		if v, ok := top.field("DOI"); ok && (m(v) || cm(trimDOIPrefix(v))) {
			return negateBool(op, true)
		}
		if ev := extraKeyLookup(top, "doi"); ev != "" && (m(ev) || cm(trimDOIPrefix(ev))) {
			return negateBool(op, true)
		}
		return negateBool(op, false)
	case "ISBN":
		strip := strings.ReplaceAll(val, "-", "")
		sm := textMatch(op, strip)
		if v, ok := top.field("ISBN"); ok && (m(v) || sm(strings.ReplaceAll(v, "-", ""))) {
			return negateBool(op, true)
		}
		return negateBool(op, false)
	case "anyField", "field":
		return negateBool(op, top.typ != "annotation" && top.typ != "note" && anyPart(top.all, m))
	}
	if IsDateField(expr.Field) {
		return evalDateSyntaxCondition(top, expr.Field, op, rawVal, expr.ValueEnd)
	}
	if numericSyntaxFields[expr.Field] && (op == "between" || op == ">" || op == "<" || op == ">=" || op == "<=") {
		return evalNumericFieldCondition(top, expr.Field, op, rawVal, expr.ValueEnd)
	}
	return negateBool(op, fieldPred(mappedFields(expr.Field), m)(top))
}

func evalNumericFieldCondition(top *citem, field, op, v1, v2 string) bool {
	if top.typ == "annotation" || top.typ == "note" {
		return false
	}
	if op == "between" {
		lo, err1 := strconv.ParseFloat(strings.TrimSpace(v1), 64)
		hi, err2 := strconv.ParseFloat(strings.TrimSpace(v2), 64)
		if err1 != nil || err2 != nil || math.IsNaN(lo) || math.IsNaN(hi) {
			return false
		}
		if lo > hi {
			lo, hi = hi, lo
		}
		for _, fn := range mappedFields(field) {
			fv, ok := top.field(fn)
			if !ok {
				continue
			}
			got, err := strconv.ParseFloat(strings.TrimSpace(fv), 64)
			if err == nil && !math.IsNaN(got) && got >= lo && got <= hi {
				return true
			}
		}
		return false
	}
	want, err := strconv.ParseFloat(strings.TrimSpace(v1), 64)
	if err != nil || math.IsNaN(want) {
		return false
	}
	for _, fn := range mappedFields(field) {
		fv, ok := top.field(fn)
		if !ok {
			continue
		}
		got, err := strconv.ParseFloat(strings.TrimSpace(fv), 64)
		if err != nil || math.IsNaN(got) {
			continue
		}
		switch op {
		case ">":
			if got > want {
				return true
			}
		case "<":
			if got < want {
				return true
			}
		case ">=":
			if got >= want {
				return true
			}
		case "<=":
			if got <= want {
				return true
			}
		}
	}
	return false
}

func trimDOIPrefix(s string) string {
	for _, p := range []string{"https://doi.org/", "http://doi.org/", "doi:"} {
		if strings.HasPrefix(s, p) {
			return strings.TrimSpace(s[len(p):])
		}
	}
	return s
}

func familyCount(c *corpus, top *citem, kids []*citem, allowDeleted bool, field string) int {
	switch field {
	case "numTags":
		return len(top.tags)
	case "numNotes":
		n := 0
		if top.typ == "note" {
			n++
		}
		for _, ki := range kids {
			if ki.typ == "note" {
				n++
			}
		}
		return n
	case "numAttachments":
		n := 0
		if top.typ == "attachment" {
			n++
		}
		for _, ki := range kids {
			if ki.typ == "attachment" {
				n++
			}
		}
		return n
	case "numAnnotations":
		return len(liveAnnsOf(c, top, kids, allowDeleted))
	}
	return 0
}

func evalIntCondition(got int, op, v1, v2 string) bool {
	if op == "between" {
		lo, err1 := strconv.Atoi(v1)
		hi, err2 := strconv.Atoi(v2)
		if err1 != nil || err2 != nil {
			return false
		}
		if lo > hi {
			lo, hi = hi, lo
		}
		return got >= lo && got <= hi
	}
	want, err := strconv.Atoi(v1)
	if err != nil {
		return false
	}
	switch op {
	case "is":
		return got == want
	case "isNot":
		return got != want
	case ">=":
		return got >= want
	case "<=":
		return got <= want
	case ">":
		return got > want
	case "<":
		return got < want
	}
	return false
}

func evalYearCondition(itemYear, op, v1, v2 string) bool {
	if itemYear == "" {
		return op == "isNot"
	}
	yr, err := strconv.Atoi(itemYear)
	if err != nil {
		return op == "isNot"
	}
	return evalIntCondition(yr, op, v1, v2)
}

func evalDateSyntaxCondition(top *citem, field, op, v1, v2 string) bool {
	switch op {
	case "between":
		v := itemDateValue(top, field)
		if v == "" {
			return false
		}
		if len(v) > 10 {
			v = v[:10]
		}
		d1 := parseDateValue(v1)
		d2 := parseDateValue(v2)
		if d1 == "" || d2 == "" {
			return false
		}
		return !datePartBefore(v, d1) && !datePartAfter(v, d2)
	case ">=":
		v := itemDateValue(top, field)
		d := parseDateValue(v1)
		if v == "" || d == "" {
			return false
		}
		if len(v) > 10 {
			v = v[:10]
		}
		return !datePartBefore(v, d)
	case "<=":
		v := itemDateValue(top, field)
		d := parseDateValue(v1)
		if v == "" || d == "" {
			return false
		}
		if len(v) > 10 {
			v = v[:10]
		}
		return !datePartAfter(v, d)
	case ">":
		return dateCond(field, "isAfter", v1)(top)
	case "<":
		return dateCond(field, "isBefore", v1)(top)
	}
	return dateCond(field, op, v1)(top)
}

func evalHasCondition(c *corpus, top *citem, kids []*citem, allowDeleted bool, target string) bool {
	hasFT := func(wantID string) bool {
		if top.typ == "attachment" && FileTypeID(top.ctype) == wantID {
			return true
		}
		for _, ki := range kids {
			if ki.typ == "attachment" && FileTypeID(ki.ctype) == wantID {
				return true
			}
		}
		return false
	}
	switch strings.ToLower(target) {
	case "attachment", "attachments", "file":
		return familyCount(c, top, kids, allowDeleted, "numAttachments") > 0
	case "pdf":
		return hasFT("3")
	case "webpage":
		return hasFT("1")
	case "image":
		return hasFT("2")
	case "audio":
		return hasFT("4")
	case "video":
		return hasFT("5")
	case "document":
		return hasFT("6")
	case "presentation":
		return hasFT("7")
	case "ebook", "epub":
		return hasFT("8")
	case "note", "notes":
		return familyCount(c, top, kids, allowDeleted, "numNotes") > 0
	case "annotation", "annotations":
		return familyCount(c, top, kids, allowDeleted, "numAnnotations") > 0
	case "tag", "tags":
		return len(top.tags) > 0
	case "doi":
		if v, _ := top.field("DOI"); strings.TrimSpace(v) != "" {
			return true
		}
		return extraKeyLookup(top, "doi") != ""
	case "isbn":
		v, _ := top.field("ISBN")
		return strings.TrimSpace(v) != ""
	case "issn":
		v, _ := top.field("ISSN")
		return strings.TrimSpace(v) != ""
	case "url":
		v, _ := top.field("url")
		return strings.TrimSpace(v) != ""
	case "abstract":
		v, _ := top.field("abstractNote")
		return strings.TrimSpace(v) != ""
	case "extra":
		v, _ := top.field("extra")
		return strings.TrimSpace(v) != ""
	}
	return false
}
