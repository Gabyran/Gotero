package font

import (
	"gotero/internal/pdf/font/cff"
	"gotero/internal/pdf/font/encoding"
	"gotero/internal/pdf/font/sfnt"
	"gotero/internal/pdf/font/type1"
	"gotero/internal/pdf/geom"
)

type program interface {
	path(gid int) (*geom.Path, error)
	numGlyphs() int
	byName(name string) (int, bool)
	advance(gid int) float64
}

type sfntProg struct {
	f     *sfnt.Font
	scale float64
}

func (p *sfntProg) path(gid int) (*geom.Path, error) {
	pt, err := p.f.GlyphPath(gid)
	if err != nil || pt == nil {
		return pt, err
	}
	pt.Transform(geom.Scale(p.scale, p.scale))
	return pt, nil
}

func (p *sfntProg) numGlyphs() int { return p.f.NumGlyphs() }

func (p *sfntProg) byName(name string) (int, bool) {
	if g, ok := p.f.GlyphByName(name); ok {
		return g, true
	}
	if u := encoding.ToUnicode(name); u != "" {
		r := []rune(u)
		if len(r) == 1 {
			return p.f.LookupRune(r[0])
		}
	}
	return 0, false
}

func (p *sfntProg) advance(gid int) float64 { return float64(p.f.Advance(gid)) * p.scale }

type cffProg struct {
	f *cff.Font
}

func (p *cffProg) path(gid int) (*geom.Path, error) {
	pt, err := p.f.GlyphPath(gid)
	if err != nil || pt == nil {
		return pt, err
	}
	pt.Transform(p.f.FontMatrix(gid))
	return pt, nil
}

func (p *cffProg) numGlyphs() int { return p.f.NumGlyphs() }

func (p *cffProg) byName(name string) (int, bool) { return p.f.GlyphByName(name) }

func (p *cffProg) advance(gid int) float64 {
	m := p.f.FontMatrix(gid)
	return p.f.Width(gid) * m[0]
}

type t1Prog struct {
	f     *type1.Font
	names []string
	index map[string]int
}

func newT1Prog(f *type1.Font) *t1Prog {
	p := &t1Prog{f: f, names: f.GlyphNames(), index: map[string]int{}}
	for i, n := range p.names {
		p.index[n] = i
	}
	return p
}

func (p *t1Prog) path(gid int) (*geom.Path, error) {
	if gid < 0 || gid >= len(p.names) {
		return &geom.Path{}, nil
	}
	pt, err := p.f.GlyphPath(p.names[gid])
	if err != nil || pt == nil {
		return pt, err
	}
	pt.Transform(p.f.FontMatrix())
	return pt, nil
}

func (p *t1Prog) numGlyphs() int { return len(p.names) }

func (p *t1Prog) byName(name string) (int, bool) {
	i, ok := p.index[name]
	return i, ok
}

func (p *t1Prog) advance(gid int) float64 {
	if gid < 0 || gid >= len(p.names) {
		return 0
	}
	w, _ := p.f.Width(p.names[gid])
	return w * p.f.FontMatrix()[0]
}
