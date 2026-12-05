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

type imgFlight struct {
	done  chan struct{}
	img   *pimage
	alpha *pimage
}

type themeImgKey struct {
	ref    cos.Ref
	level  int
	bg     [3]uint8
	fg     [3]uint8
	invert bool
	full   bool
}

type themeImgEntry struct {
	key themeImgKey
	img *pimage
	dim float64
}

type globalsEntry struct {
	ref cos.Ref
	val any
}

type Cache struct {
	mu            sync.Mutex
	fonts         map[cos.Ref]*font.Font
	shards        [glyphShards]glyphShard
	limit         int64
	images        map[imgKey]*list.Element
	imageLRU      *list.List
	imgBytes      int64
	imgLimit      int64
	singleMax     int64
	flights       map[imgKey]*imgFlight
	themed        map[themeImgKey]*list.Element
	themedLRU     *list.List
	themedBytes   int64
	themedLimit   int64
	globals       map[cos.Ref]*list.Element
	globalsLRU    *list.List
	globalsFlight map[cos.Ref]*globalsFlight
}

type globalsFlight struct {
	done chan struct{}
	val  any
	err  error
}

func NewCache(limit int64) *Cache {
	defaultBudget := limit <= 0
	if defaultBudget {
		limit = 24 << 20
	}
	imgLimit := limit * 2 / 3
	glyphLimit := limit / 3
	singleMax := imgLimit
	if defaultBudget && singleMax < 96<<20 {
		singleMax = 96 << 20
	}
	themedLimit := min(imgLimit/2, 48<<20)
	c := &Cache{
		fonts:         map[cos.Ref]*font.Font{},
		limit:         glyphLimit / glyphShards,
		images:        map[imgKey]*list.Element{},
		imageLRU:      list.New(),
		imgLimit:      imgLimit,
		singleMax:     singleMax,
		flights:       map[imgKey]*imgFlight{},
		themed:        map[themeImgKey]*list.Element{},
		themedLRU:     list.New(),
		themedLimit:   themedLimit,
		globals:       map[cos.Ref]*list.Element{},
		globalsLRU:    list.New(),
		globalsFlight: map[cos.Ref]*globalsFlight{},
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

// imageHigher finds the closest cached higher-resolution level (level < k) for
// the same image ref and kind so zooming out or rendering thumbnails can
// downsample from memory instead of re-decoding the compressed stream.
func (c *Cache) imageHigher(ref cos.Ref, level int, kind imgKind) (*pimage, int, bool) {
	if level <= 0 {
		return nil, 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for j := level - 1; j >= 0; j-- {
		k := imgKey{ref: ref, level: j, kind: kind}
		if e, ok := c.images[k]; ok {
			c.imageLRU.MoveToFront(e)
			return e.Value.(*imgEntry).img, j, true
		}
	}
	return nil, 0, false
}

func (c *Cache) putImage(k imgKey, img *pimage) {
	if img == nil {
		return
	}
	sz := img.size()
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.images[k]; ok || sz > c.singleMax {
		return
	}
	// If this single large image exceeds imgLimit (up to singleMax), evict older
	// entries so the active zoomed scanned page stays cached for tiled panning.
	for c.imgBytes+sz > c.imgLimit && c.imageLRU.Len() > 0 {
		e := c.imageLRU.Back()
		v := e.Value.(*imgEntry)
		c.imageLRU.Remove(e)
		delete(c.images, v.key)
		c.imgBytes -= v.img.size()
	}
	c.images[k] = c.imageLRU.PushFront(&imgEntry{key: k, img: img})
	c.imgBytes += sz
}

// doImage deduplicates concurrent decodes of the same image key (e.g. multiple
// tile workers rendering the same zoomed scanned page simultaneously).
func (c *Cache) doImage(key imgKey, load func() (*pimage, *pimage)) (*pimage, *pimage) {
	c.mu.Lock()
	if e, ok := c.images[key]; ok {
		c.imageLRU.MoveToFront(e)
		img := e.Value.(*imgEntry).img
		var a *pimage
		if key.kind == kindColor {
			if ae, ok := c.images[imgKey{ref: key.ref, level: key.level, kind: kindKeyAlpha}]; ok {
				c.imageLRU.MoveToFront(ae)
				a = ae.Value.(*imgEntry).img
			}
		}
		c.mu.Unlock()
		return img, a
	}
	if fl, ok := c.flights[key]; ok {
		c.mu.Unlock()
		<-fl.done
		return fl.img, fl.alpha
	}
	fl := &imgFlight{done: make(chan struct{})}
	c.flights[key] = fl
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.flights, key)
		c.mu.Unlock()
		close(fl.done)
	}()

	img, a := load()
	fl.img, fl.alpha = img, a
	if img != nil {
		c.putImage(key, img)
		if a != nil {
			c.putImage(imgKey{ref: key.ref, level: key.level, kind: kindKeyAlpha}, a)
		}
	}
	return img, a
}

func (c *Cache) themedImage(k themeImgKey) (*pimage, float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.themed[k]; ok {
		c.themedLRU.MoveToFront(e)
		v := e.Value.(*themeImgEntry)
		return v.img, v.dim, true
	}
	return nil, 0, false
}

func (c *Cache) putThemedImage(k themeImgKey, img *pimage, dim float64) {
	if img == nil {
		return
	}
	sz := img.size()
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.themed[k]; ok || sz > c.themedLimit {
		return
	}
	for c.themedBytes+sz > c.themedLimit && c.themedLRU.Len() > 0 {
		e := c.themedLRU.Back()
		v := e.Value.(*themeImgEntry)
		c.themedLRU.Remove(e)
		delete(c.themed, v.key)
		c.themedBytes -= v.img.size()
	}
	c.themed[k] = c.themedLRU.PushFront(&themeImgEntry{key: k, img: img, dim: dim})
	c.themedBytes += sz
}

func (c *Cache) doGlobals(ref cos.Ref, load func() (any, error)) (any, error) {
	c.mu.Lock()
	if e, ok := c.globals[ref]; ok {
		c.globalsLRU.MoveToFront(e)
		val := e.Value.(*globalsEntry).val
		c.mu.Unlock()
		return val, nil
	}
	if fl, ok := c.globalsFlight[ref]; ok {
		c.mu.Unlock()
		<-fl.done
		return fl.val, fl.err
	}
	fl := &globalsFlight{done: make(chan struct{})}
	c.globalsFlight[ref] = fl
	c.mu.Unlock()

	defer func() {
		c.mu.Lock()
		delete(c.globalsFlight, ref)
		c.mu.Unlock()
		close(fl.done)
	}()

	val, err := load()
	fl.val, fl.err = val, err
	if err == nil && val != nil {
		c.mu.Lock()
		if _, ok := c.globals[ref]; !ok {
			c.globals[ref] = c.globalsLRU.PushFront(&globalsEntry{ref: ref, val: val})
			for c.globalsLRU.Len() > 16 {
				e := c.globalsLRU.Back()
				v := e.Value.(*globalsEntry)
				c.globalsLRU.Remove(e)
				delete(c.globals, v.ref)
			}
		}
		c.mu.Unlock()
	}
	return val, err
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
	clear(c.themed)
	c.themedLRU.Init()
	c.themedBytes = 0
	clear(c.globals)
	c.globalsLRU.Init()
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
