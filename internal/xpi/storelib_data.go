package xpi

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"mime"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gotero/internal/itemdata"
	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/model"
)

var errNoLibrary = errors.New("xpi: 未连接文库")

const itemKeyChars = "23456789ABCDEFGHIJKLMNPQRSTUVWXYZ"

func (l *StoreLibrary) owns(libraryID int) bool {
	return l.libraryID <= 0 || libraryID == l.libraryID
}

func (l *StoreLibrary) canWrite(id int64) bool {
	if l == nil || l.st == nil {
		return false
	}
	libraryID, _, err := l.st.ItemLibrary(id)
	if err != nil {
		return false
	}
	return l.owns(libraryID)
}

func linkModeName(v string) string {
	switch v {
	case "0":
		return "imported_file"
	case "1":
		return "imported_url"
	case "2":
		return "linked_file"
	case "3":
		return "linked_url"
	case "4":
		return "embedded_image"
	}
	return v
}

func placeholders(n int) string {
	if n <= 0 {
		return "NULL"
	}
	parts := make([]string, n)
	for i := range parts {
		parts[i] = "?"
	}
	return strings.Join(parts, ",")
}

func intArgs(ids []int64) []any {
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		out = append(out, id)
	}
	return out
}

func (l *StoreLibrary) ItemRecord(id int64) (*ItemRecord, bool) {
	if l == nil || l.st == nil {
		return nil, false
	}
	r, err := l.st.Query(`SELECT key, library, type, parent, parent_key, version, deleted, added, modified FROM items WHERE id=?`, id)
	if err != nil || !r.Next() {
		return nil, false
	}
	libraryID := int(r.Int("library"))
	if !l.owns(libraryID) {
		return nil, false
	}
	rec := &ItemRecord{
		ID:           id,
		Key:          r.Str("key"),
		LibraryID:    libraryID,
		ItemType:     r.Str("type"),
		ParentID:     r.Int("parent"),
		ParentKey:    r.Str("parent_key"),
		Version:      int(r.Int("version")),
		Deleted:      r.Int("deleted") != 0,
		DateAdded:    r.Str("added"),
		DateModified: r.Str("modified"),
		Fields:       map[string]string{},
		Relations:    map[string][]string{},
	}
	if fr, err := l.st.Query(`SELECT name, val FROM fields WHERE item=? ORDER BY rowid`, id); err == nil {
		for fr.Next() {
			rec.Fields[fr.Str("name")] = fr.Str("val")
		}
	}
	if tr, err := l.st.Query(`SELECT name FROM tags WHERE item=? ORDER BY name COLLATE NOCASE`, id); err == nil {
		for tr.Next() {
			rec.Tags = append(rec.Tags, tr.Str("name"))
		}
	}
	if cr, err := l.st.Query(`SELECT first, last, mode, role FROM creators WHERE item=? ORDER BY ord`, id); err == nil {
		for cr.Next() {
			mode := int(cr.Int("mode"))
			c := Creator{FirstName: cr.Str("first"), LastName: cr.Str("last"), CreatorType: cr.Str("role"), FieldMode: mode}
			if mode == 1 {
				c.Name = cr.Str("last")
			}
			rec.Creators = append(rec.Creators, c)
		}
	}
	if nr, err := l.st.Query(`SELECT id FROM items WHERE parent=? AND type='note' AND deleted=0 ORDER BY id`, id); err == nil {
		for nr.Next() {
			rec.Notes = append(rec.Notes, nr.Int("id"))
		}
	}
	if ar, err := l.st.Query(`SELECT id FROM items WHERE parent=? AND type='attachment' AND deleted=0 ORDER BY id`, id); err == nil {
		for ar.Next() {
			rec.Attachments = append(rec.Attachments, ar.Int("id"))
		}
	}
	if clr, err := l.st.Query(`SELECT coll FROM collection_items WHERE item=? ORDER BY coll`, id); err == nil {
		for clr.Next() {
			rec.Collections = append(rec.Collections, clr.Int("coll"))
		}
	}
	if rr, err := l.st.Query(`SELECT predicate, object FROM relations WHERE item=? ORDER BY predicate, object`, id); err == nil {
		for rr.Next() {
			pred := rr.Str("predicate")
			rec.Relations[pred] = append(rec.Relations[pred], rr.Str("object"))
		}
	}
	if rec.ItemType == "note" {
		if nr, err := l.st.Query(`SELECT html FROM notes WHERE item=?`, id); err == nil && nr.Next() {
			rec.Note = nr.Str("html")
		}
	}
	if rec.ItemType == "attachment" {
		if ar, err := l.st.Query(`SELECT link_mode, content_type, path, hash, mtime FROM attachments WHERE item=?`, id); err == nil && ar.Next() {
			path := ar.Str("path")
			a := Attachment{
				LinkMode:    linkModeName(ar.Str("link_mode")),
				ContentType: ar.Str("content_type"),
				Path:        path,
				Hash:        ar.Str("hash"),
				MTime:       ar.Int("mtime"),
			}
			if strings.HasPrefix(path, "storage:") {
				a.Filename = strings.TrimPrefix(path, "storage:")
			} else if path != "" {
				a.Filename = filepath.Base(path)
			}
			rec.Attachment = a
		}
	}
	return rec, true
}

func (l *StoreLibrary) ItemIDByLibraryAndKey(libraryID int, key string) (int64, bool) {
	if l == nil || l.st == nil || key == "" {
		return 0, false
	}
	if libraryID > 0 && !l.owns(libraryID) {
		return 0, false
	}
	query := `SELECT id FROM items WHERE key=?`
	args := []any{key}
	if libraryID > 0 {
		query = `SELECT id FROM items WHERE library=? AND key=?`
		args = []any{libraryID, key}
	}
	r, err := l.st.Query(query, args...)
	if err != nil || !r.Next() {
		return 0, false
	}
	return r.Int("id"), true
}

func (l *StoreLibrary) QueryItemIDs(q ItemQuery) ([]int64, error) {
	if l == nil || l.st == nil {
		return nil, nil
	}
	where := []string{"1=1"}
	var args []any
	libraryID := q.LibraryID
	if libraryID == 0 {
		libraryID = l.libraryID
	}
	if libraryID > 0 {
		if !l.owns(libraryID) {
			return nil, nil
		}
		where = append(where, "library=?")
		args = append(args, libraryID)
	}
	if !q.IncludeDeleted {
		where = append(where, "deleted=0")
	}
	if q.OnlyTopLevel {
		where = append(where, "parent=0")
	}
	if len(q.Types) > 0 {
		where = append(where, "type IN ("+placeholders(len(q.Types))+")")
		for _, t := range q.Types {
			args = append(args, t)
		}
	}
	r, err := l.st.Query(`SELECT id FROM items WHERE `+strings.Join(where, " AND ")+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, r.Len())
	for r.Next() {
		out = append(out, r.Int("id"))
	}
	return out, nil
}

func (l *StoreLibrary) ItemURI(id int64) (string, error) {
	if l == nil || l.st == nil {
		return "", nil
	}
	rec, ok := l.ItemRecord(id)
	if !ok {
		return "", nil
	}
	prefix, err := l.st.ItemURIPrefix()
	if err != nil {
		return "", err
	}
	return prefix + "items/" + rec.Key, nil
}

func (l *StoreLibrary) CollectionRecord(id int64) (*CollectionRecord, bool) {
	if l == nil || l.st == nil {
		return nil, false
	}
	r, err := l.st.Query(`SELECT id, key, library, name, parent, parent_key, version FROM collections WHERE id=?`, id)
	if err != nil || !r.Next() {
		return nil, false
	}
	libraryID := int(r.Int("library"))
	if !l.owns(libraryID) {
		return nil, false
	}
	return &CollectionRecord{
		ID:        r.Int("id"),
		Key:       r.Str("key"),
		LibraryID: libraryID,
		Name:      r.Str("name"),
		ParentID:  r.Int("parent"),
		ParentKey: r.Str("parent_key"),
		Version:   int(r.Int("version")),
	}, true
}

func (l *StoreLibrary) CollectionRecords(q CollectionQuery) ([]*CollectionRecord, error) {
	if l == nil || l.st == nil {
		return nil, nil
	}
	where := []string{"1=1"}
	var args []any
	libraryID := q.LibraryID
	if libraryID == 0 {
		libraryID = l.libraryID
	}
	if libraryID > 0 {
		if !l.owns(libraryID) {
			return nil, nil
		}
		where = append(where, "library=?")
		args = append(args, libraryID)
	}
	if q.HasParent {
		where = append(where, "parent=?")
		args = append(args, q.ParentID)
	}
	if q.Key != "" {
		where = append(where, "key=?")
		args = append(args, q.Key)
	}
	r, err := l.st.Query(`SELECT id, key, library, name, parent, parent_key, version FROM collections WHERE `+
		strings.Join(where, " AND ")+` ORDER BY name COLLATE NOCASE, id`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]*CollectionRecord, 0, r.Len())
	for r.Next() {
		out = append(out, &CollectionRecord{
			ID:        r.Int("id"),
			Key:       r.Str("key"),
			LibraryID: int(r.Int("library")),
			Name:      r.Str("name"),
			ParentID:  r.Int("parent"),
			ParentKey: r.Str("parent_key"),
			Version:   int(r.Int("version")),
		})
	}
	return out, nil
}

func (l *StoreLibrary) CollectionItemIDs(id int64, recursive, topLevel, includeDeleted bool) ([]int64, error) {
	if l == nil || l.st == nil {
		return nil, nil
	}
	ids := []int64{id}
	if recursive {
		tree, err := l.st.CollectionTree(id)
		if err != nil {
			return nil, err
		}
		if len(tree) > 0 {
			ids = tree
		}
	}
	where := []string{"ci.coll IN (" + placeholders(len(ids)) + ")"}
	args := intArgs(ids)
	if !includeDeleted {
		where = append(where, "i.deleted=0")
	}
	if topLevel {
		where = append(where, "i.parent=0")
	}
	r, err := l.st.Query(`SELECT DISTINCT i.id FROM items i JOIN collection_items ci ON ci.item=i.id WHERE `+
		strings.Join(where, " AND ")+` ORDER BY i.id`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, r.Len())
	for r.Next() {
		out = append(out, r.Int("id"))
	}
	return out, nil
}

func (l *StoreLibrary) LibraryRecords() ([]LibraryRecord, error) {
	if l == nil || l.st == nil {
		return nil, nil
	}
	libs, err := l.st.Libraries(context.Background())
	if err != nil {
		return nil, err
	}
	out := make([]LibraryRecord, 0, len(libs))
	for _, lb := range libs {
		out = append(out, LibraryRecord{ID: lb.ID, Type: lb.Type, Name: lb.Name, Editable: lb.Editable, FilesEditable: lb.FilesEditable})
	}
	return out, nil
}

func (l *StoreLibrary) RelationSubjects(predicate, object string) ([]int64, error) {
	if l == nil || l.st == nil {
		return nil, nil
	}
	r, err := l.st.Query(`SELECT item FROM relations WHERE predicate=? AND object=? ORDER BY item`, predicate, object)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, r.Len())
	for r.Next() {
		out = append(out, r.Int("item"))
	}
	return out, nil
}

func (l *StoreLibrary) RelationRefs(object string) ([]RelationRef, error) {
	if l == nil || l.st == nil {
		return nil, nil
	}
	r, err := l.st.Query(`SELECT item, predicate, object FROM relations WHERE object=? ORDER BY item`, object)
	if err != nil {
		return nil, err
	}
	out := make([]RelationRef, 0, r.Len())
	for r.Next() {
		out = append(out, RelationRef{ItemID: r.Int("item"), Predicate: r.Str("predicate"), Object: r.Str("object")})
	}
	return out, nil
}

func (l *StoreLibrary) TagNames(libraryID int) ([]string, error) {
	if l == nil || l.st == nil {
		return nil, nil
	}
	if libraryID > 0 {
		if !l.owns(libraryID) {
			return nil, nil
		}
		r, err := l.st.Query(`SELECT t.name AS name FROM tags t JOIN items i ON i.id=t.item WHERE i.library=?
			GROUP BY t.name ORDER BY t.name COLLATE NOCASE`, libraryID)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, r.Len())
		for r.Next() {
			out = append(out, r.Str("name"))
		}
		return out, nil
	}
	return l.st.ListTags()
}

func (l *StoreLibrary) TagColors() ([]TagColor, error) {
	if l == nil || l.st == nil {
		return nil, nil
	}
	list, err := l.st.TagColors()
	if err != nil {
		return nil, err
	}
	out := make([]TagColor, 0, len(list))
	for _, c := range list {
		out = append(out, TagColor{Name: c.Name, Color: c.Color})
	}
	return out, nil
}

func compareSQL(operator string) string {
	switch strings.ToLower(operator) {
	case "is":
		return "="
	case "isnot":
		return "<>"
	case "doesnotcontain":
		return "NOT LIKE"
	case "beginswith":
		return "LIKE"
	case "endswith":
		return "LIKE"
	case "isgreaterthan":
		return ">"
	case "islessthan":
		return "<"
	}
	return "LIKE"
}

func compareValue(operator, value string) any {
	switch strings.ToLower(operator) {
	case "is", "isnot", "isgreaterthan", "islessthan":
		return value
	case "beginswith":
		return value + "%"
	case "endswith":
		return "%" + value
	case "doesnotcontain":
		return "%" + value + "%"
	}
	return "%" + value + "%"
}

func searchClause(c SearchCondition) (string, []any) {
	name := strings.TrimSpace(c.Field)
	op := strings.ToLower(strings.TrimSpace(c.Operator))
	value := c.Value
	on := func() bool { return op == "true" || strings.EqualFold(value, "true") }
	off := func() bool { return op == "false" || strings.EqualFold(value, "false") }
	switch name {
	case "":
		return "", nil
	case "deleted":
		if on() && !off() {
			return "i.deleted=1", nil
		}
		if off() {
			return "i.deleted=0", nil
		}
		return "", nil
	case "itemType":
		return "i.type " + compareSQL(op) + " ?", []any{compareValue(op, value)}
	case "key":
		return "i.key " + compareSQL(op) + " ?", []any{compareValue(op, value)}
	case "dateAdded":
		return "i.added " + compareSQL(op) + " ?", []any{compareValue(op, value)}
	case "dateModified":
		return "i.modified " + compareSQL(op) + " ?", []any{compareValue(op, value)}
	case "tag":
		cmp := compareSQL(op)
		return "EXISTS (SELECT 1 FROM tags t WHERE t.item=i.id AND t.name " + cmp + " ?)", []any{compareValue(op, value)}
	case "collection":
		id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || id <= 0 {
			return "", nil
		}
		tree := []int64{id}
		return "i.id IN (SELECT item FROM collection_items WHERE coll IN (" + placeholders(len(tree)) + "))", intArgs(tree)
	case "parent", "parentItem", "topLevel":
		if on() && !off() {
			return "i.parent=0", nil
		}
		if off() {
			return "i.parent<>0", nil
		}
		return "", nil
	case "fulltextContent", "fulltextWord":
		return "", nil
	case "title":
		return "i.title " + compareSQL(op) + " ?", []any{compareValue(op, value)}
	}
	dataSchemaTables()
	names := []string{name}
	if extras, ok := baseFieldGroups[name]; ok {
		names = append(names, extras...)
	}
	args := make([]any, 0, len(names)+1)
	for _, n := range names {
		args = append(args, n)
	}
	args = append(args, compareValue(op, value))
	return "EXISTS (SELECT 1 FROM fields f WHERE f.item=i.id AND f.name IN (" + placeholders(len(names)) + ") AND f.val " + compareSQL(op) + " ?)", args
}

func (l *StoreLibrary) SearchItems(q SearchQuery) ([]int64, error) {
	if l == nil || l.st == nil {
		return nil, nil
	}
	where := []string{"1=1"}
	var args []any
	libraryID := q.LibraryID
	if libraryID == 0 {
		libraryID = l.libraryID
	}
	if libraryID > 0 {
		if !l.owns(libraryID) {
			return nil, nil
		}
		where = append(where, "i.library=?")
		args = append(args, libraryID)
	}
	for _, c := range q.Conditions {
		clause, cargs := searchClause(c)
		if clause == "" {
			continue
		}
		where = append(where, clause)
		args = append(args, cargs...)
	}
	r, err := l.st.Query(`SELECT DISTINCT i.id FROM items i WHERE `+strings.Join(where, " AND ")+` ORDER BY i.id`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, r.Len())
	for r.Next() {
		out = append(out, r.Int("id"))
	}
	return out, nil
}

func (l *StoreLibrary) newKey(libraryID int) (string, error) {
	for i := 0; i < 64; i++ {
		buf := make([]byte, 8)
		for j := range buf {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(itemKeyChars))))
			if err != nil {
				return "", err
			}
			buf[j] = itemKeyChars[n.Int64()]
		}
		key := string(buf)
		r, err := l.st.Query(`SELECT 1 FROM items WHERE library=? AND key=?`, libraryID, key)
		if err != nil {
			return "", err
		}
		if !r.Next() {
			return key, nil
		}
	}
	return "", errors.New("xpi: 无法生成条目键")
}

func (l *StoreLibrary) librarySync(libraryID int) sync.Library {
	typ := "user"
	if recs, err := l.LibraryRecords(); err == nil {
		for _, r := range recs {
			if r.ID == libraryID {
				typ = r.Type
			}
		}
	}
	if typ == "group" {
		return sync.Library{Type: sync.GroupLibrary, ID: int64(libraryID)}
	}
	return sync.Library{Type: sync.UserLibrary, ID: int64(libraryID)}
}

func creatorList(creators []Creator) []any {
	out := make([]any, 0, len(creators))
	for _, c := range creators {
		role := c.CreatorType
		if role == "" {
			role = "author"
		}
		entry := map[string]any{"creatorType": role}
		if c.FieldMode == 1 {
			name := c.Name
			if name == "" {
				name = c.LastName
			}
			if strings.TrimSpace(name) == "" {
				continue
			}
			entry["name"] = name
		} else {
			if strings.TrimSpace(c.FirstName) == "" && strings.TrimSpace(c.LastName) == "" {
				continue
			}
			entry["firstName"] = c.FirstName
			entry["lastName"] = c.LastName
		}
		out = append(out, entry)
	}
	return out
}

func applyAttachment(data map[string]any, a Attachment) {
	if a.LinkMode != "" {
		data["linkMode"] = a.LinkMode
	}
	if a.ContentType != "" {
		data["contentType"] = a.ContentType
	}
	if a.Path != "" {
		if strings.HasPrefix(a.Path, "storage:") {
			data["filename"] = strings.TrimPrefix(a.Path, "storage:")
		} else {
			data["path"] = a.Path
		}
	}
	if a.Filename != "" {
		data["filename"] = a.Filename
	}
	if a.Hash != "" {
		data["md5"] = a.Hash
	}
	if a.MTime != 0 {
		data["mtime"] = a.MTime
	}
}

func (l *StoreLibrary) CreateItem(w ItemWrite) (int64, error) {
	if l == nil || l.st == nil {
		return 0, errNoLibrary
	}
	libraryID := w.LibraryID
	if libraryID == 0 {
		libraryID = l.libraryID
	}
	if libraryID == 0 {
		libraryID = 1
	}
	if !l.owns(libraryID) {
		return 0, fmt.Errorf("xpi: 文库 %d 不可写", libraryID)
	}
	itemType := w.ItemType
	if itemType == "" {
		itemType = "document"
	}
	key, err := l.newKey(libraryID)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	data := map[string]any{
		"itemType":     itemType,
		"dateAdded":    now,
		"dateModified": now,
		"creators":     []any{},
		"tags":         []any{},
		"collections":  []any{},
		"relations":    map[string]any{},
	}
	if w.DateAdded != "" {
		data["dateAdded"] = w.DateAdded
	}
	for name, value := range w.Fields {
		if value == "" {
			continue
		}
		data[name] = value
	}
	if len(w.Creators) > 0 {
		if list := creatorList(w.Creators); len(list) > 0 {
			data["creators"] = list
		}
	}
	if len(w.Tags) > 0 {
		tags := make([]any, 0, len(w.Tags))
		for _, t := range w.Tags {
			t = strings.TrimSpace(t)
			if t != "" {
				tags = append(tags, map[string]any{"tag": t})
			}
		}
		if len(tags) > 0 {
			data["tags"] = tags
		}
	}
	if len(w.Collections) > 0 {
		keys := make([]any, 0, len(w.Collections))
		for _, collID := range w.Collections {
			if _, key, err := l.st.CollectionRef(collID); err == nil && key != "" {
				keys = append(keys, key)
			}
		}
		if len(keys) > 0 {
			data["collections"] = keys
		}
	}
	if w.ParentID != 0 {
		if parentKey, err := l.st.ItemKey(w.ParentID); err == nil && parentKey != "" {
			data["parentItem"] = parentKey
		}
	}
	if itemType == "note" || w.Note != "" {
		data["note"] = w.Note
	}
	if w.Attachment != nil {
		applyAttachment(data, *w.Attachment)
	}
	if err := l.st.PutObject(context.Background(), l.librarySync(libraryID), sync.TypeItem, &sync.Object{Key: key, Synced: false, Data: data}); err != nil {
		return 0, err
	}
	id, err := l.st.ItemIDByKey(libraryID, key)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, errors.New("xpi: 条目创建失败")
	}
	return id, nil
}

func (l *StoreLibrary) SetItemCreators(id int64, creators []Creator) error {
	if !l.canWrite(id) {
		return fmt.Errorf("xpi: 条目 %d 不可写", id)
	}
	list := make([]model.Creator, 0, len(creators))
	for _, c := range creators {
		role := c.CreatorType
		if role == "" {
			role = "author"
		}
		first, last := c.FirstName, c.LastName
		mode := c.FieldMode
		if mode == 1 {
			if c.Name != "" {
				last = c.Name
			}
			first = ""
		}
		if strings.TrimSpace(first) == "" && strings.TrimSpace(last) == "" {
			continue
		}
		list = append(list, model.Creator{First: first, Last: last, Mode: mode, Role: role})
	}
	return l.st.SetCreators(id, list)
}

func (l *StoreLibrary) SetItemCollections(id int64, collections []int64) error {
	if !l.canWrite(id) {
		return fmt.Errorf("xpi: 条目 %d 不可写", id)
	}
	current, err := l.st.ItemCollections(id)
	if err != nil {
		return err
	}
	want := map[int64]bool{}
	for _, c := range collections {
		want[c] = true
	}
	have := map[int64]bool{}
	for _, c := range current {
		have[c] = true
		if !want[c] {
			if err := l.st.RemoveFromCollection(c, []int64{id}); err != nil {
				return err
			}
		}
	}
	for _, c := range collections {
		if have[c] {
			continue
		}
		if _, err := l.st.AddToCollection(c, []int64{id}); err != nil {
			return err
		}
	}
	return nil
}

func (l *StoreLibrary) SetItemNote(id int64, html string) error {
	if !l.canWrite(id) {
		return fmt.Errorf("xpi: 条目 %d 不可写", id)
	}
	rec, ok := l.ItemRecord(id)
	if !ok || rec.ItemType != "note" {
		return fmt.Errorf("xpi: 条目 %d 不是笔记", id)
	}
	return l.st.SaveNote(id, html)
}

func (l *StoreLibrary) SetItemRelations(id int64, relations map[string][]string) error {
	if !l.canWrite(id) {
		return fmt.Errorf("xpi: 条目 %d 不可写", id)
	}
	out := map[string]any{}
	for pred, objects := range relations {
		list := make([]any, 0, len(objects))
		for _, o := range objects {
			if o != "" {
				list = append(list, o)
			}
		}
		switch len(list) {
		case 0:
		case 1:
			out[pred] = list[0]
		default:
			out[pred] = list
		}
	}
	return l.st.EditItem(id, func(d map[string]any) error {
		d["relations"] = out
		return nil
	})
}

func (l *StoreLibrary) SetItemType(id int64, itemType string) error {
	if !l.canWrite(id) {
		return fmt.Errorf("xpi: 条目 %d 不可写", id)
	}
	rec, ok := l.ItemRecord(id)
	if !ok {
		return fmt.Errorf("xpi: 条目 %d 不存在", id)
	}
	if rec.ItemType == itemType {
		return nil
	}
	return l.st.SetItemType(id, itemType)
}

func (l *StoreLibrary) SetItemParent(id int64, parent int64) error {
	if !l.canWrite(id) {
		return fmt.Errorf("xpi: 条目 %d 不可写", id)
	}
	return l.st.ChangeParentItem([]int64{id}, parent)
}

func (l *StoreLibrary) SetAttachmentFields(id int64, a Attachment) error {
	if !l.canWrite(id) {
		return fmt.Errorf("xpi: 条目 %d 不可写", id)
	}
	return l.st.EditItem(id, func(d map[string]any) error {
		if a.LinkMode != "" {
			d["linkMode"] = a.LinkMode
		}
		if a.ContentType != "" {
			d["contentType"] = a.ContentType
		}
		if a.Path != "" {
			if strings.HasPrefix(a.Path, "storage:") {
				d["filename"] = strings.TrimPrefix(a.Path, "storage:")
				delete(d, "path")
			} else {
				d["path"] = a.Path
			}
		}
		if a.Filename != "" {
			d["filename"] = a.Filename
		}
		if a.Hash != "" {
			d["md5"] = a.Hash
		}
		if a.MTime != 0 {
			d["mtime"] = a.MTime
		}
		return nil
	})
}

func (l *StoreLibrary) SetItemDateAdded(id int64, value string) error {
	if !l.canWrite(id) {
		return fmt.Errorf("xpi: 条目 %d 不可写", id)
	}
	if value == "" {
		return nil
	}
	return l.st.EditItem(id, func(d map[string]any) error {
		d["dateAdded"] = value
		return nil
	})
}

func (l *StoreLibrary) AddToCollection(collID int64, itemIDs []int64) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	_, err := l.st.AddToCollection(collID, itemIDs)
	return err
}

func (l *StoreLibrary) RemoveFromCollection(collID int64, itemIDs []int64) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	return l.st.RemoveFromCollection(collID, itemIDs)
}

func (l *StoreLibrary) TrashItems(ids []int64) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	return l.st.TrashItems(ids)
}

func (l *StoreLibrary) UntrashItems(ids []int64) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	for _, id := range ids {
		if !l.canWrite(id) {
			return fmt.Errorf("xpi: 条目 %d 不可恢复", id)
		}
	}
	return l.st.RestoreItems(ids)
}

func (l *StoreLibrary) FindDuplicates(libraryID int) ([][]int64, error) {
	if l == nil || l.st == nil {
		return nil, errNoLibrary
	}
	return l.st.FindDuplicates(libraryID)
}

func (l *StoreLibrary) EraseItems(ids []int64) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	return l.st.EraseItems(ids)
}

func (l *StoreLibrary) MergeItems(master int64, others []int64, fields map[string]string) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	return l.st.MergeItems(master, others, fields)
}

func (l *StoreLibrary) MoveChildItems(from, to int64) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	r, err := l.st.Query(`SELECT id FROM items WHERE parent=? AND type IN ('note','attachment') ORDER BY id`, from)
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
	return l.st.ChangeParentItem(ids, to)
}

func (l *StoreLibrary) CreateCollection(name string, libraryID int, parentID int64) (int64, error) {
	if l == nil || l.st == nil {
		return 0, errNoLibrary
	}
	if libraryID == 0 {
		libraryID = l.libraryID
	}
	if libraryID == 0 {
		libraryID = 1
	}
	if !l.owns(libraryID) {
		return 0, fmt.Errorf("xpi: 文库 %d 不可写", libraryID)
	}
	return l.st.CreateCollectionIn(int64(libraryID), name, parentID)
}

func (l *StoreLibrary) UpdateCollection(id int64, name string, parentID int64) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	rec, ok := l.CollectionRecord(id)
	if !ok {
		return fmt.Errorf("xpi: 分类 %d 不存在", id)
	}
	if name != "" && name != rec.Name {
		if err := l.st.RenameCollection(id, name); err != nil {
			return err
		}
	}
	if parentID != rec.ParentID {
		if err := l.st.MoveCollection(id, parentID); err != nil {
			return err
		}
	}
	return nil
}

func (l *StoreLibrary) EraseCollection(id int64) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	return l.st.DeleteCollection(id, false)
}

func (l *StoreLibrary) RenameTag(oldName, newName string, libraryID int) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	return l.st.RenameTag(oldName, newName)
}

func (l *StoreLibrary) DeleteTags(names []string, libraryID int) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	return l.st.DeleteTags(names)
}

func (l *StoreLibrary) attachmentLibrary(a AttachmentImport) int {
	if a.LibraryID != 0 {
		return a.LibraryID
	}
	if len(a.Collections) > 0 {
		if libID, _, err := l.st.CollectionRef(a.Collections[0]); err == nil && libID != 0 {
			return libID
		}
	}
	if a.ParentID != 0 {
		if libID, _, err := l.st.ItemLibrary(a.ParentID); err == nil {
			return libID
		}
	}
	if l.libraryID != 0 {
		return l.libraryID
	}
	return 1
}

func (l *StoreLibrary) resolveImportPath(a AttachmentImport) (string, error) {
	path := a.Path
	if path == "" {
		return "", errors.New("xpi: 缺少附件文件")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("xpi: %s 是文件夹", path)
	}
	return path, nil
}

func attachmentTitle(a AttachmentImport, name string) string {
	if strings.TrimSpace(a.Title) != "" {
		return a.Title
	}
	return name
}

func (l *StoreLibrary) ImportAttachment(a AttachmentImport) (int64, error) {
	if l == nil || l.st == nil {
		return 0, errNoLibrary
	}
	path, err := l.resolveImportPath(a)
	if err != nil {
		return 0, err
	}
	if a.ParentID != 0 {
		id, err := l.st.AddAttachment(a.ParentID, path, false)
		if err != nil {
			return 0, err
		}
		l.applyAttachmentOptions(id, a)
		return id, nil
	}
	name := filepath.Base(path)
	if strings.TrimSpace(a.Title) != "" && filepath.Ext(a.Title) != "" {
		name = a.Title
	}
	libraryID := l.attachmentLibrary(a)
	key, err := l.newKey(libraryID)
	if err != nil {
		return 0, err
	}
	dst := l.st.StoragePath(key, name)
	sum, err := copyWithSum(path, dst)
	if err != nil {
		return 0, err
	}
	mtime := int64(0)
	if st, err := os.Stat(dst); err == nil {
		mtime = st.ModTime().UnixMilli()
	}
	contentType := a.ContentType
	if contentType == "" {
		contentType = l.ContentTypeFromFile(name)
	}
	data := map[string]any{
		"itemType":     "attachment",
		"title":        attachmentTitle(a, name),
		"linkMode":     "imported_file",
		"contentType":  contentType,
		"filename":     name,
		"md5":          sum,
		"mtime":        mtime,
		"dateAdded":    time.Now().UTC().Format("2006-01-02 15:04:05"),
		"dateModified": time.Now().UTC().Format("2006-01-02 15:04:05"),
		"creators":     []any{},
		"tags":         []any{},
		"relations":    map[string]any{},
	}
	keys := l.collectionKeys(a.Collections)
	if len(keys) > 0 {
		data["collections"] = keys
	}
	if err := l.st.PutObject(context.Background(), l.librarySync(libraryID), sync.TypeItem, &sync.Object{Key: key, Synced: false, Data: data}); err != nil {
		os.Remove(dst)
		return 0, err
	}
	id, err := l.st.ItemIDByKey(libraryID, key)
	if err != nil || id == 0 {
		return 0, errors.New("xpi: 附件创建失败")
	}
	return id, nil
}

func (l *StoreLibrary) LinkAttachment(a AttachmentImport) (int64, error) {
	if l == nil || l.st == nil {
		return 0, errNoLibrary
	}
	path, err := l.resolveImportPath(a)
	if err != nil {
		return 0, err
	}
	if a.ParentID != 0 {
		id, err := l.st.AddAttachment(a.ParentID, path, true)
		if err != nil {
			return 0, err
		}
		l.applyAttachmentOptions(id, a)
		return id, nil
	}
	name := filepath.Base(path)
	libraryID := l.attachmentLibrary(a)
	key, err := l.newKey(libraryID)
	if err != nil {
		return 0, err
	}
	contentType := a.ContentType
	if contentType == "" {
		contentType = l.ContentTypeFromFile(name)
	}
	data := map[string]any{
		"itemType":     "attachment",
		"title":        attachmentTitle(a, name),
		"linkMode":     "linked_file",
		"contentType":  contentType,
		"path":         path,
		"dateAdded":    time.Now().UTC().Format("2006-01-02 15:04:05"),
		"dateModified": time.Now().UTC().Format("2006-01-02 15:04:05"),
		"creators":     []any{},
		"tags":         []any{},
		"relations":    map[string]any{},
	}
	keys := l.collectionKeys(a.Collections)
	if len(keys) > 0 {
		data["collections"] = keys
	}
	if err := l.st.PutObject(context.Background(), l.librarySync(libraryID), sync.TypeItem, &sync.Object{Key: key, Synced: false, Data: data}); err != nil {
		return 0, err
	}
	id, err := l.st.ItemIDByKey(libraryID, key)
	if err != nil || id == 0 {
		return 0, errors.New("xpi: 附件创建失败")
	}
	return id, nil
}

func (l *StoreLibrary) LinkURL(a AttachmentImport) (int64, error) {
	if l == nil || l.st == nil {
		return 0, errNoLibrary
	}
	if a.URL == "" && a.Path == "" {
		return 0, errors.New("xpi: 缺少链接")
	}
	url := a.URL
	if url == "" {
		url = a.Path
	}
	libraryID := l.attachmentLibrary(a)
	key, err := l.newKey(libraryID)
	if err != nil {
		return 0, err
	}
	contentType := a.ContentType
	if contentType == "" {
		contentType = "text/html"
	}
	title := strings.TrimSpace(a.Title)
	if title == "" {
		title = url
	}
	now := time.Now().UTC().Format("2006-01-02 15:04:05")
	data := map[string]any{
		"itemType":     "attachment",
		"title":        title,
		"linkMode":     "linked_url",
		"contentType":  contentType,
		"url":          url,
		"path":         url,
		"dateAdded":    now,
		"dateModified": now,
		"creators":     []any{},
		"tags":         []any{},
		"relations":    map[string]any{},
	}
	if a.ParentID != 0 {
		if parentKey, err := l.st.ItemKey(a.ParentID); err == nil && parentKey != "" {
			data["parentItem"] = parentKey
		}
	}
	keys := l.collectionKeys(a.Collections)
	if len(keys) > 0 {
		data["collections"] = keys
	}
	if err := l.st.PutObject(context.Background(), l.librarySync(libraryID), sync.TypeItem, &sync.Object{Key: key, Synced: false, Data: data}); err != nil {
		return 0, err
	}
	id, err := l.st.ItemIDByKey(libraryID, key)
	if err != nil || id == 0 {
		return 0, errors.New("xpi: 附件创建失败")
	}
	return id, nil
}

func (l *StoreLibrary) collectionKeys(ids []int64) []any {
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		if _, key, err := l.st.CollectionRef(id); err == nil && key != "" {
			out = append(out, key)
		}
	}
	return out
}

func (l *StoreLibrary) applyAttachmentOptions(id int64, a AttachmentImport) {
	if strings.TrimSpace(a.Title) != "" {
		_ = l.st.SetField(id, "title", a.Title)
	}
	for _, collID := range a.Collections {
		_, _ = l.st.AddToCollection(collID, []int64{id})
	}
}

func (l *StoreLibrary) ConvertLinkedAttachment(id int64) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	_, _, err := l.st.ConvertLinkedAttachment(id)
	return err
}

func (l *StoreLibrary) AttachmentFilePath(id int64) (string, error) {
	if l == nil || l.st == nil {
		return "", nil
	}
	rec, ok := l.ItemRecord(id)
	if !ok || rec.ItemType != "attachment" {
		return "", nil
	}
	if rec.Attachment.LinkMode == "linked_url" || rec.Attachment.LinkMode == "embedded_image" {
		return "", nil
	}
	path, err := l.st.AttachmentStoragePath(id)
	if err != nil {
		return "", nil
	}
	return path, nil
}

func (l *StoreLibrary) AttachmentFileInfo(id int64) (FileInfo, error) {
	info := FileInfo{}
	path, err := l.AttachmentFilePath(id)
	if err != nil || path == "" {
		return info, nil
	}
	info.Path = path
	st, err := os.Stat(path)
	if err != nil {
		return info, nil
	}
	info.Exists = true
	info.Size = st.Size()
	info.MTime = st.ModTime().UnixMilli()
	if rec, ok := l.ItemRecord(id); ok {
		info.Hash = rec.Attachment.Hash
	}
	return info, nil
}

func (l *StoreLibrary) storageRoot() string {
	if l == nil || l.st == nil {
		return ""
	}
	return filepath.Dir(filepath.Dir(l.st.StoragePath("k", "f")))
}

func (l *StoreLibrary) StorageDir(libraryID int) string {
	return l.storageRoot()
}

func (l *StoreLibrary) StorageDirByKey(libraryID int, key string) string {
	root := l.storageRoot()
	if root == "" || key == "" {
		return root
	}
	return filepath.Join(root, key)
}

func (l *StoreLibrary) TotalFileSize() (int64, error) {
	root := l.storageRoot()
	if root == "" {
		return 0, nil
	}
	var total int64
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return total, err
	}
	return total, nil
}

func (l *StoreLibrary) FileBaseName(itemID int64, preferred string) string {
	rec, ok := l.ItemRecord(itemID)
	if !ok {
		return ""
	}
	base := sanitizeFileName(preferred)
	if base == "" && rec.ItemType == "attachment" {
		if rec.ParentID != 0 {
			if parent, ok := l.ItemRecord(rec.ParentID); ok {
				base = itemFileBaseName(parent)
			}
		}
		if base == "" {
			name := rec.Attachment.Filename
			base = strings.TrimSuffix(name, filepath.Ext(name))
		}
		if base == "" {
			base = rec.Fields["title"]
		}
	}
	if base == "" {
		base = itemFileBaseName(rec)
	}
	return sanitizeFileName(base)
}

func itemFileBaseName(rec *ItemRecord) string {
	title := rec.Fields["title"]
	if title == "" && rec.ItemType == "note" {
		title = notePlain(rec.Note)
	}
	author := ""
	if len(rec.Creators) > 0 {
		c := rec.Creators[0]
		author = c.LastName
		if author == "" {
			author = c.Name
		}
	}
	year := ""
	if date := rec.Fields["date"]; date != "" {
		rs := []rune(date)
		if len(rs) >= 4 {
			year = string(rs[:4])
		}
	}
	parts := make([]string, 0, 3)
	for _, p := range []string{author, year, title} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, strings.TrimSpace(p))
		}
	}
	out := strings.Join(parts, " - ")
	rs := []rune(out)
	if len(rs) > 100 {
		out = string(rs[:100])
	}
	return out
}

func notePlain(html string) string {
	text := html
	for {
		start := strings.Index(text, "<")
		if start < 0 {
			break
		}
		end := strings.Index(text[start:], ">")
		if end < 0 {
			text = text[:start]
			break
		}
		text = text[:start] + " " + text[start+end+1:]
	}
	return strings.Join(strings.Fields(text), " ")
}

func sanitizeFileName(name string) string {
	name = strings.TrimSpace(name)
	replacer := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "-", "?", "-", "\"", "'", "<", "-", ">", "-", "|", "-", "\n", " ", "\t", " ")
	name = replacer.Replace(name)
	name = strings.Join(strings.Fields(name), " ")
	rs := []rune(name)
	if len(rs) > 120 {
		name = string(rs[:120])
	}
	return name
}

func (l *StoreLibrary) ContentTypeFromFile(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".pdf":
		return "application/pdf"
	case ".epub":
		return "application/epub+zip"
	case ".html", ".htm":
		return "text/html"
	case ".txt":
		return "text/plain"
	case ".doc":
		return "application/msword"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	}
	if t := mime.TypeByExtension(ext); t != "" {
		if i := strings.IndexByte(t, ';'); i >= 0 {
			t = t[:i]
		}
		return t
	}
	return "application/octet-stream"
}

func copyWithSum(src, dst string) (string, error) {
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
		os.Remove(dst)
		return "", err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (l *StoreLibrary) annotationQuery(where string, args ...any) (*store.Rows, error) {
	return l.st.Query(`SELECT a.item, a.parent, a.type, a.author, a.text, a.comment, a.color, a.page, a.sort,
		a.position, a.external, i.key, i.library, i.deleted, i.parent_key
		FROM annotations a JOIN items i ON i.id=a.item WHERE `+where+` ORDER BY a.sort, a.item`, args...)
}

func (l *StoreLibrary) annotationFromRow(r *store.Rows) *AnnotationRecord {
	return &AnnotationRecord{
		ID:        r.Int("item"),
		Key:       r.Str("key"),
		LibraryID: int(r.Int("library")),
		ParentID:  r.Int("parent"),
		ParentKey: r.Str("parent_key"),
		Type:      itemdata.AnnotationTypeName(int(r.Int("type"))),
		Author:    r.Str("author"),
		Text:      r.Str("text"),
		Comment:   r.Str("comment"),
		Color:     r.Str("color"),
		Page:      r.Str("page"),
		Sort:      r.Str("sort"),
		Position:  r.Str("position"),
		External:  r.Int("external") != 0,
		Deleted:   r.Int("deleted") != 0,
	}
}

func (l *StoreLibrary) AnnotationRecord(id int64) (*AnnotationRecord, bool) {
	if l == nil || l.st == nil {
		return nil, false
	}
	r, err := l.annotationQuery("a.item=?", id)
	if err != nil || !r.Next() {
		return nil, false
	}
	rec := l.annotationFromRow(r)
	if !l.owns(rec.LibraryID) {
		return nil, false
	}
	return rec, true
}

func (l *StoreLibrary) AnnotationRecords(parentID int64, includeTrashed bool) ([]*AnnotationRecord, error) {
	if l == nil || l.st == nil {
		return nil, errNoLibrary
	}
	where := "a.parent=?"
	if !includeTrashed {
		where += " AND i.deleted=0"
	}
	r, err := l.annotationQuery(where, parentID)
	if err != nil {
		return nil, err
	}
	out := []*AnnotationRecord{}
	for r.Next() {
		rec := l.annotationFromRow(r)
		if !l.owns(rec.LibraryID) {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

func (l *StoreLibrary) SetAnnotationText(id int64, text, comment, color string) error {
	if l == nil || l.st == nil {
		return errNoLibrary
	}
	if !l.canWrite(id) {
		return fmt.Errorf("xpi: 批注 %d 不可写", id)
	}
	key, err := l.st.ItemKey(id)
	if err != nil {
		return err
	}
	ctx := context.Background()
	a, err := l.st.Annotation(ctx, key)
	if err != nil {
		return err
	}
	if r, err := l.st.Query(`SELECT modified FROM items WHERE id=?`, id); err == nil && r.Next() {
		a.Data.DateModified = r.Str("modified")
	}
	a.Data.AnnotationText = text
	a.Data.AnnotationComment = comment
	a.Data.AnnotationColor = color
	return l.st.SaveAnnotation(ctx, a)
}
