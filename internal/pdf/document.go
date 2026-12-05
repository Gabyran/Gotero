package pdf

import (
	"context"
	"errors"
	"image"
	"io"
	"math"
	"sync"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/render"
)

var (
	ErrPageRange = errors.New("pdf: page out of range")
	ErrClosed    = errors.New("pdf: document closed")
	ErrNoPages   = errors.New("pdf: document has no pages")
	ErrPassword  = cos.ErrPassword
)

type Options struct {
	Password   string
	CacheBytes int64
}

type Document struct {
	cos    *cos.Doc
	pages  []*Page
	cache  *render.Cache
	mu     sync.Mutex
	closed bool
	ocg    *ocConfig
	ocOnce sync.Once
	extra  sync.Map
}

type Page struct {
	doc       *Document
	Index     int
	Ref       cos.Ref
	Dict      cos.Dict
	MediaBox  geom.Rect
	CropBox   geom.Rect
	BleedBox  geom.Rect
	TrimBox   geom.Rect
	ArtBox    geom.Rect
	Rotate    int
	UserUnit  float64
	Resources cos.Dict
}

func OpenFile(path string, opt Options) (*Document, error) {
	d, err := cos.OpenFile(path, cos.Options{Password: opt.Password})
	if err != nil {
		return nil, err
	}
	return newDocument(d, opt)
}

func Open(r io.ReaderAt, size int64, opt Options) (*Document, error) {
	d, err := cos.Open(r, size, cos.Options{Password: opt.Password})
	if err != nil {
		return nil, err
	}
	return newDocument(d, opt)
}

func OpenBytes(b []byte, opt Options) (*Document, error) {
	d, err := cos.OpenBytes(b, cos.Options{Password: opt.Password})
	if err != nil {
		return nil, err
	}
	return newDocument(d, opt)
}

func newDocument(d *cos.Doc, opt Options) (*Document, error) {
	doc := &Document{cos: d, cache: render.NewCache(opt.CacheBytes)}
	doc.loadPages()
	if len(doc.pages) == 0 {
		d.Close()
		return nil, ErrNoPages
	}
	return doc, nil
}

func (d *Document) COS() *cos.Doc { return d.cos }

// PurgeCache clears transient render and COS caches while keeping the document open.
func (d *Document) PurgeCache() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	if d.cache != nil {
		d.cache.Clear()
	}
	if d.cos != nil {
		d.cos.PurgeCache()
	}
}

func (d *Document) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	if d.cache != nil {
		d.cache.Clear()
	}
	d.extra.Range(func(k, _ any) bool {
		d.extra.Delete(k)
		return true
	})
	return d.cos.Close()
}

func (d *Document) NumPages() int { return len(d.pages) }

func (d *Document) Page(i int) (*Page, error) {
	if i < 0 || i >= len(d.pages) {
		return nil, ErrPageRange
	}
	return d.pages[i], nil
}

func (d *Document) Catalog() cos.Dict {
	c, _ := cos.AsDict(d.cos.Resolve(d.cos.Trailer()["Root"]))
	return c
}

func (d *Document) Resolve(o cos.Object) cos.Object { return d.cos.Resolve(o) }

func (d *Document) dict(o cos.Object) cos.Dict {
	v, _ := cos.AsDict(d.cos.Resolve(o))
	return v
}

type inherited struct {
	res      cos.Object
	media    cos.Object
	crop     cos.Object
	rotate   cos.Object
	userUnit cos.Object
}

func (d *Document) loadPages() {
	root := d.Catalog()
	seen := map[cos.Ref]bool{}
	var walk func(o cos.Object, inh inherited, depth int)
	walk = func(o cos.Object, inh inherited, depth int) {
		if depth > 64 || len(d.pages) > 1<<20 {
			return
		}
		ref, isRef := o.(cos.Ref)
		if isRef {
			if seen[ref] {
				return
			}
			seen[ref] = true
		}
		n := d.dict(o)
		if n == nil {
			return
		}
		if v, ok := n["Resources"]; ok {
			inh.res = v
		}
		if v, ok := n["MediaBox"]; ok {
			inh.media = v
		}
		if v, ok := n["CropBox"]; ok {
			inh.crop = v
		}
		if v, ok := n["Rotate"]; ok {
			inh.rotate = v
		}
		if v, ok := n["UserUnit"]; ok {
			inh.userUnit = v
		}
		typ, _ := cos.AsName(d.cos.Resolve(n["Type"]))
		kids, hasKids := cos.AsArray(d.cos.Resolve(n["Kids"]))
		if typ == "Pages" || (typ != "Page" && hasKids) {
			for _, k := range kids {
				walk(k, inh, depth+1)
			}
			return
		}
		d.pages = append(d.pages, d.newPage(len(d.pages), ref, n, inh))
	}
	if root != nil {
		walk(root["Pages"], inherited{}, 0)
	}
	if len(d.pages) == 0 {
		d.scanPages()
	}
}

func (d *Document) scanPages() {
	var refs []cos.Ref
	d.cos.ForEachObject(func(r cos.Ref) {
		if len(refs) > 1<<16 {
			return
		}
		if n := d.dict(r); n != nil {
			if t, _ := cos.AsName(d.cos.Resolve(n["Type"])); t == "Page" {
				refs = append(refs, r)
			}
		}
	})
	for _, r := range refs {
		n := d.dict(r)
		inh := inherited{}
		for p, i := n, 0; p != nil && i < 32; p, i = d.dict(p["Parent"]), i+1 {
			if inh.res == nil {
				inh.res = p["Resources"]
			}
			if inh.media == nil {
				inh.media = p["MediaBox"]
			}
			if inh.crop == nil {
				inh.crop = p["CropBox"]
			}
			if inh.rotate == nil {
				inh.rotate = p["Rotate"]
			}
		}
		d.pages = append(d.pages, d.newPage(len(d.pages), r, n, inh))
	}
}

func (d *Document) rect(o cos.Object) (geom.Rect, bool) {
	arr, ok := cos.AsArray(d.cos.Resolve(o))
	if !ok || len(arr) < 4 {
		return geom.Rect{}, false
	}
	var v [4]float64
	for i := 0; i < 4; i++ {
		f, ok := cos.AsFloat(d.cos.Resolve(arr[i]))
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return geom.Rect{}, false
		}
		v[i] = f
	}
	r := geom.Rect{X0: v[0], Y0: v[1], X1: v[2], Y1: v[3]}.Normalize()
	return r, !r.Empty()
}

func (d *Document) newPage(i int, ref cos.Ref, n cos.Dict, inh inherited) *Page {
	p := &Page{doc: d, Index: i, Ref: ref, Dict: n, UserUnit: 1}
	media, ok := d.rect(inh.media)
	if !ok {
		media = geom.Rect{X0: 0, Y0: 0, X1: 612, Y1: 792}
	}
	p.MediaBox = media
	p.CropBox = media
	if c, ok := d.rect(inh.crop); ok {
		if x := c.Intersect(media); !x.Empty() {
			p.CropBox = x
		}
	}
	box := func(k cos.Name) geom.Rect {
		if b, ok := d.rect(n[k]); ok {
			if x := b.Intersect(p.CropBox); !x.Empty() {
				return x
			}
		}
		return p.CropBox
	}
	p.BleedBox = box("BleedBox")
	p.TrimBox = box("TrimBox")
	p.ArtBox = box("ArtBox")
	if v, ok := cos.AsInt(d.cos.Resolve(inh.rotate)); ok {
		p.Rotate = NormalizeRotate(v)
	}
	if v, ok := cos.AsFloat(d.cos.Resolve(inh.userUnit)); ok && v > 0 && v < 1000 {
		p.UserUnit = v
	}
	p.Resources = d.dict(inh.res)
	return p
}

func NormalizeRotate(r int) int {
	r %= 360
	if r < 0 {
		r += 360
	}
	switch {
	case r < 45 || r >= 315:
		return 0
	case r < 135:
		return 90
	case r < 225:
		return 180
	}
	return 270
}

func (p *Page) Size() (w, h float64) {
	w = p.CropBox.Width() * p.UserUnit
	h = p.CropBox.Height() * p.UserUnit
	if p.Rotate%180 == 90 {
		w, h = h, w
	}
	return w, h
}

func (p *Page) Transform(extraRotate int) geom.Matrix {
	cb := p.CropBox
	uu := p.UserUnit
	m := geom.Translate(-cb.X0, -cb.Y1).Mul(geom.Scale(uu, -uu))
	w, h := cb.Width()*uu, cb.Height()*uu
	switch NormalizeRotate(p.Rotate + extraRotate) {
	case 90:
		m = m.Mul(geom.Matrix{0, 1, -1, 0, h, 0})
	case 180:
		m = m.Mul(geom.Matrix{-1, 0, 0, -1, w, h})
	case 270:
		m = m.Mul(geom.Matrix{0, -1, 1, 0, 0, w})
	}
	return m
}

func (p *Page) Contents() ([]byte, error) {
	d := p.doc
	c := d.cos.Resolve(p.Dict["Contents"])
	var streams []*cos.Stream
	switch v := c.(type) {
	case *cos.Stream:
		streams = append(streams, v)
	case cos.Array:
		for _, e := range v {
			if s, ok := d.cos.Resolve(e).(*cos.Stream); ok {
				streams = append(streams, s)
			}
		}
	}
	var out []byte
	var firstErr error
	for _, s := range streams {
		b, err := d.cos.StreamData(s)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		out = append(out, b...)
		out = append(out, '\n')
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

type RenderOptions struct {
	Scale         float64
	Rotate        int
	Area          geom.Rect
	NoAnnotations bool
	SkipMarkup    bool
	Transparent   bool
	MinLineWidth  float64
	Print         bool
	NoImageReduce bool
	Theme         *render.Theme
}

func (d *Document) RenderPage(ctx context.Context, index int, dst *image.RGBA, opt RenderOptions) error {
	p, err := d.Page(index)
	if err != nil {
		return err
	}
	return p.Render(ctx, dst, opt)
}

func (p *Page) DeviceMatrix(dst image.Rectangle, opt RenderOptions) geom.Matrix {
	s := opt.Scale
	if s <= 0 {
		s = 1
	}
	m := p.Transform(opt.Rotate).Mul(geom.Scale(s, s))
	ox, oy := 0.0, 0.0
	if !opt.Area.Empty() {
		ox, oy = opt.Area.X0*s, opt.Area.Y0*s
	}
	return m.Mul(geom.Translate(float64(dst.Min.X)-ox, float64(dst.Min.Y)-oy))
}

func (p *Page) Render(ctx context.Context, dst *image.RGBA, opt RenderOptions) error {
	d := p.doc
	d.mu.Lock()
	closed := d.closed
	d.mu.Unlock()
	if closed {
		return ErrClosed
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m := p.DeviceMatrix(dst.Rect, opt)
	c := render.NewCanvas(dst, dst.Rect)
	defer c.Release()
	if !opt.Transparent {
		bg := [4]uint8{255, 255, 255, 255}
		if opt.Theme != nil {
			bg = [4]uint8{opt.Theme.Background[0], opt.Theme.Background[1], opt.Theme.Background[2], 255}
		}
		c.Fill(dst.Rect, bg)
	} else {
		c.Fill(dst.Rect, [4]uint8{})
	}
	r := render.New(d.cos, c, m, render.Options{
		MinLineWidth:  opt.MinLineWidth,
		NoImageReduce: opt.NoImageReduce,
		Cache:         d.cache,
		Visible:       d.visibleFunc(opt.Print),
		Theme:         opt.Theme,
	})
	r.ClipRect(p.CropBox)
	content, _ := p.Contents()
	if err := r.Run(ctx, content, p.Resources); err != nil {
		return err
	}
	if !opt.NoAnnotations {
		if err := p.renderAnnotations(ctx, r, opt); err != nil {
			return err
		}
	}
	return ctx.Err()
}
