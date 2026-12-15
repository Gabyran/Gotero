package font

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/font/sfnt"
)

func buildMinimalCJKCFF(t *testing.T) []byte {
	t.Helper()
	encIdx := func(items [][]byte) []byte {
		if len(items) == 0 {
			return []byte{0, 0}
		}
		out := []byte{byte(len(items) >> 8), byte(len(items)), 2}
		off := 1
		for _, it := range items {
			out = append(out, byte(off>>8), byte(off))
			off += len(it)
		}
		out = append(out, byte(off>>8), byte(off))
		for _, it := range items {
			out = append(out, it...)
		}
		return out
	}
	encInt := func(v int) []byte {
		return []byte{29, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
	}
	notdef := []byte{14}
	box := []byte{
		139 + 100, 139 + 100, 21,
		139 + 100, 6,
		139 + 100, 7,
		139 - 100, 6,
		139 - 100, 7,
		14,
	}
	header := []byte{1, 0, 4, 1}
	nameIdx := encIdx([][]byte{[]byte("TestCJK-SC")})
	strIdx := encIdx(nil)
	gsubrIdx := encIdx(nil)
	charstringsIdx := encIdx([][]byte{notdef, box})
	priv := []byte{139 + 100, 20, 139 + 100, 21}
	charset := []byte{0, 0, 1}

	var topDict []byte
	csOffPos := 0
	charsetOffPos := 0
	privOffPos := 0
	topDict = append(topDict, encInt(0)...)
	charsetOffPos = len(topDict) - 4
	topDict = append(topDict, 15)
	topDict = append(topDict, encInt(0)...)
	csOffPos = len(topDict) - 4
	topDict = append(topDict, 17)
	topDict = append(topDict, encInt(len(priv))...)
	topDict = append(topDict, encInt(0)...)
	privOffPos = len(topDict) - 4
	topDict = append(topDict, 18)

	topIdx := encIdx([][]byte{topDict})
	baseOff := len(header) + len(nameIdx) + len(topIdx) + len(strIdx) + len(gsubrIdx)
	charsetOff := baseOff
	csOff := charsetOff + len(charset)
	privOff := csOff + len(charstringsIdx)

	binary.BigEndian.PutUint32(topDict[charsetOffPos:charsetOffPos+4], uint32(charsetOff))
	binary.BigEndian.PutUint32(topDict[csOffPos:csOffPos+4], uint32(csOff))
	binary.BigEndian.PutUint32(topDict[privOffPos:privOffPos+4], uint32(privOff))
	topIdx = encIdx([][]byte{topDict})

	var cff []byte
	cff = append(cff, header...)
	cff = append(cff, nameIdx...)
	cff = append(cff, topIdx...)
	cff = append(cff, strIdx...)
	cff = append(cff, gsubrIdx...)
	cff = append(cff, charset...)
	cff = append(cff, charstringsIdx...)
	cff = append(cff, priv...)

	head := make([]byte, 54)
	binary.BigEndian.PutUint16(head[18:20], 1000)

	maxp := make([]byte, 6)
	binary.BigEndian.PutUint32(maxp[0:4], 0x00005000)
	binary.BigEndian.PutUint16(maxp[4:6], 2)

	segCount := uint16(3)
	cmapSub := make([]byte, 14+int(segCount)*8+2)
	binary.BigEndian.PutUint16(cmapSub[0:2], 4)
	binary.BigEndian.PutUint16(cmapSub[2:4], uint16(len(cmapSub)))
	binary.BigEndian.PutUint16(cmapSub[6:8], segCount*2)
	binary.BigEndian.PutUint16(cmapSub[8:10], 4)
	binary.BigEndian.PutUint16(cmapSub[10:12], 1)
	binary.BigEndian.PutUint16(cmapSub[12:14], 2)
	ends := []uint16{0x4E2D, 0x4EEC, 0xFFFF}
	starts := []uint16{0x4E2D, 0x4EEC, 0xFFFF}
	deltas := []uint16{uint16((1 - 0x4E2D) & 0xFFFF), uint16((1 - 0x4EEC) & 0xFFFF), 1}
	off := 14
	for _, v := range ends {
		binary.BigEndian.PutUint16(cmapSub[off:off+2], v)
		off += 2
	}
	off += 2
	for _, v := range starts {
		binary.BigEndian.PutUint16(cmapSub[off:off+2], v)
		off += 2
	}
	for _, v := range deltas {
		binary.BigEndian.PutUint16(cmapSub[off:off+2], v)
		off += 2
	}

	cmap := make([]byte, 12+len(cmapSub))
	binary.BigEndian.PutUint16(cmap[2:4], 1)
	binary.BigEndian.PutUint16(cmap[4:6], 3)
	binary.BigEndian.PutUint16(cmap[6:8], 1)
	binary.BigEndian.PutUint32(cmap[8:12], 12)
	copy(cmap[12:], cmapSub)

	type tbl struct {
		tag  string
		data []byte
	}
	tables := []tbl{
		{"CFF ", cff},
		{"cmap", cmap},
		{"head", head},
		{"maxp", maxp},
	}
	dirSize := 12 + len(tables)*16
	out := make([]byte, dirSize)
	copy(out[0:4], "OTTO")
	binary.BigEndian.PutUint16(out[4:6], uint16(len(tables)))
	dataOff := dirSize
	for i, tb := range tables {
		e := 12 + i*16
		copy(out[e:e+4], tb.tag)
		binary.BigEndian.PutUint32(out[e+8:e+12], uint32(dataOff))
		binary.BigEndian.PutUint32(out[e+12:e+16], uint32(len(tb.data)))
		out = append(out, tb.data...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
		dataOff = len(out)
	}
	return out
}

func TestSystemCJKCFFFontProvidesGlyphPath(t *testing.T) {
	otfPath := filepath.Join(t.TempDir(), "test-cjk.otf")
	if err := os.WriteFile(otfPath, buildMinimalCJKCFF(t), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOTERO_PDF_CJK_FONT", otfPath)

	sysMu.Lock()
	oldFonts, oldTried := sysFonts, sysTried
	sysFonts = map[sysKey]*sfnt.Font{}
	sysTried = map[sysKey]bool{}
	sysMu.Unlock()
	t.Cleanup(func() {
		sysMu.Lock()
		sysFonts, sysTried = oldFonts, oldTried
		sysMu.Unlock()
	})

	cidDict := cos.Dict{
		"Type":     cos.Name("Font"),
		"Subtype":  cos.Name("CIDFontType0"),
		"BaseFont": cos.Name("STSong-Light"),
		"CIDSystemInfo": cos.Dict{
			"Registry":   cos.String("Adobe"),
			"Ordering":   cos.String("GB1"),
			"Supplement": cos.Int(4),
		},
		"DW": cos.Int(1000),
		"FontDescriptor": cos.Dict{
			"Type":     cos.Name("FontDescriptor"),
			"FontName": cos.Name("STSong-Light"),
			"Flags":    cos.Int(6),
			"FontBBox": cos.Array{cos.Int(0), cos.Int(-200), cos.Int(1000), cos.Int(900)},
		},
	}
	type0 := cos.Dict{
		"Type":            cos.Name("Font"),
		"Subtype":         cos.Name("Type0"),
		"BaseFont":        cos.Name("STSong-Light"),
		"Encoding":        cos.Name("UniGB-UTF16-H"),
		"DescendantFonts": cos.Array{cidDict},
	}

	f, err := Load(&cos.Doc{}, type0)
	if err != nil {
		t.Fatal(err)
	}
	if f.subst == nil || !f.subst.IsCFF() {
		t.Fatalf("expected CFF system CJK substitute, got subst=%v", f.subst)
	}
	gs := f.Decode([]byte{0x4E, 0x2D}, nil)
	if len(gs) != 1 || gs[0].GID != 1 {
		t.Fatalf("decoded = %+v, want 1 glyph with GID 1", gs)
	}
	p := f.Path(&gs[0])
	if p == nil || len(p.Pts) == 0 {
		t.Fatalf("expected non-empty outline path for CFF system CJK glyph, got %v", p)
	}
}
