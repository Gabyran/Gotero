package sync

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sort"
	"strconv"
	"sync"
)

type MemoryStore struct {
	mu   sync.Mutex
	libs map[string]*memLibrary
}

type memLibrary struct {
	version        int
	storageVersion int
	objects        map[ObjectType]map[string]*Object
	queue          map[ObjectType][]string
	deleted        map[ObjectType][]string
	cache          map[string]map[string]any
	settings       map[string]Setting
	fullTextVer    int
	fullText       map[string]memFullText
}

type memFullText struct {
	content string
	version int
	synced  bool
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{libs: make(map[string]*memLibrary)}
}

func (m *MemoryStore) lib(lib Library) *memLibrary {
	key := lib.String()
	l, ok := m.libs[key]
	if !ok {
		l = &memLibrary{
			objects:  make(map[ObjectType]map[string]*Object),
			queue:    make(map[ObjectType][]string),
			deleted:  make(map[ObjectType][]string),
			cache:    make(map[string]map[string]any),
			settings: make(map[string]Setting),
			fullText: make(map[string]memFullText),
		}
		m.libs[key] = l
	}
	return l
}

func (m *MemoryStore) LibraryVersion(ctx context.Context, lib Library) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lib(lib).version, nil
}

func (m *MemoryStore) SetLibraryVersion(ctx context.Context, lib Library, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lib(lib).version = version
	return nil
}

func (m *MemoryStore) StorageVersion(ctx context.Context, lib Library) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lib(lib).storageVersion, nil
}

func (m *MemoryStore) SetStorageVersion(ctx context.Context, lib Library, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lib(lib).storageVersion = version
	return nil
}

func (m *MemoryStore) GetObject(ctx context.Context, lib Library, typ ObjectType, key string) (*Object, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	obj, ok := m.lib(lib).objects[typ][key]
	if !ok {
		return nil, false, nil
	}
	return cloneObject(obj), true, nil
}

func (m *MemoryStore) PutObject(ctx context.Context, lib Library, typ ObjectType, obj *Object) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lib(lib)
	if l.objects[typ] == nil {
		l.objects[typ] = make(map[string]*Object)
	}
	l.objects[typ][obj.Key] = cloneObject(obj)
	return nil
}

func (m *MemoryStore) DeleteObject(ctx context.Context, lib Library, typ ObjectType, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.lib(lib).objects[typ], key)
	return nil
}

func (m *MemoryStore) ListObjects(ctx context.Context, lib Library, typ ObjectType) ([]*Object, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	objs := m.lib(lib).objects[typ]
	out := make([]*Object, 0, len(objs))
	for _, obj := range objs {
		out = append(out, cloneObject(obj))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (m *MemoryStore) UnsyncedKeys(ctx context.Context, lib Library, typ ObjectType) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keys []string
	for key, obj := range m.lib(lib).objects[typ] {
		if !obj.Synced {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

func (m *MemoryStore) MarkSynced(ctx context.Context, lib Library, typ ObjectType, key string, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	obj, ok := m.lib(lib).objects[typ][key]
	if !ok {
		return fmt.Errorf("object %s/%s not found", typ, key)
	}
	obj.Synced = true
	if version > 0 {
		obj.Version = version
		if obj.Data != nil {
			obj.Data["version"] = version
		}
	}
	return nil
}

func (m *MemoryStore) QueuedKeys(ctx context.Context, lib Library, typ ObjectType) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.lib(lib).queue[typ]...), nil
}

func (m *MemoryStore) QueueKeys(ctx context.Context, lib Library, typ ObjectType, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lib(lib)
	seen := make(map[string]bool, len(l.queue[typ]))
	for _, k := range l.queue[typ] {
		seen[k] = true
	}
	for _, k := range keys {
		if !seen[k] {
			l.queue[typ] = append(l.queue[typ], k)
			seen[k] = true
		}
	}
	return nil
}

func (m *MemoryStore) UnqueueKeys(ctx context.Context, lib Library, typ ObjectType, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lib(lib)
	drop := make(map[string]bool, len(keys))
	for _, k := range keys {
		drop[k] = true
	}
	var kept []string
	for _, k := range l.queue[typ] {
		if !drop[k] {
			kept = append(kept, k)
		}
	}
	l.queue[typ] = kept
	return nil
}

func (m *MemoryStore) DeletedKeys(ctx context.Context, lib Library, typ ObjectType) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.lib(lib).deleted[typ]...), nil
}

func (m *MemoryStore) AddDeleted(ctx context.Context, lib Library, typ ObjectType, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lib(lib)
	for _, k := range l.deleted[typ] {
		if k == key {
			return nil
		}
	}
	l.deleted[typ] = append(l.deleted[typ], key)
	return nil
}

func (m *MemoryStore) RemoveDeleted(ctx context.Context, lib Library, typ ObjectType, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.lib(lib)
	drop := make(map[string]bool, len(keys))
	for _, k := range keys {
		drop[k] = true
	}
	var kept []string
	for _, k := range l.deleted[typ] {
		if !drop[k] {
			kept = append(kept, k)
		}
	}
	l.deleted[typ] = kept
	return nil
}

func cacheKey(typ ObjectType, key string, version int) string {
	return string(typ) + "|" + key + "|" + strconv.Itoa(version)
}

func (m *MemoryStore) GetCache(ctx context.Context, lib Library, typ ObjectType, key string, version int) (map[string]any, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.lib(lib).cache[cacheKey(typ, key, version)]
	if !ok {
		return nil, false, nil
	}
	return cloneMap(data), true, nil
}

func (m *MemoryStore) PutCache(ctx context.Context, lib Library, typ ObjectType, key string, version int, data map[string]any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lib(lib).cache[cacheKey(typ, key, version)] = cloneMap(data)
	return nil
}

func (m *MemoryStore) Settings(ctx context.Context, lib Library) (map[string]Setting, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]Setting, len(m.lib(lib).settings))
	for k, v := range m.lib(lib).settings {
		out[k] = v
	}
	return out, nil
}

func (m *MemoryStore) GetSetting(ctx context.Context, lib Library, key string) (Setting, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.lib(lib).settings[key]
	return s, ok, nil
}

func (m *MemoryStore) PutSetting(ctx context.Context, lib Library, key string, setting Setting) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lib(lib).settings[key] = setting
	return nil
}

func (m *MemoryStore) DeleteSetting(ctx context.Context, lib Library, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.lib(lib).settings, key)
	return nil
}

func (m *MemoryStore) FullTextVersion(ctx context.Context, lib Library) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lib(lib).fullTextVer, nil
}

func (m *MemoryStore) SetFullTextVersion(ctx context.Context, lib Library, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lib(lib).fullTextVer = version
	return nil
}

func (m *MemoryStore) GetFullText(ctx context.Context, lib Library, itemKey string) (string, int, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ft, ok := m.lib(lib).fullText[itemKey]
	if !ok {
		return "", 0, false, nil
	}
	return ft.content, ft.version, true, nil
}

func (m *MemoryStore) PutFullText(ctx context.Context, lib Library, itemKey string, content string, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lib(lib).fullText[itemKey] = memFullText{content: content, version: version, synced: true}
	return nil
}

func (m *MemoryStore) SetUnsyncedFullText(ctx context.Context, lib Library, itemKey string, content string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ft := m.lib(lib).fullText[itemKey]
	ft.content = content
	ft.synced = false
	m.lib(lib).fullText[itemKey] = ft
	return nil
}

func (m *MemoryStore) UnsyncedFullText(ctx context.Context, lib Library, maxItems int, maxBytes int) ([]FullTextItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var keys []string
	for key, ft := range m.lib(lib).fullText {
		if !ft.synced {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	var out []FullTextItem
	total := 0
	for _, key := range keys {
		ft := m.lib(lib).fullText[key]
		if len(out) >= maxItems {
			break
		}
		if total+len(ft.content) > maxBytes && len(out) > 0 {
			break
		}
		out = append(out, FullTextItem{Key: key, Content: ft.content, IndexedChars: len(ft.content), TotalChars: len(ft.content)})
		total += len(ft.content)
	}
	return out, nil
}

func (m *MemoryStore) MarkFullTextSynced(ctx context.Context, lib Library, keys []string, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, key := range keys {
		ft := m.lib(lib).fullText[key]
		ft.synced = true
		ft.version = version
		m.lib(lib).fullText[key] = ft
	}
	return nil
}

type MemoryFiles struct {
	mu    sync.Mutex
	files map[string]*memFile
}

type memFile struct {
	data  []byte
	mtime int64
}

func NewMemoryFiles() *MemoryFiles {
	return &MemoryFiles{files: make(map[string]*memFile)}
}

func (m *MemoryFiles) Stat(ctx context.Context, key string) (FileInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[key]
	if !ok {
		return FileInfo{}, nil
	}
	return FileInfo{Exists: true, Size: int64(len(f.data)), ModTime: f.mtime}, nil
}

func (m *MemoryFiles) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[key]
	if !ok {
		return nil, fmt.Errorf("file %s not found", key)
	}
	return io.NopCloser(bytes.NewReader(f.data)), nil
}

func (m *MemoryFiles) Create(ctx context.Context, key string) (io.WriteCloser, error) {
	return &memWriter{files: m, key: key}, nil
}

func (m *MemoryFiles) SetModTime(ctx context.Context, key string, mtime int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[key]
	if !ok {
		return fmt.Errorf("file %s not found", key)
	}
	f.mtime = mtime
	return nil
}

func (m *MemoryFiles) Remove(ctx context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, key)
	return nil
}

type memWriter struct {
	files *MemoryFiles
	key   string
	buf   bytes.Buffer
	once  sync.Once
}

func (w *memWriter) Write(p []byte) (int, error) {
	return w.buf.Write(p)
}

func (w *memWriter) Close() error {
	var err error
	w.once.Do(func() {
		w.files.mu.Lock()
		defer w.files.mu.Unlock()
		w.files.files[w.key] = &memFile{data: append([]byte(nil), w.buf.Bytes()...)}
	})
	return err
}

func (m *MemoryFiles) Put(key string, data []byte, mtime int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[key] = &memFile{data: append([]byte(nil), data...), mtime: mtime}
}

func (m *MemoryFiles) Get(key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[key]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), f.data...), true
}

func cloneObject(obj *Object) *Object {
	if obj == nil {
		return nil
	}
	return &Object{Key: obj.Key, Version: obj.Version, Synced: obj.Synced, Data: cloneMap(obj.Data)}
}

func cloneMap(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneMap(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = cloneValue(item)
		}
		return out
	case []string:
		return append([]string(nil), x...)
	}
	return v
}
