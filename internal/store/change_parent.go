package store

import (
	"encoding/json"
	"fmt"
	"slices"

	"gotero/internal/connector"
	"gotero/internal/sync"
)

type parentMove struct {
	id      int64
	libID   int
	key     string
	typ     string
	version int
	parent  int64
	data    connector.ItemData
}

func (s *Store) ChangeParentItem(childIDs []int64, parentID int64) error {
	if len(childIDs) == 0 {
		return fmt.Errorf("没有要移动的条目")
	}
	parentKey, parentLib := "", 0
	if parentID != 0 {
		ref, err := s.itemRef(parentID)
		if err != nil {
			return err
		}
		switch ref.typ {
		case "attachment", "note", "annotation":
			return fmt.Errorf("只能选择普通条目作为上级条目")
		}
		parentKey, parentLib = ref.key, int(ref.lib.ID)
	}
	moves := make([]parentMove, 0, len(childIDs))
	for _, id := range childIDs {
		ref, err := s.itemRef(id)
		if err != nil {
			return err
		}
		if ref.typ != "attachment" && ref.typ != "note" {
			return fmt.Errorf("只能更改附件和笔记的上级条目")
		}
		if id == parentID {
			return fmt.Errorf("不能把条目设为自己的上级条目")
		}
		if parentID != 0 && int(ref.lib.ID) != parentLib {
			return fmt.Errorf("上级条目必须在同一个文库中")
		}
		libID, key, err := s.ItemLibrary(id)
		if err != nil {
			return err
		}
		it, err := s.Item(s.ctx, libID, key)
		if err != nil {
			return err
		}
		if parentID == 0 && ref.parent != 0 && !standaloneable(it.Data.LinkMode, it.Data.ContentType) {
			return fmt.Errorf("快照和网页链接附件不能转为独立条目")
		}
		data := it.Data.Clone()
		if parentID != 0 {
			data.ParentItem = parentKey
			data.Collections = nil
		} else {
			data.ParentItem = ""
			if ref.parent != 0 {
				if libID, key, err := s.ItemLibrary(ref.parent); err == nil {
					if p, err := s.Item(s.ctx, libID, key); err == nil {
						for _, c := range p.Data.Collections {
							if !slices.Contains(data.Collections, c) {
								data.Collections = append(data.Collections, c)
							}
						}
					}
				}
			}
		}
		moves = append(moves, parentMove{id: id, libID: libID, key: key, typ: ref.typ,
			version: it.Version, parent: ref.parent, data: data})
	}
	var stmts []Stmt
	for _, mv := range moves {
		part, err := s.changeParentStmts(mv, parentID)
		if err != nil {
			return err
		}
		stmts = append(stmts, part...)
	}
	if err := s.Batch(stmts); err != nil {
		return err
	}
	for _, mv := range moves {
		if err := s.rebuildSearch(mv.id); err != nil {
			return err
		}
		if mv.parent != 0 {
			if err := s.rebuildSearch(mv.parent); err != nil {
				return err
			}
		}
	}
	if parentID != 0 {
		if err := s.rebuildSearch(parentID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) changeParentStmts(mv parentMove, parentID int64) ([]Stmt, error) {
	typ, err := s.libraryType(mv.libID)
	if err != nil {
		return nil, err
	}
	lib := syncLibrary(mv.libID, typ)
	mv.data.Version = mv.version + 1
	mv.data.DateModified = nowSQL()
	raw, err := json.Marshal(mv.data)
	if err != nil {
		return nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	if _, ok := obj["key"]; !ok {
		obj["key"] = mv.key
	}
	obj["version"] = mv.data.Version
	blob, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	stmts := []Stmt{
		{SQL: `INSERT INTO sync_object(lib, type, key, version, synced, json) VALUES(?,?,?,?,?,?)
			ON CONFLICT(lib, type, key) DO UPDATE SET version=excluded.version, synced=excluded.synced, json=excluded.json`,
			Args: []any{libKey(lib), string(sync.TypeItem), mv.key, mv.data.Version, 0, string(blob)}},
		{SQL: `UPDATE items SET parent=?, parent_key=?, version=?, synced=0, modified=?, listable=? WHERE id=?`,
			Args: []any{parentID, mv.data.ParentItem, mv.data.Version, mv.data.DateModified,
				boolInt(listableType(mv.typ, mv.data.ParentItem)), mv.id}},
	}
	switch mv.typ {
	case "note":
		stmts = append(stmts, Stmt{SQL: `UPDATE notes SET parent=? WHERE item=?`, Args: []any{parentID, mv.id}})
	case "attachment":
		stmts = append(stmts, Stmt{SQL: `UPDATE attachments SET parent=? WHERE item=?`, Args: []any{parentID, mv.id}})
	}
	stmts = append(stmts, Stmt{SQL: `DELETE FROM collection_items WHERE item=?`, Args: []any{mv.id}})
	for _, key := range mv.data.Collections {
		cid, err := s.collectionID(lib, key)
		if err != nil {
			return nil, err
		}
		if cid != 0 {
			stmts = append(stmts, Stmt{SQL: `INSERT OR REPLACE INTO collection_items(coll, item, ord) VALUES(?,?,0)`, Args: []any{cid, mv.id}})
		}
	}
	return stmts, nil
}

func standaloneable(linkMode, contentType string) bool {
	if linkMode != "imported_url" && linkMode != "linked_url" {
		return true
	}
	return contentType == "application/pdf" || contentType == "application/epub+zip" || contentType == "application/caj"
}

func (s *Store) ChildCanBeStandalone(id int64) bool {
	r, err := s.Query(`SELECT i.type AS typ, ifnull(a.link_mode,'') AS lm, ifnull(a.content_type,'') AS ct
		FROM items i LEFT JOIN attachments a ON a.item=i.id WHERE i.id=?`, id)
	if err != nil {
		return true
	}
	if !r.Next() || r.Str("typ") != "attachment" {
		return true
	}
	return standaloneable(r.Str("lm"), r.Str("ct"))
}
