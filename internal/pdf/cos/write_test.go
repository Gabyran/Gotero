package cos

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rc4"
	"sort"
	"strconv"
	"testing"
)

type testPDF struct {
	objs     map[uint32]Object
	trailer  Dict
	xrefStm  bool
	objStm   bool
	crypt    *crypt
	encNum   uint32
	loose    uint32
	trailing string
}

func (tp *testPDF) build(t *testing.T) []byte {
	t.Helper()
	w := &serializer{buf: []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n"), c: tp.crypt}
	var nums []uint32
	var max uint32
	for n := range tp.objs {
		nums = append(nums, n)
		if n > max {
			max = n
		}
	}
	sort.Slice(nums, func(i, j int) bool { return nums[i] < nums[j] })
	type ent struct {
		typ      int
		off, idx int64
	}
	ents := map[uint32]ent{}
	var packed []uint32
	stmNum := max + 1
	xnum := max + 2
	for _, n := range nums {
		o := tp.objs[n]
		if _, isStream := o.(*Stream); tp.objStm && !isStream && n != tp.encNum && n != tp.loose {
			packed = append(packed, n)
			continue
		}
		ents[n] = ent{typ: 1, off: int64(len(w.buf))}
		if err := w.indirect(Ref{Num: n}, o, n == tp.encNum); err != nil {
			t.Fatal(err)
		}
	}
	if len(packed) > 0 {
		var head, body []byte
		for i, n := range packed {
			head = append(head, strconv.Itoa(int(n))+" "+strconv.Itoa(len(body))+" "...)
			body = AppendObject(body, tp.objs[n])
			body = append(body, '\n')
			ents[n] = ent{typ: 2, off: int64(stmNum), idx: int64(i)}
		}
		s := NewStream(Dict{"Type": Name("ObjStm"), "N": Int(len(packed)), "First": Int(len(head))}, append(head, body...))
		ents[stmNum] = ent{typ: 1, off: int64(len(w.buf))}
		if err := w.indirect(Ref{Num: stmNum}, s, false); err != nil {
			t.Fatal(err)
		}
	}
	tr := tp.trailer.Clone()
	if tp.xrefStm {
		off := int64(len(w.buf))
		ents[xnum] = ent{typ: 1, off: off}
		var data []byte
		for n := uint32(0); n <= xnum; n++ {
			e, ok := ents[n]
			switch {
			case !ok:
				data = append(data, 0, 0, 0, 0, 0, 0)
			case e.typ == 1:
				data = append(data, 1, byte(e.off>>24), byte(e.off>>16), byte(e.off>>8), byte(e.off), 0)
			default:
				data = append(data, 2, byte(e.off>>24), byte(e.off>>16), byte(e.off>>8), byte(e.off), byte(e.idx))
			}
		}
		tr["Type"] = Name("XRef")
		tr["Size"] = Int(xnum + 1)
		tr["W"] = Array{Int(1), Int(4), Int(1)}
		z, err := w.deflate(data)
		if err != nil {
			t.Fatal(err)
		}
		tr["Filter"] = Name("FlateDecode")
		tr["Length"] = Int(len(z))
		w.c = nil
		w.buf = append(w.buf, strconv.Itoa(int(xnum))+" 0 obj\n"...)
		w.value(tr, 0)
		w.buf = append(w.buf, "\nstream\n"...)
		w.buf = append(w.buf, z...)
		w.buf = append(w.buf, "\nendstream\nendobj\n"...)
		w.buf = append(w.buf, "startxref\n"+strconv.FormatInt(off, 10)+"\n%%EOF"+tp.trailing...)
		return w.buf
	}
	off := int64(len(w.buf))
	w.buf = append(w.buf, "xref\n0 "+strconv.Itoa(int(max+1))+"\n"...)
	for n := uint32(0); n <= max; n++ {
		if e, ok := ents[n]; ok {
			w.buf = appendXRefEntry(w.buf, e.off, 0, 'n')
		} else {
			w.buf = appendXRefEntry(w.buf, 0, 65535, 'f')
		}
	}
	tr["Size"] = Int(max + 1)
	w.c = nil
	w.buf = append(w.buf, "trailer\n"...)
	w.value(tr, 0)
	w.buf = append(w.buf, "\nstartxref\n"+strconv.FormatInt(off, 10)+"\n%%EOF"+tp.trailing...)
	return w.buf
}

var testID = []byte("0123456789abcdef")

func basicObjects() map[uint32]Object {
	return map[uint32]Object{
		1: Dict{"Type": Name("Catalog"), "Pages": Ref{Num: 2}},
		2: Dict{"Type": Name("Pages"), "Kids": Array{Ref{Num: 3}}, "Count": Int(1)},
		3: Dict{"Type": Name("Page"), "Parent": Ref{Num: 2}, "MediaBox": Array{Int(0), Int(0), Int(200), Int(200)}, "Contents": Ref{Num: 4}},
		4: NewStream(Dict{}, []byte("0 0 1 rg 10 10 50 50 re f UNIQUECONTENT")),
		5: Dict{"Title": String("Original (title)"), "Producer": String("test")},
		6: Dict{"Orphan": String("UNREACHABLE")},
	}
}

func basicTrailer() Dict {
	return Dict{"Root": Ref{Num: 1}, "Info": Ref{Num: 5}, "ID": Array{String(testID), String(testID)}}
}

func padPW(pw string) []byte { return padPassword([]byte(pw)) }

func ownerHash(r, n int, owner, user string) []byte {
	if owner == "" {
		owner = user
	}
	s := md5.Sum(padPW(owner))
	key := s[:]
	if r >= 3 {
		for i := 0; i < 50; i++ {
			s := md5.Sum(key[:n])
			key = s[:]
		}
	}
	key = key[:n]
	out := padPW(user)
	c, _ := rc4.NewCipher(key)
	c.XORKeyStream(out, out)
	if r >= 3 {
		tmp := make([]byte, n)
		for i := 1; i <= 19; i++ {
			for j := range key {
				tmp[j] = key[j] ^ byte(i)
			}
			c, _ := rc4.NewCipher(tmp)
			c.XORKeyStream(out, out)
		}
	}
	return out
}

func aesNoIVEncrypt(key, data []byte) []byte {
	blk, _ := aes.NewCipher(key)
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(blk, make([]byte, 16)).CryptBlocks(out, data)
	return out
}

func encryptDict(t *testing.T, r int, user, owner string) (Dict, *crypt) {
	t.Helper()
	p := int32(-3904)
	var ed Dict
	switch r {
	case 2, 3, 4:
		n := 5
		ed = Dict{"Filter": Name("Standard"), "R": Int(r), "P": Int(p)}
		switch r {
		case 2:
			ed["V"] = Int(1)
			ed["Length"] = Int(40)
		case 3:
			n = 16
			ed["V"] = Int(2)
			ed["Length"] = Int(128)
		case 4:
			n = 16
			ed["V"] = Int(4)
			ed["Length"] = Int(128)
			ed["CF"] = Dict{"StdCF": Dict{"CFM": Name("AESV2"), "Length": Int(16), "AuthEvent": Name("DocOpen")}}
			ed["StmF"] = Name("StdCF")
			ed["StrF"] = Name("StdCF")
		}
		o := ownerHash(r, n, owner, user)
		c := &crypt{r: r, length: n * 8, o: o, p: p, id: testID, encMeta: true}
		key := c.computeKey([]byte(user))
		u := c.userHash(key)
		if r >= 3 {
			u = append(u[:16], make([]byte, 16)...)
		}
		ed["O"] = String(o)
		ed["U"] = String(u)
	case 6:
		c := &crypt{r: 6}
		fileKey := bytes.Repeat([]byte{0x5a, 0x13}, 16)
		uvs, uks := []byte("uvsalt01"), []byte("uksalt01")
		ovs, oks := []byte("ovsalt01"), []byte("oksalt01")
		u := append(append(c.hash5([]byte(user), uvs, nil), uvs...), uks...)
		ue := aesNoIVEncrypt(c.hash5([]byte(user), uks, nil), fileKey)
		o := append(append(c.hash5([]byte(owner), ovs, u), ovs...), oks...)
		oe := aesNoIVEncrypt(c.hash5([]byte(owner), oks, u), fileKey)
		ed = Dict{
			"Filter": Name("Standard"), "V": Int(5), "R": Int(6), "Length": Int(256), "P": Int(p),
			"CF":   Dict{"StdCF": Dict{"CFM": Name("AESV3"), "Length": Int(32), "AuthEvent": Name("DocOpen")}},
			"StmF": Name("StdCF"), "StrF": Name("StdCF"),
			"O": String(o), "U": String(u), "OE": String(oe), "UE": String(ue), "Perms": String(make([]byte, 16)),
		}
	default:
		t.Fatalf("bad revision %d", r)
	}
	c, err := newCrypt(ed, testID)
	if err != nil {
		t.Fatal(err)
	}
	if !c.authenticate(user) {
		t.Fatalf("R%d: cannot authenticate generated encryption", r)
	}
	return ed, c
}

func encryptedPDF(t *testing.T, r int, user string, xrefStm, objStm bool) []byte {
	ed, c := encryptDict(t, r, user, "owner-secret")
	objs := basicObjects()
	objs[7] = ed
	tr := basicTrailer()
	tr["Encrypt"] = Ref{Num: 7}
	return (&testPDF{objs: objs, trailer: tr, crypt: c, encNum: 7, loose: 1, xrefStm: xrefStm, objStm: objStm}).build(t)
}

func mustOpen(t *testing.T, b []byte, pw string) *Doc {
	t.Helper()
	d, err := OpenBytes(b, Options{Password: pw})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func dictAt(t *testing.T, d *Doc, num uint32) Dict {
	t.Helper()
	o, err := d.Get(Ref{Num: num})
	if err != nil {
		t.Fatal(err)
	}
	dd, ok := AsDict(o)
	if !ok {
		t.Fatalf("object %d is %T", num, o)
	}
	return dd
}

func streamText(t *testing.T, d *Doc, o Object) string {
	t.Helper()
	s, ok := d.Resolve(o).(*Stream)
	if !ok {
		t.Fatalf("not a stream: %T", d.Resolve(o))
	}
	b, err := d.StreamData(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
