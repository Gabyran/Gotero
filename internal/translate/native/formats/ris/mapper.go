package ris

import "strings"

type tagMapper struct {
	lists      []*tagMap
	deprecated *tagMap
}

var importFields = &tagMapper{
	lists:      []*tagMap{risFieldMap, risDegenerateFieldMap},
	deprecated: risDegenerateFieldMap,
}

var exportFields = &tagMapper{lists: []*tagMap{risFieldMap}}

func hasType(types []string, itemType string) bool {
	for _, t := range types {
		if t == itemType {
			return true
		}
	}
	return false
}

func (m *tagMapper) isDeprecated(tag string) bool {
	_, ok := m.deprecated.specs[tag]
	return ok
}

func (m *tagMapper) getField(itemType, tag string) string {
	field := ""
	for _, list := range m.lists {
		s, ok := list.specs[tag]
		if !ok {
			continue
		}
		if s.plain != "" {
			field = s.plain
		} else {
			def := ""
			exclude := false
			for _, e := range s.entries {
				switch e.name {
				case "__default":
					def = e.types[0]
					continue
				case "__exclude":
					if hasType(e.types, itemType) {
						exclude = true
					}
					continue
				}
				if hasType(e.types, itemType) {
					field = e.name
					break
				}
			}
			if field == "" && def != "" && !exclude {
				field = def
			}
		}
		if field != "" {
			break
		}
	}
	return field
}

func (m *tagMapper) reverseLookup(itemType, zField string) string {
	for _, list := range m.lists {
		for _, tag := range list.names {
			s := list.specs[tag]
			if s.plain == zField {
				return tag
			}
			if s.plain != "" {
				continue
			}
			def := ""
			for _, e := range s.entries {
				if e.name == "__default" {
					def = e.types[0]
					continue
				}
				if e.name == "__exclude" {
					continue
				}
				if e.name == zField && hasType(e.types, itemType) {
					return tag
				}
			}
			excluded := false
			for _, e := range s.entries {
				if e.name == "__exclude" && hasType(e.types, itemType) {
					excluded = true
				}
			}
			if !excluded && def == zField {
				preventDefault := false
				for _, e := range s.entries {
					if e.name == "__default" || e.name == "__exclude" {
						if e.name == "__default" && strings.Contains(def, itemType) {
							preventDefault = true
						}
						continue
					}
					if hasType(e.types, itemType) {
						preventDefault = true
						break
					}
				}
				if !preventDefault {
					return tag
				}
			}
		}
	}
	return ""
}
