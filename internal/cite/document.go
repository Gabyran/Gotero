package cite

import (
	"context"
	"encoding/json"
	"fmt"
)

type DocumentCluster struct {
	ID        string
	NoteIndex int
	Items     []CitationItem
}

type DocumentRequest struct {
	Format         string
	Clusters       []DocumentCluster
	Uncited        []string
	Bibliography   bool
	AutoAbbreviate bool
	LinkCitations  bool
}

type DocumentBibEntry struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type DocumentResult struct {
	Clusters map[string]string  `json:"clusters"`
	Entries  []DocumentBibEntry `json:"entries"`
	Params   map[string]any     `json:"params"`
	HasBib   bool               `json:"hasBib"`
}

func (e *Engine) EnsureReady(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.acquire(ctx)
}

func (e *Engine) RenderDocument(ctx context.Context, req DocumentRequest) (*DocumentResult, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.acquire(ctx); err != nil {
		return nil, err
	}
	format := req.Format
	if format == "" {
		format = e.format
	}
	citations := make([]map[string]any, 0, len(req.Clusters))
	for _, cluster := range req.Clusters {
		items := make([]map[string]any, 0, len(cluster.Items))
		for _, item := range cluster.Items {
			if _, ok := e.items[item.ID]; !ok {
				return nil, fmt.Errorf("cite: item not registered: %s", item.ID)
			}
			items = append(items, item.wire())
		}
		citations = append(citations, map[string]any{
			"citationID":    cluster.ID,
			"citationItems": items,
			"properties":    map[string]any{"noteIndex": cluster.NoteIndex},
		})
	}
	uncited := make([]string, 0, len(req.Uncited))
	for _, id := range req.Uncited {
		if _, ok := e.items[id]; !ok {
			return nil, fmt.Errorf("cite: item not registered: %s", id)
		}
		uncited = append(uncited, id)
	}
	response, err := e.service.call(ctx, map[string]any{
		"op":             "renderDocument",
		"handle":         e.handle,
		"format":         format,
		"citations":      citations,
		"uncited":        uncited,
		"bibliography":   req.Bibliography,
		"autoAbbreviate": req.AutoAbbreviate,
		"linkCitations":  req.LinkCitations,
	})
	if err != nil {
		return nil, err
	}
	var result DocumentResult
	if err := json.Unmarshal(response, &result); err != nil {
		return nil, fmt.Errorf("cite: invalid renderDocument response: %w", err)
	}
	if result.Clusters == nil {
		result.Clusters = map[string]string{}
	}
	if result.Entries == nil {
		result.Entries = []DocumentBibEntry{}
	}
	if result.Params == nil {
		result.Params = map[string]any{}
	}
	return &result, nil
}
