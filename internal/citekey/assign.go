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
	taken, err := st.CitationKeys()
	if err != nil {
		return 0, err
	}
	n := 0
	var firstErr error
	for _, d := range missing {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		lib := d.Library
		if taken[lib] == nil {
			taken[lib] = map[string]bool{}
		}
		item, err := st.Item(ctx, int(lib), d.Key)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		key := FromExtra(item.Data.Field("extra"))
		if key == "" {
			key = Base(item.Data)
		}
		if key == "" {
			continue
		}
		key = Unique(key, taken[lib])
		if err := st.SetCitationKeyQuiet(d.ID, key); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		taken[lib][strings.ToLower(key)] = true
		n++
	}
	return n, firstErr
}
