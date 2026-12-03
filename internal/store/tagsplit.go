package store

import "strings"

func (s *Store) SplitTag(oldName string, names []string) error {
	old := strings.TrimSpace(oldName)
	if old == "" {
		return nil
	}
	keep := make([]string, 0, len(names))
	seen := map[string]bool{old: true}
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		keep = append(keep, n)
	}
	ids, err := s.itemsWithTag(`name=?`, old)
	if err != nil {
		return err
	}
	_, err = s.rewriteItemTags(ids, func(tags []any) ([]any, bool) {
		typ, found := 0, false
		have := map[string]bool{}
		for _, t := range tags {
			if tagEntryName(t) == old {
				typ, found = tagEntryType(t), true
				continue
			}
			have[tagEntryName(t)] = true
		}
		if !found {
			return tags, false
		}
		out := make([]any, 0, len(tags)+len(keep))
		for _, t := range tags {
			if tagEntryName(t) != old {
				out = append(out, t)
			}
		}
		for _, n := range keep {
			if have[n] {
				continue
			}
			m := map[string]any{"tag": n}
			if typ != 0 {
				m["type"] = typ
			}
			out = append(out, m)
		}
		return out, true
	})
	return err
}
