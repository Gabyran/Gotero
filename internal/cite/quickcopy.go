package cite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type QuickCopyFormat struct {
	Mode        string            `json:"mode"`
	ContentType string            `json:"contentType"`
	ID          string            `json:"id"`
	Locale      string            `json:"locale"`
	Options     map[string]string `json:"options,omitempty"`
}

func ParseQuickCopyFormat(setting string) (QuickCopyFormat, error) {
	var format QuickCopyFormat
	trimmed := strings.TrimSpace(setting)
	if trimmed == "" {
		return format, errors.New("cite: empty quick copy setting")
	}
	if strings.HasPrefix(trimmed, "{") {
		if err := json.Unmarshal([]byte(trimmed), &format); err != nil {
			return format, fmt.Errorf("cite: invalid quick copy setting: %w", err)
		}
		return format, nil
	}
	eq := strings.Index(trimmed, "=")
	if eq < 0 {
		return format, fmt.Errorf("cite: invalid quick copy setting %q", setting)
	}
	head := trimmed[:eq]
	format.ID = trimmed[eq+1:]
	if slash := strings.Index(head, "/"); slash >= 0 {
		format.Mode = head[:slash]
		format.ContentType = head[slash+1:]
	} else {
		format.Mode = head
	}
	if format.Mode != "bibliography" && format.Mode != "export" {
		return format, fmt.Errorf("cite: invalid quick copy mode %q", format.Mode)
	}
	return format, nil
}

type Content struct {
	Text string `json:"text"`
	HTML string `json:"html"`
}

type Clipboard interface {
	Write(ctx context.Context, content Content) error
}

type QuickCopy struct {
	Service       *Service
	Converter     *Converter
	DefaultLocale string
	Clipboard     Clipboard
}

func NewQuickCopy(service *Service, converter *Converter) *QuickCopy {
	return &QuickCopy{Service: service, Converter: converter, DefaultLocale: "en-US"}
}

func (q *QuickCopy) Content(ctx context.Context, setting string, items []map[string]any, modified bool) (*Content, error) {
	format, err := ParseQuickCopyFormat(setting)
	if err != nil {
		return nil, err
	}
	if format.Mode == "export" {
		return nil, errors.New("cite: export translators are not part of this module")
	}
	cslItems := make([]map[string]any, 0, len(items))
	for _, item := range items {
		data := item
		if nested, ok := item["data"].(map[string]any); ok && nested != nil {
			data = nested
		}
		if itemType, _ := data["itemType"].(string); itemType == "note" {
			continue
		}
		converted, err := q.Converter.ItemToCSL(item)
		if err != nil {
			return nil, err
		}
		cslItems = append(cslItems, converted)
	}
	if len(cslItems) == 0 {
		return nil, errors.New("cite: no items to copy")
	}
	locale := format.Locale
	if locale == "" {
		locale = q.DefaultLocale
	}
	engine, err := q.Service.Acquire(ctx, format.ID, locale, "html")
	if err != nil {
		return nil, err
	}
	if err := engine.Put(ctx, cslItems...); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(cslItems))
	for _, item := range cslItems {
		ids = append(ids, item["id"].(string))
	}

	if modified {
		html, err := engine.Citation(ctx, citationItems(ids), "html")
		if err != nil {
			return nil, err
		}
		text, err := engine.Citation(ctx, citationItems(ids), "text")
		if err != nil {
			return nil, err
		}
		return &Content{Text: text, HTML: html}, nil
	}

	htmlResult, err := engine.Bibliography(ctx, ids, "html")
	if err != nil {
		return nil, err
	}
	textResult, err := engine.Bibliography(ctx, ids, "text")
	if err != nil {
		return nil, err
	}
	content := &Content{Text: textResult.Output, HTML: htmlResult.Output}
	if format.ContentType == "html" {
		content.Text = content.HTML
	}
	return content, nil
}

func (q *QuickCopy) Copy(ctx context.Context, setting string, items []map[string]any, modified bool) (*Content, error) {
	if q.Clipboard == nil {
		return nil, errors.New("cite: no clipboard")
	}
	content, err := q.Content(ctx, setting, items, modified)
	if err != nil {
		return nil, err
	}
	if err := q.Clipboard.Write(ctx, *content); err != nil {
		return nil, err
	}
	return content, nil
}

func citationItems(ids []string) []CitationItem {
	items := make([]CitationItem, 0, len(ids))
	for _, id := range ids {
		items = append(items, CitationItem{ID: id})
	}
	return items
}

type MemoryClipboard struct {
	Last Content
}

func (m *MemoryClipboard) Write(ctx context.Context, content Content) error {
	m.Last = content
	return nil
}
