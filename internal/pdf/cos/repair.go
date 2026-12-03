package cos

import (
	"bytes"
	"container/list"
	"errors"
)

func (d *Doc) ensureRepair() error {
	d.repairOnce.Do(func() {
		d.repairTab, d.repairTrl, d.repairErr = d.scan()
	})
	return d.repairErr
}

func (d *Doc) useRepair() error {
	if err := d.ensureRepair(); err != nil {
		return err
	}
	tr := d.repairTrl
	if d.trailer != nil {
		merged := tr.Clone()
		for k, v := range d.trailer {
			if _, ok := merged[k]; !ok {
				merged[k] = v
			}
		}
		tr = merged
	}
	d.xref = d.repairTab
	d.trailer = tr
	d.repaired = true
	d.clearCache()
	if !d.rootOK() {
		if root, ok := d.findCatalog(); ok {
			d.trailer["Root"] = root
		} else {
			return errors.New("cos: no document catalog")
		}
	}
	return nil
}

func (d *Doc) scan() ([]xrefEntry, Dict, error) {
	var tab []xrefEntry
	put := func(num int64, e xrefEntry) {
		if num < 0 || num >= maxObjects {
			return
		}
		for int64(len(tab)) <= num {
			tab = append(tab, xrefEntry{})
		}
		tab[num] = e
	}
	var trailers []int64
	var xrefStms []int64
	const chunk = 1 << 20
	const overlap = 64
	for base := int64(0); base < d.size; base += chunk - overlap {
		buf := d.readAt(base, chunk)
		if len(buf) == 0 {
			break
		}
		limit := len(buf)
		if base+int64(len(buf)) < d.size {
			limit = len(buf) - overlap
		}
		for i := 0; i < limit; {
			j := bytes.IndexByte(buf[i:limit], 'o')
			k := bytes.Index(buf[i:limit], []byte("trailer"))
			if j < 0 && k < 0 {
				break
			}
			if k >= 0 && (j < 0 || k < j) {
				trailers = append(trailers, base+int64(i+k+7))
				i += k + 7
				continue
			}
			p := i + j
			i = p + 1
			if p+3 > len(buf) || buf[p+1] != 'b' || buf[p+2] != 'j' {
				continue
			}
			if p+3 < len(buf) && IsRegular(buf[p+3]) {
				continue
			}
			q := p - 1
			for q >= 0 && IsSpace(buf[q]) {
				q--
			}
			ge := q + 1
			for q >= 0 && buf[q] >= '0' && buf[q] <= '9' {
				q--
			}
			gs := q + 1
			if gs == ge || ge-gs > 5 {
				continue
			}
			for q >= 0 && IsSpace(buf[q]) {
				q--
			}
			ne := q + 1
			if ne == gs {
				continue
			}
			for q >= 0 && buf[q] >= '0' && buf[q] <= '9' {
				q--
			}
			ns := q + 1
			if ns == ne || ne-ns > 10 {
				continue
			}
			if q >= 0 && IsRegular(buf[q]) {
				continue
			}
			num := atoi(buf[ns:ne])
			gen := atoi(buf[gs:ge])
			put(num, xrefEntry{typ: entryOffset, off: base + int64(ns), gen: uint16(gen)})
			if bytes.Contains(buf[p:min(p+200, len(buf))], []byte("/XRef")) {
				xrefStms = append(xrefStms, base+int64(ns))
			}
		}
		if len(buf) < chunk {
			break
		}
	}
	trailer := Dict{}
	for _, off := range trailers {
		buf := d.readAt(off, 4096)
		o, err := NewParser(buf).Parse()
		if err != nil {
			continue
		}
		if tr, ok := o.(Dict); ok {
			for k, v := range tr {
				trailer[k] = v
			}
		}
	}
	for _, off := range xrefStms {
		buf := d.readAt(off, 4096)
		p := NewParser(buf)
		p.lx.Next()
		p.lx.Next()
		p.lx.Next()
		o, err := p.Parse()
		if err != nil {
			continue
		}
		if dd, ok := o.(Dict); ok && dd["Type"] == Name("XRef") {
			for _, k := range []Name{"Root", "Info", "ID", "Encrypt"} {
				if v, ok := dd[k]; ok {
					if _, has := trailer[k]; !has {
						trailer[k] = v
					}
				}
			}
		}
	}
	if len(tab) == 0 {
		return nil, nil, errors.New("cos: no objects found")
	}
	tmp := &Doc{r: d.r, size: d.size, xref: tab, crypt: d.crypt, encRef: d.encRef, cache: map[uint32]*list.Element{}, lru: list.New(), cacheCap: 256, objstms: map[uint32]*objStm{}, stmLRU: list.New()}
	tmp.repaired = true
	for num := range tab {
		e := tab[num]
		if e.typ != entryOffset {
			continue
		}
		head := d.readAt(e.off, 512)
		if !bytes.Contains(head, []byte("/ObjStm")) {
			continue
		}
		_, o, err := tmp.readIndirect(e.off, 0)
		if err != nil {
			continue
		}
		s, ok := o.(*Stream)
		if !ok || s.Dict["Type"] != Name("ObjStm") {
			continue
		}
		data, _ := tmp.decodeStream(s, true, 0)
		n, _ := AsInt(s.Dict["N"])
		first, _ := AsInt(s.Dict["First"])
		if first <= 0 || first > len(data) || n <= 0 || n > 1<<20 {
			continue
		}
		lx := NewLexer(data[:first])
		for i := 0; i < n; i++ {
			a, _ := lx.Next()
			b, _ := lx.Next()
			if a.Kind != TokInt || b.Kind != TokInt {
				break
			}
			if a.Int >= 0 && a.Int < maxObjects {
				for int64(len(tab)) <= a.Int {
					tab = append(tab, xrefEntry{})
				}
				if tab[a.Int].typ == entryFree {
					tab[a.Int] = xrefEntry{typ: entryCompressed, off: int64(num), idx: int32(i)}
				}
			}
		}
	}
	return tab, trailer, nil
}

func (d *Doc) findCatalog() (Ref, bool) {
	for num, e := range d.xref {
		if e.typ == entryFree {
			continue
		}
		var head []byte
		if e.typ == entryOffset {
			head = d.readAt(e.off, 1024)
			if !bytes.Contains(head, []byte("/Catalog")) {
				continue
			}
		}
		r := Ref{Num: uint32(num), Gen: e.gen}
		o, err := d.Get(r)
		if err != nil {
			continue
		}
		if dd, ok := o.(Dict); ok && dd["Type"] == Name("Catalog") && dd["Pages"] != nil {
			return r, true
		}
	}
	return Ref{}, false
}

func atoi(b []byte) int64 {
	var n int64
	for _, c := range b {
		n = n*10 + int64(c-'0')
	}
	return n
}
