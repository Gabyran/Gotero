package sync

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

type LibraryType string

const (
	UserLibrary  LibraryType = "user"
	GroupLibrary LibraryType = "group"
)

type Library struct {
	Type LibraryType
	ID   int64
}

func (l Library) Prefix() string {
	if l.Type == GroupLibrary {
		return fmt.Sprintf("groups/%d", l.ID)
	}
	return fmt.Sprintf("users/%d", l.ID)
}

func (l Library) IsUser() bool {
	return l.Type != GroupLibrary
}

func (l Library) String() string {
	return l.Prefix()
}

type ObjectType string

const (
	TypeItem       ObjectType = "item"
	TypeCollection ObjectType = "collection"
	TypeSearch     ObjectType = "search"
	TypeSetting    ObjectType = "setting"
)

func (t ObjectType) Plural() string {
	switch t {
	case TypeItem:
		return "items"
	case TypeCollection:
		return "collections"
	case TypeSearch:
		return "searches"
	}
	return string(t) + "s"
}

func (t ObjectType) KeyParam() string {
	return string(t) + "Key"
}

type Object struct {
	Key     string
	Version int
	Synced  bool
	Data    map[string]any
}

type RemoteObject struct {
	Key     string         `json:"key"`
	Version int            `json:"version"`
	Library *RemoteLibrary `json:"library,omitempty"`
	Meta    map[string]any `json:"meta,omitempty"`
	Links   map[string]any `json:"links,omitempty"`
	Data    map[string]any `json:"data"`
}

type RemoteLibrary struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type Setting struct {
	Value   any
	Version int
	Synced  bool
}

type Deleted struct {
	Collections []string `json:"collections"`
	Searches    []string `json:"searches"`
	Items       []string `json:"items"`
	Tags        []string `json:"tags"`
}

func (d *Deleted) Count() int {
	if d == nil {
		return 0
	}
	return len(d.Collections) + len(d.Searches) + len(d.Items) + len(d.Tags)
}

type ObjectFailure struct {
	Key     string          `json:"key"`
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type UploadResult struct {
	Successful []RemoteObject  `json:"successful"`
	Unchanged  []string        `json:"unchanged"`
	Failed     []ObjectFailure `json:"failed"`
}

type KeyInfo struct {
	UserID   int64          `json:"userID"`
	Username string         `json:"username"`
	Access   map[string]any `json:"access"`
}

func (k *KeyInfo) userAccess() map[string]any {
	if k == nil {
		return nil
	}
	m, _ := k.Access["user"].(map[string]any)
	return m
}

func (k *KeyInfo) CanWrite(lib Library) bool {
	m := k.userAccess()
	if m == nil {
		return false
	}
	if lib.IsUser() {
		v, _ := m["write"].(bool)
		return v
	}
	groups, _ := k.Access["groups"].(map[string]any)
	if groups == nil {
		return false
	}
	if all, ok := groups["all"].(map[string]any); ok {
		v, _ := all["write"].(bool)
		return v
	}
	if own, ok := groups[strconv.FormatInt(lib.ID, 10)].(map[string]any); ok {
		v, _ := own["write"].(bool)
		return v
	}
	return false
}

func (k *KeyInfo) CanUseFiles(lib Library) bool {
	m := k.userAccess()
	if m == nil {
		return false
	}
	if lib.IsUser() {
		v, _ := m["files"].(bool)
		return v
	}
	groups, _ := k.Access["groups"].(map[string]any)
	if groups == nil {
		return false
	}
	if all, ok := groups["all"].(map[string]any); ok {
		v, _ := all["write"].(bool)
		return v
	}
	if own, ok := groups[strconv.FormatInt(lib.ID, 10)].(map[string]any); ok {
		v, _ := own["write"].(bool)
		return v
	}
	return false
}

type AttachmentInfo struct {
	LinkMode    string
	ContentType string
	Charset     string
	Filename    string
	MD5         string
	MTime       int64
}

func IsFileAttachment(data map[string]any) bool {
	switch stringField(data, "linkMode") {
	case "imported_file", "imported_url":
		return true
	}
	return false
}

func GetAttachmentInfo(data map[string]any) (AttachmentInfo, bool) {
	if !IsFileAttachment(data) {
		return AttachmentInfo{}, false
	}
	return AttachmentInfo{
		LinkMode:    stringField(data, "linkMode"),
		ContentType: stringField(data, "contentType"),
		Charset:     stringField(data, "charset"),
		Filename:    stringField(data, "filename"),
		MD5:         stringField(data, "md5"),
		MTime:       intField(data, "mtime"),
	}, true
}

func stringField(data map[string]any, name string) string {
	v, ok := data[name]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return ""
}

func intField(data map[string]any, name string) int64 {
	v, ok := data[name]
	if !ok || v == nil {
		return 0
	}
	switch x := v.(type) {
	case int:
		return int64(x)
	case int64:
		return x
	case float64:
		return int64(x)
	case json.Number:
		n, err := x.Int64()
		if err == nil {
			return n
		}
		f, err := x.Float64()
		if err == nil {
			return int64(f)
		}
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		if err == nil {
			return n
		}
	}
	return 0
}

func boolField(data map[string]any, name string) bool {
	v, ok := data[name]
	if !ok {
		return false
	}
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
