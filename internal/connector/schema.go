package connector

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gotero/internal/zschema"
)

type Schema struct {
	Version   string
	itemTypes []schemaItemType
	fields    []string
	once      sync.Once
}

type schemaItemType struct {
	ItemType     string
	Fields       []string
	CreatorTypes []string
}

type rawSchema struct {
	Version   json.RawMessage `json:"version"`
	ItemTypes []struct {
		ItemType string `json:"itemType"`
		Fields   []struct {
			Field string `json:"field"`
		} `json:"fields"`
		CreatorTypes []struct {
			CreatorType string `json:"creatorType"`
		} `json:"creatorTypes"`
	} `json:"itemTypes"`
}

func LoadSchema() (*Schema, error) {
	var raw rawSchema
	if err := json.Unmarshal(zschema.Raw(), &raw); err != nil {
		return nil, err
	}
	s := &Schema{Version: rawVersion(raw.Version)}
	seen := map[string]bool{}
	for _, it := range raw.ItemTypes {
		st := schemaItemType{ItemType: it.ItemType}
		for _, f := range it.Fields {
			st.Fields = append(st.Fields, f.Field)
			if !seen[f.Field] {
				seen[f.Field] = true
				s.fields = append(s.fields, f.Field)
			}
		}
		for _, ct := range it.CreatorTypes {
			st.CreatorTypes = append(st.CreatorTypes, ct.CreatorType)
		}
		s.itemTypes = append(s.itemTypes, st)
	}
	sort.Strings(s.fields)
	return s, nil
}

func rawVersion(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if unquoted, err := strconv.Unquote(trimmed); err == nil {
		return unquoted
	}
	return trimmed
}

func (s *Schema) ItemTypes() []string {
	out := make([]string, 0, len(s.itemTypes))
	for _, it := range s.itemTypes {
		out = append(out, it.ItemType)
	}
	return out
}

func (s *Schema) FieldNames() []string {
	return append([]string(nil), s.fields...)
}

func (s *Schema) FieldsFor(itemType string) ([]string, bool) {
	for _, it := range s.itemTypes {
		if it.ItemType == itemType {
			return append([]string(nil), it.Fields...), true
		}
	}
	return nil, false
}

func (s *Schema) CreatorTypesFor(itemType string) ([]string, bool) {
	for _, it := range s.itemTypes {
		if it.ItemType == itemType {
			return append([]string(nil), it.CreatorTypes...), true
		}
	}
	return nil, false
}

func (s *Schema) Raw() []byte { return zschema.Raw() }

var (
	schemaOnce   sync.Once
	schemaLoaded *Schema
	schemaErr    error
)

func DefaultSchema() (*Schema, error) {
	schemaOnce.Do(func() {
		schemaLoaded, schemaErr = LoadSchema()
	})
	return schemaLoaded, schemaErr
}
