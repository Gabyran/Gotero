package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gotero/internal/itemdata"
	"gotero/internal/sync"
	"gotero/model"
	"gotero/tokenize"
)

func libKey(lib sync.Library) string { return lib.String() }

var _ sync.Store = (*Store)(nil)

func (s *Store) LibraryVersion(ctx context.Context, lib sync.Library) (int, error) {
	r, err := s.Query(`SELECT version FROM sync_library WHERE lib=?`, libKey(lib))
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return int(r.Int("version")), nil
	}
	return 0, nil
}

func (s *Store) SetLibraryVersion(ctx context.Context, lib sync.Library, version int) error {
	return s.syncLibField(lib, "version", version)
}

func (s *Store) StorageVersion(ctx context.Context, lib sync.Library) (int, error) {
	r, err := s.Query(`SELECT storage_version FROM sync_library WHERE lib=?`, libKey(lib))
	if err != nil {
		return 0, err
	}
	if r.Next() {
		return int(r.Int("storage_version")), nil
	}
	return 0, nil
}

func (s *Store) SetStorageVersion(ctx context.Context, lib sync.Library, version int) error {
	return s.syncLibField(lib, "storage_version", version)
}

func (s *Store) syncLibField(lib sync.Library, field string, version int) error {
	key := libKey(lib)
	if err := s.Exec(`INSERT OR IGNORE INTO sync_library(lib) VALUES(?)`, key); err != nil {
		return err
	}
	switch field {
	case "version":
		return s.Exec(`UPDATE sync_library SET version=? WHERE lib=?`, version, key)
	case "storage_version":
		return s.Exec(`UPDATE sync_library SET storage_version=? WHERE lib=?`, version, key)
	case "fulltext_version":
		return s.Exec(`UPDATE sync_library SET fulltext_version=? WHERE lib=?`, version, key)
	}
	return fmt.Errorf("store: unknown library field %q", field)
}

func (s *Store) GetObject(ctx context.Context, lib sync.Library, typ sync.ObjectType, key string) (*sync.Object, bool, error) {
	r, err := s.Query(`SELECT version, synced, json FROM sync_object WHERE lib=? AND type=? AND key=?`, libKey(lib), string(typ), key)
	if err != nil {
		return nil, false, err
	}
	if r.Next() {
		var data map[string]any
		if err := json.Unmarshal([]byte(r.Str("json")), &data); err != nil {
			return nil, false, fmt.Errorf("store: decode %s %s: %w", typ, key, err)
		}
		return &sync.Object{Key: key, Version: int(r.Int("version")), Synced: r.Int("synced") != 0, Data: data}, true, nil
	}
	return s.localObject(lib, typ, key)
}

func (s *Store) localObject(lib sync.Library, typ sync.ObjectType, key string) (*sync.Object, bool, error) {
	var data map[string]any
	switch typ {
	case sync.TypeItem:
		rec, synced, version, err := s.readItem(lib, key)
		if err != nil {
			return nil, false, err
		}
		if rec == nil {
			return nil, false, nil
		}
		data = rec.Data()
		data["key"] = key
		return &sync.Object{Key: key, Version: version, Synced: synced, Data: data}, true, nil
	case sync.TypeCollection:
		rec, synced, version, err := s.readCollection(lib, key)
		if err != nil {
			return nil, false, err
		}
		if rec == nil {
			return nil, false, nil
		}
		data = rec
		return &sync.Object{Key: key, Version: version, Synced: synced, Data: data}, true, nil
	case sync.TypeSearch:
		rec, synced, version, err := s.readSearch(lib, key)
		if err != nil {
			return nil, false, err
		}
		if rec == nil {
			return nil, false, nil
		}
		data = rec
		return &sync.Object{Key: key, Version: version, Synced: synced, Data: data}, true, nil
	}
	return nil, false, nil
}

func (s *Store) PutObject(ctx context.Context, lib sync.Library, typ sync.ObjectType, obj *sync.Object) error {
	if obj == nil {
		return fmt.Errorf("store: nil object")
	}
	if typ == sync.TypeItem {
		_, err := s.putItemObjects(ctx, lib, []*sync.Object{obj})
		return err
	}
	data := obj.Data
	if data == nil {
		data = map[string]any{}
	}
	if _, ok := data["key"]; !ok {
		data["key"] = obj.Key
	}
	if obj.Version != 0 {
		data["version"] = obj.Version
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	key := libKey(lib)
	if err := s.Exec(`INSERT INTO sync_object(lib, type, key, version, synced, json) VALUES(?,?,?,?,?,?)
		ON CONFLICT(lib, type, key) DO UPDATE SET version=excluded.version, synced=excluded.synced, json=excluded.json`,
		key, string(typ), obj.Key, obj.Version, boolInt(obj.Synced), string(raw)); err != nil {
		return err
	}
	switch typ {
	case sync.TypeCollection:
		if err := s.writeCollection(lib, obj.Key, data, obj.Version, obj.Synced); err != nil {
			return err
		}
	case sync.TypeSearch:
		if err := s.writeSearch(lib, obj.Key, data, obj.Version, obj.Synced); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeleteObject(ctx context.Context, lib sync.Library, typ sync.ObjectType, key string) error {
	keyLib := libKey(lib)
	if err := s.Exec(`DELETE FROM sync_object WHERE lib=? AND type=? AND key=?`, keyLib, string(typ), key); err != nil {
		return err
	}
	switch typ {
	case sync.TypeItem:
		id, err := s.itemID(lib, key)
		if err != nil || id == 0 {
			return err
		}
		for _, q := range []string{
			`DELETE FROM fields WHERE item=?`,
			`DELETE FROM creators WHERE item=?`,
			`DELETE FROM tags WHERE item=?`,
			`DELETE FROM relations WHERE item=?`,
			`DELETE FROM collection_items WHERE item=?`,
			`DELETE FROM notes WHERE item=?`,
			`DELETE FROM attachments WHERE item=?`,
			`DELETE FROM annotations WHERE item=?`,
			`DELETE FROM bodies WHERE item=?`,
			`DELETE FROM search WHERE rowid=?`,
			`DELETE FROM fulltext_doc WHERE item=?`,
			`DELETE FROM annotation_image WHERE item=?`,
			`DELETE FROM view_state WHERE item=?`,
			`DELETE FROM note_links WHERE note=?`,
			`DELETE FROM note_links WHERE item=?`,
			`DELETE FROM items WHERE id=?`,
		} {
			if err := s.Exec(q, id); err != nil {
				return err
			}
		}
	case sync.TypeCollection:
		if err := s.Exec(`DELETE FROM collections WHERE library=? AND key=?`, int(lib.ID), key); err != nil {
			return err
		}
		if err := s.Exec(`DELETE FROM collection_items WHERE coll NOT IN (SELECT id FROM collections)`); err != nil {
			return err
		}
	case sync.TypeSearch:
		if err := s.Exec(`DELETE FROM saved_searches WHERE library=? AND key=?`, int(lib.ID), key); err != nil {
			return err
		}
		if err := s.Exec(`DELETE FROM saved_search_conditions WHERE search NOT IN (SELECT id FROM saved_searches)`); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ListObjects(ctx context.Context, lib sync.Library, typ sync.ObjectType) ([]*sync.Object, error) {
	r, err := s.Query(`SELECT key, version, synced, json FROM sync_object WHERE lib=? AND type=? ORDER BY key`, libKey(lib), string(typ))
	if err != nil {
		return nil, err
	}
	out := make([]*sync.Object, 0, r.Len())
	for r.Next() {
		var data map[string]any
		if err := json.Unmarshal([]byte(r.Str("json")), &data); err != nil {
			continue
		}
		out = append(out, &sync.Object{Key: r.Str("key"), Version: int(r.Int("version")), Synced: r.Int("synced") != 0, Data: data})
	}
	return out, nil
}

func (s *Store) keysWhere(lib sync.Library, typ sync.ObjectType, where string, args ...any) ([]string, error) {
	q := `SELECT key FROM sync_object WHERE lib=? AND type=?` + where + ` ORDER BY key`
	args = append([]any{libKey(lib), string(typ)}, args...)
	r, err := s.Query(q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, r.Len())
	for r.Next() {
		out = append(out, r.Str("key"))
	}
	return out, nil
}

func (s *Store) UnsyncedKeys(ctx context.Context, lib sync.Library, typ sync.ObjectType) ([]string, error) {
	return s.keysWhere(lib, typ, ` AND synced=0`)
}

func (s *Store) MarkSynced(ctx context.Context, lib sync.Library, typ sync.ObjectType, key string, version int) error {
	if version > 0 {
		return s.Exec(`UPDATE sync_object SET synced=1, version=?, json=json_set(json, '$.version', ?) WHERE lib=? AND type=? AND key=?`,
			version, version, libKey(lib), string(typ), key)
	}
	return s.Exec(`UPDATE sync_object SET synced=1 WHERE lib=? AND type=? AND key=?`, libKey(lib), string(typ), key)
}

func (s *Store) QueuedKeys(ctx context.Context, lib sync.Library, typ sync.ObjectType) ([]string, error) {
	r, err := s.Query(`SELECT key FROM sync_queue WHERE lib=? AND type=? ORDER BY rowid`, libKey(lib), string(typ))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, r.Len())
	for r.Next() {
		out = append(out, r.Str("key"))
	}
	return out, nil
}

func (s *Store) QueueKeys(ctx context.Context, lib sync.Library, typ sync.ObjectType, keys ...string) error {
	for _, key := range keys {
		if err := s.Exec(`INSERT OR IGNORE INTO sync_queue(lib, type, key) VALUES(?,?,?)`, libKey(lib), string(typ), key); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) UnqueueKeys(ctx context.Context, lib sync.Library, typ sync.ObjectType, keys ...string) error {
	for _, key := range keys {
		if err := s.Exec(`DELETE FROM sync_queue WHERE lib=? AND type=? AND key=?`, libKey(lib), string(typ), key); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeletedKeys(ctx context.Context, lib sync.Library, typ sync.ObjectType) ([]string, error) {
	r, err := s.Query(`SELECT key FROM sync_deleted WHERE lib=? AND type=? ORDER BY rowid`, libKey(lib), string(typ))
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, r.Len())
	for r.Next() {
		out = append(out, r.Str("key"))
	}
	return out, nil
}

func (s *Store) AddDeleted(ctx context.Context, lib sync.Library, typ sync.ObjectType, key string) error {
	return s.Exec(`INSERT OR IGNORE INTO sync_deleted(lib, type, key) VALUES(?,?,?)`, libKey(lib), string(typ), key)
}

func (s *Store) RemoveDeleted(ctx context.Context, lib sync.Library, typ sync.ObjectType, keys ...string) error {
	for _, key := range keys {
		if err := s.Exec(`DELETE FROM sync_deleted WHERE lib=? AND type=? AND key=?`, libKey(lib), string(typ), key); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) GetCache(ctx context.Context, lib sync.Library, typ sync.ObjectType, key string, version int) (map[string]any, bool, error) {
	r, err := s.Query(`SELECT json FROM sync_cache WHERE lib=? AND type=? AND key=? AND version=?`, libKey(lib), string(typ), key, version)
	if err != nil {
		return nil, false, err
	}
	if !r.Next() {
		return nil, false, nil
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(r.Str("json")), &data); err != nil {
		return nil, false, err
	}
	return data, true, nil
}

func (s *Store) PutCache(ctx context.Context, lib sync.Library, typ sync.ObjectType, key string, version int, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return s.Exec(`INSERT OR REPLACE INTO sync_cache(lib, type, key, version, json) VALUES(?,?,?,?,?)`,
		libKey(lib), string(typ), key, version, string(raw))
}

type syncSettingValue struct {
	Value   any `json:"value"`
	Version int `json:"version"`
	Synced  bool
}

func (s *Store) Settings(ctx context.Context, lib sync.Library) (map[string]sync.Setting, error) {
	r, err := s.Query(`SELECT key, json, version, synced FROM sync_setting WHERE lib=?`, libKey(lib))
	if err != nil {
		return nil, err
	}
	out := map[string]sync.Setting{}
	for r.Next() {
		setting, err := decodeSetting(r.Str("json"), int(r.Int("version")), r.Int("synced") != 0)
		if err != nil {
			return nil, err
		}
		out[r.Str("key")] = setting
	}
	return out, nil
}

func (s *Store) GetSetting(ctx context.Context, lib sync.Library, key string) (sync.Setting, bool, error) {
	r, err := s.Query(`SELECT json, version, synced FROM sync_setting WHERE lib=? AND key=?`, libKey(lib), key)
	if err != nil {
		return sync.Setting{}, false, err
	}
	if !r.Next() {
		return sync.Setting{}, false, nil
	}
	setting, err := decodeSetting(r.Str("json"), int(r.Int("version")), r.Int("synced") != 0)
	if err != nil {
		return sync.Setting{}, false, err
	}
	return setting, true, nil
}

func (s *Store) PutSetting(ctx context.Context, lib sync.Library, key string, setting sync.Setting) error {
	raw, err := json.Marshal(map[string]any{"value": setting.Value, "version": setting.Version})
	if err != nil {
		return err
	}
	return s.Exec(`INSERT INTO sync_setting(lib, key, json, version, synced) VALUES(?,?,?,?,?)
		ON CONFLICT(lib, key) DO UPDATE SET json=excluded.json, version=excluded.version, synced=excluded.synced`,
		libKey(lib), key, string(raw), setting.Version, boolInt(setting.Synced))
}

func (s *Store) DeleteSetting(ctx context.Context, lib sync.Library, key string) error {
	return s.Exec(`DELETE FROM sync_setting WHERE lib=? AND key=?`, libKey(lib), key)
}

func decodeSetting(raw string, version int, synced bool) (sync.Setting, error) {
	var stored struct {
		Value   any `json:"value"`
		Version int `json:"version"`
	}
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		return sync.Setting{}, err
	}
	if stored.Version == 0 {
		stored.Version = version
	}
	return sync.Setting{Value: stored.Value, Version: stored.Version, Synced: synced}, nil
}

func (s *Store) itemID(lib sync.Library, key string) (int64, error) {
	r, err := s.Query(`SELECT id FROM items WHERE library=? AND key=?`, int(lib.ID), key)
	if err != nil {
		return 0, err
	}
	if !r.Next() {
		return 0, nil
	}
	return r.Int("id"), nil
}

func (s *Store) readItem(lib sync.Library, key string) (*itemdata.Record, bool, int, error) {
	r, err := s.Query(`SELECT id, type, CASE WHEN parent_key<>'' THEN parent_key ELSE COALESCE((SELECT p.key FROM items p WHERE p.id=items.parent), '') END AS parent_key, version, synced, deleted, added, modified, title FROM items WHERE library=? AND key=?`, int(lib.ID), key)
	if err != nil {
		return nil, false, 0, err
	}
	if !r.Next() {
		return nil, false, 0, nil
	}
	id := r.Int("id")
	rec := &itemdata.Record{
		Key: key, Type: r.Str("type"), ParentKey: r.Str("parent_key"),
		Version: int(r.Int("version")), Deleted: r.Int("deleted") != 0,
		DateAdded: r.Str("added"), DateModified: r.Str("modified"), Title: r.Str("title"),
	}
	fr, err := s.Query(`SELECT name, val FROM fields WHERE item=? ORDER BY rowid`, id)
	if err != nil {
		return nil, false, 0, err
	}
	for fr.Next() {
		rec.Fields = append(rec.Fields, model.Field{Name: fr.Str("name"), Value: fr.Str("val")})
	}
	rec.Title = fieldValue(rec.Fields, "title")
	cr, err := s.Query(`SELECT first, last, mode, role FROM creators WHERE item=? ORDER BY ord`, id)
	if err != nil {
		return nil, false, 0, err
	}
	for cr.Next() {
		rec.Creators = append(rec.Creators, model.Creator{First: cr.Str("first"), Last: cr.Str("last"), Mode: int(cr.Int("mode")), Role: cr.Str("role")})
	}
	tr, err := s.Query(`SELECT name, type FROM tags WHERE item=? ORDER BY name`, id)
	if err != nil {
		return nil, false, 0, err
	}
	for tr.Next() {
		rec.Tags = append(rec.Tags, tr.Str("name"))
		if typ := int(tr.Int("type")); typ != 0 {
			if rec.TagTypes == nil {
				rec.TagTypes = map[string]int{}
			}
			rec.TagTypes[tr.Str("name")] = typ
		}
	}
	clr, err := s.Query(`SELECT c.key FROM collection_items ci JOIN collections c ON c.id=ci.coll WHERE ci.item=? ORDER BY c.key`, id)
	if err != nil {
		return nil, false, 0, err
	}
	for clr.Next() {
		rec.Collections = append(rec.Collections, clr.Str("key"))
	}
	rr, err := s.Query(`SELECT predicate, object FROM relations WHERE item=? ORDER BY predicate`, id)
	if err != nil {
		return nil, false, 0, err
	}
	for rr.Next() {
		if rec.Relations == nil {
			rec.Relations = map[string][]string{}
		}
		pred := rr.Str("predicate")
		rec.Relations[pred] = append(rec.Relations[pred], rr.Str("object"))
	}
	nr, err := s.Query(`SELECT html FROM notes WHERE item=?`, id)
	if err != nil {
		return nil, false, 0, err
	}
	if nr.Next() {
		rec.Note = nr.Str("html")
	}
	ar, err := s.Query(`SELECT link_mode, content_type, path, hash, mtime FROM attachments WHERE item=?`, id)
	if err != nil {
		return nil, false, 0, err
	}
	if ar.Next() {
		rec.Attachment.LinkMode = ar.Str("link_mode")
		rec.Attachment.ContentType = ar.Str("content_type")
		rec.Attachment.Path = ar.Str("path")
		rec.Attachment.MD5 = ar.Str("hash")
		rec.Attachment.MTime = ar.Int("mtime")
		if strings.HasPrefix(rec.Attachment.Path, "storage:") {
			rec.Attachment.Filename = strings.TrimPrefix(rec.Attachment.Path, "storage:")
		}
	}
	anr, err := s.Query(`SELECT type, author, text, comment, color, page, sort, position, external FROM annotations WHERE item=?`, id)
	if err != nil {
		return nil, false, 0, err
	}
	if anr.Next() {
		rec.Annotation.Type = itemdata.AnnotationTypeName(int(anr.Int("type")))
		rec.Annotation.Author = anr.Str("author")
		rec.Annotation.Text = anr.Str("text")
		rec.Annotation.Comment = anr.Str("comment")
		rec.Annotation.Color = anr.Str("color")
		rec.Annotation.Page = anr.Str("page")
		rec.Annotation.Sort = anr.Str("sort")
		rec.Annotation.Position = anr.Str("position")
		rec.Annotation.External = anr.Int("external") != 0
	}
	return rec, r.Int("synced") != 0, int(r.Int("version")), nil
}

type preparedItemObj struct {
	obj       *sync.Object
	rec       *itemdata.Record
	rawJSON   string
	title     string
	creators  string
	sortDate  string
	listable  int
	id        int64
	isNew     bool
	parentID  int64
}

func (s *Store) ItemIDsByKeys(libID int, keys []string) (map[string]int64, error) {
	return s.itemIDsByKeys(libID, keys)
}

func (s *Store) itemIDsByKeys(libID int, keys []string) (map[string]int64, error) {
	out := make(map[string]int64, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	const chunk = 400
	for start := 0; start < len(keys); start += chunk {
		end := start + chunk
		if end > len(keys) {
			end = len(keys)
		}
		part := keys[start:end]
		args := make([]any, 0, len(part)+1)
		args = append(args, libID)
		var ph strings.Builder
		for i, k := range part {
			if i > 0 {
				ph.WriteByte(',')
			}
			ph.WriteByte('?')
			args = append(args, k)
		}
		r, err := s.Query(`SELECT key, id FROM items WHERE library=? AND key IN (`+ph.String()+`)`, args...)
		if err != nil {
			return nil, err
		}
		for r.Next() {
			out[r.Str("key")] = r.Int("id")
		}
	}
	return out, nil
}

func (s *Store) collectionIDMap(libID int) (map[string]int64, error) {
	r, err := s.Query(`SELECT key, id FROM collections WHERE library=?`, libID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, r.Len())
	for r.Next() {
		out[r.Str("key")] = r.Int("id")
	}
	return out, nil
}

func inlineSearchText(title, creators string, rec *itemdata.Record) string {
	parts := make([]string, 0, 2+len(rec.Fields)+len(rec.Tags)+1)
	parts = append(parts, title, creators)
	for _, f := range rec.Fields {
		if f.Name == "date" {
			continue
		}
		parts = append(parts, f.Value)
	}
	parts = append(parts, rec.Tags...)
	if rec.Type == "note" && rec.Note != "" {
		parts = append(parts, model.StripHTML(rec.Note))
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

func appendMultiInsert(stmts []Stmt, prefix, tuple, suffix string, cols, maxRows int, args []any) []Stmt {
	total := len(args) / cols
	if total == 0 {
		return stmts
	}
	for start := 0; start < total; start += maxRows {
		end := start + maxRows
		if end > total {
			end = total
		}
		n := end - start
		var sb strings.Builder
		sb.Grow(len(prefix) + n*(len(tuple)+1) + len(suffix))
		sb.WriteString(prefix)
		for i := 0; i < n; i++ {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(tuple)
		}
		sb.WriteString(suffix)
		stmts = append(stmts, Stmt{
			SQL:  sb.String(),
			Args: args[start*cols : end*cols],
		})
	}
	return stmts
}

func appendChunkedDelete(stmts []Stmt, prefix string, ids []int64) []Stmt {
	const chunk = 400
	for start := 0; start < len(ids); start += chunk {
		end := start + chunk
		if end > len(ids) {
			end = len(ids)
		}
		n := end - start
		var sb strings.Builder
		sb.Grow(len(prefix) + n*2 + 2)
		sb.WriteString(prefix)
		sb.WriteByte('(')
		args := make([]any, n)
		for i := 0; i < n; i++ {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteByte('?')
			args[i] = ids[start+i]
		}
		sb.WriteByte(')')
		stmts = append(stmts, Stmt{SQL: sb.String(), Args: args})
	}
	return stmts
}

func (s *Store) orphanParentKeys(libID int, keys []string) (map[string]bool, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	const chunk = 400
	var out map[string]bool
	for start := 0; start < len(keys); start += chunk {
		end := start + chunk
		if end > len(keys) {
			end = len(keys)
		}
		part := keys[start:end]
		ph := strings.Repeat("?,", len(part))
		ph = ph[:len(ph)-1]
		args := make([]any, 0, len(part)+1)
		args = append(args, libID)
		for _, k := range part {
			args = append(args, k)
		}
		r, err := s.Query(`SELECT DISTINCT parent_key FROM items WHERE library=? AND parent_key IN (`+ph+`)`, args...)
		if err != nil {
			return nil, err
		}
		for r.Next() {
			if out == nil {
				out = make(map[string]bool)
			}
			out[r.Str("parent_key")] = true
		}
	}
	return out, nil
}

func (s *Store) isOplogSuppressed() bool {
	r, err := s.Query(`SELECT v FROM webdav_sync_meta WHERE k='oplog_suppress'`)
	if err != nil || !r.Next() {
		return false
	}
	return r.Str("v") == "1"
}

func itemOpEntityType(typ string) string {
	switch typ {
	case "note":
		return "note"
	case "annotation":
		return "annotation"
	default:
		return "item"
	}
}

func (s *Store) putItemObjects(ctx context.Context, lib sync.Library, objs []*sync.Object) ([]*itemdata.Record, error) {
	if len(objs) == 0 {
		return nil, nil
	}
	libID := int(lib.ID)
	lKey := libKey(lib)
	prepared := make([]preparedItemObj, 0, len(objs))
	keySet := make(map[string]bool, len(objs)*2)
	lookupKeys := make([]string, 0, len(objs)*2)
	objKeys := make([]string, 0, len(objs))
	objKeySeen := make(map[string]bool, len(objs))
	needColls := false

	for _, obj := range objs {
		if obj == nil {
			return nil, fmt.Errorf("store: nil object")
		}
		data := obj.Data
		if data == nil {
			data = map[string]any{}
		}
		if _, ok := data["key"]; !ok {
			data["key"] = obj.Key
		}
		if obj.Version != 0 {
			data["version"] = obj.Version
		}
		if mode, _ := data["linkMode"].(string); mode == "linked_file" || mode == "2" {
			if p, _ := data["path"].(string); p != "" {
				data["path"] = s.linkedAttachmentStoredPath(p)
			}
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		rec := itemdata.Parse(data)
		rec.Key = obj.Key
		rec.Version = obj.Version
		title := itemTitle(rec)
		if rec.Type == "note" {
			title = noteTitle(rec.Note)
		}
		if len(rec.Collections) > 0 {
			needColls = true
		}
		if !keySet[obj.Key] {
			keySet[obj.Key] = true
			lookupKeys = append(lookupKeys, obj.Key)
		}
		if !objKeySeen[obj.Key] {
			objKeySeen[obj.Key] = true
			objKeys = append(objKeys, obj.Key)
		}
		if rec.ParentKey != "" && !keySet[rec.ParentKey] {
			keySet[rec.ParentKey] = true
			lookupKeys = append(lookupKeys, rec.ParentKey)
		}
		recCopy := rec
		prepared = append(prepared, preparedItemObj{
			obj:      obj,
			rec:      &recCopy,
			rawJSON:  string(raw),
			title:    title,
			creators: creatorsSort(rec.Creators),
			sortDate: itemSortDate(rec),
			listable: boolInt(listableType(rec.Type, rec.ParentKey)),
		})
	}

	s.batchMu.Lock()
	defer s.batchMu.Unlock()

	idByKey, err := s.itemIDsByKeys(libID, lookupKeys)
	if err != nil {
		return nil, err
	}
	var collMap map[string]int64
	if needColls {
		collMap, err = s.collectionIDMap(libID)
		if err != nil {
			return nil, err
		}
	}
	orphanParents, err := s.orphanParentKeys(libID, objKeys)
	if err != nil {
		return nil, err
	}

	needNewID := false
	for i := range prepared {
		if idByKey[prepared[i].obj.Key] == 0 {
			needNewID = true
			break
		}
	}
	var nextID int64
	if needNewID {
		mr, err := s.Query(`SELECT COALESCE(MAX(id), 0) AS m FROM items`)
		if err != nil {
			return nil, err
		}
		if mr.Next() {
			nextID = mr.Int("m") + 1
		} else {
			nextID = 1
		}
	}

	insertedInBatch := make(map[string]bool)
	for i := range prepared {
		p := &prepared[i]
		if existing := idByKey[p.obj.Key]; existing != 0 {
			p.id = existing
			continue
		}
		p.isNew = true
		p.id = nextID
		nextID++
		idByKey[p.obj.Key] = p.id
		insertedInBatch[p.obj.Key] = true
	}
	for i := range prepared {
		p := &prepared[i]
		if p.rec.ParentKey != "" {
			p.parentID = idByKey[p.rec.ParentKey]
		}
	}

	lastIdxByKey := make(map[string]int, len(prepared))
	for i := range prepared {
		lastIdxByKey[prepared[i].obj.Key] = i
	}

	suppressBatch := len(prepared) >= 8 && !s.isOplogSuppressed()
	stmts := make([]Stmt, 0, len(prepared)/4+32)
	if suppressBatch {
		stmts = append(stmts, Stmt{SQL: `INSERT OR REPLACE INTO webdav_sync_meta(k, v) VALUES('oplog_suppress', '1')`})
	}

	itemInsertArgs := make([]any, 0, len(prepared)*15)
	syncObjArgs := make([]any, 0, len(prepared)*6)
	fieldArgs := make([]any, 0, len(prepared)*16)
	creatorArgs := make([]any, 0, len(prepared)*16)
	tagArgs := make([]any, 0, len(prepared)*6)
	relArgs := make([]any, 0, 16)
	collItemArgs := make([]any, 0, len(prepared)*3)
	bodyArgs := make([]any, 0, len(prepared)*2)
	searchArgs := make([]any, 0, len(prepared)*4)
	var oplogArgs []any
	if suppressBatch {
		oplogArgs = make([]any, 0, len(prepared)*12)
	}
	var updateIDs []int64
	var deleteSearchIDs []int64
	var updateStmts []Stmt
	var subtypeStmts []Stmt
	var linkStmts []Stmt
	var rebuildKeys []string
	rebuildKeySeen := map[string]bool{}
	addRebuildKey := func(k string) {
		if k != "" && !rebuildKeySeen[k] {
			rebuildKeySeen[k] = true
			rebuildKeys = append(rebuildKeys, k)
		}
	}
	type noteLinkTask struct {
		id   int64
		html string
	}
	var noteTasks []noteLinkTask

	for i := range prepared {
		p := &prepared[i]
		if p.isNew {
			itemInsertArgs = append(itemInsertArgs,
				p.id, p.obj.Key, libID, p.rec.Type, p.parentID, p.rec.ParentKey, p.obj.Version, boolInt(p.obj.Synced), boolInt(p.rec.Deleted),
				p.rec.DateAdded, p.rec.DateModified, p.title, p.creators, p.sortDate, p.listable,
			)
		} else {
			updateIDs = append(updateIDs, p.id)
			updateStmts = append(updateStmts, Stmt{
				SQL: `UPDATE items SET type=?, parent=?, parent_key=?, version=?, synced=?, deleted=?, added=?, modified=?, title=?, creators_sort=?, date=?, listable=? WHERE id=?`,
				Args: []any{
					p.rec.Type, p.parentID, p.rec.ParentKey, p.obj.Version, boolInt(p.obj.Synced), boolInt(p.rec.Deleted),
					p.rec.DateAdded, p.rec.DateModified, p.title, p.creators, p.sortDate, p.listable, p.id,
				},
			})
		}

		if lastIdxByKey[p.obj.Key] != i {
			continue
		}

		syncObjArgs = append(syncObjArgs, lKey, string(sync.TypeItem), p.obj.Key, p.obj.Version, boolInt(p.obj.Synced), p.rawJSON)

		for _, f := range p.rec.Fields {
			fieldArgs = append(fieldArgs, p.id, f.Name, f.Value, Fold(f.Value))
		}
		for ord, c := range p.rec.Creators {
			creatorArgs = append(creatorArgs, p.id, ord, c.First, c.Last, c.Mode, c.Role, Fold(c.Last), Fold(c.First))
		}
		for _, tag := range p.rec.Tags {
			tagType := p.rec.TagTypes[tag]
			tagArgs = append(tagArgs, p.id, tag, tagType)
			if suppressBatch {
				payload, _ := json.Marshal(map[string]any{"itemKey": p.obj.Key, "tag": tag, "type": tagType})
				oplogArgs = append(oplogArgs, "tag", p.obj.Key+":"+tag, "upsert", libID, p.id, string(payload))
			}
		}
		for pred, vals := range p.rec.Relations {
			for _, v := range vals {
				relArgs = append(relArgs, p.id, pred, v)
				if suppressBatch {
					payload, _ := json.Marshal(map[string]any{"itemKey": p.obj.Key, "predicate": pred, "object": v})
					oplogArgs = append(oplogArgs, "relation", p.obj.Key+"|"+pred+"|"+v, "upsert", libID, p.id, string(payload))
				}
			}
		}
		if len(p.rec.Collections) > 0 {
			validColls := p.rec.Collections[:0]
			for _, ck := range p.rec.Collections {
				if cid := collMap[ck]; cid != 0 {
					validColls = append(validColls, ck)
					collItemArgs = append(collItemArgs, cid, p.id, 0)
				}
			}
			p.rec.Collections = validColls
		}
		if p.rec.Type == "note" {
			html := p.rec.Note
			subtypeStmts = append(subtypeStmts, Stmt{
				SQL:  `INSERT OR REPLACE INTO notes(item, parent, title, html) VALUES(?,?,?,?)`,
				Args: []any{p.id, p.parentID, noteTitle(html), html},
			})
			if !p.isNew {
				subtypeStmts = append(subtypeStmts,
					Stmt{SQL: `DELETE FROM annotations WHERE item=?`, Args: []any{p.id}},
					Stmt{SQL: `DELETE FROM attachments WHERE item=?`, Args: []any{p.id}},
				)
			}
			if !p.isNew || len(noteRefKeys(html)) > 0 {
				noteTasks = append(noteTasks, noteLinkTask{id: p.id, html: html})
			}
		}
		if p.rec.Type == "attachment" {
			path := p.rec.AttachmentPath()
			subtypeStmts = append(subtypeStmts, Stmt{
				SQL:  `INSERT OR REPLACE INTO attachments(item, parent, link_mode, content_type, path, sync_state, hash, mtime) VALUES(?,?,?,?,?,?,?,?)`,
				Args: []any{p.id, p.parentID, p.rec.Attachment.LinkMode, p.rec.Attachment.ContentType, path, 0, p.rec.Attachment.MD5, p.rec.Attachment.MTime},
			})
			if !p.isNew {
				subtypeStmts = append(subtypeStmts,
					Stmt{SQL: `DELETE FROM notes WHERE item=?`, Args: []any{p.id}},
					Stmt{SQL: `DELETE FROM annotations WHERE item=?`, Args: []any{p.id}},
				)
			}
		}
		if p.rec.Type == "annotation" {
			subtypeStmts = append(subtypeStmts, Stmt{
				SQL: `INSERT OR REPLACE INTO annotations(item, parent, type, author, text, comment, color, page, sort, position, external) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
				Args: []any{
					p.id, p.parentID, itemdata.AnnotationTypeCode(p.rec.Annotation.Type), p.rec.Annotation.Author, p.rec.Annotation.Text,
					p.rec.Annotation.Comment, p.rec.Annotation.Color, p.rec.Annotation.Page, p.rec.Annotation.Sort, p.rec.Annotation.Position, boolInt(p.rec.Annotation.External),
				},
			})
			if !p.isNew {
				subtypeStmts = append(subtypeStmts,
					Stmt{SQL: `DELETE FROM notes WHERE item=?`, Args: []any{p.id}},
					Stmt{SQL: `DELETE FROM attachments WHERE item=?`, Args: []any{p.id}},
				)
			}
		}

		if orphanParents[p.obj.Key] {
			linkStmts = append(linkStmts, Stmt{
				SQL:  `UPDATE items SET parent=? WHERE library=? AND parent_key=? AND parent<>?`,
				Args: []any{p.id, libID, p.obj.Key, p.id},
			})
		}

		parentResolved := p.parentID != 0
		if p.rec.Type != "attachment" && !parentResolved {
			text := inlineSearchText(p.title, p.creators, p.rec)
			bodyArgs = append(bodyArgs, p.id, text)
			if !p.isNew {
				deleteSearchIDs = append(deleteSearchIDs, p.id)
			}
			searchArgs = append(searchArgs, p.id, tokenize.Index(p.title), tokenize.Index(p.creators), tokenize.Index(text))
		} else {
			addRebuildKey(p.obj.Key)
			if parentResolved {
				addRebuildKey(p.rec.ParentKey)
			}
		}

		if suppressBatch {
			oplogArgs = append(oplogArgs, itemOpEntityType(p.rec.Type), p.obj.Key, "upsert", libID, p.id, "")
		}
	}

	stmts = appendMultiInsert(stmts,
		`INSERT INTO items(id, key, library, type, parent, parent_key, version, synced, deleted, added, modified, title, creators_sort, date, listable) VALUES `,
		`(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, "", 15, 50, itemInsertArgs)
	stmts = append(stmts, updateStmts...)
	if len(updateIDs) > 0 {
		stmts = appendChunkedDelete(stmts, `DELETE FROM fields WHERE item IN `, updateIDs)
		stmts = appendChunkedDelete(stmts, `DELETE FROM creators WHERE item IN `, updateIDs)
		stmts = appendChunkedDelete(stmts, `DELETE FROM tags WHERE item IN `, updateIDs)
		stmts = appendChunkedDelete(stmts, `DELETE FROM relations WHERE item IN `, updateIDs)
		stmts = appendChunkedDelete(stmts, `DELETE FROM collection_items WHERE item IN `, updateIDs)
	}
	stmts = appendMultiInsert(stmts,
		`INSERT INTO sync_object(lib, type, key, version, synced, json) VALUES `,
		`(?,?,?,?,?,?)`,
		` ON CONFLICT(lib, type, key) DO UPDATE SET version=excluded.version, synced=excluded.synced, json=excluded.json`,
		6, 120, syncObjArgs)
	stmts = appendMultiInsert(stmts,
		`INSERT OR REPLACE INTO fields(item, name, val, val_fold) VALUES `,
		`(?,?,?,?)`, "", 4, 200, fieldArgs)
	stmts = appendMultiInsert(stmts,
		`INSERT OR REPLACE INTO creators(item, ord, first, last, mode, role, last_fold, first_fold) VALUES `,
		`(?,?,?,?,?,?,?,?)`, "", 8, 100, creatorArgs)
	stmts = appendMultiInsert(stmts,
		`INSERT OR REPLACE INTO tags(item, name, type) VALUES `,
		`(?,?,?)`, "", 3, 250, tagArgs)
	stmts = appendMultiInsert(stmts,
		`INSERT OR REPLACE INTO relations(item, predicate, object) VALUES `,
		`(?,?,?)`, "", 3, 250, relArgs)
	stmts = appendMultiInsert(stmts,
		`INSERT OR REPLACE INTO collection_items(coll, item, ord) VALUES `,
		`(?,?,?)`, "", 3, 250, collItemArgs)
	stmts = append(stmts, subtypeStmts...)
	stmts = append(stmts, linkStmts...)
	stmts = appendMultiInsert(stmts,
		`INSERT OR REPLACE INTO bodies(item, text) VALUES `,
		`(?,?)`, "", 2, 300, bodyArgs)
	if len(deleteSearchIDs) > 0 {
		stmts = appendChunkedDelete(stmts, `DELETE FROM search WHERE rowid IN `, deleteSearchIDs)
	}
	stmts = appendMultiInsert(stmts,
		`INSERT INTO search(rowid, title, creators, body) VALUES `,
		`(?,?,?,?)`, "", 4, 150, searchArgs)
	if suppressBatch {
		stmts = appendMultiInsert(stmts,
			`INSERT INTO webdav_oplog(entity_type, entity_key, op, library, row_id, payload) VALUES `,
			`(?,?,?,?,?,?)`, "", 6, 120, oplogArgs)
		stmts = append(stmts, Stmt{SQL: `INSERT OR REPLACE INTO webdav_sync_meta(k, v) VALUES('oplog_suppress', '0')`})
	}

	if err := s.Batch(stmts); err != nil {
		return nil, err
	}

	for _, nt := range noteTasks {
		if err := s.indexNoteLinks(nt.id, libID, nt.html); err != nil {
			return nil, err
		}
	}
	for _, rk := range rebuildKeys {
		if id := idByKey[rk]; id != 0 {
			if err := s.rebuildSearch(id); err != nil {
				return nil, err
			}
		}
	}

	recs := make([]*itemdata.Record, len(prepared))
	for i := range prepared {
		recs[i] = prepared[i].rec
	}
	return recs, nil
}

func (s *Store) linkChildren(lib sync.Library, parentKey string, parentID int64) error {
	return s.Exec(`UPDATE items SET parent=? WHERE library=? AND parent_key=? AND parent<>?`, parentID, int(lib.ID), parentKey, parentID)
}

func (s *Store) collectionID(lib sync.Library, key string) (int64, error) {
	r, err := s.Query(`SELECT id FROM collections WHERE library=? AND key=?`, int(lib.ID), key)
	if err != nil {
		return 0, err
	}
	if !r.Next() {
		return 0, nil
	}
	return r.Int("id"), nil
}

func (s *Store) rebuildSearch(id int64) error {
	r, err := s.Query(`SELECT i.title, i.creators_sort, i.type, i.parent FROM items i WHERE i.id=?`, id)
	if err != nil {
		return err
	}
	if !r.Next() {
		return nil
	}
	title, creators := r.Str("title"), r.Str("creators_sort")
	parts := []string{title, creators}
	typ, parent := r.Str("type"), r.Int("parent")
	fr, err := s.Query(`SELECT name, val FROM fields WHERE item=?`, id)
	if err != nil {
		return err
	}
	for fr.Next() {
		if fr.Str("name") == "date" {
			continue
		}
		parts = append(parts, fr.Str("val"))
	}
	tr, err := s.Query(`SELECT name FROM tags WHERE item=?`, id)
	if err != nil {
		return err
	}
	for tr.Next() {
		parts = append(parts, tr.Str("name"))
	}
	if typ == "note" {
		nr, err := s.Query(`SELECT html FROM notes WHERE item=?`, id)
		if err != nil {
			return err
		}
		if nr.Next() {
			parts = append(parts, model.StripHTML(nr.Str("html")))
		}
	}
	if typ == "attachment" {
		if err := s.refreshFulltext(id); err != nil {
			return err
		}
		fr, err := s.Query(`SELECT text, comment FROM annotations WHERE parent=?`, id)
		if err != nil {
			return err
		}
		for fr.Next() {
			parts = append(parts, fr.Str("text"), fr.Str("comment"))
		}
		dr, err := s.Query(`SELECT text FROM fulltext_doc WHERE item=?`, id)
		if err != nil {
			return err
		}
		if dr.Next() {
			parts = append(parts, dr.Str("text"))
		}
	}
	if parent != 0 {
		cr, err := s.Query(`SELECT n.item, n.html FROM notes n WHERE n.parent=?`, parent)
		if err != nil {
			return err
		}
		for cr.Next() {
			parts = append(parts, model.StripHTML(cr.Str("html")))
		}
	}
	text := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
	return s.Batch([]Stmt{
		{SQL: `INSERT OR REPLACE INTO bodies(item, text) VALUES(?,?)`, Args: []any{id, text}},
		{SQL: `DELETE FROM search WHERE rowid=?`, Args: []any{id}},
		{SQL: `INSERT INTO search(rowid, title, creators, body) VALUES(?,?,?,?)`, Args: []any{
			id, tokenize.Index(title), tokenize.Index(creators), tokenize.Index(text),
		}},
	})
}

func (s *Store) writeCollection(lib sync.Library, key string, data map[string]any, version int, synced bool) error {
	name := itemdata.String(data["name"])
	parentKey := itemdata.String(data["parentCollection"])
	parent := int64(0)
	if parentKey != "" {
		parent, _ = s.collectionID(lib, parentKey)
	}
	r, err := s.Query(`SELECT id FROM collections WHERE library=? AND key=?`, int(lib.ID), key)
	if err != nil {
		return err
	}
	if r.Next() {
		return s.Exec(`UPDATE collections SET name=?, parent=?, parent_key=?, version=?, synced=? WHERE id=?`,
			name, parent, parentKey, version, boolInt(synced), r.Int("id"))
	}
	return s.Exec(`INSERT INTO collections(key, library, name, parent, parent_key, version, synced) VALUES(?,?,?,?,?,?,?)`,
		key, int(lib.ID), name, parent, parentKey, version, boolInt(synced))
}

func (s *Store) readCollection(lib sync.Library, key string) (map[string]any, bool, int, error) {
	r, err := s.Query(`SELECT name, parent_key, version, synced FROM collections WHERE library=? AND key=?`, int(lib.ID), key)
	if err != nil {
		return nil, false, 0, err
	}
	if !r.Next() {
		return nil, false, 0, nil
	}
	data := map[string]any{"key": key, "name": r.Str("name")}
	if pk := r.Str("parent_key"); pk != "" {
		data["parentCollection"] = pk
	}
	return data, r.Int("synced") != 0, int(r.Int("version")), nil
}

func (s *Store) writeSearch(lib sync.Library, key string, data map[string]any, version int, synced bool) error {
	name := itemdata.String(data["name"])
	var id int64
	r, err := s.Query(`SELECT id FROM saved_searches WHERE library=? AND key=?`, int(lib.ID), key)
	if err != nil {
		return err
	}
	if r.Next() {
		id = r.Int("id")
		if err := s.Exec(`UPDATE saved_searches SET name=?, version=?, synced=? WHERE id=?`, name, version, boolInt(synced), id); err != nil {
			return err
		}
	} else {
		if err := s.Exec(`INSERT INTO saved_searches(key, library, name, version, synced) VALUES(?,?,?,?,?)`, key, int(lib.ID), name, version, boolInt(synced)); err != nil {
			return err
		}
		if r2, err := s.Query(`SELECT id FROM saved_searches WHERE library=? AND key=?`, int(lib.ID), key); err == nil && r2.Next() {
			id = r2.Int("id")
		}
	}
	if id == 0 {
		return fmt.Errorf("store: search %s did not persist", key)
	}
	if err := s.Exec(`DELETE FROM saved_search_conditions WHERE search=?`, id); err != nil {
		return err
	}
	conds, _ := data["conditions"].([]any)
	for i, c := range conds {
		m, ok := c.(map[string]any)
		if !ok {
			continue
		}
		if err := s.Exec(`INSERT OR REPLACE INTO saved_search_conditions(search, ord, condition, operator, value) VALUES(?,?,?,?,?)`,
			id, i, itemdata.String(m["condition"]), itemdata.String(m["operator"]), itemdata.String(m["value"])); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) readSearch(lib sync.Library, key string) (map[string]any, bool, int, error) {
	r, err := s.Query(`SELECT id, name, version, synced FROM saved_searches WHERE library=? AND key=?`, int(lib.ID), key)
	if err != nil {
		return nil, false, 0, err
	}
	if !r.Next() {
		return nil, false, 0, nil
	}
	id := r.Int("id")
	data := map[string]any{"key": key, "name": r.Str("name")}
	cr, err := s.Query(`SELECT condition, operator, value FROM saved_search_conditions WHERE search=? ORDER BY ord`, id)
	if err != nil {
		return nil, false, 0, err
	}
	var conds []any
	for cr.Next() {
		conds = append(conds, map[string]any{"condition": cr.Str("condition"), "operator": cr.Str("operator"), "value": cr.Str("value")})
	}
	if len(conds) > 0 {
		data["conditions"] = conds
	}
	return data, r.Int("synced") != 0, int(r.Int("version")), nil
}

func listableType(typ, parentKey string) bool {
	switch typ {
	case "annotation":
		return false
	case "attachment", "note":
		return parentKey == ""
	}
	return true
}

func noteTitle(html string) string {
	return NoteTitle(html)
}

func creatorsSort(creators []model.Creator) string {
	parts := make([]string, 0, len(creators))
	for _, c := range creators {
		parts = append(parts, c.Display())
	}
	return strings.Join(parts, "; ")
}

func fieldValue(fields []model.Field, name string) string {
	for _, f := range fields {
		if f.Name == name {
			return f.Value
		}
	}
	return ""
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
