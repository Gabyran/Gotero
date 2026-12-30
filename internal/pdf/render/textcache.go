package render

import (
	"container/list"
	"sync"

	"gotero/internal/pdf/cos"
)

const (
	noTextFormCap  = 4096
	textCacheLimit = 4 << 20
)

type textCacheEntry struct {
	key  uint64
	val  any
	size int64
}

type textCache struct {
	mu          sync.Mutex
	noTextForms map[cos.Ref]struct{}
	pages       map[uint64]*list.Element
	lru         list.List
	bytes       int64
}

func (t *textCache) clear() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.noTextForms = nil
	t.pages = nil
	t.lru.Init()
	t.bytes = 0
}

func (c *Cache) isNoTextForm(ref cos.Ref) bool {
	if c == nil || ref.Num == 0 {
		return false
	}
	t := &c.texts
	t.mu.Lock()
	defer t.mu.Unlock()
	_, hit := t.noTextForms[ref]
	return hit
}

func (c *Cache) markNoTextForm(ref cos.Ref) {
	if c == nil || ref.Num == 0 {
		return
	}
	t := &c.texts
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.noTextForms == nil || len(t.noTextForms) >= noTextFormCap {
		t.noTextForms = map[cos.Ref]struct{}{}
	}
	t.noTextForms[ref] = struct{}{}
}

func (c *Cache) LookupText(key uint64) (any, bool) {
	if c == nil {
		return nil, false
	}
	t := &c.texts
	t.mu.Lock()
	defer t.mu.Unlock()
	el, hit := t.pages[key]
	if !hit {
		return nil, false
	}
	t.lru.MoveToFront(el)
	return el.Value.(*textCacheEntry).val, true
}

func (c *Cache) StoreText(key uint64, val any, size int64) {
	if c == nil || size <= 0 || size > textCacheLimit {
		return
	}
	t := &c.texts
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pages == nil {
		t.pages = map[uint64]*list.Element{}
	}
	if el, hit := t.pages[key]; hit {
		t.drop(el)
	}
	t.pages[key] = t.lru.PushFront(&textCacheEntry{key: key, val: val, size: size})
	t.bytes += size
	for t.bytes > textCacheLimit {
		t.drop(t.lru.Back())
	}
}

func (t *textCache) drop(el *list.Element) {
	ent := t.lru.Remove(el).(*textCacheEntry)
	delete(t.pages, ent.key)
	t.bytes -= ent.size
}

func (c *Cache) TextStats() (pages int, bytes int64) {
	if c == nil {
		return 0, 0
	}
	c.texts.mu.Lock()
	defer c.texts.mu.Unlock()
	return len(c.texts.pages), c.texts.bytes
}
