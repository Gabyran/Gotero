package csljson

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
)

type jsonKV struct {
	key   string
	value any
}

type jsonObj []jsonKV

var nameKeyOrder = []string{
	"family",
	"given",
	"non-dropping-particle",
	"suffix",
	"dropping-particle",
	"literal",
}

var dateKeyOrder = []string{"date-parts", "season", "literal", "raw"}

func orderedObject(value any, order []string) jsonObj {
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	out := jsonObj{}
	for _, key := range order {
		entry, ok := object[key]
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, jsonKV{key, entry})
	}
	var rest []string
	for key := range object {
		if !seen[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	for _, key := range rest {
		out = append(out, jsonKV{key, object[key]})
	}
	return out
}

func nameList(value any) []any {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(list))
	for _, entry := range list {
		if object, ok := entry.(map[string]any); ok {
			out = append(out, orderedObject(object, nameKeyOrder))
			continue
		}
		out = append(out, entry)
	}
	return out
}

func dateObject(value any) any {
	if object, ok := value.(map[string]any); ok {
		return orderedObject(object, dateKeyOrder)
	}
	return value
}

func encodeJSON(value any) []byte {
	var buf bytes.Buffer
	writeJSON(&buf, value, 0)
	return buf.Bytes()
}

func writeJSON(buf *bytes.Buffer, value any, level int) {
	switch typed := value.(type) {
	case nil:
		buf.WriteString("null")
	case jsonObj:
		if len(typed) == 0 {
			buf.WriteString("{}")
			return
		}
		buf.WriteString("{\n")
		for i, entry := range typed {
			writeIndent(buf, level+1)
			buf.Write(quoteString(entry.key))
			buf.WriteString(": ")
			writeJSON(buf, entry.value, level+1)
			if i < len(typed)-1 {
				buf.WriteString(",")
			}
			buf.WriteString("\n")
		}
		writeIndent(buf, level)
		buf.WriteString("}")
	case []any:
		if len(typed) == 0 {
			buf.WriteString("[]")
			return
		}
		buf.WriteString("[\n")
		for i, entry := range typed {
			writeIndent(buf, level+1)
			writeJSON(buf, entry, level+1)
			if i < len(typed)-1 {
				buf.WriteString(",")
			}
			buf.WriteString("\n")
		}
		writeIndent(buf, level)
		buf.WriteString("]")
	case string:
		buf.Write(quoteString(typed))
	case bool:
		if typed {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case int:
		buf.WriteString(strconv.Itoa(typed))
	case int64:
		buf.WriteString(strconv.FormatInt(typed, 10))
	case float64:
		buf.WriteString(strconv.FormatFloat(typed, 'f', -1, 64))
	case json.Number:
		buf.WriteString(typed.String())
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			buf.WriteString("null")
			return
		}
		buf.Write(encoded)
	}
}

func writeIndent(buf *bytes.Buffer, level int) {
	for i := 0; i < level; i++ {
		buf.WriteString("\t")
	}
}

func quoteString(value string) []byte {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return []byte(`""`)
	}
	out := buf.Bytes()
	return out[:len(out)-1]
}
