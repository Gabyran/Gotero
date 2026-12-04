package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/itemdata"
	"gotero/internal/store"
)

func init() {
	RegisterDefaults(registerOrgActions)
}

type collectionDTO struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	ParentKey string `json:"parentKey"`
	ItemCount int    `json:"itemCount"`
}

type itemSummaryDTO struct {
	Key      string   `json:"key"`
	ItemType string   `json:"itemType"`
	Title    string   `json:"title"`
	Creators []string `json:"creators"`
	Date     string   `json:"date"`
}

type tagDTO struct {
	Tag      string `json:"tag"`
	Type     int    `json:"type"`
	NumItems int    `json:"numItems"`
}

type savedSearchConditionDTO struct {
	Field     string `json:"field"`
	Op        string `json:"op"`
	Value     string `json:"value"`
	Condition string `json:"-"`
	Operator  string `json:"-"`
}

type savedSearchDTO struct {
	Key        string                    `json:"key"`
	Name       string                    `json:"name"`
	Conditions []savedSearchConditionDTO `json:"conditions"`
}

func registerOrgActions(r *Registry) {
	r.Register(Action{
		Name:        "collection.list",
		MCPName:     "list_collections",
		Description: "List all collections in the library.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run:         runCollectionList,
	})
	r.Register(Action{
		Name:        "collection.items",
		MCPName:     "get_collection_items",
		Description: "List the items in one collection.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"collection_key": StringProp("Collection key or name."),
			"collectionKey":  StringProp("Alias for collection_key."),
			"limit":          IntProp("Maximum number of results, up to 500. Defaults to 50."),
		}),
		Run: runCollectionItems,
	})
	r.Register(Action{
		Name:        "collection.create",
		MCPName:     "create_collection",
		Description: "Create a new collection, optionally nested under a parent collection.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"name":      StringProp("Collection name."),
			"parentKey": StringProp("Optional parent collection key or name."),
		}, "name"),
		Run: runCollectionCreate,
	})
	r.Register(Action{
		Name:        "collection.rename",
		MCPName:     "rename_collection",
		Description: "Rename an existing collection.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"collectionKey": StringProp("Collection key or name."),
			"name":          StringProp("New collection name."),
		}, "collectionKey", "name"),
		Run: runCollectionRename,
	})
	r.Register(Action{
		Name:        "collection.move",
		MCPName:     "move_collection",
		Description: "Move a collection under another parent collection, or to top level if parentKey is empty.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"collectionKey": StringProp("Collection key or name."),
			"parentKey":     StringProp("New parent collection key or name; omit or empty for top level."),
		}, "collectionKey"),
		Run: runCollectionMove,
	})
	r.Register(Action{
		Name:        "collection.delete",
		MCPName:     "delete_collection",
		Description: "Delete a collection (and optionally trash its items). Requires confirm=true.",
		Access:      AccessDestructive,
		InputSchema: ObjectSchema(map[string]any{
			"collectionKey": StringProp("Collection key or name."),
			"withItems":     BoolProp("When true, also trash items in the collection."),
			"confirm":       BoolProp("Must be true to confirm deletion."),
		}, "collectionKey", "confirm"),
		Run: runCollectionDelete,
	})
	r.Register(Action{
		Name:        "collection.add_items",
		MCPName:     "add_items_to_collection",
		Description: "Add items to a collection.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"collectionKey": StringProp("Collection key or name."),
			"itemKeys":      StringArrayProp("Item keys to add."),
		}, "collectionKey", "itemKeys"),
		Run: runCollectionAddItems,
	})
	r.Register(Action{
		Name:        "collection.remove_items",
		MCPName:     "remove_items_from_collection",
		Description: "Remove items from a collection.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"collectionKey": StringProp("Collection key or name."),
			"itemKeys":      StringArrayProp("Item keys to remove."),
		}, "collectionKey", "itemKeys"),
		Run: runCollectionRemoveItems,
	})

	r.Register(Action{
		Name:        "tag.list",
		MCPName:     "list_tags",
		Description: "List all tags in the library with their type and item counts.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run:         runTagList,
	})
	r.Register(Action{
		Name:        "tag.add",
		MCPName:     "add_tags",
		Description: "Append tags to the specified items (preserving existing tags and deduplicating).",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"itemKeys": StringArrayProp("Item keys."),
			"tags":     StringArrayProp("Tag names to add."),
		}, "itemKeys", "tags"),
		Run: runTagAdd,
	})
	r.Register(Action{
		Name:        "tag.remove",
		MCPName:     "remove_tags",
		Description: "Remove tags from the specified items.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"itemKeys": StringArrayProp("Item keys."),
			"tags":     StringArrayProp("Tag names to remove."),
		}, "itemKeys", "tags"),
		Run: runTagRemove,
	})
	r.Register(Action{
		Name:        "tag.rename",
		MCPName:     "rename_tag",
		Description: "Rename a tag across the entire library.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"oldName": StringProp("Existing tag name."),
			"newName": StringProp("New tag name."),
		}, "oldName", "newName"),
		Run: runTagRename,
	})
	r.Register(Action{
		Name:        "tag.merge",
		MCPName:     "merge_tag",
		Description: "Merge one tag into another tag across all items.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"from": StringProp("Source tag name to merge from."),
			"into": StringProp("Target tag name to merge into."),
		}, "from", "into"),
		Run: runTagMerge,
	})
	r.Register(Action{
		Name:        "tag.delete",
		MCPName:     "delete_tags",
		Description: "Delete tags from all items in the library. Requires confirm=true.",
		Access:      AccessDestructive,
		InputSchema: ObjectSchema(map[string]any{
			"names":   StringArrayProp("Tag names to delete."),
			"confirm": BoolProp("Must be true to confirm deletion."),
		}, "names", "confirm"),
		Run: runTagDelete,
	})
	r.Register(Action{
		Name:        "tag.delete_automatic",
		MCPName:     "delete_automatic_tags",
		Description: "Delete all automatic tags (type=1) in the library.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{}),
		Run:         runTagDeleteAutomatic,
	})

	r.Register(Action{
		Name:        "search.saved.list",
		MCPName:     "list_saved_searches",
		Description: "List all saved searches in the library.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run:         runSavedSearchList,
	})
	r.Register(Action{
		Name:        "search.saved.save",
		MCPName:     "save_search",
		Description: "Create or update a saved search.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":  StringProp("Optional saved search key; omit to create a new saved search."),
			"name": StringProp("Saved search name."),
			"conditions": ArrayOfObjectsProp("Search conditions.", map[string]any{
				"field": StringProp("Condition field name (e.g. tag, title, itemType)."),
				"op":    StringProp("Condition operator (e.g. is, contains, isNot)."),
				"value": StringProp("Condition value."),
			}, "field", "op", "value"),
		}, "name", "conditions"),
		Run: runSavedSearchSave,
	})
	r.Register(Action{
		Name:        "search.saved.delete",
		MCPName:     "delete_saved_search",
		Description: "Delete a saved search by key.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key": StringProp("Saved search key."),
		}, "key"),
		Run: runSavedSearchDelete,
	})
}

func runCollectionList(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	colls, err := st.Collections(ctx, lib)
	if err != nil {
		return Result{}, err
	}
	withCounts, err := st.ListCollectionsIn(int64(lib))
	if err != nil {
		return Result{}, err
	}
	counts := make(map[int64]int, len(withCounts))
	for _, c := range withCounts {
		counts[c.ID] = c.Count
	}
	out := make([]collectionDTO, 0, len(colls))
	for _, c := range colls {
		out = append(out, collectionDTO{
			Key:       c.Key,
			Name:      c.Name,
			ParentKey: c.ParentKey,
			ItemCount: counts[int64(c.ID)],
		})
	}
	return Result{Data: map[string]any{"collections": out}}, nil
}

func runCollectionItems(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		CollectionKeySnake string `json:"collection_key"`
		CollectionKeyCamel string `json:"collectionKey"`
		Limit              int    `json:"limit"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	target := firstNonEmpty(in.CollectionKeySnake, in.CollectionKeyCamel)
	collID, _, err := ResolveCollectionID(ctx, st, lib, target)
	if err != nil {
		return Result{}, err
	}
	limit := ClampLimit(in.Limit, 50, 500)
	rows, err := st.ListItems(collID, "title", false, limit)
	if err != nil {
		return Result{}, err
	}
	out := make([]itemSummaryDTO, 0, len(rows))
	for _, row := range rows {
		if row.Type == "annotation" {
			continue
		}
		key, err := st.ItemKey(row.ID)
		if err != nil {
			return Result{}, err
		}
		out = append(out, itemSummaryDTO{
			Key:      key,
			ItemType: row.Type,
			Title:    row.Title,
			Creators: splitCreatorsOrg(row.Creators),
			Date:     cite.MultipartToStr(row.Date),
		})
	}
	return Result{Data: map[string]any{"items": out}}, nil
}

func runCollectionCreate(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Name      string `json:"name"`
		ParentKey string `json:"parentKey"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Result{}, fmt.Errorf("%w: missing collection name", ErrInvalidInput)
	}
	var parentID int64
	var parentKey string
	if strings.TrimSpace(in.ParentKey) != "" {
		parentID, parentKey, err = ResolveCollectionID(ctx, st, lib, in.ParentKey)
		if err != nil {
			return Result{}, err
		}
	}
	id, err := st.CreateCollectionIn(int64(lib), name, parentID)
	if err != nil {
		return Result{}, err
	}
	_, key, err := st.CollectionRef(id)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"key":       key,
			"name":      name,
			"parentKey": parentKey,
		},
		Changes: ChangeSet{
			LibraryDirty:   true,
			CollectionKeys: []string{key},
		},
	}, nil
}

func runCollectionRename(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		CollectionKey      string `json:"collectionKey"`
		CollectionKeySnake string `json:"collection_key"`
		Name               string `json:"name"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Result{}, fmt.Errorf("%w: missing collection name", ErrInvalidInput)
	}
	id, key, err := ResolveCollectionID(ctx, st, lib, firstNonEmpty(in.CollectionKey, in.CollectionKeySnake))
	if err != nil {
		return Result{}, err
	}
	if err := st.RenameCollection(id, name); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"key":  key,
			"name": name,
		},
		Changes: ChangeSet{
			LibraryDirty:   true,
			CollectionKeys: []string{key},
		},
	}, nil
}

func runCollectionMove(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		CollectionKey      string `json:"collectionKey"`
		CollectionKeySnake string `json:"collection_key"`
		ParentKey          string `json:"parentKey"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	id, key, err := ResolveCollectionID(ctx, st, lib, firstNonEmpty(in.CollectionKey, in.CollectionKeySnake))
	if err != nil {
		return Result{}, err
	}
	var parentID int64
	var parentKey string
	if strings.TrimSpace(in.ParentKey) != "" {
		parentID, parentKey, err = ResolveCollectionID(ctx, st, lib, in.ParentKey)
		if err != nil {
			return Result{}, err
		}
	}
	if err := st.MoveCollection(id, parentID); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return Result{
		Data: map[string]any{
			"key":       key,
			"parentKey": parentKey,
		},
		Changes: ChangeSet{
			LibraryDirty:   true,
			CollectionKeys: []string{key},
		},
	}, nil
}

func runCollectionDelete(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		CollectionKey      string `json:"collectionKey"`
		CollectionKeySnake string `json:"collection_key"`
		WithItems          bool   `json:"withItems"`
		Confirm            bool   `json:"confirm"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	if err := RequireConfirm(in.Confirm, "delete collection"); err != nil {
		return Result{}, err
	}
	id, key, err := ResolveCollectionID(ctx, st, lib, firstNonEmpty(in.CollectionKey, in.CollectionKeySnake))
	if err != nil {
		return Result{}, err
	}
	if err := st.DeleteCollection(id, in.WithItems); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"key":       key,
			"deleted":   true,
			"withItems": in.WithItems,
		},
		Changes: ChangeSet{
			LibraryDirty:   true,
			CollectionKeys: []string{key},
			AutoBibDirty:   true,
		},
	}, nil
}

func runCollectionAddItems(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		CollectionKey      string   `json:"collectionKey"`
		CollectionKeySnake string   `json:"collection_key"`
		ItemKeys           []string `json:"itemKeys"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	collID, collKey, err := ResolveCollectionID(ctx, st, lib, firstNonEmpty(in.CollectionKey, in.CollectionKeySnake))
	if err != nil {
		return Result{}, err
	}
	itemKeys := cleanNonEmpty(in.ItemKeys)
	itemIDs, err := ResolveItemIDs(st, lib, itemKeys)
	if err != nil {
		return Result{}, err
	}
	added, err := st.AddToCollection(collID, itemIDs)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"collectionKey": collKey,
			"added":         added,
		},
		Changes: ChangeSet{
			LibraryDirty:   true,
			CollectionKeys: []string{collKey},
			ItemKeys:       itemKeys,
			AutoBibDirty:   true,
		},
	}, nil
}

func runCollectionRemoveItems(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		CollectionKey      string   `json:"collectionKey"`
		CollectionKeySnake string   `json:"collection_key"`
		ItemKeys           []string `json:"itemKeys"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	collID, collKey, err := ResolveCollectionID(ctx, st, lib, firstNonEmpty(in.CollectionKey, in.CollectionKeySnake))
	if err != nil {
		return Result{}, err
	}
	itemKeys := cleanNonEmpty(in.ItemKeys)
	itemIDs, err := ResolveItemIDs(st, lib, itemKeys)
	if err != nil {
		return Result{}, err
	}
	removed, err := countCollectionMatches(st, collID, itemIDs)
	if err != nil {
		return Result{}, err
	}
	if err := st.RemoveFromCollection(collID, itemIDs); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"collectionKey": collKey,
			"removed":       removed,
		},
		Changes: ChangeSet{
			LibraryDirty:   true,
			CollectionKeys: []string{collKey},
			ItemKeys:       itemKeys,
			AutoBibDirty:   true,
		},
	}, nil
}

func countCollectionMatches(st *store.Store, collID int64, itemIDs []int64) (int, error) {
	if len(itemIDs) == 0 {
		return 0, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(itemIDs)), ",")
	args := make([]any, 0, len(itemIDs)+1)
	args = append(args, collID)
	for _, id := range itemIDs {
		args = append(args, id)
	}
	r, err := st.Query(`SELECT count(DISTINCT item) AS n FROM collection_items WHERE coll=? AND item IN (`+placeholders+`)`, args...)
	if err != nil {
		return 0, err
	}
	if !r.Next() {
		return 0, nil
	}
	return int(r.Int("n")), nil
}

func runTagList(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	r, err := st.Query(`SELECT t.name AS tag, MIN(t.type) AS type, COUNT(DISTINCT t.item) AS numItems
		FROM tags t
		JOIN items i ON i.id = t.item
		WHERE i.library = ? AND i.deleted = 0
		GROUP BY t.name
		ORDER BY numItems DESC, t.name COLLATE NOCASE`, lib)
	if err != nil {
		return Result{}, err
	}
	out := make([]tagDTO, 0, r.Len())
	for r.Next() {
		out = append(out, tagDTO{
			Tag:      r.Str("tag"),
			Type:     int(r.Int("type")),
			NumItems: int(r.Int("numItems")),
		})
	}
	return Result{Data: map[string]any{"tags": out}}, nil
}

func runTagAdd(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		ItemKeys []string `json:"itemKeys"`
		Tags     []string `json:"tags"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	itemKeys := cleanNonEmpty(in.ItemKeys)
	itemIDs, err := ResolveItemIDs(st, lib, itemKeys)
	if err != nil {
		return Result{}, err
	}
	tagsToAdd := cleanNonEmpty(in.Tags)
	if len(tagsToAdd) == 0 {
		return Result{}, fmt.Errorf("%w: missing tags", ErrInvalidInput)
	}
	updated := 0
	for _, id := range itemIDs {
		data, err := st.ItemData(id)
		if err != nil {
			return Result{}, err
		}
		existing := extractTagNames(data["tags"])
		seen := make(map[string]bool, len(existing))
		for _, t := range existing {
			seen[t] = true
		}
		merged := append([]string{}, existing...)
		changed := false
		for _, t := range tagsToAdd {
			if !seen[t] {
				seen[t] = true
				merged = append(merged, t)
				changed = true
			}
		}
		if !changed {
			continue
		}
		if err := st.SetTags(id, merged); err != nil {
			return Result{}, err
		}
		updated++
	}
	return Result{
		Data: map[string]any{
			"itemKeys": itemKeys,
			"tags":     tagsToAdd,
			"updated":  updated,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     itemKeys,
		},
	}, nil
}

func runTagRemove(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		ItemKeys []string `json:"itemKeys"`
		Tags     []string `json:"tags"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	itemKeys := cleanNonEmpty(in.ItemKeys)
	itemIDs, err := ResolveItemIDs(st, lib, itemKeys)
	if err != nil {
		return Result{}, err
	}
	tagsToRemove := cleanNonEmpty(in.Tags)
	if len(tagsToRemove) == 0 {
		return Result{}, fmt.Errorf("%w: missing tags", ErrInvalidInput)
	}
	drop := make(map[string]bool, len(tagsToRemove))
	for _, t := range tagsToRemove {
		drop[t] = true
	}
	updated := 0
	for _, id := range itemIDs {
		data, err := st.ItemData(id)
		if err != nil {
			return Result{}, err
		}
		existing := extractTagNames(data["tags"])
		kept := make([]string, 0, len(existing))
		removedAny := false
		for _, t := range existing {
			if drop[t] {
				removedAny = true
				continue
			}
			kept = append(kept, t)
		}
		if !removedAny {
			continue
		}
		if err := st.SetTags(id, kept); err != nil {
			return Result{}, err
		}
		updated++
	}
	return Result{
		Data: map[string]any{
			"itemKeys": itemKeys,
			"tags":     tagsToRemove,
			"updated":  updated,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     itemKeys,
		},
	}, nil
}

func runTagRename(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		OldName string `json:"oldName"`
		NewName string `json:"newName"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	oldName := strings.TrimSpace(in.OldName)
	newName := strings.TrimSpace(in.NewName)
	if oldName == "" || newName == "" {
		return Result{}, fmt.Errorf("%w: oldName and newName are required", ErrInvalidInput)
	}
	if err := st.RenameTag(oldName, newName); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"oldName": oldName,
			"newName": newName,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
		},
	}, nil
}

func runTagMerge(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		From string `json:"from"`
		Into string `json:"into"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	from := strings.TrimSpace(in.From)
	into := strings.TrimSpace(in.Into)
	if from == "" || into == "" {
		return Result{}, fmt.Errorf("%w: from and into are required", ErrInvalidInput)
	}
	count, err := st.MergeTagAll(from, into)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"from":        from,
			"into":        into,
			"mergedItems": count,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
		},
	}, nil
}

func runTagDelete(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Names   []string `json:"names"`
		Confirm bool     `json:"confirm"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	if err := RequireConfirm(in.Confirm, "delete tags"); err != nil {
		return Result{}, err
	}
	names := cleanNonEmpty(in.Names)
	if len(names) == 0 {
		return Result{}, fmt.Errorf("%w: missing tag names", ErrInvalidInput)
	}
	if err := st.DeleteTags(names); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"deleted": names,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
		},
	}, nil
}

func runTagDeleteAutomatic(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	n, err := st.DeleteAutomaticTags()
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"deleted": n,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
		},
	}, nil
}

func runSavedSearchList(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	list, err := st.SavedSearches()
	if err != nil {
		return Result{}, err
	}
	out := make([]savedSearchDTO, 0, len(list))
	for _, ss := range list {
		if lib > 0 && ss.Library != 0 && ss.Library != lib {
			continue
		}
		conds := make([]savedSearchConditionDTO, 0, len(ss.Conditions))
		for _, c := range ss.Conditions {
			conds = append(conds, savedSearchConditionDTO{
				Field: c.Condition,
				Op:    c.Operator,
				Value: c.Value,
			})
		}
		out = append(out, savedSearchDTO{
			Key:        ss.Key,
			Name:       ss.Name,
			Conditions: conds,
		})
	}
	return Result{Data: map[string]any{"searches": out}}, nil
}

func runSavedSearchSave(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key        string `json:"key"`
		Name       string `json:"name"`
		Conditions []struct {
			Field     string `json:"field"`
			Op        string `json:"op"`
			Value     string `json:"value"`
			Condition string `json:"condition"`
			Operator  string `json:"operator"`
		} `json:"conditions"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Result{}, fmt.Errorf("%w: missing saved search name", ErrInvalidInput)
	}
	conds := make([]store.Condition, 0, len(in.Conditions))
	condDTOs := make([]savedSearchConditionDTO, 0, len(in.Conditions))
	for _, c := range in.Conditions {
		field := firstNonEmpty(c.Field, c.Condition)
		op := firstNonEmpty(c.Op, c.Operator)
		if field == "" || op == "" {
			return Result{}, fmt.Errorf("%w: condition requires field and op", ErrInvalidInput)
		}
		conds = append(conds, store.Condition{
			Condition: field,
			Operator:  op,
			Value:     c.Value,
		})
		condDTOs = append(condDTOs, savedSearchConditionDTO{
			Field: field,
			Op:    op,
			Value: c.Value,
		})
	}
	key, err := st.SaveSearch(strings.TrimSpace(in.Key), name, conds)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data: savedSearchDTO{
			Key:        key,
			Name:       name,
			Conditions: condDTOs,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
		},
	}, nil
}

func runSavedSearchDelete(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key string `json:"key"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		return Result{}, fmt.Errorf("%w: missing saved search key", ErrInvalidInput)
	}
	ss, err := st.SavedSearchByKey(key)
	if err != nil {
		return Result{}, err
	}
	if ss == nil {
		return Result{}, fmt.Errorf("%w: saved search %s", ErrNotFound, key)
	}
	if err := st.DeleteSavedSearch(key); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"key":     key,
			"deleted": true,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
		},
	}, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func cleanNonEmpty(vals []string) []string {
	out := make([]string, 0, len(vals))
	seen := make(map[string]bool, len(vals))
	for _, v := range vals {
		s := strings.TrimSpace(v)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func splitCreatorsOrg(s string) []string {
	out := []string{}
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func extractTagNames(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, entry := range list {
		switch x := entry.(type) {
		case string:
			if s := strings.TrimSpace(x); s != "" {
				out = append(out, s)
			}
		case map[string]any:
			if s := strings.TrimSpace(itemdata.String(x["tag"])); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}
