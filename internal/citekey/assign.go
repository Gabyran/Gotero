package citekey

import (
	"context"
	"strings"

	"gotero/internal/store"
)

func Assign(ctx context.Context, st *store.Store) (int, error) {
	missing, err := st.ItemsMissingCitationKey()
	if err != nil {
		return 0, err
	}
	if len(missing) == 0 {
		return 0, nil
	}
	taken, err := st.CitationKeys()
	if err != nil {
		return 0, err
	}
	updates := make([]store.CitationKeyUpdate, 0, len(missing))
	for _, d := range missing {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		lib := d.Library
		if taken[lib] == nil {
			taken[lib] = map[string]bool{}
		}
		key := FromExtra(d.Data.Field("extra"))
		if key == "" {
			key = Base(d.Data)
		}
		if key == "" {
			continue
		}
		key = Unique(key, taken[lib])
		taken[lib][strings.ToLower(key)] = true
		updates = append(updates, store.CitationKeyUpdate{
			ID:      d.ID,
			Library: lib,
			Key:     d.Key,
			CiteKey: key,
		})
	}
	if err := st.SetCitationKeysQuiet(updates); err != nil {
		return 0, err
	}
	return len(updates), nil
}
