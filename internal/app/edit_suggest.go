package app

import (
	"fmt"
	"slices"

	"gotero/internal/store"
	"gotero/internal/zschema"
)

type suggItem struct {
	text  string
	value string
	first string
}

type suggFunc func(q string) []suggItem

var completeBases = map[string]bool{
	"publisher":           true,
	"place":               true,
	"publicationTitle":    true,
	"type":                true,
	"medium":              true,
	"journalAbbreviation": true,
	"language":            true,
	"programmingLanguage": true,
	"series":              true,
	"seriesTitle":         true,
	"seriesText":          true,
	"archive":             true,
	"archiveLocation":     true,
	"libraryCatalog":      true,
	"callNumber":          true,
	"rights":              true,
}

func completeBase(typ, field string) string {
	sc, err := zschema.Load()
	if err != nil {
		return ""
	}
	base := sc.BaseField(typ, field)
	if base == "" {
		base = field
	}
	if !completeBases[base] {
		return ""
	}
	return base
}

func (a *App) suggestLibrary() int {
	if a.st == nil {
		return 0
	}
	id := a.ed.item
	if id == 0 {
		if d := a.editTarget(); d != nil {
			id = d.ID
		}
	}
	if id == 0 {
		return 0
	}
	lib, _, err := a.st.ItemLibrary(id)
	if err != nil {
		return 0
	}
	return lib
}

func (a *App) fieldSuggestSource(typ, field string, lib int) suggFunc {
	base := completeBase(typ, field)
	if base == "" {
		return nil
	}
	return a.valueSuggestSource(func(q string) ([]string, error) {
		return a.st.FieldValuePrefix(lib, base, q, store.CompleteLimit)
	})
}

func (a *App) creatorLastSuggestSource(lib int, role string) suggFunc {
	return func(q string) []suggItem {
		if a.st == nil {
			return nil
		}
		ms, err := a.st.CreatorLastPrefix(lib, a.ed.item, role, q, store.CompleteLimit)
		if err != nil {
			return nil
		}
		out := make([]suggItem, 0, len(ms))
		for _, m := range ms {
			text := m.Last
			if m.First != "" {
				text = fmt.Sprintf("%s, %s", m.Last, m.First)
			}
			if foldText(text) == foldText(q) {
				continue
			}
			out = append(out, suggItem{text: text, value: m.Last, first: m.First})
		}
		return out
	}
}

func (a *App) creatorFirstSuggestSource(lib int, role string) suggFunc {
	return a.valueSuggestSource(func(q string) ([]string, error) {
		return a.st.CreatorFirstPrefix(lib, a.ed.item, role, q, store.CompleteLimit)
	})
}

func (a *App) creatorFullSuggestSource(lib int, role string) suggFunc {
	return a.valueSuggestSource(func(q string) ([]string, error) {
		return a.st.CreatorFullPrefix(lib, a.ed.item, role, q, store.CompleteLimit)
	})
}

func (a *App) valueSuggestSource(query func(q string) ([]string, error)) suggFunc {
	return func(q string) []suggItem {
		if a.st == nil {
			return nil
		}
		vals, err := query(q)
		if err != nil {
			return nil
		}
		out := make([]suggItem, 0, len(vals))
		for _, v := range vals {
			if foldText(v) == foldText(q) {
				continue
			}
			out = append(out, suggItem{text: v, value: v})
		}
		return out
	}
}

func (a *App) creatorPick(i int) func(suggItem) {
	return func(m suggItem) {
		if m.first == "" || i < 0 || i >= len(a.ed.creators) {
			return
		}
		a.ed.creators[i].First = m.first
		a.ed.sig().creators.Set(slices.Clone(a.ed.creators))
	}
}

func (a *App) suggItems(key string, o valueOpts, q string) []suggItem {
	if o.src == nil {
		var opts []string
		if o.suggestFn != nil {
			opts = o.suggestFn()
		} else {
			opts = o.suggest
		}
		items := stringSuggItems(suggestMatches(opts, q))
		a.ed.suggFor, a.ed.suggList = key+"\x00"+q, items
		return items
	}
	if q == "" {
		a.ed.suggFor, a.ed.suggList = "", nil
		return nil
	}
	if a.ed.suggFor == key+"\x00"+q {
		return a.ed.suggList
	}
	a.ed.suggFor, a.ed.suggList = key+"\x00"+q, o.src(q)
	return a.ed.suggList
}

func (a *App) takeSuggestion(o valueOpts, m suggItem) {
	es := a.ed.sig()
	a.ed.draft = m.value
	es.draft.Set(m.value)
	a.ed.suggQ, a.ed.suggIdx = m.value, -1
	a.ed.suggFor, a.ed.suggList = "", nil
	es.suggIdx.Set(-1)
	es.suggItems.Set(nil)
	if o.pick != nil {
		o.pick(m)
	}
}

func stringSuggItems(ss []string) []suggItem {
	if len(ss) == 0 {
		return nil
	}
	out := make([]suggItem, len(ss))
	for i, s := range ss {
		out[i] = suggItem{text: s, value: s}
	}
	return out
}
