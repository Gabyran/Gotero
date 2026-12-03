package cos

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	"errors"
	"math"
	"sort"
	"strconv"
)

var ErrTooManyObjects = errors.New("cos: too many objects")

const maxWriteDepth = 256

type Update struct {
	doc       *Doc
	next      uint32
	objs      map[uint32]pending
	redirects map[uint32]Ref
}

type pending struct {
	gen uint16
	obj Object
}

func (d *Doc) NewUpdate() *Update {
	return &Update{doc: d, next: d.MaxObjectNumber() + 1, objs: map[uint32]pending{}, redirects: map[uint32]Ref{}}
}

func (u *Update) Doc() *Doc { return u.doc }

func (u *Update) Alloc() Ref {
	r := Ref{Num: u.next}
	u.next++
	u.objs[r.Num] = pending{obj: Null{}}
	return r
}

func (u *Update) Set(r Ref, o Object) {
	if r.Num == 0 || r.Num >= maxObjects {
		return
	}
	if o == nil {
		o = Null{}
	}
	u.objs[r.Num] = pending{gen: r.Gen, obj: o}
	if r.Num >= u.next {
		u.next = r.Num + 1
	}
}

func (u *Update) Redirect(from, to Ref) {
	if from.Num == 0 || from.Num == to.Num {
		return
	}
	u.redirects[from.Num] = to
}

func (u *Update) Changed() bool { return len(u.objs) > 0 || len(u.redirects) > 0 }

func (u *Update) Get(r Ref) Object {
	if p, ok := u.objs[r.Num]; ok {
		return p.obj
	}
	o, err := u.doc.Get(r)
	if err != nil || o == nil {
		return Null{}
	}
	return o
}

func (u *Update) Resolve(o Object) Object {
	for i := 0; i < 16; i++ {
		r, ok := o.(Ref)
		if !ok {
			return o
		}
		o = u.Get(r)
	}
	return Null{}
}

func (u *Update) Bytes(ctx context.Context) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	d := u.doc
	if d.repaired || len(u.redirects) > 0 {
		return u.Rewrite(ctx)
	}
	if len(u.objs) == 0 {
		return u.copyOriginal(ctx, nil)
	}
	return u.incremental(ctx)
}

func (d *Doc) Rewrite(ctx context.Context) ([]byte, error) {
	return d.NewUpdate().Rewrite(ctx)
}

func (u *Update) copyOriginal(ctx context.Context, dst []byte) ([]byte, error) {
	d := u.doc
	if d.r == nil || d.size <= 0 {
		return dst, nil
	}
	const chunk = 1 << 20
	if cap(dst)-len(dst) < int(d.size) {
		nb := make([]byte, len(dst), len(dst)+int(d.size)+4096)
		copy(nb, dst)
		dst = nb
	}
	for off := int64(0); off < d.size; off += chunk {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := int64(chunk)
		if off+n > d.size {
			n = d.size - off
		}
		start := len(dst)
		dst = dst[:start+int(n)]
		m, err := d.r.ReadAt(dst[start:], off)
		if m < int(n) {
			if err == nil {
				err = errors.New("cos: short read")
			}
			return nil, err
		}
	}
	return dst, nil
}

func (u *Update) sortedNums() []uint32 {
	nums := make([]uint32, 0, len(u.objs))
	for n := range u.objs {
		nums = append(nums, n)
	}
	sort.Slice(nums, func(i, j int) bool { return nums[i] < nums[j] })
	return nums
}

type xrefRec struct {
	num uint32
	gen uint16
	off int64
}

func (u *Update) incremental(ctx context.Context) ([]byte, error) {
	d := u.doc
	out, err := u.copyOriginal(ctx, nil)
	if err != nil {
		return nil, err
	}
	if n := len(out); n > 0 && out[n-1] != '\n' && out[n-1] != '\r' {
		out = append(out, '\n')
	}
	w := &serializer{buf: out, doc: d, c: d.crypt}
	nums := u.sortedNums()
	recs := make([]xrefRec, 0, len(nums)+1)
	for i, n := range nums {
		if i&63 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		p := u.objs[n]
		ref := Ref{Num: n, Gen: p.gen}
		recs = append(recs, xrefRec{n, p.gen, int64(len(w.buf))})
		if err := w.indirect(ref, p.obj, ref == d.encRef && d.encRef.Num != 0); err != nil {
			return nil, err
		}
	}
	tr := u.incrementalTrailer()
	if d.usesXRS {
		xnum := u.next
		off := int64(len(w.buf))
		recs = append(recs, xrefRec{xnum, 0, off})
		tr["Type"] = Name("XRef")
		tr["Size"] = Int(xnum + 1)
		data, wdt, index := xrefStreamData(recs)
		tr["W"] = Array{Int(1), Int(wdt), Int(2)}
		tr["Index"] = index
		z, err := w.deflate(data)
		if err != nil {
			return nil, err
		}
		tr["Filter"] = Name("FlateDecode")
		tr["Length"] = Int(len(z))
		w.buf = strconv.AppendUint(w.buf, uint64(xnum), 10)
		w.buf = append(w.buf, " 0 obj\n"...)
		w.c = nil
		w.value(tr, 0)
		w.buf = append(w.buf, "\nstream\n"...)
		w.buf = append(w.buf, z...)
		w.buf = append(w.buf, "\nendstream\nendobj\n"...)
		w.buf = appendStartXRef(w.buf, off)
		return w.buf, nil
	}
	size := u.next
	if s := d.MaxObjectNumber() + 1; s > size {
		size = s
	}
	tr["Size"] = Int(size)
	off := int64(len(w.buf))
	w.buf = append(w.buf, "xref\n"...)
	for i := 0; i < len(recs); {
		j := i + 1
		for j < len(recs) && recs[j].num == recs[j-1].num+1 {
			j++
		}
		w.buf = strconv.AppendUint(w.buf, uint64(recs[i].num), 10)
		w.buf = append(w.buf, ' ')
		w.buf = strconv.AppendInt(w.buf, int64(j-i), 10)
		w.buf = append(w.buf, '\n')
		for _, r := range recs[i:j] {
			w.buf = appendXRefEntry(w.buf, r.off, r.gen, 'n')
		}
		i = j
	}
	w.buf = append(w.buf, "trailer\n"...)
	w.c = nil
	w.value(tr, 0)
	w.buf = append(w.buf, '\n')
	w.buf = appendStartXRef(w.buf, off)
	return w.buf, nil
}

func (u *Update) incrementalTrailer() Dict {
	d := u.doc
	tr := Dict{}
	for _, k := range []Name{"Root", "Info", "ID", "Encrypt"} {
		v, ok := d.trailer[k]
		if !ok || IsNull(v) {
			continue
		}
		if k == "ID" {
			if _, isRef := v.(Ref); isRef {
				v = d.resolveRaw(v, 0)
			}
			if _, ok := v.(Array); !ok {
				continue
			}
		}
		tr[k] = v
	}
	tr["Prev"] = Int(d.startXRf)
	return tr
}

func xrefStreamData(recs []xrefRec) ([]byte, int, Array) {
	var max int64
	for _, r := range recs {
		if r.off > max {
			max = r.off
		}
	}
	wdt := 1
	for wdt < 8 && max >= int64(1)<<(8*wdt) {
		wdt++
	}
	sorted := append([]xrefRec(nil), recs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].num < sorted[j].num })
	data := make([]byte, 0, len(sorted)*(3+wdt))
	var index Array
	for i := 0; i < len(sorted); {
		j := i + 1
		for j < len(sorted) && sorted[j].num == sorted[j-1].num+1 {
			j++
		}
		index = append(index, Int(sorted[i].num), Int(j-i))
		for _, r := range sorted[i:j] {
			data = append(data, 1)
			for k := wdt - 1; k >= 0; k-- {
				data = append(data, byte(r.off>>(8*k)))
			}
			data = append(data, byte(r.gen>>8), byte(r.gen))
		}
		i = j
	}
	return data, wdt, index
}

func appendXRefEntry(b []byte, off int64, gen uint16, typ byte) []byte {
	s := strconv.FormatInt(off, 10)
	for i := len(s); i < 10; i++ {
		b = append(b, '0')
	}
	b = append(b, s...)
	b = append(b, ' ')
	g := strconv.FormatUint(uint64(gen), 10)
	for i := len(g); i < 5; i++ {
		b = append(b, '0')
	}
	b = append(b, g...)
	b = append(b, ' ', typ, ' ', '\n')
	return b
}

func appendStartXRef(b []byte, off int64) []byte {
	b = append(b, "startxref\n"...)
	b = strconv.AppendInt(b, off, 10)
	return append(b, "\n%%EOF\n"...)
}

func (u *Update) Rewrite(ctx context.Context) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	d := u.doc
	get := func(num uint32) Object {
		if p, ok := u.objs[num]; ok {
			return p.obj
		}
		o, err := d.Get(Ref{Num: num})
		if err != nil || o == nil {
			return Null{}
		}
		return o
	}
	redirect := func(r Ref) Ref {
		for i := 0; i < 8; i++ {
			t, ok := u.redirects[r.Num]
			if !ok {
				break
			}
			r = t
		}
		return r
	}
	remap := map[uint32]uint32{}
	var order []uint32
	var queue []uint32
	extra := map[uint32]Object{}
	var tooMany bool
	visitRef := func(r Ref) {
		r = redirect(r)
		if _, ok := remap[r.Num]; ok || r.Num == 0 {
			return
		}
		if len(order) >= maxObjects {
			tooMany = true
			return
		}
		o := get(r.Num)
		if IsNull(o) {
			remap[r.Num] = 0
			return
		}
		order = append(order, r.Num)
		remap[r.Num] = uint32(len(order))
		queue = append(queue, r.Num)
	}
	var walk func(o Object, depth int)
	walk = func(o Object, depth int) {
		if depth > maxWriteDepth {
			return
		}
		switch v := o.(type) {
		case Ref:
			visitRef(v)
		case Array:
			for _, e := range v {
				walk(e, depth+1)
			}
		case Dict:
			for _, e := range v {
				walk(e, depth+1)
			}
		case *Stream:
			if depth > 0 {
				if v.Ref.Num != 0 {
					visitRef(v.Ref)
				}
				return
			}
			walk(v.Dict, depth+1)
		}
	}
	tr := Dict{}
	for _, k := range []Name{"Root", "Info"} {
		v := d.trailer[k]
		switch x := v.(type) {
		case Ref:
			visitRef(x)
			tr[k] = x
		case Dict:
			if len(order) >= maxObjects {
				continue
			}
			num := uint32(maxObjects) + uint32(len(extra))
			extra[num] = x
			order = append(order, num)
			remap[num] = uint32(len(order))
			queue = append(queue, num)
			tr[k] = Ref{Num: num}
		}
	}
	getAny := func(num uint32) Object {
		if o, ok := extra[num]; ok {
			return o
		}
		return get(num)
	}
	for steps := 0; len(queue) > 0; steps++ {
		if steps&255 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		num := queue[0]
		queue = queue[1:]
		walk(getAny(num), 0)
		if tooMany {
			return nil, ErrTooManyObjects
		}
	}
	w := &serializer{doc: d, remap: remap, redirect: redirect, decrypted: d.crypt != nil}
	ver := d.header
	if len(ver) < 3 || ver[1] != '.' {
		ver = "1.7"
	}
	w.buf = append(w.buf, "%PDF-"...)
	w.buf = append(w.buf, ver...)
	w.buf = append(w.buf, "\n%\xe2\xe3\xcf\xd3\n"...)
	offs := make([]int64, len(order))
	for i, num := range order {
		if i&63 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		offs[i] = int64(len(w.buf))
		if err := w.indirect(Ref{Num: uint32(i + 1)}, getAny(num), false); err != nil {
			return nil, err
		}
	}
	xoff := int64(len(w.buf))
	w.buf = append(w.buf, "xref\n0 "...)
	w.buf = strconv.AppendInt(w.buf, int64(len(order)+1), 10)
	w.buf = append(w.buf, '\n')
	w.buf = appendXRefEntry(w.buf, 0, 65535, 'f')
	for _, off := range offs {
		w.buf = appendXRefEntry(w.buf, off, 0, 'n')
	}
	trailer := Dict{"Size": Int(len(order) + 1)}
	for k, v := range tr {
		r := v.(Ref)
		if _, isExtra := extra[r.Num]; !isExtra {
			r = redirect(r)
		}
		if n := remap[r.Num]; n != 0 {
			trailer[k] = Ref{Num: n}
		}
	}
	if _, ok := trailer["Root"]; !ok {
		return nil, errors.New("cos: no document catalog")
	}
	if id, ok := d.resolveRaw(d.trailer["ID"], 0).(Array); ok && len(id) == 2 {
		a, ok1 := d.resolveRaw(id[0], 0).(String)
		b, ok2 := d.resolveRaw(id[1], 0).(String)
		if ok1 && ok2 {
			trailer["ID"] = Array{a, b}
		}
	}
	w.buf = append(w.buf, "trailer\n"...)
	w.remap = nil
	w.value(trailer, 0)
	w.buf = append(w.buf, '\n')
	w.buf = appendStartXRef(w.buf, xoff)
	return w.buf, nil
}

type serializer struct {
	buf       []byte
	doc       *Doc
	c         *crypt
	ref       Ref
	remap     map[uint32]uint32
	redirect  func(Ref) Ref
	decrypted bool
	zbuf      bytes.Buffer
	zw        *zlib.Writer
}

func (w *serializer) deflate(data []byte) ([]byte, error) {
	w.zbuf.Reset()
	if w.zw == nil {
		w.zw = zlib.NewWriter(&w.zbuf)
	} else {
		w.zw.Reset(&w.zbuf)
	}
	if _, err := w.zw.Write(data); err != nil {
		return nil, err
	}
	if err := w.zw.Close(); err != nil {
		return nil, err
	}
	return append([]byte(nil), w.zbuf.Bytes()...), nil
}

func (w *serializer) indirect(ref Ref, o Object, plainObj bool) error {
	saved := w.c
	if plainObj {
		w.c = nil
	}
	defer func() { w.c = saved }()
	w.ref = ref
	w.buf = strconv.AppendUint(w.buf, uint64(ref.Num), 10)
	w.buf = append(w.buf, ' ')
	w.buf = strconv.AppendUint(w.buf, uint64(ref.Gen), 10)
	w.buf = append(w.buf, " obj\n"...)
	if s, ok := o.(*Stream); ok {
		if err := w.stream(s); err != nil {
			return err
		}
	} else {
		w.value(o, 0)
	}
	w.buf = append(w.buf, "\nendobj\n"...)
	return nil
}

func (w *serializer) stream(s *Stream) error {
	d := w.doc
	dict := s.Dict.Clone()
	var data []byte
	if s.plain {
		data = s.data
		if IsNull(dict["Filter"]) {
			delete(dict, "Filter")
			delete(dict, "DecodeParms")
			if len(data) > 0 {
				z, err := w.deflate(data)
				if err != nil {
					return err
				}
				data = z
				dict["Filter"] = Name("FlateDecode")
			}
		}
		if w.c != nil && w.shouldEncrypt(dict) {
			data = w.encrypt(w.c.stm, data)
		}
	} else {
		var err error
		switch {
		case d.crypt == nil:
			data, err = d.rawNoCrypt(s)
		case w.decrypted:
			data, err = d.RawStreamData(s)
			if err == nil {
				stripCryptFilter(dict)
			}
		case s.Ref == w.ref:
			data, err = d.rawNoCrypt(s)
		case d.needsDecrypt(s):
			name := d.cryptFilterName(s)
			data, err = d.RawStreamData(s)
			if err == nil {
				m := w.c.stm
				if name != "" {
					if fm, ok := w.c.filters[name]; ok {
						m = fm
					}
				}
				data = w.encrypt(m, data)
			}
		default:
			data, err = d.rawNoCrypt(s)
		}
		if err != nil {
			return err
		}
	}
	dict["Length"] = Int(len(data))
	w.value(dict, 0)
	w.buf = append(w.buf, "\nstream\n"...)
	w.buf = append(w.buf, data...)
	w.buf = append(w.buf, "\nendstream"...)
	return nil
}

func (w *serializer) shouldEncrypt(dict Dict) bool {
	t, _ := dict["Type"].(Name)
	switch t {
	case "XRef":
		return false
	case "Metadata":
		return w.c.encMeta
	}
	return true
}

func (w *serializer) encrypt(m cryptMethod, data []byte) []byte {
	var iv [16]byte
	if m == cmAESV2 || m == cmAESV3 {
		rand.Read(iv[:])
	}
	return w.c.encryptWith(w.ref, m, data, iv[:])
}

func stripCryptFilter(dict Dict) {
	switch f := dict["Filter"].(type) {
	case Name:
		if f == "Crypt" {
			delete(dict, "Filter")
			delete(dict, "DecodeParms")
		}
	case Array:
		parms, _ := dict["DecodeParms"].(Array)
		var nf, np Array
		for i, x := range f {
			if n, _ := x.(Name); n == "Crypt" {
				continue
			}
			nf = append(nf, x)
			if i < len(parms) {
				np = append(np, parms[i])
			}
		}
		if len(nf) == len(f) {
			return
		}
		if len(nf) == 0 {
			delete(dict, "Filter")
			delete(dict, "DecodeParms")
			return
		}
		dict["Filter"] = nf
		if parms != nil {
			dict["DecodeParms"] = np
		}
	}
}

func (w *serializer) value(o Object, depth int) {
	if depth > maxWriteDepth {
		w.buf = append(w.buf, "null"...)
		return
	}
	switch v := o.(type) {
	case nil, Null:
		w.buf = append(w.buf, "null"...)
	case Bool:
		if v {
			w.buf = append(w.buf, "true"...)
		} else {
			w.buf = append(w.buf, "false"...)
		}
	case Int:
		w.buf = strconv.AppendInt(w.buf, int64(v), 10)
	case Real:
		w.buf = appendReal(w.buf, float64(v))
	case Name:
		w.buf = appendName(w.buf, v)
	case String:
		b := []byte(v)
		if w.c != nil {
			b = w.encrypt(w.c.str, b)
		}
		w.buf = appendString(w.buf, b)
	case Array:
		w.buf = append(w.buf, '[')
		for i, e := range v {
			if i > 0 {
				w.buf = append(w.buf, ' ')
			}
			w.value(e, depth+1)
		}
		w.buf = append(w.buf, ']')
	case Dict:
		w.buf = append(w.buf, "<<"...)
		for i, k := range v.Keys() {
			if i > 0 {
				w.buf = append(w.buf, ' ')
			}
			w.buf = appendName(w.buf, k)
			w.buf = append(w.buf, ' ')
			w.value(v[k], depth+1)
		}
		w.buf = append(w.buf, ">>"...)
	case Ref:
		w.ref1(v)
	case *Stream:
		if v.Ref.Num != 0 {
			w.ref1(v.Ref)
		} else {
			w.buf = append(w.buf, "null"...)
		}
	default:
		w.buf = append(w.buf, "null"...)
	}
}

func (w *serializer) ref1(r Ref) {
	if w.redirect != nil {
		r = w.redirect(r)
	}
	if w.remap != nil {
		n := w.remap[r.Num]
		if n == 0 {
			w.buf = append(w.buf, "null"...)
			return
		}
		r = Ref{Num: n}
	}
	w.buf = strconv.AppendUint(w.buf, uint64(r.Num), 10)
	w.buf = append(w.buf, ' ')
	w.buf = strconv.AppendUint(w.buf, uint64(r.Gen), 10)
	w.buf = append(w.buf, " R"...)
}

func AppendObject(dst []byte, o Object) []byte {
	w := &serializer{buf: dst}
	w.value(o, 0)
	return w.buf
}

func appendReal(b []byte, f float64) []byte {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return append(b, '0')
	}
	return append(b, FormatReal(f)...)
}

const hexDigits = "0123456789ABCDEF"

func appendName(b []byte, n Name) []byte {
	b = append(b, '/')
	for i := 0; i < len(n); i++ {
		c := n[i]
		if c < 0x21 || c > 0x7e || c == '#' || IsDelimiter(c) {
			b = append(b, '#', hexDigits[c>>4], hexDigits[c&15])
			continue
		}
		b = append(b, c)
	}
	return b
}

func appendString(b []byte, s []byte) []byte {
	cost := 0
	for _, c := range s {
		switch {
		case c == '(' || c == ')' || c == '\\' || c == '\n' || c == '\r' || c == '\t' || c == '\b' || c == '\f':
			cost += 2
		case c < 0x20 || c >= 0x7f:
			cost += 4
		default:
			cost++
		}
	}
	if len(s) > 0 && cost >= 2*len(s) {
		b = append(b, '<')
		for _, c := range s {
			b = append(b, hexDigits[c>>4], hexDigits[c&15])
		}
		return append(b, '>')
	}
	b = append(b, '(')
	for _, c := range s {
		switch c {
		case '(', ')', '\\':
			b = append(b, '\\', c)
		case '\n':
			b = append(b, '\\', 'n')
		case '\r':
			b = append(b, '\\', 'r')
		case '\t':
			b = append(b, '\\', 't')
		case '\b':
			b = append(b, '\\', 'b')
		case '\f':
			b = append(b, '\\', 'f')
		default:
			if c < 0x20 || c >= 0x7f {
				b = append(b, '\\', '0'+c>>6, '0'+(c>>3)&7, '0'+c&7)
			} else {
				b = append(b, c)
			}
		}
	}
	return append(b, ')')
}
