package store

import (
	"fmt"
	"strings"

	"gotero/internal/itemdata"
	"gotero/internal/sync"
	"gotero/internal/zschema"
)

func (s *Store) DuplicateItem(id int64, coll int64) (int64, error) {
	ref, err := s.itemRef(id)
	if err != nil {
		return 0, err
	}
	switch ref.typ {
	case "note", "attachment", "annotation":
		return 0, fmt.Errorf("store: cannot duplicate a %s", ref.typ)
	}
	if ref.parent != 0 {
		return 0, fmt.Errorf("store: cannot duplicate a child item")
	}
	if ref.deleted {
		return 0, fmt.Errorf("store: cannot duplicate a deleted item")
	}
	data, err := s.ItemData(id)
	if err != nil {
		return 0, err
	}
	key, err := s.uniqueKey(int(ref.lib.ID))
	if err != nil {
		return 0, err
	}
	cols := []any{}
	if coll > 0 {
		c, err := s.collRef(coll)
		if err != nil {
			return 0, err
		}
		cols = append(cols, c.key)
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		switch k {
		case "key", "version", "dateAdded", "dateModified", "collections":
			continue
		}
		out[k] = v
	}
	out["collections"] = cols
	now := nowSQL()
	out["dateAdded"] = now
	out["dateModified"] = now
	if err := s.PutObject(s.ctx, ref.lib, sync.TypeItem, &sync.Object{Key: key, Synced: false, Data: out}); err != nil {
		return 0, err
	}
	newID, err := s.itemID(ref.lib, key)
	if err != nil {
		return 0, err
	}
	if newID == 0 {
		return 0, fmt.Errorf("store: duplicate of item %d not found", id)
	}
	related, err := s.RelatedItems(newID)
	if err != nil {
		return 0, err
	}
	for _, other := range related {
		if err := s.AddRelated(newID, other); err != nil {
			return 0, err
		}
	}
	return newID, nil
}

func (s *Store) DuplicateAndConvert(id int64, coll int64) (int64, error) {
	ref, err := s.itemRef(id)
	if err != nil {
		return 0, err
	}
	if ref.typ != "book" && ref.typ != "bookSection" {
		return 0, fmt.Errorf("store: cannot convert a %s", ref.typ)
	}
	sc, err := zschema.Load()
	if err != nil {
		return 0, err
	}
	orig, err := s.ItemData(id)
	if err != nil {
		return 0, err
	}
	dup, err := s.DuplicateItem(id, coll)
	if err != nil {
		return 0, err
	}
	target := "book"
	if ref.typ == "book" {
		target = "bookSection"
	}
	err = s.EditItem(dup, func(d map[string]any) error {
		if target == "bookSection" {
			title := strings.TrimSpace(itemdata.String(d["title"]))
			delete(d, "title")
			delete(d, "shortTitle")
			sc.ChangeType(d, "bookSection")
			if title != "" {
				d["bookTitle"] = title
			}
			for _, c := range anyList(d["creators"]) {
				m, ok := c.(map[string]any)
				if !ok {
					continue
				}
				if role, _ := m["creatorType"].(string); role == "" || role == "author" {
					m["creatorType"] = "bookAuthor"
				}
			}
		} else {
			bookTitle := strings.TrimSpace(itemdata.String(d["bookTitle"]))
			delete(d, "bookTitle")
			delete(d, "shortTitle")
			delete(d, "title")
			sc.ChangeType(d, "book")
			if bookTitle != "" {
				d["title"] = bookTitle
			}
			creators := []any{}
			for _, c := range anyList(orig["creators"]) {
				m, ok := c.(map[string]any)
				if !ok {
					continue
				}
				role, _ := m["creatorType"].(string)
				if role == "" || role == "author" {
					continue
				}
				if role == "bookAuthor" {
					m["creatorType"] = "author"
				}
				creators = append(creators, m)
			}
			d["creators"] = creators
		}
		delete(d, "abstractNote")
		delete(d, "DOI")
		return nil
	})
	if err != nil {
		return 0, err
	}
	if target == "bookSection" {
		title := strings.TrimSpace(itemdata.String(orig["title"]))
		if related, err := s.RelatedItems(dup); err == nil {
			for _, other := range related {
				if other == id {
					continue
				}
				ref, err := s.itemRef(other)
				if err != nil || ref.typ != "bookSection" {
					continue
				}
				data, err := s.ItemData(other)
				if err != nil {
					continue
				}
				if strings.TrimSpace(itemdata.String(data["bookTitle"])) != title {
					continue
				}
				if err := s.RemoveRelated(dup, other); err != nil {
					return 0, err
				}
			}
		}
	}
	if err := s.AddRelated(dup, id); err != nil {
		return 0, err
	}
	return dup, nil
}
