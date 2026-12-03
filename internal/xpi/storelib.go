package xpi

import (
	"errors"
	"fmt"
	"sort"

	"gotero/internal/store"
)

type StoreLibrary struct {
	st        *store.Store
	libraryID int
}

func NewStoreLibrary(st *store.Store, libraryID int) *StoreLibrary {
	return &StoreLibrary{st: st, libraryID: libraryID}
}

func (l *StoreLibrary) DBPath() string {
	if l == nil || l.st == nil {
		return ""
	}
	r, err := l.st.Query(`SELECT file FROM pragma_database_list WHERE name='main'`)
	if err != nil || !r.Next() {
		return ""
	}
	return r.Str("file")
}

func (l *StoreLibrary) Item(id int64) (*ItemData, bool) {
	if l == nil || l.st == nil {
		return nil, false
	}
	data, err := l.st.ItemData(id)
	if err != nil {
		return nil, false
	}
	r, err := l.st.Query(`SELECT library, deleted FROM items WHERE id=?`, id)
	if err != nil {
		return nil, false
	}
	if !r.Next() || (l.libraryID > 0 && int(r.Int("library")) != l.libraryID) {
		return nil, false
	}
	libraryID := int(r.Int("library"))
	key, err := l.st.ItemKey(id)
	if err != nil {
		return nil, false
	}
	d := &ItemData{
		ID:        id,
		Key:       key,
		LibraryID: libraryID,
		Fields:    map[string]string{},
		Tags:      storeTagNames(data["tags"]),
		Deleted:   r.Int("deleted") != 0,
	}
	if typ, ok := data["itemType"].(string); ok {
		d.ItemType = typ
	}
	for name, value := range data {
		s, ok := value.(string)
		if !ok {
			continue
		}
		switch name {
		case "key", "itemType", "dateAdded", "dateModified":
			continue
		}
		d.Fields[name] = s
	}
	return d, true
}

func (l *StoreLibrary) ItemIDs() []int64 {
	if l == nil || l.st == nil {
		return nil
	}
	query, args := `SELECT id FROM items WHERE deleted=0 ORDER BY id ASC`, []any{}
	if l.libraryID > 0 {
		query, args = `SELECT id FROM items WHERE library=? AND deleted=0 ORDER BY id ASC`, []any{l.libraryID}
	}
	r, err := l.st.Query(query, args...)
	if err != nil {
		return nil
	}
	out := []int64{}
	for r.Next() {
		out = append(out, r.Int("id"))
	}
	return out
}

func (l *StoreLibrary) SaveItem(d *ItemData) error {
	if d == nil {
		return errors.New("xpi: 条目为空")
	}
	if l == nil || l.st == nil {
		return errors.New("xpi: 未连接文库")
	}
	if err := l.checkOwnership(d.ID); err != nil {
		return err
	}
	keys := make([]string, 0, len(d.Fields))
	for name := range d.Fields {
		switch name {
		case "key", "itemType", "dateAdded", "dateModified":
			continue
		}
		keys = append(keys, name)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		fields := make(map[string]string, len(d.Fields))
		for name, value := range d.Fields {
			fields[name] = value
		}
		if err := l.st.EditItem(d.ID, func(data map[string]any) error {
			for _, name := range keys {
				data[name] = fields[name]
			}
			return nil
		}); err != nil {
			return err
		}
	}
	current, ok := l.Item(d.ID)
	if !ok {
		return fmt.Errorf("xpi: 条目 %d 不存在", d.ID)
	}
	if len(d.TagsAdded) > 0 || len(d.TagsRemoved) > 0 {
		next := applyTagChanges(current.Tags, d.TagsAdded, d.TagsRemoved)
		if !equalTags(current.Tags, next) {
			if err := l.st.SetTags(d.ID, next); err != nil {
				return err
			}
		}
	}
	if d.Deleted && !current.Deleted {
		return l.st.TrashItems([]int64{d.ID})
	}
	return nil
}

func applyTagChanges(tags, added, removed []string) []string {
	drop := make(map[string]bool, len(removed))
	for _, t := range removed {
		drop[t] = true
	}
	out := make([]string, 0, len(tags)+len(added))
	seen := make(map[string]bool, len(tags)+len(added))
	for _, t := range tags {
		if drop[t] || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	for _, t := range added {
		if drop[t] || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

func (l *StoreLibrary) checkOwnership(id int64) error {
	r, err := l.st.Query(`SELECT library FROM items WHERE id=?`, id)
	if err != nil {
		return err
	}
	if !r.Next() {
		return fmt.Errorf("xpi: 条目 %d 不存在", id)
	}
	if l.libraryID > 0 && int(r.Int("library")) != l.libraryID {
		return fmt.Errorf("xpi: 条目 %d 不属于文库 %d", id, l.libraryID)
	}
	return nil
}

func storeTagNames(value any) []string {
	out := []string{}
	list, ok := value.([]any)
	if !ok {
		return out
	}
	for _, entry := range list {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if name, ok := m["tag"].(string); ok && name != "" {
			out = append(out, name)
		}
	}
	return out
}

func equalTags(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x := append([]string{}, a...)
	y := append([]string{}, b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}
