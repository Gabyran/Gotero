package store

import (
	"context"
	"fmt"
	"strings"

	"gotero/internal/itemdata"
	"gotero/internal/sync"
)

const MaxColoredTags = 9

var TagColorPalette = []string{"#FF6666", "#FF8C19", "#999999", "#5FB236", "#009980", "#2EA8E5", "#576DD9", "#A28AE5", "#A6507B"}

func tagEntryName(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		return itemdata.String(x["tag"])
	}
	return ""
}

func tagEntryType(v any) int {
	if m, ok := v.(map[string]any); ok {
		return itemdata.Int(m["type"])
	}
	return 0
}

func (s *Store) itemsWithTag(where string, args ...any) ([]int64, error) {
	r, err := s.Query(`SELECT DISTINCT item FROM tags WHERE `+where+` ORDER BY item`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, r.Len())
	for r.Next() {
		out = append(out, r.Int("item"))
	}
	return out, nil
}

func (s *Store) rewriteItemTags(ids []int64, fn func(tags []any) ([]any, bool)) (int, error) {
	ctx := context.Background()
	n := 0
	for _, id := range ids {
		lib, key, err := s.itemLibKey(id)
		if err != nil {
			return n, err
		}
		obj, ok, err := s.GetObject(ctx, lib, sync.TypeItem, key)
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		tags, changed := fn(listOf(obj.Data["tags"]))
		if !changed {
			continue
		}
		if tags == nil {
			tags = []any{}
		}
		data := obj.Data
		data["tags"] = tags
		data["dateModified"] = nowSQL()
		if err := s.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: obj.Key, Version: obj.Version, Synced: false, Data: data}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (s *Store) RenameTag(oldName, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return fmt.Errorf("标签名称不能为空")
	}
	if newName == oldName {
		return nil
	}
	ids, err := s.itemsWithTag(`name=?`, oldName)
	if err != nil {
		return err
	}
	if _, err := s.rewriteItemTags(ids, func(tags []any) ([]any, bool) {
		typ, found, has := 0, false, false
		for _, t := range tags {
			switch tagEntryName(t) {
			case oldName:
				typ, found = tagEntryType(t), true
			case newName:
				has = true
			}
		}
		if !found {
			return tags, false
		}
		out := make([]any, 0, len(tags))
		for _, t := range tags {
			if tagEntryName(t) != oldName {
				out = append(out, t)
				continue
			}
			if has {
				continue
			}
			m := map[string]any{"tag": newName}
			if typ != 0 {
				m["type"] = typ
			}
			out = append(out, m)
		}
		return out, true
	}); err != nil {
		return err
	}
	colors, err := s.TagColors()
	if err != nil {
		return err
	}
	idx, dup := -1, -1
	for i, c := range colors {
		switch c.Name {
		case oldName:
			idx = i
		case newName:
			dup = i
		}
	}
	if idx < 0 {
		return nil
	}
	if dup >= 0 {
		colors = append(colors[:idx], colors[idx+1:]...)
	} else {
		colors[idx].Name = newName
	}
	return s.SetTagColors(colors)
}

func (s *Store) DeleteTags(names []string) error {
	if len(names) == 0 {
		return nil
	}
	drop := map[string]bool{}
	var args []any
	for _, n := range names {
		drop[n] = true
		args = append(args, n)
	}
	ids, err := s.itemsWithTag(`name IN (`+strings.TrimSuffix(strings.Repeat("?,", len(names)), ",")+`)`, args...)
	if err != nil {
		return err
	}
	if _, err := s.rewriteItemTags(ids, func(tags []any) ([]any, bool) {
		out := make([]any, 0, len(tags))
		for _, t := range tags {
			if !drop[tagEntryName(t)] {
				out = append(out, t)
			}
		}
		return out, len(out) != len(tags)
	}); err != nil {
		return err
	}
	return s.dropTagColors(drop)
}

func (s *Store) dropTagColors(names map[string]bool) error {
	colors, err := s.TagColors()
	if err != nil {
		return err
	}
	var keep []TagColor
	for _, c := range colors {
		if !names[c.Name] {
			keep = append(keep, c)
		}
	}
	if len(keep) == len(colors) {
		return nil
	}
	return s.SetTagColors(keep)
}

func (s *Store) AutomaticTags() ([]string, error) {
	r, err := s.Query(`SELECT DISTINCT name FROM tags WHERE type=1 ORDER BY name`)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, r.Len())
	for r.Next() {
		out = append(out, r.Str("name"))
	}
	return out, nil
}

func (s *Store) DeleteAutomaticTags() (int, error) {
	names, err := s.AutomaticTags()
	if err != nil || len(names) == 0 {
		return 0, err
	}
	ids, err := s.itemsWithTag(`type=1`)
	if err != nil {
		return 0, err
	}
	if _, err := s.rewriteItemTags(ids, func(tags []any) ([]any, bool) {
		out := make([]any, 0, len(tags))
		for _, t := range tags {
			if tagEntryType(t) != 1 {
				out = append(out, t)
			}
		}
		return out, len(out) != len(tags)
	}); err != nil {
		return 0, err
	}
	gone := map[string]bool{}
	for _, n := range names {
		gone[n] = true
	}
	r, err := s.Query(`SELECT DISTINCT name FROM tags`)
	if err != nil {
		return 0, err
	}
	for r.Next() {
		delete(gone, r.Str("name"))
	}
	return len(names), s.dropTagColors(gone)
}

func (s *Store) SetTagColor(name, color string, pos int) error {
	colors, err := s.TagColors()
	if err != nil {
		return err
	}
	var rest []TagColor
	for _, c := range colors {
		if c.Name != name {
			rest = append(rest, c)
		}
	}
	if len(rest) >= MaxColoredTags {
		return fmt.Errorf("每个库只允许为%d个标签标记颜色", MaxColoredTags)
	}
	pos = min(max(pos, 0), len(rest))
	out := append(append(append([]TagColor{}, rest[:pos]...), TagColor{Name: name, Color: color}), rest[pos:]...)
	return s.SetTagColors(out)
}

func (s *Store) RemoveTagColor(name string) error {
	return s.dropTagColors(map[string]bool{name: true})
}
