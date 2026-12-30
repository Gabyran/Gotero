package render

import (
	"bytes"
	"context"
	"errors"
	"image"
	"math"

	"gotero/internal/pdf/color"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/font"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

type Options struct {
	MinLineWidth  float64
	Visible       func(oc cos.Object) bool
	Cache         *Cache
	NoText        bool
	NoPaint       bool
	NoImages      bool
	NoImageReduce bool
	OnGlyph       func(*GlyphEvent)
	TextCompat    bool
	Theme         *Theme
}

type Renderer struct {
	doc               *cos.Doc
	c                 *Canvas
	ctx               context.Context
	opt               Options
	gs                *gstate
	stack             []*gstate
	path              geom.Path
	cur               geom.Point
	start             geom.Point
	clipMode          int
	res               []cos.Dict
	depth             int
	forms             map[*cos.Stream]bool
	hidden            []bool
	hideN             int
	ops               int
	cache             *Cache
	base              geom.Matrix
	baseInv           geom.Matrix
	mapper            *colorMapper
	err               error
	rootClip          *Clip
	glyphBuf          []font.Glyph
	strokeBuf         geom.Path
	glyphEv           GlyphEvent
	fallbackFont      *fontRef
	patBase           geom.Matrix
	meshes            map[*cos.Stream]*shading
	tiles             map[tileKey]*tileImage
	inFormCache       bool
	formProbe         bool
	formUnsafe        bool
	formIsolatedDepth int
	formResBase       int
	resLow            *int
}

var ErrCanceled = errors.New("render: canceled")

func New(doc *cos.Doc, c *Canvas, base geom.Matrix, opt Options) *Renderer {
	if opt.MinLineWidth <= 0 {
		opt.MinLineWidth = 1
	}
	cache := opt.Cache
	if cache == nil {
		cache = NewCache(0)
	}
	r := &Renderer{doc: doc, c: c, opt: opt, forms: map[*cos.Stream]bool{}, cache: cache, base: base, patBase: base, mapper: newColorMapper(opt.Theme)}
	if inv, ok := base.Invert(); ok {
		r.baseInv = inv
	} else {
		r.baseInv = geom.Identity
	}
	r.meshes = map[*cos.Stream]*shading{}
	r.tiles = map[tileKey]*tileImage{}
	r.resLow = new(int)
	var bounds image.Rectangle
	if c != nil {
		bounds = c.Bounds
	}
	r.gs = newGState(base, &Clip{Rect: bounds})
	return r
}

func (r *Renderer) Canvas() *Canvas { return r.c }

func (r *Renderer) ClipRect(rect geom.Rect) {
	if r.c == nil || r.opt.NoPaint {
		return
	}
	var p geom.Path
	p.MoveTo(rect.X0, rect.Y0)
	p.LineTo(rect.X1, rect.Y0)
	p.LineTo(rect.X1, rect.Y1)
	p.LineTo(rect.X0, rect.Y1)
	p.Close()
	r.gs.clip = r.c.ClipPath(r.gs.clip, &p, r.gs.ctm, false)
}

func (r *Renderer) resolve(o cos.Object) cos.Object { return r.doc.Resolve(o) }

func (r *Renderer) dict(o cos.Object) cos.Dict {
	d, _ := cos.AsDict(r.resolve(o))
	return d
}

func (r *Renderer) lookup(cat, name cos.Name) cos.Object {
	return r.resolve(r.lookupRaw(cat, name))
}

func (r *Renderer) markFormUnsafe() {
	r.formUnsafe = true
	if r.err == nil {
		r.err = errFormUnsafe
	}
}

func (r *Renderer) lookupRaw(cat, name cos.Name) cos.Object {
	for i := len(r.res) - 1; i >= 0; i-- {
		if d := r.dict(r.res[i][cat]); d != nil {
			r.noteResourceLevel(i)
			if v, ok := d[name]; ok {
				return v
			}
			return nil
		}
	}
	r.noteResourceLevel(-1)
	return nil
}

func (r *Renderer) noteResourceLevel(level int) {
	*r.resLow = min(*r.resLow, level)
	if r.formProbe && level < r.formResBase {
		r.markFormUnsafe()
	}
}

func (r *Renderer) Run(ctx context.Context, content []byte, res cos.Dict) error {
	r.ctx = ctx
	if r.rootClip == nil {
		r.rootClip = r.gs.clip
	}
	r.res = append(r.res, res)
	defer func() { r.res = r.res[:len(r.res)-1] }()
	return r.exec(content)
}

func (r *Renderer) checkCtx() bool {
	r.ops++
	if r.ops&255 == 0 && r.ctx != nil && r.ctx.Err() != nil {
		r.err = r.ctx.Err()
	}
	return r.err != nil
}

func (r *Renderer) exec(content []byte) error {
	if r.opt.NoPaint {
		return r.execText(content)
	}
	return r.execOps(content)
}

func (r *Renderer) execOps(content []byte) error {
	p := cos.NewContentParser(content)
	lx := p.Lexer()
	var args []cos.Object
	saved := len(r.stack)
	defer func() {
		for len(r.stack) > saved {
			r.popState()
		}
	}()
	for r.err == nil {
		o, err := p.Parse()
		if err != nil {
			if lx.Pos() >= len(content) {
				break
			}
			lx.SetPos(lx.Pos() + 1)
			args = args[:0]
			continue
		}
		kw, ok := o.(cos.Keyword)
		if !ok {
			if len(args) < 64 {
				args = append(args, o)
			}
			continue
		}
		if kw == "BI" {
			r.inlineImage(lx, content)
			args = args[:0]
			continue
		}
		if r.checkCtx() {
			break
		}
		r.op(string(kw), args)
		args = args[:0]
	}
	return r.err
}

func num(o cos.Object) float64 {
	v, _ := cos.AsFloat(o)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func nums(args []cos.Object) []float64 {
	out := make([]float64, 0, len(args))
	for _, a := range args {
		if v, ok := cos.AsFloat(a); ok {
			out = append(out, v)
		}
	}
	return out
}

func matrixFrom(args []cos.Object) (geom.Matrix, bool) {
	if len(args) < 6 {
		return geom.Identity, false
	}
	var m geom.Matrix
	for i := 0; i < 6; i++ {
		v, ok := cos.AsFloat(args[len(args)-6+i])
		if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
			return geom.Identity, false
		}
		m[i] = v
	}
	return m, true
}

func (r *Renderer) pushState() {
	if len(r.stack) > 512 {
		return
	}
	r.stack = append(r.stack, r.gs)
	r.gs = r.gs.clone()
}

func (r *Renderer) popState() {
	if len(r.stack) == 0 {
		return
	}
	r.gs = r.stack[len(r.stack)-1]
	r.stack = r.stack[:len(r.stack)-1]
}

func (r *Renderer) visible() bool { return r.hideN == 0 }

func (r *Renderer) op(op string, a []cos.Object) {
	gs := r.gs
	if r.opt.NoPaint {
		switch op {
		case "m", "l", "c", "v", "y", "h", "re",
			"S", "s", "f", "F", "f*", "B", "B*", "b", "b*", "n",
			"W", "W*",
			"w", "J", "j", "M", "d", "ri", "i",
			"CS", "cs", "SC", "SCN", "sc", "scn",
			"G", "g", "RG", "rg", "K", "k", "sh":
			return
		}
	}
	switch op {
	case "q":
		r.pushState()
	case "Q":
		r.popState()
	case "cm":
		if m, ok := matrixFrom(a); ok {
			gs.ctm = m.Mul(gs.ctm)
		}
	case "w":
		if len(a) > 0 {
			gs.lineWidth = math.Abs(num(a[len(a)-1]))
		}
	case "J":
		if len(a) > 0 {
			if v := int(num(a[0])); v >= 0 && v <= 2 {
				gs.lineCap = raster.Cap(v)
			}
		}
	case "j":
		if len(a) > 0 {
			if v := int(num(a[0])); v >= 0 && v <= 2 {
				gs.lineJoin = raster.Join(v)
			}
		}
	case "M":
		if len(a) > 0 {
			gs.miterLimit = num(a[0])
		}
	case "d":
		if len(a) >= 2 {
			arr, _ := cos.AsArray(r.resolve(a[0]))
			gs.dash = dashArray(r, arr)
			gs.dashPhase = num(a[1])
		}
	case "ri", "i":
	case "gs":
		if len(a) > 0 {
			if n, ok := a[0].(cos.Name); ok {
				r.extGState(r.dict(r.lookup("ExtGState", n)))
			}
		}
	case "m":
		if len(a) >= 2 {
			x, y := num(a[0]), num(a[1])
			r.path.MoveTo(x, y)
			r.cur = geom.Point{X: x, Y: y}
			r.start = r.cur
		}
	case "l":
		if len(a) >= 2 {
			x, y := num(a[0]), num(a[1])
			if r.path.Empty() {
				r.path.MoveTo(x, y)
			} else {
				r.path.LineTo(x, y)
			}
			r.cur = geom.Point{X: x, Y: y}
		}
	case "c":
		if len(a) >= 6 {
			r.ensureStart()
			r.path.CubeTo(num(a[0]), num(a[1]), num(a[2]), num(a[3]), num(a[4]), num(a[5]))
			r.cur = geom.Point{X: num(a[4]), Y: num(a[5])}
		}
	case "v":
		if len(a) >= 4 {
			r.ensureStart()
			r.path.CubeTo(r.cur.X, r.cur.Y, num(a[0]), num(a[1]), num(a[2]), num(a[3]))
			r.cur = geom.Point{X: num(a[2]), Y: num(a[3])}
		}
	case "y":
		if len(a) >= 4 {
			r.ensureStart()
			r.path.CubeTo(num(a[0]), num(a[1]), num(a[2]), num(a[3]), num(a[2]), num(a[3]))
			r.cur = geom.Point{X: num(a[2]), Y: num(a[3])}
		}
	case "h":
		if !r.path.Empty() {
			r.path.Close()
			r.cur = r.start
		}
	case "re":
		if len(a) >= 4 {
			x, y, w, h := num(a[0]), num(a[1]), num(a[2]), num(a[3])
			r.path.MoveTo(x, y)
			r.path.LineTo(x+w, y)
			r.path.LineTo(x+w, y+h)
			r.path.LineTo(x, y+h)
			r.path.Close()
			r.cur = geom.Point{X: x, Y: y}
			r.start = r.cur
		}
	case "S":
		r.paint(false, true, false, false)
	case "s":
		r.closeCur()
		r.paint(false, true, false, false)
	case "f", "F":
		r.paint(true, false, false, false)
	case "f*":
		r.paint(true, false, true, false)
	case "B":
		r.paint(true, true, false, false)
	case "B*":
		r.paint(true, true, true, false)
	case "b":
		r.closeCur()
		r.paint(true, true, false, false)
	case "b*":
		r.closeCur()
		r.paint(true, true, true, false)
	case "n":
		r.paint(false, false, false, true)
	case "W":
		r.clipMode = 1
	case "W*":
		r.clipMode = 2
	case "CS", "cs":
		if len(a) > 0 {
			cs, err := color.Load(r.doc, r.colorSpaceObj(a[0]))
			if err != nil || cs == nil {
				return
			}
			c := make([]float64, cs.N())
			cs.Initial(c)
			if gs.type3Mask {
				return
			}
			if op == "CS" {
				gs.stroke.set(cs, c)
			} else {
				gs.fill.set(cs, c)
			}
		}
	case "SC", "SCN", "sc", "scn":
		if gs.type3Mask {
			return
		}
		pc := &gs.fill
		if op[0] == 'S' {
			pc = &gs.stroke
		}
		comps := nums(a)
		var pat cos.Object
		if len(a) > 0 {
			if n, ok := a[len(a)-1].(cos.Name); ok {
				pat = r.lookup("Pattern", n)
				if pat == nil {
					pat = cos.Null{}
				}
			}
		}
		np := paintColor{space: pc.space, comps: comps, pattern: pat}
		np.update()
		*pc = np
	case "G", "g":
		if len(a) > 0 && !gs.type3Mask {
			r.setDevice(op == "G", color.DeviceGray, nums(a[len(a)-1:]))
		}
	case "RG", "rg":
		if len(a) >= 3 && !gs.type3Mask {
			r.setDevice(op == "RG", color.DeviceRGB, nums(a[len(a)-3:]))
		}
	case "K", "k":
		if len(a) >= 4 && !gs.type3Mask {
			r.setDevice(op == "K", color.DeviceCMYK, nums(a[len(a)-4:]))
		}
	case "sh":
		if len(a) > 0 && r.visible() {
			if n, ok := a[0].(cos.Name); ok {
				r.shade(r.lookup("Shading", n))
			}
		}
	case "Do":
		if len(a) > 0 && r.visible() {
			if n, ok := a[0].(cos.Name); ok {
				r.doXObject(r.lookup("XObject", n))
			}
		}
	case "BMC":
		r.hidden = append(r.hidden, false)
	case "BDC":
		hide := false
		if len(a) >= 2 && r.opt.Visible != nil {
			if tag, _ := a[0].(cos.Name); tag == "OC" {
				var oc cos.Object
				if n, ok := a[1].(cos.Name); ok {
					oc = r.lookupRaw("Properties", n)
				} else {
					oc = a[1]
				}
				hide = oc != nil && !r.opt.Visible(oc)
			}
		}
		r.hidden = append(r.hidden, hide)
		if hide {
			r.hideN++
		}
	case "EMC":
		if n := len(r.hidden); n > 0 {
			if r.hidden[n-1] {
				r.hideN--
			}
			r.hidden = r.hidden[:n-1]
		}
	case "MP", "DP", "BX", "EX":
	case "d0":
	case "d1":
		gs.type3Mask = true
	default:
		r.textOp(op, a)
	}
}

func (r *Renderer) colorSpaceObj(o cos.Object) cos.Object {
	if n, ok := o.(cos.Name); ok {
		switch n {
		case "DeviceGray", "DeviceRGB", "DeviceCMYK", "Pattern", "G", "RGB", "CMYK":
			return n
		}
		if v := r.lookup("ColorSpace", n); v != nil {
			return v
		}
		return n
	}
	return o
}

func (r *Renderer) setDevice(stroke bool, cs color.Space, c []float64) {
	if stroke {
		r.gs.stroke.set(cs, c)
	} else {
		r.gs.fill.set(cs, c)
	}
}

func dashArray(r *Renderer, arr cos.Array) []float64 {
	if len(arr) == 0 {
		return nil
	}
	out := make([]float64, 0, len(arr))
	allZero := true
	for _, v := range arr {
		f := num(r.resolve(v))
		if f < 0 {
			return nil
		}
		if f > 0 {
			allZero = false
		}
		out = append(out, f)
	}
	if allZero {
		return nil
	}
	return out
}

func (r *Renderer) ensureStart() {
	if r.path.Empty() {
		r.path.MoveTo(r.cur.X, r.cur.Y)
		r.start = r.cur
	}
}

func (r *Renderer) closeCur() {
	if !r.path.Empty() {
		r.path.Close()
		r.cur = r.start
	}
}

func (r *Renderer) strokeStyle() raster.StrokeStyle {
	gs := r.gs
	return raster.StrokeStyle{
		Width:      gs.lineWidth,
		Cap:        gs.lineCap,
		Join:       gs.lineJoin,
		MiterLimit: gs.miterLimit,
		Dash:       gs.dash,
		DashPhase:  gs.dashPhase,
		MinWidth:   r.opt.MinLineWidth,
	}
}

func (r *Renderer) paint(fill, stroke, eo, none bool) {
	defer func() {
		r.path.Reset()
		r.clipMode = 0
	}()
	if r.opt.NoPaint || r.path.Empty() {
		return
	}
	gs := r.gs
	if r.visible() {
		if fill {
			r.fillPath(&r.path, gs.ctm, eo)
		}
		if stroke {
			r.strokePath(&r.path, gs.ctm)
		}
	}
	if r.clipMode != 0 {
		gs.clip = r.c.ClipPath(gs.clip, &r.path, gs.ctm, r.clipMode == 2)
	}
}

func (r *Renderer) drawFor(pc *paintColor, alpha float64) *Draw {
	gs := r.gs
	col := pc.rgba
	if r.mapper != nil {
		col = r.mapper.mapColor(col)
	}
	return &Draw{Color: col, Alpha: alpha, Blend: gs.blend, Clip: gs.clip, SoftMask: gs.softMask}
}

func (r *Renderer) fillPath(p *geom.Path, m geom.Matrix, eo bool) {
	gs := r.gs
	d := r.drawFor(&gs.fill, gs.fillAlpha)
	if gs.fill.pattern != nil {
		if !r.patternDraw(&gs.fill, d) {
			return
		}
	}
	r.c.FillPath(p, m, eo, d)
}

func (r *Renderer) strokePath(p *geom.Path, m geom.Matrix) {
	r.strokePathWithStyle(p, m, r.strokeStyle())
}

func (r *Renderer) strokePathWithStyle(p *geom.Path, m geom.Matrix, st raster.StrokeStyle) {
	gs := r.gs
	d := r.drawFor(&gs.stroke, gs.strokeAlpha)
	if gs.stroke.pattern != nil {
		if !r.patternDraw(&gs.stroke, d) {
			return
		}
	}
	r.c.StrokePath(p, m, st, d)
}

func (r *Renderer) extGState(d cos.Dict) {
	if d == nil {
		return
	}
	if r.opt.NoPaint {
		if v, ok := d["Font"]; ok {
			if arr, ok := cos.AsArray(r.resolve(v)); ok && len(arr) >= 2 {
				r.setFont(r.resolve(arr[0]), num(r.resolve(arr[1])))
			}
		}
		return
	}
	gs := r.gs
	for k, v := range d {
		v = r.resolve(v)
		switch k {
		case "LW":
			gs.lineWidth = math.Abs(num(v))
		case "LC":
			if c := int(num(v)); c >= 0 && c <= 2 {
				gs.lineCap = raster.Cap(c)
			}
		case "LJ":
			if j := int(num(v)); j >= 0 && j <= 2 {
				gs.lineJoin = raster.Join(j)
			}
		case "ML":
			gs.miterLimit = num(v)
		case "D":
			if arr, ok := cos.AsArray(v); ok && len(arr) >= 2 {
				da, _ := cos.AsArray(r.resolve(arr[0]))
				gs.dash = dashArray(r, da)
				gs.dashPhase = num(r.resolve(arr[1]))
			}
		case "CA":
			gs.strokeAlpha = clamp01(num(v))
		case "ca":
			gs.fillAlpha = clamp01(num(v))
		case "AIS":
			b, _ := cos.AsBool(v)
			gs.alphaShape = b
		case "BM":
			gs.blend = BlendNormal
			switch bv := v.(type) {
			case cos.Name:
				gs.blend, _ = BlendByName(string(bv))
			case cos.Array:
				for _, e := range bv {
					if n, ok := r.resolve(e).(cos.Name); ok {
						if m, ok := BlendByName(string(n)); ok {
							gs.blend = m
							break
						}
					}
				}
			}
			if r.formProbe && gs.blend != BlendNormal && r.formIsolatedDepth == 0 {
				r.markFormUnsafe()
				return
			}
		case "SMask":
			r.setSoftMask(v)
		case "TK":
			b, _ := cos.AsBool(v)
			gs.text.knockout = b
		case "Font":
			if arr, ok := cos.AsArray(v); ok && len(arr) >= 2 {
				r.setFont(r.resolve(arr[0]), num(r.resolve(arr[1])))
			}
		}
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func (r *Renderer) doXObject(o cos.Object) {
	s, ok := o.(*cos.Stream)
	if !ok {
		return
	}
	if oc := s.Dict["OC"]; oc != nil && r.opt.Visible != nil && !r.opt.Visible(oc) {
		return
	}
	sub, _ := cos.AsName(r.resolve(s.Dict["Subtype"]))
	switch sub {
	case "Form":
		r.drawForm(s, geom.Identity, nil)
	case "Image":
		if r.formProbe && r.mapper != nil {
			r.markFormUnsafe()
			return
		}
		r.drawImageXObject(s)
	}
}

func (r *Renderer) DrawForm(s *cos.Stream, m geom.Matrix, res cos.Dict) {
	r.drawForm(s, m, res)
}

func (r *Renderer) formMatrix(s *cos.Stream) geom.Matrix {
	m := geom.Identity
	if arr, ok := cos.AsArray(r.resolve(s.Dict["Matrix"])); ok && len(arr) == 6 {
		var objs []cos.Object
		for _, v := range arr {
			objs = append(objs, r.resolve(v))
		}
		if mm, ok := matrixFrom(objs); ok {
			m = mm
		}
	}
	return m
}

func (r *Renderer) rectOf(o cos.Object) (geom.Rect, bool) {
	arr, ok := cos.AsArray(r.resolve(o))
	if !ok || len(arr) < 4 {
		return geom.Rect{}, false
	}
	v := make([]float64, 4)
	for i := 0; i < 4; i++ {
		f, ok := cos.AsFloat(r.resolve(arr[i]))
		if !ok {
			return geom.Rect{}, false
		}
		v[i] = f
	}
	return geom.Rect{X0: v[0], Y0: v[1], X1: v[2], Y1: v[3]}.Normalize(), true
}

func (r *Renderer) drawForm(s *cos.Stream, extra geom.Matrix, res cos.Dict) {
	if r.forms[s] || r.depth > 28 || r.err != nil {
		return
	}
	if r.ctx != nil && r.ctx.Err() != nil {
		r.err = r.ctx.Err()
		return
	}
	fm := r.formMatrix(s).Mul(extra).Mul(r.gs.ctm)
	bbox, hasBBox := r.rectOf(s.Dict["BBox"])
	var data []byte
	if !r.opt.NoPaint && r.c != nil {
		clipRect := r.c.Bounds
		if r.gs.clip != nil {
			clipRect = clipRect.Intersect(r.gs.clip.Rect)
		}
		if clipRect.Empty() {
			return
		}
		if hasBBox {
			if bbox.Empty() {
				return
			}
			if raster.DeviceRect(fm.TransformRect(bbox), clipRect).Empty() {
				return
			}
		}
		if !r.inFormCache && res == nil && hasBBox && r.cache != nil && r.cache.forms != nil {
			handled, fallbackData := r.tryDrawFormCached(s, fm, bbox, clipRect)
			if handled {
				return
			}
			data = fallbackData
		}
	}
	if data == nil {
		var err error
		data, err = r.doc.StreamData(s)
		if err != nil && len(data) == 0 {
			return
		}
	}
	r.forms[s] = true
	r.depth++
	defer func() {
		delete(r.forms, s)
		r.depth--
	}()
	r.pushState()
	defer r.popState()
	gs := r.gs
	gs.ctm = fm
	savedBase := r.patBase
	r.patBase = gs.ctm
	defer func() { r.patBase = savedBase }()
	if hasBBox {
		r.ClipRect(bbox)
	}
	if res == nil {
		res = r.dict(s.Dict["Resources"])
	}
	pushed := res != nil
	if pushed {
		r.res = append(r.res, res)
	}
	group := r.dict(s.Dict["Group"])
	savedPath := r.path
	r.path = geom.Path{}
	if group != nil {
		r.runGroup(group, data)
	} else {
		r.exec(data)
	}
	r.path = savedPath
	if pushed {
		r.res = r.res[:len(r.res)-1]
	}
}

func (r *Renderer) inlineImage(lx *cos.Lexer, content []byte) {
	dict := cos.Dict{}
	for {
		pos := lx.Pos()
		sub := cos.NewParser(content[pos:])
		k, err := sub.Parse()
		if err != nil {
			lx.SetPos(len(content))
			return
		}
		if kw, ok := k.(cos.Keyword); ok {
			lx.SetPos(pos + sub.Lexer().Pos())
			if kw == "ID" {
				break
			}
			continue
		}
		v, err := sub.Parse()
		if err != nil {
			lx.SetPos(len(content))
			return
		}
		lx.SetPos(pos + sub.Lexer().Pos())
		if n, ok := k.(cos.Name); ok {
			dict[n] = v
		}
	}
	pos := lx.Pos()
	if pos < len(content) && cos.IsSpace(content[pos]) {
		pos++
	}
	end := findEI(content, pos, r.inlineLength(dict))
	data := content[pos:end]
	next := end + 2
	if next > len(content) {
		next = len(content)
	}
	lx.SetPos(next)
	if r.visible() {
		if r.formProbe && r.mapper != nil {
			r.markFormUnsafe()
			return
		}
		r.drawInlineImage(dict, data)
	}
}

func findEI(b []byte, from int, hint int) int {
	if hint > 0 && from+hint <= len(b) {
		i := from + hint
		for j := i; j < len(b) && j < i+8; j++ {
			if b[j] == 'E' && j+1 < len(b) && b[j+1] == 'I' && (j+2 >= len(b) || cos.IsSpace(b[j+2]) || cos.IsDelimiter(b[j+2])) {
				return j
			}
		}
	}
	i := from
	for {
		k := bytes.Index(b[i:], []byte("EI"))
		if k < 0 {
			return len(b)
		}
		j := i + k
		if (j == from || cos.IsSpace(b[j-1])) && (j+2 >= len(b) || cos.IsSpace(b[j+2]) || cos.IsDelimiter(b[j+2])) && plausibleAfterEI(b[j+2:]) {
			return j
		}
		i = j + 2
	}
}

func plausibleAfterEI(b []byte) bool {
	n := 0
	for i := 0; i < len(b) && n < 32; i++ {
		c := b[i]
		if c > 127 || (c < 32 && !cos.IsSpace(c)) {
			return false
		}
		n++
	}
	return true
}

func (r *Renderer) DrawAnnotation(s *cos.Stream, m geom.Matrix) {
	r.pushState()
	defer r.popState()
	saved := r.gs
	clip := r.rootClip
	if clip == nil {
		clip = saved.clip
	}
	fresh := newGState(r.base, clip)
	r.gs = fresh
	r.drawForm(s, m, nil)
	r.gs = saved
}
