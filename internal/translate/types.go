package translate

import (
	"context"
	"encoding/json"
	"errors"
)

type Item map[string]any

type Metadata = json.RawMessage

type Ref struct {
	TranslatorID   string `json:"translatorID"`
	Label          string `json:"label"`
	TranslatorType int    `json:"translatorType"`
}

type ImportOptions struct {
	TranslatorID      string
	Filename          string
	KeepCitationKeys  bool
	KeepUnknownFields bool
}

type ImportResult struct {
	Items       []Item       `json:"items"`
	Collections []Collection `json:"collections"`
	Attachments []Attachment `json:"attachments,omitempty"`
	Translator  *Ref         `json:"translator"`
	Candidates  []Ref        `json:"candidates"`
}

type Attachment struct {
	ParentKey string `json:"parentKey"`
	Title     string `json:"title,omitempty"`
	Path      string `json:"path,omitempty"`
	URL       string `json:"url,omitempty"`
	MimeType  string `json:"mimeType,omitempty"`
}

type Collection struct {
	ID       int64        `json:"id,omitempty"`
	Name     string       `json:"name"`
	Items    []string     `json:"items,omitempty"`
	Children []Collection `json:"children,omitempty"`
}

type ExportOptions struct {
	TranslatorID   string
	DisplayOptions map[string]any
	Collections    []Collection
}

type ExportResult struct {
	Data       []byte
	Translator *Ref
}

type LookupResult struct {
	Identifier  map[string]string `json:"identifier"`
	Items       []Item            `json:"items"`
	Translators []Ref             `json:"translators"`
}

var (
	ErrNoTranslator      = errors.New("translate: no translator detected")
	ErrNoIdentifier      = errors.New("translate: no identifier found")
	ErrUnknownTranslator = errors.New("translate: unknown translator")
)

type Bridge interface {
	Call(ctx context.Context, method string, params any, result any) error
}
