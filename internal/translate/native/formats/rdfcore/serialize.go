package rdfcore

import (
	"strconv"
	"strings"
)

const (
	xmlNotQNameChars = "\t\r\n !\"#$%&'()*,+/;<=>?@[\\]^`{|}~"
	xmlIndent        = 4
	xmlWidth         = 80
)

type xmlSerializer struct {
	store    *Store
	prefixes map[string]string
	nsOrder  []string
	nsSet    map[string]bool
	incoming map[string]int
	subjects map[string][]*Statement
	order    []string
	terms    map[string]Term
}

func (s *Store) SerializeXML() string {
	ser := &xmlSerializer{
		store:    s,
		prefixes: map[string]string{},
		nsSet:    map[string]bool{},
		incoming: map[string]int{},
		subjects: map[string][]*Statement{},
		terms:    map[string]Term{},
	}
	for uri, prefix := range s.prefixes {
		ser.prefixes[uri] = prefix
	}
	ser.suggestPrefix("rdf", RDFNS)
	ser.markNamespace(RDFNS)
	roots := ser.rootSubjects()

	tree := make([]any, 0, len(roots))
	for _, root := range roots {
		tree = append(tree, ser.subjectTree(root))
	}

	header := "<rdf:RDF"
	for _, ns := range ser.nsOrder {
		header += "\n xmlns:" + ser.prefixes[ns] + "=\"" + escapeXML(ns) + "\""
	}
	header += ">"

	return xmlTreeToString([]any{header, tree, "</rdf:RDF>"}, -1)
}

func (s *xmlSerializer) suggestPrefix(prefix, uri string) {
	s.prefixes[uri] = prefix
}

func (s *xmlSerializer) markNamespace(uri string) {
	if s.nsSet[uri] {
		return
	}
	s.nsSet[uri] = true
	s.nsOrder = append(s.nsOrder, uri)
}

func (s *xmlSerializer) rootSubjects() []Term {
	for _, st := range s.store.stmts {
		s.incoming[st.Object.Key()]++
		k := st.Subject.NT()
		if _, ok := s.subjects[k]; !ok {
			s.order = append(s.order, k)
			s.terms[k] = st.Subject
		}
		s.subjects[k] = append(s.subjects[k], st)
	}
	var roots []Term
	for _, k := range s.order {
		t := s.terms[k]
		if t.Kind() != KindBlank || s.incoming[k] != 1 {
			roots = append(roots, t)
		}
	}
	return roots
}

func (s *xmlSerializer) subjectTree(subject Term) []any {
	sts := s.subjects[subject.NT()]
	results := make([]any, 0, len(sts)*2)
	var typeTerm Term
	for _, st := range sts {
		pred := st.PredicateURI()
		if pred == RDFNS+"type" && typeTerm == nil && st.Object.Kind() == KindSymbol {
			typeTerm = st.Object
			continue
		}
		if strings.HasPrefix(pred, RDFNS+"_") {
			num := pred[len(RDFNS+"_"):]
			if n, err := strconv.Atoi(num); err == nil && num == strconv.Itoa(n) {
				pred = RDFNS + "li"
			}
		}
		name := s.qname(pred)
		switch st.Object.Kind() {
		case KindBlank:
			if s.incoming[st.Object.Key()] == 1 {
				results = append(results, "<"+name+">", s.subjectTree(st.Object), "</"+name+">")
			} else {
				results = append(results, "<"+name+" rdf:nodeID=\""+blankID(st.Object)+"\"/>")
			}
		case KindSymbol:
			results = append(results, "<"+name+" rdf:resource=\""+escapeXML(st.Object.Text())+"\"/>")
		default:
			lit := st.Object.(*Lit)
			attrs := ""
			if lit.Datatype != "" {
				attrs += " rdf:datatype=\"" + escapeXML(lit.Datatype) + "\""
			}
			if lit.Lang != "" {
				attrs += " xml:lang=\"" + lit.Lang + "\""
			}
			results = append(results, "<"+name+attrs+">"+escapeXML(lit.Value)+"</"+name+">")
		}
	}

	tag := "rdf:Description"
	if typeTerm != nil {
		tag = s.qname(typeTerm.Text())
	}
	attrs := ""
	if subject.Kind() == KindBlank {
		if s.incoming[subject.Key()] != 1 {
			attrs = " rdf:nodeID=\"" + blankID(subject) + "\""
		}
	} else {
		attrs = " rdf:about=\"" + escapeXML(subject.Text()) + "\""
	}
	return []any{"<" + tag + attrs + ">", results, "</" + tag + ">"}
}

func blankID(t Term) string {
	nt := t.NT()
	if len(nt) > 2 {
		return nt[2:]
	}
	return nt
}

func (s *xmlSerializer) qname(uri string) string {
	j := ncNameIndex(uri)
	if j < 0 {
		return escapeXML(uri)
	}
	local := uri[j:]
	namesp := uri[:j]
	prefix, ok := s.prefixes[namesp]
	if !ok || prefix == "" {
		prefix = s.makeUpPrefix(namesp)
	}
	s.markNamespace(namesp)
	return prefix + ":" + local
}

func isNotNameChar(c byte) bool {
	return strings.IndexByte(xmlNotQNameChars, c) >= 0 || c == ':'
}

func ncNameIndex(uri string) int {
	end := len(uri)
	i := end
	for i > 0 && !isNotNameChar(uri[i-1]) {
		i--
	}
	for i < end && (uri[i] == '-' || uri[i] == '.' || (uri[i] >= '0' && uri[i] <= '9')) {
		i++
	}
	if i >= end {
		return -1
	}
	return i
}

func (s *xmlSerializer) makeUpPrefix(uri string) string {
	used := map[string]bool{}
	for _, prefix := range s.prefixes {
		used[prefix] = true
	}
	canUse := func(candidate string) bool {
		if candidate == "" || used[candidate] {
			return false
		}
		for i := 0; i < len(candidate); i++ {
			if isNotNameChar(candidate[i]) || candidate[i] == '-' || candidate[i] == '.' {
				return false
			}
		}
		used[candidate] = true
		s.prefixes[uri] = candidate
		return true
	}

	p := uri
	i := len(p) - 1
	for ; i >= 0; i-- {
		if !isNotNameChar(p[i]) {
			break
		}
	}
	p = p[:i+1]

	if p != "" {
		start := 0
		for j := len(p) - 1; j >= 0; j-- {
			if isNotNameChar(p[j]) {
				start = j + 1
				break
			}
		}
		p = p[start:]
		if len(p) < 6 && canUse(p) {
			return p
		}
		for _, n := range []int{3, 2, 4, 1, 5} {
			if len(p) >= n && canUse(p[:n]) {
				return p[:n]
			}
		}
		p = p[:min(3, len(p))]
	} else {
		if canUse("ns") {
			return "ns"
		}
		p = "ns"
	}
	for n := 0; ; n++ {
		candidate := p + strconv.Itoa(n)
		if canUse(candidate) {
			return candidate
		}
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func escapeXML(str string) string {
	str = strings.ReplaceAll(str, "&", "&amp;")
	str = strings.ReplaceAll(str, "<", "&lt;")
	str = strings.ReplaceAll(str, ">", "&gt;")
	str = strings.ReplaceAll(str, "\"", "&quot;")
	return str
}

func spaces(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat(" ", n)
}

func xmlTreeToLine(tree []any) string {
	var b strings.Builder
	for _, branch := range tree {
		if sub, ok := branch.([]any); ok {
			b.WriteString(xmlTreeToLine(sub))
		} else if str, ok := branch.(string); ok {
			b.WriteString(str)
		}
	}
	return b.String()
}

func xmlTreeToString(tree []any, level int) string {
	var b strings.Builder
	lastLength := 100000
	for _, branch := range tree {
		if sub, ok := branch.([]any); ok {
			substr := xmlTreeToString(sub, level+1)
			if len(substr) < 10*(xmlWidth-xmlIndent*level) && !strings.Contains(substr, `"""`) {
				line := xmlTreeToLine(sub)
				if len(line) < xmlWidth-xmlIndent*level {
					branch = "   " + line
					substr = ""
				}
			}
			if substr != "" {
				lastLength = 10000
			}
			b.WriteString(substr)
		}
		if str, ok := branch.(string); ok {
			if lastLength < xmlIndent*level+4 {
				s := b.String()
				if len(s) > 0 {
					s = s[:len(s)-1]
				}
				b.Reset()
				b.WriteString(s)
				b.WriteString(" ")
				b.WriteString(str)
				b.WriteString("\n")
				lastLength += len(str) + 1
			} else {
				line := spaces(xmlIndent*level) + str
				b.WriteString(line)
				b.WriteString("\n")
				lastLength = len(line)
			}
		}
	}
	return b.String()
}
