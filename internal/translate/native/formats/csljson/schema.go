package csljson

import (
	"bytes"
	"encoding/json"
	"sync"

	"gotero/internal/translate/native"
	"gotero/internal/zschema"
)

type cslSchema struct {
	types      map[string][]string
	text       map[string][]string
	textOrder  []string
	date       map[string]string
	dateOrder  []string
	names      map[string]string
	namesOrder []string
}

var (
	schemaOnce sync.Once
	csl        *cslSchema
)

func schema() *cslSchema {
	schemaOnce.Do(func() {
		s := native.Schema()
		c := &cslSchema{
			types: s.CSL.Types,
			text:  map[string][]string{},
			date:  map[string]string{},
			names: map[string]string{},
		}
		if fields, ok := s.CSL.Fields["text"].(map[string]any); ok {
			for variable, raw := range fields {
				list, _ := raw.([]any)
				names := make([]string, 0, len(list))
				for _, entry := range list {
					if name, ok := entry.(string); ok {
						names = append(names, name)
					}
				}
				c.text[variable] = names
			}
		}
		if fields, ok := s.CSL.Fields["date"].(map[string]any); ok {
			for variable, raw := range fields {
				if name, ok := raw.(string); ok {
					c.date[variable] = name
				}
			}
		}
		for creatorType, cslType := range s.CSL.Names {
			c.names[creatorType] = cslType
		}
		c.textOrder = objectKeys(zschema.Raw(), "csl", "fields", "text")
		c.dateOrder = objectKeys(zschema.Raw(), "csl", "fields", "date")
		c.namesOrder = objectKeys(zschema.Raw(), "csl", "names")
		csl = c
	})
	return csl
}

func objectKeys(raw []byte, path ...string) []string {
	cur := json.RawMessage(raw)
	for _, name := range path {
		var object map[string]json.RawMessage
		if json.Unmarshal(cur, &object) != nil {
			return nil
		}
		cur = object[name]
	}
	decoder := json.NewDecoder(bytes.NewReader(cur))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil
	}
	var keys []string
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return keys
		}
		if key, ok := token.(string); ok {
			keys = append(keys, key)
		}
		var skip json.RawMessage
		if decoder.Decode(&skip) != nil {
			return keys
		}
	}
	return keys
}

func (c *cslSchema) cslType(itemType string) string {
	return native.Schema().CSLType(itemType)
}

func (c *cslSchema) zoteroTypes(cslType string) []string {
	return c.types[cslType]
}

func (c *cslSchema) creatorVariable(creatorType, primary string) string {
	if name, ok := c.names[creatorType]; ok {
		return name
	}
	if creatorType == primary {
		return "author"
	}
	return ""
}

func (c *cslSchema) isDateVariable(variable string) bool {
	_, ok := c.date[variable]
	return ok
}

func (c *cslSchema) isNameVariable(variable string) bool {
	for _, name := range c.names {
		if name == variable {
			return true
		}
	}
	return false
}
