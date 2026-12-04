package nreader

import (
	"image"
	"sync"
)

type bufferKey struct {
	W int
	H int
}

type Pool struct {
	mu       sync.Mutex
	maxItems int
	maxBytes int64
	free     map[bufferKey][]*image.RGBA
	idle     int
	bytes    int64
	live     int
	liveMax  int
	total    int64
	gets     int
	reused   int
}

func NewPool(maxItems int, maxBytes int64) *Pool {
	if maxItems < 1 {
		maxItems = 1
	}
	if maxBytes < 1<<20 {
		maxBytes = 1 << 20
	}
	return &Pool{maxItems: maxItems, maxBytes: maxBytes, free: map[bufferKey][]*image.RGBA{}}
}

func imageBytes(w, h int) int64 {
	return int64(w) * int64(h) * 4
}

func (p *Pool) Get(w, h int) *image.RGBA {
	k := bufferKey{W: w, H: h}
	p.mu.Lock()
	if stack := p.free[k]; len(stack) > 0 {
		last := len(stack) - 1
		img := stack[last]
		stack[last] = nil
		if last == 0 {
			delete(p.free, k)
		} else {
			p.free[k] = stack[:last]
		}
		p.idle--
		p.bytes -= imageBytes(w, h)
		p.live++
		p.liveMax = max(p.liveMax, p.live)
		p.gets++
		p.reused++
		p.mu.Unlock()
		return img
	}
	p.mu.Unlock()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	p.mu.Lock()
	p.live++
	p.liveMax = max(p.liveMax, p.live)
	p.gets++
	p.total += imageBytes(w, h)
	p.mu.Unlock()
	return img
}

func (p *Pool) Put(img *image.RGBA) {
	if img == nil {
		return
	}
	b := img.Bounds()
	k := bufferKey{W: b.Dx(), H: b.Dy()}
	size := imageBytes(k.W, k.H)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.live--
	if p.live < 0 {
		p.live = 0
	}
	if p.idle >= p.maxItems || p.bytes+size > p.maxBytes {
		p.trimLocked(p.idle - p.maxItems + 1)
		if p.idle >= p.maxItems || p.bytes+size > p.maxBytes {
			return
		}
	}
	p.free[k] = append(p.free[k], img)
	p.idle++
	p.bytes += size
}

func (p *Pool) trimLocked(n int) {
	for n > 0 && p.idle > 0 {
		dropped := false
		for k, stack := range p.free {
			if len(stack) == 0 {
				delete(p.free, k)
				continue
			}
			last := len(stack) - 1
			stack[last] = nil
			if last == 0 {
				delete(p.free, k)
			} else {
				p.free[k] = stack[:last]
			}
			p.idle--
			p.bytes -= imageBytes(k.W, k.H)
			n--
			dropped = true
			break
		}
		if !dropped {
			break
		}
	}
}

type PoolStats struct {
	Idle     int
	IdleMax  int
	Bytes    int64
	ByteMax  int64
	Live     int
	LiveMax  int
	Gets     int
	Reused   int
	Allocd   int64
	HitRatio float64
}

func (p *Pool) Stats() PoolStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := PoolStats{
		Idle:    p.idle,
		IdleMax: p.maxItems,
		Bytes:   p.bytes,
		ByteMax: p.maxBytes,
		Live:    p.live,
		LiveMax: p.liveMax,
		Gets:    p.gets,
		Reused:  p.reused,
		Allocd:  p.total,
	}
	if p.gets > 0 {
		st.HitRatio = float64(p.reused) / float64(p.gets)
	}
	return st
}

func (p *Pool) Trim() {
	p.mu.Lock()
	p.trimLocked(p.idle)
	p.mu.Unlock()
}
