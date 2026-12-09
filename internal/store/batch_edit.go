package store

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"gotero/internal/itemdata"
	"gotero/internal/sync"
	"gotero/internal/zschema"
)

type BatchEditMode string

const (
	BatchModeSet         BatchEditMode = "Set"
	BatchModeFindReplace BatchEditMode = "FindReplace"
	BatchModePrefix      BatchEditMode = "Prefix"
	BatchModeSuffix      BatchEditMode = "Suffix"
	BatchModeClear       BatchEditMode = "Clear"
)

type BatchEditSpec struct {
	ItemIDs       []int64
	Field         string
	Mode          BatchEditMode
	Find          string
	Replace       string
	UseRegex      bool
	CaseSensitive bool
}

type BatchEditDiff struct {
	ItemID int64
	Title  string
	Before string
	After  string
}

type BatchUndoEntry struct {
	ItemID   int64
	HadField bool
	OldValue string
}

type BatchUndoSnapshot struct {
	Field   string
	Entries []BatchUndoEntry
}

var batchEditDisallowedFields = map[string]bool{
	"id":                   true,
	"key":                  true,
	"library":              true,
	"version":              true,
	"synced":               true,
	"deleted":              true,
	"itemType":             true,
	"type":                 true,
	"parentItem":           true,
	"parent":               true,
	"parent_key":           true,
	"added":                true,
	"modified":             true,
	"dateAdded":            true,
	"dateModified":         true,
	"creators":             true,
	"creators_sort":        true,
	"tags":                 true,
	"collections":          true,
	"relations":            true,
	"note":                 true,
	"listable":             true,
	"linkMode":             true,
	"contentType":          true,
	"charset":              true,
	"filename":             true,
	"path":                 true,
	"lastRead":             true,
	"mtime":                true,
	"md5":                  true,
	"inPublications":       true,
	"annotationType":       true,
	"annotationAuthorName": true,
	"annotationText":       true,
	"annotationComment":    true,
	"annotationColor":      true,
	"annotationPageLabel":  true,
	"annotationSortIndex":  true,
	"annotationPosition":   true,
	"annotationIsExternal": true,
}

type batchEditTarget struct {
	itemID   int64
	lib      sync.Library
	key      string
	version  int
	data     map[string]any
	title    string
	hadField bool
	before   string
	after    string
}

func validateBatchEditField(sc *zschema.Schema, field string) error {
	trimmed := strings.TrimSpace(field)
	if trimmed == "" || trimmed != field {
		return fmt.Errorf("batch edit: invalid field name %q", field)
	}
	if batchEditDisallowedFields[field] {
		return fmt.Errorf("batch edit: field %q is read-only or internal", field)
	}
	for _, t := range sc.TypeNames() {
		if slices.Contains(sc.Fields(t), field) {
			return nil
		}
	}
	return fmt.Errorf("batch edit: unknown metadata field %q", field)
}

func validateBatchEditMode(mode BatchEditMode) error {
	switch mode {
	case BatchModeSet, BatchModeFindReplace, BatchModePrefix, BatchModeSuffix, BatchModeClear:
		return nil
	default:
		return fmt.Errorf("batch edit: unsupported mode %q", mode)
	}
}

func buildBatchEditTransform(spec BatchEditSpec) (func(string) string, error) {
	if err := validateBatchEditMode(spec.Mode); err != nil {
		return nil, err
	}
	switch spec.Mode {
	case BatchModeSet:
		val := spec.Replace
		return func(string) string { return val }, nil
	case BatchModeClear:
		return func(string) string { return "" }, nil
	case BatchModePrefix:
		prefix := spec.Replace
		return func(before string) string { return prefix + before }, nil
	case BatchModeSuffix:
		suffix := spec.Replace
		return func(before string) string { return before + suffix }, nil
	case BatchModeFindReplace:
		if spec.Find == "" {
			return func(before string) string { return before }, nil
		}
		if spec.UseRegex {
			if _, err := regexp.Compile(spec.Find); err != nil {
				return nil, fmt.Errorf("batch edit: invalid regex %q: %w", spec.Find, err)
			}
			pattern := spec.Find
			if !spec.CaseSensitive {
				pattern = "(?i:" + spec.Find + ")"
			}
			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("batch edit: invalid regex %q: %w", spec.Find, err)
			}
			repl := spec.Replace
			return func(before string) string { return re.ReplaceAllString(before, repl) }, nil
		}
		if spec.CaseSensitive {
			find, repl := spec.Find, spec.Replace
			return func(before string) string { return strings.ReplaceAll(before, find, repl) }, nil
		}
		re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(spec.Find))
		repl := spec.Replace
		return func(before string) string { return re.ReplaceAllLiteralString(before, repl) }, nil
	}
	return nil, fmt.Errorf("batch edit: unsupported mode %q", spec.Mode)
}

func (s *Store) prepareBatchEdit(spec BatchEditSpec) ([]batchEditTarget, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("batch edit: store is closed")
	}
	sc, err := zschema.Load()
	if err != nil {
		return nil, err
	}
	if err := validateBatchEditField(sc, spec.Field); err != nil {
		return nil, err
	}
	transform, err := buildBatchEditTransform(spec)
	if err != nil {
		return nil, err
	}
	if len(spec.ItemIDs) == 0 {
		return nil, nil
	}

	seen := make(map[int64]bool, len(spec.ItemIDs))
	targets := make([]batchEditTarget, 0, len(spec.ItemIDs))
	for _, id := range spec.ItemIDs {
		if seen[id] {
			continue
		}
		seen[id] = true

		lib, key, err := s.itemLibKey(id)
		if err != nil {
			return nil, err
		}
		obj, ok, err := s.GetObject(s.ctx, lib, sync.TypeItem, key)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("item %d not found", id)
		}
		data, err := s.ItemData(id)
		if err != nil {
			return nil, err
		}
		if itemdata.Bool(data["deleted"]) {
			continue
		}
		typ := itemdata.String(data["itemType"])
		if typ == "note" || typ == "attachment" || typ == "annotation" {
			continue
		}
		if !slices.Contains(sc.Fields(typ), spec.Field) {
			continue
		}

		rawVal, hadField := data[spec.Field]
		before := ""
		if hadField && rawVal != nil {
			before = itemdata.String(rawVal)
		}
		after := transform(before)
		if after == before {
			continue
		}

		targets = append(targets, batchEditTarget{
			itemID:   id,
			lib:      lib,
			key:      key,
			version:  obj.Version,
			data:     data,
			title:    itemdata.String(data["title"]),
			hadField: hadField,
			before:   before,
			after:    after,
		})
	}
	return targets, nil
}

func (s *Store) PreviewBatchEdit(spec BatchEditSpec) ([]BatchEditDiff, error) {
	targets, err := s.prepareBatchEdit(spec)
	if err != nil {
		return nil, err
	}
	diffs := make([]BatchEditDiff, 0, len(targets))
	for _, t := range targets {
		diffs = append(diffs, BatchEditDiff{
			ItemID: t.itemID,
			Title:  t.title,
			Before: t.before,
			After:  t.after,
		})
	}
	return diffs, nil
}

func (s *Store) ApplyBatchEdit(spec BatchEditSpec) (BatchUndoSnapshot, error) {
	targets, err := s.prepareBatchEdit(spec)
	if err != nil {
		return BatchUndoSnapshot{}, err
	}
	snap := BatchUndoSnapshot{
		Field:   spec.Field,
		Entries: make([]BatchUndoEntry, 0, len(targets)),
	}
	if len(targets) == 0 {
		return snap, nil
	}

	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	byLib := map[sync.Library][]*sync.Object{}
	libOrder := []sync.Library{}
	for _, t := range targets {
		snap.Entries = append(snap.Entries, BatchUndoEntry{
			ItemID:   t.itemID,
			HadField: t.hadField,
			OldValue: t.before,
		})
		if spec.Mode == BatchModeClear {
			delete(t.data, spec.Field)
		} else {
			t.data[spec.Field] = t.after
		}
		t.data["dateModified"] = now
		if _, ok := byLib[t.lib]; !ok {
			libOrder = append(libOrder, t.lib)
		}
		byLib[t.lib] = append(byLib[t.lib], &sync.Object{
			Key:     t.key,
			Version: t.version,
			Synced:  false,
			Data:    t.data,
		})
	}
	for _, lib := range libOrder {
		if _, err := s.putItemObjects(s.ctx, lib, byLib[lib]); err != nil {
			return BatchUndoSnapshot{}, err
		}
	}
	return snap, nil
}

func (s *Store) UndoBatchEdit(snap BatchUndoSnapshot) error {
	if len(snap.Entries) == 0 {
		return nil
	}
	if s == nil || s.db == nil {
		return fmt.Errorf("batch edit: store is closed")
	}
	sc, err := zschema.Load()
	if err != nil {
		return err
	}
	if err := validateBatchEditField(sc, snap.Field); err != nil {
		return err
	}

	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	byLib := map[sync.Library][]*sync.Object{}
	libOrder := []sync.Library{}
	seen := make(map[int64]bool, len(snap.Entries))
	for _, e := range snap.Entries {
		if seen[e.ItemID] {
			continue
		}
		seen[e.ItemID] = true

		lib, key, err := s.itemLibKey(e.ItemID)
		if err != nil {
			return err
		}
		obj, ok, err := s.GetObject(s.ctx, lib, sync.TypeItem, key)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("item %d not found", e.ItemID)
		}
		data, err := s.ItemData(e.ItemID)
		if err != nil {
			return err
		}
		if !e.HadField {
			delete(data, snap.Field)
		} else {
			data[snap.Field] = e.OldValue
		}
		data["dateModified"] = now
		if _, ok := byLib[lib]; !ok {
			libOrder = append(libOrder, lib)
		}
		byLib[lib] = append(byLib[lib], &sync.Object{
			Key:     key,
			Version: obj.Version,
			Synced:  false,
			Data:    data,
		})
	}
	for _, lib := range libOrder {
		if _, err := s.putItemObjects(s.ctx, lib, byLib[lib]); err != nil {
			return err
		}
	}
	return nil
}
