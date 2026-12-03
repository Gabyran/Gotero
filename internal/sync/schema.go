package sync

import (
	"encoding/json"
	"fmt"
	"sort"
	"sync"

	"gotero/internal/zschema"
)

type schemaField struct {
	Field     string `json:"field"`
	BaseField string `json:"baseField"`
}

type schemaCreatorType struct {
	CreatorType string `json:"creatorType"`
	Primary     bool   `json:"primary"`
}

type schemaItemType struct {
	ItemType     string              `json:"itemType"`
	Fields       []schemaField       `json:"fields"`
	CreatorTypes []schemaCreatorType `json:"creatorTypes"`
}

type schemaDoc struct {
	Version   int              `json:"version"`
	ItemTypes []schemaItemType `json:"itemTypes"`
}

type Schema struct {
	Version   int
	itemTypes map[string]*schemaItemType
	fields    map[string]map[string]bool
	creators  map[string]map[string]bool
}

var (
	schemaOnce sync.Once
	schemaVal  *Schema
	schemaErr  error
)

func LoadSchema() (*Schema, error) {
	schemaOnce.Do(func() {
		var doc schemaDoc
		if err := json.Unmarshal(zschema.Raw(), &doc); err != nil {
			schemaErr = fmt.Errorf("parse embedded schema: %w", err)
			return
		}
		s := &Schema{
			Version:   doc.Version,
			itemTypes: make(map[string]*schemaItemType, len(doc.ItemTypes)),
			fields:    make(map[string]map[string]bool, len(doc.ItemTypes)),
			creators:  make(map[string]map[string]bool, len(doc.ItemTypes)),
		}
		for i := range doc.ItemTypes {
			t := &doc.ItemTypes[i]
			s.itemTypes[t.ItemType] = t
			f := make(map[string]bool, len(t.Fields)+2)
			for _, fld := range t.Fields {
				f[fld.Field] = true
				if fld.BaseField != "" {
					f[fld.BaseField] = true
				}
			}
			s.fields[t.ItemType] = f
			c := make(map[string]bool, len(t.CreatorTypes))
			for _, ct := range t.CreatorTypes {
				c[ct.CreatorType] = true
			}
			s.creators[t.ItemType] = c
		}
		schemaVal = s
	})
	return schemaVal, schemaErr
}

func MustSchema() *Schema {
	s, err := LoadSchema()
	if err != nil {
		panic(err)
	}
	return s
}

func (s *Schema) HasItemType(itemType string) bool {
	_, ok := s.itemTypes[itemType]
	return ok
}

func (s *Schema) ItemTypes() []string {
	types := make([]string, 0, len(s.itemTypes))
	for t := range s.itemTypes {
		types = append(types, t)
	}
	sort.Strings(types)
	return types
}

var structuralFields = map[string]bool{
	"key": true, "version": true, "itemType": true, "parentItem": true,
	"creators": true, "tags": true, "collections": true, "relations": true,
	"note": true, "dateAdded": true, "dateModified": true, "deleted": true,
	"linkMode": true, "contentType": true, "charset": true, "filename": true,
	"path": true, "lastRead": true, "mtime": true, "md5": true,
	"inPublications": true, "annotationType": true, "annotationAuthorName": true,
	"annotationText": true, "annotationComment": true, "annotationColor": true,
	"annotationPageLabel": true, "annotationSortIndex": true, "annotationPosition": true,
	"annotationIsExternal": true,
}

func (s *Schema) ValidateItem(data map[string]any) error {
	itemType := stringField(data, "itemType")
	if itemType == "" {
		return fmt.Errorf("item: missing itemType")
	}
	fields, ok := s.fields[itemType]
	if !ok {
		return fmt.Errorf("item: unknown itemType %q", itemType)
	}
	for name := range data {
		if structuralFields[name] || fields[name] {
			continue
		}
		return fmt.Errorf("item type %q: unknown field %q", itemType, name)
	}
	if raw, ok := data["creators"]; ok {
		list, ok := raw.([]any)
		if !ok {
			return fmt.Errorf("item type %q: creators must be an array", itemType)
		}
		allowed := s.creators[itemType]
		for i, c := range list {
			m, ok := c.(map[string]any)
			if !ok {
				return fmt.Errorf("item type %q: creator %d must be an object", itemType, i)
			}
			ct := stringField(m, "creatorType")
			if ct == "" {
				ct = "author"
			}
			if !allowed[ct] {
				return fmt.Errorf("item type %q: invalid creatorType %q", itemType, ct)
			}
		}
	}
	if itemType == "attachment" {
		switch stringField(data, "linkMode") {
		case "", "imported_file", "imported_url", "linked_file", "linked_url", "embedded_image":
		default:
			return fmt.Errorf("attachment: invalid linkMode %q", stringField(data, "linkMode"))
		}
	}
	return nil
}

func (s *Schema) ValidateObject(objectType ObjectType, data map[string]any) error {
	if objectType == TypeItem {
		return s.ValidateItem(data)
	}
	return nil
}
