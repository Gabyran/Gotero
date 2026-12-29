package native

import (
	"context"
	"sort"
	"strings"
	"sync"

	"gotero/internal/translate"
)

const (
	TypeImport = 1
	TypeExport = 2
	TypeSearch = 8
)

type ImportInput struct {
	Text              string
	Filename          string
	KeepCitationKeys  bool
	KeepUnknownFields bool
}

type ImportOutput struct {
	Items       []translate.Item
	Collections []translate.Collection
	Attachments []translate.Attachment
}

type ExportInput struct {
	Items       []translate.Item
	Options     map[string]any
	Collections []translate.Collection
}

type Format struct {
	ID             string
	Label          string
	Target         string
	Priority       int
	DisplayOptions map[string]any
	ConfigOptions  map[string]any
	Detect         func(text string) bool
	Import         func(ctx context.Context, in ImportInput) (*ImportOutput, error)
	Export         func(ctx context.Context, in ExportInput) (string, error)
}

func (f Format) Type() int {
	t := 0
	if f.Import != nil {
		t |= TypeImport
	}
	if f.Export != nil {
		t |= TypeExport
	}
	return t
}

func (f Format) Ref() *translate.Ref {
	return &translate.Ref{TranslatorID: f.ID, Label: f.Label, TranslatorType: f.Type()}
}

type Fetcher interface {
	Do(ctx context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error)
}

type Search struct {
	ID       string
	Label    string
	Priority int
	Accepts  func(identifier map[string]string) bool
	Lookup   func(ctx context.Context, fetch Fetcher, identifier map[string]string) ([]translate.Item, error)
}

func (s Search) Ref() translate.Ref {
	return translate.Ref{TranslatorID: s.ID, Label: s.Label, TranslatorType: TypeSearch}
}

var (
	mu       sync.RWMutex
	formats  = map[string]Format{}
	searches = map[string]Search{}
)

func Register(f Format) {
	if f.ID == "" {
		panic("native: format without id")
	}
	mu.Lock()
	defer mu.Unlock()
	if _, dup := formats[f.ID]; dup {
		panic("native: duplicate format " + f.ID)
	}
	formats[f.ID] = f
}

func RegisterSearch(s Search) {
	if s.ID == "" {
		panic("native: search without id")
	}
	mu.Lock()
	defer mu.Unlock()
	if _, dup := searches[s.ID]; dup {
		panic("native: duplicate search " + s.ID)
	}
	searches[s.ID] = s
}

func Formats() []Format {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Format, 0, len(formats))
	for _, f := range formats {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].Label < out[j].Label
	})
	return out
}

func FormatByID(id string) (Format, bool) {
	mu.RLock()
	defer mu.RUnlock()
	f, ok := formats[id]
	return f, ok
}

func Searches() []Search {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Search, 0, len(searches))
	for _, s := range searches {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].Label < out[j].Label
	})
	return out
}

func detectFormats(text, filename string) []Format {
	var found []Format
	for _, f := range Formats() {
		if f.Import == nil || f.Detect == nil {
			continue
		}
		if f.Detect(text) {
			found = append(found, f)
		}
	}
	ext := ""
	if i := strings.LastIndex(filename, "."); i >= 0 {
		ext = strings.ToLower(filename[i+1:])
	}
	if ext == "" {
		return found
	}
	var preferred, rest []Format
	for _, f := range found {
		match := false
		for _, t := range strings.FieldsFunc(strings.ToLower(f.Target), func(r rune) bool { return r == ',' || r == ' ' }) {
			if t == ext {
				match = true
			}
		}
		if match {
			preferred = append(preferred, f)
		} else {
			rest = append(rest, f)
		}
	}
	return append(preferred, rest...)
}
