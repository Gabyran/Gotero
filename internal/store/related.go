package store

import (
	"fmt"
	"strings"
	"time"
)

const (
	relationRelated = "dc:relation"
	relationSameAs  = "owl:sameAs"
	zoteroURIBase   = "http://zotero.org/users/"
	localUserKey    = "local_user_key"
)

func (s *Store) ItemURIPrefix() (string, error) {
	r, err := s.Query(`SELECT object FROM relations WHERE predicate IN (?, ?) ORDER BY object`, relationRelated, relationSameAs)
	if err != nil {
		return "", err
	}
	for r.Next() {
		if p := userURIPrefix(r.Str("object")); p != "" {
			return p, nil
		}
	}
	key := ""
	r, err = s.Query(`SELECT v FROM meta WHERE k=?`, localUserKey)
	if err != nil {
		return "", err
	}
	if r.Next() {
		key = r.Str("v")
	}
	if key == "" {
		if key, err = randomKey(); err != nil {
			return "", err
		}
		if err := s.Exec(`INSERT OR REPLACE INTO meta(k, v) VALUES(?, ?)`, localUserKey, key); err != nil {
			return "", err
		}
	}
	return zoteroURIBase + "local/" + key + "/", nil
}

func userURIPrefix(uri string) string {
	if !strings.HasPrefix(uri, zoteroURIBase) {
		return ""
	}
	rest := uri[len(zoteroURIBase):]
	i := strings.Index(rest, "/")
	if i <= 0 {
		return ""
	}
	id := rest[:i]
	if id == "local" {
		key := rest[i+1:]
		j := strings.Index(key, "/")
		if j <= 0 || key[:j] == "items" {
			return ""
		}
		return zoteroURIBase + "local/" + key[:j] + "/"
	}
	for _, ch := range id {
		if ch < '0' || ch > '9' {
			return ""
		}
	}
	return zoteroURIBase + id + "/"
}

func itemURIKey(uri string) string {
	i := strings.LastIndex(uri, "/items/")
	if i < 0 {
		return ""
	}
	return strings.TrimSuffix(uri[i+len("/items/"):], "/")
}

func (s *Store) RelatedItems(id int64) ([]int64, error) {
	ref, err := s.itemRef(id)
	if err != nil {
		return nil, err
	}
	objects, err := s.relatedObjects(id)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, uri := range objects {
		key := itemURIKey(uri)
		if key == "" {
			continue
		}
		r, err := s.Query(`SELECT id FROM items WHERE library=? AND key=? AND deleted=0`, int(ref.lib.ID), key)
		if err != nil {
			return nil, err
		}
		if r.Next() {
			out = append(out, r.Int("id"))
		}
	}
	return out, nil
}

func (s *Store) relatedObjects(id int64) ([]string, error) {
	r, err := s.Query(`SELECT object FROM relations WHERE item=? AND predicate=? ORDER BY object`, id, relationRelated)
	if err != nil {
		return nil, err
	}
	var out []string
	for r.Next() {
		out = append(out, r.Str("object"))
	}
	return out, nil
}

func relatedKeyOf(objects []string, key string) bool {
	for _, uri := range objects {
		if itemURIKey(uri) == key {
			return true
		}
	}
	return false
}

func (s *Store) AddRelated(a, b int64) error {
	if a == b {
		return fmt.Errorf("store: cannot relate item %d to itself", a)
	}
	ra, err := s.itemRef(a)
	if err != nil {
		return err
	}
	rb, err := s.itemRef(b)
	if err != nil {
		return err
	}
	if ra.deleted || rb.deleted {
		return fmt.Errorf("store: cannot relate a deleted item")
	}
	prefix, err := s.ItemURIPrefix()
	if err != nil {
		return err
	}
	if err := s.addRelatedRow(a, rb.key, prefix+"items/"+rb.key); err != nil {
		return err
	}
	return s.addRelatedRow(b, ra.key, prefix+"items/"+ra.key)
}

func (s *Store) addRelatedRow(id int64, key, uri string) error {
	objects, err := s.relatedObjects(id)
	if err != nil {
		return err
	}
	if relatedKeyOf(objects, key) {
		return nil
	}
	if err := s.Exec(`INSERT OR IGNORE INTO relations(item, predicate, object) VALUES(?,?,?)`, id, relationRelated, uri); err != nil {
		return err
	}
	return s.markRelated(id)
}

func (s *Store) RemoveRelated(a, b int64) error {
	ra, err := s.itemRef(a)
	if err != nil {
		return err
	}
	rb, err := s.itemRef(b)
	if err != nil {
		return err
	}
	if err := s.removeRelatedRow(a, rb.key); err != nil {
		return err
	}
	return s.removeRelatedRow(b, ra.key)
}

func (s *Store) removeRelatedRow(id int64, key string) error {
	objects, err := s.relatedObjects(id)
	if err != nil {
		return err
	}
	var drop []string
	for _, uri := range objects {
		if itemURIKey(uri) == key {
			drop = append(drop, uri)
		}
	}
	if len(drop) == 0 {
		return nil
	}
	for _, uri := range drop {
		if err := s.Exec(`DELETE FROM relations WHERE item=? AND predicate=? AND object=?`, id, relationRelated, uri); err != nil {
			return err
		}
	}
	return s.markRelated(id)
}

func (s *Store) markRelated(id int64) error {
	objects, err := s.relatedObjects(id)
	if err != nil {
		return err
	}
	return s.patchItem(id, func(d map[string]any) {
		rel := map[string]any{}
		switch m := d["relations"].(type) {
		case map[string]any:
			for k, v := range m {
				if k != relationRelated {
					rel[k] = v
				}
			}
		case map[string]string:
			for k, v := range m {
				if k != relationRelated {
					rel[k] = []any{v}
				}
			}
		}
		if len(objects) > 0 {
			list := make([]any, 0, len(objects))
			for _, uri := range objects {
				list = append(list, uri)
			}
			rel[relationRelated] = list
		}
		d["relations"] = rel
		d["dateModified"] = time.Now().UTC().Format("2006-01-02T15:04:05Z")
	})
}
