package render

import (
	"image"
	"math"
	"slices"

	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

const (
	pathCacheMaxBytes = 4 << 20
	pathCacheMaxOps   = 64
	pathCacheMaxPts   = 128
	pathCacheMaxDim   = 128
	pathCacheMaxDash  = 8
	pathPhaseFilterSz = 2048
	pathShapeQuant    = 256.0
)

type pathKind uint8

const (
	pathKindFillNZ pathKind = iota
	pathKindFillEO
	pathKindStroke
)

type maskKey struct {
	geomID uint64
	fx     uint32
	fy     uint32
}

type geomEntry struct {
	id         uint64
	hash       uint64
	kind       pathKind
	tol        float32
	m0, m1     float64
	m2, m3     float64
	strokeW    float64
	strokeCap  raster.Cap
	strokeJoin raster.Join
	miterLimit float64
	minWidth   float64
	dashPhase  float64
	dash       []float64
	ops        []geom.Op
	relPts     [][2]int32
	edges      raster.EdgeList
	bytes      int64
	hashNext   *geomEntry
	prev       *geomEntry
	next       *geomEntry
}

type maskEntry struct {
	key   maskKey
	mask  raster.Mask
	bytes int64
	prev  *maskEntry
	next  *maskEntry
}

type pathCache struct {
	limit     int64
	bytes     int64
	nextID    uint64
	geoms     map[uint64]*geomEntry
	masks     map[maskKey]*maskEntry
	geomHead  *geomEntry
	geomTail  *geomEntry
	maskHead  *maskEntry
	maskTail  *maskEntry
	geomSeen  [pathPhaseFilterSz]uint64
	phaseSeen [pathPhaseFilterSz]uint64
	ec        raster.EdgeCollector
	spec      pathShapeSpec
}

func newPathCache(limit int64) *pathCache {
	if limit <= 0 {
		limit = pathCacheMaxBytes
	}
	return &pathCache{
		limit: limit,
		geoms: make(map[uint64]*geomEntry, 64),
		masks: make(map[maskKey]*maskEntry, 64),
	}
}

func (pc *pathCache) reset() {
	clear(pc.geoms)
	clear(pc.masks)
	pc.geomHead = nil
	pc.geomTail = nil
	pc.maskHead = nil
	pc.maskTail = nil
	pc.bytes = 0
	pc.geomSeen = [pathPhaseFilterSz]uint64{}
	pc.phaseSeen = [pathPhaseFilterSz]uint64{}
}

func fnvMix64(h, v uint64) uint64 {
	h ^= v
	return h * 1099511628211
}

type pathShapeSpec struct {
	hash   uint64
	kind   pathKind
	tol    float32
	m0, m1 float64
	m2, m3 float64
	st     raster.StrokeStyle
	ops    []geom.Op
	relPts [][2]int32
	relBuf [pathCacheMaxPts][2]int32
	p0     geom.Point
	ox, oy int
	fx, fy float32
	fxBits uint32
	fyBits uint32
}

func fastRound32(v float64) int32 {
	if v >= 0 {
		return int32(v + 0.5)
	}
	return int32(v - 0.5)
}

func buildShapeSpec(spec *pathShapeSpec, p *geom.Path, m geom.Matrix, kind pathKind, st raster.StrokeStyle, tol float64) bool {
	if len(p.Ops) == 0 || len(p.Ops) > pathCacheMaxOps || len(p.Pts) == 0 || len(p.Pts) > pathCacheMaxPts {
		return false
	}
	if kind == pathKindStroke && len(st.Dash) > pathCacheMaxDash {
		return false
	}
	p0u := p.Pts[0]
	p0 := m.Apply(p0u)
	const maxCoord = float64(1 << 27)
	if !(p0.X >= -maxCoord && p0.X <= maxCoord && p0.Y >= -maxCoord && p0.Y <= maxCoord) {
		return false
	}
	oxf := math.Floor(p0.X)
	oyf := math.Floor(p0.Y)
	ox, oy := int(oxf), int(oyf)
	fx := float32(p0.X - oxf)
	fy := float32(p0.Y - oyf)
	if fx >= 1 {
		ox++
		fx = 0
	} else if fx < 0 {
		fx = 0
	}
	if fy >= 1 {
		oy++
		fy = 0
	} else if fy < 0 {
		fy = 0
	}

	if tol <= 0 {
		tol = 0.2
	}
	tf := float32(tol)
	h := uint64(14695981039346656037)
	h = fnvMix64(h, uint64(kind))
	h = fnvMix64(h, uint64(math.Float32bits(tf)))
	if kind == pathKindStroke {
		h = fnvMix64(h, math.Float64bits(m[0]))
		h = fnvMix64(h, math.Float64bits(m[1]))
		h = fnvMix64(h, math.Float64bits(m[2]))
		h = fnvMix64(h, math.Float64bits(m[3]))
		h = fnvMix64(h, math.Float64bits(st.Width))
		h = fnvMix64(h, uint64(st.Cap)<<8|uint64(st.Join))
		h = fnvMix64(h, math.Float64bits(st.MiterLimit))
		h = fnvMix64(h, math.Float64bits(st.MinWidth))
		h = fnvMix64(h, math.Float64bits(st.DashPhase))
		h = fnvMix64(h, uint64(len(st.Dash)))
		for _, dv := range st.Dash {
			h = fnvMix64(h, math.Float64bits(dv))
		}
	}
	h = fnvMix64(h, uint64(len(p.Ops)))
	for _, op := range p.Ops {
		h = fnvMix64(h, uint64(op))
	}
	const maxRel = float64(pathCacheMaxDim * 2)
	nRel := len(p.Pts) - 1
	rel := spec.relBuf[:nRel]
	if m[1] == 0 && m[2] == 0 {
		m0, m3 := m[0], m[3]
		for i := 0; i < nRel; i++ {
			pt := p.Pts[i+1]
			dx := m0 * (pt.X - p0u.X)
			dy := m3 * (pt.Y - p0u.Y)
			if !(dx >= -maxRel && dx <= maxRel && dy >= -maxRel && dy <= maxRel) {
				return false
			}
			qx := fastRound32(dx * pathShapeQuant)
			qy := fastRound32(dy * pathShapeQuant)
			rel[i] = [2]int32{qx, qy}
			h = fnvMix64(h, uint64(uint32(qx))<<32|uint64(uint32(qy)))
		}
	} else {
		for i := 0; i < nRel; i++ {
			pt := p.Pts[i+1]
			dp := m.ApplyVector(geom.Point{X: pt.X - p0u.X, Y: pt.Y - p0u.Y})
			if !(dp.X >= -maxRel && dp.X <= maxRel && dp.Y >= -maxRel && dp.Y <= maxRel) {
				return false
			}
			qx := fastRound32(dp.X * pathShapeQuant)
			qy := fastRound32(dp.Y * pathShapeQuant)
			rel[i] = [2]int32{qx, qy}
			h = fnvMix64(h, uint64(uint32(qx))<<32|uint64(uint32(qy)))
		}
	}

	spec.hash = h
	spec.kind = kind
	spec.tol = tf
	spec.m0, spec.m1, spec.m2, spec.m3 = m[0], m[1], m[2], m[3]
	spec.st = st
	spec.ops = p.Ops
	spec.relPts = rel
	spec.p0 = p0
	spec.ox, spec.oy = ox, oy
	spec.fx, spec.fy = fx, fy
	spec.fxBits = math.Float32bits(fx)
	spec.fyBits = math.Float32bits(fy)
	return true
}

func (ge *geomEntry) matches(spec *pathShapeSpec) bool {
	if ge.kind != spec.kind || ge.tol != spec.tol {
		return false
	}
	if ge.kind == pathKindStroke {
		if ge.m0 != spec.m0 || ge.m1 != spec.m1 || ge.m2 != spec.m2 || ge.m3 != spec.m3 {
			return false
		}
		if ge.strokeW != spec.st.Width || ge.strokeCap != spec.st.Cap || ge.strokeJoin != spec.st.Join ||
			ge.miterLimit != spec.st.MiterLimit || ge.minWidth != spec.st.MinWidth ||
			ge.dashPhase != spec.st.DashPhase || !slices.Equal(ge.dash, spec.st.Dash) {
			return false
		}
	}
	return slices.Equal(ge.ops, spec.ops) && slices.Equal(ge.relPts, spec.relPts)
}

func (pc *pathCache) lookupGeom(spec *pathShapeSpec) *geomEntry {
	for ge := pc.geoms[spec.hash]; ge != nil; ge = ge.hashNext {
		if ge.matches(spec) {
			pc.touchGeom(ge)
			return ge
		}
	}
	return nil
}

func (pc *pathCache) putGeom(spec *pathShapeSpec, edges raster.EdgeList) *geomEntry {
	sz := int64(208 + len(spec.ops) + len(spec.relPts)*8 + len(edges.Edges)*24 + len(spec.st.Dash)*8)
	if sz > pc.limit/4 {
		return nil
	}
	pc.evictFor(sz)
	if pc.bytes+sz > pc.limit {
		return nil
	}
	pc.nextID++
	ge := &geomEntry{
		id:         pc.nextID,
		hash:       spec.hash,
		kind:       spec.kind,
		tol:        spec.tol,
		m0:         spec.m0,
		m1:         spec.m1,
		m2:         spec.m2,
		m3:         spec.m3,
		strokeW:    spec.st.Width,
		strokeCap:  spec.st.Cap,
		strokeJoin: spec.st.Join,
		miterLimit: spec.st.MiterLimit,
		minWidth:   spec.st.MinWidth,
		dashPhase:  spec.st.DashPhase,
		ops:        append([]geom.Op(nil), spec.ops...),
		relPts:     append([][2]int32(nil), spec.relPts...),
		edges:      edges,
		bytes:      sz,
	}
	if len(spec.st.Dash) > 0 {
		ge.dash = append([]float64(nil), spec.st.Dash...)
	}
	ge.hashNext = pc.geoms[spec.hash]
	pc.geoms[spec.hash] = ge
	pc.pushGeomFront(ge)
	pc.bytes += sz
	return ge
}

func (pc *pathCache) lookupMask(k maskKey) *maskEntry {
	me := pc.masks[k]
	if me != nil {
		pc.touchMask(me)
	}
	return me
}

func (pc *pathCache) geomRepeated(hash uint64) bool {
	if hash == 0 {
		hash = 1
	}
	slot := hash & (pathPhaseFilterSz - 1)
	if pc.geomSeen[slot] == hash {
		return true
	}
	pc.geomSeen[slot] = hash
	return false
}

func (pc *pathCache) phaseRepeated(k maskKey) bool {
	sig := fnvMix64(fnvMix64(fnvMix64(14695981039346656037, k.geomID), uint64(k.fx)), uint64(k.fy))
	if sig == 0 {
		sig = 1
	}
	slot := sig & (pathPhaseFilterSz - 1)
	if pc.phaseSeen[slot] == sig {
		return true
	}
	pc.phaseSeen[slot] = sig
	return false
}

func (pc *pathCache) putMask(k maskKey, localRect image.Rectangle, src *raster.Mask, used image.Rectangle) *maskEntry {
	if used.Empty() {
		return nil
	}
	w, h := used.Dx(), used.Dy()
	if w > pathCacheMaxDim || h > pathCacheMaxDim {
		return nil
	}
	pixLen := w * h
	sz := int64(128 + pixLen)
	if sz > pc.limit/8 {
		return nil
	}
	if _, exists := pc.masks[k]; exists {
		return pc.masks[k]
	}
	pc.evictFor(sz)
	if pc.bytes+sz > pc.limit {
		return nil
	}
	pix := make([]uint8, pixLen)
	xOff := used.Min.X - src.Rect.Min.X
	for y := 0; y < h; y++ {
		sOff := (used.Min.Y+y-src.Rect.Min.Y)*src.Stride + xOff
		copy(pix[y*w:(y+1)*w], src.Pix[sOff:sOff+w])
	}
	me := &maskEntry{
		key:   k,
		mask:  raster.Mask{Rect: localRect, Stride: w, Pix: pix},
		bytes: sz,
	}
	pc.masks[k] = me
	pc.pushMaskFront(me)
	pc.bytes += sz
	return me
}

func (pc *pathCache) evictFor(need int64) {
	for pc.bytes+need > pc.limit && pc.maskTail != nil {
		pc.removeMask(pc.maskTail)
	}
	for pc.bytes+need > pc.limit && pc.geomTail != nil {
		pc.removeGeom(pc.geomTail)
	}
}

func (pc *pathCache) pushMaskFront(me *maskEntry) {
	me.prev = nil
	me.next = pc.maskHead
	if pc.maskHead != nil {
		pc.maskHead.prev = me
	} else {
		pc.maskTail = me
	}
	pc.maskHead = me
}

func (pc *pathCache) touchMask(me *maskEntry) {
	if me == pc.maskHead {
		return
	}
	if me.prev != nil {
		me.prev.next = me.next
	}
	if me.next != nil {
		me.next.prev = me.prev
	} else {
		pc.maskTail = me.prev
	}
	pc.pushMaskFront(me)
}

func (pc *pathCache) removeMask(me *maskEntry) {
	delete(pc.masks, me.key)
	if me.prev != nil {
		me.prev.next = me.next
	} else {
		pc.maskHead = me.next
	}
	if me.next != nil {
		me.next.prev = me.prev
	} else {
		pc.maskTail = me.prev
	}
	me.prev, me.next = nil, nil
	pc.bytes -= me.bytes
}

func (pc *pathCache) pushGeomFront(ge *geomEntry) {
	ge.prev = nil
	ge.next = pc.geomHead
	if pc.geomHead != nil {
		pc.geomHead.prev = ge
	} else {
		pc.geomTail = ge
	}
	pc.geomHead = ge
}

func (pc *pathCache) touchGeom(ge *geomEntry) {
	if ge == pc.geomHead {
		return
	}
	if ge.prev != nil {
		ge.prev.next = ge.next
	}
	if ge.next != nil {
		ge.next.prev = ge.prev
	} else {
		pc.geomTail = ge.prev
	}
	pc.pushGeomFront(ge)
}

func (pc *pathCache) removeGeom(ge *geomEntry) {
	cur := pc.geoms[ge.hash]
	var prev *geomEntry
	for cur != nil {
		if cur == ge {
			if prev != nil {
				prev.hashNext = cur.hashNext
			} else if cur.hashNext != nil {
				pc.geoms[ge.hash] = cur.hashNext
			} else {
				delete(pc.geoms, ge.hash)
			}
			break
		}
		prev = cur
		cur = cur.hashNext
	}
	ge.hashNext = nil
	if ge.prev != nil {
		ge.prev.next = ge.next
	} else {
		pc.geomHead = ge.next
	}
	if ge.next != nil {
		ge.next.prev = ge.prev
	} else {
		pc.geomTail = ge.prev
	}
	ge.prev, ge.next = nil, nil
	pc.bytes -= ge.bytes
}
