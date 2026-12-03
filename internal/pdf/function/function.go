package function

import (
	"errors"
	"math"

	"gotero/internal/pdf/cos"
)

type Func interface {
	In() int
	Out() int
	Eval(in []float64, out []float64)
}

type base struct {
	domain []float64
	rng    []float64
}

func (b *base) In() int { return len(b.domain) / 2 }

func (b *base) clipIn(i int, v float64) float64 {
	if 2*i+1 < len(b.domain) {
		return clamp(v, b.domain[2*i], b.domain[2*i+1])
	}
	return v
}

func (b *base) clipOut(out []float64) {
	for i := range out {
		if 2*i+1 < len(b.rng) {
			out[i] = clamp(out[i], b.rng[2*i], b.rng[2*i+1])
		}
	}
}

func clamp(v, lo, hi float64) float64 {
	if lo > hi {
		lo, hi = hi, lo
	}
	if v < lo || math.IsNaN(v) {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func floats(d *cos.Doc, o cos.Object) []float64 {
	a, ok := d.Resolve(o).(cos.Array)
	if !ok {
		return nil
	}
	out := make([]float64, 0, len(a))
	for _, x := range a {
		f, ok := cos.AsFloat(d.Resolve(x))
		if !ok {
			f = 0
		}
		out = append(out, f)
	}
	return out
}

func Load(d *cos.Doc, o cos.Object) (Func, error) {
	return load(d, o, 0)
}

func LoadArray(d *cos.Doc, o cos.Object) (Func, error) {
	o = d.Resolve(o)
	arr, ok := o.(cos.Array)
	if !ok {
		return Load(d, o)
	}
	var fs []Func
	for _, x := range arr {
		f, err := Load(d, x)
		if err != nil {
			return nil, err
		}
		fs = append(fs, f)
	}
	if len(fs) == 1 {
		return fs[0], nil
	}
	return &multi{fs: fs}, nil
}

type multi struct{ fs []Func }

func (m *multi) In() int { return m.fs[0].In() }
func (m *multi) Out() int {
	n := 0
	for _, f := range m.fs {
		n += f.Out()
	}
	return n
}
func (m *multi) Eval(in, out []float64) {
	var tmp [32]float64
	k := 0
	for _, f := range m.fs {
		n := f.Out()
		f.Eval(in, tmp[:n])
		for i := 0; i < n && k < len(out); i++ {
			out[k] = tmp[i]
			k++
		}
	}
}

func load(d *cos.Doc, o cos.Object, depth int) (Func, error) {
	if depth > 8 {
		return nil, errors.New("function: nesting too deep")
	}
	o = d.Resolve(o)
	dict, ok := cos.AsDict(o)
	if !ok {
		if n, ok := o.(cos.Name); ok && n == "Identity" {
			return identity{}, nil
		}
		return nil, errors.New("function: not a dictionary")
	}
	b := base{domain: floats(d, dict["Domain"]), rng: floats(d, dict["Range"])}
	if len(b.domain) < 2 {
		b.domain = []float64{0, 1}
	}
	typ, _ := cos.AsInt(d.Resolve(dict["FunctionType"]))
	switch typ {
	case 0:
		s, ok := o.(*cos.Stream)
		if !ok {
			return nil, errors.New("function: sampled function needs stream")
		}
		return loadSampled(d, s, b)
	case 2:
		return loadExponential(d, dict, b)
	case 3:
		return loadStitching(d, dict, b, depth)
	case 4:
		s, ok := o.(*cos.Stream)
		if !ok {
			return nil, errors.New("function: postscript function needs stream")
		}
		data, err := d.StreamData(s)
		if err != nil && len(data) == 0 {
			return nil, err
		}
		prog, err := compilePS(data)
		if err != nil {
			return nil, err
		}
		if len(b.rng) < 2 {
			return nil, errors.New("function: postscript function needs Range")
		}
		return &psFunc{base: b, prog: prog}, nil
	}
	return nil, errors.New("function: unknown type")
}

type identity struct{}

func (identity) In() int  { return 1 }
func (identity) Out() int { return 1 }
func (identity) Eval(in, out []float64) {
	for i := range out {
		if i < len(in) {
			out[i] = in[i]
		}
	}
}

type sampled struct {
	base
	size    []int
	bps     int
	encode  []float64
	decode  []float64
	samples []float64
	nout    int
}

func loadSampled(d *cos.Doc, s *cos.Stream, b base) (Func, error) {
	dict := s.Dict
	sz := floats(d, dict["Size"])
	bps, _ := cos.AsInt(d.Resolve(dict["BitsPerSample"]))
	if len(sz) == 0 || len(b.rng) < 2 {
		return nil, errors.New("function: bad sampled function")
	}
	switch bps {
	case 1, 2, 4, 8, 12, 16, 24, 32:
	default:
		return nil, errors.New("function: bad BitsPerSample")
	}
	f := &sampled{base: b, bps: bps, nout: len(b.rng) / 2}
	total := 1
	for _, v := range sz {
		n := int(v)
		if n < 1 {
			n = 1
		}
		f.size = append(f.size, n)
		total *= n
		if total > 1<<22 {
			return nil, errors.New("function: sample table too large")
		}
	}
	for len(f.size) < f.In() {
		f.size = append(f.size, 1)
	}
	f.encode = floats(d, dict["Encode"])
	if len(f.encode) < 2*f.In() {
		f.encode = nil
		for _, n := range f.size {
			f.encode = append(f.encode, 0, float64(n-1))
		}
	}
	f.decode = floats(d, dict["Decode"])
	if len(f.decode) < 2*f.nout {
		f.decode = append([]float64(nil), b.rng...)
	}
	data, _ := d.StreamData(s)
	n := total * f.nout
	f.samples = make([]float64, n)
	maxv := math.Pow(2, float64(bps)) - 1
	bitPos := 0
	for i := 0; i < n; i++ {
		var v uint64
		for k := 0; k < bps; {
			byteIdx := bitPos / 8
			if byteIdx >= len(data) {
				break
			}
			off := bitPos % 8
			take := 8 - off
			if take > bps-k {
				take = bps - k
			}
			bits := (uint64(data[byteIdx]) >> uint(8-off-take)) & (1<<uint(take) - 1)
			v = v<<uint(take) | bits
			k += take
			bitPos += take
		}
		j := i % f.nout
		f.samples[i] = f.decode[2*j] + float64(v)*(f.decode[2*j+1]-f.decode[2*j])/maxv
	}
	return f, nil
}

func (f *sampled) Out() int { return f.nout }

func (f *sampled) Eval(in, out []float64) {
	m := f.In()
	var e [16]float64
	var i0 [16]int
	var fr [16]float64
	if m > 16 {
		m = 16
	}
	for i := 0; i < m; i++ {
		x := 0.0
		if i < len(in) {
			x = in[i]
		}
		x = f.clipIn(i, x)
		d0, d1 := f.domain[2*i], f.domain[2*i+1]
		t := 0.0
		if d1 != d0 {
			t = (x - d0) / (d1 - d0)
		}
		e[i] = f.encode[2*i] + t*(f.encode[2*i+1]-f.encode[2*i])
		e[i] = clamp(e[i], 0, float64(f.size[i]-1))
		i0[i] = int(math.Floor(e[i]))
		if i0[i] >= f.size[i]-1 {
			i0[i] = f.size[i] - 1
			fr[i] = 0
			if f.size[i] > 1 {
				i0[i] = f.size[i] - 2
				fr[i] = 1
			}
		} else {
			fr[i] = e[i] - float64(i0[i])
		}
	}
	nout := f.nout
	for j := 0; j < nout && j < len(out); j++ {
		out[j] = 0
	}
	corners := 1 << uint(m)
	for c := 0; c < corners; c++ {
		w := 1.0
		idx := 0
		stride := 1
		skip := false
		for i := 0; i < m; i++ {
			bit := (c >> uint(i)) & 1
			k := i0[i] + bit
			if bit == 1 {
				w *= fr[i]
			} else {
				w *= 1 - fr[i]
			}
			if k >= f.size[i] {
				if w != 0 {
					k = f.size[i] - 1
				} else {
					skip = true
				}
			}
			idx += k * stride
			stride *= f.size[i]
		}
		if skip || w == 0 {
			continue
		}
		base := idx * nout
		for j := 0; j < nout && j < len(out); j++ {
			if base+j < len(f.samples) {
				out[j] += w * f.samples[base+j]
			}
		}
	}
	f.clipOut(out[:min(nout, len(out))])
}

type exponential struct {
	base
	c0, c1 []float64
	n      float64
}

func loadExponential(d *cos.Doc, dict cos.Dict, b base) (Func, error) {
	f := &exponential{base: b}
	f.c0 = floats(d, dict["C0"])
	f.c1 = floats(d, dict["C1"])
	if f.c0 == nil {
		f.c0 = []float64{0}
	}
	if f.c1 == nil {
		f.c1 = []float64{1}
	}
	for len(f.c1) < len(f.c0) {
		f.c1 = append(f.c1, 1)
	}
	for len(f.c0) < len(f.c1) {
		f.c0 = append(f.c0, 0)
	}
	f.n, _ = cos.AsFloat(d.Resolve(dict["N"]))
	return f, nil
}

func (f *exponential) Out() int { return len(f.c0) }

func (f *exponential) Eval(in, out []float64) {
	x := 0.0
	if len(in) > 0 {
		x = in[0]
	}
	x = f.clipIn(0, x)
	p := math.Pow(x, f.n)
	if f.n == 1 {
		p = x
	}
	if math.IsNaN(p) || math.IsInf(p, 0) {
		p = 0
	}
	for i := range f.c0 {
		if i < len(out) {
			out[i] = f.c0[i] + p*(f.c1[i]-f.c0[i])
		}
	}
	f.clipOut(out[:min(len(f.c0), len(out))])
}

type stitching struct {
	base
	fns    []Func
	bounds []float64
	encode []float64
	nout   int
}

func loadStitching(d *cos.Doc, dict cos.Dict, b base, depth int) (Func, error) {
	arr, ok := d.Resolve(dict["Functions"]).(cos.Array)
	if !ok || len(arr) == 0 {
		return nil, errors.New("function: stitching without functions")
	}
	f := &stitching{base: b}
	for _, x := range arr {
		g, err := load(d, x, depth+1)
		if err != nil {
			return nil, err
		}
		f.fns = append(f.fns, g)
		if g.Out() > f.nout {
			f.nout = g.Out()
		}
	}
	f.bounds = floats(d, dict["Bounds"])
	f.encode = floats(d, dict["Encode"])
	for len(f.bounds) < len(f.fns)-1 {
		f.bounds = append(f.bounds, f.domain[1])
	}
	for len(f.encode) < 2*len(f.fns) {
		f.encode = append(f.encode, 0, 1)
	}
	return f, nil
}

func (f *stitching) Out() int { return f.nout }

func (f *stitching) Eval(in, out []float64) {
	x := 0.0
	if len(in) > 0 {
		x = in[0]
	}
	x = f.clipIn(0, x)
	k := len(f.fns) - 1
	for i := 0; i < len(f.fns)-1; i++ {
		if x < f.bounds[i] {
			k = i
			break
		}
	}
	lo := f.domain[0]
	if k > 0 {
		lo = f.bounds[k-1]
	}
	hi := f.domain[1]
	if k < len(f.fns)-1 {
		hi = f.bounds[k]
	}
	e0, e1 := f.encode[2*k], f.encode[2*k+1]
	t := e0
	if hi != lo {
		t = e0 + (x-lo)*(e1-e0)/(hi-lo)
	}
	f.fns[k].Eval([]float64{t}, out)
	f.clipOut(out[:min(f.nout, len(out))])
}
