package store

import (
	"fmt"
	"strings"
)

func (s *Store) MergeTag(from, into string) error {
	from, into = strings.TrimSpace(from), strings.TrimSpace(into)
	if into == "" {
		return fmt.Errorf("要合并到的标签不能为空")
	}
	if from == into {
		return nil
	}
	ids, err := s.itemsWithTag(`name IN (?,?)`, from, into)
	if err != nil {
		return err
	}
	if _, err := s.rewriteItemTags(ids, func(tags []any) ([]any, bool) {
		hasInto, typ := false, 0
		for _, t := range tags {
			switch tagEntryName(t) {
			case from:
				typ = tagEntryType(t)
			case into:
				hasInto = true
			}
		}
		out := make([]any, 0, len(tags))
		done := false
		for _, t := range tags {
			if tagEntryName(t) != from {
				out = append(out, t)
				continue
			}
			if hasInto || done {
				continue
			}
			done = true
			m := map[string]any{"tag": into}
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
		case from:
			idx = i
		case into:
			dup = i
		}
	}
	if idx < 0 {
		return nil
	}
	if dup >= 0 {
		colors = append(colors[:idx], colors[idx+1:]...)
	} else {
		colors[idx].Name = into
	}
	return s.SetTagColors(colors)
}

func (s *Store) MergeTagAll(from, into string) (int, error) {
	ids, err := s.itemsWithTag(`name=?`, strings.TrimSpace(from))
	if err != nil {
		return 0, err
	}
	return len(ids), s.MergeTag(from, into)
}
