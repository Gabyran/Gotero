package cos

import (
	"fmt"
	"math"
	"sort"
	"strconv"
)

type Object any

type Null struct{}

type Bool bool

type Int int64

type Real float64

type Name string

type String string

type Array []Object

type Dict map[Name]Object

type Ref struct {
	Num uint32
	Gen uint16
}

func (r Ref) String() string { return fmt.Sprintf("%d %d R", r.Num, r.Gen) }

type Stream struct {
	Dict   Dict
	Ref    Ref
	offset int64
	length int64
	data   []byte
	plain  bool
}

func NewStream(d Dict, data []byte) *Stream {
	return &Stream{Dict: d, data: data, plain: true, length: int64(len(data))}
}

func (s *Stream) RawLength() int64 { return s.length }

func (d Dict) Get(k Name) Object { return d[k] }

func (d Dict) Keys() []Name {
	ks := make([]Name, 0, len(d))
	for k := range d {
		ks = append(ks, k)
	}
	sort.Slice(ks, func(i, j int) bool { return ks[i] < ks[j] })
	return ks
}

func (d Dict) Clone() Dict {
	out := make(Dict, len(d))
	for k, v := range d {
		out[k] = v
	}
	return out
}

func AsInt(o Object) (int, bool) {
	switch v := o.(type) {
	case Int:
		return int(v), true
	case Real:
		if math.IsNaN(float64(v)) {
			return 0, false
		}
		return int(math.Round(float64(v))), true
	}
	return 0, false
}

func AsFloat(o Object) (float64, bool) {
	switch v := o.(type) {
	case Int:
		return float64(v), true
	case Real:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

func AsName(o Object) (Name, bool) {
	n, ok := o.(Name)
	return n, ok
}

func AsString(o Object) (string, bool) {
	s, ok := o.(String)
	return string(s), ok
}

func AsBool(o Object) (bool, bool) {
	b, ok := o.(Bool)
	return bool(b), ok
}

func AsArray(o Object) (Array, bool) {
	a, ok := o.(Array)
	return a, ok
}

func AsDict(o Object) (Dict, bool) {
	switch v := o.(type) {
	case Dict:
		return v, true
	case *Stream:
		return v.Dict, true
	}
	return nil, false
}

func AsStream(o Object) (*Stream, bool) {
	s, ok := o.(*Stream)
	return s, ok
}

func IsNull(o Object) bool {
	if o == nil {
		return true
	}
	_, ok := o.(Null)
	return ok
}

func FormatReal(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	s := strconv.FormatFloat(f, 'f', 6, 64)
	for len(s) > 0 && s[len(s)-1] == '0' {
		s = s[:len(s)-1]
	}
	if len(s) > 0 && s[len(s)-1] == '.' {
		s = s[:len(s)-1]
	}
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}
