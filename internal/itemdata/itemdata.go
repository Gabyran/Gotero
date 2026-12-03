package itemdata

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"gotero/model"
)

type Attachment struct {
	LinkMode    string
	ContentType string
	Charset     string
	Filename    string
	Path        string
	MD5         string
	MTime       int64
}

type Annotation struct {
	Type     string
	Author   string
	Text     string
	Comment  string
	Color    string
	Page     string
	Sort     string
	Position string
	External bool
}

type Record struct {
	Key          string
	Type         string
	ParentKey    string
	Version      int
	Deleted      bool
	DateAdded    string
	DateModified string
	Title        string
	Fields       []model.Field
	Creators     []model.Creator
	Tags         []string
	TagTypes     map[string]int
	Collections  []string
	Relations    map[string][]string
	Note         string
	Attachment   Attachment
	Annotation   Annotation
}

var structural = map[string]bool{
	"key": true, "version": true, "itemType": true, "parentItem": true,
	"creators": true, "tags": true, "collections": true, "relations": true,
	"note": true, "dateAdded": true, "dateModified": true, "deleted": true,
	"linkMode": true, "contentType": true, "charset": true, "filename": true,
	"path": true, "lastRead": true, "mtime": true, "md5": true,
	"inPublications": true, "annotationType": true, "annotationAuthorName": true,
	"annotationText": true, "annotationComment": true, "annotationColor": true,
	"annotationPageLabel": true, "annotationSortIndex": true,
	"annotationPosition": true, "annotationIsExternal": true,
}

func Parse(data map[string]any) Record {
	r := Record{
		Key:          String(data["key"]),
		Type:         String(data["itemType"]),
		ParentKey:    String(data["parentItem"]),
		Version:      Int(data["version"]),
		Deleted:      Bool(data["deleted"]),
		DateAdded:    sqlTime(String(data["dateAdded"])),
		DateModified: sqlTime(String(data["dateModified"])),
		Note:         String(data["note"]),
		Attachment: Attachment{
			LinkMode:    String(data["linkMode"]),
			ContentType: String(data["contentType"]),
			Charset:     String(data["charset"]),
			Filename:    String(data["filename"]),
			Path:        String(data["path"]),
			MD5:         String(data["md5"]),
			MTime:       int64(Int(data["mtime"])),
		},
		Annotation: Annotation{
			Type:     String(data["annotationType"]),
			Author:   String(data["annotationAuthorName"]),
			Text:     String(data["annotationText"]),
			Comment:  String(data["annotationComment"]),
			Color:    String(data["annotationColor"]),
			Page:     String(data["annotationPageLabel"]),
			Sort:     String(data["annotationSortIndex"]),
			Position: String(data["annotationPosition"]),
			External: Bool(data["annotationIsExternal"]),
		},
	}
	for name, v := range data {
		if structural[name] || v == nil {
			continue
		}
		switch x := v.(type) {
		case string:
			r.Fields = append(r.Fields, model.Field{Name: name, Value: x})
		case bool, int, int64, float64, json.Number:
			r.Fields = append(r.Fields, model.Field{Name: name, Value: scalar(x)})
		}
	}
	r.Title = fieldOf(r.Fields, "title")
	for _, c := range list(data["creators"]) {
		m, ok := c.(map[string]any)
		if !ok {
			continue
		}
		last := String(m["lastName"])
		first := String(m["firstName"])
		name := String(m["name"])
		mode := 0
		if name != "" && last == "" {
			last, first, mode = name, "", 1
		}
		role := String(m["creatorType"])
		if role == "" {
			role = "author"
		}
		r.Creators = append(r.Creators, model.Creator{First: first, Last: last, Mode: mode, Role: role})
	}
	for _, t := range list(data["tags"]) {
		switch x := t.(type) {
		case string:
			r.Tags = append(r.Tags, x)
		case map[string]any:
			if tag := String(x["tag"]); tag != "" {
				r.Tags = append(r.Tags, tag)
				if typ := Int(x["type"]); typ != 0 {
					if r.TagTypes == nil {
						r.TagTypes = map[string]int{}
					}
					r.TagTypes[tag] = typ
				}
			}
		}
	}
	for _, c := range list(data["collections"]) {
		if key, ok := c.(string); ok {
			r.Collections = append(r.Collections, key)
		}
	}
	if rel, ok := data["relations"].(map[string]any); ok {
		r.Relations = make(map[string][]string, len(rel))
		for k, v := range rel {
			switch x := v.(type) {
			case string:
				if x != "" {
					r.Relations[k] = append(r.Relations[k], x)
				}
			case []any:
				for _, e := range x {
					if s := String(e); s != "" {
						r.Relations[k] = append(r.Relations[k], s)
					}
				}
			case []string:
				for _, e := range x {
					if e != "" {
						r.Relations[k] = append(r.Relations[k], e)
					}
				}
			default:
				if s := String(v); s != "" {
					r.Relations[k] = append(r.Relations[k], s)
				}
			}
		}
	}
	return r
}

func (r Record) Data() map[string]any {
	out := map[string]any{"itemType": r.Type}
	if r.Key != "" {
		out["key"] = r.Key
	}
	if r.Version != 0 {
		out["version"] = r.Version
	}
	if r.ParentKey != "" {
		out["parentItem"] = r.ParentKey
	}
	if r.DateAdded != "" {
		out["dateAdded"] = r.DateAdded
	}
	if r.DateModified != "" {
		out["dateModified"] = r.DateModified
	}
	if r.Deleted {
		out["deleted"] = true
	}
	for _, f := range r.Fields {
		if f.Name == "title" || f.Value == "" {
			continue
		}
		out[f.Name] = f.Value
	}
	if r.Title != "" {
		out["title"] = r.Title
	}
	if len(r.Creators) > 0 {
		creators := make([]any, 0, len(r.Creators))
		for _, c := range r.Creators {
			m := map[string]any{"creatorType": c.Role}
			if c.Mode == 1 || c.First == "" {
				m["name"] = c.Last
			} else {
				m["firstName"] = c.First
				m["lastName"] = c.Last
			}
			creators = append(creators, m)
		}
		out["creators"] = creators
	}
	if len(r.Tags) > 0 {
		tags := make([]any, 0, len(r.Tags))
		for _, t := range r.Tags {
			m := map[string]any{"tag": t}
			if typ := r.TagTypes[t]; typ != 0 {
				m["type"] = typ
			}
			tags = append(tags, m)
		}
		out["tags"] = tags
	}
	if len(r.Collections) > 0 {
		lists := make([]any, 0, len(r.Collections))
		for _, c := range r.Collections {
			lists = append(lists, c)
		}
		out["collections"] = lists
	}
	if len(r.Relations) > 0 {
		rel := make(map[string]any, len(r.Relations))
		for k, vals := range r.Relations {
			switch len(vals) {
			case 0:
			case 1:
				rel[k] = vals[0]
			default:
				list := make([]any, len(vals))
				for i, v := range vals {
					list[i] = v
				}
				rel[k] = list
			}
		}
		out["relations"] = rel
	}
	if r.Note != "" {
		out["note"] = r.Note
	}
	if r.Attachment.LinkMode != "" {
		out["linkMode"] = r.Attachment.LinkMode
	}
	if r.Attachment.ContentType != "" {
		out["contentType"] = r.Attachment.ContentType
	}
	if r.Attachment.Charset != "" {
		out["charset"] = r.Attachment.Charset
	}
	if r.Attachment.Filename != "" {
		out["filename"] = r.Attachment.Filename
	}
	if r.Attachment.LinkMode == "linked_file" && r.Attachment.Path != "" {
		out["path"] = r.Attachment.Path
	}
	if r.Attachment.MD5 != "" {
		out["md5"] = r.Attachment.MD5
	}
	if r.Attachment.MTime != 0 {
		out["mtime"] = r.Attachment.MTime
	}
	if r.Annotation.Type != "" {
		out["annotationType"] = r.Annotation.Type
		out["annotationAuthorName"] = r.Annotation.Author
		out["annotationText"] = r.Annotation.Text
		out["annotationComment"] = r.Annotation.Comment
		out["annotationColor"] = r.Annotation.Color
		out["annotationPageLabel"] = r.Annotation.Page
		out["annotationSortIndex"] = r.Annotation.Sort
		out["annotationPosition"] = r.Annotation.Position
		if r.Annotation.External {
			out["annotationIsExternal"] = true
		}
	}
	return out
}

func (r Record) AttachmentPath() string {
	if r.Attachment.Path != "" {
		return r.Attachment.Path
	}
	if r.Attachment.Filename != "" {
		return "storage:" + r.Attachment.Filename
	}
	return ""
}

func fieldOf(fields []model.Field, name string) string {
	for _, f := range fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func list(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	}
	return nil
}

func scalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return x.String()
	}
	return fmt.Sprint(v)
}

func String(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return scalar(v)
}

func Int(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	}
	return 0
}

func Bool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case int:
		return x != 0
	case json.Number:
		n, _ := x.Int64()
		return n != 0
	case string:
		return x == "1" || strings.EqualFold(x, "true")
	}
	return false
}

func sqlTime(v string) string {
	if len(v) >= 19 {
		return v[:19]
	}
	return v
}

func AnnotationTypeCode(name string) int {
	switch name {
	case "highlight":
		return 1
	case "note":
		return 2
	case "image":
		return 3
	case "ink":
		return 4
	case "underline":
		return 5
	case "text":
		return 6
	}
	return 0
}

func AnnotationTypeName(code int) string {
	switch code {
	case 1:
		return "highlight"
	case 2:
		return "note"
	case 3:
		return "image"
	case 4:
		return "ink"
	case 5:
		return "underline"
	case 6:
		return "text"
	}
	return ""
}
