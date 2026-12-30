package render

import (
	"container/list"
	"context"
	"errors"
	"image"
	"maps"
	"math"
	"sync"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/font"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

const (
	formCacheDefaultLimit = 24 << 20
	formWholeMaxBytes     = 8 << 20
	formBatchMaxBytes     = 8 << 20
	formTileSize          = 512
	formMinDataBytes      = 64 << 10
	formMinRawBytes       = 256
	formSubpxGrid         = 1e6
	formSubpxGridInt      = 1000000
	formMaxKeyVariants    = 8
	formMaxLightEntries   = 4096
	formMaxOCDeps         = 64
)

var errFormUnsafe = errors.New("render: form unsafe for layer cache")

var formCanonLimit = image.Rect(-(1 << 28), -(1 << 28), 1<<28, 1<<28)

type formStreamID struct {
	ref    cos.Ref
	stream *cos.Stream
}

func makeFormStreamID(s *cos.Stream) formStreamID {
	if s.Ref.Num != 0 {
		return formStreamID{ref: s.Ref}
	}
	return formStreamID{stream: s}
}

type formKey struct {
	id           formStreamID
	m            [4]float64
	px, py       int32
	minLineWidth float64
	tol          float64
	noImgReduce  bool
	hasTheme     bool
	themeBg      [3]uint8
	themeFg      [3]uint8
	themeInvert  bool
	themeFull    bool
	fill         [4]uint8
	stroke       [4]uint8
	fillSpace    uint8
	strokeSpace  uint8
	lineWidth    float64
	lineCap      raster.Cap
	lineJoin     raster.Join
	miterLimit   float64
	dashPhase    float64
	charSpace    float64
	wordSpace    float64
	hscale       float64
	leading      float64
	fontPtr      *font.Font
	fontSize     float64
	textRender   int
	textRise     float64
	textKnockout bool
	whole        bool
	bx, by       int32
}

type ocDep struct {
	ref     cos.Ref
	visible bool
}

type formEntry struct {
	key    formKey
	rect   image.Rectangle
	img    *image.RGBA
	bytes  int64
	ocDeps []ocDep
}

type formTileSpec struct {
	key  formKey
	rect image.Rectangle
}

type formFlight struct {
	done      chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	refs      int
	gen       uint64
	keys      []formKey
	imgs      map[formKey]*image.RGBA
	rects     map[formKey]image.Rectangle
	ocDeps    []ocDep
	light     bool
	lightData []byte
	unsafe    bool
	err       error
	finished  bool
	canceled  bool
}

type formBypassKey struct {
	id     formStreamID
	themed bool
}

type formCache struct {
	mu      sync.Mutex
	limit   int64
	bytes   int64
	gen     uint64
	lru     *list.List
	index   map[formKey][]*list.Element
	flights map[formKey]*formFlight
	light   map[formStreamID]struct{}
	bypass  map[formBypassKey]struct{}
	closed  bool
	wg      sync.WaitGroup
}

func newFormCache(limit int64) *formCache {
	if limit < 0 {
		limit = 0
	}
	return &formCache{
		limit:   limit,
		lru:     list.New(),
		index:   map[formKey][]*list.Element{},
		flights: map[formKey]*formFlight{},
		light:   map[formStreamID]struct{}{},
		bypass:  map[formBypassKey]struct{}{},
	}
}

func (fc *formCache) clear() {
	if fc == nil {
		return
	}
	fc.mu.Lock()
	fc.gen++
	fc.lru.Init()
	clear(fc.index)
	fc.bytes = 0
	clear(fc.light)
	clear(fc.bypass)
	seen := map[*formFlight]struct{}{}
	for k, fl := range fc.flights {
		delete(fc.flights, k)
		if _, ok := seen[fl]; !ok {
			seen[fl] = struct{}{}
			fl.canceled = true
			fl.cancel()
		}
	}
	fc.mu.Unlock()
}

func (fc *formCache) close() {
	if fc == nil {
		return
	}
	fc.mu.Lock()
	fc.closed = true
	fc.mu.Unlock()
	fc.clear()
	fc.wg.Wait()
}

func (fc *formCache) stats() (int, int64) {
	if fc == nil {
		return 0, 0
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.lru.Len(), fc.bytes
}

func (fc *formCache) isLight(id formStreamID) bool {
	fc.mu.Lock()
	_, ok := fc.light[id]
	fc.mu.Unlock()
	return ok
}

func (fc *formCache) markLight(id formStreamID, gen uint64) {
	fc.mu.Lock()
	if fc.gen == gen {
		if len(fc.light) >= formMaxLightEntries {
			clear(fc.light)
		}
		fc.light[id] = struct{}{}
	}
	fc.mu.Unlock()
}

func (fc *formCache) bypasses(k formBypassKey) bool {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	_, ok := fc.bypass[k]
	return ok
}

func (fc *formCache) markBypass(k formBypassKey, gen uint64) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if fc.gen != gen {
		return
	}
	if len(fc.bypass) >= formMaxLightEntries {
		clear(fc.bypass)
	}
	fc.bypass[k] = struct{}{}
}

func matchesOC(deps []ocDep, vis func(cos.Object) bool) bool {
	for _, dep := range deps {
		got := true
		if vis != nil {
			got = vis(dep.ref)
		}
		if got != dep.visible {
			return false
		}
	}
	return true
}

func (fc *formCache) lookup(k formKey, vis func(cos.Object) bool) (*formEntry, bool) {
	fc.mu.Lock()
	elems := fc.index[k]
	if len(elems) == 0 {
		fc.mu.Unlock()
		return nil, false
	}
	var ocCandidates []*formEntry
	for _, el := range elems {
		e := el.Value.(*formEntry)
		if len(e.ocDeps) == 0 {
			fc.lru.MoveToFront(el)
			fc.mu.Unlock()
			return e, true
		}
		ocCandidates = append(ocCandidates, e)
	}
	fc.mu.Unlock()

	for _, e := range ocCandidates {
		if matchesOC(e.ocDeps, vis) {
			fc.mu.Lock()
			for _, el := range fc.index[k] {
				if el.Value.(*formEntry) == e {
					fc.lru.MoveToFront(el)
					break
				}
			}
			fc.mu.Unlock()
			return e, true
		}
	}
	return nil, false
}

func (fc *formCache) removeElemLocked(el *list.Element) {
	e := el.Value.(*formEntry)
	fc.lru.Remove(el)
	fc.bytes -= e.bytes
	elems := fc.index[e.key]
	for i, x := range elems {
		if x == el {
			elems = append(elems[:i], elems[i+1:]...)
			break
		}
	}
	if len(elems) == 0 {
		delete(fc.index, e.key)
	} else {
		fc.index[e.key] = elems
	}
}

func sameOCDeps(a, b []ocDep) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ref != b[i].ref || a[i].visible != b[i].visible {
			return false
		}
	}
	return true
}

func (fc *formCache) put(e *formEntry, gen uint64) {
	if e == nil || e.img == nil || e.bytes <= 0 {
		return
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	if fc.gen != gen || fc.limit <= 0 || e.bytes > fc.limit {
		return
	}
	for _, el := range fc.index[e.key] {
		cur := el.Value.(*formEntry)
		if sameOCDeps(cur.ocDeps, e.ocDeps) {
			fc.lru.MoveToFront(el)
			return
		}
	}
	if elems := fc.index[e.key]; len(elems) >= formMaxKeyVariants {
		fc.removeElemLocked(elems[0])
	}
	for fc.bytes+e.bytes > fc.limit && fc.lru.Len() > 0 {
		fc.removeElemLocked(fc.lru.Back())
	}
	if fc.bytes+e.bytes > fc.limit {
		return
	}
	el := fc.lru.PushFront(e)
	fc.index[e.key] = append(fc.index[e.key], el)
	fc.bytes += e.bytes
}

func (fc *formCache) releaseFlight(fl *formFlight) {
	fc.mu.Lock()
	if fl.finished || fl.canceled {
		fc.mu.Unlock()
		return
	}
	fl.refs--
	if fl.refs <= 0 {
		fl.canceled = true
		for _, k := range fl.keys {
			if fc.flights[k] == fl {
				delete(fc.flights, k)
			}
		}
		cancel := fl.cancel
		fc.mu.Unlock()
		cancel()
		return
	}
	fc.mu.Unlock()
}

func (fc *formCache) finishFlight(fl *formFlight) {
	fc.mu.Lock()
	fl.finished = true
	for _, k := range fl.keys {
		if fc.flights[k] == fl {
			delete(fc.flights, k)
		}
	}
	fc.mu.Unlock()
	fl.cancel()
	close(fl.done)
}

func normFloat(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}

func floorDiv(a, b int) int {
	q := a / b
	r := a % b
	if r < 0 {
		q--
	}
	return q
}

func decomposeFormMatrix(m geom.Matrix) (lin [4]float64, ix, iy int, px, py int32, canon geom.Matrix, ok bool) {
	for i := range 6 {
		if math.IsNaN(m[i]) || math.IsInf(m[i], 0) {
			return [4]float64{}, 0, 0, 0, 0, geom.Identity, false
		}
	}
	if math.Abs(m.Det()) < 1e-18 {
		return [4]float64{}, 0, 0, 0, 0, geom.Identity, false
	}
	if math.Abs(m[4]) > 1e8 || math.Abs(m[5]) > 1e8 {
		return [4]float64{}, 0, 0, 0, 0, geom.Identity, false
	}
	sx := math.Round(m[4] * formSubpxGrid)
	sy := math.Round(m[5] * formSubpxGrid)
	ix = int(math.Floor(sx / formSubpxGrid))
	iy = int(math.Floor(sy / formSubpxGrid))
	pxi := int64(sx) - int64(ix)*formSubpxGridInt
	pyi := int64(sy) - int64(iy)*formSubpxGridInt
	if pxi < 0 || pxi >= formSubpxGridInt || pyi < 0 || pyi >= formSubpxGridInt {
		return [4]float64{}, 0, 0, 0, 0, geom.Identity, false
	}
	lin = [4]float64{normFloat(m[0]), normFloat(m[1]), normFloat(m[2]), normFloat(m[3])}
	px, py = int32(pxi), int32(pyi)
	canon = geom.Matrix{lin[0], lin[1], lin[2], lin[3], m[4] - float64(ix), m[5] - float64(iy)}
	return lin, ix, iy, px, py, canon, true
}

func (r *Renderer) formBaseKey(s *cos.Stream, lin [4]float64, px, py int32) (formKey, bool) {
	if r.opt.NoPaint || r.opt.OnGlyph != nil || r.opt.NoText || r.opt.NoImages || !r.visible() {
		return formKey{}, false
	}
	if r.c == nil || r.c.top().knockout || r.c.top().shape != nil {
		return formKey{}, false
	}
	gs := r.gs
	if gs.blend != BlendNormal || gs.softMask != nil || gs.fillAlpha < 1 || gs.strokeAlpha < 1 {
		return formKey{}, false
	}
	if gs.alphaShape || gs.type3Mask || len(gs.dash) > 0 || gs.text.inText || gs.text.clipPath != nil {
		return formKey{}, false
	}
	if gs.fill.pattern != nil || gs.stroke.pattern != nil {
		return formKey{}, false
	}
	fsID, ok := deviceSpaceID(gs.fill.space)
	if !ok {
		return formKey{}, false
	}
	ssID, ok := deviceSpaceID(gs.stroke.space)
	if !ok {
		return formKey{}, false
	}
	var fontPtr *font.Font
	if gs.text.font != nil {
		fontPtr = gs.text.font.f
	}
	k := formKey{
		id:           makeFormStreamID(s),
		m:            lin,
		px:           px,
		py:           py,
		minLineWidth: normFloat(r.opt.MinLineWidth),
		tol:          normFloat(r.c.Tol),
		noImgReduce:  r.opt.NoImageReduce,
		fill:         gs.fill.rgba,
		stroke:       gs.stroke.rgba,
		fillSpace:    fsID,
		strokeSpace:  ssID,
		lineWidth:    normFloat(gs.lineWidth),
		lineCap:      gs.lineCap,
		lineJoin:     gs.lineJoin,
		miterLimit:   normFloat(gs.miterLimit),
		dashPhase:    normFloat(gs.dashPhase),
		charSpace:    normFloat(gs.text.charSpace),
		wordSpace:    normFloat(gs.text.wordSpace),
		hscale:       normFloat(gs.text.hscale),
		leading:      normFloat(gs.text.leading),
		fontPtr:      fontPtr,
		fontSize:     normFloat(gs.text.size),
		textRender:   gs.text.render,
		textRise:     normFloat(gs.text.rise),
		textKnockout: gs.text.knockout,
	}
	if r.mapper != nil {
		k.hasTheme = true
		k.themeBg = r.mapper.bgU8
		k.themeFg = r.mapper.fgU8
		k.themeInvert = r.mapper.forceInvert
		k.themeFull = r.mapper.fullPage
	}
	return k, true
}

func (r *Renderer) formResourcesSafe(s *cos.Stream) bool {
	isolated := false
	if grp := r.dict(s.Dict["Group"]); grp != nil {
		if sn, _ := cos.AsName(r.resolve(grp["S"])); sn == "Transparency" {
			if ko, _ := cos.AsBool(r.resolve(grp["K"])); ko {
				return false
			}
			isolated, _ = cos.AsBool(r.resolve(grp["I"]))
		}
	}
	res := r.dict(s.Dict["Resources"])
	if res == nil {
		return true
	}
	egs := r.dict(res["ExtGState"])
	if egs == nil {
		return true
	}
	for _, v := range egs {
		d := r.dict(v)
		if d == nil {
			continue
		}
		if sm := r.resolve(d["SMask"]); sm != nil {
			if n, ok := sm.(cos.Name); !ok || n != "None" {
				return false
			}
		}
		if !isolated {
			if bm := r.resolve(d["BM"]); bm != nil {
				if !blendObjectIsNormal(r, bm) {
					return false
				}
			}
		}
	}
	return true
}

func blendObjectIsNormal(r *Renderer, v cos.Object) bool {
	switch bv := v.(type) {
	case cos.Name:
		m, _ := BlendByName(string(bv))
		return m == BlendNormal
	case cos.Array:
		for _, e := range bv {
			if n, ok := r.resolve(e).(cos.Name); ok {
				if m, ok := BlendByName(string(n)); ok {
					return m == BlendNormal
				}
			}
		}
	}
	return true
}

func planFormTiles(baseKey formKey, bCanon, visCanon image.Rectangle, wholeLimit int64) []formTileSpec {
	fullBytes := int64(bCanon.Dx()) * int64(bCanon.Dy()) * 4
	if fullBytes > 0 && fullBytes <= wholeLimit {
		k := baseKey
		k.whole = true
		return []formTileSpec{{key: k, rect: bCanon}}
	}
	bx0 := floorDiv(visCanon.Min.X, formTileSize)
	by0 := floorDiv(visCanon.Min.Y, formTileSize)
	bx1 := floorDiv(visCanon.Max.X-1, formTileSize)
	by1 := floorDiv(visCanon.Max.Y-1, formTileSize)
	tiles := make([]formTileSpec, 0, (bx1-bx0+1)*(by1-by0+1))
	for by := by0; by <= by1; by++ {
		for bx := bx0; bx <= bx1; bx++ {
			tr := image.Rect(bx*formTileSize, by*formTileSize, (bx+1)*formTileSize, (by+1)*formTileSize).Intersect(bCanon)
			if tr.Empty() {
				continue
			}
			k := baseKey
			k.whole = false
			k.bx = int32(bx)
			k.by = int32(by)
			tiles = append(tiles, formTileSpec{key: k, rect: tr})
		}
	}
	return tiles
}

func batchFormTiles(misses []formTileSpec, maxBytes int64) [][]formTileSpec {
	if len(misses) == 0 {
		return nil
	}
	var batches [][]formTileSpec
	cur := []formTileSpec{misses[0]}
	curRect := misses[0].rect
	for _, t := range misses[1:] {
		u := curRect.Union(t.rect)
		if int64(u.Dx())*int64(u.Dy())*4 <= maxBytes {
			cur = append(cur, t)
			curRect = u
		} else {
			batches = append(batches, cur)
			cur = []formTileSpec{t}
			curRect = t.rect
		}
	}
	batches = append(batches, cur)
	return batches
}

type formRenderSnapshot struct {
	doc              *cos.Doc
	cache            *Cache
	stream           *cos.Stream
	streamID         formStreamID
	fmCanon          geom.Matrix
	bbox             geom.Rect
	gs               *gstate
	res              []cos.Dict
	forms            map[*cos.Stream]bool
	depth            int
	opt              Options
	tol              float64
	themeFull        bool
	themeForceInvert bool
}

func (r *Renderer) makeFormSnapshot(s *cos.Stream, fmCanon geom.Matrix, bbox geom.Rect) *formRenderSnapshot {
	opt := r.opt
	opt.OnGlyph = nil
	opt.NoPaint = false
	opt.Cache = r.cache
	snap := &formRenderSnapshot{
		doc:      r.doc,
		cache:    r.cache,
		stream:   s,
		streamID: makeFormStreamID(s),
		fmCanon:  fmCanon,
		bbox:     bbox,
		gs:       r.gs.deepClone(),
		res:      append([]cos.Dict(nil), r.res...),
		forms:    maps.Clone(r.forms),
		depth:    r.depth,
		opt:      opt,
		tol:      r.c.Tol,
	}
	if r.mapper != nil {
		snap.themeFull = r.mapper.fullPage
		snap.themeForceInvert = r.mapper.forceInvert
	}
	return snap
}

func (r *Renderer) tryDrawFormCached(s *cos.Stream, fm geom.Matrix, bbox geom.Rect, clipRect image.Rectangle) (bool, []byte) {
	fc := r.cache.forms
	if fc == nil || fc.limit <= 0 {
		return false, nil
	}
	lin, ix, iy, px, py, fmCanon, ok := decomposeFormMatrix(fm)
	if !ok {
		return false, nil
	}
	baseKey, ok := r.formBaseKey(s, lin, px, py)
	if !ok || fc.bypasses(formBypassKey{id: baseKey.id, themed: baseKey.hasTheme}) {
		return false, nil
	}
	bCanon := raster.DeviceRect(fmCanon.TransformRect(bbox), formCanonLimit)
	if bCanon.Empty() {
		return true, nil
	}
	visCanon := clipRect.Sub(image.Pt(ix, iy)).Intersect(bCanon)
	if visCanon.Empty() {
		return true, nil
	}
	if !r.formResourcesSafe(s) {
		return false, nil
	}

	wholeLimit := min(int64(formWholeMaxBytes), fc.limit)
	tiles := planFormTiles(baseKey, bCanon, visCanon, wholeLimit)
	if len(tiles) == 0 {
		return true, nil
	}
	for _, t := range tiles {
		if int64(t.rect.Dx())*int64(t.rect.Dy())*4 > fc.limit {
			return false, nil
		}
	}

	reqCtx := r.ctx
	if reqCtx == nil {
		reqCtx = context.Background()
	}

	resolved := make([]*image.RGBA, len(tiles))
	resolvedRect := make([]image.Rectangle, len(tiles))
	var snap *formRenderSnapshot

	for attempt := 0; attempt < 3; attempt++ {
		var misses []formTileSpec
		missIdx := make(map[formKey]int)
		for i, t := range tiles {
			if resolved[i] != nil {
				continue
			}
			if e, hit := fc.lookup(t.key, r.opt.Visible); hit {
				resolved[i] = e.img
				resolvedRect[i] = e.rect
				continue
			}
			misses = append(misses, t)
			missIdx[t.key] = i
		}
		if len(misses) == 0 {
			offset := image.Pt(ix, iy)
			for i := range tiles {
				blitFormRGBA(r.c, resolved[i], resolvedRect[i].Min.Add(offset), r.gs.clip)
			}
			return true, nil
		}
		if s.RawLength() < formMinRawBytes || fc.isLight(baseKey.id) {
			return false, nil
		}
		if err := reqCtx.Err(); err != nil {
			r.err = err
			return true, nil
		}

		var waitList []*formFlight
		waitSeen := map[*formFlight]struct{}{}
		var toStart []formTileSpec

		fc.mu.Lock()
		if fc.closed {
			fc.mu.Unlock()
			return false, nil
		}
		for _, t := range misses {
			if fl, ok := fc.flights[t.key]; ok && !fl.canceled {
				if _, dup := waitSeen[fl]; !dup {
					waitSeen[fl] = struct{}{}
					fl.refs++
					waitList = append(waitList, fl)
				}
				continue
			}
			toStart = append(toStart, t)
		}
		var started []*formFlight
		var startedBatches [][]formTileSpec
		if len(toStart) > 0 {
			if snap == nil {
				snap = r.makeFormSnapshot(s, fmCanon, bbox)
			}
			batches := batchFormTiles(toStart, formBatchMaxBytes)
			for _, batch := range batches {
				fctx, cancel := context.WithCancel(context.Background())
				keys := make([]formKey, len(batch))
				for i, t := range batch {
					keys[i] = t.key
				}
				fl := &formFlight{
					done:   make(chan struct{}),
					ctx:    fctx,
					cancel: cancel,
					refs:   1,
					gen:    fc.gen,
					keys:   keys,
				}
				for _, k := range keys {
					fc.flights[k] = fl
				}
				fc.wg.Add(1)
				started = append(started, fl)
				startedBatches = append(startedBatches, batch)
				waitList = append(waitList, fl)
			}
		}
		fc.mu.Unlock()

		for i, fl := range started {
			go fc.runBatchFlight(fl, snap, startedBatches[i])
		}

		needRetry := false
		for i, fl := range waitList {
			select {
			case <-fl.done:
			case <-reqCtx.Done():
				for j := i; j < len(waitList); j++ {
					fc.releaseFlight(waitList[j])
				}
				r.err = reqCtx.Err()
				return true, nil
			}
			if fl.light || fl.unsafe {
				for j := i + 1; j < len(waitList); j++ {
					fc.releaseFlight(waitList[j])
				}
				return false, fl.lightData
			}
			if fl.err != nil {
				if fl.canceled {
					needRetry = true
					continue
				}
				for j := i + 1; j < len(waitList); j++ {
					fc.releaseFlight(waitList[j])
				}
				r.err = fl.err
				return true, nil
			}
			if len(fl.ocDeps) > 0 && !matchesOC(fl.ocDeps, r.opt.Visible) {
				needRetry = true
				continue
			}
			for k, img := range fl.imgs {
				if idx, ok := missIdx[k]; ok && resolved[idx] == nil {
					resolved[idx] = img
					resolvedRect[idx] = fl.rects[k]
				}
			}
		}
		if !needRetry {
			allDone := true
			for _, img := range resolved {
				if img == nil {
					allDone = false
					break
				}
			}
			if allDone {
				offset := image.Pt(ix, iy)
				for i := range tiles {
					blitFormRGBA(r.c, resolved[i], resolvedRect[i].Min.Add(offset), r.gs.clip)
				}
				return true, nil
			}
		}
	}
	return false, nil
}

func (fc *formCache) runBatchFlight(fl *formFlight, snap *formRenderSnapshot, batch []formTileSpec) {
	defer fc.wg.Done()
	defer fc.finishFlight(fl)

	if err := fl.ctx.Err(); err != nil {
		fl.err = err
		fl.canceled = true
		return
	}
	data, err := snap.doc.StreamData(snap.stream)
	if err != nil && len(data) == 0 {
		fl.err = err
		return
	}
	if err := fl.ctx.Err(); err != nil {
		fl.err = err
		fl.canceled = true
		return
	}
	if len(data) < formMinDataBytes {
		fc.markLight(snap.streamID, fl.gen)
		fl.light = true
		fl.lightData = data
		return
	}

	batchRect := batch[0].rect
	for _, t := range batch[1:] {
		batchRect = batchRect.Union(t.rect)
	}
	localImg := image.NewRGBA(image.Rect(0, 0, batchRect.Dx(), batchRect.Dy()))
	c := NewCanvas(localImg, localImg.Rect)
	defer c.Release()
	c.Tol = snap.tol

	localM := snap.fmCanon.Mul(geom.Translate(float64(-batchRect.Min.X), float64(-batchRect.Min.Y)))
	subOpt := snap.opt
	var ocDeps []ocDep
	var ocSeen map[cos.Ref]bool
	var ocOverflow bool
	if origVis := snap.opt.Visible; origVis != nil {
		subOpt.Visible = func(o cos.Object) bool {
			ref, ok := o.(cos.Ref)
			if !ok {
				ocOverflow = true
				return origVis(o)
			}
			if ocSeen == nil {
				ocSeen = map[cos.Ref]bool{}
			}
			if v, seen := ocSeen[ref]; seen {
				return v
			}
			v := origVis(o)
			if len(ocDeps) >= formMaxOCDeps {
				ocOverflow = true
			} else {
				ocSeen[ref] = v
				ocDeps = append(ocDeps, ocDep{ref: ref, visible: v})
			}
			return v
		}
	}

	sub := New(snap.doc, c, localM, subOpt)
	sub.ctx = fl.ctx
	sub.gs = snap.gs.deepClone()
	sub.gs.ctm = localM
	sub.gs.clip = &Clip{Rect: c.Bounds}
	sub.rootClip = sub.gs.clip
	sub.patBase = localM
	sub.res = append([]cos.Dict(nil), snap.res...)
	sub.forms = maps.Clone(snap.forms)
	if sub.forms == nil {
		sub.forms = map[*cos.Stream]bool{}
	}
	sub.forms[snap.stream] = true
	sub.depth = snap.depth + 1
	sub.inFormCache = true
	sub.formProbe = true
	if sub.mapper != nil {
		sub.mapper.fullPage = snap.themeFull
		sub.mapper.forceInvert = snap.themeForceInvert
	}

	sub.ClipRect(snap.bbox)
	formRes := sub.dict(snap.stream.Dict["Resources"])
	if formRes != nil {
		sub.formResBase = len(sub.res)
		sub.res = append(sub.res, formRes)
	} else {
		sub.formResBase = len(sub.res)
	}
	*sub.resLow = sub.formResBase

	if group := sub.dict(snap.stream.Dict["Group"]); group != nil {
		sub.runGroup(group, data)
	} else {
		sub.exec(data)
	}

	if ocOverflow || sub.formUnsafe || *sub.resLow < sub.formResBase || errors.Is(sub.err, errFormUnsafe) {
		fc.markBypass(formBypassKey{id: snap.streamID, themed: sub.mapper != nil}, fl.gen)
		fl.unsafe = true
		fl.lightData = data
		return
	}
	if err := fl.ctx.Err(); err != nil {
		fl.err = err
		fl.canceled = true
		return
	}
	if sub.err != nil {
		fl.err = sub.err
		return
	}

	fl.ocDeps = ocDeps
	fl.imgs = make(map[formKey]*image.RGBA, len(batch))
	fl.rects = make(map[formKey]image.Rectangle, len(batch))

	for _, t := range batch {
		var tileImg *image.RGBA
		if len(batch) == 1 && t.rect == batchRect {
			tileImg = localImg
		} else {
			tileImg = cropRGBA(localImg, t.rect.Sub(batchRect.Min))
		}
		fl.imgs[t.key] = tileImg
		fl.rects[t.key] = t.rect
		fc.put(&formEntry{
			key:    t.key,
			rect:   t.rect,
			img:    tileImg,
			bytes:  int64(len(tileImg.Pix)),
			ocDeps: ocDeps,
		}, fl.gen)
	}
}

func cropRGBA(src *image.RGBA, r image.Rectangle) *image.RGBA {
	w, h := r.Dx(), r.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	rowBytes := 4 * w
	for y := 0; y < h; y++ {
		so := src.PixOffset(r.Min.X, r.Min.Y+y)
		do := y * dst.Stride
		copy(dst.Pix[do:do+rowBytes], src.Pix[so:so+rowBytes])
	}
	return dst
}

func blitFormRGBA(c *Canvas, src *image.RGBA, dstMin image.Point, clip *Clip) {
	if c == nil || src == nil || src.Rect.Empty() {
		return
	}
	dst := c.top().img
	r := image.Rect(dstMin.X, dstMin.Y, dstMin.X+src.Rect.Dx(), dstMin.Y+src.Rect.Dy())
	r = r.Intersect(c.Bounds).Intersect(dst.Rect)
	if clip != nil {
		r = r.Intersect(clip.Rect)
	}
	if r.Empty() {
		return
	}
	var clipMask *raster.Mask
	if clip != nil && clip.Mask != nil && !r.In(clip.OpaqueRect) {
		clipMask = clip.Mask
	}
	w := r.Dx()
	sx0 := src.Rect.Min.X + (r.Min.X - dstMin.X)
	sy0 := src.Rect.Min.Y + (r.Min.Y - dstMin.Y)

	if clipMask == nil {
		for y := 0; y < r.Dy(); y++ {
			so := src.PixOffset(sx0, sy0+y)
			do := dst.PixOffset(r.Min.X, r.Min.Y+y)
			srow := src.Pix[so : so+4*w]
			drow := dst.Pix[do : do+4*w]
			for i := 0; i < 4*w; i += 4 {
				sa := srow[i+3]
				if sa == 0 {
					continue
				}
				if sa == 255 {
					drow[i] = srow[i]
					drow[i+1] = srow[i+1]
					drow[i+2] = srow[i+2]
					drow[i+3] = 255
					continue
				}
				ia := uint32(255 - sa)
				drow[i] = uint8(uint32(srow[i]) + mul255(uint32(drow[i]), ia))
				drow[i+1] = uint8(uint32(srow[i+1]) + mul255(uint32(drow[i+1]), ia))
				drow[i+2] = uint8(uint32(srow[i+2]) + mul255(uint32(drow[i+2]), ia))
				drow[i+3] = uint8(uint32(sa) + mul255(uint32(drow[i+3]), ia))
			}
		}
		return
	}

	for y := 0; y < r.Dy(); y++ {
		dy := r.Min.Y + y
		so := src.PixOffset(sx0, sy0+y)
		do := dst.PixOffset(r.Min.X, dy)
		srow := src.Pix[so : so+4*w]
		drow := dst.Pix[do : do+4*w]
		crow := clipMask.Pix[(dy-clipMask.Rect.Min.Y)*clipMask.Stride+r.Min.X-clipMask.Rect.Min.X:]
		for x := 0; x < w; x++ {
			k := uint32(crow[x])
			if k == 0 {
				continue
			}
			i := 4 * x
			sa8 := srow[i+3]
			if sa8 == 0 {
				continue
			}
			if k == 255 {
				if sa8 == 255 {
					drow[i], drow[i+1], drow[i+2], drow[i+3] = srow[i], srow[i+1], srow[i+2], 255
					continue
				}
				ia := uint32(255 - sa8)
				drow[i] = uint8(uint32(srow[i]) + mul255(uint32(drow[i]), ia))
				drow[i+1] = uint8(uint32(srow[i+1]) + mul255(uint32(drow[i+1]), ia))
				drow[i+2] = uint8(uint32(srow[i+2]) + mul255(uint32(drow[i+2]), ia))
				drow[i+3] = uint8(uint32(sa8) + mul255(uint32(drow[i+3]), ia))
				continue
			}
			sa := mul255(uint32(sa8), k)
			ia := 255 - sa
			drow[i] = uint8(mul255(uint32(srow[i]), k) + mul255(uint32(drow[i]), ia))
			drow[i+1] = uint8(mul255(uint32(srow[i+1]), k) + mul255(uint32(drow[i+1]), ia))
			drow[i+2] = uint8(mul255(uint32(srow[i+2]), k) + mul255(uint32(drow[i+2]), ia))
			drow[i+3] = uint8(sa + mul255(uint32(drow[i+3]), ia))
		}
	}
}
