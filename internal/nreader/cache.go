package nreader

import (
	"container/list"
	"image"
	"sync"
)

type TileKey struct {
	Page       int
	SkipMarkup bool
	Rotate     int
	X          int
	Y          int
	W          int
	H          int
	Scale      float32
	Theme      string
}

type Cache struct {
	mu     sync.Mutex
	pool   *Pool
	budget int64
	bytes  int64
	items  map[TileKey]*list.Element
	order  *list.List
	evicts int
}

type cacheEntry struct {
	key TileKey
	img *image.RGBA
}

func NewCache(pool *Pool, budget int64) *Cache {
	if budget < 1<<20 {
		budget = 1 << 20
	}
	return &Cache{pool: pool, budget: budget, items: map[TileKey]*list.Element{}, order: list.New()}
}

func (c *Cache) Get(k TileKey) *image.RGBA {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[k]
	if !ok {
		return nil
	}
	c.order.MoveToFront(el)
	return el.Value.(*cacheEntry).img
}

func (c *Cache) Has(k TileKey) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.items[k]
	return ok
}

func (c *Cache) Put(k TileKey, img *image.RGBA) {
	if img == nil {
		return
	}
	size := imageBytes(img.Bounds().Dx(), img.Bounds().Dy())
	c.mu.Lock()
	if el, ok := c.items[k]; ok {
		old := el.Value.(*cacheEntry)
		prev := old.img
		c.bytes -= imageBytes(prev.Bounds().Dx(), prev.Bounds().Dy())
		old.img = img
		c.bytes += size
		c.order.MoveToFront(el)
		c.trimLocked()
		c.mu.Unlock()
		if c.pool != nil && prev != nil && prev != img {
			c.pool.Put(prev)
		}
		return
	}
	el := c.order.PushFront(&cacheEntry{key: k, img: img})
	c.items[k] = el
	c.bytes += size
	c.trimLocked()
	c.mu.Unlock()
}

func (c *Cache) trimLocked() {
	for c.bytes > c.budget && c.order.Len() > 1 {
		el := c.order.Back()
		if el == nil {
			return
		}
		entry := el.Value.(*cacheEntry)
		c.order.Remove(el)
		delete(c.items, entry.key)
		c.bytes -= imageBytes(entry.img.Bounds().Dx(), entry.img.Bounds().Dy())
		c.evicts++
		if c.pool != nil {
			c.pool.Put(entry.img)
		}
	}
}

func (c *Cache) Drop(keep func(TileKey) bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, el := range c.items {
		if keep != nil && keep(k) {
			continue
		}
		entry := el.Value.(*cacheEntry)
		c.order.Remove(el)
		delete(c.items, k)
		c.bytes -= imageBytes(entry.img.Bounds().Dx(), entry.img.Bounds().Dy())
		if c.pool != nil {
			c.pool.Put(entry.img)
		}
	}
}

func (c *Cache) Clear() {
	c.Drop(nil)
}

func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

func (c *Cache) Bytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytes
}

func (c *Cache) Evicts() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.evicts
}

func (c *Cache) Take(k TileKey) *image.RGBA {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[k]
	if !ok {
		return nil
	}
	entry := el.Value.(*cacheEntry)
	c.order.Remove(el)
	delete(c.items, k)
	c.bytes -= imageBytes(entry.img.Bounds().Dx(), entry.img.Bounds().Dy())
	return entry.img
}
