package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gotero/internal/store"
)

// JSON Schema builders shared across all domain actions.

func ObjectSchema(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func StringProp(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func EnumStringProp(description string, values ...string) map[string]any {
	return map[string]any{"type": "string", "description": description, "enum": values}
}

func IntProp(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func BoolProp(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func StringArrayProp(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": description,
		"items":       map[string]any{"type": "string"},
	}
}

func ObjectProp(description string) map[string]any {
	return map[string]any{"type": "object", "description": description}
}

func ArrayOfObjectsProp(description string, props map[string]any, required ...string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": description,
		"items":       ObjectSchema(props, required...),
	}
}

// DecodeArgs unmarshals raw JSON arguments into dst, treating empty/null as zero value.
func DecodeArgs(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	return nil
}

// RequireConfirm enforces explicit confirmation on destructive operations.
func RequireConfirm(confirm bool, opDesc string) error {
	if !confirm {
		return fmt.Errorf("%w: %s requires confirm=true", ErrConfirmationRequired, opDesc)
	}
	return nil
}

// RequireStore checks that env.Store is non-nil.
func RequireStore(env *Env) (*store.Store, int, error) {
	if env == nil || env.Store == nil {
		return nil, 0, fmt.Errorf("%w: store unavailable", ErrInvalidInput)
	}
	lib := env.LibraryID
	if lib == 0 {
		var err error
		lib, err = DefaultLibraryID(context.Background(), env.Store)
		if err != nil {
			return nil, 0, err
		}
	}
	return env.Store, lib, nil
}

// DefaultLibraryID returns the first user library ID (or first library ID).
func DefaultLibraryID(ctx context.Context, st *store.Store) (int, error) {
	if st == nil {
		return 0, fmt.Errorf("%w: nil store", ErrInvalidInput)
	}
	libs, err := st.Libraries(ctx)
	if err != nil {
		return 0, err
	}
	if len(libs) == 0 {
		return 0, fmt.Errorf("%w: library is empty", ErrNotFound)
	}
	for _, l := range libs {
		if l.Type == "user" {
			return l.ID, nil
		}
	}
	return libs[0].ID, nil
}

// ResolveItemID resolves an item key in library lib to its integer ID.
func ResolveItemID(st *store.Store, lib int, key string) (int64, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return 0, fmt.Errorf("%w: missing item key", ErrInvalidInput)
	}
	id, err := st.ItemIDByKey(lib, key)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, fmt.Errorf("%w: item %s", ErrNotFound, key)
	}
	return id, nil
}

// ResolveItemIDs resolves a non-empty list of item keys to integer IDs.
func ResolveItemIDs(st *store.Store, lib int, keys []string) ([]int64, error) {
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: missing item keys", ErrInvalidInput)
	}
	ids := make([]int64, 0, len(keys))
	for _, k := range keys {
		id, err := ResolveItemID(st, lib, k)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// ResolveCollectionID resolves a collection by key (exact) or name (case-insensitive unique match).
func ResolveCollectionID(ctx context.Context, st *store.Store, lib int, keyOrName string) (int64, string, error) {
	keyOrName = strings.TrimSpace(keyOrName)
	if keyOrName == "" {
		return 0, "", fmt.Errorf("%w: missing collection key or name", ErrInvalidInput)
	}
	colls, err := st.Collections(ctx, lib)
	if err != nil {
		return 0, "", err
	}
	for _, c := range colls {
		if c.Key == keyOrName {
			return int64(c.ID), c.Key, nil
		}
	}
	var matched []struct {
		id  int64
		key string
	}
	for _, c := range colls {
		if strings.EqualFold(c.Name, keyOrName) {
			matched = append(matched, struct {
				id  int64
				key string
			}{int64(c.ID), c.Key})
		}
	}
	switch len(matched) {
	case 0:
		return 0, "", fmt.Errorf("%w: collection %s", ErrNotFound, keyOrName)
	case 1:
		return matched[0].id, matched[0].key, nil
	default:
		keys := make([]string, 0, len(matched))
		for _, m := range matched {
			keys = append(keys, m.key)
		}
		return 0, "", fmt.Errorf("%w: ambiguous collection name %q (keys: %s)", ErrInvalidInput, keyOrName, strings.Join(keys, ", "))
	}
}

// ResolveAttachment resolves an item or attachment key to its attachment ID, key, and local file path.
func ResolveAttachment(ctx context.Context, st *store.Store, lib int, key string, pdfOnly bool) (int64, string, string, error) {
	id, err := ResolveItemID(st, lib, key)
	if err != nil {
		return 0, "", "", err
	}
	attKey := key
	_, typ, attErr := st.AttachmentPath(id)
	isMatchingAtt := attErr == nil && (!pdfOnly || typ == "application/pdf")
	if !isMatchingAtt {
		children, err := st.Children(ctx, lib, key)
		if err != nil {
			return 0, "", "", err
		}
		var matches []string
		for _, child := range children {
			if child.Data.ItemType != "attachment" {
				continue
			}
			if pdfOnly && child.Data.ContentType != "application/pdf" {
				continue
			}
			matches = append(matches, child.Key)
		}
		switch len(matches) {
		case 0:
			if pdfOnly {
				return 0, "", "", fmt.Errorf("%w: item %s has no PDF attachment", ErrNotFound, key)
			}
			return 0, "", "", fmt.Errorf("%w: item %s has no attachment", ErrNotFound, key)
		case 1:
			attKey = matches[0]
		default:
			if pdfOnly {
				return 0, "", "", fmt.Errorf("%w: item %s has multiple PDF attachments (%s); specify attachment key", ErrInvalidInput, key, strings.Join(matches, ", "))
			}
			attKey = matches[0]
		}
		id, err = ResolveItemID(st, lib, attKey)
		if err != nil {
			return 0, "", "", err
		}
	}
	path, err := st.AttachmentLocalPath(id)
	if err != nil {
		return 0, "", "", err
	}
	if path == "" {
		return 0, "", "", fmt.Errorf("%w: attachment %s has no local file", ErrNotFound, attKey)
	}
	return id, attKey, path, nil
}

// WriteFileAtomic atomically writes data to path, preserving file permissions if path exists.
func WriteFileAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".gotero-ops-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ClampLimit bounds v within [1, max], using def if v <= 0.
func ClampLimit(v, def, max int) int {
	if v <= 0 {
		return def
	}
	if max > 0 && v > max {
		return max
	}
	return v
}
