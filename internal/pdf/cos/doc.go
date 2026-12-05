package cos

import (
	"bytes"
	"container/list"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

var (
	ErrPassword  = errors.New("cos: incorrect password")
	ErrNotPDF    = errors.New("cos: not a PDF file")
	ErrNotFound  = errors.New("cos: object not found")
	errBadHeader = errors.New("cos: bad object header")
)

type entryType uint8

const (
	entryFree entryType = iota
	entryOffset
	entryCompressed
)

type xrefEntry struct {
	typ entryType
	gen uint16
	idx int32
	off int64
}

type Doc struct {
	r      io.ReaderAt
	size   int64
	closer io.Closer

	xref     []xrefEntry
	trailer  Dict
	usesXRS  bool
	startXRf int64
	repaired bool
	header   string

	crypt     *crypt
	encRef    Ref
	permsUser bool

	mu       sync.Mutex
	cache    map[uint32]*list.Element
	lru      *list.List
	cacheCap int
	objstms  map[uint32]*objStm
	stmLRU   *list.List

	repairOnce sync.Once
	repairTab  []xrefEntry
	repairTrl  Dict
	repairErr  error
}

type cacheItem struct {
	num uint32
	obj Object
}

type objStm struct {
	num  uint32
	data []byte
	offs []int64
	nums []uint32
	elem *list.Element
}

type Options struct {
	Password string
}

func OpenFile(path string, opt Options) (*Doc, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	d, err := Open(f, st.Size(), opt)
	if err != nil {
		f.Close()
		return nil, err
	}
	d.closer = f
	return d, nil
}

func OpenBytes(b []byte, opt Options) (*Doc, error) {
	return Open(bytes.NewReader(b), int64(len(b)), opt)
}

func Open(r io.ReaderAt, size int64, opt Options) (*Doc, error) {
	d := &Doc{
		r:        r,
		size:     size,
		cache:    map[uint32]*list.Element{},
		lru:      list.New(),
		cacheCap: 1024,
		objstms:  map[uint32]*objStm{},
		stmLRU:   list.New(),
	}
	if err := d.readHeader(); err != nil {
		return nil, err
	}
	if err := d.loadXRef(); err != nil || d.trailer["Encrypt"] == nil && !d.rootOK() {
		if err := d.useRepair(); err != nil && d.trailer["Encrypt"] == nil {
			return nil, err
		}
	}
	if enc := d.trailer["Encrypt"]; enc != nil {
		if ref, ok := enc.(Ref); ok {
			d.encRef = ref
		}
		ed, ok := d.resolveRaw(enc, 0).(Dict)
		if !ok {
			return nil, errors.New("cos: bad Encrypt dictionary")
		}
		c, err := newCrypt(ed, d.fileID())
		if err != nil {
			return nil, err
		}
		if !c.authenticate(opt.Password) {
			return nil, ErrPassword
		}
		d.crypt = c
		d.clearCache()
		if !d.rootOK() {
			if err := d.useRepair(); err != nil {
				return nil, err
			}
		}
	}
	return d, nil
}

func (d *Doc) PurgeCache() {
	d.clearCache()
}

func (d *Doc) Close() error {
	d.clearCache()
	if d.closer != nil {
		return d.closer.Close()
	}
	return nil
}

func (d *Doc) Size() int64            { return d.size }
func (d *Doc) ReaderAt() io.ReaderAt  { return d.r }
func (d *Doc) Trailer() Dict          { return d.trailer }
func (d *Doc) Repaired() bool         { return d.repaired }
func (d *Doc) Encrypted() bool        { return d.crypt != nil }
func (d *Doc) Header() string         { return d.header }
func (d *Doc) UsesXRefStream() bool   { return d.usesXRS }
func (d *Doc) StartXRef() int64       { return d.startXRf }
func (d *Doc) EncryptRef() Ref        { return d.encRef }
func (d *Doc) NumObjects() int        { return len(d.xref) }
func (d *Doc) SetCacheCapacity(n int) { d.cacheCap = n }

func (d *Doc) Permissions() int32 {
	if d.crypt == nil {
		return -1
	}
	return d.crypt.p
}

func (d *Doc) fileID() []byte {
	if ids, ok := d.resolveRaw(d.trailer["ID"], 0).(Array); ok && len(ids) > 0 {
		if s, ok := d.resolveRaw(ids[0], 0).(String); ok {
			return []byte(s)
		}
	}
	return nil
}

func (d *Doc) readHeader() error {
	n := int64(1024)
	if n > d.size {
		n = d.size
	}
	buf := make([]byte, n)
	if _, err := d.r.ReadAt(buf, 0); err != nil && err != io.EOF {
		return err
	}
	i := bytes.Index(buf, []byte("%PDF-"))
	if i < 0 {
		if d.size < 32 {
			return ErrNotPDF
		}
		d.header = ""
		return nil
	}
	end := i + 5
	for end < len(buf) && (buf[end] == '.' || (buf[end] >= '0' && buf[end] <= '9')) {
		end++
	}
	d.header = string(buf[i+5 : end])
	return nil
}

func (d *Doc) rootOK() bool {
	_, ok := d.resolveRaw(d.trailer["Root"], 0).(Dict)
	return ok
}

func (d *Doc) readAt(off int64, n int) []byte {
	if off < 0 || off >= d.size {
		return nil
	}
	if off+int64(n) > d.size {
		n = int(d.size - off)
	}
	buf := make([]byte, n)
	m, _ := d.r.ReadAt(buf, off)
	return buf[:m]
}

func (d *Doc) clearCache() {
	d.mu.Lock()
	d.cache = map[uint32]*list.Element{}
	d.lru.Init()
	d.objstms = map[uint32]*objStm{}
	d.stmLRU.Init()
	d.mu.Unlock()
}

func (d *Doc) cached(num uint32) (Object, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if e, ok := d.cache[num]; ok {
		d.lru.MoveToFront(e)
		return e.Value.(*cacheItem).obj, true
	}
	return nil, false
}

func (d *Doc) store(num uint32, o Object) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if e, ok := d.cache[num]; ok {
		e.Value.(*cacheItem).obj = o
		d.lru.MoveToFront(e)
		return
	}
	d.cache[num] = d.lru.PushFront(&cacheItem{num, o})
	for d.lru.Len() > d.cacheCap {
		e := d.lru.Back()
		d.lru.Remove(e)
		delete(d.cache, e.Value.(*cacheItem).num)
	}
}

func (d *Doc) Resolve(o Object) Object {
	return d.resolveRaw(o, 0)
}

func (d *Doc) resolveRaw(o Object, depth int) Object {
	for i := 0; i < 16; i++ {
		r, ok := o.(Ref)
		if !ok {
			return o
		}
		v, err := d.get(r, depth)
		if err != nil {
			return Null{}
		}
		o = v
	}
	return Null{}
}

func (d *Doc) Get(r Ref) (Object, error) {
	return d.get(r, 0)
}

func (d *Doc) get(r Ref, depth int) (Object, error) {
	if depth > 24 {
		return nil, errors.New("cos: reference chain too deep")
	}
	if d.r == nil {
		return Null{}, nil
	}
	if o, ok := d.cached(r.Num); ok {
		return o, nil
	}
	o, err := d.load(r, depth)
	if err != nil && !d.repaired {
		if d.ensureRepair() == nil {
			if e, ok := d.repairEntry(r.Num); ok {
				o, err = d.loadEntry(r, e, depth, true)
			}
		}
	}
	if err != nil {
		d.store(r.Num, Null{})
		return Null{}, nil
	}
	d.store(r.Num, o)
	return o, nil
}

func (d *Doc) repairEntry(num uint32) (xrefEntry, bool) {
	if int(num) < len(d.repairTab) && d.repairTab[num].typ != entryFree {
		return d.repairTab[num], true
	}
	return xrefEntry{}, false
}

func (d *Doc) load(r Ref, depth int) (Object, error) {
	if int(r.Num) >= len(d.xref) {
		return nil, ErrNotFound
	}
	e := d.xref[r.Num]
	return d.loadEntry(r, e, depth, false)
}

func (d *Doc) loadEntry(r Ref, e xrefEntry, depth int, lenient bool) (Object, error) {
	switch e.typ {
	case entryOffset:
		ref, o, err := d.readIndirect(e.off, depth)
		if err != nil {
			return nil, err
		}
		if ref.Num != r.Num && !lenient {
			return nil, errBadHeader
		}
		return o, nil
	case entryCompressed:
		return d.loadCompressed(uint32(e.off), int(e.idx), r.Num, depth)
	}
	return nil, ErrNotFound
}

func (d *Doc) readIndirect(off int64, depth int) (Ref, Object, error) {
	win := 4096
	for {
		buf := d.readAt(off, win)
		if len(buf) == 0 {
			return Ref{}, nil, ErrNotFound
		}
		ref, o, err := d.parseIndirect(buf, off, depth)
		if err == errEOF && int64(win) < d.size-off {
			win *= 4
			continue
		}
		return ref, o, err
	}
}

func (d *Doc) parseIndirect(buf []byte, off int64, depth int) (Ref, Object, error) {
	p := NewParser(buf)
	t1, _ := p.lx.Next()
	t2, _ := p.lx.Next()
	t3, _ := p.lx.Next()
	if t1.Kind != TokInt || t2.Kind != TokInt || t3.Kind != TokKeyword || !bytes.HasPrefix(t3.Data, []byte("obj")) {
		return Ref{}, nil, errBadHeader
	}
	if len(t3.Data) > 3 {
		p.lx.pos -= len(t3.Data) - 3
	}
	ref := Ref{Num: uint32(t1.Int), Gen: uint16(t2.Int)}
	if d.crypt != nil && ref != d.encRef {
		p.decrypt = func(s String) String { return String(d.crypt.decryptString(ref, []byte(s))) }
	}
	o, err := p.Parse()
	if err != nil {
		return ref, nil, err
	}
	if kw, ok := o.(Keyword); ok && kw == "endobj" {
		return ref, Null{}, nil
	}
	dict, isDict := o.(Dict)
	if !isDict {
		return ref, o, nil
	}
	save := p.lx.pos
	t, _ := p.lx.Next()
	if t.Kind != TokKeyword || string(t.Data) != "stream" {
		p.lx.pos = save
		return ref, dict, nil
	}
	pos := p.lx.pos
	if pos < len(buf) && buf[pos] == '\r' {
		pos++
	}
	if pos < len(buf) && buf[pos] == '\n' {
		pos++
	}
	if pos >= len(buf) && int64(len(buf)) < d.size-off {
		return ref, nil, errEOF
	}
	start := off + int64(pos)
	s := &Stream{Dict: dict, Ref: ref, offset: start}
	s.length = d.streamLength(dict, start, depth)
	return ref, s, nil
}

func (d *Doc) streamLength(dict Dict, start int64, depth int) int64 {
	n := int64(-1)
	if v, ok := AsInt(d.resolveRaw(dict["Length"], depth+1)); ok && v >= 0 {
		n = int64(v)
	}
	if n >= 0 && start+n <= d.size {
		tail := d.readAt(start+n, 32)
		t := bytes.TrimLeft(tail, "\r\n\t \x00")
		if bytes.HasPrefix(t, []byte("endstream")) || bytes.HasPrefix(t, []byte("endobj")) {
			return n
		}
	}
	end := d.findKeyword(start, []byte("endstream"))
	if end < 0 {
		end2 := d.findKeyword(start, []byte("endobj"))
		if end2 < 0 {
			if n >= 0 && start+n <= d.size {
				return n
			}
			return d.size - start
		}
		end = end2
	}
	data := d.readAt(start, int(minInt64(end-start, 1<<30)))
	return int64(len(trimEOL(data)))
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func (d *Doc) findKeyword(from int64, kw []byte) int64 {
	const chunk = 1 << 16
	for off := from; off < d.size; off += chunk - int64(len(kw)) {
		buf := d.readAt(off, chunk)
		if i := bytes.Index(buf, kw); i >= 0 {
			return off + int64(i)
		}
		if len(buf) < chunk {
			break
		}
	}
	return -1
}

func (d *Doc) loadCompressed(stmNum uint32, idx int, num uint32, depth int) (Object, error) {
	os, err := d.objStream(stmNum, depth)
	if err != nil {
		return nil, err
	}
	pos := -1
	if idx >= 0 && idx < len(os.nums) && os.nums[idx] == num {
		pos = idx
	} else {
		for i, n := range os.nums {
			if n == num {
				pos = i
				break
			}
		}
	}
	if pos < 0 {
		return nil, ErrNotFound
	}
	start := os.offs[pos]
	end := int64(len(os.data))
	if pos+1 < len(os.offs) && os.offs[pos+1] > start {
		end = os.offs[pos+1]
	}
	if start < 0 || start > int64(len(os.data)) {
		return nil, ErrNotFound
	}
	p := NewParser(os.data[start:end])
	o, err := p.Parse()
	if err == errEOF {
		p = NewParser(os.data[start:])
		o, err = p.Parse()
	}
	if err != nil {
		return nil, err
	}
	if _, ok := o.(Keyword); ok {
		return Null{}, nil
	}
	return o, nil
}

func (d *Doc) objStream(num uint32, depth int) (*objStm, error) {
	d.mu.Lock()
	if os, ok := d.objstms[num]; ok {
		d.stmLRU.MoveToFront(os.elem)
		d.mu.Unlock()
		return os, nil
	}
	d.mu.Unlock()
	o, err := d.get(Ref{Num: num}, depth+1)
	if err != nil {
		return nil, err
	}
	s, ok := o.(*Stream)
	if !ok {
		return nil, fmt.Errorf("cos: object %d is not an object stream", num)
	}
	data, err := d.StreamData(s)
	if err != nil && len(data) == 0 {
		return nil, err
	}
	n, _ := AsInt(d.resolveRaw(s.Dict["N"], depth+1))
	first, _ := AsInt(d.resolveRaw(s.Dict["First"], depth+1))
	if n < 0 || n > 1<<20 || first < 0 || first > len(data) {
		return nil, errors.New("cos: bad object stream")
	}
	os := &objStm{num: num, data: data[first:]}
	lx := NewLexer(data[:first])
	for i := 0; i < n; i++ {
		a, _ := lx.Next()
		b, _ := lx.Next()
		if a.Kind != TokInt || b.Kind != TokInt {
			break
		}
		os.nums = append(os.nums, uint32(a.Int))
		os.offs = append(os.offs, b.Int)
	}
	d.mu.Lock()
	os.elem = d.stmLRU.PushFront(os)
	d.objstms[num] = os
	for d.stmLRU.Len() > 8 {
		e := d.stmLRU.Back()
		d.stmLRU.Remove(e)
		delete(d.objstms, e.Value.(*objStm).num)
	}
	d.mu.Unlock()
	return os, nil
}

func (d *Doc) MaxObjectNumber() uint32 {
	n := uint32(len(d.xref))
	if sz, ok := AsInt(d.trailer["Size"]); ok && uint32(sz) > n {
		n = uint32(sz)
	}
	if n > 0 {
		return n - 1
	}
	return 0
}

func (d *Doc) ObjectOffset(num uint32) (int64, bool) {
	if int(num) < len(d.xref) && d.xref[num].typ == entryOffset {
		return d.xref[num].off, true
	}
	return 0, false
}

func (d *Doc) ForEachObject(fn func(r Ref)) {
	for i, e := range d.xref {
		if e.typ != entryFree {
			fn(Ref{Num: uint32(i), Gen: e.gen})
		}
	}
}
