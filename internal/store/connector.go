package store

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gotero/internal/connector"
	"gotero/internal/itemdata"
	"gotero/internal/sync"
)

var _ connector.Store = (*Store)(nil)
var _ connector.Prefs = (*Store)(nil)

func (s *Store) PrefBool(key string, fallback bool) bool {
	switch strings.TrimSpace(strings.ToLower(s.Pref(key, ""))) {
	case "":
		return fallback
	case "false", "0", "no":
		return false
	}
	return true
}

const keyChars = "23456789ABCDEFGHIJKLMNPQRSTUVWXYZ"

func (s *Store) Libraries(ctx context.Context) ([]connector.Library, error) {
	r, err := s.Query(`SELECT id, type FROM libraries ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var out []connector.Library
	for r.Next() {
		id := int(r.Int("id"))
		typ := r.Str("type")
		name := "My Library"
		if typ != "" && typ != "user" {
			name = fmt.Sprintf("Group %d", id)
		}
		out = append(out, connector.Library{ID: id, Type: libraryKind(typ), Name: name, Editable: true, FilesEditable: true})
	}
	if len(out) == 0 {
		out = append(out, connector.Library{ID: 1, Type: connector.LibraryTypeUser, Name: "My Library", Editable: true, FilesEditable: true})
	}
	return out, nil
}

func libraryKind(typ string) string {
	if typ == "group" {
		return connector.LibraryTypeGroup
	}
	return connector.LibraryTypeUser
}

func syncLibrary(id int, typ string) sync.Library {
	if libraryKind(typ) == connector.LibraryTypeGroup {
		return sync.Library{Type: sync.GroupLibrary, ID: int64(id)}
	}
	return sync.Library{Type: sync.UserLibrary, ID: int64(id)}
}

func (s *Store) libraryType(id int) (string, error) {
	r, err := s.Query(`SELECT type FROM libraries WHERE id=?`, id)
	if err != nil {
		return "", err
	}
	if r.Next() {
		return r.Str("type"), nil
	}
	return "user", nil
}

func (s *Store) connectorTarget(id int) (connector.Library, error) {
	r, err := s.Query(`SELECT id, type FROM libraries WHERE id=?`, id)
	if err != nil {
		return connector.Library{}, err
	}
	if !r.Next() {
		return connector.Library{}, connector.ErrNotFound
	}
	typ := r.Str("type")
	name := "My Library"
	if libraryKind(typ) == connector.LibraryTypeGroup {
		name = fmt.Sprintf("Group %d", id)
	}
	return connector.Library{ID: id, Type: libraryKind(typ), Name: name, Editable: true, FilesEditable: true}, nil
}

func (s *Store) Collections(ctx context.Context, libraryID int) ([]connector.Collection, error) {
	r, err := s.Query(`SELECT id, key, name, parent, parent_key, version FROM collections WHERE library=? ORDER BY name COLLATE NOCASE`, libraryID)
	if err != nil {
		return nil, err
	}
	out := make([]connector.Collection, 0, r.Len())
	for r.Next() {
		out = append(out, connector.Collection{
			ID: int(r.Int("id")), Key: r.Str("key"), Name: r.Str("name"),
			LibraryID: libraryID, Version: int(r.Int("version")), ParentKey: r.Str("parent_key"),
		})
	}
	return out, nil
}

func (s *Store) ResolveTarget(ctx context.Context, treeViewID string) (connector.Target, error) {
	if treeViewID == "" {
		return connector.Target{}, connector.ErrBadTarget
	}
	kind := treeViewID[:1]
	var id int
	if _, err := fmt.Sscanf(treeViewID[1:], "%d", &id); err != nil {
		return connector.Target{}, connector.ErrBadTarget
	}
	switch kind {
	case "L":
		lib, err := s.connectorTarget(id)
		if err != nil {
			return connector.Target{}, err
		}
		return connector.Target{Library: lib, Editable: lib.Editable}, nil
	case "C":
		r, err := s.Query(`SELECT key, name, library, parent_key, version FROM collections WHERE id=?`, id)
		if err != nil {
			return connector.Target{}, err
		}
		if !r.Next() {
			return connector.Target{}, connector.ErrNotFound
		}
		libID := int(r.Int("library"))
		lib, err := s.connectorTarget(libID)
		if err != nil {
			return connector.Target{}, err
		}
		coll := connector.Collection{ID: id, Key: r.Str("key"), Name: r.Str("name"), LibraryID: libID, ParentKey: r.Str("parent_key"), Version: int(r.Int("version"))}
		return connector.Target{Library: lib, Collection: &coll, Editable: lib.Editable}, nil
	}
	return connector.Target{}, connector.ErrBadTarget
}

func (s *Store) Tags(ctx context.Context, libraryID int) ([]connector.Tag, error) {
	r, err := s.Query(`SELECT t.name AS name, count(*) AS n FROM tags t JOIN items i ON i.id=t.item
		WHERE i.library=? AND i.deleted=0 GROUP BY t.name ORDER BY t.name COLLATE NOCASE`, libraryID)
	if err != nil {
		return nil, err
	}
	out := make([]connector.Tag, 0, r.Len())
	for r.Next() {
		out = append(out, connector.Tag{Tag: r.Str("name"), NumItems: int(r.Int("n"))})
	}
	return out, nil
}

func (s *Store) SaveItems(ctx context.Context, libraryID int, datas []connector.ItemData) ([]connector.Item, error) {
	typ, err := s.libraryType(libraryID)
	if err != nil {
		return nil, err
	}
	lib := syncLibrary(libraryID, typ)
	out := make([]connector.Item, 0, len(datas))
	for _, data := range datas {
		data = data.Clone()
		if data.ItemType == "" {
			return nil, fmt.Errorf("connector: item type required")
		}
		key := data.Key
		var version int
		var dateAdded string
		if key == "" {
			key, err = s.uniqueKey(libraryID)
			if err != nil {
				return nil, err
			}
		} else {
			prev, exists, prevVersion, perr := s.readItem(lib, key)
			if perr != nil {
				return nil, perr
			}
			if exists {
				_ = prevVersion
				version = prev.Version
				dateAdded = prev.DateAdded
				if len(data.Collections) == 0 {
					data.Collections = prev.Collections
				}
			}
		}
		version++
		if data.DateAdded == "" {
			if dateAdded != "" {
				data.DateAdded = dateAdded
			} else {
				data.DateAdded = nowSQL()
			}
		}
		data.Key = key
		data.Version = version
		data.DateModified = nowSQL()
		raw, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		var obj map[string]any
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, err
		}
		if err := s.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: key, Version: version, Synced: false, Data: obj}); err != nil {
			return nil, err
		}
		item, err := s.connectorItem(lib, key)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) MoveItem(ctx context.Context, item connector.Item, libraryID int) (connector.Item, error) {
	from := item.Library.ID
	if from == 0 {
		from = 1
	}
	if from == libraryID {
		return item, nil
	}
	fromType, err := s.libraryType(from)
	if err != nil {
		return connector.Item{}, err
	}
	toType, err := s.libraryType(libraryID)
	if err != nil {
		return connector.Item{}, err
	}
	rec, _, version, err := s.readItem(syncLibrary(from, fromType), item.Key)
	if err != nil {
		return connector.Item{}, err
	}
	if rec == nil {
		return connector.Item{}, connector.ErrNotFound
	}
	if err := s.DeleteObject(ctx, syncLibrary(from, fromType), sync.TypeItem, item.Key); err != nil {
		return connector.Item{}, err
	}
	rec.Version = version + 1
	rec.DateModified = nowSQL()
	raw, err := json.Marshal(rec.Data())
	if err != nil {
		return connector.Item{}, err
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return connector.Item{}, err
	}
	if err := s.PutObject(ctx, syncLibrary(libraryID, toType), sync.TypeItem, &sync.Object{Key: item.Key, Version: rec.Version, Data: obj}); err != nil {
		return connector.Item{}, err
	}
	return s.connectorItem(syncLibrary(libraryID, toType), item.Key)
}

func (s *Store) Items(ctx context.Context, libraryID int) ([]connector.Item, error) {
	typ, err := s.libraryType(libraryID)
	if err != nil {
		return nil, err
	}
	lib := syncLibrary(libraryID, typ)
	r, err := s.Query(`SELECT key FROM items WHERE library=? AND deleted=0 ORDER BY added, key`, libraryID)
	if err != nil {
		return nil, err
	}
	var keys []string
	for r.Next() {
		keys = append(keys, r.Str("key"))
	}
	out := make([]connector.Item, 0, len(keys))
	for _, key := range keys {
		item, err := s.connectorItem(lib, key)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DateAdded < out[j].DateAdded })
	return out, nil
}

func (s *Store) Item(ctx context.Context, libraryID int, key string) (connector.Item, error) {
	typ, err := s.libraryType(libraryID)
	if err != nil {
		return connector.Item{}, err
	}
	return s.connectorItem(syncLibrary(libraryID, typ), key)
}

func (s *Store) Children(ctx context.Context, libraryID int, parentKey string) ([]connector.Item, error) {
	typ, err := s.libraryType(libraryID)
	if err != nil {
		return nil, err
	}
	lib := syncLibrary(libraryID, typ)
	r, err := s.Query(`SELECT c.key FROM items c JOIN items p ON p.id=c.parent WHERE p.key=? AND c.library=? AND c.deleted=0 ORDER BY c.key`, parentKey, libraryID)
	if err != nil {
		return nil, err
	}
	var keys []string
	for r.Next() {
		keys = append(keys, r.Str("key"))
	}
	out := make([]connector.Item, 0, len(keys))
	for _, key := range keys {
		item, err := s.connectorItem(lib, key)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *Store) DeleteItem(ctx context.Context, libraryID int, key string) error {
	typ, err := s.libraryType(libraryID)
	if err != nil {
		return err
	}
	lib := syncLibrary(libraryID, typ)
	rec, _, _, err := s.readItem(lib, key)
	if err != nil {
		return err
	}
	if rec == nil {
		return connector.ErrNotFound
	}
	if err := s.AddDeleted(ctx, lib, sync.TypeItem, key); err != nil {
		return err
	}
	return s.DeleteObject(ctx, lib, sync.TypeItem, key)
}

func (s *Store) SaveFile(ctx context.Context, attachmentKey string, f connector.File) error {
	name := f.Filename
	if name == "" {
		name = "file"
	}
	path := filepath.Join(s.dir, "storage", attachmentKey, filepath.Base(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, f.Data, 0o644); err != nil {
		return err
	}
	return s.Exec(`UPDATE attachments SET path=?, content_type=COALESCE(NULLIF(?,''), content_type) WHERE item=(SELECT id FROM items WHERE key=?)`,
		"storage:"+filepath.Base(name), f.ContentType, attachmentKey)
}

func (s *Store) File(ctx context.Context, attachmentKey string) (connector.File, error) {
	r, err := s.Query(`SELECT content_type FROM attachments WHERE item=(SELECT id FROM items WHERE key=?)`, attachmentKey)
	if err != nil {
		return connector.File{}, err
	}
	if !r.Next() {
		return connector.File{}, connector.ErrNotFound
	}
	data, err := os.ReadFile(s.filePath(attachmentKey))
	if err != nil {
		return connector.File{}, connector.ErrNotFound
	}
	return connector.File{Data: data, ContentType: r.Str("content_type"), Filename: filepath.Base(s.filePath(attachmentKey))}, nil
}

func (s *Store) connectorItem(lib sync.Library, key string) (connector.Item, error) {
	rec, _, version, err := s.readItem(lib, key)
	if err != nil {
		return connector.Item{}, err
	}
	if rec == nil {
		return connector.Item{}, connector.ErrNotFound
	}
	rec.Key = key
	rec.Version = version
	raw, err := json.Marshal(rec.Data())
	if err != nil {
		return connector.Item{}, err
	}
	var data connector.ItemData
	if err := json.Unmarshal(raw, &data); err != nil {
		return connector.Item{}, err
	}
	item := connector.Item{Data: data}
	typ, err := s.libraryType(int(lib.ID))
	if err != nil {
		return connector.Item{}, err
	}
	item.Key = key
	item.Version = version
	item.DateAdded = rec.DateAdded
	item.Library = connector.LibraryRef{Type: libraryKind(typ), ID: int(lib.ID)}
	item.Data.Key = key
	item.Data.Version = version
	if item.Data.DateAdded == "" {
		item.Data.DateAdded = rec.DateAdded
	}
	if item.Data.DateModified == "" {
		item.Data.DateModified = rec.DateModified
	}
	return item, nil
}

func (s *Store) uniqueKey(libraryID int) (string, error) {
	for i := 0; i < 64; i++ {
		key, err := randomKey()
		if err != nil {
			return "", err
		}
		r, err := s.Query(`SELECT 1 FROM items WHERE library=? AND key=?`, libraryID, key)
		if err != nil {
			return "", err
		}
		if !r.Next() {
			return key, nil
		}
	}
	return "", fmt.Errorf("store: no free item key")
}

func randomKey() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, 8)
	for i, v := range b {
		out[i] = keyChars[int(v)%len(keyChars)]
	}
	return string(out), nil
}

func nowSQL() string {
	return time.Now().UTC().Format("2006-01-02 15:04:05")
}

var _ = itemdata.String
var _ = strings.TrimSpace
