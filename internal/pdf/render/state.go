package render

import (
	"gotero/internal/pdf/color"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/raster"
)

type paintColor struct {
	space   color.Space
	comps   []float64
	pattern cos.Object
	rgba    [4]uint8
}

func (p *paintColor) set(cs color.Space, comps []float64) {
	p.space = cs
	p.comps = comps
	p.pattern = nil
	p.update()
}

func (p *paintColor) update() {
	if p.space == nil {
		p.rgba = [4]uint8{0, 0, 0, 255}
		return
	}
	cs := p.space
	if pt, ok := cs.(*color.Pattern); ok {
		if pt.Base == nil {
			p.rgba = [4]uint8{0, 0, 0, 255}
			return
		}
		cs = pt.Base
	}
	comps := p.comps
	if len(comps) < cs.N() {
		c := make([]float64, cs.N())
		cs.Initial(c)
		copy(c, comps)
		comps = c
	}
	r, g, b := cs.RGB(comps)
	p.rgba = [4]uint8{to8(float32(r)), to8(float32(g)), to8(float32(b)), 255}
}

type textState struct {
	charSpace float64
	wordSpace float64
	hscale    float64
	leading   float64
	font      *fontRef
	size      float64
	render    int
	rise      float64
	knockout  bool
	tm, tlm   geom.Matrix
	clipPath  *geom.Path
	inText    bool
}

type gstate struct {
	ctm         geom.Matrix
	clip        *Clip
	fill        paintColor
	stroke      paintColor
	lineWidth   float64
	lineCap     raster.Cap
	lineJoin    raster.Join
	miterLimit  float64
	dash        []float64
	dashPhase   float64
	fillAlpha   float64
	strokeAlpha float64
	alphaShape  bool
	blend       BlendMode
	softMask    *raster.Mask
	text        textState
	type3Mask   bool
}

func newGState(ctm geom.Matrix, clip *Clip) *gstate {
	g := &gstate{
		ctm:         ctm,
		clip:        clip,
		lineWidth:   1,
		miterLimit:  10,
		fillAlpha:   1,
		strokeAlpha: 1,
	}
	g.fill.set(color.DeviceGray, []float64{0})
	g.stroke.set(color.DeviceGray, []float64{0})
	g.text.hscale = 1
	g.text.tm = geom.Identity
	g.text.tlm = geom.Identity
	return g
}

func (g *gstate) clone() *gstate {
	n := *g
	return &n
}

func (g *gstate) deepClone() *gstate {
	n := *g
	if len(g.fill.comps) > 0 {
		n.fill.comps = append([]float64(nil), g.fill.comps...)
	}
	if len(g.stroke.comps) > 0 {
		n.stroke.comps = append([]float64(nil), g.stroke.comps...)
	}
	if len(g.dash) > 0 {
		n.dash = append([]float64(nil), g.dash...)
	}
	return &n
}

func deviceSpaceID(cs color.Space) (uint8, bool) {
	switch cs {
	case nil, color.DeviceGray:
		return 1, true
	case color.DeviceRGB:
		return 2, true
	case color.DeviceCMYK:
		return 3, true
	}
	return 0, false
}
