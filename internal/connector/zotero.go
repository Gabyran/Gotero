package connector

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	LibraryTypeUser  = "user"
	LibraryTypeGroup = "group"

	ItemTypeNote       = "note"
	ItemTypeAttachment = "attachment"
)

type Library struct {
	ID            int    `json:"-"`
	Type          string `json:"type"`
	Name          string `json:"name"`
	Editable      bool   `json:"editable"`
	FilesEditable bool   `json:"filesEditable"`
}

func (l Library) TreeViewID() string {
	return "L" + strconv.Itoa(l.ID)
}

type LibraryRef struct {
	Type string `json:"type"`
	ID   int    `json:"id"`
	Name string `json:"name,omitempty"`
}

type Collection struct {
	Key       string `json:"key"`
	Version   int    `json:"version"`
	LibraryID int    `json:"-"`
	Name      string `json:"name"`

	ParentKey string `json:"-"`
	Level     int    `json:"-"`
	ID        int    `json:"-"`
}

func (c Collection) TreeViewID() string {
	return "C" + strconv.Itoa(c.ID)
}

type Target struct {
	Library    Library
	Collection *Collection
	Editable   bool
}

func (t Target) TreeViewID() string {
	if t.Collection != nil {
		return t.Collection.TreeViewID()
	}
	return t.Library.TreeViewID()
}

type Tag struct {
	Tag      string `json:"tag"`
	Type     int    `json:"type,omitempty"`
	NumItems int    `json:"-"`
}

type Creator struct {
	CreatorType string `json:"creatorType"`
	FirstName   string `json:"firstName,omitempty"`
	LastName    string `json:"lastName,omitempty"`
	Name        string `json:"name,omitempty"`
}

type Item struct {
	Key       string     `json:"key"`
	Version   int        `json:"version"`
	Library   LibraryRef `json:"library"`
	Data      ItemData   `json:"data"`
	DateAdded string     `json:"-"`
}

func (i Item) Title() string { return i.Data.Title }

func (i Item) IsTopLevel() bool { return i.Data.ParentItem == "" }

func (i Item) AttachmentContentType() string { return i.Data.ContentType }

type ItemData struct {
	Key          string         `json:"key,omitempty"`
	Version      int            `json:"version,omitempty"`
	ItemType     string         `json:"itemType,omitempty"`
	ParentItem   string         `json:"parentItem,omitempty"`
	Title        string         `json:"title,omitempty"`
	Creators     []Creator      `json:"creators,omitempty"`
	Tags         []Tag          `json:"tags,omitempty"`
	Collections  []string       `json:"collections,omitempty"`
	Relations    map[string]any `json:"relations,omitempty"`
	DateAdded    string         `json:"dateAdded,omitempty"`
	DateModified string         `json:"dateModified,omitempty"`
	Note         string         `json:"note,omitempty"`
	URL          string         `json:"url,omitempty"`
	AccessDate   string         `json:"accessDate,omitempty"`
	LinkMode     string         `json:"linkMode,omitempty"`
	ContentType  string         `json:"contentType,omitempty"`
	Filename     string         `json:"filename,omitempty"`
	MD5          string         `json:"md5,omitempty"`
	MTime        int64          `json:"mtime,omitempty"`

	Extra map[string]any `json:"-"`
}

func (d ItemData) Field(name string) string {
	switch name {
	case "title":
		return d.Title
	case "url":
		return d.URL
	case "note":
		return d.Note
	}
	if v, ok := d.Extra[name]; ok {
		switch v := v.(type) {
		case string:
			return v
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		case bool:
			return strconv.FormatBool(v)
		}
	}
	return ""
}

func (d *ItemData) SetField(name, value string) {
	switch name {
	case "title":
		d.Title = value
	case "url":
		d.URL = value
	case "note":
		d.Note = value
	default:
		if d.Extra == nil {
			d.Extra = map[string]any{}
		}
		d.Extra[name] = value
	}
}

func (d *ItemData) Clone() ItemData {
	c := *d
	c.Creators = append([]Creator(nil), d.Creators...)
	c.Tags = append([]Tag(nil), d.Tags...)
	c.Collections = append([]string(nil), d.Collections...)
	if d.Relations != nil {
		c.Relations = make(map[string]any, len(d.Relations))
		for k, v := range d.Relations {
			c.Relations[k] = v
		}
	}
	if d.Extra != nil {
		c.Extra = make(map[string]any, len(d.Extra))
		for k, v := range d.Extra {
			c.Extra[k] = v
		}
	}
	return c
}

var itemDataKnownFields = map[string]bool{
	"key": true, "version": true, "itemType": true, "parentItem": true, "title": true,
	"creators": true, "tags": true, "collections": true, "relations": true,
	"dateAdded": true, "dateModified": true, "note": true, "url": true,
	"accessDate": true, "linkMode": true, "contentType": true, "filename": true,
	"md5": true, "mtime": true,
}

func (d ItemData) MarshalJSON() ([]byte, error) {
	m := make(map[string]any, len(d.Extra)+18)
	for k, v := range d.Extra {
		if itemDataKnownFields[k] {
			continue
		}
		m[k] = v
	}
	if d.Key != "" {
		m["key"] = d.Key
	}
	if d.Version != 0 {
		m["version"] = d.Version
	}
	if d.ItemType != "" {
		m["itemType"] = d.ItemType
	}
	if d.ParentItem != "" {
		m["parentItem"] = d.ParentItem
	}
	if d.Title != "" {
		m["title"] = d.Title
	}
	if len(d.Creators) > 0 {
		m["creators"] = d.Creators
	}
	if len(d.Tags) > 0 {
		m["tags"] = d.Tags
	}
	if len(d.Collections) > 0 {
		m["collections"] = d.Collections
	}
	if len(d.Relations) > 0 {
		m["relations"] = d.Relations
	}
	if d.DateAdded != "" {
		m["dateAdded"] = d.DateAdded
	}
	if d.DateModified != "" {
		m["dateModified"] = d.DateModified
	}
	if d.Note != "" {
		m["note"] = d.Note
	}
	if d.URL != "" {
		m["url"] = d.URL
	}
	if d.AccessDate != "" {
		m["accessDate"] = d.AccessDate
	}
	if d.LinkMode != "" {
		m["linkMode"] = d.LinkMode
	}
	if d.ContentType != "" {
		m["contentType"] = d.ContentType
	}
	if d.Filename != "" {
		m["filename"] = d.Filename
	}
	if d.MD5 != "" {
		m["md5"] = d.MD5
	}
	if d.MTime != 0 {
		m["mtime"] = d.MTime
	}
	return json.Marshal(m)
}

func (d *ItemData) UnmarshalJSON(b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	*d = ItemData{}
	for k, v := range m {
		switch k {
		case "key":
			d.Key, _ = v.(string)
		case "version":
			if f, ok := v.(float64); ok {
				d.Version = int(f)
			}
		case "itemType":
			d.ItemType, _ = v.(string)
		case "parentItem":
			d.ParentItem, _ = v.(string)
		case "title":
			d.Title, _ = v.(string)
		case "creators":
			d.Creators = decodeInto[[]Creator](v)
		case "tags":
			d.Tags = decodeTags(v)
		case "collections":
			d.Collections = decodeInto[[]string](v)
		case "relations":
			d.Relations = decodeInto[map[string]any](v)
		case "dateAdded":
			d.DateAdded, _ = v.(string)
		case "dateModified":
			d.DateModified, _ = v.(string)
		case "note":
			d.Note, _ = v.(string)
		case "url":
			d.URL, _ = v.(string)
		case "accessDate":
			d.AccessDate, _ = v.(string)
		case "linkMode":
			d.LinkMode, _ = v.(string)
		case "contentType":
			d.ContentType, _ = v.(string)
		case "filename":
			d.Filename, _ = v.(string)
		case "md5":
			d.MD5, _ = v.(string)
		case "mtime":
			if f, ok := v.(float64); ok {
				d.MTime = int64(f)
			}
		default:
			if d.Extra == nil {
				d.Extra = map[string]any{}
			}
			d.Extra[k] = v
		}
	}
	return nil
}

func decodeInto[T any](v any) T {
	var out T
	b, err := json.Marshal(v)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func decodeTags(v any) []Tag {
	list, ok := v.([]any)
	if !ok {
		return decodeInto[[]Tag](v)
	}
	out := make([]Tag, 0, len(list))
	for _, entry := range list {
		switch x := entry.(type) {
		case string:
			if s := strings.TrimSpace(x); s != "" {
				out = append(out, Tag{Tag: s})
			}
		case map[string]any:
			tagStr, _ := x["tag"].(string)
			if tagStr == "" {
				tagStr, _ = x["name"].(string)
			}
			tagStr = strings.TrimSpace(tagStr)
			if tagStr == "" {
				continue
			}
			var typ int
			if f, ok := x["type"].(float64); ok {
				typ = int(f)
			}
			out = append(out, Tag{Tag: tagStr, Type: typ})
		}
	}
	return out
}

const keyChars = "23456789ABCDEFGHIJKLMNPQRSTUVWXYZ"

func nowSQL() string {
	return time.Now().UTC().Format("2006-01-02 15:04:05")
}

func treeViewIDKind(id string) (string, int, error) {
	if id == "" {
		return "", 0, fmt.Errorf("empty target")
	}
	kind := id[:1]
	n, err := strconv.Atoi(id[1:])
	if err != nil {
		return "", 0, fmt.Errorf("invalid target %q", id)
	}
	if kind != "L" && kind != "C" {
		return "", 0, fmt.Errorf("unsupported target type %q", kind)
	}
	return kind, n, nil
}

func splitTags(tags []string) []Tag {
	out := make([]Tag, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, Tag{Tag: t})
	}
	return out
}
