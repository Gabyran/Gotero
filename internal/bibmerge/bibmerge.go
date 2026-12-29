package bibmerge

import (
	"slices"
	"strings"

	"gotero/internal/connector"
	"gotero/internal/store"
	"gotero/internal/zschema"
)

type Match string

const (
	ByCitationKey Match = "citationKey"
	ByDOI         Match = "DOI"
	ByTitle       Match = "title"
)

type Change struct {
	Field string
	Label string
	Old   string
	New   string

	creators []connector.Creator
}

func (c Change) FillsEmpty() bool {
	return c.Old == ""
}

type Update struct {
	Key     string
	Title   string
	Match   Match
	Changes []Change

	current connector.ItemData
}

type Plan struct {
	Updates []Update
	Same    int
	New     []int
	NewTop  int
}

func (p Plan) Matched() int {
	return len(p.Updates) + p.Same
}

func Build(library, incoming []connector.ItemData, takenKeys map[string]bool) (Plan, error) {
	schema, err := zschema.Load()
	if err != nil {
		return Plan{}, err
	}
	existing := topLevel(library)
	tops := topLevel(incoming)
	found := matchAll(library, existing, incoming, tops)
	taken := foldedKeys(takenKeys)
	for i, item := range incoming {
		if _, matched := found[i]; !matched {
			if key := citationKey(item); key != "" {
				taken[key] = true
			}
		}
	}

	var plan Plan
	dropped := map[string]bool{}
	for _, i := range tops {
		hit, ok := found[i]
		if !ok {
			plan.NewTop++
			continue
		}
		if incoming[i].Key != "" {
			dropped[incoming[i].Key] = true
		}
		current := library[hit.item]
		changes := compare(schema, current, incoming[i], taken)
		if len(changes) == 0 {
			plan.Same++
			continue
		}
		plan.Updates = append(plan.Updates, Update{
			Key: current.Key, Title: displayTitle(current), Match: hit.by, Changes: changes, current: current,
		})
	}
	for i, item := range incoming {
		if _, matched := found[i]; matched || item.ParentItem != "" && dropped[item.ParentItem] {
			continue
		}
		plan.New = append(plan.New, i)
	}
	return plan, nil
}

func (p Plan) Patch(selected func(update, change int) bool) []store.ItemChange {
	var out []store.ItemChange
	for u, update := range p.Updates {
		next := update.current.Clone()
		var fields []string
		for c, change := range update.Changes {
			if !selected(u, c) {
				continue
			}
			applyChange(&next, change)
			if !slices.Contains(fields, change.Field) {
				fields = append(fields, change.Field)
			}
		}
		if len(fields) == 0 {
			continue
		}
		item := store.ItemChange{Key: update.Key}
		for _, field := range fields {
			item.Fields = append(item.Fields, store.FieldChange{
				Field: field, Before: storedValue(update.current, field), After: storedValue(next, field),
			})
		}
		out = append(out, item)
	}
	return out
}

func applyChange(data *connector.ItemData, change Change) {
	switch change.Field {
	case "creators":
		data.Creators = replaceRole(data.Creators, change.Label, change.creators)
	case "extra":
		data.SetField("extra", withExtraLine(data.Field("extra"), change.Label, change.New))
	default:
		data.SetField(change.Field, change.New)
	}
}

func storedValue(data connector.ItemData, field string) any {
	if field != "creators" {
		return data.Field(field)
	}
	return store.CreatorValues(data.Creators)
}

func topLevel(items []connector.ItemData) []int {
	var out []int
	for i, item := range items {
		if item.ParentItem != "" || item.ItemType == "note" || item.ItemType == "attachment" || item.ItemType == "annotation" {
			continue
		}
		out = append(out, i)
	}
	return out
}

func displayTitle(item connector.ItemData) string {
	if title := strings.TrimSpace(stripTags(item.Title)); title != "" {
		return title
	}
	return item.Field("citationKey")
}
