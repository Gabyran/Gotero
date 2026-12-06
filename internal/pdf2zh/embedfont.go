package pdf2zh

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/font/sfnt"
)

// embeddedTTF holds a parsed TrueType (glyf/loca) font ready for subsetting
// and embedding into PDF as a CIDFontType2 (Identity-H) with exact glyph widths
// and ToUnicode CMap.
type embeddedTTF struct {
	data   []byte
	font   *sfnt.Font
	tables map[string]rawTable
	upem   int
	ascent int
	desc   int
	bbox   [4]int
	psName string
}

type rawTable struct {
	off uint32
	len uint32
}

var (
	sysTTFOnce sync.Once
	sysTTFCJK  *embeddedTTF
)

func ttfCandidates() []string {
	var out []string
	if p := strings.TrimSpace(os.Getenv("GOTERO_PDF_CJK_FONT")); p != "" {
		out = append(out, p)
	}
	// macOS TrueType CJK collections (Songti & STHeiti have true glyf tables)
	out = append(out,
		"/System/Library/Fonts/Supplemental/Songti.ttc",
		"/System/Library/Fonts/STHeiti Light.ttc",
		"/System/Library/Fonts/STHeiti Medium.ttc",
	)
	// Windows TrueType CJK fonts
	if win := os.Getenv("WINDIR"); win != "" {
		fd := filepath.Join(win, "Fonts")
		out = append(out,
			filepath.Join(fd, "msyh.ttc"),
			filepath.Join(fd, "simsun.ttc"),
			filepath.Join(fd, "simhei.ttf"),
		)
	}
	// Linux TrueType CJK fonts
	out = append(out,
		"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
		"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
		"/usr/share/fonts/truetype/arphic/uming.ttc",
		"/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc",
	)
	return out
}

func loadSystemCJKTTF() *embeddedTTF {
	sysTTFOnce.Do(func() {
		for _, path := range ttfCandidates() {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			if et := parseTrueTypeCJK(data); et != nil {
				sysTTFCJK = et
				return
			}
		}
	})
	return sysTTFCJK
}

func parseTrueTypeCJK(data []byte) *embeddedTTF {
	if len(data) < 12 {
		return nil
	}
	var offsets []int
	tag := binary.BigEndian.Uint32(data[0:4])
	if tag == 0x74746366 { // 'ttcf'
		if len(data) < 12 {
			return nil
		}
		cnt := int(binary.BigEndian.Uint32(data[8:12]))
		if cnt > 64 {
			cnt = 64
		}
		for i := 0; i < cnt && 12+4*(i+1) <= len(data); i++ {
			offsets = append(offsets, int(binary.BigEndian.Uint32(data[12+4*i:16+4*i])))
		}
	} else if tag == 0x00010000 || tag == 0x74727565 {
		offsets = []int{0}
	} else {
		return nil
	}

	fonts, err := sfnt.ParseCollection(data)
	if err != nil || len(fonts) == 0 {
		return nil
	}
	var fallback *embeddedTTF
	for i, f := range fonts {
		if i >= len(offsets) || f.IsCFF() {
			continue
		}
		if _, ok := f.LookupRune('中'); !ok {
			continue
		}
		if _, ok := f.LookupRune('A'); !ok {
			continue
		}
		tbls := readSFNTTables(data, offsets[i])
		if _, hasGlyf := tbls["glyf"]; !hasGlyf {
			continue
		}
		if _, hasLoca := tbls["loca"]; !hasLoca {
			continue
		}
		upem := f.UnitsPerEm()
		if upem <= 0 {
			upem = 1000
		}
		bb := f.BBox()
		scale := 1000.0 / float64(upem)
		et := &embeddedTTF{
			data:   data,
			font:   f,
			tables: tbls,
			upem:   upem,
			ascent: int(float64(f.Ascent()) * scale),
			desc:   int(float64(f.Descent()) * scale),
			bbox:   [4]int{int(bb.X0 * scale), int(bb.Y0 * scale), int(bb.X1 * scale), int(bb.Y1 * scale)},
			psName: sanitizePSName(f.PostScriptName()),
		}
		if et.ascent <= 0 {
			et.ascent = 880
		}
		if et.desc >= 0 {
			et.desc = -120
		}
		if fallback == nil {
			fallback = et
		}
		// Prefer Simplified Chinese Regular weight (avoid Black/Heavy/Bold/Light).
		name := f.PostScriptName() + " " + f.FamilyName()
		isHeavy := strings.Contains(name, "Bold") || strings.Contains(name, "Black") ||
			strings.Contains(name, "Heavy") || strings.Contains(name, "Light") || strings.Contains(name, "Semibold")
		if (strings.Contains(name, "SC") || strings.Contains(name, "GB") || strings.Contains(name, "SimSun") || strings.Contains(name, "YaHei")) &&
			strings.Contains(name, "Regular") && !isHeavy {
			return et
		}
		if !isHeavy && (strings.Contains(name, "SC") || strings.Contains(name, "GB") || strings.Contains(name, "SimSun") || strings.Contains(name, "YaHei")) {
			fallback = et
		}
	}
	return fallback
}

func sanitizePSName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "GoteroCJK"
	}
	return b.String()
}

func readSFNTTables(data []byte, off int) map[string]rawTable {
	out := map[string]rawTable{}
	if off < 0 || off+12 > len(data) {
		return out
	}
	n := int(binary.BigEndian.Uint16(data[off+4 : off+6]))
	for i := 0; i < n; i++ {
		e := off + 12 + 16*i
		if e+16 > len(data) {
			break
		}
		tag := string(data[e : e+4])
		to := binary.BigEndian.Uint32(data[e+8 : e+12])
		tl := binary.BigEndian.Uint32(data[e+12 : e+16])
		if uint64(to)+uint64(tl) <= uint64(len(data)) {
			out[tag] = rawTable{off: to, len: tl}
		}
	}
	return out
}

func (e *embeddedTTF) rawSlice(tag string) []byte {
	t, ok := e.tables[tag]
	if !ok || t.len == 0 {
		return nil
	}
	return e.data[t.off : t.off+t.len]
}

// lookupGlyph maps a Unicode rune to its TrueType GID and 1/1000-em advance width.
func (e *embeddedTTF) lookupGlyph(r rune) (gid uint16, width1000 float64, ok bool) {
	if e == nil || e.font == nil {
		return 0, 0, false
	}
	g, found := e.font.LookupRune(r)
	if !found || g <= 0 || g > 0xFFFF {
		return 0, 0, false
	}
	adv := e.font.Advance(g)
	w := float64(adv) * 1000.0 / float64(e.upem)
	if w <= 0 {
		w = 1000
	}
	return uint16(g), w, true
}

// subsetBytes builds a standalone, Flate-ready TrueType font keeping original GIDs
// while zeroing all unused glyf outlines (and recursively retaining composite
// component GIDs). A 15 MB CJK TTC shrinks to ~50-150 KB compressed.
func (e *embeddedTTF) subsetBytes(usedGIDs map[uint16]bool) ([]byte, error) {
	headRaw := e.rawSlice("head")
	locaRaw := e.rawSlice("loca")
	glyfRaw := e.rawSlice("glyf")
	maxpRaw := e.rawSlice("maxp")
	if len(headRaw) < 54 || len(locaRaw) < 4 || len(glyfRaw) == 0 || len(maxpRaw) < 6 {
		return nil, fmt.Errorf("embedfont: missing required TrueType tables")
	}
	numGlyphs := int(binary.BigEndian.Uint16(maxpRaw[4:6]))
	locFmt := int16(binary.BigEndian.Uint16(headRaw[50:52]))
	longLoca := locFmt == 1

	locaOff := func(gid int) uint32 {
		if longLoca {
			if 4*(gid+1) > len(locaRaw) {
				return uint32(len(glyfRaw))
			}
			return binary.BigEndian.Uint32(locaRaw[4*gid : 4*gid+4])
		}
		if 2*(gid+1) > len(locaRaw) {
			return uint32(len(glyfRaw))
		}
		return uint32(binary.BigEndian.Uint16(locaRaw[2*gid:2*gid+2])) * 2
	}

	// Keep GID 0 (.notdef) plus all used GIDs and recursive composite sub-glyphs.
	keep := make(map[uint16]bool, len(usedGIDs)+8)
	keep[0] = true
	var queue []uint16
	for g := range usedGIDs {
		if int(g) < numGlyphs {
			keep[g] = true
			queue = append(queue, g)
		}
	}
	for len(queue) > 0 {
		g := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		s, end := locaOff(int(g)), locaOff(int(g)+1)
		if end <= s || int(end) > len(glyfRaw) {
			continue
		}
		gd := glyfRaw[s:end]
		if len(gd) < 10 {
			continue
		}
		nContours := int16(binary.BigEndian.Uint16(gd[0:2]))
		if nContours >= 0 {
			continue // simple glyph
		}
		// Composite glyph: parse component records to keep referenced sub-GIDs.
		pos := 10
		for pos+4 <= len(gd) {
			flags := binary.BigEndian.Uint16(gd[pos : pos+2])
			subGID := binary.BigEndian.Uint16(gd[pos+2 : pos+4])
			pos += 4
			if int(subGID) < numGlyphs && !keep[subGID] {
				keep[subGID] = true
				queue = append(queue, subGID)
			}
			if flags&0x0001 != 0 { // ARG_1_AND_2_ARE_WORDS
				pos += 4
			} else {
				pos += 2
			}
			if flags&0x0008 != 0 { // WE_HAVE_A_SCALE
				pos += 2
			} else if flags&0x0040 != 0 { // WE_HAVE_AN_X_AND_Y_SCALE
				pos += 4
			} else if flags&0x0080 != 0 { // WE_HAVE_A_TWO_BY_TWO
				pos += 8
			}
			if flags&0x0020 == 0 { // MORE_COMPONENTS
				break
			}
		}
	}

	// Build compacted glyf + new 32-bit loca table (always long format for safety).
	var newGlyf bytes.Buffer
	newLoca := make([]byte, (numGlyphs+1)*4)
	for g := 0; g < numGlyphs; g++ {
		binary.BigEndian.PutUint32(newLoca[4*g:], uint32(newGlyf.Len()))
		if !keep[uint16(g)] {
			continue
		}
		s, end := locaOff(g), locaOff(g+1)
		if end > s && int(end) <= len(glyfRaw) {
			newGlyf.Write(glyfRaw[s:end])
			// 4-byte align each glyph record.
			for newGlyf.Len()%4 != 0 {
				newGlyf.WriteByte(0)
			}
		}
	}
	binary.BigEndian.PutUint32(newLoca[4*numGlyphs:], uint32(newGlyf.Len()))
	if newGlyf.Len() == 0 {
		newGlyf.Write([]byte{0, 0, 0, 0})
	}

	// Copy head table, set indexToLocFormat = 1 (long) and zero checkSumAdjustment.
	newHead := append([]byte(nil), headRaw...)
	binary.BigEndian.PutUint32(newHead[8:12], 0)
	binary.BigEndian.PutUint16(newHead[50:52], 1)

	type outTbl struct {
		tag  string
		data []byte
	}
	tblList := []outTbl{
		{"head", newHead},
		{"loca", newLoca},
		{"glyf", newGlyf.Bytes()},
	}
	for _, tag := range []string{"hhea", "maxp", "hmtx", "OS/2", "name", "post", "cvt ", "fpgm", "prep", "cmap"} {
		if raw := e.rawSlice(tag); len(raw) > 0 {
			tblList = append(tblList, outTbl{tag: tag, data: raw})
		}
	}
	sort.Slice(tblList, func(i, j int) bool { return tblList[i].tag < tblList[j].tag })

	n := len(tblList)
	dirLen := 12 + 16*n
	offs := make([]int, n)
	cur := dirLen
	for i, t := range tblList {
		offs[i] = cur
		cur += len(t.data)
		cur += (4 - len(t.data)%4) % 4
	}
	buf := make([]byte, dirLen, cur)
	binary.BigEndian.PutUint32(buf[0:4], 0x00010000)
	binary.BigEndian.PutUint16(buf[4:6], uint16(n))
	sr, es := 1, 0
	for sr*2 <= n {
		sr *= 2
		es++
	}
	binary.BigEndian.PutUint16(buf[6:8], uint16(sr*16))
	binary.BigEndian.PutUint16(buf[8:10], uint16(es))
	binary.BigEndian.PutUint16(buf[10:12], uint16(n*16-sr*16))

	headOff := 0
	for i, t := range tblList {
		p := 12 + 16*i
		copy(buf[p:p+4], t.tag)
		binary.BigEndian.PutUint32(buf[p+4:p+8], ttfChecksum(t.data))
		binary.BigEndian.PutUint32(buf[p+8:p+12], uint32(offs[i]))
		binary.BigEndian.PutUint32(buf[p+12:p+16], uint32(len(t.data)))
		if t.tag == "head" {
			headOff = offs[i]
		}
		buf = append(buf, t.data...)
		for k := (4 - len(t.data)%4) % 4; k > 0; k-- {
			buf = append(buf, 0)
		}
	}
	binary.BigEndian.PutUint32(buf[headOff+8:headOff+12], 0xB1B0AFBA-ttfChecksum(buf))
	return buf, nil
}

func ttfChecksum(b []byte) uint32 {
	var s uint32
	for i := 0; i < len(b); i += 4 {
		var w uint32
		for k := 0; k < 4; k++ {
			w <<= 8
			if i+k < len(b) {
				w |= uint32(b[i+k])
			}
		}
		s += w
	}
	return s
}

func flateCompress(raw []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// buildToUnicodeCMap builds a PDF /ToUnicode CMap mapping 2-byte GIDs to Unicode codepoints.
func buildToUnicodeCMap(gidToRune map[uint16]rune) []byte {
	gids := make([]uint16, 0, len(gidToRune))
	for g := range gidToRune {
		gids = append(gids, g)
	}
	sort.Slice(gids, func(i, j int) bool { return gids[i] < gids[j] })

	var sb strings.Builder
	sb.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n")
	sb.WriteString("/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n")
	sb.WriteString("/CMapName /Gotero-Identity-UCS def\n/CMapType 2 def\n")
	sb.WriteString("1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")

	const chunk = 100
	for i := 0; i < len(gids); i += chunk {
		end := i + chunk
		if end > len(gids) {
			end = len(gids)
		}
		fmt.Fprintf(&sb, "%d beginbfchar\n", end-i)
		for _, g := range gids[i:end] {
			r := gidToRune[g]
			if r <= 0xFFFF {
				fmt.Fprintf(&sb, "<%04X> <%04X>\n", g, r)
			} else {
				v := r - 0x10000
				hi := 0xD800 + (v >> 10)
				lo := 0xDC00 + (v & 0x3FF)
				fmt.Fprintf(&sb, "<%04X> <%04X%04X>\n", g, hi, lo)
			}
		}
		sb.WriteString("endbfchar\n")
	}
	sb.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	return []byte(sb.String())
}

// embedSubsetFontObject writes the subsetted TrueType CIDFontType2 (/Identity-H)
// + /ToUnicode CMap + exact /W widths array into the cos.Update and returns the Type0 font Ref.
func (e *embeddedTTF) embedSubsetFontObject(u *cos.Update, gidToRune map[uint16]rune, gidWidths map[uint16]int) (cos.Ref, error) {
	used := make(map[uint16]bool, len(gidToRune))
	for g := range gidToRune {
		used[g] = true
	}
	subset, err := e.subsetBytes(used)
	if err != nil {
		return cos.Ref{}, err
	}
	compressed, err := flateCompress(subset)
	if err != nil {
		return cos.Ref{}, err
	}

	fontFileRef := u.Alloc()
	u.Set(fontFileRef, cos.NewStream(cos.Dict{
		"Length1": cos.Int(len(subset)),
		"Filter":  cos.Name("FlateDecode"),
	}, compressed))

	subName := cos.Name("GTRSUB+" + e.psName)
	descRef := u.Alloc()
	u.Set(descRef, cos.Dict{
		"Type":        cos.Name("FontDescriptor"),
		"FontName":    subName,
		"Flags":       cos.Int(4),
		"FontBBox":    cos.Array{cos.Int(e.bbox[0]), cos.Int(e.bbox[1]), cos.Int(e.bbox[2]), cos.Int(e.bbox[3])},
		"ItalicAngle": cos.Int(0),
		"Ascent":      cos.Int(e.ascent),
		"Descent":     cos.Int(e.desc),
		"CapHeight":   cos.Int(e.ascent),
		"StemV":       cos.Int(80),
		"FontFile2":   fontFileRef,
	})

	// Build exact /W widths array: [ gid [w] ... ]
	gids := make([]uint16, 0, len(gidWidths))
	for g := range gidWidths {
		gids = append(gids, g)
	}
	sort.Slice(gids, func(i, j int) bool { return gids[i] < gids[j] })
	wArr := make(cos.Array, 0, len(gids)*2)
	for _, g := range gids {
		wArr = append(wArr, cos.Int(g), cos.Array{cos.Int(gidWidths[g])})
	}

	cidRef := u.Alloc()
	u.Set(cidRef, cos.Dict{
		"Type":     cos.Name("Font"),
		"Subtype":  cos.Name("CIDFontType2"),
		"BaseFont": subName,
		"CIDSystemInfo": cos.Dict{
			"Registry":   cos.String("Adobe"),
			"Ordering":   cos.String("Identity"),
			"Supplement": cos.Int(0),
		},
		"FontDescriptor": descRef,
		"CIDToGIDMap":    cos.Name("Identity"),
		"DW":             cos.Int(1000),
		"W":              wArr,
	})

	toUniRaw := buildToUnicodeCMap(gidToRune)
	toUniRef := u.Alloc()
	if z, zErr := flateCompress(toUniRaw); zErr == nil {
		u.Set(toUniRef, cos.NewStream(cos.Dict{"Filter": cos.Name("FlateDecode")}, z))
	} else {
		u.Set(toUniRef, cos.NewStream(cos.Dict{}, toUniRaw))
	}

	type0Ref := u.Alloc()
	u.Set(type0Ref, cos.Dict{
		"Type":            cos.Name("Font"),
		"Subtype":         cos.Name("Type0"),
		"BaseFont":        subName,
		"Encoding":        cos.Name("Identity-H"),
		"DescendantFonts": cos.Array{cidRef},
		"ToUnicode":       toUniRef,
	})
	return type0Ref, nil
}
