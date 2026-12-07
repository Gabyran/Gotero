//go:build mygo_v0_pending

package app

import (
	"math"

	"github.com/egoist/mygo/ui"
	"gotero/internal/nreader"
)

const (
	tileLimit = 12 << 20
	tileSize  = 1024
)

func (r *nativeReader) pageTiles(page int) []nreader.Request {
	full := r.pageRequest(page)
	if full.W*full.H <= tileLimit {
		return []nreader.Request{full}
	}
	box := r.layout.Pages[page]
	x0 := max(0, int((r.scrollX-box.X)*r.ratio))
	x1 := min(full.W, int((r.scrollX+r.viewW-box.X)*r.ratio)+1)
	y0 := max(0, int((r.scroll-r.viewH*0.15-box.Y)*r.ratio))
	y1 := min(full.H, int((r.scroll+r.viewH*1.25-box.Y)*r.ratio)+1)
	var out []nreader.Request
	for ty := y0 / tileSize * tileSize; ty < y1; ty += tileSize {
		for tx := x0 / tileSize * tileSize; tx < x1; tx += tileSize {
			t := full
			t.X, t.Y = tx, ty
			t.W, t.H = min(tileSize, full.W-tx), min(tileSize, full.H-ty)
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		t := full
		t.W, t.H = min(tileSize, full.W), min(tileSize, full.H)
		out = append(out, t)
	}
	return out
}

func (r *nativeReader) missing(tiles []nreader.Request) bool {
	for _, t := range tiles {
		if r.bmps[t.Key()] == nil {
			return true
		}
	}
	return false
}

func (r *nativeReader) wholePage(k nreader.TileKey) bool {
	if k.X != 0 || k.Y != 0 || k.Page >= len(r.layout.Pages) {
		return false
	}
	box := r.layout.Pages[k.Page]
	w := box.W / r.layout.Zoom * k.Scale
	h := box.H / r.layout.Zoom * k.Scale
	return math.Abs(float64(float32(k.W)-w)) <= 2 && math.Abs(float64(float32(k.H)-h)) <= 2
}

func (r *nativeReader) stand(page int, want float32) []nreader.TileKey {
	if r.layout == nil || want <= 0 {
		return nil
	}
	dist := func(s float32) float64 { return math.Abs(math.Log(float64(s / want))) }
	var full nreader.TileKey
	var tile float32
	df, dt := math.Inf(1), math.Inf(1)
	for k := range r.bmps {
		if k.Page != page || k.Rotate != r.rotate || k.Scale == want || k.Scale <= 0 {
			continue
		}
		d := dist(k.Scale)
		if r.wholePage(k) {
			if d < df {
				full, df = k, d
			}
		} else if d < dt {
			tile, dt = k.Scale, d
		}
	}
	var out []nreader.TileKey
	if !math.IsInf(df, 1) {
		out = append(out, full)
	}
	if dt < df {
		for k := range r.bmps {
			if k.Page == page && k.Rotate == r.rotate && k.Scale == tile && !r.wholePage(k) {
				out = append(out, k)
			}
		}
	}
	return out
}

func (r *nativeReader) drawKey(p *ui.Painter, k nreader.TileKey, page ui.Rect) {
	e := r.bmps[k]
	if e == nil || k.Scale <= 0 {
		return
	}
	e.used = r.frame
	f := r.layout.Zoom / k.Scale
	p.Image(e.bmp, ui.Rect{X: page.X + float32(k.X)*f, Y: page.Y + float32(k.Y)*f, W: float32(k.W) * f, H: float32(k.H) * f}, ui.FillBox)
	if !e.released {
		e.bmp.ReleasePixels()
		e.released = true
	}
}
