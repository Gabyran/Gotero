package wordint

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestWinEmbeddedTemplatePresent(t *testing.T) {
	tmpl, ok := winTemplateBytes()
	if !ok || len(tmpl) == 0 {
		t.Fatal("未内嵌 Windows 版 Word 插件模板 Gotero.dotm")
	}
	dirs := winInstallTestDirs(t)
	if err := winInstallDirs(dirs, tmpl); err != nil {
		t.Fatalf("安装内嵌模板失败：%v", err)
	}
	st := winInstallCheck(true, dirs, tmpl, true)
	if !st.WordFound || !st.Installed || st.Outdated {
		t.Fatalf("安装内嵌模板后状态不对：%+v", st)
	}
	if err := winUninstallDirs(dirs); err != nil {
		t.Fatalf("卸载内嵌模板失败：%v", err)
	}
	for _, dir := range dirs {
		if _, err := os.Stat(winTemplatePath(dir)); !os.IsNotExist(err) {
			t.Fatalf("卸载后 %s 仍存在", winTemplatePath(dir))
		}
	}
}

func TestWinEmbeddedDotmStructure(t *testing.T) {
	tmpl, ok := winTemplateBytes()
	if !ok {
		t.Fatal("未内嵌 Gotero.dotm")
	}
	zr, err := zip.NewReader(bytes.NewReader(tmpl), int64(len(tmpl)))
	if err != nil {
		t.Fatalf("Gotero.dotm 不是有效 ZIP：%v", err)
	}
	parts := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("打开 %s 失败：%v", f.Name, err)
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("读取 %s 失败：%v", f.Name, err)
		}
		parts[f.Name] = raw
	}

	required := []string{
		"[Content_Types].xml",
		"_rels/.rels",
		"word/document.xml",
		"word/_rels/document.xml.rels",
		"word/vbaProject.bin",
		"word/_rels/vbaProject.bin.rels",
		"word/vbaData.xml",
		"customUI/customUI.xml",
		"customUI/_rels/customUI.xml.rels",
		"docProps/core.xml",
		"docProps/app.xml",
	}
	for _, name := range required {
		if len(parts[name]) == 0 {
			t.Fatalf("Gotero.dotm 缺少必需部件 %s", name)
		}
	}

	ct := string(parts["[Content_Types].xml"])
	for _, want := range []string{
		"application/vnd.ms-word.template.macroEnabledTemplate.main+xml",
		"application/vnd.ms-office.vbaProject",
		"application/vnd.ms-word.vbaData+xml",
		`ContentType="image/png"`,
	} {
		if !strings.Contains(ct, want) {
			t.Fatalf("[Content_Types].xml 缺少 %q", want)
		}
	}

	rootRels := string(parts["_rels/.rels"])
	for _, want := range []string{
		"http://schemas.microsoft.com/office/2006/relationships/ui/extensibility",
		`Target="customUI/customUI.xml"`,
		`Target="word/document.xml"`,
	} {
		if !strings.Contains(rootRels, want) {
			t.Fatalf("_rels/.rels 缺少 %q", want)
		}
	}

	docRels := string(parts["word/_rels/document.xml.rels"])
	if !strings.Contains(docRels, `Target="vbaProject.bin"`) {
		t.Fatal("word/_rels/document.xml.rels 未引用 vbaProject.bin")
	}
	vbaRels := string(parts["word/_rels/vbaProject.bin.rels"])
	if !strings.Contains(vbaRels, `Target="vbaData.xml"`) {
		t.Fatal("word/_rels/vbaProject.bin.rels 未引用 vbaData.xml")
	}

	vbaData := string(parts["word/vbaData.xml"])
	for _, want := range []string{
		"PROJECT.GOTERO.GOTEROADDEDITCITATION",
		"PROJECT.GOTERO.GOTEROINSERTCITATION",
		"PROJECT.GOTERO.GOTEROADDNOTE",
		"PROJECT.GOTERO.GOTEROADDEDITBIBLIOGRAPHY",
		"PROJECT.GOTERO.GOTEROREFRESH",
		"PROJECT.GOTERO.GOTEROREMOVECODES",
		"PROJECT.GOTERO.GOTEROSETDOCPREFS",
	} {
		if !strings.Contains(vbaData, want) {
			t.Fatalf("word/vbaData.xml 缺少宏声明 %q", want)
		}
	}

	ribbonAsset, ok := winRibbonXML()
	if !ok {
		t.Fatal("缺少 customUI.xml 源码")
	}
	if !bytes.Equal(parts["customUI/customUI.xml"], ribbonAsset) {
		t.Fatal("Gotero.dotm 内的 customUI/customUI.xml 与源码不一致")
	}

	type testRel struct {
		ID     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	}
	type testRels struct {
		Rels []testRel `xml:"Relationship"`
	}
	var uiRels testRels
	if err := xml.Unmarshal(parts["customUI/_rels/customUI.xml.rels"], &uiRels); err != nil {
		t.Fatalf("解析 customUI/_rels/customUI.xml.rels 失败：%v", err)
	}
	imgTargets := map[string]string{}
	for _, r := range uiRels.Rels {
		imgTargets[r.ID] = path.Join("customUI", r.Target)
	}

	vbaSrcBytes, ok := winVBASource()
	if !ok {
		t.Fatal("缺少 Gotero.bas 源码")
	}
	vbaSrc := string(vbaSrcBytes)

	type testButton struct {
		ID       string `xml:"id,attr"`
		Image    string `xml:"image,attr"`
		OnAction string `xml:"onAction,attr"`
	}
	type testGroup struct {
		Buttons []testButton `xml:"button"`
	}
	type testTab struct {
		Label  string      `xml:"label,attr"`
		Groups []testGroup `xml:"group"`
	}
	type testCustomUI struct {
		XMLName xml.Name `xml:"http://schemas.microsoft.com/office/2006/01/customui customUI"`
		Tabs    []testTab `xml:"ribbon>tabs>tab"`
	}
	var ui testCustomUI
	if err := xml.Unmarshal(parts["customUI/customUI.xml"], &ui); err != nil {
		t.Fatalf("解析 customUI.xml 失败：%v", err)
	}
	if len(ui.Tabs) != 1 || ui.Tabs[0].Label != "Gotero" {
		t.Fatalf("Ribbon 选项卡不对：%+v", ui.Tabs)
	}
	btnCount := 0
	for _, g := range ui.Tabs[0].Groups {
		for _, b := range g.Buttons {
			btnCount++
			if !strings.HasPrefix(b.OnAction, "Gotero.") {
				t.Fatalf("按钮 %s 的 onAction 应指向 Gotero 模块：%q", b.ID, b.OnAction)
			}
			fn := strings.TrimPrefix(b.OnAction, "Gotero.")
			wantSig := "Public Sub " + fn + "(control As IRibbonControl)"
			if !strings.Contains(vbaSrc, wantSig) {
				t.Fatalf("按钮 %s 的回调 %q 缺少签名 %q", b.ID, b.OnAction, wantSig)
			}
			if b.Image != "" {
				imgPath, found := imgTargets[b.Image]
				if !found {
					t.Fatalf("按钮 %s 引用的图标 %q 未在 customUI.xml.rels 中声明", b.ID, b.Image)
				}
				png := parts[imgPath]
				if len(png) < 8 || !bytes.Equal(png[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
					t.Fatalf("图标 %s 不是有效 PNG（%d 字节）", imgPath, len(png))
				}
			}
		}
	}
	if btnCount < 7 {
		t.Fatalf("Ribbon 按钮过少：%d", btnCount)
	}
}

type testCFBFEntry struct {
	name  string
	etype byte
	color byte
	left  uint32
	right uint32
	child uint32
	start uint32
	size  uint32
}

func testParseCFBF(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	if len(data) < 512 || !bytes.Equal(data[:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
		t.Fatal("vbaProject.bin 不是有效 OLE2 Compound File")
	}
	if got := binary.LittleEndian.Uint16(data[26:28]); got != 3 {
		t.Fatalf("CFBF MajorVersion = %d，应为 3", got)
	}
	if got := binary.LittleEndian.Uint16(data[30:32]); got != 9 {
		t.Fatalf("CFBF SectorShift = %d，应为 9", got)
	}
	if got := binary.LittleEndian.Uint16(data[32:34]); got != 6 {
		t.Fatalf("CFBF MiniSectorShift = %d，应为 6", got)
	}
	const sectorSize = 512
	const miniSectorSize = 64
	const noStream = 0xFFFFFFFF
	const endOfChain = 0xFFFFFFFE

	firstDir := binary.LittleEndian.Uint32(data[48:52])
	miniCutoff := binary.LittleEndian.Uint32(data[56:60])
	firstMiniFAT := binary.LittleEndian.Uint32(data[60:64])

	var fat []uint32
	for i := 0; i < 109; i++ {
		sec := binary.LittleEndian.Uint32(data[76+i*4 : 80+i*4])
		if sec >= 0xFFFFFFFC {
			break
		}
		off := int(sec+1) * sectorSize
		if off+sectorSize > len(data) {
			t.Fatalf("FAT 扇区 %d 越界", sec)
		}
		for j := 0; j < sectorSize/4; j++ {
			fat = append(fat, binary.LittleEndian.Uint32(data[off+j*4:off+j*4+4]))
		}
	}

	readChain := func(start uint32) []byte {
		var out []byte
		seen := map[uint32]bool{}
		for s := start; s < endOfChain; {
			if seen[s] {
				t.Fatalf("FAT 链成环：%d", s)
			}
			seen[s] = true
			off := int(s+1) * sectorSize
			if off+sectorSize > len(data) {
				t.Fatalf("扇区 %d 越界", s)
			}
			out = append(out, data[off:off+sectorSize]...)
			if int(s) >= len(fat) {
				t.Fatalf("FAT 索引 %d 越界", s)
			}
			s = fat[s]
		}
		return out
	}

	dirBytes := readChain(firstDir)
	var entries []testCFBFEntry
	for off := 0; off+128 <= len(dirBytes); off += 128 {
		e := dirBytes[off : off+128]
		nlen := int(binary.LittleEndian.Uint16(e[64:66]))
		var name string
		if nlen >= 2 && nlen <= 64 {
			u := make([]uint16, (nlen-2)/2)
			for i := range u {
				u[i] = binary.LittleEndian.Uint16(e[i*2 : i*2+2])
			}
			name = string(utf16.Decode(u))
		}
		entries = append(entries, testCFBFEntry{
			name:  name,
			etype: e[66],
			color: e[67],
			left:  binary.LittleEndian.Uint32(e[68:72]),
			right: binary.LittleEndian.Uint32(e[72:76]),
			child: binary.LittleEndian.Uint32(e[76:80]),
			start: binary.LittleEndian.Uint32(e[116:120]),
			size:  binary.LittleEndian.Uint32(e[120:124]),
		})
	}
	if len(entries) == 0 || entries[0].etype != 5 {
		t.Fatal("缺少 Root Entry")
	}

	var miniStream []byte
	var miniFAT []uint32
	if entries[0].size > 0 && firstMiniFAT < endOfChain {
		miniStream = readChain(entries[0].start)
		if int(entries[0].size) <= len(miniStream) {
			miniStream = miniStream[:entries[0].size]
		}
		mfRaw := readChain(firstMiniFAT)
		for i := 0; i+4 <= len(mfRaw); i += 4 {
			miniFAT = append(miniFAT, binary.LittleEndian.Uint32(mfRaw[i:i+4]))
		}
	}

	readStream := func(e testCFBFEntry) []byte {
		if e.size == 0 {
			return nil
		}
		if e.size < miniCutoff {
			var out []byte
			for s := e.start; s < endOfChain && uint32(len(out)) < e.size; {
				off := int(s) * miniSectorSize
				if off+miniSectorSize > len(miniStream) {
					t.Fatalf("mini 扇区 %d 越界", s)
				}
				out = append(out, miniStream[off:off+miniSectorSize]...)
				s = miniFAT[s]
			}
			return out[:e.size]
		}
		return readChain(e.start)[:e.size]
	}

	cfbfCompare := func(a, b string) int {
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

	streams := map[string][]byte{}
	var verifyTree func(prefix string, root uint32)
	verifyTree = func(prefix string, root uint32) {
		if root == noStream {
			return
		}
		if entries[root].color != 1 {
			t.Fatalf("CFBF RB 树根节点 %q 必须为黑色", entries[root].name)
		}
		var walkRB func(id uint32, prev *string) int
		walkRB = func(id uint32, prev *string) int {
			if id == noStream {
				return 1
			}
			e := entries[id]
			if e.color != 0 && e.color != 1 {
				t.Fatalf("节点 %q 颜色非法：%d", e.name, e.color)
			}
			if e.color == 0 {
				if e.left != noStream && entries[e.left].color == 0 {
					t.Fatalf("RB 树红节点 %q 的左子也是红", e.name)
				}
				if e.right != noStream && entries[e.right].color == 0 {
					t.Fatalf("RB 树红节点 %q 的右子也是红", e.name)
				}
			}
			lh := walkRB(e.left, prev)
			if *prev != "" && cfbfCompare(*prev, e.name) >= 0 {
				t.Fatalf("CFBF 目录顺序错乱：%q 应在 %q 之前", *prev, e.name)
			}
			*prev = e.name
			full := e.name
			if prefix != "" {
				full = prefix + "/" + e.name
			}
			switch e.etype {
			case 1:
				verifyTree(full, e.child)
			case 2:
				streams[full] = readStream(e)
			}
			rh := walkRB(e.right, prev)
			if lh != rh {
				t.Fatalf("RB 树节点 %q 左右黑高不等：%d vs %d", e.name, lh, rh)
			}
			if e.color == 1 {
				return lh + 1
			}
			return lh
		}
		prev := ""
		walkRB(root, &prev)
	}
	verifyTree("", entries[0].child)
	return streams
}

func testDecompressOVBA(t *testing.T, buf []byte) []byte {
	t.Helper()
	if len(buf) == 0 || buf[0] != 0x01 {
		t.Fatal("OVBA 压缩流缺少 0x01 签名")
	}
	var out []byte
	i := 1
	for i < len(buf) {
		if i+2 > len(buf) {
			t.Fatal("OVBA 压缩块头截断")
		}
		hdr := binary.LittleEndian.Uint16(buf[i : i+2])
		if (hdr>>12)&0x7 != 0x3 {
			t.Fatalf("OVBA 块签名错误：0x%04X", hdr)
		}
		chunkSize := int(hdr&0x0FFF) + 3
		compressed := hdr&0x8000 != 0
		chunkEnd := i + chunkSize
		if chunkEnd > len(buf) {
			t.Fatalf("OVBA 块越界：%d > %d", chunkEnd, len(buf))
		}
		i += 2
		chunkStart := len(out)
		if !compressed {
			out = append(out, buf[i:chunkEnd]...)
			i = chunkEnd
		} else {
			for i < chunkEnd {
				flags := buf[i]
				i++
				for bit := uint(0); bit < 8 && i < chunkEnd; bit++ {
					if flags&(1<<bit) == 0 {
						out = append(out, buf[i])
						i++
						continue
					}
					if i+2 > chunkEnd {
						t.Fatal("OVBA copy token 截断")
					}
					tok := binary.LittleEndian.Uint16(buf[i : i+2])
					i += 2
					diff := len(out) - chunkStart
					bitCount := uint(4)
					for (1 << bitCount) < diff {
						bitCount++
					}
					lenMask := uint16(0xFFFF) >> bitCount
					offMask := ^lenMask
					length := int(tok&lenMask) + 3
					offset := int((tok&offMask)>>(16-bitCount)) + 1
					if offset > len(out) {
						t.Fatalf("OVBA copy offset 越界：%d > %d", offset, len(out))
					}
					for k := 0; k < length; k++ {
						out = append(out, out[len(out)-offset])
					}
				}
			}
		}
		if i < len(buf) && len(out)-chunkStart != 4096 {
			t.Fatalf("非末尾 OVBA 块解压长度必须为 4096，实际 %d", len(out)-chunkStart)
		}
	}
	return out
}

func testDecryptOVBA(t *testing.T, hexStr string) (byte, byte, []byte) {
	t.Helper()
	buf, err := hex.DecodeString(hexStr)
	if err != nil || len(buf) < 4 {
		t.Fatalf("无效 OVBA 加密字段 %q", hexStr)
	}
	seed := buf[0]
	ver := seed ^ buf[1]
	projKey := seed ^ buf[2]
	ignored := int((seed & 6) / 2)
	unenc1 := projKey
	enc1 := buf[2]
	enc2 := buf[1]
	var out []byte
	for _, b := range buf[3:] {
		u := b ^ byte(int(enc2)+int(unenc1))
		out = append(out, u)
		enc2 = enc1
		enc1 = b
		unenc1 = u
	}
	if ignored > len(out) {
		t.Fatalf("OVBA 解密忽略长度越界：%d > %d", ignored, len(out))
	}
	return ver, projKey, out[ignored:]
}

func TestWinEmbeddedDotmVBAProject(t *testing.T) {
	tmpl, ok := winTemplateBytes()
	if !ok {
		t.Fatal("未内嵌 Gotero.dotm")
	}
	zr, err := zip.NewReader(bytes.NewReader(tmpl), int64(len(tmpl)))
	if err != nil {
		t.Fatal(err)
	}
	var vbaBin []byte
	for _, f := range zr.File {
		if f.Name == "word/vbaProject.bin" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			vbaBin, err = io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(vbaBin) == 0 {
		t.Fatal("Gotero.dotm 缺少 word/vbaProject.bin")
	}

	streams := testParseCFBF(t, vbaBin)
	for _, name := range []string{"PROJECT", "PROJECTwm", "VBA/_VBA_PROJECT", "VBA/dir", "VBA/ThisDocument", "VBA/Gotero"} {
		if len(streams[name]) == 0 {
			t.Fatalf("vbaProject.bin 缺少流 %s", name)
		}
	}

	vp := streams["VBA/_VBA_PROJECT"]
	if len(vp) < 5 || vp[0] != 0xCC || vp[1] != 0x61 || vp[2] != 0xFF || vp[3] != 0xFF || vp[4] != 0x00 {
		t.Fatalf("VBA/_VBA_PROJECT 头不对：%x", vp)
	}

	dirRaw := testDecompressOVBA(t, streams["VBA/dir"])
	var sysKind uint32
	var codePage uint16
	var refLibIDs []string
	type modInfo struct {
		name   string
		offset uint32
		kind   uint16
	}
	var mods []modInfo
	var curMod *modInfo
	for i := 0; i+6 <= len(dirRaw); {
		id := binary.LittleEndian.Uint16(dirRaw[i : i+2])
		sz := int(binary.LittleEndian.Uint32(dirRaw[i+2 : i+6]))
		if id == 0x0009 {
			sz = 6
		}
		if i+6+sz > len(dirRaw) {
			t.Fatalf("VBA/dir 记录 0x%04X 越界", id)
		}
		payload := dirRaw[i+6 : i+6+sz]
		switch id {
		case 0x0001:
			sysKind = binary.LittleEndian.Uint32(payload)
		case 0x0003:
			codePage = binary.LittleEndian.Uint16(payload)
		case 0x000D:
			if len(payload) >= 4 {
				n := int(binary.LittleEndian.Uint32(payload[:4]))
				if 4+n <= len(payload) {
					refLibIDs = append(refLibIDs, string(payload[4:4+n]))
				}
			}
		case 0x0019:
			mods = append(mods, modInfo{name: string(payload), offset: 0xFFFFFFFF})
			curMod = &mods[len(mods)-1]
		case 0x0031:
			if curMod != nil {
				curMod.offset = binary.LittleEndian.Uint32(payload)
			}
		case 0x0021, 0x0022:
			if curMod != nil {
				curMod.kind = id
			}
		case 0x0010:
			i = len(dirRaw)
			continue
		}
		i += 6 + sz
	}
	if sysKind != 1 {
		t.Fatalf("VBA/dir SysKind = %d，应为 1（Windows 通用）", sysKind)
	}
	if codePage != 1252 {
		t.Fatalf("VBA/dir CodePage = %d，应为 1252", codePage)
	}
	joinedRefs := strings.Join(refLibIDs, "\n")
	for _, want := range []string{
		`*\G{00020430-0000-0000-C000-000000000046}#2.0#0#`,
		`*\G{2DF8D04C-5BFA-101B-BDE5-00AA0044DE52}#2.0#0#`,
	} {
		if !strings.Contains(joinedRefs, want) {
			t.Fatalf("VBA/dir 缺少 Windows TypeLib 引用 %q：%s", want, joinedRefs)
		}
	}
	if len(mods) != 2 || mods[0].name != "ThisDocument" || mods[0].kind != 0x0022 || mods[0].offset != 0 ||
		mods[1].name != "Gotero" || mods[1].kind != 0x0021 || mods[1].offset != 0 {
		t.Fatalf("VBA/dir 模块定义不对：%+v", mods)
	}

	thisDoc := string(testDecompressOVBA(t, streams["VBA/ThisDocument"]))
	if !strings.Contains(thisDoc, `Attribute VB_Name = "ThisDocument"`) {
		t.Fatalf("ThisDocument 内容不对：%q", thisDoc)
	}
	goteroSrc := testDecompressOVBA(t, streams["VBA/Gotero"])
	wantSrc, _ := winVBASource()
	wantCRLF := bytes.ReplaceAll(bytes.ReplaceAll(wantSrc, []byte("\r\n"), []byte("\n")), []byte("\n"), []byte("\r\n"))
	if !bytes.Equal(goteroSrc, wantCRLF) {
		t.Fatal("vbaProject.bin 中的 VBA/Gotero 源码与 assets/wordwin/Gotero.bas 不一致")
	}

	projText := string(streams["PROJECT"])
	for _, want := range []string{
		"Document=ThisDocument/&H00000000",
		"Module=Gotero",
		`Name="Project"`,
		`VersionCompatible32="393222000"`,
		"[Host Extender Info]",
	} {
		if !strings.Contains(projText, want) {
			t.Fatalf("PROJECT 流缺少 %q", want)
		}
	}
	kv := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(projText, "\r\n", "\n"), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			kv[k] = strings.Trim(v, `"`)
		}
	}
	var wantKey byte
	for _, b := range []byte(kv["ID"]) {
		wantKey += b
	}
	checkEnc := func(field string, want []byte) {
		ver, pk, dec := testDecryptOVBA(t, kv[field])
		if ver != 2 || pk != wantKey || !bytes.Equal(dec, want) {
			t.Fatalf("PROJECT.%s 解密为 ver=%d key=%d data=%x，期望 ver=2 key=%d data=%x", field, ver, pk, dec, wantKey, want)
		}
	}
	checkEnc("CMG", []byte{4, 0, 0, 0, 0, 0, 0, 0})
	checkEnc("DPB", []byte{1, 0, 0, 0, 0})
	checkEnc("GC", []byte{1, 0, 0, 0, 0xFF})

	wm := streams["PROJECTwm"]
	if !bytes.Contains(wm, []byte("ThisDocument\x00")) || !bytes.Contains(wm, []byte("Gotero\x00")) {
		t.Fatal("PROJECTwm 缺少模块映射")
	}
}

func TestWinRegStatusAndAppDataFallback(t *testing.T) {
	if !winRegStatusOK(0) {
		t.Fatal("ERROR_SUCCESS (0) 应当视为成功")
	}
	for _, code := range []uintptr{2, 5, 234, 259} {
		if winRegStatusOK(code) {
			t.Fatalf("Win32 错误码 %d 不应视为成功", code)
		}
	}
	if got := winAppDataFallback(`C:\Users\alice\AppData\Roaming`, `C:\Users\alice`); got != `C:\Users\alice\AppData\Roaming` {
		t.Fatalf("APPDATA 存在时应直接使用，得到 %q", got)
	}
	wantFallback := filepath.Join(`C:\Users\alice`, "AppData", "Roaming")
	if got := winAppDataFallback("", `C:\Users\alice`); got != wantFallback {
		t.Fatalf("APPDATA 缺失时应回退到 %q，得到 %q", wantFallback, got)
	}
	if got := winAppDataFallback("", ""); got != "" {
		t.Fatalf("两者都为空时应返回空串，得到 %q", got)
	}
}
