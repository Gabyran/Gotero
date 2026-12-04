package store

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gotero/internal/platform"
	"gotero/internal/sync"
)

var linkModeNames = map[string]string{
	"0": "imported_file",
	"1": "imported_url",
	"2": "linked_file",
	"3": "linked_url",
	"4": "embedded_image",
}

func (s *Store) libraryOf(id int64) sync.Library {
	typ, _ := s.libraryType(int(id))
	return syncLibrary(int(id), typ)
}

func (s *Store) defaultLibrary() int64 {
	r, err := s.Query(`SELECT id FROM libraries WHERE type IN ('user','') ORDER BY id LIMIT 1`)
	if err == nil && r.Next() {
		return r.Int("id")
	}
	return 1
}

func (s *Store) syncJSON(lib sync.Library, typ sync.ObjectType, key string) (map[string]any, bool, error) {
	r, err := s.Query(`SELECT json FROM sync_object WHERE lib=? AND type=? AND key=?`, libKey(lib), string(typ), key)
	if err != nil {
		return nil, false, err
	}
	if !r.Next() {
		return nil, false, nil
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(r.Str("json")), &data); err != nil {
		return nil, false, fmt.Errorf("store: decode %s %s: %w", typ, key, err)
	}
	return data, true, nil
}

func (s *Store) putSyncJSON(lib sync.Library, typ sync.ObjectType, key string, version int, synced bool, data map[string]any) error {
	data["key"] = key
	if version > 0 {
		data["version"] = version
	} else {
		delete(data, "version")
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return s.Exec(`INSERT INTO sync_object(lib, type, key, version, synced, json) VALUES(?,?,?,?,?,?)
		ON CONFLICT(lib, type, key) DO UPDATE SET version=excluded.version, synced=excluded.synced, json=excluded.json`,
		libKey(lib), string(typ), key, version, boolInt(synced), string(raw))
}

type itemRef struct {
	id      int64
	key     string
	lib     sync.Library
	version int
	parent  int64
	typ     string
	deleted bool
}

func (s *Store) itemRef(id int64) (itemRef, error) {
	r, err := s.Query(`SELECT key, library, version, parent, type, deleted FROM items WHERE id=?`, id)
	if err != nil {
		return itemRef{}, err
	}
	if !r.Next() {
		return itemRef{}, fmt.Errorf("item %d not found", id)
	}
	return itemRef{id: id, key: r.Str("key"), lib: s.libraryOf(r.Int("library")), version: int(r.Int("version")),
		parent: r.Int("parent"), typ: r.Str("type"), deleted: r.Int("deleted") != 0}, nil
}

func (s *Store) itemData(ref itemRef) (map[string]any, error) {
	data, ok, err := s.syncJSON(ref.lib, sync.TypeItem, ref.key)
	if err != nil || ok {
		return data, err
	}
	rec, _, _, err := s.readItem(ref.lib, ref.key)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, fmt.Errorf("item %s not found", ref.key)
	}
	if rec.ParentKey == "" && ref.parent != 0 {
		rec.ParentKey, _ = s.itemKey(ref.parent)
	}
	if n, ok := linkModeNames[rec.Attachment.LinkMode]; ok {
		rec.Attachment.LinkMode = n
	}
	data = rec.Data()
	if rec.Attachment.LinkMode == "linked_file" && rec.Attachment.Path != "" {
		data["path"] = rec.Attachment.Path
	}
	if _, ok := data["collections"]; !ok {
		data["collections"] = []any{}
	}
	return data, nil
}

func (s *Store) patchItem(id int64, fn func(data map[string]any)) error {
	ref, err := s.itemRef(id)
	if err != nil {
		return err
	}
	data, err := s.itemData(ref)
	if err != nil {
		return err
	}
	fn(data)
	if err := s.Exec(`UPDATE items SET synced=0 WHERE id=?`, id); err != nil {
		return err
	}
	return s.putSyncJSON(ref.lib, sync.TypeItem, ref.key, ref.version, false, data)
}

type collRef struct {
	id      int64
	key     string
	lib     sync.Library
	libID   int64
	version int
	parent  int64
	name    string
}

func (s *Store) collRef(id int64) (collRef, error) {
	r, err := s.Query(`SELECT key, library, version, parent, name FROM collections WHERE id=?`, id)
	if err != nil {
		return collRef{}, err
	}
	if !r.Next() {
		return collRef{}, fmt.Errorf("collection %d not found", id)
	}
	return collRef{id: id, key: r.Str("key"), lib: s.libraryOf(r.Int("library")), libID: r.Int("library"),
		version: int(r.Int("version")), parent: r.Int("parent"), name: r.Str("name")}, nil
}

func (s *Store) collKey(id int64) string {
	r, err := s.Query(`SELECT key FROM collections WHERE id=?`, id)
	if err != nil || !r.Next() {
		return ""
	}
	return r.Str("key")
}

func (s *Store) patchCollection(ref collRef, fn func(data map[string]any)) error {
	data, ok, err := s.syncJSON(ref.lib, sync.TypeCollection, ref.key)
	if err != nil {
		return err
	}
	if !ok {
		data = map[string]any{"name": ref.name, "parentCollection": false, "relations": map[string]any{}}
		if pk := s.collKey(ref.parent); ref.parent != 0 && pk != "" {
			data["parentCollection"] = pk
		}
	}
	fn(data)
	if err := s.Exec(`UPDATE collections SET synced=0 WHERE id=?`, ref.id); err != nil {
		return err
	}
	return s.putSyncJSON(ref.lib, sync.TypeCollection, ref.key, ref.version, false, data)
}

func (s *Store) uniqueCollectionKey(libID int64) (string, error) {
	for i := 0; i < 64; i++ {
		key, err := randomKey()
		if err != nil {
			return "", err
		}
		r, err := s.Query(`SELECT 1 FROM collections WHERE library=? AND key=?`, libID, key)
		if err != nil {
			return "", err
		}
		if !r.Next() {
			return key, nil
		}
	}
	return "", fmt.Errorf("store: no free collection key")
}

func (s *Store) CreateCollection(name string, parent int64) (int64, error) {
	libID := s.defaultLibrary()
	if parent != 0 {
		p, err := s.collRef(parent)
		if err != nil {
			return 0, err
		}
		libID = p.libID
	}
	return s.CreateCollectionIn(libID, name, parent)
}

func (s *Store) CreateCollectionIn(libID int64, name string, parent int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("分类名不能为空")
	}
	parentKey := ""
	if parent != 0 {
		p, err := s.collRef(parent)
		if err != nil {
			return 0, err
		}
		if p.libID != libID {
			return 0, fmt.Errorf("不能把分类放到另一个文库")
		}
		parentKey = p.key
	}
	key, err := s.uniqueCollectionKey(libID)
	if err != nil {
		return 0, err
	}
	if err := s.Exec(`INSERT INTO collections(key, library, name, parent, parent_key, version, synced) VALUES(?,?,?,?,?,0,0)`,
		key, libID, name, parent, parentKey); err != nil {
		return 0, err
	}
	id, err := s.collectionID(s.libraryOf(libID), key)
	if err != nil {
		return 0, err
	}
	data := map[string]any{"name": name, "parentCollection": false, "relations": map[string]any{}}
	if parentKey != "" {
		data["parentCollection"] = parentKey
	}
	return id, s.putSyncJSON(s.libraryOf(libID), sync.TypeCollection, key, 0, false, data)
}

func (s *Store) RenameCollection(id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("分类名不能为空")
	}
	ref, err := s.collRef(id)
	if err != nil {
		return err
	}
	if ref.name == name {
		return nil
	}
	if err := s.Exec(`UPDATE collections SET name=? WHERE id=?`, name, id); err != nil {
		return err
	}
	return s.patchCollection(ref, func(d map[string]any) { d["name"] = name })
}

func (s *Store) CollectionTree(id int64) ([]int64, error) {
	r, err := s.Query(`WITH RECURSIVE d(id) AS (SELECT ? UNION SELECT c.id FROM collections c JOIN d ON c.parent=d.id) SELECT id FROM d`, id)
	if err != nil {
		return nil, err
	}
	var out []int64
	for r.Next() {
		out = append(out, r.Int("id"))
	}
	return out, nil
}

func (s *Store) MoveCollection(id, parent int64) error {
	ref, err := s.collRef(id)
	if err != nil {
		return err
	}
	if ref.parent == parent {
		return nil
	}
	parentKey := ""
	if parent != 0 {
		tree, err := s.CollectionTree(id)
		if err != nil {
			return err
		}
		for _, d := range tree {
			if d == parent {
				return fmt.Errorf("不能把分类移到它自己的子分类里")
			}
		}
		p, err := s.collRef(parent)
		if err != nil {
			return err
		}
		if p.libID != ref.libID {
			return fmt.Errorf("不能把分类移到另一个文库")
		}
		parentKey = p.key
	}
	if err := s.Exec(`UPDATE collections SET parent=?, parent_key=? WHERE id=?`, parent, parentKey, id); err != nil {
		return err
	}
	return s.patchCollection(ref, func(d map[string]any) {
		if parentKey == "" {
			d["parentCollection"] = false
		} else {
			d["parentCollection"] = parentKey
		}
	})
}

func (s *Store) DeleteCollection(id int64, withItems bool) error {
	tree, err := s.CollectionTree(id)
	if err != nil {
		return err
	}
	in := joinIDs(tree)
	r, err := s.Query(`SELECT DISTINCT item FROM collection_items WHERE coll IN (` + in + `)`)
	if err != nil {
		return err
	}
	var items []int64
	for r.Next() {
		items = append(items, r.Int("item"))
	}
	if withItems {
		if err := s.TrashItems(items); err != nil {
			return err
		}
	}
	keys := map[string]bool{}
	for _, c := range tree {
		ref, err := s.collRef(c)
		if err != nil {
			return err
		}
		keys[ref.key] = true
		if ref.version > 0 {
			if err := s.AddDeleted(s.ctx, ref.lib, sync.TypeCollection, ref.key); err != nil {
				return err
			}
		}
		if err := s.DeleteObject(s.ctx, ref.lib, sync.TypeCollection, ref.key); err != nil {
			return err
		}
	}
	for _, it := range items {
		ref, err := s.itemRef(it)
		if err != nil {
			continue
		}
		data, ok, err := s.syncJSON(ref.lib, sync.TypeItem, ref.key)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		data["collections"] = withoutKeys(data["collections"], keys)
		synced, err := s.objectSynced(ref.lib, sync.TypeItem, ref.key)
		if err != nil {
			return err
		}
		if err := s.putSyncJSON(ref.lib, sync.TypeItem, ref.key, ref.version, synced, data); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) objectSynced(lib sync.Library, typ sync.ObjectType, key string) (bool, error) {
	r, err := s.Query(`SELECT synced FROM sync_object WHERE lib=? AND type=? AND key=?`, libKey(lib), string(typ), key)
	if err != nil {
		return false, err
	}
	return r.Next() && r.Int("synced") != 0, nil
}

func withoutKeys(v any, drop map[string]bool) []any {
	out := []any{}
	for _, k := range anyList(v) {
		if s, ok := k.(string); ok && drop[s] {
			continue
		}
		out = append(out, k)
	}
	return out
}

func anyList(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	}
	return nil
}

func joinIDs(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprint(id)
	}
	if len(parts) == 0 {
		return "0"
	}
	return strings.Join(parts, ",")
}

func (s *Store) AddToCollection(coll int64, items []int64) (int, error) {
	if len(items) == 0 {
		return 0, nil
	}
	c, err := s.collRef(coll)
	if err != nil {
		return 0, err
	}
	in := joinIDs(items)
	// Load existing memberships in one query.
	existing := map[int64]bool{}
	er, err := s.Query(`SELECT item FROM collection_items WHERE coll=? AND item IN (`+in+`)`, coll)
	if err != nil {
		return 0, err
	}
	for er.Next() {
		existing[er.Int("item")] = true
	}
	// Load item refs in one query.
	type refInfo struct {
		id      int64
		key     string
		libID   int64
		version int
		parent  int64
		typ     string
		deleted bool
	}
	refs := make(map[int64]refInfo, len(items))
	rr, err := s.Query(`SELECT id, key, library, version, parent, type, deleted FROM items WHERE id IN (` + in + `)`)
	if err != nil {
		return 0, err
	}
	for rr.Next() {
		id := rr.Int("id")
		refs[id] = refInfo{
			id: id, key: rr.Str("key"), libID: rr.Int("library"),
			version: int(rr.Int("version")), parent: rr.Int("parent"),
			typ: rr.Str("type"), deleted: rr.Int("deleted") != 0,
		}
	}
	libCache := map[int64]sync.Library{}
	getLib := func(libID int64) sync.Library {
		if l, ok := libCache[libID]; ok {
			return l
		}
		l := s.libraryOf(libID)
		libCache[libID] = l
		return l
	}

	var toAdd []refInfo
	seen := make(map[int64]bool, len(items))
	for _, id := range items {
		if seen[id] {
			continue
		}
		seen[id] = true
		ref, ok := refs[id]
		if !ok {
			return 0, fmt.Errorf("item %d not found", id)
		}
		if ref.parent != 0 || ref.typ == "annotation" || existing[id] {
			continue
		}
		toAdd = append(toAdd, ref)
	}
	if len(toAdd) == 0 {
		return 0, nil
	}

	// Bulk-load sync_object JSON for items to add.
	syncData := make(map[string]map[string]any, len(toAdd))
	const chunk = 400
	for start := 0; start < len(toAdd); start += chunk {
		end := min(start+chunk, len(toAdd))
		var ph strings.Builder
		args := make([]any, 0, end-start+1)
		args = append(args, string(sync.TypeItem))
		for i, ref := range toAdd[start:end] {
			if i > 0 {
				ph.WriteByte(',')
			}
			ph.WriteByte('?')
			args = append(args, ref.key)
		}
		sr, err := s.Query(`SELECT lib, key, json FROM sync_object WHERE type=? AND key IN (`+ph.String()+`)`, args...)
		if err != nil {
			return 0, err
		}
		for sr.Next() {
			var d map[string]any
			if json.Unmarshal([]byte(sr.Str("json")), &d) == nil && d != nil {
				syncData[sr.Str("lib")+"\x00"+sr.Str("key")] = d
			}
		}
	}

	dropKey := map[string]bool{c.key: true}
	stmts := make([]Stmt, 0, len(toAdd)*3)
	for _, ref := range toAdd {
		lib := getLib(ref.libID)
		lKey := libKey(lib)
		data, ok := syncData[lKey+"\x00"+ref.key]
		if !ok {
			data, err = s.itemData(itemRef{
				id: ref.id, key: ref.key, lib: lib,
				version: ref.version, parent: ref.parent, typ: ref.typ, deleted: ref.deleted,
			})
			if err != nil {
				return 0, err
			}
		}
		data["collections"] = append(withoutKeys(data["collections"], dropKey), c.key)
		data["key"] = ref.key
		if ref.version > 0 {
			data["version"] = ref.version
		} else {
			delete(data, "version")
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return 0, err
		}
		stmts = append(stmts,
			Stmt{SQL: `INSERT INTO collection_items(coll, item, ord) VALUES(?,?,0)`, Args: []any{coll, ref.id}},
			Stmt{SQL: `UPDATE items SET synced=0 WHERE id=?`, Args: []any{ref.id}},
			Stmt{
				SQL: `INSERT INTO sync_object(lib, type, key, version, synced, json) VALUES(?,?,?,?,?,?)
					ON CONFLICT(lib, type, key) DO UPDATE SET version=excluded.version, synced=excluded.synced, json=excluded.json`,
				Args: []any{lKey, string(sync.TypeItem), ref.key, ref.version, 0, string(raw)},
			},
		)
	}
	if err := s.Batch(stmts); err != nil {
		return 0, err
	}
	return len(toAdd), nil
}

func (s *Store) RemoveFromCollection(coll int64, items []int64) error {
	c, err := s.collRef(coll)
	if err != nil {
		return err
	}
	for _, id := range items {
		r, err := s.Query(`SELECT 1 FROM collection_items WHERE coll=? AND item=?`, coll, id)
		if err != nil {
			return err
		}
		if !r.Next() {
			continue
		}
		if err := s.Exec(`DELETE FROM collection_items WHERE coll=? AND item=?`, coll, id); err != nil {
			return err
		}
		if err := s.patchItem(id, func(d map[string]any) {
			d["collections"] = withoutKeys(d["collections"], map[string]bool{c.key: true})
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CollectionsWithAll(items []int64) ([]int64, error) {
	if len(items) == 0 {
		return nil, nil
	}
	r, err := s.Query(`SELECT coll FROM collection_items WHERE item IN (`+joinIDs(items)+`)
		GROUP BY coll HAVING count(DISTINCT item)=?`, len(items))
	if err != nil {
		return nil, err
	}
	var out []int64
	for r.Next() {
		out = append(out, r.Int("coll"))
	}
	return out, nil
}

func (s *Store) ItemCollections(item int64) ([]int64, error) {
	r, err := s.Query(`SELECT coll FROM collection_items WHERE item=?`, item)
	if err != nil {
		return nil, err
	}
	var out []int64
	for r.Next() {
		out = append(out, r.Int("coll"))
	}
	return out, nil
}

func (s *Store) childIDs(ids []int64) ([]int64, error) {
	r, err := s.Query(`SELECT id FROM items WHERE parent IN (` + joinIDs(ids) + `) AND type IN ('note','attachment')`)
	if err != nil {
		return nil, err
	}
	var out []int64
	for r.Next() {
		out = append(out, r.Int("id"))
	}
	return out, nil
}

func (s *Store) setDeleted(ids []int64, on bool) error {
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		ref, err := s.itemRef(id)
		if err != nil {
			return err
		}
		if ref.deleted == on || ref.typ == "annotation" {
			continue
		}
		if err := s.Exec(`UPDATE items SET deleted=? WHERE id=?`, boolInt(on), id); err != nil {
			return err
		}
		if on {
			if err := s.setTrashDate(id, ref.key); err != nil {
				return err
			}
		} else if err := s.clearTrashDate(id); err != nil {
			return err
		}
		if err := s.patchItem(id, func(d map[string]any) {
			if on {
				d["deleted"] = true
			} else {
				delete(d, "deleted")
			}
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) TrashItems(ids []int64) error {
	kids, err := s.childIDs(ids)
	if err != nil {
		return err
	}
	return s.setDeleted(append(append([]int64{}, ids...), kids...), true)
}

func (s *Store) RestoreItems(ids []int64) error {
	all := append([]int64{}, ids...)
	kids, err := s.childIDs(ids)
	if err != nil {
		return err
	}
	all = append(all, kids...)
	for _, id := range ids {
		ref, err := s.itemRef(id)
		if err != nil {
			return err
		}
		if ref.parent != 0 {
			all = append(all, ref.parent)
		}
	}
	return s.setDeleted(all, false)
}

func (s *Store) EraseItems(ids []int64) error {
	r, err := s.Query(`WITH RECURSIVE d(id) AS (SELECT id FROM items WHERE id IN (` + joinIDs(ids) + `)
		UNION SELECT i.id FROM items i JOIN d ON i.parent=d.id) SELECT id FROM d`)
	if err != nil {
		return err
	}
	var all []int64
	gone := map[int64]bool{}
	for r.Next() {
		all = append(all, r.Int("id"))
		gone[r.Int("id")] = true
	}
	if len(all) > 0 {
		if err := s.Exec(`DELETE FROM read_time WHERE item IN (` + joinIDs(all) + `)`); err != nil {
			return err
		}
	}
	parents := map[int64]bool{}
	for _, id := range all {
		ref, err := s.itemRef(id)
		if err != nil {
			return err
		}
		if ref.typ == "attachment" {
			mode := ""
			if ar, err := s.Query(`SELECT link_mode FROM attachments WHERE item=?`, id); err == nil && ar.Next() {
				mode = ar.Str("link_mode")
			}
			if n, ok := linkModeNames[mode]; ok {
				mode = n
			}
			if (mode == "imported_file" || mode == "imported_url") && ref.key != "" {
				platform.RemoveAll(runtime.GOOS, filepath.Join(s.dir, "storage", ref.key))
			}
		}
		if ref.version > 0 {
			if err := s.AddDeleted(s.ctx, ref.lib, sync.TypeItem, ref.key); err != nil {
				return err
			}
		}
		if err := s.DeleteObject(s.ctx, ref.lib, sync.TypeItem, ref.key); err != nil {
			return err
		}
		if err := s.clearTrashDate(id); err != nil {
			return err
		}
		if ref.parent != 0 && !gone[ref.parent] {
			parents[ref.parent] = true
		}
	}
	for p := range parents {
		if err := s.rebuildSearch(p); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) EmptyTrash() error {
	r, err := s.Query(`SELECT id FROM items WHERE deleted=1`)
	if err != nil {
		return err
	}
	var ids []int64
	for r.Next() {
		ids = append(ids, r.Int("id"))
	}
	if len(ids) == 0 {
		return nil
	}
	if err := s.clearReadProgressItems(ids); err != nil {
		return err
	}
	return s.EraseItems(ids)
}

func (s *Store) TrashChildRows() ([]ChildRow, error) {
	r, err := s.Query(`SELECT a.item AS id, a.parent AS parent, 0 AS note, i.title AS title, ifnull(a.content_type,'') AS ct, ifnull(a.path,'') AS file
		FROM attachments a JOIN items i ON i.id=a.item JOIN items p ON p.id=a.parent WHERE a.parent<>0 AND p.deleted=1
		UNION ALL
		SELECT n.item, n.parent, 1, ifnull(n.title,''), '', '' FROM notes n JOIN items p ON p.id=n.parent WHERE n.parent<>0 AND p.deleted=1
		ORDER BY parent, note, title COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	out := make([]ChildRow, 0, r.Len())
	for r.Next() {
		out = append(out, ChildRow{ID: r.Int("id"), Parent: r.Int("parent"), Note: r.Int("note") != 0, Title: r.Str("title"), ContentType: r.Str("ct"), File: r.Str("file")})
	}
	return out, nil
}

func (s *Store) CreateItem(typ string, coll int64) (int64, error) {
	libID := s.defaultLibrary()
	cols := []any{}
	if coll > 0 {
		c, err := s.collRef(coll)
		if err != nil {
			return 0, err
		}
		libID = c.libID
		cols = append(cols, c.key)
	}
	key, err := s.uniqueKey(int(libID))
	if err != nil {
		return 0, err
	}
	now := nowSQL()
	data := map[string]any{
		"itemType": typ, "creators": []any{}, "tags": []any{}, "collections": cols,
		"relations": map[string]any{}, "dateAdded": now, "dateModified": now,
	}
	lib := s.libraryOf(libID)
	if err := s.PutObject(s.ctx, lib, sync.TypeItem, &sync.Object{Key: key, Synced: false, Data: data}); err != nil {
		return 0, err
	}
	return s.itemID(lib, key)
}

func (s *Store) AddAttachment(parent int64, path string, link bool) (int64, error) {
	p, err := s.itemRef(parent)
	if err != nil {
		return 0, err
	}
	if p.parent != 0 || p.typ == "note" || p.typ == "attachment" || p.typ == "annotation" {
		return 0, fmt.Errorf("只能给常规条目添加附件")
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if info.IsDir() {
		return 0, fmt.Errorf("%s 是文件夹", path)
	}
	key, err := s.uniqueKey(int(p.lib.ID))
	if err != nil {
		return 0, err
	}
	name := filepath.Base(path)
	ct := contentTypeOf(name)
	now := nowSQL()
	data := map[string]any{
		"itemType": "attachment", "parentItem": p.key, "title": name, "contentType": ct,
		"tags": []any{}, "relations": map[string]any{}, "dateAdded": now, "dateModified": now,
	}
	if link {
		data["linkMode"] = "linked_file"
		data["path"] = path
	} else {
		dst := filepath.Join(s.dir, "storage", key, name)
		sum, err := copyFile(path, dst)
		if err != nil {
			return 0, err
		}
		data["linkMode"] = "imported_file"
		data["filename"] = name
		data["md5"] = sum
		if st, err := os.Stat(dst); err == nil {
			data["mtime"] = st.ModTime().UnixMilli()
		}
	}
	if err := s.PutObject(s.ctx, p.lib, sync.TypeItem, &sync.Object{Key: key, Synced: false, Data: data}); err != nil {
		return 0, err
	}
	return s.itemID(p.lib, key)
}

func contentTypeOf(name string) string {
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

func copyFile(src, dst string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	h := md5.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
