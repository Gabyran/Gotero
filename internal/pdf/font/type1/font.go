package type1

import (
	"errors"
	"fmt"

	"gotero/internal/pdf/geom"
)

var (
	ErrCFF        = errors.New("type1: data is a bare CFF font program")
	ErrNoFont     = errors.New("type1: no charstrings found")
	ErrNoGlyph    = errors.New("type1: glyph not found")
	ErrCharstring = errors.New("type1: invalid charstring")
)

var defaultMatrix = geom.Matrix{0.001, 0, 0, 0.001, 0, 0}

type glyph struct {
	name     string
	cs       []byte
	width    float64
	hasWidth bool
}

type Font struct {
	name     string
	matrix   geom.Matrix
	bbox     geom.Rect
	encoding [256]string
	glyphs   []glyph
	index    map[string]int
	subrs    [][]byte
}

func Parse(data []byte) (f *Font, err error) {
	defer func() {
		if r := recover(); r != nil {
			f, err = nil, fmt.Errorf("type1: malformed font: %v", r)
		}
	}()
	return parse(data)
}

func parse(data []byte) (*Font, error) {
	if isCFF(data) {
		return nil, ErrCFF
	}
	text, hint := unwrapPFB(data)
	clear, priv := splitEexec(text, hint)
	f := &Font{matrix: defaultMatrix}
	f.parseHeader(clear)
	f.parsePrivate(priv)
	if len(f.glyphs) == 0 {
		return nil, ErrNoFont
	}
	f.computeWidths()
	return f, nil
}

func (f *Font) FontName() string { return f.name }

func (f *Font) FontMatrix() geom.Matrix { return f.matrix }

func (f *Font) BBox() geom.Rect { return f.bbox }

func (f *Font) Encoding() [256]string { return f.encoding }

func (f *Font) NumGlyphs() int { return len(f.glyphs) }

func (f *Font) GlyphNames() []string {
	names := make([]string, len(f.glyphs))
	for i := range f.glyphs {
		names[i] = f.glyphs[i].name
	}
	return names
}

func (f *Font) HasGlyph(name string) bool {
	_, ok := f.index[name]
	return ok
}

func (f *Font) Width(name string) (float64, bool) {
	i, ok := f.index[name]
	if !ok || !f.glyphs[i].hasWidth {
		return 0, false
	}
	return f.glyphs[i].width, true
}

func (f *Font) GlyphPath(name string) (*geom.Path, error) {
	if !f.HasGlyph(name) {
		return nil, ErrNoGlyph
	}
	p := &geom.Path{}
	err := f.AppendGlyphPath(p, name)
	return p, err
}

func (f *Font) AppendGlyphPath(p *geom.Path, name string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%w: %v", ErrCharstring, r)
		}
	}()
	return f.appendGlyph(p, name)
}

func (f *Font) appendGlyph(p *geom.Path, name string) error {
	i, ok := f.index[name]
	if !ok {
		return ErrNoGlyph
	}
	var in interp
	in.f = f
	in.path = p
	in.budget = maxOps
	_, err := in.run(f.glyphs[i].cs, 0)
	in.closePath()
	return err
}

func (f *Font) computeWidths() {
	var in interp
	for i := range f.glyphs {
		g := &f.glyphs[i]
		in = interp{f: f, budget: widthOps, widthOnly: true}
		in.run(g.cs, 0)
		g.width, g.hasWidth = in.width, in.hasWidth
	}
}

func (f *Font) lookup(name string) ([]byte, bool) {
	i, ok := f.index[name]
	if !ok {
		return nil, false
	}
	return f.glyphs[i].cs, true
}
