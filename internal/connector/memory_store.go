package connector

import (
	"context"
	"crypto/rand"
	"fmt"
	"sort"
	"sync"
)

type MemoryStore struct {
	mu          sync.Mutex
	libraries   []Library
	collections []*Collection
	items       map[int]map[string]*Item
	files       map[string]File
	nextCollID  int
}

func NewMemoryStore(libraries ...Library) *MemoryStore {
	s := &MemoryStore{
		items:      map[int]map[string]*Item{},
		files:      map[string]File{},
		nextCollID: 1,
	}
	if len(libraries) == 0 {
		libraries = []Library{{
			ID: 1, Type: LibraryTypeUser, Name: "My Library",
			Editable: true, FilesEditable: true,
		}}
	}
	for _, l := range libraries {
		s.AddLibrary(l)
	}
	return s
}

func (s *MemoryStore) AddLibrary(l Library) Library {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.ID == 0 {
		maxID := 0
		for _, existing := range s.libraries {
			if existing.ID > maxID {
				maxID = existing.ID
			}
		}
		l.ID = maxID + 1
	}
	if l.Type == "" {
		l.Type = LibraryTypeUser
	}
	s.libraries = append(s.libraries, l)
	return l
}

func (s *MemoryStore) AddCollection(libraryID int, name, parentKey string) (Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lib, err := s.libraryLocked(libraryID)
	if err != nil {
		return Collection{}, err
	}
	if parentKey != "" {
		if s.collectionByKeyLocked(libraryID, parentKey) == nil {
			return Collection{}, ErrNotFound
		}
	}
	_ = lib
	c := &Collection{
		Key:       newKey(),
		Version:   1,
		LibraryID: libraryID,
		Name:      name,
		ParentKey: parentKey,
		Level:     1,
		ID:        s.nextCollID,
	}
	if parentKey != "" {
		parent := s.collectionByKeyLocked(libraryID, parentKey)
		c.Level = parent.Level + 1
	}
	s.nextCollID++
	s.collections = append(s.collections, c)
	return *c, nil
}

func (s *MemoryStore) Libraries(context.Context) ([]Library, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Library(nil), s.libraries...), nil
}

func (s *MemoryStore) Collections(_ context.Context, libraryID int) ([]Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.libraryLocked(libraryID); err != nil {
		return nil, err
	}
	var out []Collection
	for _, c := range s.collections {
		if c.LibraryID == libraryID {
			out = append(out, *c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *MemoryStore) ResolveTarget(_ context.Context, treeViewID string) (Target, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	kind, n, err := treeViewIDKind(treeViewID)
	if err != nil {
		return Target{}, ErrBadTarget
	}
	if kind == "L" {
		lib, err := s.libraryLocked(n)
		if err != nil {
			return Target{}, err
		}
		return Target{Library: lib, Editable: lib.Editable}, nil
	}
	for _, c := range s.collections {
		if c.ID == n {
			lib, err := s.libraryLocked(c.LibraryID)
			if err != nil {
				return Target{}, err
			}
			cc := *c
			return Target{Library: lib, Collection: &cc, Editable: lib.Editable}, nil
		}
	}
	return Target{}, ErrNotFound
}

func (s *MemoryStore) Tags(_ context.Context, libraryID int) ([]Tag, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.libraryLocked(libraryID); err != nil {
		return nil, err
	}
	type key struct {
		tag  string
		kind int
	}
	counts := map[key]int{}
	for _, item := range s.items[libraryID] {
		for _, t := range item.Data.Tags {
			counts[key{t.Tag, t.Type}]++
		}
	}
	out := make([]Tag, 0, len(counts))
	for k, n := range counts {
		out = append(out, Tag{Tag: k.tag, Type: k.kind, NumItems: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tag < out[j].Tag })
	return out, nil
}

func (s *MemoryStore) SaveItems(_ context.Context, libraryID int, datas []ItemData) ([]Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lib, err := s.libraryLocked(libraryID)
	if err != nil {
		return nil, err
	}
	if !lib.Editable {
		return nil, ErrReadOnly
	}
	if s.items[libraryID] == nil {
		s.items[libraryID] = map[string]*Item{}
	}
	out := make([]Item, 0, len(datas))
	for _, data := range datas {
		data = data.Clone()
		if data.ItemType == "" {
			return nil, fmt.Errorf("connector: item type required")
		}
		key := data.Key
		if key == "" {
			key = s.uniqueKeyLocked(libraryID)
		}
		existing := s.items[libraryID][key]
		version := 1
		dateAdded := nowSQL()
		if existing != nil {
			version = existing.Version + 1
			dateAdded = existing.Data.DateAdded
		}
		data.Key = key
		data.Version = version
		if data.DateAdded == "" {
			data.DateAdded = dateAdded
		}
		data.DateModified = nowSQL()
		item := &Item{
			Key:       key,
			Version:   version,
			Library:   LibraryRef{Type: lib.Type, ID: lib.ID, Name: lib.Name},
			Data:      data,
			DateAdded: data.DateAdded,
		}
		s.items[libraryID][key] = item
		out = append(out, cloneItem(*item))
	}
	return out, nil
}

func (s *MemoryStore) MoveItem(_ context.Context, item Item, libraryID int) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	from := item.Library.ID
	if from == libraryID {
		return item, nil
	}
	lib, err := s.libraryLocked(libraryID)
	if err != nil {
		return Item{}, err
	}
	if !lib.Editable {
		return Item{}, ErrReadOnly
	}
	if current, ok := s.items[from][item.Key]; ok {
		delete(s.items[from], item.Key)
		item.Data = current.Data.Clone()
		item.Version = current.Version
	}
	if s.items[libraryID] == nil {
		s.items[libraryID] = map[string]*Item{}
	}
	if _, taken := s.items[libraryID][item.Key]; taken || item.Key == "" {
		item.Key = s.uniqueKeyLocked(libraryID)
	}
	item.Version++
	item.Library = LibraryRef{Type: lib.Type, ID: lib.ID, Name: lib.Name}
	item.Data.Key = item.Key
	item.Data.Version = item.Version
	item.Data.DateModified = nowSQL()
	s.items[libraryID][item.Key] = &item
	return cloneItem(item), nil
}

func (s *MemoryStore) Items(_ context.Context, libraryID int) ([]Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.libraryLocked(libraryID); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(s.items[libraryID]))
	for k := range s.items[libraryID] {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := s.items[libraryID][keys[i]], s.items[libraryID][keys[j]]
		if a.Data.DateAdded != b.Data.DateAdded {
			return a.Data.DateAdded < b.Data.DateAdded
		}
		return a.Key < b.Key
	})
	out := make([]Item, 0, len(keys))
	for _, k := range keys {
		out = append(out, cloneItem(*s.items[libraryID][k]))
	}
	return out, nil
}

func (s *MemoryStore) Item(_ context.Context, libraryID int, key string) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[libraryID][key]
	if !ok {
		return Item{}, ErrNotFound
	}
	return cloneItem(*item), nil
}

func (s *MemoryStore) Children(_ context.Context, libraryID int, parentKey string) ([]Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.libraryLocked(libraryID); err != nil {
		return nil, err
	}
	out := []Item{}
	for _, item := range s.items[libraryID] {
		if item.Data.ParentItem == parentKey {
			out = append(out, cloneItem(*item))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Data.DateAdded < out[j].Data.DateAdded })
	return out, nil
}

func (s *MemoryStore) DeleteItem(_ context.Context, libraryID int, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.items[libraryID][key]; !ok {
		return ErrNotFound
	}
	delete(s.items[libraryID], key)
	return nil
}

func (s *MemoryStore) SaveFile(_ context.Context, attachmentKey string, f File) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f.Data == nil {
		f.Data = []byte{}
	}
	s.files[attachmentKey] = File{
		Data:        append([]byte(nil), f.Data...),
		ContentType: f.ContentType,
		Filename:    f.Filename,
	}
	return nil
}

func (s *MemoryStore) File(_ context.Context, attachmentKey string) (File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[attachmentKey]
	if !ok {
		return File{}, ErrNotFound
	}
	f.Data = append([]byte(nil), f.Data...)
	return f, nil
}

func (s *MemoryStore) libraryLocked(id int) (Library, error) {
	for _, l := range s.libraries {
		if l.ID == id {
			return l, nil
		}
	}
	return Library{}, ErrNotFound
}

func (s *MemoryStore) collectionByKeyLocked(libraryID int, key string) *Collection {
	for _, c := range s.collections {
		if c.LibraryID == libraryID && c.Key == key {
			return c
		}
	}
	return nil
}

func (s *MemoryStore) uniqueKeyLocked(libraryID int) string {
	for {
		k := newKey()
		if _, ok := s.items[libraryID][k]; !ok {
			return k
		}
	}
}

func cloneItem(i Item) Item {
	i.Data = i.Data.Clone()
	return i
}

func newKey() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, 8)
	for i, v := range b {
		out[i] = keyChars[int(v)%len(keyChars)]
	}
	return string(out)
}
