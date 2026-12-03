package store

import (
	"context"
	"fmt"

	"gotero/internal/itemdata"
	"gotero/internal/sync"
)

type ItemTag struct {
	Item int64
	Name string
	Type int
}

type TagColor struct {
	Name  string
	Color string
}

func (s *Store) ItemTags() ([]ItemTag, error) {
	r, err := s.Query(`SELECT t.item AS item, t.name AS name, t.type AS type FROM tags t JOIN items i ON i.id=t.item WHERE i.type<>'annotation'`)
	if err != nil {
		return nil, err
	}
	out := make([]ItemTag, 0, r.Len())
	for r.Next() {
		out = append(out, ItemTag{Item: r.Int("item"), Name: r.Str("name"), Type: int(r.Int("type"))})
	}
	return out, nil
}

func (s *Store) TagColors() ([]TagColor, error) {
	set, ok, err := s.GetSetting(context.Background(), s.userLibrary(), "tagColors")
	if err != nil || !ok {
		return nil, err
	}
	list, _ := set.Value.([]any)
	out := make([]TagColor, 0, len(list))
	for _, v := range list {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		name, color := itemdata.String(m["name"]), itemdata.String(m["color"])
		if name != "" && color != "" {
			out = append(out, TagColor{Name: name, Color: color})
		}
	}
	return out, nil
}

func (s *Store) SetTagColors(colors []TagColor) error {
	ctx := context.Background()
	lib := s.userLibrary()
	cur, _, err := s.GetSetting(ctx, lib, "tagColors")
	if err != nil {
		return err
	}
	list := make([]any, 0, len(colors))
	for _, c := range colors {
		list = append(list, map[string]any{"name": c.Name, "color": c.Color})
	}
	return s.PutSetting(ctx, lib, "tagColors", sync.Setting{Value: list, Version: cur.Version, Synced: false})
}

func (s *Store) itemLibKey(id int64) (sync.Library, string, error) {
	r, err := s.Query(`SELECT i.key AS key, i.library AS lib, ifnull(l.type,'user') AS type FROM items i LEFT JOIN libraries l ON l.id=i.library WHERE i.id=?`, id)
	if err != nil {
		return sync.Library{}, "", err
	}
	if !r.Next() {
		return sync.Library{}, "", fmt.Errorf("item %d not found", id)
	}
	return syncLibrary(int(r.Int("lib")), r.Str("type")), r.Str("key"), nil
}

func (s *Store) ToggleTag(ids []int64, tag string) (bool, error) {
	ctx := context.Background()
	type target struct {
		lib sync.Library
		obj *sync.Object
		has bool
	}
	var targets []target
	all := true
	for _, id := range ids {
		lib, key, err := s.itemLibKey(id)
		if err != nil {
			return false, err
		}
		obj, ok, err := s.GetObject(ctx, lib, sync.TypeItem, key)
		if err != nil {
			return false, err
		}
		if !ok {
			continue
		}
		rec := itemdata.Parse(obj.Data)
		has := false
		for _, t := range rec.Tags {
			if t == tag {
				has = true
			}
		}
		all = all && has
		targets = append(targets, target{lib: lib, obj: obj, has: has})
	}
	if len(targets) == 0 {
		return false, nil
	}
	add := !all
	for _, t := range targets {
		if t.has == add {
			continue
		}
		var tags []any
		for _, v := range listOf(t.obj.Data["tags"]) {
			name := ""
			switch x := v.(type) {
			case string:
				name = x
			case map[string]any:
				name = itemdata.String(x["tag"])
			}
			if name == tag {
				continue
			}
			tags = append(tags, v)
		}
		if add {
			tags = append(tags, map[string]any{"tag": tag})
		}
		data := t.obj.Data
		data["tags"] = tags
		data["dateModified"] = nowSQL()
		if err := s.PutObject(ctx, t.lib, sync.TypeItem, &sync.Object{Key: t.obj.Key, Version: t.obj.Version, Synced: false, Data: data}); err != nil {
			return false, err
		}
	}
	return add, nil
}

func listOf(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

func (s *Store) ImportSetting(library int, key string, value any, version int, synced bool) error {
	typ, err := s.libraryType(library)
	if err != nil {
		return err
	}
	return s.PutSetting(context.Background(), syncLibrary(library, typ), key, sync.Setting{Value: value, Version: version, Synced: synced})
}
