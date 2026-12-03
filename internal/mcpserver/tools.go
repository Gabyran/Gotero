package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type toolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func objectSchema(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func stringProp(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func intProp(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func toolSpecs() []toolSpec {
	return []toolSpec{
		{
			Name:        "search_items",
			Description: "Search the local library for items matching a query.",
			InputSchema: objectSchema(map[string]any{
				"query": stringProp("Search query."),
				"limit": intProp("Maximum number of results, up to 100. Defaults to 20."),
			}, "query"),
		},
		{
			Name:        "get_item",
			Description: "Read the metadata, tags, collections and attachments of one item.",
			InputSchema: objectSchema(map[string]any{
				"key": stringProp("Item key."),
			}, "key"),
		},
		{
			Name:        "get_item_fulltext",
			Description: "Read full text of the item's PDF attachment, paginated by character offset.",
			InputSchema: objectSchema(map[string]any{
				"key":    stringProp("Item or attachment key."),
				"offset": intProp("Character offset to start at. Defaults to 0."),
				"length": intProp("Number of characters to return, up to 100000. Defaults to 20000."),
			}, "key"),
		},
		{
			Name:        "get_annotations",
			Description: "Read the annotations of the item's PDF attachment.",
			InputSchema: objectSchema(map[string]any{
				"key": stringProp("Item or attachment key."),
			}, "key"),
		},
		{
			Name:        "list_collections",
			Description: "List all collections in the library.",
			InputSchema: objectSchema(map[string]any{}),
		},
		{
			Name:        "get_collection_items",
			Description: "List the items in one collection.",
			InputSchema: objectSchema(map[string]any{
				"collection_key": stringProp("Collection key."),
				"limit":          intProp("Maximum number of results, up to 500. Defaults to 50."),
			}, "collection_key"),
		},
	}
}

func (h *handler) callTool(ctx context.Context, name string, raw json.RawMessage) (any, error, *rpcError) {
	switch name {
	case "search_items":
		var args struct {
			Query string `json:"query"`
			Limit *int   `json:"limit"`
		}
		if e := decodeArgs(raw, &args); e != nil {
			return nil, nil, e
		}
		items, err := h.backend.SearchItems(ctx, args.Query, clampLimit(args.Limit, 20, 100))
		if err != nil {
			return nil, err, nil
		}
		return map[string]any{"items": nonNil(items)}, nil, nil
	case "get_item":
		var args struct {
			Key string `json:"key"`
		}
		if e := decodeArgs(raw, &args); e != nil {
			return nil, nil, e
		}
		if strings.TrimSpace(args.Key) == "" {
			return nil, nil, &rpcError{Code: -32602, Message: "missing key"}
		}
		item, err := h.backend.GetItem(ctx, args.Key)
		if err != nil {
			return nil, err, nil
		}
		return item, nil, nil
	case "get_item_fulltext":
		var args struct {
			Key    string `json:"key"`
			Offset *int   `json:"offset"`
			Length *int   `json:"length"`
		}
		if e := decodeArgs(raw, &args); e != nil {
			return nil, nil, e
		}
		if strings.TrimSpace(args.Key) == "" {
			return nil, nil, &rpcError{Code: -32602, Message: "missing key"}
		}
		offset := 0
		if args.Offset != nil && *args.Offset > 0 {
			offset = *args.Offset
		}
		text, total, err := h.backend.ItemFulltext(ctx, args.Key, offset, clampLimit(args.Length, 20000, 100000))
		if err != nil {
			return nil, err, nil
		}
		length := len([]rune(text))
		return map[string]any{
			"key":        args.Key,
			"text":       text,
			"offset":     offset,
			"length":     length,
			"total":      total,
			"nextOffset": offset + length,
		}, nil, nil
	case "get_annotations":
		var args struct {
			Key string `json:"key"`
		}
		if e := decodeArgs(raw, &args); e != nil {
			return nil, nil, e
		}
		if strings.TrimSpace(args.Key) == "" {
			return nil, nil, &rpcError{Code: -32602, Message: "missing key"}
		}
		annotations, err := h.backend.ItemAnnotations(ctx, args.Key)
		if err != nil {
			return nil, err, nil
		}
		return map[string]any{"annotations": nonNil(annotations)}, nil, nil
	case "list_collections":
		collections, err := h.backend.ListCollections(ctx)
		if err != nil {
			return nil, err, nil
		}
		return map[string]any{"collections": nonNil(collections)}, nil, nil
	case "get_collection_items":
		var args struct {
			CollectionKey string `json:"collection_key"`
			Limit         *int   `json:"limit"`
		}
		if e := decodeArgs(raw, &args); e != nil {
			return nil, nil, e
		}
		if strings.TrimSpace(args.CollectionKey) == "" {
			return nil, nil, &rpcError{Code: -32602, Message: "missing collection_key"}
		}
		items, err := h.backend.CollectionItems(ctx, args.CollectionKey, clampLimit(args.Limit, 50, 500))
		if err != nil {
			return nil, err, nil
		}
		return map[string]any{"items": nonNil(items)}, nil, nil
	default:
		return nil, fmt.Errorf("unknown tool: %s", name), nil
	}
}

func clampLimit(v *int, def, max int) int {
	if v == nil || *v <= 0 {
		return def
	}
	if *v > max {
		return max
	}
	return *v
}

func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
