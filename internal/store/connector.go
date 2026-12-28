package store

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gotero/internal/connector"
	"gotero/internal/itemdata"
	"gotero/internal/sync"
	"gotero/model"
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

const defaultUserLibraryID = 1

func defaultUserLibrary() connector.Library {
	return connector.Library{ID: defaultUserLibraryID, Type: connector.LibraryTypeUser, Name: "My Library", Editable: true, FilesEditable: true}
}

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
		out = append(out, defaultUserLibrary())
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
		if id == defaultUserLibraryID {
			anyRow, err := s.Query(`SELECT 1 FROM libraries LIMIT 1`)
			if err != nil {
				return connector.Library{}, err
			}
			if !anyRow.Next() {
				return defaultUserLibrary(), nil
			}
		}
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
	r, err := s.Query(`SELECT id, key, name, parent, parent_key, version FROM collections WHERE library=? ORDER BY name COLLATE NOCASE, id`, libraryID)
	if err != nil {
		return nil, err
	}
	type collRow struct {
		coll     connector.Collection
		parentID int64
	}
	rows := make([]collRow, 0, r.Len())
	byID := make(map[int64]int, r.Len())
	byKey := make(map[string]int, r.Len())
	for r.Next() {
		id := r.Int("id")
		key := r.Str("key")
		idx := len(rows)
		rows = append(rows, collRow{
			coll: connector.Collection{
				ID:        int(id),
				Key:       key,
				Name:      r.Str("name"),
				LibraryID: libraryID,
				Version:   int(r.Int("version")),
				ParentKey: r.Str("parent_key"),
			},
			parentID: r.Int("parent"),
		})
		byID[id] = idx
		if key != "" {
			byKey[key] = idx
		}
	}

	children := make(map[int][]int, len(rows)+1)
	for i := range rows {
		parentIdx := -1
		if pk := rows[i].coll.ParentKey; pk != "" {
			if p, ok := byKey[pk]; ok && p != i {
				parentIdx = p
			}
		} else if pid := rows[i].parentID; pid > 0 {
			if p, ok := byID[pid]; ok && p != i {
				parentIdx = p
				rows[i].coll.ParentKey = rows[p].coll.Key
			}
		}
		children[parentIdx] = append(children[parentIdx], i)
	}

	out := make([]connector.Collection, 0, len(rows))
	visited := make([]bool, len(rows))
	var walk func(parentIdx, level int)
	walk = func(parentIdx, level int) {
		for _, idx := range children[parentIdx] {
			if visited[idx] {
				continue
			}
			visited[idx] = true
			c := rows[idx].coll
			c.Level = level
			out = append(out, c)
			walk(idx, level+1)
		}
	}
	walk(-1, 1)

	for i := range rows {
		if visited[i] {
			continue
		}
		visited[i] = true
		c := rows[i].coll
		c.Level = 1
		out = append(out, c)
		walk(i, 2)
	}
	return out, nil
}

func (s *Store) ResolveTarget(ctx context.Context, treeViewID string) (connector.Target, error) {
	if treeViewID == "" {
		return connector.Target{}, connector.ErrBadTarget
	}
	kind := treeViewID[:1]
	id, err := strconv.Atoi(treeViewID[1:])
	if err != nil {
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
		r, err := s.Query(`SELECT key, name, library,
			CASE WHEN parent_key<>'' THEN parent_key ELSE COALESCE((SELECT p.key FROM collections p WHERE p.id=collections.parent AND p.library=collections.library), '') END AS parent_key,
			version FROM collections WHERE id=?`, id)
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

func itemDataToMap(d connector.ItemData) map[string]any {
	m := make(map[string]any, len(d.Extra)+18)
	for k, v := range d.Extra {
		switch k {
		case "key", "version", "itemType", "parentItem", "title", "creators", "tags", "collections",
			"relations", "dateAdded", "dateModified", "note", "url", "accessDate", "linkMode",
			"contentType", "filename", "md5", "mtime":
			continue
		}
		m[k] = v
	}
	if d.Key != "" {
		m["key"] = d.Key
	}
	if d.Version != 0 {
		m["version"] = d.Version
	}
	if d.ItemType != "" {
		m["itemType"] = d.ItemType
	}
	if d.ParentItem != "" {
		m["parentItem"] = d.ParentItem
	}
	if d.Title != "" {
		m["title"] = d.Title
	}
	if len(d.Creators) > 0 {
		cs := make([]any, len(d.Creators))
		for i, c := range d.Creators {
			cm := map[string]any{}
			if c.CreatorType != "" {
				cm["creatorType"] = c.CreatorType
			}
			if c.FirstName != "" {
				cm["firstName"] = c.FirstName
			}
			if c.LastName != "" {
				cm["lastName"] = c.LastName
			}
			if c.Name != "" {
				cm["name"] = c.Name
			}
			cs[i] = cm
		}
		m["creators"] = cs
	}
	if len(d.Tags) > 0 {
		ts := make([]any, len(d.Tags))
		for i, t := range d.Tags {
			tm := map[string]any{"tag": t.Tag}
			if t.Type != 0 {
				tm["type"] = float64(t.Type)
			}
			ts[i] = tm
		}
		m["tags"] = ts
	}
	if len(d.Collections) > 0 {
		cs := make([]any, len(d.Collections))
		for i, c := range d.Collections {
			cs[i] = c
		}
		m["collections"] = cs
	}
	if len(d.Relations) > 0 {
		m["relations"] = d.Relations
	}
	if d.DateAdded != "" {
		m["dateAdded"] = d.DateAdded
	}
	if d.DateModified != "" {
		m["dateModified"] = d.DateModified
	}
	if d.Note != "" {
		m["note"] = d.Note
	}
	if d.URL != "" {
		m["url"] = d.URL
	}
	if d.AccessDate != "" {
		m["accessDate"] = d.AccessDate
	}
	if d.LinkMode != "" {
		m["linkMode"] = d.LinkMode
	}
	if d.ContentType != "" {
		m["contentType"] = d.ContentType
	}
	if d.Filename != "" {
		m["filename"] = d.Filename
	}
	if d.MD5 != "" {
		m["md5"] = d.MD5
	}
	if d.MTime != 0 {
		m["mtime"] = float64(d.MTime)
	}
	return m
}

func (s *Store) uniqueKeys(libraryID int, n int, taken map[string]bool) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	out := make([]string, 0, n)
	for attempt := 0; attempt < 64 && len(out) < n; attempt++ {
		need := n - len(out)
		buf := make([]byte, need*8)
		if _, err := rand.Read(buf); err != nil {
			return nil, err
		}
		cand := make([]string, 0, need)
		local := make(map[string]bool, need)
		var keyBuf [8]byte
		for i := 0; i < need; i++ {
			for j := 0; j < 8; j++ {
				keyBuf[j] = keyChars[int(buf[i*8+j])%len(keyChars)]
			}
			k := string(keyBuf[:])
			if taken[k] || local[k] {
				continue
			}
			local[k] = true
			cand = append(cand, k)
		}
		if len(cand) == 0 {
			continue
		}
		existing, err := s.itemIDsByKeys(libraryID, cand)
		if err != nil {
			return nil, err
		}
		for _, k := range cand {
			if existing[k] == 0 {
				taken[k] = true
				out = append(out, k)
				if len(out) == n {
					break
				}
			}
		}
	}
	if len(out) < n {
		return nil, fmt.Errorf("store: no free item key")
	}
	return out, nil
}

func (s *Store) SaveItems(ctx context.Context, libraryID int, datas []connector.ItemData) ([]connector.Item, error) {
	if len(datas) == 0 {
		return []connector.Item{}, nil
	}
	typ, err := s.libraryType(libraryID)
	if err != nil {
		return nil, err
	}
	lib := syncLibrary(libraryID, typ)
	libRef := connector.LibraryRef{Type: libraryKind(typ), ID: libraryID}

	providedKeys := make([]string, 0, len(datas))
	seenKeys := make(map[string]bool, len(datas))
	needNew := 0
	for _, d := range datas {
		if d.Key != "" {
			providedKeys = append(providedKeys, d.Key)
			seenKeys[d.Key] = true
		} else {
			needNew++
		}
	}
	existingIDs, err := s.itemIDsByKeys(libraryID, providedKeys)
	if err != nil {
		return nil, err
	}
	genKeys, err := s.uniqueKeys(libraryID, needNew, seenKeys)
	if err != nil {
		return nil, err
	}
	genIdx := 0

	objs := make([]*sync.Object, 0, len(datas))
	savedDatas := make([]connector.ItemData, len(datas))
	now := nowSQL()
	for i, data := range datas {
		data = data.Clone()
		if data.ItemType == "" {
			return nil, fmt.Errorf("connector: item type required")
		}
		key := data.Key
		var version int
		var dateAdded string
		if key == "" {
			key = genKeys[genIdx]
			genIdx++
		} else if existingIDs[key] != 0 {
			prev, exists, _, perr := s.readItem(lib, key)
			if perr != nil {
				return nil, perr
			}
			if exists {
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
				data.DateAdded = now
			}
		}
		data.Key = key
		data.Version = version
		data.DateModified = now
		savedDatas[i] = data
		objs = append(objs, &sync.Object{Key: key, Version: version, Synced: false, Data: itemDataToMap(data)})
	}

	recs, err := s.putItemObjects(ctx, lib, objs)
	if err != nil {
		return nil, err
	}
	out := make([]connector.Item, len(recs))
	for i, rec := range recs {
		d := savedDatas[i]
		d.Key = rec.Key
		d.Version = rec.Version
		d.Collections = rec.Collections
		if rec.Attachment.Path != "" && strings.HasPrefix(rec.Attachment.Path, "storage:") && d.Filename == "" {
			d.Filename = strings.TrimPrefix(rec.Attachment.Path, "storage:")
		}
		out[i] = connector.Item{
			Key:       rec.Key,
			Version:   rec.Version,
			DateAdded: d.DateAdded,
			Library:   libRef,
			Data:      d,
		}
	}
	return out, nil
}

func recordToConnectorItem(libRef connector.LibraryRef, rec *itemdata.Record) (connector.Item, error) {
	if rec.Attachment.Path != "" && strings.HasPrefix(rec.Attachment.Path, "storage:") && rec.Attachment.Filename == "" {
		rec.Attachment.Filename = strings.TrimPrefix(rec.Attachment.Path, "storage:")
	}
	if rec.Type == "annotation" {
		raw, err := json.Marshal(rec.Data())
		if err != nil {
			return connector.Item{}, err
		}
		var data connector.ItemData
		if err := json.Unmarshal(raw, &data); err != nil {
			return connector.Item{}, err
		}
		data.Key = rec.Key
		data.Version = rec.Version
		if data.DateAdded == "" {
			data.DateAdded = rec.DateAdded
		}
		if data.DateModified == "" {
			data.DateModified = rec.DateModified
		}
		return connector.Item{
			Key:       rec.Key,
			Version:   rec.Version,
			DateAdded: rec.DateAdded,
			Library:   libRef,
			Data:      data,
		}, nil
	}
	data := connector.ItemData{
		Key:          rec.Key,
		Version:      rec.Version,
		ItemType:     rec.Type,
		ParentItem:   rec.ParentKey,
		Title:        rec.Title,
		DateAdded:    rec.DateAdded,
		DateModified: rec.DateModified,
		Note:         rec.Note,
		Collections:  rec.Collections,
	}
	if len(rec.Fields) > 0 {
		for _, f := range rec.Fields {
			if f.Name == "title" || f.Value == "" {
				continue
			}
			switch f.Name {
			case "url":
				data.URL = f.Value
			case "accessDate":
				data.AccessDate = f.Value
			default:
				if data.Extra == nil {
					data.Extra = make(map[string]any, len(rec.Fields))
				}
				data.Extra[f.Name] = f.Value
			}
		}
	}
	if rec.Deleted {
		if data.Extra == nil {
			data.Extra = map[string]any{}
		}
		data.Extra["deleted"] = true
	}
	if len(rec.Creators) > 0 {
		cs := make([]connector.Creator, len(rec.Creators))
		for i, c := range rec.Creators {
			if c.Mode == 1 || c.First == "" {
				cs[i] = connector.Creator{CreatorType: c.Role, Name: c.Last}
			} else {
				cs[i] = connector.Creator{CreatorType: c.Role, FirstName: c.First, LastName: c.Last}
			}
		}
		data.Creators = cs
	}
	if len(rec.Tags) > 0 {
		ts := make([]connector.Tag, len(rec.Tags))
		for i, t := range rec.Tags {
			ts[i] = connector.Tag{Tag: t, Type: rec.TagTypes[t]}
		}
		data.Tags = ts
	}
	if len(rec.Relations) > 0 {
		rels := make(map[string]any, len(rec.Relations))
		for pred, vals := range rec.Relations {
			arr := make([]any, len(vals))
			for i, v := range vals {
				arr[i] = v
			}
			rels[pred] = arr
		}
		data.Relations = rels
	}
	if rec.Type == "attachment" {
		data.LinkMode = rec.Attachment.LinkMode
		data.ContentType = rec.Attachment.ContentType
		data.Filename = rec.Attachment.Filename
		data.MD5 = rec.Attachment.MD5
		data.MTime = rec.Attachment.MTime
		if rec.Attachment.Path != "" && !strings.HasPrefix(rec.Attachment.Path, "storage:") {
			if data.Extra == nil {
				data.Extra = map[string]any{}
			}
			data.Extra["path"] = rec.Attachment.Path
		}
	}
	return connector.Item{
		Key:       rec.Key,
		Version:   rec.Version,
		DateAdded: rec.DateAdded,
		Library:   libRef,
		Data:      data,
	}, nil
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
	libRef := connector.LibraryRef{Type: libraryKind(typ), ID: libraryID}
	r, err := s.Query(`SELECT id, key, type,
		CASE WHEN parent_key<>'' THEN parent_key ELSE COALESCE((SELECT p.key FROM items p WHERE p.id=items.parent), '') END AS parent_key,
		version, deleted, added, modified, title
		FROM items WHERE library=? AND deleted=0 ORDER BY added, key`, libraryID)
	if err != nil {
		return nil, err
	}
	recs := make([]*itemdata.Record, 0, r.Len())
	byID := make(map[int64]*itemdata.Record, r.Len())
	for r.Next() {
		id := r.Int("id")
		rec := &itemdata.Record{
			Key:          r.Str("key"),
			Type:         r.Str("type"),
			ParentKey:    r.Str("parent_key"),
			Version:      int(r.Int("version")),
			Deleted:      r.Int("deleted") != 0,
			DateAdded:    r.Str("added"),
			DateModified: r.Str("modified"),
			Title:        r.Str("title"),
		}
		recs = append(recs, rec)
		byID[id] = rec
	}
	if len(recs) == 0 {
		return []connector.Item{}, nil
	}

	fr, err := s.Query(`SELECT f.item, f.name, f.val FROM fields f JOIN items i ON i.id=f.item WHERE i.library=? AND i.deleted=0 ORDER BY f.rowid`, libraryID)
	if err != nil {
		return nil, err
	}
	for fr.Next() {
		if rec := byID[fr.Int("item")]; rec != nil {
			rec.Fields = append(rec.Fields, model.Field{Name: fr.Str("name"), Value: fr.Str("val")})
		}
	}
	for _, rec := range recs {
		rec.Title = fieldValue(rec.Fields, "title")
	}

	cr, err := s.Query(`SELECT c.item, c.first, c.last, c.mode, c.role FROM creators c JOIN items i ON i.id=c.item WHERE i.library=? AND i.deleted=0 ORDER BY c.item, c.ord`, libraryID)
	if err != nil {
		return nil, err
	}
	for cr.Next() {
		if rec := byID[cr.Int("item")]; rec != nil {
			rec.Creators = append(rec.Creators, model.Creator{First: cr.Str("first"), Last: cr.Str("last"), Mode: int(cr.Int("mode")), Role: cr.Str("role")})
		}
	}

	tr, err := s.Query(`SELECT t.item, t.name, t.type FROM tags t JOIN items i ON i.id=t.item WHERE i.library=? AND i.deleted=0 ORDER BY t.item, t.name`, libraryID)
	if err != nil {
		return nil, err
	}
	for tr.Next() {
		if rec := byID[tr.Int("item")]; rec != nil {
			name := tr.Str("name")
			rec.Tags = append(rec.Tags, name)
			if tt := int(tr.Int("type")); tt != 0 {
				if rec.TagTypes == nil {
					rec.TagTypes = map[string]int{}
				}
				rec.TagTypes[name] = tt
			}
		}
	}

	clr, err := s.Query(`SELECT ci.item, c.key FROM collection_items ci JOIN collections c ON c.id=ci.coll JOIN items i ON i.id=ci.item WHERE i.library=? AND i.deleted=0 ORDER BY ci.item, c.key`, libraryID)
	if err != nil {
		return nil, err
	}
	for clr.Next() {
		if rec := byID[clr.Int("item")]; rec != nil {
			rec.Collections = append(rec.Collections, clr.Str("key"))
		}
	}

	rr, err := s.Query(`SELECT rel.item, rel.predicate, rel.object FROM relations rel JOIN items i ON i.id=rel.item WHERE i.library=? AND i.deleted=0 ORDER BY rel.item, rel.predicate`, libraryID)
	if err != nil {
		return nil, err
	}
	for rr.Next() {
		if rec := byID[rr.Int("item")]; rec != nil {
			if rec.Relations == nil {
				rec.Relations = map[string][]string{}
			}
			pred := rr.Str("predicate")
			rec.Relations[pred] = append(rec.Relations[pred], rr.Str("object"))
		}
	}

	nr, err := s.Query(`SELECT n.item, n.html FROM notes n JOIN items i ON i.id=n.item WHERE i.library=? AND i.deleted=0`, libraryID)
	if err != nil {
		return nil, err
	}
	for nr.Next() {
		if rec := byID[nr.Int("item")]; rec != nil {
			rec.Note = nr.Str("html")
		}
	}

	ar, err := s.Query(`SELECT a.item, a.link_mode, a.content_type, a.path, a.hash, a.mtime FROM attachments a JOIN items i ON i.id=a.item WHERE i.library=? AND i.deleted=0`, libraryID)
	if err != nil {
		return nil, err
	}
	for ar.Next() {
		if rec := byID[ar.Int("item")]; rec != nil {
			rec.Attachment.LinkMode = ar.Str("link_mode")
			rec.Attachment.ContentType = ar.Str("content_type")
			rec.Attachment.Path = ar.Str("path")
			rec.Attachment.MD5 = ar.Str("hash")
			rec.Attachment.MTime = ar.Int("mtime")
			if strings.HasPrefix(rec.Attachment.Path, "storage:") {
				rec.Attachment.Filename = strings.TrimPrefix(rec.Attachment.Path, "storage:")
			}
		}
	}

	anr, err := s.Query(`SELECT a.item, a.type, a.author, a.text, a.comment, a.color, a.page, a.sort, a.position, a.external FROM annotations a JOIN items i ON i.id=a.item WHERE i.library=? AND i.deleted=0`, libraryID)
	if err != nil {
		return nil, err
	}
	for anr.Next() {
		if rec := byID[anr.Int("item")]; rec != nil {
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
	}

	out := make([]connector.Item, 0, len(recs))
	for _, rec := range recs {
		item, err := recordToConnectorItem(libRef, rec)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DateAdded < out[j].DateAdded })
	return out, nil
}

func (s *Store) ItemsByIDs(ctx context.Context, ids []int64) ([]connector.Item, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	uniq := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id != 0 && !seen[id] {
			seen[id] = true
			uniq = append(uniq, id)
		}
	}
	if len(uniq) == 0 {
		return nil, nil
	}
	byID := make(map[int64]*itemdata.Record, len(uniq))
	libByID := make(map[int64]int, len(uniq))
	const chunk = 800
	for start := 0; start < len(uniq); start += chunk {
		end := min(start+chunk, len(uniq))
		in := joinIDs(uniq[start:end])

		r, err := s.Query(`SELECT id, key, library, type,
			CASE WHEN parent_key<>'' THEN parent_key ELSE COALESCE((SELECT p.key FROM items p WHERE p.id=items.parent), '') END AS parent_key,
			version, deleted, added, modified, title
			FROM items WHERE id IN (` + in + `)`)
		if err != nil {
			return nil, err
		}
		hasNote, hasAtt, hasAnn := false, false, false
		for r.Next() {
			id := r.Int("id")
			typ := r.Str("type")
			switch typ {
			case "note":
				hasNote = true
			case "attachment":
				hasAtt = true
			case "annotation":
				hasAnn = true
			}
			libByID[id] = int(r.Int("library"))
			byID[id] = &itemdata.Record{
				Key:          r.Str("key"),
				Type:         typ,
				ParentKey:    r.Str("parent_key"),
				Version:      int(r.Int("version")),
				Deleted:      r.Int("deleted") != 0,
				DateAdded:    r.Str("added"),
				DateModified: r.Str("modified"),
				Title:        r.Str("title"),
			}
		}

		fr, err := s.Query(`SELECT item, name, val FROM fields WHERE item IN (` + in + `) ORDER BY rowid`)
		if err != nil {
			return nil, err
		}
		for fr.Next() {
			if rec := byID[fr.Int("item")]; rec != nil {
				rec.Fields = append(rec.Fields, model.Field{Name: fr.Str("name"), Value: fr.Str("val")})
			}
		}

		cr, err := s.Query(`SELECT item, first, last, mode, role FROM creators WHERE item IN (` + in + `) ORDER BY item, ord`)
		if err != nil {
			return nil, err
		}
		for cr.Next() {
			if rec := byID[cr.Int("item")]; rec != nil {
				rec.Creators = append(rec.Creators, model.Creator{First: cr.Str("first"), Last: cr.Str("last"), Mode: int(cr.Int("mode")), Role: cr.Str("role")})
			}
		}

		tr, err := s.Query(`SELECT item, name, type FROM tags WHERE item IN (` + in + `) ORDER BY item, name`)
		if err != nil {
			return nil, err
		}
		for tr.Next() {
			if rec := byID[tr.Int("item")]; rec != nil {
				name := tr.Str("name")
				rec.Tags = append(rec.Tags, name)
				if tt := int(tr.Int("type")); tt != 0 {
					if rec.TagTypes == nil {
						rec.TagTypes = map[string]int{}
					}
					rec.TagTypes[name] = tt
				}
			}
		}

		clr, err := s.Query(`SELECT ci.item, c.key FROM collection_items ci JOIN collections c ON c.id=ci.coll WHERE ci.item IN (` + in + `) ORDER BY ci.item, c.key`)
		if err != nil {
			return nil, err
		}
		for clr.Next() {
			if rec := byID[clr.Int("item")]; rec != nil {
				rec.Collections = append(rec.Collections, clr.Str("key"))
			}
		}

		rr, err := s.Query(`SELECT item, predicate, object FROM relations WHERE item IN (` + in + `) ORDER BY item, predicate`)
		if err != nil {
			return nil, err
		}
		for rr.Next() {
			if rec := byID[rr.Int("item")]; rec != nil {
				if rec.Relations == nil {
					rec.Relations = map[string][]string{}
				}
				pred := rr.Str("predicate")
				rec.Relations[pred] = append(rec.Relations[pred], rr.Str("object"))
			}
		}

		if hasNote {
			nr, err := s.Query(`SELECT item, html FROM notes WHERE item IN (` + in + `)`)
			if err != nil {
				return nil, err
			}
			for nr.Next() {
				if rec := byID[nr.Int("item")]; rec != nil {
					rec.Note = nr.Str("html")
				}
			}
		}

		if hasAtt {
			ar, err := s.Query(`SELECT item, link_mode, content_type, path, hash, mtime FROM attachments WHERE item IN (` + in + `)`)
			if err != nil {
				return nil, err
			}
			for ar.Next() {
				if rec := byID[ar.Int("item")]; rec != nil {
					rec.Attachment.LinkMode = ar.Str("link_mode")
					rec.Attachment.ContentType = ar.Str("content_type")
					rec.Attachment.Path = ar.Str("path")
					rec.Attachment.MD5 = ar.Str("hash")
					rec.Attachment.MTime = ar.Int("mtime")
					if strings.HasPrefix(rec.Attachment.Path, "storage:") {
						rec.Attachment.Filename = strings.TrimPrefix(rec.Attachment.Path, "storage:")
					}
				}
			}
		}

		if hasAnn {
			anr, err := s.Query(`SELECT item, type, author, text, comment, color, page, sort, position, external FROM annotations WHERE item IN (` + in + `)`)
			if err != nil {
				return nil, err
			}
			for anr.Next() {
				if rec := byID[anr.Int("item")]; rec != nil {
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
			}
		}
	}

	libRefCache := map[int]connector.LibraryRef{}
	getLibRef := func(libID int) (connector.LibraryRef, error) {
		if lr, ok := libRefCache[libID]; ok {
			return lr, nil
		}
		typ, err := s.libraryType(libID)
		if err != nil {
			return connector.LibraryRef{}, err
		}
		lr := connector.LibraryRef{Type: libraryKind(typ), ID: libID}
		libRefCache[libID] = lr
		return lr, nil
	}

	out := make([]connector.Item, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		rec := byID[id]
		if rec == nil {
			return nil, fmt.Errorf("item %d not found", id)
		}
		rec.Title = fieldValue(rec.Fields, "title")
		lr, err := getLibRef(libByID[id])
		if err != nil {
			return nil, err
		}
		item, err := recordToConnectorItem(lr, rec)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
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
