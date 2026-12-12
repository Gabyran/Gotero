package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	cfbfSectorSize     = 512
	cfbfMiniSectorSize = 64
	cfbfMiniCutoff     = 4096
	cfbfFreeSect       = 0xFFFFFFFF
	cfbfEndOfChain     = 0xFFFFFFFE
	cfbfFATSect        = 0xFFFFFFFD
	cfbfNoStream       = 0xFFFFFFFF

	goteroProjectID = "{6B8B7C2D-8E4F-4A1B-9C5D-3E2F1A0B9C8D}"
)

const thisDocumentSource = "Attribute VB_Name = \"ThisDocument\"\r\n" +
	"Attribute VB_Base = \"0{00020906-0000-0000-C000-000000000046}\"\r\n" +
	"Attribute VB_GlobalNameSpace = False\r\n" +
	"Attribute VB_Creatable = False\r\n" +
	"Attribute VB_PredeclaredId = True\r\n" +
	"Attribute VB_Exposed = True\r\n" +
	"Attribute VB_TemplateDerived = False\r\n" +
	"Attribute VB_Customizable = True\r\n"

var goteroMacroNames = []string{
	"GoteroAddEditCitation",
	"GoteroInsertCitation",
	"GoteroEditCitation",
	"GoteroAddNote",
	"GoteroInsertBibliography",
	"GoteroEditBibliography",
	"GoteroAddEditBibliography",
	"GoteroRefresh",
	"GoteroRemoveCodes",
	"GoteroSetDocPrefs",
}

func main() {
	root, err := findRepoRoot()
	if err != nil {
		fatal(err)
	}
	assetsDir := filepath.Join(root, "internal", "wordint", "assets")
	winDir := filepath.Join(assetsDir, "wordwin")
	zoteroDotmPath := filepath.Join(assetsDir, "Zotero.dotm")
	basPath := filepath.Join(winDir, "Gotero.bas")
	ribbonPath := filepath.Join(winDir, "customUI.xml")
	outPath := filepath.Join(winDir, "Gotero.dotm")

	basRaw, err := os.ReadFile(basPath)
	if err != nil {
		fatal(err)
	}
	ribbonRaw, err := os.ReadFile(ribbonPath)
	if err != nil {
		fatal(err)
	}
	baseParts, err := readZipParts(zoteroDotmPath)
	if err != nil {
		fatal(err)
	}

	goteroSrc := normalizeCRLF(basRaw)
	vbaBin := buildVBAProjectBin(goteroSrc)

	parts := map[string][]byte{}
	keepFromBase := []string{
		"_rels/.rels",
		"word/_rels/document.xml.rels",
		"word/_rels/vbaProject.bin.rels",
		"word/document.xml",
		"word/styles.xml",
		"word/settings.xml",
		"word/webSettings.xml",
		"word/fontTable.xml",
		"word/theme/theme1.xml",
		"customUI/_rels/customUI.xml.rels",
		"customUI/images/addEditZoteroCitation.png",
		"customUI/images/addEditZoteroBibliography.png",
		"customUI/images/addZoteroNote.png",
		"customUI/images/zoteroRefresh.png",
		"customUI/images/zoteroRemoveCodes.png",
		"customUI/images/zoteroDocPrefs.png",
		"customUI/images/addZoteroAnnotation.png",
		"customUI/images/zoteroCitationExplorer.png",
		"customUI/images/zoteroz16.png",
	}
	for _, name := range keepFromBase {
		raw, ok := baseParts[name]
		if !ok {
			fatal(fmt.Errorf("base template missing %s", name))
		}
		parts[name] = raw
	}

	parts["[Content_Types].xml"] = []byte(buildContentTypesXML())
	parts["docProps/core.xml"] = []byte(buildCoreXML())
	parts["docProps/app.xml"] = []byte(buildAppXML())
	parts["word/vbaData.xml"] = []byte(buildVBADataXML())
	parts["word/vbaProject.bin"] = vbaBin
	parts["customUI/customUI.xml"] = ribbonRaw

	outBytes, err := writeDeterministicZip(parts)
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(outPath, outBytes, 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", outPath, len(outBytes))
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "buildworddotm: %v\n", err)
	os.Exit(1)
}

func findRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found")
		}
		dir = parent
	}
}

func readZipParts(path string) (map[string][]byte, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	parts := make(map[string][]byte, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		parts[f.Name] = raw
	}
	return parts, nil
}

func writeDeterministicZip(parts map[string][]byte) ([]byte, error) {
	names := make([]string, 0, len(parts))
	for name := range parts {
		names = append(names, name)
	}
	sort.Strings(names)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	fixedTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range names {
		hdr := &zip.FileHeader{
			Name:     name,
			Method:   zip.Deflate,
			Modified: fixedTime,
		}
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(parts[name]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func normalizeCRLF(data []byte) []byte {
	lf := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(lf, []byte("\n"), []byte("\r\n"))
}

func buildContentTypesXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\r\n" +
		`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="bin" ContentType="application/vnd.ms-office.vbaProject"/>` +
		`<Default Extension="png" ContentType="image/png"/>` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Override PartName="/word/document.xml" ContentType="application/vnd.ms-word.template.macroEnabledTemplate.main+xml"/>` +
		`<Override PartName="/word/vbaData.xml" ContentType="application/vnd.ms-word.vbaData+xml"/>` +
		`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
		`<Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/>` +
		`<Override PartName="/word/webSettings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.webSettings+xml"/>` +
		`<Override PartName="/word/fontTable.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.fontTable+xml"/>` +
		`<Override PartName="/word/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>` +
		`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>` +
		`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>` +
		`</Types>`
}

func buildCoreXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\r\n" +
		`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
		`xmlns:dc="http://purl.org/dc/elements/1.1/" ` +
		`xmlns:dcterms="http://purl.org/dc/terms/" ` +
		`xmlns:dcmitype="http://purl.org/dc/dcmitype/" ` +
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<dc:title>Gotero Word Integration</dc:title>` +
		`<dc:creator>Gotero</dc:creator>` +
		`<cp:lastModifiedBy>Gotero</cp:lastModifiedBy>` +
		`<cp:revision>1</cp:revision>` +
		`<dcterms:created xsi:type="dcterms:W3CDTF">2026-01-01T00:00:00Z</dcterms:created>` +
		`<dcterms:modified xsi:type="dcterms:W3CDTF">2026-01-01T00:00:00Z</dcterms:modified>` +
		`</cp:coreProperties>`
}

func buildAppXML() string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\r\n" +
		`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties" ` +
		`xmlns:vt="http://schemas.openxmlformats.org/officeDocument/2006/docPropsVTypes">` +
		`<Template>Gotero.dotm</Template>` +
		`<TotalTime>0</TotalTime>` +
		`<Pages>1</Pages>` +
		`<Words>0</Words>` +
		`<Characters>0</Characters>` +
		`<Application>Microsoft Office Word</Application>` +
		`<DocSecurity>0</DocSecurity>` +
		`<Lines>0</Lines>` +
		`<Paragraphs>0</Paragraphs>` +
		`<ScaleCrop>false</ScaleCrop>` +
		`<Company>Gotero</Company>` +
		`<LinksUpToDate>false</LinksUpToDate>` +
		`<CharactersWithSpaces>0</CharactersWithSpaces>` +
		`<SharedDoc>false</SharedDoc>` +
		`<HyperlinksChanged>false</HyperlinksChanged>` +
		`<AppVersion>16.0000</AppVersion>` +
		`</Properties>`
}

func buildVBADataXML() string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\r\n")
	b.WriteString(`<wne:vbaSuppData xmlns:wne="http://schemas.microsoft.com/office/word/2006/wordml"><wne:mcds>`)
	for _, name := range goteroMacroNames {
		upper := strings.ToUpper("PROJECT.GOTERO." + name)
		mixed := "Project.Gotero." + name
		fmt.Fprintf(&b, `<wne:mcd wne:macroName="%s" wne:name="%s" wne:bEncrypt="00" wne:cmg="56"/>`, upper, mixed)
	}
	b.WriteString(`</wne:mcds></wne:vbaSuppData>`)
	return b.String()
}

func buildVBAProjectBin(goteroSrc []byte) []byte {
	vbaProjectStream := []byte{0xCC, 0x61, 0xFF, 0xFF, 0x00, 0x00, 0x00}
	dirStream := compressOVBA(buildDirStream())
	thisDocStream := compressOVBA([]byte(thisDocumentSource))
	goteroStream := compressOVBA(goteroSrc)
	projectStream := []byte(buildProjectStream())
	projectWMStream := buildProjectWMStream([]string{"ThisDocument", "Gotero"})

	root := &cfbfNode{
		name:  "Root Entry",
		etype: 5,
		children: []*cfbfNode{
			{
				name:  "VBA",
				etype: 1,
				children: []*cfbfNode{
					{name: "_VBA_PROJECT", etype: 2, data: vbaProjectStream},
					{name: "dir", etype: 2, data: dirStream},
					{name: "ThisDocument", etype: 2, data: thisDocStream},
					{name: "Gotero", etype: 2, data: goteroStream},
				},
			},
			{name: "PROJECT", etype: 2, data: projectStream},
			{name: "PROJECTwm", etype: 2, data: projectWMStream},
		},
	}
	return writeCFBF(root)
}

func buildProjectStream() string {
	cmg := encryptOVBA(goteroProjectID, []byte{0x00, 0x00, 0x00, 0x00}, 0x02)
	dpb := encryptOVBA(goteroProjectID, []byte{0x00}, 0x04)
	gc := encryptOVBA(goteroProjectID, []byte{0xFF}, 0x06)

	lines := []string{
		fmt.Sprintf(`ID="%s"`, goteroProjectID),
		"Document=ThisDocument/&H00000000",
		"Module=Gotero",
		`Name="Project"`,
		`HelpContextID="0"`,
		`VersionCompatible32="393222000"`,
		fmt.Sprintf(`CMG="%s"`, cmg),
		fmt.Sprintf(`DPB="%s"`, dpb),
		fmt.Sprintf(`GC="%s"`, gc),
		"",
		"[Host Extender Info]",
		"&H00000001={3832D640-CF90-11CF-8E43-00A0C911005A};VBE;&H00000000",
		"",
		"[Workspace]",
		"ThisDocument=0, 0, 0, 0, C",
		"Gotero=0, 0, 0, 0, C",
		"",
	}
	return strings.Join(lines, "\r\n")
}

func encryptOVBA(projectID string, data []byte, seed byte) string {
	var projKey byte
	for _, b := range []byte(projectID) {
		projKey += b
	}
	const version byte = 2
	verEnc := seed ^ version
	keyEnc := seed ^ projKey
	ignoredLen := int((seed & 6) / 2)

	plain := make([]byte, 0, ignoredLen+4+len(data))
	for i := 0; i < ignoredLen; i++ {
		plain = append(plain, byte(i+1))
	}
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(data)))
	plain = append(plain, lenBuf[:]...)
	plain = append(plain, data...)

	out := make([]byte, 0, 3+len(plain))
	out = append(out, seed, verEnc, keyEnc)

	unenc1 := projKey
	enc1 := keyEnc
	enc2 := verEnc
	for _, u := range plain {
		enc := u ^ byte(int(enc2)+int(unenc1))
		out = append(out, enc)
		enc2 = enc1
		enc1 = enc
		unenc1 = u
	}
	return strings.ToUpper(hex.EncodeToString(out))
}

func buildProjectWMStream(modules []string) []byte {
	var buf bytes.Buffer
	for _, m := range modules {
		buf.WriteString(m)
		buf.WriteByte(0)
		buf.Write(encodeUTF16LE(m))
		buf.Write([]byte{0, 0})
	}
	buf.Write([]byte{0, 0})
	return buf.Bytes()
}

func buildDirStream() []byte {
	var b bytes.Buffer
	writeRec := func(id uint16, payload []byte) {
		_ = binary.Write(&b, binary.LittleEndian, id)
		_ = binary.Write(&b, binary.LittleEndian, uint32(len(payload)))
		b.Write(payload)
	}
	writeU32 := func(id uint16, v uint32) {
		var p [4]byte
		binary.LittleEndian.PutUint32(p[:], v)
		writeRec(id, p[:])
	}
	writeU16 := func(id uint16, v uint16) {
		var p [2]byte
		binary.LittleEndian.PutUint16(p[:], v)
		writeRec(id, p[:])
	}

	writeU32(0x0001, 1)
	writeU32(0x0002, 0x00000409)
	writeU32(0x0014, 0x00000409)
	writeU16(0x0003, 1252)
	writeRec(0x0004, []byte("Project"))
	writeRec(0x0005, nil)
	writeRec(0x0040, nil)
	writeRec(0x0006, nil)
	writeRec(0x003D, nil)
	writeU32(0x0007, 0)
	writeU32(0x0008, 0)
	_ = binary.Write(&b, binary.LittleEndian, uint16(0x0009))
	_ = binary.Write(&b, binary.LittleEndian, uint32(4))
	_ = binary.Write(&b, binary.LittleEndian, uint32(1))
	_ = binary.Write(&b, binary.LittleEndian, uint16(0))
	writeRec(0x000C, nil)
	writeRec(0x003C, nil)

	writeRef := func(name, libid string) {
		writeRec(0x0016, []byte(name))
		writeRec(0x003E, encodeUTF16LE(name))
		var rp bytes.Buffer
		_ = binary.Write(&rp, binary.LittleEndian, uint32(len(libid)))
		rp.WriteString(libid)
		_ = binary.Write(&rp, binary.LittleEndian, uint32(0))
		_ = binary.Write(&rp, binary.LittleEndian, uint16(0))
		writeRec(0x000D, rp.Bytes())
	}
	writeRef("stdole", `*\G{00020430-0000-0000-C000-000000000046}#2.0#0#C:\Windows\System32\stdole2.tlb#OLE Automation`)
	writeRef("Office", `*\G{2DF8D04C-5BFA-101B-BDE5-00AA0044DE52}#2.0#0#C:\Program Files\Common Files\Microsoft Shared\OFFICE16\MSO.DLL#Microsoft Office 16.0 Object Library`)

	writeU16(0x000F, 2)
	writeU16(0x0013, 0xFFFF)

	writeMod := func(name string, modType uint16) {
		u := encodeUTF16LE(name)
		writeRec(0x0019, []byte(name))
		writeRec(0x0047, u)
		writeRec(0x001A, []byte(name))
		writeRec(0x0032, u)
		writeRec(0x001C, nil)
		writeRec(0x0048, nil)
		writeU32(0x0031, 0)
		writeU32(0x001E, 0)
		writeU16(0x002C, 0xFFFF)
		writeRec(modType, nil)
		writeRec(0x002B, nil)
	}
	writeMod("ThisDocument", 0x0022)
	writeMod("Gotero", 0x0021)

	writeRec(0x0010, nil)
	return b.Bytes()
}

func compressOVBA(data []byte) []byte {
	var out bytes.Buffer
	out.WriteByte(0x01)
	for pos := 0; pos < len(data); pos += 4096 {
		end := pos + 4096
		if end > len(data) {
			end = len(data)
		}
		chunk := data[pos:end]
		comp := compressOVBAChunk(chunk)
		if len(comp) <= 4096 {
			hdr := uint16(0xB000) | uint16(len(comp)-1)
			_ = binary.Write(&out, binary.LittleEndian, hdr)
			out.Write(comp)
			continue
		}
		raw := make([]byte, 4096)
		copy(raw, chunk)
		hdr := uint16(0x3FFF)
		_ = binary.Write(&out, binary.LittleEndian, hdr)
		out.Write(raw)
	}
	return out.Bytes()
}

func compressOVBAChunk(chunk []byte) []byte {
	var out bytes.Buffer
	i := 0
	for i < len(chunk) {
		var flags byte
		var tokens bytes.Buffer
		for bit := uint(0); bit < 8 && i < len(chunk); bit++ {
			off, length := findOVBAMatch(chunk, i)
			if length >= 3 {
				flags |= 1 << bit
				bitCount := ovbaBitCount(i)
				tok := uint16((off-1)<<(16-bitCount)) | uint16(length-3)
				_ = binary.Write(&tokens, binary.LittleEndian, tok)
				i += length
			} else {
				tokens.WriteByte(chunk[i])
				i++
			}
		}
		out.WriteByte(flags)
		out.Write(tokens.Bytes())
	}
	return out.Bytes()
}

func ovbaBitCount(diff int) uint {
	bc := uint(4)
	for (1 << bc) < diff {
		bc++
	}
	return bc
}

func findOVBAMatch(chunk []byte, pos int) (int, int) {
	if pos == 0 || pos+3 > len(chunk) {
		return 0, 0
	}
	bitCount := ovbaBitCount(pos)
	maxLen := int(uint16(0xFFFF)>>bitCount) + 3
	maxOff := 1 << bitCount
	if maxOff > pos {
		maxOff = pos
	}
	rem := len(chunk) - pos
	if maxLen > rem {
		maxLen = rem
	}
	bestOff, bestLen := 0, 0
	for cand := pos - 1; cand >= pos-maxOff; cand-- {
		if chunk[cand] != chunk[pos] {
			continue
		}
		l := 1
		for l < maxLen && chunk[cand+l] == chunk[pos+l] {
			l++
		}
		if l > bestLen {
			bestLen = l
			bestOff = pos - cand
			if bestLen == maxLen {
				break
			}
		}
	}
	if bestLen < 3 {
		return 0, 0
	}
	return bestOff, bestLen
}

func encodeUTF16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, len(u)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], v)
	}
	return out
}

type cfbfNode struct {
	name     string
	etype    byte
	data     []byte
	children []*cfbfNode

	id    uint32
	color byte
	left  uint32
	right uint32
	child uint32
	start uint32
	size  uint32
}

func cfbfNameCompare(a, b string) int {
	ua := utf16.Encode([]rune(strings.ToUpper(a)))
	ub := utf16.Encode([]rune(strings.ToUpper(b)))
	if len(ua) != len(ub) {
		if len(ua) < len(ub) {
			return -1
		}
		return 1
	}
	for i := range ua {
		if ua[i] != ub[i] {
			if ua[i] < ub[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func buildBalancedRB(nodes []*cfbfNode) uint32 {
	if len(nodes) == 0 {
		return cfbfNoStream
	}
	sort.Slice(nodes, func(i, j int) bool {
		return cfbfNameCompare(nodes[i].name, nodes[j].name) < 0
	})
	maxDepth := 0
	var measure func(lo, hi, depth int)
	measure = func(lo, hi, depth int) {
		if lo > hi {
			return
		}
		if depth > maxDepth {
			maxDepth = depth
		}
		mid := (lo + hi) / 2
		measure(lo, mid-1, depth+1)
		measure(mid+1, hi, depth+1)
	}
	measure(0, len(nodes)-1, 0)
	full := len(nodes) == (1<<(maxDepth+1))-1

	var build func(lo, hi, depth int) uint32
	build = func(lo, hi, depth int) uint32 {
		if lo > hi {
			return cfbfNoStream
		}
		mid := (lo + hi) / 2
		n := nodes[mid]
		n.left = build(lo, mid-1, depth+1)
		n.right = build(mid+1, hi, depth+1)
		if !full && depth == maxDepth && depth > 0 {
			n.color = 0
		} else {
			n.color = 1
		}
		return n.id
	}
	return build(0, len(nodes)-1, 0)
}

func writeCFBF(root *cfbfNode) []byte {
	var all []*cfbfNode
	var collect func(n *cfbfNode)
	collect = func(n *cfbfNode) {
		n.id = uint32(len(all))
		n.left = cfbfNoStream
		n.right = cfbfNoStream
		n.child = cfbfNoStream
		n.color = 1
		all = append(all, n)
		for _, c := range n.children {
			collect(c)
		}
	}
	collect(root)

	for _, n := range all {
		if len(n.children) > 0 {
			n.child = buildBalancedRB(n.children)
		}
	}

	var sectors [][]byte
	var fat []uint32
	allocSector := func(content []byte) uint32 {
		sec := make([]byte, cfbfSectorSize)
		copy(sec, content)
		id := uint32(len(sectors))
		sectors = append(sectors, sec)
		fat = append(fat, cfbfEndOfChain)
		return id
	}
	allocChain := func(data []byte) uint32 {
		if len(data) == 0 {
			return cfbfEndOfChain
		}
		var first, prev uint32
		for off := 0; off < len(data); off += cfbfSectorSize {
			end := off + cfbfSectorSize
			if end > len(data) {
				end = len(data)
			}
			id := allocSector(data[off:end])
			if off == 0 {
				first = id
			} else {
				fat[prev] = id
			}
			prev = id
		}
		return first
	}

	var miniStream []byte
	var miniFAT []uint32
	for _, n := range all {
		if n.etype != 2 {
			continue
		}
		n.size = uint32(len(n.data))
		if len(n.data) == 0 {
			n.start = cfbfEndOfChain
			continue
		}
		if len(n.data) < cfbfMiniCutoff {
			firstMini := uint32(len(miniFAT))
			for off := 0; off < len(n.data); off += cfbfMiniSectorSize {
				end := off + cfbfMiniSectorSize
				if end > len(n.data) {
					end = len(n.data)
				}
				var block [cfbfMiniSectorSize]byte
				copy(block[:], n.data[off:end])
				miniStream = append(miniStream, block[:]...)
				cur := uint32(len(miniFAT))
				if end < len(n.data) {
					miniFAT = append(miniFAT, cur+1)
				} else {
					miniFAT = append(miniFAT, cfbfEndOfChain)
				}
			}
			n.start = firstMini
		} else {
			n.start = allocChain(n.data)
		}
	}

	firstMiniFAT := uint32(cfbfEndOfChain)
	numMiniFATSectors := uint32(0)
	if len(miniStream) > 0 {
		root.start = allocChain(miniStream)
		root.size = uint32(len(miniStream))
		padded := ((len(miniFAT) + 127) / 128) * 128
		mfBytes := make([]byte, padded*4)
		for i := 0; i < padded; i++ {
			v := uint32(cfbfFreeSect)
			if i < len(miniFAT) {
				v = miniFAT[i]
			}
			binary.LittleEndian.PutUint32(mfBytes[i*4:i*4+4], v)
		}
		firstMiniFAT = allocChain(mfBytes)
		numMiniFATSectors = uint32(padded / 128)
	} else {
		root.start = cfbfEndOfChain
	}

	dirEntriesPerSector := cfbfSectorSize / 128
	dirSectors := (len(all) + dirEntriesPerSector - 1) / dirEntriesPerSector
	dirBytes := make([]byte, dirSectors*cfbfSectorSize)
	for i, n := range all {
		e := dirBytes[i*128 : (i+1)*128]
		u := encodeUTF16LE(n.name)
		copy(e[:len(u)], u)
		binary.LittleEndian.PutUint16(e[64:66], uint16(len(u)+2))
		e[66] = n.etype
		e[67] = n.color
		binary.LittleEndian.PutUint32(e[68:72], n.left)
		binary.LittleEndian.PutUint32(e[72:76], n.right)
		binary.LittleEndian.PutUint32(e[76:80], n.child)
		binary.LittleEndian.PutUint32(e[116:120], n.start)
		binary.LittleEndian.PutUint32(e[120:124], n.size)
	}
	for i := len(all); i < dirSectors*dirEntriesPerSector; i++ {
		e := dirBytes[i*128 : (i+1)*128]
		binary.LittleEndian.PutUint32(e[68:72], cfbfNoStream)
		binary.LittleEndian.PutUint32(e[72:76], cfbfNoStream)
		binary.LittleEndian.PutUint32(e[76:80], cfbfNoStream)
	}
	firstDir := allocChain(dirBytes)

	fatSectorIDs := []uint32{}
	for {
		needed := (len(fat) + len(fatSectorIDs) + 127) / 128
		if needed == len(fatSectorIDs) {
			break
		}
		id := uint32(len(sectors))
		sectors = append(sectors, make([]byte, cfbfSectorSize))
		fat = append(fat, cfbfFATSect)
		fatSectorIDs = append(fatSectorIDs, id)
	}
	for idx, secID := range fatSectorIDs {
		sec := sectors[secID]
		for j := 0; j < 128; j++ {
			pos := idx*128 + j
			v := uint32(cfbfFreeSect)
			if pos < len(fat) {
				v = fat[pos]
			}
			binary.LittleEndian.PutUint32(sec[j*4:j*4+4], v)
		}
	}

	hdr := make([]byte, cfbfSectorSize)
	copy(hdr[0:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1})
	binary.LittleEndian.PutUint16(hdr[24:26], 0x003E)
	binary.LittleEndian.PutUint16(hdr[26:28], 0x0003)
	binary.LittleEndian.PutUint16(hdr[28:30], 0xFFFE)
	binary.LittleEndian.PutUint16(hdr[30:32], 0x0009)
	binary.LittleEndian.PutUint16(hdr[32:34], 0x0006)
	binary.LittleEndian.PutUint32(hdr[44:48], uint32(len(fatSectorIDs)))
	binary.LittleEndian.PutUint32(hdr[48:52], firstDir)
	binary.LittleEndian.PutUint32(hdr[56:60], cfbfMiniCutoff)
	binary.LittleEndian.PutUint32(hdr[60:64], firstMiniFAT)
	binary.LittleEndian.PutUint32(hdr[64:68], numMiniFATSectors)
	binary.LittleEndian.PutUint32(hdr[68:72], cfbfEndOfChain)
	for i := 0; i < 109; i++ {
		v := uint32(cfbfFreeSect)
		if i < len(fatSectorIDs) {
			v = fatSectorIDs[i]
		}
		binary.LittleEndian.PutUint32(hdr[76+i*4:80+i*4], v)
	}

	out := make([]byte, 0, (1+len(sectors))*cfbfSectorSize)
	out = append(out, hdr...)
	for _, s := range sectors {
		out = append(out, s...)
	}
	return out
}
