package native

import (
	"crypto/rand"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"gotero/internal/translate"
	"gotero/internal/zschema"
)

const keyAlphabet = "23456789ABCDEFGHIJKLMNPQRSTUVWXYZ"

func NewKey() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	for i, b := range buf {
		buf[i] = keyAlphabet[int(b)%len(keyAlphabet)]
	}
	return string(buf)
}

var (
	schemaOnce   sync.Once
	schema       *zschema.Schema
	creatorTypes map[string]bool
)

func Schema() *zschema.Schema {
	schemaOnce.Do(func() {
		s, err := zschema.Load()
		if err != nil {
			panic(err)
		}
		schema = s
		creatorTypes = map[string]bool{}
		for _, t := range s.TypeNames() {
			for _, c := range s.CreatorTypes(t) {
				creatorTypes[c] = true
			}
		}
	})
	return schema
}

func stringValue(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case string:
		return x, true
	case bool:
		if !x {
			return "", false
		}
		return "true", true
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", x), "0"), "."), true
	case int:
		return fmt.Sprint(x), true
	case int64:
		return fmt.Sprint(x), true
	}
	return fmt.Sprint(v), true
}

func APIJSON(item map[string]any) []translate.Item {
	s := Schema()
	itemType, _ := item["itemType"].(string)
	if s.Type(itemType) == nil {
		itemType = "webpage"
	}
	parent := translate.Item{"key": NewKey(), "version": 0, "itemType": itemType}
	out := []translate.Item{parent}
	names := make([]string, 0, len(item))
	for name := range item {
		names = append(names, name)
	}
	sort.Strings(names)
	var based []string
	for _, name := range names {
		val := item[name]
		switch name {
		case "itemType", "complete", "itemID", "attachments", "seeAlso":
			continue
		case "creators":
			list, _ := val.([]any)
			creators := []any{}
			for _, raw := range list {
				c, _ := raw.(map[string]any)
				first, _ := c["firstName"].(string)
				last, _ := c["lastName"].(string)
				if first == "" && last == "" {
					if n, _ := c["name"].(string); n != "" {
						last = n
					} else {
						continue
					}
				}
				role, _ := c["creatorType"].(string)
				if !creatorTypes[role] {
					role = "author"
				}
				mode, _ := stringValue(c["fieldMode"])
				if first == "" || mode == "1" {
					creators = append(creators, map[string]any{"name": last, "creatorType": role})
				} else {
					creators = append(creators, map[string]any{"firstName": first, "lastName": last, "creatorType": role})
				}
			}
			parent["creators"] = creators
		case "tags":
			list, _ := val.([]any)
			tags := []any{}
			for _, raw := range list {
				tag := ""
				switch t := raw.(type) {
				case string:
					tag = t
				case map[string]any:
					tag, _ = t["tag"].(string)
					if tag == "" {
						tag, _ = t["name"].(string)
					}
				default:
					tag, _ = stringValue(raw)
				}
				if tag == "" {
					continue
				}
				tags = append(tags, map[string]any{"tag": tag, "type": 1})
			}
			parent["tags"] = tags
		case "notes":
			list, _ := val.([]any)
			for _, raw := range list {
				note := ""
				switch n := raw.(type) {
				case string:
					note = n
				case map[string]any:
					note, _ = n["note"].(string)
				}
				if note == "" {
					continue
				}
				out = append(out, translate.Item{"itemType": "note", "parentItem": parent["key"], "note": note})
			}
		default:
			if name == "note" && itemType == "note" {
				if text, ok := val.(string); ok {
					parent["note"] = text
				}
				continue
			}
			if name == "version" {
				if _, isNumber := val.(string); !isNumber {
					continue
				}
				if target := "versionNumber"; s.ValidField(itemType, target) {
					if text, _ := val.(string); text != "" {
						if existing, _ := parent[target].(string); existing == "" {
							parent[target] = text
						}
					}
				}
				continue
			}
			if !s.IsField(name) && s.FieldForBase(itemType, name) == "" {
				continue
			}
			text, ok := stringValue(val)
			if !ok {
				continue
			}
			if s.ValidField(itemType, name) {
				if name == "accessDate" && text == "CURRENT_TIMESTAMP" {
					text = time.Now().UTC().Format("2006-01-02T15:04:05Z")
				}
				parent[name] = text
				continue
			}
			if s.FieldForBase(itemType, name) != "" {
				based = append(based, name)
			}
		}
	}
	for _, name := range based {
		text, _ := stringValue(item[name])
		target := s.FieldForBase(itemType, name)
		if existing, _ := parent[target].(string); existing == "" {
			parent[target] = text
		}
	}
	return out
}

func APIJSONAll(items []map[string]any) []translate.Item {
	out := []translate.Item{}
	for _, item := range items {
		out = append(out, APIJSON(item)...)
	}
	return out
}

func APIJSONWithAttachments(item map[string]any) ([]translate.Item, []translate.Attachment) {
	items := APIJSON(item)
	if len(items) == 0 {
		return items, nil
	}
	key, _ := items[0]["key"].(string)
	return items, itemAttachments(key, item["attachments"])
}

func APIJSONAllWithAttachments(items []map[string]any) ([]translate.Item, []translate.Attachment) {
	out := []translate.Item{}
	var atts []translate.Attachment
	for _, item := range items {
		its, a := APIJSONWithAttachments(item)
		out = append(out, its...)
		atts = append(atts, a...)
	}
	return out, atts
}

func itemAttachments(parentKey string, raw any) []translate.Attachment {
	list, _ := raw.([]any)
	var out []translate.Attachment
	for _, entry := range list {
		att := translate.Attachment{ParentKey: parentKey}
		switch v := entry.(type) {
		case string:
			att.Path = strings.TrimSpace(v)
		case map[string]any:
			att.Title = firstText(v, "title")
			att.Path = firstText(v, "path", "localPath")
			att.URL = firstText(v, "url")
			att.MimeType = firstText(v, "mimeType", "contentType")
		default:
			continue
		}
		if att.Path == "" && att.URL == "" {
			continue
		}
		out = append(out, att)
	}
	return out
}

func firstText(item map[string]any, names ...string) string {
	for _, name := range names {
		if text, ok := item[name].(string); ok {
			if text = strings.TrimSpace(text); text != "" {
				return text
			}
		}
	}
	return ""
}
