package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gotero/internal/itemdata"
	"gotero/internal/reader"
	"gotero/internal/store"
)

func init() {
	RegisterDefaults(registerNotesAnnotsActions)
}

type noteSummaryDTO struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	ParentKey   string `json:"parentKey,omitempty"`
	ParentTitle string `json:"parentTitle,omitempty"`
	Modified    string `json:"modified"`
}

type noteDTO struct {
	Key       string `json:"key"`
	ParentKey string `json:"parentKey,omitempty"`
	Title     string `json:"title"`
	HTML      string `json:"html"`
}

type annotationDTO struct {
	Key           string `json:"key"`
	Type          string `json:"type"`
	Text          string `json:"text"`
	Comment       string `json:"comment"`
	Color         string `json:"color"`
	PageLabel     string `json:"pageLabel"`
	AttachmentKey string `json:"attachmentKey"`
}

func registerNotesAnnotsActions(r *Registry) {
	r.Register(Action{
		Name:        "note.list",
		MCPName:     "list_notes",
		Description: "List notes in the library, optionally filtered by a search query.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"query": StringProp("Optional search query."),
			"limit": IntProp("Maximum number of results, up to 500. Defaults to 50."),
		}),
		Run: runNoteList,
	})
	r.Register(Action{
		Name:        "note.get",
		MCPName:     "get_note",
		Description: "Read a note's title, parent key, and HTML content.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key": StringProp("Note key."),
		}, "key"),
		Run: runNoteGet,
	})
	r.Register(Action{
		Name:        "note.create",
		MCPName:     "create_note",
		Description: "Create a standalone note, collection note, or child note on an item.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"parentKey":     StringProp("Optional parent item key (creates a child note)."),
			"collectionKey": StringProp("Optional collection key or name (for standalone note in collection)."),
			"html":          StringProp("Note HTML content."),
		}, "html"),
		Run: runNoteCreate,
	})
	r.Register(Action{
		Name:        "note.update",
		MCPName:     "update_note",
		Description: "Update the HTML content of an existing note.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":  StringProp("Note key."),
			"html": StringProp("Updated note HTML content."),
		}, "key", "html"),
		Run: runNoteUpdate,
	})
	r.Register(Action{
		Name:        "note.backlinks",
		MCPName:     "get_note_backlinks",
		Description: "List notes that link to the specified item or note.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key": StringProp("Target item or note key."),
		}, "key"),
		Run: runNoteBacklinks,
	})

	r.Register(Action{
		Name:        "annotation.list",
		MCPName:     "get_annotations",
		Description: "Read the annotations of an item's attachment(s) or a specific attachment.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key": StringProp("Item or attachment key."),
		}, "key"),
		Run: runAnnotationList,
	})
	r.Register(Action{
		Name:        "annotation.create",
		MCPName:     "create_annotation",
		Description: "Create a new annotation on an attachment.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"attachmentKey": StringProp("Attachment key."),
			"type":          EnumStringProp("Annotation type. Defaults to highlight.", "highlight", "note", "image", "ink", "underline", "text"),
			"text":          StringProp("Highlighted or quoted text."),
			"comment":       StringProp("Annotation comment."),
			"color":         StringProp("Hex color, e.g. #ffd400."),
			"pageLabel":     StringProp("Page label."),
			"position":      StringProp("Optional Zotero position JSON string or object."),
		}, "attachmentKey"),
		Run: runAnnotationCreate,
	})
	r.Register(Action{
		Name:        "annotation.update",
		MCPName:     "update_annotation",
		Description: "Update text, comment, color, or pageLabel of an existing annotation.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":       StringProp("Annotation key."),
			"text":      StringProp("Updated annotation text."),
			"comment":   StringProp("Updated annotation comment."),
			"color":     StringProp("Updated hex color."),
			"pageLabel": StringProp("Updated page label."),
		}, "key"),
		Run: runAnnotationUpdate,
	})
	r.Register(Action{
		Name:        "annotation.delete",
		MCPName:     "delete_annotation",
		Description: "Delete an annotation by key.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key": StringProp("Annotation key."),
		}, "key"),
		Run: runAnnotationDelete,
	})
}

func runNoteList(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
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
	limit := ClampLimit(in.Limit, 50, 500)
	rows, err := st.ListNotes(lib, in.Query, limit)
	if err != nil {
		return Result{}, err
	}
	out := make([]noteSummaryDTO, 0, len(rows))
	for _, row := range rows {
		var parentKey string
		if row.Parent != 0 {
			parentKey, _ = st.ItemKey(row.Parent)
		}
		out = append(out, noteSummaryDTO{
			Key:         row.Key,
			Title:       row.Title,
			ParentKey:   parentKey,
			ParentTitle: row.ParentTitle,
			Modified:    row.Modified,
		})
	}
	return Result{Data: map[string]any{"notes": out}}, nil
}

func runNoteGet(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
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
	n, err := st.Note(id)
	if err != nil {
		return Result{}, fmt.Errorf("%w: note %s", ErrNotFound, strings.TrimSpace(in.Key))
	}
	var parentKey string
	if n.Parent != 0 {
		parentKey, _ = st.ItemKey(n.Parent)
	}
	return Result{
		Data: noteDTO{
			Key:       n.Key,
			ParentKey: parentKey,
			Title:     store.NoteTitle(n.HTML),
			HTML:      n.HTML,
		},
	}, nil
}

func runNoteCreate(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		ParentKey     string `json:"parentKey"`
		CollectionKey string `json:"collectionKey"`
		HTML          string `json:"html"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	parentKeyIn := strings.TrimSpace(in.ParentKey)
	collKeyIn := strings.TrimSpace(in.CollectionKey)
	if parentKeyIn != "" && collKeyIn != "" {
		return Result{}, fmt.Errorf("%w: cannot specify both parentKey and collectionKey", ErrInvalidInput)
	}

	var parentID int64
	var parentKey string
	if parentKeyIn != "" {
		parentID, err = ResolveItemID(st, lib, parentKeyIn)
		if err != nil {
			return Result{}, err
		}
		parentKey, _ = st.ItemKey(parentID)
	}

	var collID int64
	var collKey string
	if collKeyIn != "" {
		collID, collKey, err = ResolveCollectionID(ctx, st, lib, collKeyIn)
		if err != nil {
			return Result{}, err
		}
	}

	id, err := st.NewNote(parentID, collID)
	if err != nil {
		return Result{}, err
	}
	if err := st.SaveNote(id, in.HTML); err != nil {
		return Result{}, err
	}
	n, err := st.Note(id)
	if err != nil {
		return Result{}, err
	}
	itemKeys := []string{n.Key}
	if parentKey != "" {
		itemKeys = append(itemKeys, parentKey)
	}
	var collKeys []string
	if collKey != "" {
		collKeys = []string{collKey}
	}
	return Result{
		Data: noteDTO{
			Key:       n.Key,
			ParentKey: parentKey,
			Title:     store.NoteTitle(n.HTML),
			HTML:      n.HTML,
		},
		Changes: ChangeSet{
			LibraryDirty:   true,
			NotesChanged:   true,
			ItemKeys:       itemKeys,
			CollectionKeys: collKeys,
		},
	}, nil
}

func runNoteUpdate(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key  string `json:"key"`
		HTML string `json:"html"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	id, err := ResolveItemID(st, lib, in.Key)
	if err != nil {
		return Result{}, err
	}
	n, err := st.Note(id)
	if err != nil {
		return Result{}, fmt.Errorf("%w: note %s", ErrNotFound, strings.TrimSpace(in.Key))
	}
	if err := st.SaveNote(id, in.HTML); err != nil {
		return Result{}, err
	}
	var parentKey string
	if n.Parent != 0 {
		parentKey, _ = st.ItemKey(n.Parent)
	}
	return Result{
		Data: noteDTO{
			Key:       n.Key,
			ParentKey: parentKey,
			Title:     store.NoteTitle(in.HTML),
			HTML:      in.HTML,
		},
		Changes: ChangeSet{
			LibraryDirty: true,
			NotesChanged: true,
			ItemKeys:     []string{n.Key},
		},
	}, nil
}

func runNoteBacklinks(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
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
	itemKey, err := st.ItemKey(id)
	if err != nil {
		return Result{}, err
	}
	if err := st.EnsureNoteLinks(); err != nil {
		return Result{}, err
	}
	refs, err := st.Backlinks(id)
	if err != nil {
		return Result{}, err
	}
	out := make([]noteSummaryDTO, 0, len(refs))
	for _, ref := range refs {
		var parentKey string
		if ref.Parent != 0 {
			parentKey, _ = st.ItemKey(ref.Parent)
		}
		out = append(out, noteSummaryDTO{
			Key:         ref.Key,
			Title:       ref.Title,
			ParentKey:   parentKey,
			ParentTitle: ref.ParentTitle,
			Modified:    ref.Modified,
		})
	}
	return Result{
		Data: map[string]any{
			"key":       itemKey,
			"backlinks": out,
		},
	}, nil
}

func runAnnotationList(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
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
	itemKey, err := st.ItemKey(id)
	if err != nil {
		return Result{}, err
	}
	_, attKeys, err := st.AnnotationSources(id)
	if err != nil {
		return Result{}, err
	}
	if len(attKeys) == 0 {
		children, err := st.Children(ctx, lib, itemKey)
		if err != nil {
			return Result{}, err
		}
		for _, child := range children {
			if child.Data.ItemType == "attachment" {
				attKeys = append(attKeys, child.Key)
			}
		}
	}
	out := make([]annotationDTO, 0)
	for _, attKey := range attKeys {
		annots, err := st.Annotations(ctx, attKey)
		if err != nil {
			return Result{}, err
		}
		for _, a := range annots {
			out = append(out, annotationDTO{
				Key:           a.Key,
				Type:          a.Data.AnnotationType,
				Text:          a.Data.AnnotationText,
				Comment:       a.Data.AnnotationComment,
				Color:         a.Data.AnnotationColor,
				PageLabel:     a.Data.AnnotationPageLabel,
				AttachmentKey: attKey,
			})
		}
	}
	return Result{Data: map[string]any{"annotations": out}}, nil
}

func runAnnotationCreate(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, lib, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		AttachmentKey string          `json:"attachmentKey"`
		Type          string          `json:"type"`
		Text          string          `json:"text"`
		Comment       string          `json:"comment"`
		Color         string          `json:"color"`
		PageLabel     string          `json:"pageLabel"`
		Position      json.RawMessage `json:"position"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	attID, err := ResolveItemID(st, lib, in.AttachmentKey)
	if err != nil {
		return Result{}, err
	}
	if _, _, attErr := st.AttachmentPath(attID); attErr != nil {
		return Result{}, fmt.Errorf("%w: %s is not an attachment", ErrInvalidInput, strings.TrimSpace(in.AttachmentKey))
	}
	attKey, err := st.ItemKey(attID)
	if err != nil {
		return Result{}, err
	}

	annotType := strings.TrimSpace(in.Type)
	if annotType == "" {
		annotType = "highlight"
	}
	if itemdata.AnnotationTypeCode(annotType) == 0 {
		return Result{}, fmt.Errorf("%w: invalid annotation type %q", ErrInvalidInput, annotType)
	}

	color := strings.TrimSpace(in.Color)
	if color == "" {
		color = "#ffd400"
	}

	pos, pageIndex, err := parseAnnotationPosition(in.Position)
	if err != nil {
		return Result{}, err
	}
	sortIndex := fmt.Sprintf("%05d|000000|00000", max(pageIndex, 0))

	key, err := generateUniqueItemKey(st, lib)
	if err != nil {
		return Result{}, err
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	ann := reader.Annotation{
		Key: key,
		Data: reader.AnnotationData{
			Key:                 key,
			ItemType:            "annotation",
			ParentItem:          attKey,
			AnnotationType:      annotType,
			AnnotationText:      in.Text,
			AnnotationComment:   in.Comment,
			AnnotationColor:     color,
			AnnotationPageLabel: in.PageLabel,
			AnnotationSortIndex: sortIndex,
			AnnotationPosition:  pos,
			Tags:                []reader.Tag{},
			DateAdded:           now,
			DateModified:        now,
		},
	}
	if err := st.SaveAnnotation(ctx, ann); err != nil {
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"key":           key,
			"type":          annotType,
			"text":          in.Text,
			"comment":       in.Comment,
			"color":         color,
			"pageLabel":     in.PageLabel,
			"attachmentKey": attKey,
			"position":      ann.Data.AnnotationPosition,
		},
		Changes: ChangeSet{
			LibraryDirty:    true,
			AnnotationsKeys: []string{attKey},
		},
	}, nil
}

func runAnnotationUpdate(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
	st, _, err := RequireStore(env)
	if err != nil {
		return Result{}, err
	}
	var in struct {
		Key       string  `json:"key"`
		Text      *string `json:"text"`
		Comment   *string `json:"comment"`
		Color     *string `json:"color"`
		PageLabel *string `json:"pageLabel"`
	}
	if err := DecodeArgs(raw, &in); err != nil {
		return Result{}, err
	}
	key := strings.TrimSpace(in.Key)
	if key == "" {
		return Result{}, fmt.Errorf("%w: missing annotation key", ErrInvalidInput)
	}
	ann, err := st.Annotation(ctx, key)
	if err != nil {
		if errors.Is(err, reader.ErrNotFound) {
			return Result{}, fmt.Errorf("%w: annotation %s", ErrNotFound, key)
		}
		return Result{}, err
	}
	if in.Text != nil {
		ann.Data.AnnotationText = *in.Text
	}
	if in.Comment != nil {
		ann.Data.AnnotationComment = *in.Comment
	}
	if in.Color != nil {
		ann.Data.AnnotationColor = *in.Color
	}
	if in.PageLabel != nil {
		ann.Data.AnnotationPageLabel = *in.PageLabel
	}
	ann.Data.DateModified = time.Now().UTC().Format("2006-01-02T15:04:05Z")
	if err := st.SaveAnnotation(ctx, ann); err != nil {
		return Result{}, err
	}
	attKey := ann.Data.ParentItem
	return Result{
		Data: annotationDTO{
			Key:           ann.Key,
			Type:          ann.Data.AnnotationType,
			Text:          ann.Data.AnnotationText,
			Comment:       ann.Data.AnnotationComment,
			Color:         ann.Data.AnnotationColor,
			PageLabel:     ann.Data.AnnotationPageLabel,
			AttachmentKey: attKey,
		},
		Changes: ChangeSet{
			LibraryDirty:    true,
			AnnotationsKeys: []string{attKey},
		},
	}, nil
}

func runAnnotationDelete(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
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
		return Result{}, fmt.Errorf("%w: missing annotation key", ErrInvalidInput)
	}
	ann, err := st.Annotation(ctx, key)
	if err != nil {
		if errors.Is(err, reader.ErrNotFound) {
			return Result{}, fmt.Errorf("%w: annotation %s", ErrNotFound, key)
		}
		return Result{}, err
	}
	attKey := ann.Data.ParentItem
	if err := st.DeleteAnnotation(ctx, key); err != nil {
		if errors.Is(err, reader.ErrNotFound) {
			return Result{}, fmt.Errorf("%w: annotation %s", ErrNotFound, key)
		}
		return Result{}, err
	}
	return Result{
		Data: map[string]any{
			"key":           key,
			"attachmentKey": attKey,
			"deleted":       true,
		},
		Changes: ChangeSet{
			LibraryDirty:    true,
			AnnotationsKeys: []string{attKey},
		},
	}, nil
}

func generateUniqueItemKey(st *store.Store, lib int) (string, error) {
	for i := 0; i < 64; i++ {
		key := reader.GenerateKey()
		id, err := st.ItemIDByKey(lib, key)
		if err != nil {
			return "", err
		}
		if id == 0 {
			return key, nil
		}
	}
	return "", fmt.Errorf("ops: failed to generate unique key")
}

func parseAnnotationPosition(raw json.RawMessage) (string, int, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return `{"pageIndex":0,"rects":[]}`, 0, nil
	}
	var posStr string
	if trimmed[0] == '"' {
		if err := json.Unmarshal(trimmed, &posStr); err != nil {
			return "", 0, fmt.Errorf("%w: invalid position string: %v", ErrInvalidInput, err)
		}
		posStr = strings.TrimSpace(posStr)
		if posStr == "" {
			return `{"pageIndex":0,"rects":[]}`, 0, nil
		}
		if !json.Valid([]byte(posStr)) {
			return "", 0, fmt.Errorf("%w: position must be valid JSON", ErrInvalidInput)
		}
	} else if trimmed[0] == '{' {
		if !json.Valid(trimmed) {
			return "", 0, fmt.Errorf("%w: position must be valid JSON", ErrInvalidInput)
		}
		posStr = string(trimmed)
	} else {
		return "", 0, fmt.Errorf("%w: position must be a JSON string or object", ErrInvalidInput)
	}
	var meta struct {
		PageIndex int `json:"pageIndex"`
	}
	_ = json.Unmarshal([]byte(posStr), &meta)
	return posStr, meta.PageIndex, nil
}
