package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/store"
	"gotero/internal/sync"
)

type storeBackend struct {
	s   *store.Store
	lib int
}

func NewStoreBackend(s *store.Store, libraryID int) Backend {
	return &storeBackend{s: s, lib: libraryID}
}

func (b *storeBackend) SearchItems(ctx context.Context, query string, limit int) ([]ItemSummary, error) {
	if limit <= 0 {
		limit = 20
	}
	fetch := limit * 5
	if fetch > 500 {
		fetch = 500
	}
	hits, err := b.s.Search(query, fetch)
	if err != nil {
		return nil, err
	}
	out := make([]ItemSummary, 0, limit)
	seen := make(map[int64]bool, len(hits))
	for _, hit := range hits {
		id, err := b.topItemID(hit.ID)
		if err != nil {
			return nil, err
		}
		if id == 0 || seen[id] {
			continue
		}
		seen[id] = true
		row, err := b.s.ItemRow(id)
		if err != nil {
			return nil, err
		}
		key, err := b.s.ItemKey(id)
		if err != nil {
			return nil, err
		}
		out = append(out, ItemSummary{
			Key:      key,
			ItemType: row.Type,
			Title:    row.Title,
			Creators: splitCreators(row.Creators),
			Date:     cite.MultipartToStr(row.Date),
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (b *storeBackend) topItemID(id int64) (int64, error) {
	for i := 0; i < 16; i++ {
		detail, err := b.s.Detail(id)
		if err != nil {
			return 0, nil
		}
		if detail.Deleted {
			return 0, nil
		}
		switch detail.Type {
		case "attachment", "note", "annotation":
		default:
			return id, nil
		}
		data, err := b.s.ItemData(id)
		if err != nil {
			return 0, err
		}
		parentKey, _ := data["parentItem"].(string)
		if parentKey == "" {
			return id, nil
		}
		parentID, err := b.s.ItemIDByKey(b.lib, parentKey)
		if err != nil {
			return 0, err
		}
		if parentID == 0 {
			return 0, nil
		}
		id = parentID
	}
	return id, nil
}

func (b *storeBackend) GetItem(ctx context.Context, key string) (*ItemDetail, error) {
	id, err := b.itemID(key)
	if err != nil {
		return nil, err
	}
	data, err := b.s.ItemData(id)
	if err != nil {
		return nil, err
	}
	itemKey, err := b.s.ItemKey(id)
	if err != nil {
		return nil, err
	}
	detail := &ItemDetail{
		ItemSummary: ItemSummary{
			Key:      itemKey,
			ItemType: text(data["itemType"]),
			Title:    text(data["title"]),
			Creators: creatorsOf(data["creators"]),
			Date:     text(data["date"]),
		},
		Abstract:    text(data["abstractNote"]),
		Fields:      map[string]string{},
		Tags:        tagNames(data["tags"]),
		Collections: stringList(data["collections"]),
		Attachments: []AttachmentInfo{},
	}
	for name, value := range data {
		s, ok := value.(string)
		if !ok {
			continue
		}
		switch name {
		case "key", "itemType", "title", "creators", "tags", "collections", "relations", "abstractNote", "dateAdded", "dateModified":
			continue
		}
		detail.Fields[name] = s
	}
	children, err := b.s.Children(ctx, b.lib, itemKey)
	if err != nil {
		return nil, err
	}
	for _, child := range children {
		if child.Data.ItemType != "attachment" {
			continue
		}
		detail.Attachments = append(detail.Attachments, AttachmentInfo{
			Key:         child.Key,
			Title:       child.Data.Title,
			ContentType: child.Data.ContentType,
		})
	}
	return detail, nil
}

func (b *storeBackend) ItemFulltext(ctx context.Context, key string, offset, length int) (string, int, error) {
	attachmentKey, err := b.attachmentKey(ctx, key)
	if err != nil {
		return "", 0, err
	}
	full, _, ok, err := b.s.GetFullText(ctx, sync.Library{Type: sync.UserLibrary, ID: int64(b.lib)}, attachmentKey)
	if err != nil {
		return "", 0, err
	}
	if !ok || full == "" {
		return "", 0, fmt.Errorf("no fulltext for %s", key)
	}
	runes := []rune(full)
	total := len(runes)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := total
	if length > 0 && offset+length < end {
		end = offset + length
	}
	return string(runes[offset:end]), total, nil
}

func (b *storeBackend) ItemAnnotations(ctx context.Context, key string) ([]Annotation, error) {
	attachmentKey, err := b.attachmentKey(ctx, key)
	if err != nil {
		return nil, err
	}
	annotations, err := b.s.Annotations(ctx, attachmentKey)
	if err != nil {
		return nil, err
	}
	out := make([]Annotation, 0, len(annotations))
	for _, a := range annotations {
		out = append(out, Annotation{
			Type:      a.Data.AnnotationType,
			Text:      a.Data.AnnotationText,
			Comment:   a.Data.AnnotationComment,
			Color:     a.Data.AnnotationColor,
			PageLabel: a.Data.AnnotationPageLabel,
		})
	}
	return out, nil
}

func (b *storeBackend) ListCollections(ctx context.Context) ([]Collection, error) {
	collections, err := b.s.Collections(ctx, b.lib)
	if err != nil {
		return nil, err
	}
	withCounts, err := b.s.ListCollectionsIn(int64(b.lib))
	if err != nil {
		return nil, err
	}
	counts := make(map[int64]int, len(withCounts))
	for _, c := range withCounts {
		counts[c.ID] = c.Count
	}
	out := make([]Collection, 0, len(collections))
	for _, c := range collections {
		out = append(out, Collection{
			Key:       c.Key,
			Name:      c.Name,
			ParentKey: c.ParentKey,
			ItemCount: counts[int64(c.ID)],
		})
	}
	return out, nil
}

func (b *storeBackend) CollectionItems(ctx context.Context, collectionKey string, limit int) ([]ItemSummary, error) {
	collections, err := b.s.Collections(ctx, b.lib)
	if err != nil {
		return nil, err
	}
	var collectionID int64
	for _, c := range collections {
		if c.Key == collectionKey {
			collectionID = int64(c.ID)
			break
		}
	}
	if collectionID == 0 {
		return nil, fmt.Errorf("collection %s: %w", collectionKey, ErrNotFound)
	}
	rows, err := b.s.ListItems(collectionID, "title", false, limit)
	if err != nil {
		return nil, err
	}
	out := make([]ItemSummary, 0, len(rows))
	for _, row := range rows {
		if row.Type == "annotation" {
			continue
		}
		key, err := b.s.ItemKey(row.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, ItemSummary{
			Key:      key,
			ItemType: row.Type,
			Title:    row.Title,
			Creators: splitCreators(row.Creators),
			Date:     cite.MultipartToStr(row.Date),
		})
	}
	return out, nil
}

func (b *storeBackend) itemID(key string) (int64, error) {
	id, err := b.s.ItemIDByKey(b.lib, key)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, fmt.Errorf("item %s: %w", key, ErrNotFound)
	}
	return id, nil
}

func (b *storeBackend) attachmentKey(ctx context.Context, key string) (string, error) {
	id, err := b.itemID(key)
	if err != nil {
		return "", err
	}
	data, err := b.s.ItemData(id)
	if err != nil {
		return "", err
	}
	if text(data["itemType"]) == "attachment" {
		return key, nil
	}
	children, err := b.s.Children(ctx, b.lib, key)
	if err != nil {
		return "", err
	}
	var first string
	for _, child := range children {
		if child.Data.ItemType != "attachment" {
			continue
		}
		if child.Data.ContentType == "application/pdf" {
			return child.Key, nil
		}
		if first == "" {
			first = child.Key
		}
	}
	if first == "" {
		return "", fmt.Errorf("item %s has no attachment", key)
	}
	return first, nil
}

func splitCreators(s string) []string {
	out := []string{}
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func creatorsOf(value any) []string {
	out := []string{}
	for _, entry := range anyList(value) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if name := text(m["name"]); name != "" {
			out = append(out, name)
			continue
		}
		last, first := text(m["lastName"]), text(m["firstName"])
		switch {
		case last != "" && first != "":
			out = append(out, last+", "+first)
		case last != "":
			out = append(out, last)
		case first != "":
			out = append(out, first)
		}
	}
	return out
}

func tagNames(value any) []string {
	out := []string{}
	for _, entry := range anyList(value) {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if name := text(m["tag"]); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func stringList(value any) []string {
	out := []string{}
	for _, entry := range anyList(value) {
		if s, ok := entry.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func anyList(value any) []any {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	return list
}

func text(value any) string {
	s, _ := value.(string)
	return s
}
