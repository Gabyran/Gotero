package cite

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"gotero/internal/zschema"
)

//go:embed data/dateFormats.json
var dateFormatsJSON []byte

type itemTypeSchema struct {
	ItemType     string              `json:"itemType"`
	Fields       []fieldSchema       `json:"fields"`
	CreatorTypes []creatorTypeSchema `json:"creatorTypes"`
}

type fieldSchema struct {
	Field     string `json:"field"`
	BaseField string `json:"baseField"`
}

type creatorTypeSchema struct {
	CreatorType string `json:"creatorType"`
	Primary     bool   `json:"primary"`
}

type cslSchemaPart struct {
	Types  map[string][]string `json:"types"`
	Fields cslFields           `json:"fields"`
	Names  map[string]string   `json:"names"`
}

type cslFields struct {
	Text map[string][]string `json:"text"`
	Date map[string]string   `json:"date"`
}

type zoteroSchema struct {
	ItemTypes []itemTypeSchema `json:"itemTypes"`
	CSL       cslSchemaPart    `json:"csl"`
}

type schema struct {
	typeToCSL      map[string]string
	textFields     map[string][]string
	textOrder      []string
	dateFields     map[string]string
	dateOrder      []string
	nameToCSL      map[string]string
	fieldToCSL     map[string]string
	primaryCreator map[string]string
	baseToSpecific map[string]map[string]string
}

var (
	globalSchema *schema
	schemaOnce   sync.Once
	schemaErr    error
)

func getSchema() (*schema, error) {
	schemaOnce.Do(func() {
		globalSchema, schemaErr = loadSchema(zschema.Raw())
	})
	return globalSchema, schemaErr
}

func loadSchema(raw []byte) (*schema, error) {
	var parsed zoteroSchema
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("cite: parse schema: %w", err)
	}
	if len(parsed.ItemTypes) == 0 {
		return nil, fmt.Errorf("cite: schema has no item types")
	}
	s := &schema{
		typeToCSL:      make(map[string]string, len(parsed.ItemTypes)),
		textFields:     parsed.CSL.Fields.Text,
		dateFields:     parsed.CSL.Fields.Date,
		nameToCSL:      parsed.CSL.Names,
		fieldToCSL:     make(map[string]string),
		primaryCreator: make(map[string]string, len(parsed.ItemTypes)),
		baseToSpecific: make(map[string]map[string]string, len(parsed.ItemTypes)),
	}
	for cslType, zoteroTypes := range parsed.CSL.Types {
		for _, zoteroType := range zoteroTypes {
			s.typeToCSL[zoteroType] = cslType
		}
	}
	textOrder, err := orderedObjectKeys(raw, "csl", "fields", "text")
	if err != nil {
		return nil, err
	}
	s.textOrder = textOrder
	dateOrder, err := orderedObjectKeys(raw, "csl", "fields", "date")
	if err != nil {
		return nil, err
	}
	s.dateOrder = dateOrder

	for cslField, zoteroFields := range parsed.CSL.Fields.Text {
		for _, zoteroField := range zoteroFields {
			s.fieldToCSL[zoteroField] = cslField
		}
	}
	for cslField, zoteroField := range parsed.CSL.Fields.Date {
		s.fieldToCSL[zoteroField] = cslField
	}

	for _, itemType := range parsed.ItemTypes {
		specific := make(map[string]string)
		for _, field := range itemType.Fields {
			if field.BaseField != "" {
				specific[field.BaseField] = field.Field
			}
		}
		s.baseToSpecific[itemType.ItemType] = specific
		for _, creator := range itemType.CreatorTypes {
			if creator.Primary {
				s.primaryCreator[itemType.ItemType] = creator.CreatorType
				break
			}
		}
	}
	return s, nil
}

func orderedObjectKeys(raw []byte, path ...string) ([]string, error) {
	current := json.RawMessage(raw)
	for _, key := range path {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(current, &object); err != nil {
			return nil, fmt.Errorf("cite: parse schema: %w", err)
		}
		next, ok := object[key]
		if !ok {
			return nil, fmt.Errorf("cite: schema path %v not found", path)
		}
		current = next
	}
	dec := json.NewDecoder(bytes.NewReader(current))
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("cite: parse schema: %w", err)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("cite: parse schema: %w", err)
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("cite: schema path %v is not an object", path)
		}
		keys = append(keys, key)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("cite: parse schema: %w", err)
		}
	}
	return keys, nil
}

func (s *schema) cslType(itemType string) (string, bool) {
	cslType, ok := s.typeToCSL[itemType]
	return cslType, ok
}

func (s *schema) specificField(itemType, baseField string) string {
	if specific, ok := s.baseToSpecific[itemType][baseField]; ok {
		return specific
	}
	return ""
}
