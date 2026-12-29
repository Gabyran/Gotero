package store

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"time"

	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/itemdata"
	"gotero/internal/sync"
	"gotero/internal/zschema"
)

type FieldChange struct {
	Field  string
	Before any
	After  any
}

type ItemChange struct {
	Key    string
	Fields []FieldChange
}

type ItemChangeResult struct {
	Applied []ItemChange
	Skipped int
}

func (r ItemChangeResult) Reversed() []ItemChange {
	out := make([]ItemChange, 0, len(r.Applied))
	for _, item := range r.Applied {
		back := ItemChange{Key: item.Key}
		for _, f := range item.Fields {
			back.Fields = append(back.Fields, FieldChange{Field: f.Field, Before: f.After, After: f.Before})
		}
		out = append(out, back)
	}
	return out
}

func (s *Store) ApplyItemChanges(ctx context.Context, libraryID int, changes []ItemChange) (ItemChangeResult, error) {
	var result ItemChangeResult
	if s == nil || s.db == nil {
		return result, fmt.Errorf("item changes: store is closed")
	}
	if len(changes) == 0 {
		return result, nil
	}
	schema, err := zschema.Load()
	if err != nil {
		return result, err
	}
	typ, err := s.libraryType(libraryID)
	if err != nil {
		return result, err
	}
	lib := syncLibrary(libraryID, typ)
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	var objs []*sync.Object
	for _, change := range changes {
		obj, applied, skipped, err := s.changedObject(ctx, schema, lib, change)
		if err != nil {
			return ItemChangeResult{}, err
		}
		result.Skipped += skipped
		if obj == nil {
			continue
		}
		obj.Data["dateModified"] = now
		objs = append(objs, obj)
		result.Applied = append(result.Applied, applied)
	}
	if _, err := s.putItemObjects(ctx, lib, objs); err != nil {
		return ItemChangeResult{}, err
	}
	return result, nil
}

func (s *Store) changedObject(ctx context.Context, schema *zschema.Schema, lib sync.Library, change ItemChange) (*sync.Object, ItemChange, int, error) {
	applied := ItemChange{Key: change.Key}
	obj, ok, err := s.GetObject(ctx, lib, sync.TypeItem, change.Key)
	if err != nil {
		return nil, applied, 0, err
	}
	if !ok {
		return nil, applied, len(change.Fields), nil
	}
	id, err := s.ItemIDByKey(int(lib.ID), change.Key)
	if err != nil {
		return nil, applied, 0, err
	}
	data, err := s.ItemData(id)
	if err != nil {
		return nil, applied, 0, err
	}
	if itemdata.Bool(data["deleted"]) {
		return nil, applied, len(change.Fields), nil
	}
	itemType := itemdata.String(data["itemType"])
	skipped := 0
	for _, f := range change.Fields {
		if f.Field != "creators" && !slices.Contains(schema.Fields(itemType), f.Field) {
			return nil, applied, 0, fmt.Errorf("item changes: %s has no field %q", itemType, f.Field)
		}
		current := data[f.Field]
		if !sameStoredValue(f.Field, current, f.Before) {
			skipped++
			continue
		}
		applied.Fields = append(applied.Fields, FieldChange{Field: f.Field, Before: current, After: f.After})
		if emptyStoredValue(f.After) {
			delete(data, f.Field)
		} else {
			data[f.Field] = f.After
		}
	}
	if len(applied.Fields) == 0 {
		return nil, applied, skipped, nil
	}
	return &sync.Object{Key: change.Key, Version: obj.Version, Synced: false, Data: data}, applied, skipped, nil
}

func CreatorValues(creators []connector.Creator) []any {
	out := make([]any, 0, len(creators))
	for _, c := range creators {
		m := map[string]any{"creatorType": c.CreatorType}
		if c.Name != "" {
			m["name"] = c.Name
		} else {
			m["firstName"] = c.FirstName
			m["lastName"] = c.LastName
		}
		out = append(out, m)
	}
	return out
}

func emptyStoredValue(value any) bool {
	return value == nil || value == ""
}

func sameStoredValue(field string, a, b any) bool {
	if field == "creators" {
		return reflect.DeepEqual(storedCreators(a), storedCreators(b))
	}
	return cite.MultipartToStr(itemdata.String(a)) == cite.MultipartToStr(itemdata.String(b))
}

func storedCreators(value any) []connector.Creator {
	creators := []connector.Creator{}
	if raw, err := json.Marshal(value); err == nil {
		_ = json.Unmarshal(raw, &creators)
	}
	for i, c := range creators {
		if c.Name != "" || c.FirstName != "" {
			continue
		}
		creators[i].Name, creators[i].LastName = c.LastName, ""
	}
	return append([]connector.Creator{}, creators...)
}
