package zschema

import (
	"encoding/json"
	"sync"
)

var (
	baseOnce  sync.Once
	baseByTyp map[string]map[string]string
	baseSet   map[string]bool
	allFields map[string]bool
)

func loadBases() {
	baseOnce.Do(func() {
		baseByTyp, baseSet, allFields = map[string]map[string]string{}, map[string]bool{}, map[string]bool{}
		var s struct {
			ItemTypes []struct {
				ItemType string `json:"itemType"`
				Fields   []struct {
					Field     string `json:"field"`
					BaseField string `json:"baseField"`
				} `json:"fields"`
			} `json:"itemTypes"`
		}
		if json.Unmarshal(raw, &s) != nil {
			return
		}
		for _, t := range s.ItemTypes {
			m := map[string]string{}
			for _, f := range t.Fields {
				allFields[f.Field] = true
				if f.BaseField != "" {
					m[f.Field] = f.BaseField
					baseSet[f.BaseField] = true
				}
			}
			baseByTyp[t.ItemType] = m
		}
	})
}

func (s *Schema) IsField(name string) bool {
	loadBases()
	return allFields[name]
}

func (s *Schema) ValidField(typeName, field string) bool {
	return s.FieldRank(typeName, field) < 1<<19
}

func (s *Schema) BaseField(typeName, field string) string {
	loadBases()
	if b := baseByTyp[typeName][field]; b != "" {
		return b
	}
	if baseSet[field] {
		return field
	}
	return ""
}

func (s *Schema) FieldForBase(typeName, base string) string {
	if s.ValidField(typeName, base) {
		return base
	}
	loadBases()
	for f, b := range baseByTyp[typeName] {
		if b == base {
			return f
		}
	}
	return ""
}

func (s *Schema) ValidCreatorType(typeName, role string) bool {
	for _, r := range s.CreatorTypes(typeName) {
		if r == role {
			return true
		}
	}
	return false
}

func (s *Schema) TypeChangeLoss(data map[string]any, to string) []string {
	from, _ := data["itemType"].(string)
	var lost []string
	for _, f := range s.Fields(from) {
		v, _ := data[f].(string)
		if v == "" || s.ValidField(to, f) {
			continue
		}
		if b := s.BaseField(from, f); b != "" && s.FieldForBase(to, b) != "" {
			continue
		}
		lost = append(lost, f)
	}
	return lost
}

func (s *Schema) ChangeType(data map[string]any, to string) []string {
	from, _ := data["itemType"].(string)
	lost := s.TypeChangeLoss(data, to)
	copied := map[string]string{}
	for name, val := range data {
		if !s.IsField(name) || s.ValidField(to, name) {
			continue
		}
		v, _ := val.(string)
		if b := s.BaseField(from, name); b != "" && v != "" {
			if nf := s.FieldForBase(to, b); nf != "" {
				copied[nf] = v
			}
		}
		delete(data, name)
	}
	for f, v := range copied {
		data[f] = v
	}
	data["itemType"] = to
	if list, ok := data["creators"].([]any); ok {
		primary := s.PrimaryCreatorType(to)
		for _, c := range list {
			m, ok := c.(map[string]any)
			if !ok {
				continue
			}
			role, _ := m["creatorType"].(string)
			if role == "" {
				role = "author"
			}
			if !s.ValidCreatorType(to, role) {
				m["creatorType"] = primary
			}
		}
	}
	return lost
}
