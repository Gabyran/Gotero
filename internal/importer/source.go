package importer

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gotero/internal/store"
	"gotero/model"
)

func OpenSourceCopy(zoteroDir string) (*store.Store, func(), error) {
	tmp, err := os.MkdirTemp("", "gotero-src-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	for _, name := range []string{"zotero.sqlite", "zotero.sqlite-wal", "zotero.sqlite-shm"} {
		src := filepath.Join(zoteroDir, name)
		if _, err := os.Stat(src); err != nil {
			if name == "zotero.sqlite" {
				cleanup()
				return nil, nil, fmt.Errorf("zotero.sqlite not found in %s", zoteroDir)
			}
			continue
		}
		if err := copyFile(src, filepath.Join(tmp, name)); err != nil {
			cleanup()
			return nil, nil, err
		}
	}
	db, err := store.OpenRO(filepath.Join(tmp, "zotero.sqlite"))
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("open zotero copy: %w", err)
	}
	return db, func() { db.Close(); cleanup() }, nil
}

func read(zoteroDir string) (*srcData, error) {
	db, cleanup, err := OpenSourceCopy(zoteroDir)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	d := &srcData{
		tags:     map[int64][]string{},
		tagTypes: map[int64]map[string]int{},
		fields:   map[int64][]model.Field{},
		creators: map[int64][]model.Creator{},
		members:  map[int64][]int64{},
	}

	types := map[int64]string{}
	r, err := db.Query(`SELECT itemTypeID, typeName FROM itemTypesCombined`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		types[r.Int("itemTypeID")] = r.Str("typeName")
	}

	del := map[int64]time.Time{}
	r, err = db.Query(`SELECT itemID, dateDeleted FROM deletedItems`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		del[r.Int("itemID")], _ = parseTime(r.Str("dateDeleted"))
	}

	idx := map[int64]int{}
	r, err = db.Query(`SELECT itemID, itemTypeID, libraryID, key, version, synced, dateAdded, dateModified FROM items ORDER BY itemID`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		id := r.Int("itemID")
		added, _ := parseTime(r.Str("dateAdded"))
		modified, _ := parseTime(r.Str("dateModified"))
		it := model.Item{
			ID: id, Key: r.Str("key"), Library: int(r.Int("libraryID")), Type: types[r.Int("itemTypeID")],
			Version: int(r.Int("version")), Synced: int(r.Int("synced")), DateAdded: added, DateModified: modified,
		}
		if _, ok := del[id]; ok {
			it.Deleted = true
		}
		idx[id] = len(d.items)
		d.items = append(d.items, it)
	}

	r, err = db.Query(`SELECT d.itemID AS itemID, f.fieldName AS name, v.value AS value
		FROM itemData d JOIN fieldsCombined f ON f.fieldID=d.fieldID JOIN itemDataValues v ON v.valueID=d.valueID ORDER BY d.itemID`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		id := r.Int("itemID")
		d.fields[id] = append(d.fields[id], model.Field{Name: r.Str("name"), Value: r.Str("value")})
		if i, ok := idx[id]; ok {
			if r.Str("name") == "title" && d.items[i].Title == "" {
				d.items[i].Title = r.Str("value")
			}
		}
	}

	r, err = db.Query(`SELECT ic.itemID AS itemID, c.lastName AS last, c.firstName AS first, c.fieldMode AS mode, ct.creatorType AS role
		FROM itemCreators ic JOIN creators c ON c.creatorID=ic.creatorID JOIN creatorTypes ct ON ct.creatorTypeID=ic.creatorTypeID
		ORDER BY ic.itemID, ic.orderIndex`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		id := r.Int("itemID")
		c := model.Creator{First: r.Str("first"), Last: r.Str("last"), Mode: int(r.Int("mode")), Role: r.Str("role")}
		d.creators[id] = append(d.creators[id], c)
		if i, ok := idx[id]; ok {
			d.items[i].Creators = append(d.items[i].Creators, c)
		}
	}

	r, err = db.Query(`SELECT it.itemID AS itemID, t.name AS name, it.type AS type FROM itemTags it JOIN tags t ON t.tagID=it.tagID ORDER BY it.itemID`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		id := r.Int("itemID")
		d.tags[id] = append(d.tags[id], r.Str("name"))
		if typ := int(r.Int("type")); typ != 0 {
			if d.tagTypes[id] == nil {
				d.tagTypes[id] = map[string]int{}
			}
			d.tagTypes[id][r.Str("name")] = typ
		}
		if i, ok := idx[id]; ok {
			d.items[i].Tags = append(d.items[i].Tags, r.Str("name"))
		}
	}

	r, err = db.Query(`SELECT itemID, parentItemID, title, note FROM itemNotes`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		n := model.Note{ItemID: r.Int("itemID"), ParentID: r.Int("parentItemID"), Title: r.Str("title"), HTML: r.Str("note")}
		d.notes = append(d.notes, n)
		if i, ok := idx[n.ItemID]; ok {
			d.items[i].ParentID = n.ParentID
			if n.Title != "" {
				d.items[i].Title = n.Title
			}
		}
	}

	r, err = db.Query(`SELECT itemID, parentItemID, type, authorName, text, comment, color, pageLabel, sortIndex, position, isExternal FROM itemAnnotations`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		a := model.Annotation{
			ItemID: r.Int("itemID"), ParentID: r.Int("parentItemID"), Type: int(r.Int("type")),
			Author: r.Str("authorName"), Text: r.Str("text"), Comment: r.Str("comment"), Color: r.Str("color"),
			Page: r.Str("pageLabel"), Sort: r.Str("sortIndex"), Position: r.Str("position"), External: int(r.Int("isExternal")),
		}
		d.annotations = append(d.annotations, a)
		if i, ok := idx[a.ItemID]; ok {
			d.items[i].ParentID = a.ParentID
		}
	}

	r, err = db.Query(`SELECT itemID, parentItemID, linkMode, contentType, path, syncState, storageHash, storageModTime FROM itemAttachments`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		a := model.Attachment{
			ItemID: r.Int("itemID"), ParentID: r.Int("parentItemID"), LinkMode: int(r.Int("linkMode")),
			ContentType: r.Str("contentType"), Path: r.Str("path"), SyncState: int(r.Int("syncState")),
			Hash: r.Str("storageHash"), ModTime: r.Int("storageModTime"),
		}
		d.attachments = append(d.attachments, a)
		if i, ok := idx[a.ItemID]; ok {
			d.items[i].ParentID = a.ParentID
		}
	}

	d.lastProcessed = map[int64]int64{}
	if lr, lerr := db.Query(`SELECT itemID, lastProcessedModificationTime FROM itemAttachments`); lerr == nil {
		for lr.Next() {
			if v := lr.Int("lastProcessedModificationTime"); v > 0 {
				d.lastProcessed[lr.Int("itemID")] = v
			}
		}
	}

	r, err = db.Query(`SELECT collectionID, collectionName, parentCollectionID, libraryID, key, version, synced FROM collections ORDER BY collectionID`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		d.collections = append(d.collections, model.Collection{
			ID: r.Int("collectionID"), Key: r.Str("key"), Library: int(r.Int("libraryID")),
			Name: r.Str("collectionName"), ParentID: r.Int("parentCollectionID"),
			Version: int(r.Int("version")), Synced: int(r.Int("synced")),
		})
	}

	r, err = db.Query(`SELECT collectionID, itemID FROM collectionItems ORDER BY itemID`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		cid := r.Int("collectionID")
		d.members[cid] = append(d.members[cid], r.Int("itemID"))
	}
	for i := range d.collections {
		d.collections[i].Items = d.members[d.collections[i].ID]
	}

	r, err = db.Query(`SELECT r.itemID AS itemID, p.predicate AS predicate, r.object AS object
		FROM itemRelations r JOIN relationPredicates p ON p.predicateID=r.predicateID`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		d.relations = append(d.relations, model.Relation{ItemID: r.Int("itemID"), Predicate: r.Str("predicate"), Object: r.Str("object")})
	}

	r, err = db.Query(`SELECT savedSearchID, savedSearchName, libraryID, key, version, synced FROM savedSearches`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		d.saved = append(d.saved, model.SavedSearch{
			ID: r.Int("savedSearchID"), Key: r.Str("key"), Name: r.Str("savedSearchName"),
			Version: int(r.Int("version")), Synced: int(r.Int("synced")),
		})
	}
	r, err = db.Query(`SELECT savedSearchID, condition, operator, value FROM savedSearchConditions ORDER BY savedSearchID, searchConditionID`)
	if err != nil {
		return nil, err
	}
	byID := map[int64]int{}
	for i, s := range d.saved {
		byID[s.ID] = i
	}
	for r.Next() {
		if i, ok := byID[r.Int("savedSearchID")]; ok {
			d.saved[i].Cond = append(d.saved[i].Cond, model.SearchCondition{Condition: r.Str("condition"), Operator: r.Str("operator"), Value: r.Str("value")})
		}
	}

	r, err = db.Query(`SELECT libraryID, type, version FROM libraries`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		d.libraries = append(d.libraries, model.Library{ID: r.Int("libraryID"), Type: r.Str("type"), Version: int(r.Int("version"))})
	}

	r, err = db.Query(`SELECT setting, libraryID, value, version, synced FROM syncedSettings`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		var v any
		if json.Unmarshal([]byte(r.Str("value")), &v) != nil {
			continue
		}
		d.settings = append(d.settings, syncedSetting{Library: int(r.Int("libraryID")), Key: r.Str("setting"), Value: v,
			Version: int(r.Int("version")), Synced: r.Int("synced") != 0})
	}

	r, err = db.Query(`SELECT d.itemID AS itemID, i.key AS key, d.dateDeleted AS dateDeleted FROM deletedItems d JOIN items i ON i.itemID=d.itemID`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		t, _ := parseTime(r.Str("dateDeleted"))
		d.deleted = append(d.deleted, model.Deleted{ObjectType: "item", ID: r.Int("itemID"), Key: r.Str("key"), Date: t})
	}
	d.aiConvs = readLLMConversations(db)

	return d, nil
}

func parseTime(s string) (time.Time, error) {
	return time.Parse("2006-01-02 15:04:05", s)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func StripHTML(s string) string { return model.StripHTML(s) }
