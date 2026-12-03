package rdfcore

import "strconv"

type Store struct {
	stmts    []*Statement
	subjects map[string][]*Statement
	objects  map[string][]*Statement
	order    []string
	terms    map[string]Term
	prefixes map[string]string
	nextID   int
	counts   map[string]int
}

func NewStore() *Store {
	return &Store{
		subjects: map[string][]*Statement{},
		objects:  map[string][]*Statement{},
		terms:    map[string]Term{},
		prefixes: map[string]string{},
		counts:   map[string]int{},
	}
}

func (s *Store) SetBlankBase(id int) {
	s.nextID = id
}

func (s *Store) NewBlank() *BNode {
	b := &BNode{ID: s.nextID}
	s.nextID++
	return b
}

func (s *Store) AddNamespace(prefix, uri string) {
	s.prefixes[uri] = prefix
}

func (s *Store) Add(subject, predicate, object Term) *Statement {
	st := &Statement{Subject: subject, Predicate: predicate, Object: object}
	s.stmts = append(s.stmts, st)
	sk := subject.NT()
	if _, ok := s.subjects[sk]; !ok {
		s.order = append(s.order, sk)
		s.terms[sk] = subject
	}
	s.subjects[sk] = append(s.subjects[sk], st)
	ok := object.NT()
	if _, ok2 := s.objects[ok]; !ok2 {
		s.terms[ok] = object
	}
	s.objects[ok] = append(s.objects[ok], st)
	return st
}

func (s *Store) AddLiteral(subject Term, predicate, value string) *Statement {
	return s.Add(subject, NewSym(predicate), NewLit(value))
}

func (s *Store) AddResource(subject Term, predicate, uri string) *Statement {
	return s.Add(subject, NewSym(predicate), NewSym(uri))
}

func (s *Store) Statements() []*Statement {
	return s.stmts
}

func (s *Store) StatementsMatching(subject Term, predicate string, object Term) []*Statement {
	var out []*Statement
	var list []*Statement
	if subject != nil {
		list = s.subjects[subject.NT()]
	} else if object != nil {
		list = s.objects[object.NT()]
	} else {
		list = s.stmts
	}
	for _, st := range list {
		if subject != nil && st.Subject.NT() != subject.NT() {
			continue
		}
		if predicate != "" && st.PredicateURI() != predicate {
			continue
		}
		if object != nil && st.Object.NT() != object.NT() {
			continue
		}
		out = append(out, st)
	}
	return out
}

func (s *Store) Targets(subject Term, predicate string) []Term {
	if subject == nil {
		return nil
	}
	var out []Term
	for _, st := range s.subjects[subject.NT()] {
		if st.PredicateURI() == predicate {
			out = append(out, st.Object)
		}
	}
	return out
}

func (s *Store) SubjectList() []Term {
	out := make([]Term, 0, len(s.order))
	for _, k := range s.order {
		out = append(out, s.terms[k])
	}
	return out
}

func (s *Store) ArcsIn(t Term) []string {
	var out []string
	for _, st := range s.objects[t.NT()] {
		out = append(out, st.PredicateURI())
	}
	return out
}

func (s *Store) ArcsOut(t Term) []string {
	var out []string
	for _, st := range s.subjects[t.NT()] {
		out = append(out, st.PredicateURI())
	}
	return out
}

func (s *Store) Sources(predicate string, object Term) []Term {
	var out []Term
	for _, st := range s.objects[object.NT()] {
		if st.PredicateURI() == predicate {
			out = append(out, st.Subject)
		}
	}
	return out
}

func (s *Store) NewContainerSeq(about Term) Term {
	s.Add(about, NewSym(RDFNS+"type"), NewSym(RDFNS+"Seq"))
	s.counts[about.NT()] = 1
	return about
}

func (s *Store) AddContainerElement(about, element Term) {
	n := s.counts[about.NT()]
	if n < 1 {
		n = 1
	}
	s.counts[about.NT()] = n + 1
	s.Add(about, NewSym(RDFNS+"_"+strconv.Itoa(n)), element)
}

func (s *Store) ContainerElements(about Term) []Term {
	var out []Term
	prefix := RDFNS + "_"
	i := 1
	for {
		found := false
		for _, st := range s.subjects[about.NT()] {
			p := st.PredicateURI()
			if len(p) > len(prefix) && p[:len(prefix)] == prefix {
				n, err := strconv.Atoi(p[len(prefix):])
				if err == nil && n == i {
					out = append(out, st.Object)
					found = true
					break
				}
			}
		}
		if !found {
			return out
		}
		i++
	}
}

func (s *Store) HasArcsIn(t Term) bool {
	return len(s.objects[t.NT()]) > 0
}
