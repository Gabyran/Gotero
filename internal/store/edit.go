package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gotero/internal/cite"
	"gotero/internal/itemdata"
	"gotero/internal/sync"
	"gotero/internal/zschema"
	"gotero/model"
)

func (s *Store) ItemData(id int64) (map[string]any, error) {
	lib, key, err := s.itemLibKey(id)
	if err != nil {
		return nil, err
	}
	obj, ok, err := s.GetObject(s.ctx, lib, sync.TypeItem, key)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("item %d not found", id)
	}
	data, err := cloneData(obj.Data)
	if err != nil {
		return nil, err
	}
	if local, ok, err := s.localObject(lib, sync.TypeItem, key); err == nil && ok {
		for _, k := range []string{"collections", "deleted"} {
			if v, ok := local.Data[k]; ok {
				data[k] = v
			} else {
				delete(data, k)
			}
		}
		data["tags"] = mergeTags(data["tags"], local.Data["tags"])
	}
	if sc, err := zschema.Load(); err == nil {
		typ, _ := data["itemType"].(string)
		for _, f := range sc.Fields(typ) {
			if sc.BaseField(typ, f) != "date" {
				continue
			}
			if v, ok := data[f].(string); ok {
				data[f] = cite.MultipartToStr(v)
			}
		}
	}
	return data, nil
}

func (s *Store) EditItem(id int64, fn func(data map[string]any) error) error {
	lib, key, err := s.itemLibKey(id)
	if err != nil {
		return err
	}
	obj, _, err := s.GetObject(s.ctx, lib, sync.TypeItem, key)
	if err != nil {
		return err
	}
	data, err := s.ItemData(id)
	if err != nil {
		return err
	}
	if err := fn(data); err != nil {
		return err
	}
	data["dateModified"] = time.Now().UTC().Format("2006-01-02T15:04:05Z")
	return s.PutObject(s.ctx, lib, sync.TypeItem, &sync.Object{Key: key, Version: obj.Version, Synced: false, Data: data})
}

func (s *Store) SetField(id int64, name, value string) error {
	return s.EditItem(id, func(d map[string]any) error {
		d[name] = value
		return nil
	})
}

func (s *Store) SetCreators(id int64, cs []model.Creator) error {
	return s.EditItem(id, func(d map[string]any) error {
		list := make([]any, 0, len(cs))
		for _, c := range cs {
			if strings.TrimSpace(c.First) == "" && strings.TrimSpace(c.Last) == "" {
				continue
			}
			role := c.Role
			if role == "" {
				role = "author"
			}
			m := map[string]any{"creatorType": role}
			if c.Mode == 1 {
				m["name"] = c.Last
			} else {
				m["firstName"] = c.First
				m["lastName"] = c.Last
			}
			list = append(list, m)
		}
		d["creators"] = list
		return nil
	})
}

func (s *Store) SetTags(id int64, tags []string) error {
	return s.EditItem(id, func(d map[string]any) error {
		types := map[string]any{}
		for _, t := range anyList(d["tags"]) {
			if m, ok := t.(map[string]any); ok {
				if v, ok := m["type"]; ok {
					types[itemdata.String(m["tag"])] = v
				}
			}
		}
		out := make([]any, 0, len(tags))
		seen := map[string]bool{}
		for _, t := range tags {
			t = strings.TrimSpace(t)
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			m := map[string]any{"tag": t}
			if v, ok := types[t]; ok {
				m["type"] = v
			}
			out = append(out, m)
		}
		d["tags"] = out
		return nil
	})
}

func (s *Store) TypeChangeLoss(id int64, typ string) ([]string, error) {
	sc, err := zschema.Load()
	if err != nil {
		return nil, err
	}
	data, err := s.ItemData(id)
	if err != nil {
		return nil, err
	}
	return sc.TypeChangeLoss(data, typ), nil
}

func (s *Store) SetItemType(id int64, typ string) error {
	sc, err := zschema.Load()
	if err != nil {
		return err
	}
	if sc.Type(typ) == nil {
		return fmt.Errorf("unknown item type %q", typ)
	}
	return s.EditItem(id, func(d map[string]any) error {
		sc.ChangeType(d, typ)
		return nil
	})
}

func (s *Store) ItemTimes(id int64) (added, modified string, err error) {
	r, err := s.Query(`SELECT added, modified FROM items WHERE id=?`, id)
	if err != nil {
		return "", "", err
	}
	if !r.Next() {
		return "", "", fmt.Errorf("item %d not found", id)
	}
	return r.Str("added"), r.Str("modified"), nil
}

func (s *Store) ItemRow(id int64) (Row, error) {
	r, err := s.Query(`SELECT id, type, title, creators_sort, date FROM items WHERE id=?`, id)
	if err != nil {
		return Row{}, err
	}
	if !r.Next() {
		return Row{}, fmt.Errorf("item %d not found", id)
	}
	return Row{ID: r.Int("id"), Type: r.Str("type"), Title: r.Str("title"), Creators: r.Str("creators_sort"), Date: r.Str("date")}, nil
}

func mergeTags(stored, local any) []any {
	types := map[string]any{}
	for _, t := range anyList(stored) {
		if m, ok := t.(map[string]any); ok {
			if v, ok := m["type"]; ok {
				types[itemdata.String(m["tag"])] = v
			}
		}
	}
	out := []any{}
	for _, t := range anyList(local) {
		m, ok := t.(map[string]any)
		if !ok {
			continue
		}
		name := itemdata.String(m["tag"])
		n := map[string]any{"tag": name}
		if v, ok := types[name]; ok {
			n["type"] = v
		}
		out = append(out, n)
	}
	return out
}

func cloneData(in map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func itemTitle(rec itemdata.Record) string {
	if rec.Title != "" {
		return rec.Title
	}
	sc, err := zschema.Load()
	if err != nil {
		return ""
	}
	if f := sc.FieldForBase(rec.Type, "title"); f != "" {
		return fieldValue(rec.Fields, f)
	}
	return ""
}

func itemSortDate(rec itemdata.Record) string {
	v := fieldValue(rec.Fields, "date")
	if v == "" {
		if sc, err := zschema.Load(); err == nil {
			if f := sc.FieldForBase(rec.Type, "date"); f != "" {
				v = fieldValue(rec.Fields, f)
			}
		}
	}
	return cite.StrToMultipart(v)
}
