package app

import (
	"strings"

	"gotero/internal/store"
)

func (a *App) collTopIDs(id int64) []int64 {
	ids, err := a.st.TopItemIDs(id)
	if err != nil {
		a.logf("coll items: %v", err)
		return nil
	}
	return ids
}

func (a *App) regularStored(id int64) bool {
	r, err := a.st.Query(`SELECT type FROM items WHERE id=?`, id)
	if err != nil || !r.Next() {
		return false
	}
	switch r.Str("type") {
	case "attachment", "note", "annotation":
		return false
	}
	return true
}

func (a *App) navNodeMatches(k, q string) bool {
	if q == "" {
		return true
	}
	_, name, _ := a.navInfo(k)
	if strings.Contains(store.Fold(name), q) {
		return true
	}
	var aliases []string
	switch k {
	case "lib":
		aliases = []string{"我的文库", "所有条目", "my library", "all items", "library"}
	case "duplicates":
		aliases = []string{"重复条目", "duplicate items", "duplicates"}
	case "unfiled":
		aliases = []string{"未分类条目", "unfiled items", "unfiled"}
	case "trash":
		aliases = []string{"回收站", "trash"}
	}
	for _, alias := range aliases {
		if strings.Contains(store.Fold(alias), q) {
			return true
		}
	}
	return false
}

func (a *App) filteredNavIndex(query string) (map[string][]string, []string) {
	full := a.navIndex()
	q := store.Fold(strings.TrimSpace(query))
	if q == "" {
		return full, nil
	}
	matched := map[string]bool{}
	var expand []string
	var walk func(k string) bool
	walk = func(k string) bool {
		self := a.navNodeMatches(k, q)
		var kept []string
		for _, child := range full[k] {
			if walk(child) {
				kept = append(kept, child)
			}
		}
		if len(kept) > 0 && strings.HasPrefix(k, "coll:") {
			expand = append(expand, k)
		}
		if self || len(kept) > 0 {
			matched[k] = true
			return true
		}
		return false
	}
	walk("lib")
	out := make(map[string][]string, len(matched))
	for k := range matched {
		for _, child := range full[k] {
			if matched[child] {
				out[k] = append(out[k], child)
			}
		}
	}
	return out, expand
}
