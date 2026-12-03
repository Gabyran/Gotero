package cff

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"gotero/internal/pdf/geom"
)

type fdSpec struct {
	matrix     []float64
	subrs      [][]byte
	defW, nomW float64
	noPrivate  bool
}

type spec struct {
	name       string
	strings    []string
	gsubrs     [][]byte
	glyphs     [][]byte
	subrs      [][]byte
	defW, nomW float64
	matrix     []float64
	bbox       []float64
	csType     int
	charset    []byte
	charsetID  int
	encoding   []byte
	encodingID int
	ros        []int
	fds        []fdSpec
	fdSelect   []byte
	offSize    int
}

func encIndex(items [][]byte, offSize int) []byte {
	if len(items) == 0 {
		return []byte{0, 0}
	}
	total := 1
	for _, it := range items {
		total += len(it)
	}
	if offSize == 0 {
		switch {
		case total < 1<<8:
			offSize = 1
		case total < 1<<16:
			offSize = 2
		case total < 1<<24:
			offSize = 3
		default:
			offSize = 4
		}
	}
	out := []byte{byte(len(items) >> 8), byte(len(items)), byte(offSize)}
	put := func(v int) {
		for k := offSize - 1; k >= 0; k-- {
			out = append(out, byte(v>>(8*k)))
		}
	}
	off := 1
	put(off)
	for _, it := range items {
		off += len(it)
		put(off)
	}
	for _, it := range items {
		out = append(out, it...)
	}
	return out
}

func dictInt(v int) []byte {
	switch {
	case v >= -107 && v <= 107:
		return []byte{byte(v + 139)}
	case v >= 108 && v <= 1131:
		v -= 108
		return []byte{byte(v>>8 + 247), byte(v)}
	case v >= -1131 && v <= -108:
		v = -v - 108
		return []byte{byte(v>>8 + 251), byte(v)}
	case v >= -32768 && v <= 32767:
		return []byte{28, byte(v >> 8), byte(v)}
	}
	return dictInt32(v)
}

func dictInt32(v int) []byte {
	return []byte{29, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

func dictReal(v float64) []byte {
	s := strings.ToUpper(strconv.FormatFloat(v, 'g', -1, 64))
	var nibs []byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
			nibs = append(nibs, c-'0')
		case c == '.':
			nibs = append(nibs, 0xa)
		case c == '-':
			nibs = append(nibs, 0xe)
		case c == 'E':
			if i+1 < len(s) && s[i+1] == '-' {
				nibs = append(nibs, 0xc)
				i++
			} else {
				if i+1 < len(s) && s[i+1] == '+' {
					i++
				}
				nibs = append(nibs, 0xb)
			}
		}
	}
	nibs = append(nibs, 0xf)
	if len(nibs)%2 == 1 {
		nibs = append(nibs, 0xf)
	}
	out := []byte{30}
	for i := 0; i < len(nibs); i += 2 {
		out = append(out, nibs[i]<<4|nibs[i+1])
	}
	return out
}

func dictNum(v float64) []byte {
	if v == math.Trunc(v) && math.Abs(v) < 1<<30 {
		return dictInt(int(v))
	}
	return dictReal(v)
}

func dictOp(op int) []byte {
	if op >= 1200 {
		return []byte{12, byte(op - 1200)}
	}
	return []byte{byte(op)}
}

type dictBuf []byte

func (d *dictBuf) nums(op int, vs ...float64) {
	for _, v := range vs {
		*d = append(*d, dictNum(v)...)
	}
	*d = append(*d, dictOp(op)...)
}

func (d *dictBuf) offs(op int, vs ...int) {
	for _, v := range vs {
		*d = append(*d, dictInt32(v)...)
	}
	*d = append(*d, dictOp(op)...)
}

func privateDict(defW, nomW float64, subrs [][]byte, offSize int) []byte {
	var d dictBuf
	if defW != 0 {
		d.nums(20, defW)
	}
	if nomW != 0 {
		d.nums(21, nomW)
	}
	if len(subrs) == 0 {
		return d
	}
	d.offs(19, len(d)+6)
	return append(d, encIndex(subrs, offSize)...)
}

func (s *spec) topDict(pos map[string]int, privSize int) []byte {
	var d dictBuf
	if s.bbox != nil {
		d.nums(5, s.bbox...)
	}
	if s.ros != nil {
		d.nums(1230, float64(s.ros[0]), float64(s.ros[1]), float64(s.ros[2]))
	}
	if s.csType != 0 {
		d.nums(1206, float64(s.csType))
	}
	if s.matrix != nil {
		for _, v := range s.matrix {
			d = append(d, dictReal(v)...)
		}
		d = append(d, 12, 7)
	}
	if s.charset != nil {
		d.offs(15, pos["charset"])
	} else if s.charsetID != 0 {
		d.nums(15, float64(s.charsetID))
	}
	if s.encoding != nil {
		d.offs(16, pos["encoding"])
	} else if s.encodingID != 0 {
		d.nums(16, float64(s.encodingID))
	}
	d.offs(17, pos["charstrings"])
	if s.fds != nil {
		d.offs(1236, pos["fdarray"])
		if s.fdSelect != nil {
			d.offs(1237, pos["fdselect"])
		}
	} else {
		d.offs(18, privSize, pos["private"])
	}
	return d
}

func (s *spec) build() []byte {
	offSize := s.offSize
	name := s.name
	if name == "" {
		name = "Test"
	}
	strs := make([][]byte, len(s.strings))
	for i, v := range s.strings {
		strs[i] = []byte(v)
	}
	priv := privateDict(s.defW, s.nomW, s.subrs, offSize)
	privSize := len(priv)
	if len(s.subrs) > 0 {
		privSize = len(priv) - len(encIndex(s.subrs, offSize))
	}
	pos := map[string]int{"charset": 0, "encoding": 0, "charstrings": 0, "private": 0, "fdarray": 0, "fdselect": 0}
	head := func() []byte {
		out := []byte{1, 0, 4, 4}
		out = append(out, encIndex([][]byte{[]byte(name)}, offSize)...)
		out = append(out, encIndex([][]byte{s.topDict(pos, privSize)}, offSize)...)
		out = append(out, encIndex(strs, offSize)...)
		out = append(out, encIndex(s.gsubrs, offSize)...)
		return out
	}
	out := head()
	body := func(start int) []byte {
		var b []byte
		at := func() int { return start + len(b) }
		if s.charset != nil {
			pos["charset"] = at()
			b = append(b, s.charset...)
		}
		if s.encoding != nil {
			pos["encoding"] = at()
			b = append(b, s.encoding...)
		}
		pos["charstrings"] = at()
		b = append(b, encIndex(s.glyphs, offSize)...)
		if s.fds == nil {
			pos["private"] = at()
			b = append(b, priv...)
			return b
		}
		if s.fdSelect != nil {
			pos["fdselect"] = at()
			b = append(b, s.fdSelect...)
		}
		privs := make([][]byte, len(s.fds))
		sizes := make([]int, len(s.fds))
		for i, fd := range s.fds {
			privs[i] = privateDict(fd.defW, fd.nomW, fd.subrs, offSize)
			sizes[i] = len(privs[i])
			if len(fd.subrs) > 0 {
				sizes[i] -= len(encIndex(fd.subrs, offSize))
			}
		}
		fdDicts := func(offs []int) [][]byte {
			out := make([][]byte, len(s.fds))
			for i, fd := range s.fds {
				var d dictBuf
				if fd.matrix != nil {
					for _, v := range fd.matrix {
						d = append(d, dictReal(v)...)
					}
					d = append(d, 12, 7)
				}
				if !fd.noPrivate {
					d.offs(18, sizes[i], offs[i])
				}
				out[i] = d
			}
			return out
		}
		pos["fdarray"] = at()
		arr := encIndex(fdDicts(make([]int, len(s.fds))), offSize)
		offs := make([]int, len(s.fds))
		p := at() + len(arr)
		for i := range privs {
			offs[i] = p
			p += len(privs[i])
		}
		b = append(b, encIndex(fdDicts(offs), offSize)...)
		for _, pv := range privs {
			b = append(b, pv...)
		}
		return b
	}
	body(len(out))
	out = head()
	return append(out, body(len(out))...)
}

func mustParse(t testing.TB, s *spec) *Font {
	t.Helper()
	f, err := Parse(s.build())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return f
}

var t2ops = map[string]int{
	"hstem": 1, "vstem": 3, "vmoveto": 4, "rlineto": 5, "hlineto": 6, "vlineto": 7, "rrcurveto": 8,
	"callsubr": 10, "return": 11, "endchar": 14, "hstemhm": 18, "hintmask": 19, "cntrmask": 20,
	"rmoveto": 21, "hmoveto": 22, "vstemhm": 23, "rcurveline": 24, "rlinecurve": 25, "vvcurveto": 26,
	"hhcurveto": 27, "callgsubr": 29, "vhcurveto": 30, "hvcurveto": 31,
	"dotsection": 1200, "and": 1203, "or": 1204, "not": 1205, "abs": 1209, "add": 1210, "sub": 1211,
	"div": 1212, "neg": 1214, "eq": 1215, "drop": 1218, "put": 1220, "get": 1221, "ifelse": 1222,
	"random": 1223, "mul": 1224, "sqrt": 1226, "dup": 1227, "exch": 1228, "index": 1229, "roll": 1230,
	"hflex": 1234, "flex": 1235, "hflex1": 1236, "flex1": 1237,
}

var t1ops = map[string]int{
	"hstem": 1, "vstem": 3, "vmoveto": 4, "rlineto": 5, "hlineto": 6, "vlineto": 7, "rrcurveto": 8,
	"closepath": 9, "callsubr": 10, "return": 11, "hsbw": 13, "endchar": 14, "rmoveto": 21,
	"hmoveto": 22, "vhcurveto": 30, "hvcurveto": 31, "dotsection": 1200, "vstem3": 1201,
	"hstem3": 1202, "seac": 1206, "sbw": 1207, "div": 1212, "callothersubr": 1216, "pop": 1217,
	"setcurrentpoint": 1233,
}

func csInt(v int, type1 bool) []byte {
	switch {
	case v >= -107 && v <= 107:
		return []byte{byte(v + 139)}
	case v >= 108 && v <= 1131:
		v -= 108
		return []byte{byte(v>>8 + 247), byte(v)}
	case v >= -1131 && v <= -108:
		v = -v - 108
		return []byte{byte(v>>8 + 251), byte(v)}
	case !type1 && v >= -32768 && v <= 32767:
		return []byte{28, byte(v >> 8), byte(v)}
	}
	return []byte{255, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

func csFixed(v float64) []byte {
	n := int32(math.Round(v * 65536))
	return []byte{255, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
}

func asmWith(ops map[string]int, type1 bool, src string) []byte {
	var out []byte
	for _, tok := range strings.Fields(src) {
		switch {
		case strings.HasPrefix(tok, "0x"):
			v, err := strconv.ParseUint(tok[2:], 16, 8)
			if err != nil {
				panic(tok)
			}
			out = append(out, byte(v))
		case strings.HasPrefix(tok, "s:"):
			v, _ := strconv.Atoi(tok[2:])
			out = append(out, 28, byte(v>>8), byte(v))
		case strings.HasPrefix(tok, "i:"):
			v, _ := strconv.Atoi(tok[2:])
			out = append(out, 255, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
		default:
			if op, ok := ops[tok]; ok {
				out = append(out, dictOp(op)...)
				continue
			}
			if v, err := strconv.Atoi(tok); err == nil {
				out = append(out, csInt(v, type1)...)
				continue
			}
			v, err := strconv.ParseFloat(tok, 64)
			if err != nil {
				panic("bad token " + tok)
			}
			out = append(out, csFixed(v)...)
		}
	}
	return out
}

func t2(src string) []byte { return asmWith(t2ops, false, src) }
func t1(src string) []byte { return asmWith(t1ops, true, src) }

func pathString(p *geom.Path) string {
	var sb strings.Builder
	p.Walk(func(op geom.Op, pts []geom.Point) {
		if sb.Len() > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString([...]string{"M", "L", "Q", "C", "Z"}[op])
		for _, q := range pts {
			fmt.Fprintf(&sb, " %s %s", num(q.X), num(q.Y))
		}
	})
	return sb.String()
}

func num(v float64) string {
	v = math.Round(v*1e6) / 1e6
	if v == 0 {
		v = 0
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func sid(name string) int {
	for i, s := range stdStrings {
		if s == name {
			return i
		}
	}
	panic("no sid " + name)
}

func charset0(sids ...int) []byte {
	out := []byte{0}
	for _, s := range sids {
		out = append(out, byte(s>>8), byte(s))
	}
	return out
}
