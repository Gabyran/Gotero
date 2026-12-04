package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"gotero/internal/connector"
	"gotero/internal/store"
	"gotero/internal/zschema"
	"gotero/model"
)

func init() {
	RegisterDefaults(registerItemActions)
}

// CreatorInput accepts both Zotero API creator objects and model.Creator or "Last, First" strings.
type CreatorInput struct {
	CreatorType string `json:"creatorType,omitempty"`
	Role        string `json:"role,omitempty"`
	FirstName   string `json:"firstName,omitempty"`
	First       string `json:"first,omitempty"`
	LastName    string `json:"lastName,omitempty"`
	Last        string `json:"last,omitempty"`
	Name        string `json:"name,omitempty"`
	Mode        *int   `json:"mode,omitempty"`
}

func (c *CreatorInput) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if last, first, ok := strings.Cut(s, ","); ok {
			c.LastName = strings.TrimSpace(last)
			c.FirstName = strings.TrimSpace(first)
		} else {
			c.Name = s
		}
		return nil
	}
	type alias CreatorInput
	var a alias
	if err := json.Unmarshal(trimmed, &a); err != nil {
		return err
	}
	*c = CreatorInput(a)
	return nil
}

func registerItemActions(r *Registry) {
	creatorSchema := ArrayOfObjectsProp("Creators list.", map[string]any{
		"creatorType": StringProp("Creator role, e.g. author, editor."),
		"firstName":   StringProp("First name (two-field mode)."),
		"lastName":    StringProp("Last name (two-field mode)."),
		"name":        StringProp("Single-field or institutional name."),
	})

	r.Register(Action{
		Name:        "item.create",
		MCPName:     "create_item",
		Description: "Create a new bibliographic item in the library.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"itemType":      StringProp("Zotero item type, e.g. journalArticle, book, webpage."),
			"title":         StringProp("Item title."),
			"fields":        ObjectProp("Map of Zotero field names to string values."),
			"creators":      creatorSchema,
			"tags":          StringArrayProp("Tag names."),
			"collectionKey": StringProp("Optional collection key or name to add the item to."),
		}, "itemType"),
		Run: runItemCreate,
	})

	r.Register(Action{
		Name:        "item.update",
		MCPName:     "update_item",
		Description: "Update an existing item's type, fields, creators, or tags.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":      StringProp("Item key."),
			"itemType": StringProp("New Zotero item type (remaps compatible fields)."),
			"fields":   ObjectProp("Map of Zotero field names to string values."),
			"creators": creatorSchema,
			"tags":     StringArrayProp("Replacement tag list."),
		}, "key"),
		Run: runItemUpdate,
	})

	r.Register(Action{
		Name:        "item.duplicate",
		MCPName:     "duplicate_item",
		Description: "Duplicate an existing top-level item.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":           StringProp("Source item key."),
			"collectionKey": StringProp("Optional target collection key or name."),
		}, "key"),
		Run: runItemDuplicate,
	})

	r.Register(Action{
		Name:        "item.trash",
		MCPName:     "trash_items",
		Description: "Move one or more items (and their child notes/attachments) to the trash.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"keys": StringArrayProp("Item keys to move to trash."),
		}, "keys"),
		Run: runItemTrash,
	})

	r.Register(Action{
		Name:        "item.restore",
		MCPName:     "restore_items",
		Description: "Restore one or more items from the trash.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"keys": StringArrayProp("Item keys to restore from trash."),
		}, "keys"),
		Run: runItemRestore,
	})

	r.Register(Action{
		Name:        "item.erase",
		MCPName:     "erase_items",
		Description: "Permanently delete one or more items and their stored attachment files. Requires confirm=true.",
		Access:      AccessDestructive,
		InputSchema: ObjectSchema(map[string]any{
			"keys":    StringArrayProp("Item keys to permanently delete."),
			"confirm": BoolProp("Must be true to confirm permanent deletion."),
		}, "keys", "confirm"),
		Run: runItemErase,
	})

	r.Register(Action{
		Name:        "trash.empty",
		MCPName:     "empty_trash",
		Description: "Permanently delete all items currently in the trash. Requires confirm=true.",
		Access:      AccessDestructive,
		InputSchema: ObjectSchema(map[string]any{
			"confirm": BoolProp("Must be true to confirm emptying trash."),
		}, "confirm"),
		Run: runTrashEmpty,
	})

	r.Register(Action{
		Name:        "attachment.add",
		MCPName:     "add_attachment",
		Description: "Attach a local file (imported copy or linked file) to an item or standalone.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"parentKey": StringProp("Optional parent item key. Omit for a standalone attachment."),
			"path":      StringProp("Local file path."),
			"link":      BoolProp("If true, link the file in place instead of importing a copy."),
		}, "path"),
		Run: runAttachmentAdd,
	})

	r.Register(Action{
		Name:        "attachment.rename",
		MCPName:     "rename_attachment",
		Description: "Rename an attachment's underlying file on disk and in the store.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":  StringProp("Attachment item key."),
			"name": StringProp("New filename (extension preserved if omitted)."),
		}, "key", "name"),
		Run: runAttachmentRename,
	})

	r.Register(Action{
		Name:        "item.related.list",
		MCPName:     "list_related_items",
		Description: "List items related to the given item.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key": StringProp("Item key."),
		}, "key"),
		Run: runItemRelatedList,
	})

	r.Register(Action{
		Name:        "item.related.add",
		MCPName:     "add_related_items",
		Description: "Create a bidirectional related-item link between two items.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":        StringProp("First item key."),
			"relatedKey": StringProp("Second item key."),
		}, "key", "relatedKey"),
		Run: runItemRelatedAdd,
	})

	r.Register(Action{
		Name:        "item.related.remove",
		MCPName:     "remove_related_items",
		Description: "Remove a bidirectional related-item link between two items.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":        StringProp("First item key."),
			"relatedKey": StringProp("Second item key."),
		}, "key", "relatedKey"),
		Run: runItemRelatedRemove,
	})

	r.Register(Action{
		Name:        "item.duplicates",
		MCPName:     "find_duplicates",
		Description: "Find groups of potential duplicate items in the library.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run:         runItemDuplicates,
	})

	r.Register(Action{
		Name:        "item.merge",
		MCPName:     "merge_items",
		Description: "Merge duplicate items into a master item, combining tags, collections, children and relations.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"masterKey": StringProp("Master item key to keep."),
			"otherKeys": StringArrayProp("Duplicate item keys to merge into master and trash."),
			"fields":    ObjectProp("Optional field overrides for the merged master item."),
		}, "masterKey", "otherKeys"),
		Run: runItemMerge,
	})

	r.Register(Action{
		Name:        "item.reindex",
		MCPName:     "reindex_item",
		Description: "Rebuild the full-text search index for an item or its attachments.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key": StringProp("Item or attachment key."),
		}, "key"),
		Run: runItemReindex,
	})
}

func runItemCreate(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		ItemType      string            `json:"itemType"`
		Title         string            `json:"title"`
		Fields        map[string]string `json:"fields"`
		Creators      []CreatorInput    `json:"creators"`
		Tags          []string          `json:"tags"`
		CollectionKey string            `json:"collectionKey"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	itemType := strings.TrimSpace(in.ItemType)
	if itemType == "" {
		return Result{}, fmt.Errorf("%w: missing itemType", ErrInvalidInput)
	}
	if itemType == "attachment" || itemType == "annotation" {
		return Result{}, fmt.Errorf("%w: cannot create %s via item.create", ErrInvalidInput, itemType)
	}
	sc, err := zschema.Load()
	if err != nil {
		return Result{}, err
	}
	if sc.Type(itemType) == nil {
		return Result{}, fmt.Errorf("%w: unknown itemType %q", ErrInvalidInput, itemType)
	}
	var collID int64
	if strings.TrimSpace(in.CollectionKey) != "" {
		collID, _, err = ResolveCollectionID(ctx, st, lib, in.CollectionKey)
		if err != nil {
			return Result{}, err
		}
	}
	id, err := st.CreateItem(itemType, collID)
	if err != nil {
		return Result{}, err
	}
	key, err := st.ItemKey(id)
	if err != nil {
		return Result{}, err
	}
	if in.Title != "" || len(in.Fields) > 0 {
		if err := st.EditItem(id, func(d map[string]any) error {
			for k, v := range in.Fields {
				if isReservedItemField(k) {
					continue
				}
				d[k] = v
			}
			if in.Title != "" {
				titleField := sc.FieldForBase(itemType, "title")
				if titleField == "" {
					titleField = "title"
				}
				if _, set := in.Fields[titleField]; !set {
					d[titleField] = in.Title
				}
			}
			return nil
		}); err != nil {
			return Result{}, err
		}
	}
	if len(in.Creators) > 0 {
		if err := st.SetCreators(id, toModelCreators(sc, itemType, in.Creators)); err != nil {
			return Result{}, err
		}
	}
	if len(in.Tags) > 0 {
		if err := st.SetTags(id, in.Tags); err != nil {
			return Result{}, err
		}
	}
	detail, err := getItemDetail(ctx, st, lib, key)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data: detail,
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     []string{key},
			AutoBibDirty: true,
		},
	}, nil
}

func runItemUpdate(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key      string            `json:"key"`
		ItemType string            `json:"itemType"`
		Fields   map[string]string `json:"fields"`
		Creators *[]CreatorInput   `json:"creators"`
		Tags     *[]string         `json:"tags"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	id, err := ResolveItemID(st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	key, err := st.ItemKey(id)
	if err != nil {
		return Result{}, err
	}
	data, err := st.ItemData(id)
	if err != nil {
		return Result{}, err
	}
	curType := textOf(data["itemType"])
	sc, err := zschema.Load()
	if err != nil {
		return Result{}, err
	}
	if newType := strings.TrimSpace(in.ItemType); newType != "" && newType != curType {
		if newType == "attachment" || newType == "annotation" {
			return Result{}, fmt.Errorf("%w: cannot convert item to %s", ErrInvalidInput, newType)
		}
		if sc.Type(newType) == nil {
			return Result{}, fmt.Errorf("%w: unknown itemType %q", ErrInvalidInput, newType)
		}
		if err := st.SetItemType(id, newType); err != nil {
			return Result{}, err
		}
		curType = newType
	}
	if len(in.Fields) > 0 {
		if err := st.EditItem(id, func(d map[string]any) error {
			for k, v := range in.Fields {
				if isReservedItemField(k) {
					continue
				}
				d[k] = v
			}
			return nil
		}); err != nil {
			return Result{}, err
		}
	}
	if in.Creators != nil {
		if err := st.SetCreators(id, toModelCreators(sc, curType, *in.Creators)); err != nil {
			return Result{}, err
		}
	}
	if in.Tags != nil {
		if err := st.SetTags(id, *in.Tags); err != nil {
			return Result{}, err
		}
	}
	detail, err := getItemDetail(ctx, st, lib, key)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data: detail,
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     []string{key},
			AutoBibDirty: true,
		},
	}, nil
}

func runItemDuplicate(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key           string `json:"key"`
		CollectionKey string `json:"collectionKey"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	id, err := ResolveItemID(st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	var collID int64
	if strings.TrimSpace(in.CollectionKey) != "" {
		collID, _, err = ResolveCollectionID(ctx, st, lib, in.CollectionKey)
		if err != nil {
			return Result{}, err
		}
	}
	newID, err := st.DuplicateItem(id, collID)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	newKey, err := st.ItemKey(newID)
	if err != nil {
		return Result{}, err
	}
	detail, err := getItemDetail(ctx, st, lib, newKey)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Data: detail,
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     []string{newKey},
			AutoBibDirty: true,
		},
	}, nil
}

func runItemTrash(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Keys []string `json:"keys"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	ids, keys, err := resolveUniqueItemIDs(st, lib, in.Keys)
	if err != nil {
		return Result{}, err
	}
	count := 0
	for _, id := range ids {
		d, err := st.Detail(id)
		if err == nil && !d.Deleted && d.Type != "annotation" {
			count++
		}
	}
	if err := st.TrashItems(ids); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"trashed": count,
			"keys":    keys,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     keys,
			AutoBibDirty: true,
		},
	}, nil
}

func runItemRestore(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Keys []string `json:"keys"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	ids, keys, err := resolveUniqueItemIDs(st, lib, in.Keys)
	if err != nil {
		return Result{}, err
	}
	count := 0
	for _, id := range ids {
		d, err := st.Detail(id)
		if err == nil && d.Deleted && d.Type != "annotation" {
			count++
		}
	}
	if err := st.RestoreItems(ids); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"restored": count,
			"keys":     keys,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     keys,
			AutoBibDirty: true,
		},
	}, nil
}

func runItemErase(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Keys    []string `json:"keys"`
		Confirm bool     `json:"confirm"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	if err := RequireConfirm(in.Confirm, "erase_items"); err != nil {
		return Result{}, err
	}
	ids, keys, err := resolveUniqueItemIDs(st, lib, in.Keys)
	if err != nil {
		return Result{}, err
	}
	if err := st.EraseItems(ids); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"erased": len(ids),
			"keys":   keys,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     keys,
			AutoBibDirty: true,
		},
	}, nil
}

func runTrashEmpty(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Confirm bool `json:"confirm"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	if err := RequireConfirm(in.Confirm, "empty_trash"); err != nil {
		return Result{}, err
	}
	count := 0
	if r, err := st.Query(`SELECT count(*) AS n FROM items WHERE deleted=1`); err == nil && r.Next() {
		count = int(r.Int("n"))
	}
	if err := st.EmptyTrash(); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"emptied": count,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
			AutoBibDirty: true,
		},
	}, nil
}

func runAttachmentAdd(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		ParentKey string `json:"parentKey"`
		Path      string `json:"path"`
		Link      bool   `json:"link"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	path := strings.TrimSpace(in.Path)
	if path == "" {
		return Result{}, fmt.Errorf("%w: missing path", ErrInvalidInput)
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Result{}, fmt.Errorf("%w: %v", ErrNotFound, err)
		}
		return Result{}, err
	}
	if info.IsDir() {
		return Result{}, fmt.Errorf("%w: %s is a directory", ErrInvalidInput, path)
	}
	if strings.TrimSpace(in.ParentKey) != "" {
		parentID, err := ResolveItemID(st, lib, in.ParentKey)
		if err != nil {
			return Result{}, err
		}
		parentKey, err := st.ItemKey(parentID)
		if err != nil {
			return Result{}, err
		}
		attID, err := st.AddAttachment(parentID, path, in.Link)
		if err != nil {
			return Result{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
		}
		attKey, err := st.ItemKey(attID)
		if err != nil {
			return Result{}, err
		}
		return Result{
			Data: map[string]any{
				"key":       attKey,
				"parentKey": parentKey,
				"path":      path,
				"link":      in.Link,
			},
			Changes: ChangeSet{
				LibraryDirty:   true,
				ItemKeys:       []string{parentKey},
				AttachmentKeys: []string{attKey},
			},
		}, nil
	}

	// Standalone attachment when parentKey is omitted.
	name := filepath.Base(path)
	ct := contentTypeForPath(name)
	data := connector.ItemData{
		ItemType:    "attachment",
		Title:       name,
		ContentType: ct,
	}
	if in.Link {
		abs, _ := filepath.Abs(path)
		if abs != "" {
			path = abs
		}
		data.LinkMode = "linked_file"
		data.Extra = map[string]any{"path": path}
	} else {
		data.LinkMode = "imported_file"
		data.Filename = name
	}
	saved, err := st.SaveItems(ctx, lib, []connector.ItemData{data})
	if err != nil {
		return Result{}, err
	}
	attKey := saved[0].Key
	if !in.Link {
		rawBytes, err := os.ReadFile(path)
		if err != nil {
			return Result{}, err
		}
		if err := st.SaveFile(ctx, attKey, connector.File{Data: rawBytes, ContentType: ct, Filename: name}); err != nil {
			return Result{}, err
		}
	}
	return Result{
		Data: map[string]any{
			"key":       attKey,
			"parentKey": "",
			"path":      path,
			"link":      in.Link,
		},
		Changes: ChangeSet{
			LibraryDirty:   true,
			AttachmentKeys: []string{attKey},
		},
	}, nil
}

func runAttachmentRename(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	id, err := ResolveItemID(st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	attKey, err := st.ItemKey(id)
	if err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(in.Name) == "" {
		return Result{}, fmt.Errorf("%w: missing attachment name", ErrInvalidInput)
	}
	newName, err := st.RenameAttachmentFile(id, in.Name)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return Result{
		Data: map[string]any{
			"key":  attKey,
			"name": newName,
		},
		Changes: ChangeSet{
			LibraryDirty:   true,
			AttachmentKeys: []string{attKey},
		},
	}, nil
}

func runItemRelatedList(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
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
	id, err := ResolveItemID(st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	key, err := st.ItemKey(id)
	if err != nil {
		return Result{}, err
	}
	relIDs, err := st.RelatedItems(id)
	if err != nil {
		return Result{}, err
	}
	related := make([]ItemSummary, 0, len(relIDs))
	for _, rid := range relIDs {
		s, err := itemSummaryByID(st, rid)
		if err != nil {
			return Result{}, err
		}
		related = append(related, s)
	}
	return Result{
		Data: map[string]any{
			"key":     key,
			"related": related,
		},
	}, nil
}

func runItemRelatedAdd(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key        string `json:"key"`
		RelatedKey string `json:"relatedKey"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	idA, err := ResolveItemID(st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	idB, err := ResolveItemID(st, lib, in.RelatedKey)
	if err != nil {
		return Result{}, err
	}
	if idA == idB {
		return Result{}, fmt.Errorf("%w: cannot relate item to itself", ErrInvalidInput)
	}
	keyA, err := st.ItemKey(idA)
	if err != nil {
		return Result{}, err
	}
	keyB, err := st.ItemKey(idB)
	if err != nil {
		return Result{}, err
	}
	if err := st.AddRelated(idA, idB); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return Result{
		Data: map[string]any{
			"key":        keyA,
			"relatedKey": keyB,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     []string{keyA, keyB},
		},
	}, nil
}

func runItemRelatedRemove(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key        string `json:"key"`
		RelatedKey string `json:"relatedKey"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	idA, err := ResolveItemID(st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	idB, err := ResolveItemID(st, lib, in.RelatedKey)
	if err != nil {
		return Result{}, err
	}
	keyA, err := st.ItemKey(idA)
	if err != nil {
		return Result{}, err
	}
	keyB, err := st.ItemKey(idB)
	if err != nil {
		return Result{}, err
	}
	if err := st.RemoveRelated(idA, idB); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"key":        keyA,
			"relatedKey": keyB,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     []string{keyA, keyB},
		},
	}, nil
}

func runItemDuplicates(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct{}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	idGroups, err := st.FindDuplicates(lib)
	if err != nil {
		return Result{}, err
	}
	groups := make([][]ItemSummary, 0, len(idGroups))
	for _, g := range idGroups {
		items := make([]ItemSummary, 0, len(g))
		for _, id := range g {
			s, err := itemSummaryByID(st, id)
			if err != nil {
				return Result{}, err
			}
			items = append(items, s)
		}
		groups = append(groups, items)
	}
	return Result{
		Data: map[string]any{
			"groups": groups,
		},
	}, nil
}

func runItemMerge(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		MasterKey string            `json:"masterKey"`
		OtherKeys []string          `json:"otherKeys"`
		Fields    map[string]string `json:"fields"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	masterID, err := ResolveItemID(st, lib, in.MasterKey)
	if err != nil {
		return Result{}, err
	}
	masterKey, err := st.ItemKey(masterID)
	if err != nil {
		return Result{}, err
	}
	otherIDs, err := ResolveItemIDs(st, lib, in.OtherKeys)
	if err != nil {
		return Result{}, err
	}
	seen := map[int64]bool{masterID: true}
	otherKeys := make([]string, 0, len(otherIDs))
	for _, oid := range otherIDs {
		if seen[oid] {
			return Result{}, fmt.Errorf("%w: duplicate or master key in otherKeys", ErrInvalidInput)
		}
		seen[oid] = true
		okKey, err := st.ItemKey(oid)
		if err != nil {
			return Result{}, err
		}
		otherKeys = append(otherKeys, okKey)
	}
	if err := st.MergeItems(masterID, otherIDs, in.Fields); err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	detail, err := getItemDetail(ctx, st, lib, masterKey)
	if err != nil {
		return Result{}, err
	}
	itemKeys := append([]string{masterKey}, otherKeys...)
	return Result{
		Data: detail,
		Changes: ChangeSet{
			LibraryDirty: true,
			ItemKeys:     itemKeys,
			AutoBibDirty: true,
		},
	}, nil
}

func runItemReindex(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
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
	id, err := ResolveItemID(st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	key, err := st.ItemKey(id)
	if err != nil {
		return Result{}, err
	}
	data, err := st.ItemData(id)
	if err != nil {
		return Result{}, err
	}
	reindexed := []string{}
	if textOf(data["itemType"]) == "attachment" {
		if err := st.ReindexFulltextItem(id); err != nil {
			return Result{}, err
		}
		reindexed = append(reindexed, key)
	} else {
		children, err := st.Children(ctx, lib, key)
		if err != nil {
			return Result{}, err
		}
		for _, child := range children {
			if child.Data.ItemType != "attachment" {
				continue
			}
			cid, err := ResolveItemID(st, lib, child.Key)
			if err != nil {
				return Result{}, err
			}
			if err := st.ReindexFulltextItem(cid); err != nil {
				return Result{}, err
			}
			reindexed = append(reindexed, child.Key)
		}
		if err := st.ReindexFulltextItem(id); err != nil {
			return Result{}, err
		}
		if len(reindexed) == 0 {
			reindexed = append(reindexed, key)
		}
	}
	return Result{
		Data: map[string]any{
			"key":       key,
			"reindexed": reindexed,
		},
		Changes: ChangeSet{
			ItemKeys: []string{key},
		},
	}, nil
}

func resolveUniqueItemIDs(st *store.Store, lib int, rawKeys []string) ([]int64, []string, error) {
	if len(rawKeys) == 0 {
		return nil, nil, fmt.Errorf("%w: missing item keys", ErrInvalidInput)
	}
	ids := make([]int64, 0, len(rawKeys))
	keys := make([]string, 0, len(rawKeys))
	seen := make(map[int64]bool, len(rawKeys))
	for _, k := range rawKeys {
		id, err := ResolveItemID(st, lib, k)
		if err != nil {
			return nil, nil, err
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		canonKey, err := st.ItemKey(id)
		if err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
		keys = append(keys, canonKey)
	}
	return ids, keys, nil
}

func toModelCreators(sc *zschema.Schema, itemType string, inputs []CreatorInput) []model.Creator {
	defaultRole := sc.PrimaryCreatorType(itemType)
	if defaultRole == "" {
		defaultRole = "author"
	}
	out := make([]model.Creator, 0, len(inputs))
	for _, c := range inputs {
		role := strings.TrimSpace(c.CreatorType)
		if role == "" {
			role = strings.TrimSpace(c.Role)
		}
		if role == "" {
			role = defaultRole
		}
		if strings.TrimSpace(c.Name) != "" || (c.Mode != nil && *c.Mode == 1) {
			last := strings.TrimSpace(c.Name)
			if last == "" {
				last = strings.TrimSpace(c.LastName)
			}
			if last == "" {
				last = strings.TrimSpace(c.Last)
			}
			out = append(out, model.Creator{Last: last, Mode: 1, Role: role})
			continue
		}
		first := strings.TrimSpace(c.FirstName)
		if first == "" {
			first = strings.TrimSpace(c.First)
		}
		last := strings.TrimSpace(c.LastName)
		if last == "" {
			last = strings.TrimSpace(c.Last)
		}
		out = append(out, model.Creator{First: first, Last: last, Mode: 0, Role: role})
	}
	return out
}

func isReservedItemField(name string) bool {
	switch name {
	case "key", "version", "itemType", "creators", "tags", "collections", "relations", "dateAdded", "dateModified":
		return true
	}
	return false
}

func contentTypeForPath(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".caj", ".nh", ".kdh":
		return "application/caj"
	case ".epub":
		return "application/epub+zip"
	case ".html", ".htm":
		return "text/html"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		t, _, _ = strings.Cut(t, ";")
		return t
	}
	return "application/octet-stream"
}
