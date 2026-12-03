package store

import (
	"context"
	"fmt"
	"strings"

	"gotero/internal/sync"
)

type SavedSearch struct {
	ID         int64
	Key        string
	Library    int
	Name       string
	Conditions []Condition
}

func (s *Store) SavedSearches() ([]SavedSearch, error) {
	r, err := s.Query(`SELECT id, key, library, name FROM saved_searches ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	out := make([]SavedSearch, 0, r.Len())
	for r.Next() {
		out = append(out, SavedSearch{ID: r.Int("id"), Key: r.Str("key"), Library: int(r.Int("library")), Name: r.Str("name")})
	}
	for i := range out {
		if out[i].Conditions, err = s.searchConditions(out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) searchConditions(id int64) ([]Condition, error) {
	r, err := s.Query(`SELECT condition, operator, value FROM saved_search_conditions WHERE search=? ORDER BY ord`, id)
	if err != nil {
		return nil, err
	}
	out := make([]Condition, 0, r.Len())
	for r.Next() {
		out = append(out, Condition{Condition: r.Str("condition"), Operator: r.Str("operator"), Value: r.Str("value")})
	}
	return out, nil
}

func (s *Store) savedSearchWhere(where string, arg any) (*SavedSearch, error) {
	r, err := s.Query(`SELECT id, key, library, name FROM saved_searches WHERE `+where, arg)
	if err != nil {
		return nil, err
	}
	if !r.Next() {
		return nil, nil
	}
	ss := &SavedSearch{ID: r.Int("id"), Key: r.Str("key"), Library: int(r.Int("library")), Name: r.Str("name")}
	if ss.Conditions, err = s.searchConditions(ss.ID); err != nil {
		return nil, err
	}
	return ss, nil
}

func (s *Store) SavedSearchByKey(key string) (*SavedSearch, error) {
	return s.savedSearchWhere(`key=?`, key)
}

func (s *Store) SavedSearchByID(id int64) (*SavedSearch, error) {
	return s.savedSearchWhere(`id=?`, id)
}

func (s *Store) userLibrary() sync.Library {
	r, err := s.Query(`SELECT id, type FROM libraries ORDER BY id LIMIT 1`)
	if err == nil && r.Next() {
		return syncLibrary(int(r.Int("id")), r.Str("type"))
	}
	return sync.Library{Type: sync.UserLibrary, ID: 1}
}

func (s *Store) searchLibrary(key string) sync.Library {
	if ss, err := s.SavedSearchByKey(key); err == nil && ss != nil && ss.Library != 0 {
		typ, _ := s.libraryType(ss.Library)
		return syncLibrary(ss.Library, typ)
	}
	return s.userLibrary()
}

func (s *Store) SaveSearch(key, name string, conds []Condition) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("搜索名称不能为空")
	}
	ctx := context.Background()
	version := 0
	var lib sync.Library
	if key == "" {
		var err error
		if key, err = randomKey(); err != nil {
			return "", err
		}
		lib = s.userLibrary()
	} else {
		lib = s.searchLibrary(key)
		obj, ok, err := s.GetObject(ctx, lib, sync.TypeSearch, key)
		if err != nil {
			return "", err
		}
		if ok {
			version = obj.Version
		}
	}
	list := make([]any, 0, len(conds))
	for _, c := range conds {
		list = append(list, map[string]any{"condition": c.Condition, "operator": c.Operator, "value": c.Value})
	}
	data := map[string]any{"key": key, "name": name, "conditions": list}
	if err := s.PutObject(ctx, lib, sync.TypeSearch, &sync.Object{Key: key, Version: version, Synced: false, Data: data}); err != nil {
		return "", err
	}
	return key, nil
}

func (s *Store) RenameSearch(key, name string) error {
	ss, err := s.SavedSearchByKey(key)
	if err != nil {
		return err
	}
	if ss == nil {
		return fmt.Errorf("找不到保存的搜索 %s", key)
	}
	_, err = s.SaveSearch(key, name, ss.Conditions)
	return err
}

func (s *Store) DeleteSavedSearch(key string) error {
	ctx := context.Background()
	lib := s.searchLibrary(key)
	obj, ok, err := s.GetObject(ctx, lib, sync.TypeSearch, key)
	if err != nil {
		return err
	}
	if err := s.DeleteObject(ctx, lib, sync.TypeSearch, key); err != nil {
		return err
	}
	if ok && obj.Version > 0 {
		return s.AddDeleted(ctx, lib, sync.TypeSearch, key)
	}
	return nil
}

func (s *Store) RowsByIDs(ids []int64, sortBy string, desc bool) ([]Row, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	order := sortOrder(sortBy, desc)
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprint(id)
	}
	r, err := s.Query(`SELECT i.id, i.type, i.title, i.creators_sort, i.date, i.added, i.modified FROM items i WHERE i.listable=1 AND i.id IN (` +
		strings.Join(parts, ",") + `) ORDER BY ` + order)
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, r.Len())
	for r.Next() {
		out = append(out, rowOf(r))
	}
	return out, nil
}

func (s *Store) CollectionKeys() (map[int64]string, error) {
	r, err := s.Query(`SELECT id, key FROM collections`)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]string, r.Len())
	for r.Next() {
		out[r.Int("id")] = r.Str("key")
	}
	return out, nil
}
