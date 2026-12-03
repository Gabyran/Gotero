package rdfcore

import (
	"strconv"
	"strings"
)

const (
	RDFNS = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	XMLNS = "http://www.w3.org/XML/1998/namespace"
)

type Kind int

const (
	KindSymbol Kind = iota
	KindBlank
	KindLiteral
)

type Term interface {
	Kind() Kind
	Key() string
	NT() string
	Text() string
}

type Sym struct {
	URI string
}

func NewSym(uri string) *Sym {
	return &Sym{URI: uri}
}

func (s *Sym) Kind() Kind   { return KindSymbol }
func (s *Sym) Key() string  { return "<" + s.URI + ">" }
func (s *Sym) NT() string   { return s.Key() }
func (s *Sym) Text() string { return s.URI }

type BNode struct {
	ID int
}

func (b *BNode) Kind() Kind   { return KindBlank }
func (b *BNode) Key() string  { return "_:n" + strconv.Itoa(b.ID) }
func (b *BNode) NT() string   { return b.Key() }
func (b *BNode) Text() string { return b.Key() }

type Lit struct {
	Value    string
	Lang     string
	Datatype string
}

func NewLit(value string) *Lit {
	return &Lit{Value: value}
}

func (l *Lit) Kind() Kind   { return KindLiteral }
func (l *Lit) Key() string  { return l.Value }
func (l *Lit) NT() string   { return l.nt() }
func (l *Lit) Text() string { return l.Value }

func (l *Lit) nt() string {
	str := strings.ReplaceAll(l.Value, `\`, `\\`)
	str = strings.ReplaceAll(str, `"`, `\"`)
	str = strings.ReplaceAll(str, "\n", `\n`)
	str = `"` + str + `"`
	if l.Datatype != "" {
		str = str + "^^<" + l.Datatype + ">"
	}
	if l.Lang != "" {
		str = str + "@" + l.Lang
	}
	return str
}

type Statement struct {
	Subject   Term
	Predicate Term
	Object    Term
}

func (s *Statement) PredicateURI() string {
	if sym, ok := s.Predicate.(*Sym); ok {
		return sym.URI
	}
	return s.Predicate.Key()
}
