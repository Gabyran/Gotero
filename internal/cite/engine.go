package cite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

type Runtime interface {
	Call(ctx context.Context, request map[string]any) (json.RawMessage, error)
}

type Service struct {
	Styles  *StyleManager
	Locales LocaleStore
	Runtime Runtime

	OmitVariables func(styleID string) []string

	mu      sync.Mutex
	engines map[string]*Engine
}

func (s *Service) call(ctx context.Context, request map[string]any) (json.RawMessage, error) {
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	normalized := make(map[string]any, len(request))
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return nil, err
	}
	return s.Runtime.Call(ctx, normalized)
}

func NewService(styles *StyleManager, locales LocaleStore, runtime Runtime) *Service {
	return &Service{
		Styles:  styles,
		Locales: locales,
		Runtime: runtime,
		engines: make(map[string]*Engine),
	}
}

type Engine struct {
	service *Service
	handle  string
	styleID string
	locale  string
	format  string

	mu              sync.Mutex
	ready           bool
	styleClass      string
	hasBibliography bool
	items           map[string]map[string]any
	order           []string
}

func (s *Service) Acquire(ctx context.Context, styleID, locale, format string) (*Engine, error) {
	if styleID == "" {
		return nil, errors.New("cite: style id is required")
	}
	if format == "" {
		format = "text"
	}
	resolved, err := s.Styles.Resolve(ctx, styleID, locale)
	if err != nil {
		return nil, err
	}
	bundle, resolvedLocale := localeBundle(s.Locales, resolved.Locale, resolved.Independent.DefaultLocale)
	if bundle == nil {
		return nil, fmt.Errorf("cite: no locale available for %s", resolved.Locale)
	}
	key := styleID + "\x00" + resolvedLocale + "\x00" + fmt.Sprint(resolved.UppercaseSubtitles) + "\x00" + fmt.Sprint(resolved.ForceLocale)
	s.mu.Lock()
	defer s.mu.Unlock()
	if engine, ok := s.engines[key]; ok {
		return engine, nil
	}
	engine := &Engine{
		service: s,
		handle:  key,
		styleID: styleID,
		locale:  resolvedLocale,
		format:  format,
		items:   make(map[string]map[string]any),
	}
	engine.styleClass = resolved.Independent.Class
	engine.hasBibliography = resolved.Independent.HasBibliography
	engine.ready = false
	s.engines[key] = engine
	return engine, nil
}

func (e *Engine) SetFormat(format string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.format = format
}

func (e *Engine) StyleID() string {
	return e.styleID
}

func (e *Engine) Locale() string {
	return e.locale
}

func (e *Engine) Class() string {
	return e.styleClass
}

func (e *Engine) HasBibliography() bool {
	return e.hasBibliography
}

func (e *Engine) acquire(ctx context.Context) error {
	if e.ready {
		return nil
	}
	resolved, err := e.service.Styles.Resolve(ctx, e.styleID, e.locale)
	if err != nil {
		return err
	}
	bundle, resolvedLocale := localeBundle(e.service.Locales, resolved.Locale, resolved.Independent.DefaultLocale)
	if bundle == nil {
		return fmt.Errorf("cite: no locale available for %s", resolved.Locale)
	}
	e.locale = resolvedLocale
	response, err := e.service.call(ctx, map[string]any{
		"op":       "acquire",
		"handle":   e.handle,
		"styleXML": resolved.Independent.XML,
		"locale":   resolvedLocale,
		"locales":  bundle,
		"format":   e.format,
		"opts": map[string]any{
			"uppercaseSubtitles": resolved.UppercaseSubtitles,
			"forceLocale":        resolved.ForceLocale,
		},
	})
	if err != nil {
		return err
	}
	var reply struct {
		Created         bool   `json:"created"`
		StyleClass      string `json:"styleClass"`
		HasBibliography bool   `json:"hasBibliography"`
	}
	if err := json.Unmarshal(response, &reply); err != nil {
		return fmt.Errorf("cite: invalid acquire response: %w", err)
	}
	if reply.StyleClass != "" {
		e.styleClass = reply.StyleClass
	}
	e.hasBibliography = reply.HasBibliography
	e.ready = true
	return nil
}

func (e *Engine) Put(ctx context.Context, items ...map[string]any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.acquire(ctx); err != nil {
		return err
	}
	var omitted []string
	if e.service.OmitVariables != nil {
		omitted = e.service.OmitVariables(e.styleID)
	}
	payload := make([]map[string]any, 0, len(items))
	for _, item := range items {
		id, _ := item["id"].(string)
		if id == "" {
			return errors.New("cite: item has no string id")
		}
		if _, exists := e.items[id]; !exists {
			e.order = append(e.order, id)
		}
		e.items[id] = item
		payload = append(payload, withoutVariables(item, omitted))
	}
	if len(payload) == 0 {
		return nil
	}
	_, err := e.service.call(ctx, map[string]any{
		"op": "put", "handle": e.handle, "items": payload,
	})
	return err
}

func (e *Engine) PutJSON(ctx context.Context, raw []byte) error {
	var items []map[string]any
	if err := json.Unmarshal(raw, &items); err != nil {
		return fmt.Errorf("cite: invalid CSL JSON: %w", err)
	}
	return e.Put(ctx, items...)
}

func (e *Engine) ItemIDs() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]string, len(e.order))
	copy(out, e.order)
	return out
}

type BibliographyResult struct {
	Kind   string         `json:"kind"`
	Format string         `json:"format"`
	Output string         `json:"out"`
	Params map[string]any `json:"params,omitempty"`
}

func (e *Engine) Bibliography(ctx context.Context, ids []string, format string) (*BibliographyResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.acquire(ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		ids = e.order
	}
	if len(ids) == 0 {
		return nil, errors.New("cite: no items")
	}
	response, err := e.service.call(ctx, map[string]any{
		"op": "bibliography", "handle": e.handle, "ids": ids, "format": format,
	})
	if err != nil {
		return nil, err
	}
	var result BibliographyResult
	if err := json.Unmarshal(response, &result); err != nil {
		return nil, fmt.Errorf("cite: invalid bibliography response: %w", err)
	}
	return &result, nil
}

type BibliographyDualResult struct {
	Kind string `json:"kind"`
	HTML string `json:"html"`
	Text string `json:"text"`
}

func (e *Engine) BibliographyHTMLAndText(ctx context.Context, ids []string) (*BibliographyDualResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.acquire(ctx); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		ids = e.order
	}
	if len(ids) == 0 {
		return nil, errors.New("cite: no items")
	}
	response, err := e.service.call(ctx, map[string]any{
		"op": "bibliography_both", "handle": e.handle, "ids": ids,
	})
	if err != nil {
		if strings.Contains(err.Error(), "unknown op") {
			htmlResp, herr := e.service.call(ctx, map[string]any{
				"op": "bibliography", "handle": e.handle, "ids": ids, "format": "html",
			})
			if herr != nil {
				return nil, herr
			}
			textResp, terr := e.service.call(ctx, map[string]any{
				"op": "bibliography", "handle": e.handle, "ids": ids, "format": "text",
			})
			if terr != nil {
				return nil, terr
			}
			var hr, tr BibliographyResult
			if err := json.Unmarshal(htmlResp, &hr); err != nil {
				return nil, fmt.Errorf("cite: invalid bibliography response: %w", err)
			}
			if err := json.Unmarshal(textResp, &tr); err != nil {
				return nil, fmt.Errorf("cite: invalid bibliography response: %w", err)
			}
			return &BibliographyDualResult{Kind: hr.Kind, HTML: hr.Output, Text: tr.Output}, nil
		}
		return nil, err
	}
	var result BibliographyDualResult
	if err := json.Unmarshal(response, &result); err != nil {
		return nil, fmt.Errorf("cite: invalid bibliography response: %w", err)
	}
	return &result, nil
}

type CitationItem struct {
	ID             string
	Locator        string
	Label          string
	Prefix         string
	Suffix         string
	SuppressAuthor bool
	AuthorOnly     bool
}

func (c CitationItem) wire() map[string]any {
	out := map[string]any{"id": c.ID}
	if c.Locator != "" {
		out["locator"] = c.Locator
	}
	if c.Label != "" {
		out["label"] = c.Label
	}
	if c.Prefix != "" {
		out["prefix"] = c.Prefix
	}
	if c.Suffix != "" {
		out["suffix"] = c.Suffix
	}
	if c.SuppressAuthor {
		out["suppress-author"] = true
	}
	if c.AuthorOnly {
		out["author-only"] = true
	}
	return out
}

func (e *Engine) Citation(ctx context.Context, items []CitationItem, format string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.acquire(ctx); err != nil {
		return "", err
	}
	wire := make([]map[string]any, 0, len(items))
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if _, ok := e.items[item.ID]; !ok {
			return "", fmt.Errorf("cite: item not registered: %s", item.ID)
		}
		wire = append(wire, item.wire())
		ids = append(ids, item.ID)
	}
	response, err := e.service.call(ctx, map[string]any{
		"op": "citation", "handle": e.handle, "citationItems": wire, "format": format,
	})
	if err != nil {
		return "", err
	}
	var reply struct {
		Out string `json:"out"`
	}
	if err := json.Unmarshal(response, &reply); err != nil {
		return "", fmt.Errorf("cite: invalid citation response: %w", err)
	}
	return reply.Out, nil
}

func (e *Engine) Warm(ctx context.Context, ids []string, format string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.acquire(ctx); err != nil {
		return err
	}
	if len(ids) == 0 {
		ids = e.order
	}
	_, err := e.service.call(ctx, map[string]any{
		"op": "warm", "handle": e.handle, "ids": ids, "format": format,
	})
	return err
}

func (s *Service) Invalidate(styleID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, engine := range s.engines {
		if engine.styleID == styleID || strings.HasPrefix(key, styleID+"\x00") {
			delete(s.engines, key)
		}
	}
}

func (s *Service) Free(ctx context.Context, engine *Engine) error {
	s.mu.Lock()
	delete(s.engines, engine.handle)
	s.mu.Unlock()
	_, err := s.call(ctx, map[string]any{"op": "free", "handle": engine.handle})
	return err
}
