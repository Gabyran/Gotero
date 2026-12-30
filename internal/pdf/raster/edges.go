package raster

import (
	"image"
	"math"
)

type Edge struct {
	AX, AY float32
	BX, BY float32
	DxDy   float32
	Dir    float32
}

type EdgeList struct {
	Edges []Edge
	MinX  float32
	MinY  float32
	MaxX  float32
	MaxY  float32
}

func (el EdgeList) Empty() bool { return len(el.Edges) == 0 }

type EdgeCollector struct {
	ox, oy float64
	pen    [2]float32
	start  [2]float32
	edges  []Edge
	minX   float32
	minY   float32
	maxX   float32
	maxY   float32
	has    bool
}

func (ec *EdgeCollector) Reset(ox, oy float64) {
	ec.ox = ox
	ec.oy = oy
	ec.pen = [2]float32{}
	ec.start = [2]float32{}
	ec.edges = ec.edges[:0]
	ec.has = false
}

func (ec *EdgeCollector) MoveTo(x, y float64) {
	ec.closeSub()
	p := [2]float32{float32(x - ec.ox), float32(y - ec.oy)}
	ec.pen, ec.start = p, p
}

func (ec *EdgeCollector) closeSub() {
	if ec.pen != ec.start {
		ec.line(ec.start[0], ec.start[1])
	}
}

func (ec *EdgeCollector) LineTo(x, y float64) {
	ec.line(float32(x-ec.ox), float32(y-ec.oy))
}

func (ec *EdgeCollector) ClosePath() {
	ec.closeSub()
	ec.pen = ec.start
}

func (ec *EdgeCollector) line(bx, by float32) {
	ax, ay := ec.pen[0], ec.pen[1]
	ec.pen = [2]float32{bx, by}
	if ax != ax || ay != ay || bx != bx || by != by {
		return
	}
	dir := float32(1)
	if ay > by {
		dir = -1
		ax, ay, bx, by = bx, by, ax, ay
	}
	if by-ay <= 1e-9 {
		return
	}
	dxdy := (bx - ax) / (by - ay)
	if dxdy != dxdy || math.IsInf(float64(dxdy), 0) {
		return
	}
	loX, hiX := ax, bx
	if loX > hiX {
		loX, hiX = hiX, loX
	}
	if !ec.has {
		ec.minX, ec.maxX = loX, hiX
		ec.minY, ec.maxY = ay, by
		ec.has = true
	} else {
		if loX < ec.minX {
			ec.minX = loX
		}
		if hiX > ec.maxX {
			ec.maxX = hiX
		}
		if ay < ec.minY {
			ec.minY = ay
		}
		if by > ec.maxY {
			ec.maxY = by
		}
	}
	ec.edges = append(ec.edges, Edge{
		AX: ax, AY: ay, BX: bx, BY: by, DxDy: dxdy, Dir: dir,
	})
}

func (ec *EdgeCollector) Finish() EdgeList {
	ec.closeSub()
	if len(ec.edges) == 0 {
		return EdgeList{}
	}
	out := make([]Edge, len(ec.edges))
	copy(out, ec.edges)
	return EdgeList{
		Edges: out,
		MinX:  ec.minX,
		MinY:  ec.minY,
		MaxX:  ec.maxX,
		MaxY:  ec.maxY,
	}
}

func ceilPos32(v float32) int {
	i := int(v)
	if float32(i) < v {
		i++
	}
	return i
}

func (z *Rasterizer) AddEdges(el EdgeList, offX, offY float32) {
	if len(el.Edges) == 0 || z.w == 0 || z.h == 0 {
		return
	}
	h := float32(z.h)
	eMinY := el.MinY + offY
	eMaxY := el.MaxY + offY
	if eMaxY <= 0 || eMinY >= h {
		return
	}
	w := z.w
	eMinX := el.MinX + offX
	eMaxX := el.MaxX + offX
	z.touched = true
	z.dirty = true
	if n := w * z.h; n > z.dirtyLen {
		z.dirtyLen = n
	}
	if float64(eMinX) < z.minX {
		z.minX = float64(eMinX)
	}
	if float64(eMaxX) > z.maxX {
		z.maxX = float64(eMaxX)
	}
	if float64(eMinY) < z.minY {
		z.minY = float64(eMinY)
	}
	if float64(eMaxY) > z.maxY {
		z.maxY = float64(eMaxY)
	}
	acc := z.acc
	if eMinY >= 0 && eMaxY <= h && eMinX >= 0.5 && eMaxX <= float32(w)-1.5 {
		for _, e := range el.Edges {
			ax := e.AX + offX
			ay := e.AY + offY
			by := e.BY + offY
			dir := e.Dir
			y0 := int(ay)
			y1 := ceilPos32(by)
			if y1 > z.h {
				y1 = z.h
			}
			if y0+1 == y1 {
				bx := e.BX + offX
				d := (by - ay) * dir
				x0, x1 := ax, bx
				if x0 > x1 {
					x0, x1 = x1, x0
				}
				row := acc[y0*w : y0*w+w]
				x0i := int(x0)
				x0f := float32(x0i)
				if x1 <= x0f+1 {
					xm := 0.5*(ax+bx) - x0f
					row[x0i] += d - d*xm
					row[x0i+1] += d * xm
					continue
				}
				x1i := ceilPos32(x1)
				x1c := float32(x1i)
				s := 1 / (x1 - x0)
				fx0 := x0 - x0f
				om := 1 - fx0
				a0 := 0.5 * s * om * om
				fx1 := x1 - x1c + 1
				am := 0.5 * s * fx1 * fx1
				row[x0i] += d * a0
				if x1i == x0i+2 {
					row[x0i+1] += d * (1 - a0 - am)
				} else {
					a1 := s * (1.5 - fx0)
					row[x0i+1] += d * (a1 - a0)
					ds := d * s
					for xi := x0i + 2; xi < x1i-1; xi++ {
						row[xi] += ds
					}
					a2 := a1 + s*float32(x1i-x0i-3)
					row[x1i-1] += d * (1 - a2 - am)
				}
				row[x1i] += d * am
				continue
			}
			dxdy := e.DxDy
			bx := e.BX + offX
			loX, hiX := min(ax, bx), max(ax, bx)
			x := ax
			for y := y0; y < y1; y++ {
				row := acc[y*w : y*w+w]
				fy := float32(y)
				lo := fy
				if ay > lo {
					lo = ay
				}
				hi := fy + 1
				if by < hi {
					hi = by
				}
				dy := hi - lo
				if dy <= 0 {
					continue
				}
				xn := min(max(x+dxdy*dy, loX), hiX)
				d := dy * dir
				x0, x1 := x, xn
				if x0 > x1 {
					x0, x1 = x1, x0
				}
				x0i := int(x0)
				x0f := float32(x0i)
				if x1 <= x0f+1 {
					xm := 0.5*(x+xn) - x0f
					row[x0i] += d - d*xm
					row[x0i+1] += d * xm
				} else {
					x1i := ceilPos32(x1)
					x1c := float32(x1i)
					s := 1 / (x1 - x0)
					fx0 := x0 - x0f
					om := 1 - fx0
					a0 := 0.5 * s * om * om
					fx1 := x1 - x1c + 1
					am := 0.5 * s * fx1 * fx1
					row[x0i] += d * a0
					if x1i == x0i+2 {
						row[x0i+1] += d * (1 - a0 - am)
					} else {
						a1 := s * (1.5 - fx0)
						row[x0i+1] += d * (a1 - a0)
						ds := d * s
						for xi := x0i + 2; xi < x1i-1; xi++ {
							row[xi] += ds
						}
						a2 := a1 + s*float32(x1i-x0i-3)
						row[x1i-1] += d * (1 - a2 - am)
					}
					row[x1i] += d * am
				}
				x = xn
			}
		}
		return
	}
	for _, e := range el.Edges {
		ay := e.AY + offY
		by := e.BY + offY
		if by <= 0 || ay >= h {
			continue
		}
		x := e.AX + offX
		dxdy := e.DxDy
		dir := e.Dir
		if ay < 0 {
			x -= ay * dxdy
			ay = 0
		}
		if by > h {
			by = h
		}
		y0 := int(ay)
		y1 := ceilPos32(by)
		if y1 > z.h {
			y1 = z.h
		}
		for y := y0; y < y1; y++ {
			row := acc[y*w : y*w+w]
			fy := float32(y)
			dy := min(fy+1, by) - max(fy, ay)
			if dy <= 0 {
				continue
			}
			xn := x + dxdy*dy
			d := dy * dir
			x0, x1 := x, xn
			if x0 > x1 {
				x0, x1 = x1, x0
			}
			x0f := float32(math.Floor(float64(x0)))
			x0i := int(x0f)
			if x1 <= x0f+1 {
				xm := 0.5*(x+xn) - x0f
				z.add(row, x0i, d-d*xm)
				z.add(row, x0i+1, d*xm)
			} else {
				x1c := float32(math.Ceil(float64(x1)))
				x1i := int(x1c)
				s := 1 / (x1 - x0)
				fx0 := x0 - x0f
				om := 1 - fx0
				a0 := 0.5 * s * om * om
				fx1 := x1 - x1c + 1
				am := 0.5 * s * fx1 * fx1
				z.add(row, x0i, d*a0)
				if x1i == x0i+2 {
					z.add(row, x0i+1, d*(1-a0-am))
				} else {
					a1 := s * (1.5 - fx0)
					z.add(row, x0i+1, d*(a1-a0))
					lo := max(x0i+2, 0)
					hi := min(x1i-1, w)
					if x0i+2 < 0 {
						z.add(row, 0, d*s*float32(min(x1i-1, 0)-(x0i+2)))
					}
					ds := d * s
					for xi := lo; xi < hi; xi++ {
						row[xi] += ds
					}
					a2 := a1 + s*float32(x1i-x0i-3)
					z.add(row, x1i-1, d*(1-a2-am))
				}
				z.add(row, x1i, d*am)
			}
			x = xn
		}
	}
}

func mul255u(a, b uint32) uint32 {
	t := a*b + 128
	return (t + t>>8) >> 8
}

func (z *Rasterizer) RasterizeRGBA(evenOdd bool, img *image.RGBA, sc [4]uint8, alpha uint32) {
	z.closeSub()
	if !z.touched || z.w == 0 || z.h == 0 || alpha == 0 {
		if z.dirty {
			dn := min(z.dirtyLen, cap(z.acc))
			clear(z.acc[:dn])
			z.dirty = false
			z.dirtyLen = 0
		}
		z.touched = false
		return
	}
	y0 := max(int(math.Floor(z.minY)), 0)
	y1 := min(int(math.Ceil(z.maxY))+1, z.h)
	x1 := max(min(int(math.Ceil(z.maxX))+2, z.w), 0)
	w := z.w
	bx, by := z.bounds.Min.X, z.bounds.Min.Y
	acc := z.acc
	if alpha == 255 && sc[3] == 255 {
		if sc[0] == 0 && sc[1] == 0 && sc[2] == 0 {
			for y := y0; y < y1; y++ {
				row := acc[y*w : y*w+w]
				o := img.PixOffset(bx, by+y)
				dst := img.Pix[o : o+4*x1]
				var s float32
				for x := 0; x < x1; x++ {
					s += row[x]
					row[x] = 0
					a := s
					if a < 0 {
						a = -a
					}
					if evenOdd {
						if a > 1 {
							a -= 2 * float32(int(a*0.5))
							if a > 1 {
								a = 2 - a
							}
						}
					} else if a > 1 {
						a = 1
					}
					k8 := uint8(a*255 + 0.5)
					if k8 == 0 {
						continue
					}
					off := 4 * x
					if k8 == 255 {
						dst[off], dst[off+1], dst[off+2], dst[off+3] = 0, 0, 0, 255
						continue
					}
					k := uint32(k8)
					ia := 255 - k
					dst[off] = uint8(mul255u(uint32(dst[off]), ia))
					dst[off+1] = uint8(mul255u(uint32(dst[off+1]), ia))
					dst[off+2] = uint8(mul255u(uint32(dst[off+2]), ia))
					if dst[off+3] != 255 {
						dst[off+3] = uint8(k + mul255u(uint32(dst[off+3]), ia))
					}
				}
				if x1 < w {
					clear(row[x1:])
				}
			}
			z.touched = false
			z.dirty = false
			z.dirtyLen = 0
			return
		}
		sr, sg, sb := uint32(sc[0]), uint32(sc[1]), uint32(sc[2])
		for y := y0; y < y1; y++ {
			row := acc[y*w : y*w+w]
			o := img.PixOffset(bx, by+y)
			dst := img.Pix[o : o+4*x1]
			var s float32
			for x := 0; x < x1; x++ {
				s += row[x]
				row[x] = 0
				a := s
				if a < 0 {
					a = -a
				}
				if evenOdd {
					if a > 1 {
						a -= 2 * float32(int(a*0.5))
						if a > 1 {
							a = 2 - a
						}
					}
				} else if a > 1 {
					a = 1
				}
				k8 := uint8(a*255 + 0.5)
				if k8 == 0 {
					continue
				}
				off := 4 * x
				if k8 == 255 {
					dst[off], dst[off+1], dst[off+2], dst[off+3] = sc[0], sc[1], sc[2], 255
					continue
				}
				k := uint32(k8)
				ia := 255 - k
				dst[off] = uint8(mul255u(sr, k) + mul255u(uint32(dst[off]), ia))
				dst[off+1] = uint8(mul255u(sg, k) + mul255u(uint32(dst[off+1]), ia))
				dst[off+2] = uint8(mul255u(sb, k) + mul255u(uint32(dst[off+2]), ia))
				if dst[off+3] != 255 {
					dst[off+3] = uint8(k + mul255u(uint32(dst[off+3]), ia))
				}
			}
			if x1 < w {
				clear(row[x1:])
			}
		}
		z.touched = false
		z.dirty = false
		z.dirtyLen = 0
		return
	}
	sr, sg, sb, sa0 := uint32(sc[0]), uint32(sc[1]), uint32(sc[2]), uint32(sc[3])
	for y := y0; y < y1; y++ {
		row := acc[y*w : y*w+w]
		o := img.PixOffset(bx, by+y)
		dst := img.Pix[o : o+4*x1]
		var s float32
		for x := 0; x < x1; x++ {
			s += row[x]
			row[x] = 0
			a := s
			if a < 0 {
				a = -a
			}
			if evenOdd {
				if a > 1 {
					a -= 2 * float32(int(a*0.5))
					if a > 1 {
						a = 2 - a
					}
				}
			} else if a > 1 {
				a = 1
			}
			k8 := uint8(a*255 + 0.5)
			if k8 == 0 {
				continue
			}
			k := mul255u(uint32(k8), alpha)
			sa := mul255u(sa0, k)
			off := 4 * x
			ia := 255 - sa
			dst[off] = uint8(mul255u(sr, k) + mul255u(uint32(dst[off]), ia))
			dst[off+1] = uint8(mul255u(sg, k) + mul255u(uint32(dst[off+1]), ia))
			dst[off+2] = uint8(mul255u(sb, k) + mul255u(uint32(dst[off+2]), ia))
			dst[off+3] = uint8(sa + mul255u(uint32(dst[off+3]), ia))
		}
		if x1 < w {
			clear(row[x1:])
		}
	}
	z.touched = false
	z.dirty = false
	z.dirtyLen = 0
}
