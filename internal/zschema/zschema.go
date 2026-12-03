package zschema

import (
	_ "embed"
	"encoding/json"
	"sort"
	"sync"
)

//go:embed schema.json
var raw []byte

type ItemType struct {
	Name         string        `json:"itemType"`
	Fields       []FieldRef    `json:"fields"`
	CreatorTypes []CreatorType `json:"creatorTypes"`
}

type FieldRef struct {
	Field string `json:"field"`
}

type CreatorType struct {
	CreatorType string `json:"creatorType"`
	Primary     bool   `json:"primary"`
}

type CSL struct {
	Types  map[string][]string `json:"types"`
	Fields map[string]any      `json:"fields"`
	Names  map[string]string   `json:"names"`
}

type Schema struct {
	Version   int            `json:"version"`
	ItemTypes []ItemType     `json:"itemTypes"`
	Meta      map[string]any `json:"meta"`
	CSL       CSL            `json:"csl"`
	Locales   map[string]any `json:"locales"`
	byName    map[string]*ItemType
	typeOrder map[string][]string
}

var (
	once sync.Once
	cur  *Schema
	err  error
)

func Load() (*Schema, error) {
	once.Do(func() {
		var s Schema
		if e := json.Unmarshal(raw, &s); e != nil {
			err = e
			return
		}
		s.byName = make(map[string]*ItemType, len(s.ItemTypes))
		for i := range s.ItemTypes {
			s.byName[s.ItemTypes[i].Name] = &s.ItemTypes[i]
		}
		s.typeOrder = make(map[string][]string, len(s.CSL.Types))
		for csl, names := range s.CSL.Types {
			for _, n := range names {
				s.typeOrder[n] = append([]string{csl}, s.typeOrder[n]...)
			}
		}
		cur = &s
	})
	return cur, err
}

func (s *Schema) Version_() int { return s.Version }

func Raw() []byte { return raw }

func (s *Schema) Type(name string) *ItemType { return s.byName[name] }

func (s *Schema) TypeNames() []string {
	out := make([]string, 0, len(s.ItemTypes))
	for _, t := range s.ItemTypes {
		out = append(out, t.Name)
	}
	sort.Strings(out)
	return out
}

func (s *Schema) Fields(name string) []string {
	t := s.byName[name]
	if t == nil {
		return nil
	}
	out := make([]string, 0, len(t.Fields))
	for _, f := range t.Fields {
		out = append(out, f.Field)
	}
	return out
}

func (s *Schema) FieldRank(typeName, field string) int {
	t := s.byName[typeName]
	if t == nil {
		return 1 << 20
	}
	for i, f := range t.Fields {
		if f.Field == field {
			return i
		}
	}
	return 1 << 19
}

func (s *Schema) CreatorTypes(typeName string) []string {
	t := s.byName[typeName]
	if t == nil {
		return nil
	}
	out := make([]string, 0, len(t.CreatorTypes))
	for _, c := range t.CreatorTypes {
		out = append(out, c.CreatorType)
	}
	return out
}

func (s *Schema) PrimaryCreatorType(typeName string) string {
	t := s.byName[typeName]
	if t == nil {
		return "author"
	}
	for _, c := range t.CreatorTypes {
		if c.Primary {
			return c.CreatorType
		}
	}
	if len(t.CreatorTypes) > 0 {
		return t.CreatorTypes[0].CreatorType
	}
	return "author"
}

func (s *Schema) CSLType(typeName string) string {
	for csl, names := range s.CSL.Types {
		for _, n := range names {
			if n == typeName {
				return csl
			}
		}
	}
	return "document"
}

func (s *Schema) CSLField(name string) string {
	for _, group := range []string{"text", "date"} {
		m, ok := s.CSL.Fields[group].(map[string]any)
		if !ok {
			continue
		}
		for csl, v := range m {
			switch x := v.(type) {
			case []any:
				for _, f := range x {
					if f == name {
						return csl
					}
				}
			case string:
				if x == name {
					return csl
				}
			}
		}
	}
	return name
}

func (s *Schema) SortFields(typeName string, fields []string) {
	rank := func(f string) int { return s.FieldRank(typeName, f) }
	sort.SliceStable(fields, func(i, j int) bool { return rank(fields[i]) < rank(fields[j]) })
}
