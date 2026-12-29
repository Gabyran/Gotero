package native

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"gotero/internal/translate"
)

const isbnCacheTTL = time.Hour

type isbnCacheEntry struct {
	result translate.LookupResult
	at     time.Time
}

type Bridge struct {
	Fetcher Fetcher

	mu        sync.Mutex
	isbnCache map[string]isbnCacheEntry
}

func NewBridge(fetcher Fetcher) *Bridge {
	if fetcher == nil {
		fetcher = translate.NewHTTPFetcher()
	}
	return &Bridge{Fetcher: fetcher}
}

func NewService(fetcher Fetcher) *translate.Service {
	return translate.NewService(NewBridge(fetcher))
}

func (b *Bridge) Call(ctx context.Context, method string, params any, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	var out any
	switch method {
	case "importData":
		out, err = b.importData(ctx, raw)
	case "detect":
		out, err = b.detect(raw)
	case "exportItems":
		out, err = b.exportItems(ctx, raw)
	case "lookup":
		out, err = b.lookup(ctx, raw)
	case "parseIdentifier":
		out, err = b.parseIdentifier(raw)
	default:
		err = fmt.Errorf("native: unknown method %s", method)
	}
	if err != nil {
		return err
	}
	if result == nil {
		return nil
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return json.Unmarshal(encoded, result)
}

type importRequest struct {
	Text              string `json:"text"`
	TranslatorID      string `json:"translatorID"`
	Filename          string `json:"filename"`
	KeepCitationKeys  bool   `json:"keepCitationKeys"`
	KeepUnknownFields bool   `json:"keepUnknownFields"`
}

func refs(list []Format) []translate.Ref {
	out := make([]translate.Ref, 0, len(list))
	for _, f := range list {
		out = append(out, *f.Ref())
	}
	return out
}

func (b *Bridge) detect(raw []byte) (any, error) {
	var req importRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	return refs(detectFormats(req.Text, "")), nil
}

func (b *Bridge) importData(ctx context.Context, raw []byte) (any, error) {
	var req importRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	var chosen Format
	var found []Format
	if req.TranslatorID != "" {
		f, ok := FormatByID(req.TranslatorID)
		if !ok || f.Import == nil {
			return nil, errors.New("Unknown translator " + req.TranslatorID)
		}
		chosen = f
	} else {
		found = detectFormats(req.Text, req.Filename)
		if len(found) == 0 {
			return nil, errors.New("NO_TRANSLATOR")
		}
		chosen = found[0]
	}
	out, err := chosen.Import(ctx, ImportInput{Text: req.Text, Filename: req.Filename, KeepCitationKeys: req.KeepCitationKeys, KeepUnknownFields: req.KeepUnknownFields})
	if err != nil {
		return nil, fmt.Errorf("Import failed: %w", err)
	}
	result := translate.ImportResult{Translator: chosen.Ref(), Candidates: refs(found)}
	if out != nil {
		result.Items = out.Items
		result.Collections = out.Collections
		result.Attachments = out.Attachments
	}
	if result.Items == nil {
		result.Items = []translate.Item{}
	}
	return result, nil
}

func (b *Bridge) exportItems(ctx context.Context, raw []byte) (any, error) {
	var req struct {
		Items          []translate.Item       `json:"items"`
		TranslatorID   string                 `json:"translatorID"`
		DisplayOptions map[string]any         `json:"displayOptions"`
		Collections    []translate.Collection `json:"collections"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	f, ok := FormatByID(req.TranslatorID)
	if !ok || f.Export == nil {
		return nil, errors.New("Unknown translator " + req.TranslatorID)
	}
	options := map[string]any{}
	for k, v := range f.DisplayOptions {
		options[k] = v
	}
	for k, v := range req.DisplayOptions {
		options[k] = v
	}
	data, err := f.Export(ctx, ExportInput{Items: req.Items, Options: options, Collections: req.Collections})
	if err != nil {
		return nil, fmt.Errorf("Export failed: %w", err)
	}
	return map[string]any{"data": data, "translator": f.Ref()}, nil
}

func (b *Bridge) lookup(ctx context.Context, raw []byte) (any, error) {
	var req struct {
		Identifier string `json:"identifier"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Identifier) == "" {
		return nil, errors.New("lookup requires an identifier")
	}
	ids := ExtractIdentifiers(req.Identifier)
	if len(ids) == 0 {
		return nil, errors.New("NO_IDENTIFIER")
	}
	id := ids[0]
	var used []translate.Ref
	var lastErr error
	var best []translate.Item
	isbn := isbnKey(id)
	if isbn != "" {
		if cached, ok := b.cachedISBN(isbn); ok {
			return cached, nil
		}
	}
	for _, s := range orderSearches(Searches(), isbn) {
		if s.Lookup == nil || (s.Accepts != nil && !s.Accepts(id)) {
			continue
		}
		used = append(used, s.Ref())
		items, err := s.Lookup(ctx, b.Fetcher, id)
		if err != nil {
			lastErr = err
			continue
		}
		if len(items) == 0 {
			continue
		}
		if isbn == "" {
			return translate.LookupResult{Identifier: id, Items: items, Translators: used}, nil
		}
		if best == nil {
			best = items
			if itemComplete(best[0]) {
				break
			}
			continue
		}
		mergeMissing(best[0], items[0])
		if itemComplete(best[0]) {
			break
		}
	}
	if best != nil {
		result := translate.LookupResult{Identifier: id, Items: best, Translators: used}
		if isbn != "" {
			b.cacheISBN(isbn, result)
		}
		return result, nil
	}
	if len(used) == 0 {
		return nil, errors.New("NO_TRANSLATOR")
	}
	if lastErr != nil {
		return nil, fmt.Errorf("Lookup failed: %w", lastErr)
	}
	return translate.LookupResult{Identifier: id, Items: []translate.Item{}, Translators: used}, nil
}

func (b *Bridge) cachedISBN(isbn string) (translate.LookupResult, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	e, ok := b.isbnCache[isbn]
	if !ok || time.Since(e.at) >= isbnCacheTTL {
		return translate.LookupResult{}, false
	}
	return e.result, true
}

func (b *Bridge) cacheISBN(isbn string, result translate.LookupResult) {
	b.mu.Lock()
	if b.isbnCache == nil {
		b.isbnCache = map[string]isbnCacheEntry{}
	}
	b.isbnCache[isbn] = isbnCacheEntry{result: result, at: time.Now()}
	b.mu.Unlock()
}

const (
	searchIDOpenLibrary = "0f6a6c55-2b8f-4f5e-9d4e-2a0a37c4d700"
	searchIDGoogleBooks = "4b8f0c1a-7d3e-4f2b-9c6a-1e5d8b0a2f03"
	searchIDNationalLib = "b3d1c2e4-8a6f-4f0e-9a1c-5c7f3e2d9a01"
	searchIDHarvard     = "6a9d6e2c-1c5f-4a02-9f6b-3a1f2c9d4b11"
	searchIDNDL         = "9f4c3a6e-2d1b-4c7a-8e5f-7b2a6c1d3e02"
	searchIDBNE         = "cb1ee9e0-38df-4a4b-a0d1-6d2ad5d2e1ac"
	searchIDLOC         = "c070e5a2-4bfd-44bb-9b3c-4be20c50d0d9"
	searchIDK10plus     = "de0eef58-cb39-4410-ada0-6b39f43383f9"
	searchIDBNF         = "f349954c-9957-4b5f-be24-1a8bb52f7fbd"
)

var isbnPrefixOrder = []struct {
	prefixes []string
	ids      []string
}{
	{[]string{"9787"}, []string{searchIDNationalLib, searchIDHarvard, searchIDNDL, searchIDGoogleBooks, searchIDOpenLibrary}},
	{[]string{"978986", "978957"}, []string{searchIDNDL, searchIDHarvard, searchIDGoogleBooks, searchIDOpenLibrary}},
	{[]string{"97884"}, []string{searchIDBNE, searchIDLOC, searchIDGoogleBooks, searchIDOpenLibrary, searchIDHarvard}},
	{[]string{"978607", "978968", "978970"}, []string{searchIDHarvard, searchIDBNE, searchIDOpenLibrary, searchIDGoogleBooks}},
	{[]string{"978950", "978987"}, []string{searchIDHarvard, searchIDBNE, searchIDOpenLibrary, searchIDGoogleBooks}},
	{[]string{"978958"}, []string{searchIDHarvard, searchIDBNE, searchIDOpenLibrary, searchIDGoogleBooks}},
	{[]string{"978956"}, []string{searchIDHarvard, searchIDBNE, searchIDOpenLibrary, searchIDGoogleBooks}},
	{[]string{"9780", "9781"}, []string{searchIDLOC, searchIDGoogleBooks, searchIDOpenLibrary, searchIDHarvard, searchIDBNE}},
}

func orderSearches(list []Search, isbn string) []Search {
	preferred := preferredSearches(isbn)
	if len(preferred) == 0 {
		return list
	}
	rank := make(map[string]int, len(preferred))
	for i, searchID := range preferred {
		rank[searchID] = i
	}
	out := append([]Search(nil), list...)
	sort.SliceStable(out, func(i, j int) bool {
		left, leftOK := rank[out[i].ID]
		right, rightOK := rank[out[j].ID]
		switch {
		case leftOK && rightOK:
			return left < right
		case leftOK:
			return true
		case rightOK:
			return false
		}
		return false
	})
	return out
}

func preferredSearches(isbn string) []string {
	bestPrefix := ""
	var ids []string
	for _, rule := range isbnPrefixOrder {
		for _, prefix := range rule.prefixes {
			if strings.HasPrefix(isbn, prefix) && len(prefix) > len(bestPrefix) {
				bestPrefix = prefix
				ids = rule.ids
			}
		}
	}
	return ids
}

func isbnKey(identifier map[string]string) string {
	raw := identifier["ISBN"]
	if raw == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range raw {
		if (r >= '0' && r <= '9') || r == 'X' || r == 'x' {
			b.WriteRune(r)
		}
	}
	digits := b.String()
	if len(digits) == 10 {
		digits = "978" + digits[:9]
	}
	if len(digits) < 4 {
		return ""
	}
	return digits
}

var yearCheckRe = regexp.MustCompile(`^(1[0-9]{3}|20[0-9]{2})$`)

func itemComplete(item translate.Item) bool {
	if !hasValue(item, "title") || !hasValue(item, "publisher") {
		return false
	}
	if !hasCreators(item) {
		return false
	}
	return hasValue(item, "date")
}

func hasValue(item translate.Item, key string) bool {
	value, _ := item[key].(string)
	value = strings.TrimSpace(value)
	if key == "date" {
		return yearCheckRe.MatchString(value)
	}
	return value != ""
}

func hasCreators(item translate.Item) bool {
	list, _ := item["creators"].([]any)
	for _, entry := range list {
		person, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		for _, key := range []string{"name", "lastName", "firstName"} {
			if value, _ := person[key].(string); strings.TrimSpace(value) != "" {
				return true
			}
		}
	}
	return false
}

var mergeFields = []string{"title", "publisher", "place", "date", "language", "edition", "series", "seriesNumber", "numPages", "abstractNote", "callNumber", "ISBN"}

func mergeMissing(dst, src translate.Item) {
	for _, key := range mergeFields {
		if hasValue(dst, key) || !hasValue(src, key) {
			continue
		}
		dst[key] = src[key]
	}
	if !hasCreators(dst) && hasCreators(src) {
		dst["creators"] = src["creators"]
	}
}

func (b *Bridge) parseIdentifier(raw []byte) (any, error) {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	ids := ExtractIdentifiers(req.Text)
	if len(ids) == 0 {
		return map[string]string{}, nil
	}
	return ids[0], nil
}
