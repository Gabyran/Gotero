package color

import (
	"errors"
	"math"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/function"
)

type Space interface {
	N() int
	Family() string
	RGB(c []float64) (r, g, b float64)
	Initial(dst []float64)
}

type Ranger interface {
	Range(i int) (lo, hi float64)
}

func Range(s Space, i int) (float64, float64) {
	if r, ok := s.(Ranger); ok {
		return r.Range(i)
	}
	return 0, 1
}

type gray struct{}
type rgb struct{}
type cmyk struct{}

var (
	DeviceGray Space = gray{}
	DeviceRGB  Space = rgb{}
	DeviceCMYK Space = cmyk{}
)

func (gray) N() int              { return 1 }
func (gray) Family() string      { return "DeviceGray" }
func (gray) Initial(d []float64) { d[0] = 0 }
func (gray) RGB(c []float64) (float64, float64, float64) {
	g := clamp01(at(c, 0))
	return g, g, g
}

func (rgb) N() int         { return 3 }
func (rgb) Family() string { return "DeviceRGB" }
func (rgb) Initial(d []float64) {
	d[0], d[1], d[2] = 0, 0, 0
}
func (rgb) RGB(c []float64) (float64, float64, float64) {
	return clamp01(at(c, 0)), clamp01(at(c, 1)), clamp01(at(c, 2))
}

func (cmyk) N() int         { return 4 }
func (cmyk) Family() string { return "DeviceCMYK" }
func (cmyk) Initial(d []float64) {
	d[0], d[1], d[2], d[3] = 0, 0, 0, 1
}
func (cmyk) RGB(cv []float64) (float64, float64, float64) {
	return CMYKToRGB(clamp01(at(cv, 0)), clamp01(at(cv, 1)), clamp01(at(cv, 2)), clamp01(at(cv, 3)))
}

func CMYKToRGB(c, m, y, k float64) (float64, float64, float64) {
	r := 255 +
		c*(-4.387332384609988*c+54.48615194189176*m+18.82290502165302*y+212.25662451639585*k-285.2331026137004) +
		m*(1.7149763477362134*m-5.6096736904047315*y-17.873870861415444*k-5.497006427196366) +
		y*(-2.5217340131683033*y-21.248923337353073*k+17.5119270841813) +
		k*(-21.86122147463605*k-189.48180835922747)
	g := 255 +
		c*(8.841041422036149*c+60.118027045597366*m+6.871425592049007*y+31.159100130055922*k-79.2970844816548) +
		m*(-15.310361306967817*m+17.575251261109482*y+131.35250912493976*k-190.9453302588951) +
		y*(4.444339102852739*y+9.8632861493405*k-24.86741582555878) +
		k*(-20.737325471181034*k-187.80453709719578)
	b := 255 +
		c*(0.8842522430003296*c+8.078677503112928*m+30.89978309703729*y-0.23883238689178934*k-14.183576799673286) +
		m*(10.49593273432072*m+63.02378494754052*y+50.606957656360734*k-112.23884253719248) +
		y*(0.03296041114873217*y+115.60384449646641*k-193.58209356861505) +
		k*(-22.33816807309886*k-180.12613974708367)
	return clamp01(r / 255), clamp01(g / 255), clamp01(b / 255)
}

func at(c []float64, i int) float64 {
	if i < len(c) {
		return c[i]
	}
	return 0
}

func clamp01(v float64) float64 {
	if v < 0 || math.IsNaN(v) {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

type CalGray struct {
	wp    [3]float64
	gamma float64
}

func (*CalGray) N() int              { return 1 }
func (*CalGray) Family() string      { return "CalGray" }
func (*CalGray) Initial(d []float64) { d[0] = 0 }
func (s *CalGray) RGB(c []float64) (float64, float64, float64) {
	a := clamp01(at(c, 0))
	l := math.Pow(a, s.gamma)
	v := srgbGamma(l)
	return v, v, v
}

type CalRGB struct {
	wp    [3]float64
	gamma [3]float64
	m     [9]float64
}

func (*CalRGB) N() int         { return 3 }
func (*CalRGB) Family() string { return "CalRGB" }
func (*CalRGB) Initial(d []float64) {
	d[0], d[1], d[2] = 0, 0, 0
}
func (s *CalRGB) RGB(c []float64) (float64, float64, float64) {
	a := math.Pow(clamp01(at(c, 0)), s.gamma[0])
	b := math.Pow(clamp01(at(c, 1)), s.gamma[1])
	cc := math.Pow(clamp01(at(c, 2)), s.gamma[2])
	x := s.m[0]*a + s.m[3]*b + s.m[6]*cc
	y := s.m[1]*a + s.m[4]*b + s.m[7]*cc
	z := s.m[2]*a + s.m[5]*b + s.m[8]*cc
	return xyzToSRGB(x, y, z, s.wp)
}

type Lab struct {
	wp  [3]float64
	rng [4]float64
}

func (*Lab) N() int         { return 3 }
func (*Lab) Family() string { return "Lab" }
func (s *Lab) Initial(d []float64) {
	d[0] = 0
	d[1] = clampf(0, s.rng[0], s.rng[1])
	d[2] = clampf(0, s.rng[2], s.rng[3])
}
func (s *Lab) Range(i int) (float64, float64) {
	switch i {
	case 0:
		return 0, 100
	case 1:
		return s.rng[0], s.rng[1]
	}
	return s.rng[2], s.rng[3]
}
func (s *Lab) RGB(c []float64) (float64, float64, float64) {
	l := clampf(at(c, 0), 0, 100)
	a := clampf(at(c, 1), s.rng[0], s.rng[1])
	b := clampf(at(c, 2), s.rng[2], s.rng[3])
	m := (l + 16) / 116
	ll := m + a/500
	n := m - b/200
	g := func(x float64) float64 {
		if x >= 6.0/29 {
			return x * x * x
		}
		return 108.0 / 841 * (x - 4.0/29)
	}
	return xyzToSRGB(s.wp[0]*g(ll), s.wp[1]*g(m), s.wp[2]*g(n), s.wp)
}

func clampf(v, lo, hi float64) float64 {
	if v < lo || math.IsNaN(v) {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func srgbGamma(v float64) float64 {
	v = clamp01(v)
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

func xyzToSRGB(x, y, z float64, wp [3]float64) (float64, float64, float64) {
	if wp[0] > 0 && wp[1] > 0 && wp[2] > 0 {
		lms := func(x, y, z float64) (float64, float64, float64) {
			return 0.8951*x + 0.2664*y - 0.1614*z, -0.7502*x + 1.7135*y + 0.0367*z, 0.0389*x - 0.0685*y + 1.0296*z
		}
		sl, sm, ss := lms(wp[0], wp[1], wp[2])
		dl, dm, ds := lms(0.95047, 1, 1.08883)
		l, m, s := lms(x, y, z)
		l *= dl / sl
		m *= dm / sm
		s *= ds / ss
		x = 0.9869929*l - 0.1470543*m + 0.1599627*s
		y = 0.4323053*l + 0.5183603*m + 0.0492912*s
		z = -0.0085287*l + 0.0400428*m + 0.9684867*s
	}
	r := 3.2404542*x - 1.5371385*y - 0.4985314*z
	g := -0.9692660*x + 1.8760108*y + 0.0415560*z
	b := 0.0556434*x - 0.2040259*y + 1.0572252*z
	return srgbGamma(r), srgbGamma(g), srgbGamma(b)
}

type ICC struct {
	n   int
	alt Space
}

func (s *ICC) N() int                                      { return s.n }
func (s *ICC) Family() string                              { return "ICCBased" }
func (s *ICC) Initial(d []float64)                         { s.alt.Initial(d) }
func (s *ICC) Alternate() Space                            { return s.alt }
func (s *ICC) RGB(c []float64) (float64, float64, float64) { return s.alt.RGB(c) }

type Indexed struct {
	Base   Space
	Hival  int
	Lookup []byte
	rgb    []uint8
}

func (*Indexed) N() int              { return 1 }
func (*Indexed) Family() string      { return "Indexed" }
func (*Indexed) Initial(d []float64) { d[0] = 0 }
func (s *Indexed) Range(int) (float64, float64) {
	return 0, float64(s.Hival)
}
func (s *Indexed) RGB(c []float64) (float64, float64, float64) {
	i := int(math.Round(at(c, 0)))
	if i < 0 {
		i = 0
	}
	if i > s.Hival {
		i = s.Hival
	}
	return float64(s.rgb[3*i]) / 255, float64(s.rgb[3*i+1]) / 255, float64(s.rgb[3*i+2]) / 255
}

func (s *Indexed) Palette() []uint8 { return s.rgb }

func (s *Indexed) build() {
	n := s.Base.N()
	s.rgb = make([]uint8, 3*(s.Hival+1))
	comp := make([]float64, n)
	for i := 0; i <= s.Hival; i++ {
		for k := 0; k < n; k++ {
			v := 0.0
			if j := i*n + k; j < len(s.Lookup) {
				v = float64(s.Lookup[j]) / 255
			}
			lo, hi := Range(s.Base, k)
			comp[k] = lo + v*(hi-lo)
		}
		r, g, b := s.Base.RGB(comp)
		s.rgb[3*i] = to8(r)
		s.rgb[3*i+1] = to8(g)
		s.rgb[3*i+2] = to8(b)
	}
}

func to8(v float64) uint8 {
	return uint8(clamp01(v)*255 + 0.5)
}

type Separation struct {
	Names []string
	Alt   Space
	Fn    function.Func
	None  bool
	cache map[float64][3]float64
}

func (s *Separation) N() int { return len(s.Names) }
func (s *Separation) Family() string {
	if len(s.Names) == 1 && s.Fn != nil {
		return "Separation"
	}
	return "DeviceN"
}
func (s *Separation) Initial(d []float64) {
	for i := range s.Names {
		d[i] = 1
	}
}
func (s *Separation) RGB(c []float64) (float64, float64, float64) {
	if s.None {
		return 1, 1, 1
	}
	if s.Fn == nil {
		return s.Alt.RGB(c)
	}
	var in [32]float64
	n := len(s.Names)
	if n > 32 {
		n = 32
	}
	for i := 0; i < n; i++ {
		in[i] = clamp01(at(c, i))
	}
	var out [32]float64
	m := s.Alt.N()
	if m > 32 {
		m = 32
	}
	s.Fn.Eval(in[:n], out[:m])
	return s.Alt.RGB(out[:m])
}

func (s *Separation) IsNone() bool { return s.None }

type Pattern struct {
	Base Space
}

func (*Pattern) N() int                                    { return 1 }
func (*Pattern) Family() string                            { return "Pattern" }
func (*Pattern) Initial(d []float64)                       {}
func (*Pattern) RGB([]float64) (float64, float64, float64) { return 0, 0, 0 }

func byName(n cos.Name) Space {
	switch n {
	case "DeviceGray", "G", "CalGray":
		return DeviceGray
	case "DeviceRGB", "RGB", "CalRGB":
		return DeviceRGB
	case "DeviceCMYK", "CMYK":
		return DeviceCMYK
	case "Pattern":
		return &Pattern{}
	}
	return nil
}

func Load(d *cos.Doc, o cos.Object) (Space, error) {
	return load(d, o, 0)
}

func load(d *cos.Doc, o cos.Object, depth int) (Space, error) {
	if depth > 8 {
		return nil, errors.New("color: nesting too deep")
	}
	o = d.Resolve(o)
	switch v := o.(type) {
	case cos.Name:
		if s := byName(v); s != nil {
			return s, nil
		}
		return nil, errors.New("color: unknown space " + string(v))
	case cos.Array:
		if len(v) == 0 {
			return nil, errors.New("color: empty array")
		}
		fam, _ := d.Resolve(v[0]).(cos.Name)
		arg := func(i int) cos.Object {
			if i < len(v) {
				return d.Resolve(v[i])
			}
			return nil
		}
		switch fam {
		case "DeviceGray", "G", "DeviceRGB", "RGB", "DeviceCMYK", "CMYK":
			return byName(fam), nil
		case "CalGray":
			dict, _ := arg(1).(cos.Dict)
			s := &CalGray{gamma: 1}
			s.wp = wp(d, dict)
			if g, ok := cos.AsFloat(d.Resolve(dict["Gamma"])); ok && g > 0 {
				s.gamma = g
			}
			return s, nil
		case "CalRGB":
			dict, _ := arg(1).(cos.Dict)
			s := &CalRGB{gamma: [3]float64{1, 1, 1}, m: [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}}
			s.wp = wp(d, dict)
			if g := nums(d, dict["Gamma"]); len(g) == 3 {
				copy(s.gamma[:], g)
			}
			if m := nums(d, dict["Matrix"]); len(m) == 9 {
				copy(s.m[:], m)
			}
			return s, nil
		case "Lab":
			dict, _ := arg(1).(cos.Dict)
			s := &Lab{rng: [4]float64{-100, 100, -100, 100}}
			s.wp = wp(d, dict)
			if r := nums(d, dict["Range"]); len(r) == 4 {
				copy(s.rng[:], r)
			}
			return s, nil
		case "ICCBased":
			st, ok := arg(1).(*cos.Stream)
			if !ok {
				return DeviceRGB, nil
			}
			n, _ := cos.AsInt(d.Resolve(st.Dict["N"]))
			var alt Space
			if a := st.Dict["Alternate"]; a != nil {
				if as, err := load(d, a, depth+1); err == nil && as.N() == n {
					alt = as
				}
			}
			if alt == nil {
				switch n {
				case 1:
					alt = DeviceGray
				case 4:
					alt = DeviceCMYK
				default:
					n = 3
					alt = DeviceRGB
				}
			}
			if _, isLab := alt.(*Lab); !isLab {
				switch n {
				case 1:
					alt = DeviceGray
				case 3:
					alt = DeviceRGB
				case 4:
					alt = DeviceCMYK
				}
			}
			return &ICC{n: n, alt: alt}, nil
		case "Indexed", "I":
			base, err := load(d, arg(1), depth+1)
			if err != nil {
				return nil, err
			}
			hival, _ := cos.AsInt(arg(2))
			if hival < 0 {
				hival = 0
			}
			if hival > 255 {
				hival = 255
			}
			var lookup []byte
			switch l := arg(3).(type) {
			case cos.String:
				lookup = []byte(l)
			case *cos.Stream:
				lookup, _ = d.StreamData(l)
			}
			s := &Indexed{Base: base, Hival: hival, Lookup: lookup}
			s.build()
			return s, nil
		case "Separation", "DeviceN":
			var names []string
			if fam == "Separation" {
				n, _ := arg(1).(cos.Name)
				names = []string{string(n)}
			} else {
				arr, _ := arg(1).(cos.Array)
				for _, x := range arr {
					n, _ := d.Resolve(x).(cos.Name)
					names = append(names, string(n))
				}
			}
			if len(names) == 0 {
				return nil, errors.New("color: no colorants")
			}
			alt, err := load(d, arg(2), depth+1)
			if err != nil {
				alt = DeviceGray
			}
			s := &Separation{Names: names, Alt: alt}
			allNone := true
			for _, n := range names {
				if n != "None" {
					allNone = false
				}
			}
			s.None = allNone
			if f, err := function.LoadArray(d, arg(3)); err == nil {
				s.Fn = f
			} else if fam == "Separation" && names[0] == "All" {
				s.Fn = nil
			}
			if s.Fn == nil && alt.N() != len(names) {
				s.Alt = DeviceGray
				if len(names) > 1 {
					s.Alt = nInvert{len(names)}
				} else {
					s.Alt = invGray{}
				}
			}
			return s, nil
		case "Pattern":
			if len(v) > 1 {
				base, err := load(d, arg(1), depth+1)
				if err == nil {
					return &Pattern{Base: base}, nil
				}
			}
			return &Pattern{}, nil
		}
		return nil, errors.New("color: unknown family " + string(fam))
	}
	return nil, errors.New("color: bad color space")
}

type invGray struct{}

func (invGray) N() int              { return 1 }
func (invGray) Family() string      { return "DeviceGray" }
func (invGray) Initial(d []float64) { d[0] = 1 }
func (invGray) RGB(c []float64) (float64, float64, float64) {
	g := 1 - clamp01(at(c, 0))
	return g, g, g
}

type nInvert struct{ n int }

func (s nInvert) N() int       { return s.n }
func (nInvert) Family() string { return "DeviceGray" }
func (s nInvert) Initial(d []float64) {
	for i := 0; i < s.n; i++ {
		d[i] = 0
	}
}
func (s nInvert) RGB(c []float64) (float64, float64, float64) {
	m := 0.0
	for i := 0; i < s.n; i++ {
		m = math.Max(m, clamp01(at(c, i)))
	}
	return 1 - m, 1 - m, 1 - m
}

func nums(d *cos.Doc, o cos.Object) []float64 {
	a, _ := d.Resolve(o).(cos.Array)
	var out []float64
	for _, x := range a {
		f, _ := cos.AsFloat(d.Resolve(x))
		out = append(out, f)
	}
	return out
}

func wp(d *cos.Doc, dict cos.Dict) [3]float64 {
	w := nums(d, dict["WhitePoint"])
	if len(w) == 3 && w[1] > 0 {
		return [3]float64{w[0], w[1], w[2]}
	}
	return [3]float64{0.9505, 1, 1.089}
}
