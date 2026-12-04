package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/store"
	"gotero/internal/sync"
)

func init() {
	RegisterDefaults(registerReadActions)
}

// AttachmentInfo mirrors mcpserver.AttachmentInfo for 100% JSON compatibility.
type AttachmentInfo struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	ContentType string `json:"contentType"`
}

// ItemSummary mirrors mcpserver.ItemSummary for 100% JSON compatibility.
type ItemSummary struct {
	Key      string   `json:"key"`
	ItemType string   `json:"itemType"`
	Title    string   `json:"title"`
	Creators []string `json:"creators"`
	Date     string   `json:"date"`
}

// ItemDetail mirrors mcpserver.ItemDetail for 100% JSON compatibility.
type ItemDetail struct {
	ItemSummary
	Abstract    string            `json:"abstract"`
	Fields      map[string]string `json:"fields"`
	Tags        []string          `json:"tags"`
	Collections []string          `json:"collections"`
	Attachments []AttachmentInfo  `json:"attachments"`
}

func registerReadActions(r *Registry) {
	r.Register(Action{
		Name:        "item.search",
		MCPName:     "search_items",
		Description: "Search the local library for items matching a query.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"query": StringProp("Search query."),
			"limit": IntProp("Maximum number of results, up to 100. Defaults to 20."),
		}, "query"),
		Run: runItemSearch,
	})

	r.Register(Action{
		Name:        "item.get",
		MCPName:     "get_item",
		Description: "Read the metadata, tags, collections and attachments of one item.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key": StringProp("Item key."),
		}, "key"),
		Run: runItemGet,
	})

	r.Register(Action{
		Name:        "item.fulltext",
		MCPName:     "get_item_fulltext",
		Description: "Read full text of the item's PDF attachment, paginated by character offset.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key":    StringProp("Item or attachment key."),
			"offset": IntProp("Character offset to start at. Defaults to 0."),
			"length": IntProp("Number of characters to return, up to 100000. Defaults to 20000."),
		}, "key"),
		Run: runItemFulltext,
	})

	r.Register(Action{
		Name:        "item.list",
		MCPName:     "list_items",
		Description: "List items in the library by scope and sort order.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"scope": EnumStringProp("Library scope. Defaults to all.", "all", "unfiled", "trash"),
			"sort":  EnumStringProp("Sort field. Defaults to title.", "title", "date", "added", "modified", "creator", "type"),
			"desc":  BoolProp("Sort descending."),
			"limit": IntProp("Maximum number of results, up to 500. Defaults to 50."),
		}),
		Run: runItemList,
	})

	r.Register(Action{
		Name:        "library.stats",
		MCPName:     "get_library_stats",
		Description: "Return item, note, annotation, attachment, collection and tag counts for the library.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run:         runLibraryStats,
	})
}

func runItemSearch(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	limit := ClampLimit(in.Limit, 20, 100)
	fetch := limit * 5
	if fetch > 500 {
		fetch = 500
	}
	hits, err := st.Search(in.Query, fetch)
	if err != nil {
		return Result{}, err
	}
	out := make([]ItemSummary, 0, limit)
	seen := make(map[int64]bool, len(hits))
	for _, hit := range hits {
		id, err := topItemID(st, lib, hit.ID)
		if err != nil {
			return Result{}, err
		}
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		summary, err := itemSummaryByID(st, id)
		if err != nil {
			return Result{}, err
		}
		out = append(out, summary)
		if len(out) >= limit {
			break
		}
	}
	return Result{Data: map[string]any{"items": out}}, nil
}

func runItemGet(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key string `json:"key"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(in.Key) == "" {
		return Result{}, fmt.Errorf("%w: missing key", ErrInvalidInput)
	}
	detail, err := getItemDetail(ctx, st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	return Result{Data: detail}, nil
}

func runItemFulltext(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key    string `json:"key"`
		Offset int    `json:"offset"`
		Length int    `json:"length"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		return Result{}, fmt.Errorf("%w: missing key", ErrInvalidInput)
	}
	attKey, err := resolveFulltextAttachmentKey(ctx, st, lib, key)
	if err != nil {
		return Result{}, err
	}
	syncLib, err := syncLibraryFor(ctx, st, lib)
	if err != nil {
		return Result{}, err
	}
	full, _, ok, err := st.GetFullText(ctx, syncLib, attKey)
	if err != nil {
		return Result{}, err
	}
	if !ok || full == "" {
		return Result{}, fmt.Errorf("%w: no fulltext for %s", ErrNotFound, key)
	}
	offset := in.Offset
	if offset < 0 {
		offset = 0
	}
	limit := ClampLimit(in.Length, 20000, 100000)
	runes := []rune(full)
	total := len(runes)
	if offset > total {
		offset = total
	}
	end := total
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	text := string(runes[offset:end])
	length := len([]rune(text))
	return Result{
		Data: map[string]any{
			"key":        key,
			"text":       text,
			"offset":     offset,
			"length":     length,
			"total":      total,
			"nextOffset": offset + length,
		},
	}, nil
}

func runItemList(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Scope string `json:"scope"`
		Sort  string `json:"sort"`
		Desc  bool   `json:"desc"`
		Limit int    `json:"limit"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	var collID int64
	switch strings.TrimSpace(in.Scope) {
	case "", "all":
		collID = store.CollAll
	case "unfiled":
		collID = store.CollUnfiled
	case "trash":
		collID = store.CollTrash
	default:
		return Result{}, fmt.Errorf("%w: invalid scope %q", ErrInvalidInput, in.Scope)
	}
	var sortBy string
	switch strings.TrimSpace(in.Sort) {
	case "", "title":
		sortBy = "title"
	case "date":
		sortBy = "date"
	case "added", "dateAdded":
		sortBy = "added"
	case "modified", "dateModified":
		sortBy = "dateModified"
	case "creator", "creators":
		sortBy = "creators"
	case "type":
		sortBy = "type"
	default:
		return Result{}, fmt.Errorf("%w: invalid sort %q", ErrInvalidInput, in.Sort)
	}
	limit := ClampLimit(in.Limit, 50, 500)
	rows, err := st.ListItems(collID, sortBy, in.Desc, limit)
	if err != nil {
		return Result{}, err
	}
	out := make([]ItemSummary, 0, len(rows))
	for _, row := range rows {
		key, err := st.ItemKey(row.ID)
		if err != nil {
			return Result{}, err
		}
		out = append(out, ItemSummary{
			Key:      key,
			ItemType: row.Type,
			Title:    row.Title,
			Creators: splitCreators(row.Creators),
			Date:     cite.MultipartToStr(row.Date),
		})
	}
	return Result{Data: map[string]any{"items": out}}, nil
}

func runLibraryStats(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct{}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	items, notes, annotations, attachments, err := st.Stats()
	if err != nil {
		return Result{}, err
	}
	all, trash, unfiled, err := st.Counts()
	if err != nil {
		return Result{}, err
	}
	colls, err := st.Collections(ctx, lib)
	if err != nil {
		return Result{}, err
	}
	tags, err := st.Tags(ctx, lib)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"items":       items,
			"notes":       notes,
			"annotations": annotations,
			"attachments": attachments,
			"all":         all,
			"trash":       trash,
			"unfiled":     unfiled,
			"collections": len(colls),
			"tags":        len(tags),
		},
	}, nil
}

func topItemID(st *store.Store, lib int, id int64) (int64, error) {
	for i := 0; i < 16; i++ {
		detail, err := st.Detail(id)
		if err != nil {
			return 0, nil
		}
		if detail.Deleted {
			return 0, nil
		}
		switch detail.Type {
		case "attachment", "note", "annotation":
		default:
			return id, nil
		}
		data, err := st.ItemData(id)
		if err != nil {
			return 0, err
		}
		parentKey, _ := data["parentItem"].(string)
		if parentKey == "" {
			return id, nil
		}
		parentID, err := st.ItemIDByKey(lib, parentKey)
		if err != nil {
			return 0, err
		}
		if parentID == 0 {
			return 0, nil
		}
		id = parentID
	}
	return id, nil
}

func itemSummaryByID(st *store.Store, id int64) (ItemSummary, error) {
	row, err := st.ItemRow(id)
	if err != nil {
		return ItemSummary{}, err
	}
	key, err := st.ItemKey(id)
	if err != nil {
		return ItemSummary{}, err
	}
	return ItemSummary{
		Key:      key,
		ItemType: row.Type,
		Title:    row.Title,
		Creators: splitCreators(row.Creators),
		Date:     cite.MultipartToStr(row.Date),
	}, nil
}

func getItemDetail(ctx context.Context, st *store.Store, lib int, key string) (*ItemDetail, error) {
	id, err := ResolveItemID(st, lib, key)
	if err != nil {
		return nil, err
	}
	data, err := st.ItemData(id)
	if err != nil {
		return nil, err
	}
	itemKey, err := st.ItemKey(id)
	if err != nil {
		return nil, err
	}
	detail := &ItemDetail{
		ItemSummary: ItemSummary{
			Key:      itemKey,
			ItemType: textOf(data["itemType"]),
			Title:    textOf(data["title"]),
			Creators: creatorsOf(data["creators"]),
			Date:     textOf(data["date"]),
		},
		Abstract:    textOf(data["abstractNote"]),
		Fields:      map[string]string{},
		Tags:        tagNamesOf(data["tags"]),
		Collections: stringListOf(data["collections"]),
		Attachments: []AttachmentInfo{},
	}
	for name, value := range data {
		s, ok := value.(string)
		if !ok {
			continue
		}
		switch name {
		case "key", "itemType", "title", "creators", "tags", "collections", "relations", "abstractNote", "dateAdded", "dateModified":
			continue
		}
		detail.Fields[name] = s
	}
	children, err := st.Children(ctx, lib, itemKey)
	if err != nil {
		return nil, err
	}
	for _, child := range children {
		if child.Data.ItemType != "attachment" {
			continue
		}
		detail.Attachments = append(detail.Attachments, AttachmentInfo{
			Key:         child.Key,
			Title:       child.Data.Title,
			ContentType: child.Data.ContentType,
		})
	}
	return detail, nil
}

func resolveFulltextAttachmentKey(ctx context.Context, st *store.Store, lib int, key string) (string, error) {
	id, err := ResolveItemID(st, lib, key)
	if err != nil {
		return "", err
	}
	data, err := st.ItemData(id)
	if err != nil {
		return "", err
	}
	if textOf(data["itemType"]) == "attachment" {
		return key, nil
	}
	children, err := st.Children(ctx, lib, key)
	if err != nil {
		return "", err
	}
	var first string
	for _, child := range children {
		if child.Data.ItemType != "attachment" {
			continue
		}
		if child.Data.ContentType == "application/pdf" {
			return child.Key, nil
		}
		if first == "" {
			first = child.Key
		}
	}
	if first == "" {
		return "", fmt.Errorf("%w: item %s has no attachment", ErrNotFound, key)
	}
	return first, nil
}

func syncLibraryFor(ctx context.Context, st *store.Store, lib int) (sync.Library, error) {
	libs, err := st.Libraries(ctx)
	if err == nil {
		for _, l := range libs {
			if l.ID == lib && l.Type == "group" {
				return sync.Library{Type: sync.GroupLibrary, ID: int64(lib)}, nil
			}
		}
	}
	return sync.Library{Type: sync.UserLibrary, ID: int64(lib)}, nil
}

func splitCreators(s string) []string {
	out := []string{}
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func creatorsOf(value any) []string {
	out := []string{}
	for _, entry := range anySlice(value) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if name := textOf(m["name"]); name != "" {
			out = append(out, name)
			continue
		}
		last, first := textOf(m["lastName"]), textOf(m["firstName"])
		switch {
		case last != "" && first != "":
			out = append(out, last+", "+first)
		case last != "":
			out = append(out, last)
		case first != "":
			out = append(out, first)
		}
	}
	return out
}

func tagNamesOf(value any) []string {
	out := []string{}
	for _, entry := range anySlice(value) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if name := textOf(m["tag"]); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func stringListOf(value any) []string {
	out := []string{}
	for _, entry := range anySlice(value) {
		if s, ok := entry.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func anySlice(value any) []any {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	return list
}

func textOf(value any) string {
	s, _ := value.(string)
	return s
}
