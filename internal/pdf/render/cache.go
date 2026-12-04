package render

import (
	"container/list"
	"sync"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/font"
	"gotero/internal/pdf/raster"
)

type glyphKey struct {
	f          *font.Font
	gid        int
	a, b, c, d int32
	fx, fy     uint8
	hs         int32
}

type glyphEntry struct {
	key  glyphKey
	mask *raster.Mask
	ox   int
	oy   int
}

const glyphShards = 16

type glyphShard struct {
	mu     sync.Mutex
	glyphs map[glyphKey]*list.Element
	lru    *list.List
	bytes  int64
}

func (k *glyphKey) shard() int {
	h := uint32(k.gid)*0x9e3779b1 ^ uint32(k.a)*0x85ebca6b ^ uint32(k.d)*0xc2b2ae35 ^ uint32(k.fx)<<3 ^ uint32(k.fy)<<5
	return int(h>>28) & (glyphShards - 1)
}

type Cache struct {
	mu       sync.Mutex
	fonts    map[cos.Ref]*font.Font
	shards   [glyphShards]glyphShard
	limit    int64
	images   map[imgKey]*list.Element
	imageLRU *list.List
	imgBytes int64
	imgLimit int64
}

func NewCache(limit int64) *Cache {
	if limit <= 0 {
		limit = 48 << 20
	}
	c := &Cache{
		fonts:    map[cos.Ref]*font.Font{},
		limit:    limit / 2 / glyphShards,
		images:   map[imgKey]*list.Element{},
		imageLRU: list.New(),
		imgLimit: limit / 2,
	}
	for i := range c.shards {
		c.shards[i].glyphs = map[glyphKey]*list.Element{}
		c.shards[i].lru = list.New()
	}
	return c
}

func (c *Cache) font(ref cos.Ref) (*font.Font, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f, ok := c.fonts[ref]
	return f, ok
}

func (c *Cache) putFont(ref cos.Ref, f *font.Font) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.fonts) > 4096 {
		clear(c.fonts)
	}
	c.fonts[ref] = f
}

func (c *Cache) glyph(k glyphKey) (*glyphEntry, bool) {
	sh := &c.shards[k.shard()]
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if e, ok := sh.glyphs[k]; ok {
		sh.lru.MoveToFront(e)
		return e.Value.(*glyphEntry), true
	}
	return nil, false
}

func (c *Cache) putGlyph(g *glyphEntry) {
	sh := &c.shards[g.key.shard()]
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if _, ok := sh.glyphs[g.key]; ok {
		return
	}
	sh.glyphs[g.key] = sh.lru.PushFront(g)
	sh.bytes += int64(len(g.mask.Pix)) + 96
	for sh.bytes > c.limit && sh.lru.Len() > 0 {
		e := sh.lru.Back()
		v := e.Value.(*glyphEntry)
		sh.lru.Remove(e)
		delete(sh.glyphs, v.key)
		sh.bytes -= int64(len(v.mask.Pix)) + 96
	}
}

type imgEntry struct {
	key imgKey
	img *pimage
}

func (c *Cache) image(k imgKey) (*pimage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.images[k]; ok {
		c.imageLRU.MoveToFront(e)
		return e.Value.(*imgEntry).img, true
	}
	return nil, false
}

func (c *Cache) putImage(k imgKey, img *pimage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.images[k]; ok || img.size() > c.imgLimit {
		return
	}
	c.images[k] = c.imageLRU.PushFront(&imgEntry{key: k, img: img})
	c.imgBytes += img.size()
	for c.imgBytes > c.imgLimit && c.imageLRU.Len() > 0 {
		e := c.imageLRU.Back()
		v := e.Value.(*imgEntry)
		c.imageLRU.Remove(e)
		delete(c.images, v.key)
		c.imgBytes -= v.img.size()
	}
}

func (c *Cache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.fonts)
	clear(c.images)
	c.imageLRU.Init()
	c.imgBytes = 0
	c.mu.Unlock()
	for i := range c.shards {
		sh := &c.shards[i]
		sh.mu.Lock()
		clear(sh.glyphs)
		sh.lru.Init()
		sh.bytes = 0
		sh.mu.Unlock()
	}
}

func (c *Cache) Stats() (glyphs int, glyphBytes int64, images int, imageBytes int64) {
	for i := range c.shards {
		sh := &c.shards[i]
		sh.mu.Lock()
		glyphs += len(sh.glyphs)
		glyphBytes += sh.bytes
		sh.mu.Unlock()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return glyphs, glyphBytes, len(c.images), c.imgBytes
}
