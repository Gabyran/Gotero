package cos

import (
	"bytes"
	"errors"
)

const maxObjects = 1 << 23

func (d *Doc) findStartXRef() (int64, error) {
	for _, n := range []int64{1024, 1 << 16} {
		off := d.size - n
		if off < 0 {
			off = 0
		}
		buf := d.readAt(off, int(d.size-off))
		i := bytes.LastIndex(buf, []byte("startxref"))
		if i < 0 {
			continue
		}
		lx := NewLexer(buf[i+9:])
		t, _ := lx.Next()
		if t.Kind == TokInt && t.Int >= 0 && t.Int < d.size {
			return t.Int, nil
		}
		return 0, errors.New("cos: bad startxref")
	}
	return 0, errors.New("cos: startxref not found")
}

func (d *Doc) setEntry(tab *[]xrefEntry, num int64, e xrefEntry) {
	if num < 0 || num >= maxObjects {
		return
	}
	for int64(len(*tab)) <= num {
		*tab = append(*tab, xrefEntry{})
	}
	if (*tab)[num].typ == entryFree && !(*tab)[num].set() {
		(*tab)[num] = e
	}
}

func (e xrefEntry) set() bool { return e.typ != entryFree || e.gen == 0xffff }

func (d *Doc) loadXRef() error {
	start, err := d.findStartXRef()
	if err != nil {
		return err
	}
	d.startXRf = start
	var tab []xrefEntry
	seen := map[int64]bool{}
	var trailer Dict
	off := start
	for steps := 0; steps < 512; steps++ {
		if seen[off] {
			break
		}
		seen[off] = true
		tr, isStream, err := d.readXRefSection(off, &tab)
		if err != nil {
			if trailer == nil {
				return err
			}
			break
		}
		if isStream && steps == 0 {
			d.usesXRS = true
		}
		if trailer == nil {
			trailer = tr.Clone()
		} else {
			for k, v := range tr {
				if _, ok := trailer[k]; !ok && k != "Prev" && k != "XRefStm" {
					trailer[k] = v
				}
			}
		}
		if xs, ok := AsInt(tr["XRefStm"]); ok && !seen[int64(xs)] {
			seen[int64(xs)] = true
			d.readXRefSection(int64(xs), &tab)
		}
		prev, ok := AsInt(tr["Prev"])
		if !ok || prev < 0 || int64(prev) >= d.size {
			break
		}
		off = int64(prev)
	}
	for i := range tab {
		if tab[i].typ == entryFree {
			tab[i].gen = 0
		}
	}
	if trailer == nil {
		return errors.New("cos: no trailer")
	}
	delete(trailer, "Prev")
	delete(trailer, "XRefStm")
	d.xref = tab
	d.trailer = trailer
	return nil
}

func (d *Doc) readXRefSection(off int64, tab *[]xrefEntry) (Dict, bool, error) {
	head := d.readAt(off, 64)
	t := bytes.TrimLeft(head, " \t\r\n\x00")
	if bytes.HasPrefix(t, []byte("xref")) {
		tr, err := d.readXRefTable(off+int64(len(head)-len(t)), tab)
		return tr, false, err
	}
	tr, err := d.readXRefStream(off, tab)
	if err != nil {
		for _, delta := range []int64{-4, 4, -16, 16, -64, 64} {
			o := off + delta
			if o < 0 {
				continue
			}
			h := d.readAt(o, 8)
			if bytes.HasPrefix(h, []byte("xref")) {
				tr, err := d.readXRefTable(o, tab)
				return tr, false, err
			}
		}
	}
	return tr, true, err
}

func (d *Doc) readXRefTable(off int64, tab *[]xrefEntry) (Dict, error) {
	win := 1 << 16
	for {
		buf := d.readAt(off, win)
		tr, err := d.parseXRefTable(buf, tab)
		if err == errEOF && int64(win) < d.size-off {
			win *= 4
			continue
		}
		return tr, err
	}
}

func (d *Doc) parseXRefTable(buf []byte, tab *[]xrefEntry) (Dict, error) {
	lx := NewLexer(buf)
	t, _ := lx.Next()
	if t.Kind != TokKeyword || string(t.Data) != "xref" {
		return nil, errors.New("cos: bad xref")
	}
	type ent struct {
		num int64
		e   xrefEntry
	}
	var ents []ent
	for {
		t, _ = lx.Next()
		if t.Kind == TokKeyword && string(t.Data) == "trailer" {
			break
		}
		if t.Kind == TokEOF {
			return nil, errEOF
		}
		if t.Kind != TokInt {
			return nil, errors.New("cos: bad xref subsection")
		}
		first := t.Int
		t2, _ := lx.Next()
		if t2.Kind != TokInt {
			if t2.Kind == TokEOF {
				return nil, errEOF
			}
			return nil, errors.New("cos: bad xref subsection")
		}
		count := t2.Int
		if count < 0 || count > maxObjects {
			return nil, errors.New("cos: bad xref count")
		}
		for i := int64(0); i < count; i++ {
			save := lx.pos
			a, _ := lx.Next()
			b, _ := lx.Next()
			c, _ := lx.Next()
			if a.Kind == TokEOF || b.Kind == TokEOF || c.Kind == TokEOF {
				return nil, errEOF
			}
			if a.Kind != TokInt || b.Kind != TokInt || c.Kind != TokKeyword {
				lx.pos = save
				break
			}
			e := xrefEntry{gen: uint16(b.Int)}
			switch c.Data[0] {
			case 'n':
				e.typ = entryOffset
				e.off = a.Int
				if a.Int == 0 && b.Int == 0 {
					e.typ = entryFree
				}
			default:
				e.typ = entryFree
				e.gen = 0xffff
			}
			if i == 0 && first == 1 && e.typ == entryFree && b.Int == 65535 {
				first = 0
			}
			ents = append(ents, ent{first + i, e})
		}
	}
	for _, en := range ents {
		d.setEntry(tab, en.num, en.e)
	}
	o, err := NewParser(buf[lx.pos:]).Parse()
	if err != nil {
		return nil, err
	}
	tr, ok := o.(Dict)
	if !ok {
		return nil, errors.New("cos: bad trailer")
	}
	return tr, nil
}

func (d *Doc) readXRefStream(off int64, tab *[]xrefEntry) (Dict, error) {
	_, o, err := d.readIndirect(off, 0)
	if err != nil {
		return nil, err
	}
	s, ok := o.(*Stream)
	if !ok {
		return nil, errors.New("cos: xref stream expected")
	}
	if n, _ := s.Dict["Type"].(Name); n != "XRef" {
		return nil, errors.New("cos: not an xref stream")
	}
	data, err := d.decodeStream(s, false, 0)
	if err != nil && len(data) == 0 {
		return nil, err
	}
	w, _ := s.Dict["W"].(Array)
	if len(w) < 3 {
		return nil, errors.New("cos: bad W")
	}
	var ws [3]int
	for i := 0; i < 3; i++ {
		v, _ := AsInt(w[i])
		if v < 0 || v > 8 {
			return nil, errors.New("cos: bad W")
		}
		ws[i] = v
	}
	size, _ := AsInt(s.Dict["Size"])
	var index []int64
	if ia, ok := s.Dict["Index"].(Array); ok {
		for _, v := range ia {
			n, _ := AsInt(v)
			index = append(index, int64(n))
		}
	} else {
		index = []int64{0, int64(size)}
	}
	rec := ws[0] + ws[1] + ws[2]
	if rec == 0 {
		return s.Dict, nil
	}
	pos := 0
	read := func(n int) int64 {
		var v int64
		for i := 0; i < n; i++ {
			v = v<<8 | int64(data[pos])
			pos++
		}
		return v
	}
	for i := 0; i+1 < len(index); i += 2 {
		first, count := index[i], index[i+1]
		if count < 0 || count > maxObjects {
			break
		}
		for k := int64(0); k < count; k++ {
			if pos+rec > len(data) {
				break
			}
			typ := int64(1)
			if ws[0] > 0 {
				typ = read(ws[0])
			}
			f2 := read(ws[1])
			f3 := read(ws[2])
			var e xrefEntry
			switch typ {
			case 0:
				e = xrefEntry{typ: entryFree, gen: 0xffff}
			case 1:
				e = xrefEntry{typ: entryOffset, off: f2, gen: uint16(f3)}
			case 2:
				e = xrefEntry{typ: entryCompressed, off: f2, idx: int32(f3)}
			default:
				continue
			}
			d.setEntry(tab, first+k, e)
		}
	}
	return s.Dict, nil
}
