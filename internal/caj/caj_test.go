package caj

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdf/zotero"
	"gotero/internal/pdfapi"
)

func makeGB18030(t *testing.T, s string) []byte {
	t.Helper()
	b, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatalf("encode GB18030 %q: %v", s, err)
	}
	return b
}

func makeTOCEntryBytes(t *testing.T, title string, page, level int) []byte {
	t.Helper()
	rec := make([]byte, tocEntrySize)
	copy(rec[0:255], makeGB18030(t, title))
	copy(rec[280:291], []byte(fmt.Sprintf("%d", page)))
	binary.LittleEndian.PutUint32(rec[304:308], uint32(level))
	return rec
}

func makeCAJBlob(t *testing.T, pageNum int, tocs []TOCEntry, pdfBody []byte) []byte {
	t.Helper()
	tocEnd := 0x114 + len(tocs)*tocEntrySize
	ptrOffset := tocEnd
	pdfStart := ptrOffset + 4

	buf := make([]byte, pdfStart)
	copy(buf[0:4], []byte("CAJ\x00"))
	binary.LittleEndian.PutUint32(buf[0x10:0x14], uint32(pageNum))
	binary.LittleEndian.PutUint32(buf[0x14:0x18], uint32(ptrOffset))
	binary.LittleEndian.PutUint32(buf[0x110:0x114], uint32(len(tocs)))
	for i, tc := range tocs {
		copy(buf[0x114+i*tocEntrySize:], makeTOCEntryBytes(t, tc.Title, tc.Page, tc.Level))
	}
	binary.LittleEndian.PutUint32(buf[ptrOffset:ptrOffset+4], uint32(pdfStart))
	buf = append(buf, pdfBody...)
	buf = append(buf, []byte("\r\nTRAILING_CNKI_FOOTER\x00\x01\x02")...)
	return buf
}

func makeMinimalPageObjects(text string, pageObj, parentObj, contentObj, fontObj int) []byte {
	stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
	var b bytes.Buffer
	fmt.Fprintf(&b, "%d 0 obj\r\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\r\nendobj\r\n", fontObj)
	fmt.Fprintf(&b, "%d 0 obj\r\n<< /Length %d >>\r\nstream\r\n%s\r\nendstream\r\nendobj\r\n", contentObj, len(stream), stream)
	fmt.Fprintf(&b, "%d 0 obj\r\n<< /Type /Page /Parent %d 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>\r\nendobj\r\n",
		pageObj, parentObj, fontObj, contentObj)
	return b.Bytes()
}

func TestDetectFormat(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want Format
	}{
		{"pdf", []byte("%PDF-1.7\n"), FormatPDF},
		{"pdf_bom", []byte{0xEF, 0xBB, 0xBF, '%', 'P', 'D', 'F', '-'}, FormatPDF},
		{"caj", []byte("CAJ\x00rest"), FormatCAJ},
		{"hn", []byte("HN\x00\x00rest"), FormatHN},
		{"c8", []byte{0xC8, 0x00, 0x00, 0x00}, FormatC8},
		{"kdh", []byte("KDH header"), FormatKDH},
		{"teb", []byte("TEB\x00rest"), FormatTEB},
		{"unknown", []byte("PK\x03\x04"), FormatUnknown},
		{"short", []byte("CA"), FormatUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Detect(tc.data); got != tc.want {
				t.Fatalf("Detect(%q) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestConvertCAJ_SingleMissingPagesAndTOC(t *testing.T) {
	var body bytes.Buffer
	body.Write(makeMinimalPageObjects("Hello CNKI Page One", 10, 2, 11, 12))
	body.Write(makeMinimalPageObjects("Second Page Content", 20, 2, 21, 22))

	tocs := []TOCEntry{
		{Title: "第一章 引言", Page: 1, Level: 1},
		{Title: "1.1 研究背景", Page: 1, Level: 2},
		{Title: "第二章 实验结果", Page: 2, Level: 1},
	}
	cajData := makeCAJBlob(t, 2, tocs, body.Bytes())

	pdfBytes, err := ConvertToPDF(context.Background(), cajData)
	if err != nil {
		t.Fatalf("ConvertToPDF failed: %v", err)
	}

	doc, err := pdf.Open(bytes.NewReader(pdfBytes), int64(len(pdfBytes)), pdf.Options{})
	if err != nil {
		t.Fatalf("pdf.Open failed: %v", err)
	}
	defer doc.Close()

	if got := doc.NumPages(); got != 2 {
		t.Fatalf("NumPages = %d, want 2", got)
	}

	ft0, err := zotero.Fulltext(context.Background(), doc, []int{0})
	if err != nil || !strings.Contains(ft0.Text, "Hello CNKI Page One") {
		t.Fatalf("Page(0) text = %q (err=%v), want Hello CNKI Page One", ft0.Text, err)
	}

	outlines := zotero.Outline(doc)
	if len(outlines) != 2 {
		t.Fatalf("len(outlines) = %d, want 2: %+v", len(outlines), outlines)
	}
	if outlines[0].Title != "第一章 引言" || len(outlines[0].Items) != 1 || outlines[0].Items[0].Title != "1.1 研究背景" {
		t.Fatalf("unexpected outline[0]: %+v", outlines[0])
	}
	if outlines[1].Title != "第二章 实验结果" || outlines[1].Location == nil || outlines[1].Location.Position.PageIndex != 1 {
		t.Fatalf("unexpected outline[1]: %+v", outlines[1])
	}
}

func TestConvertCAJ_MultipleMissingPagesSubtrees(t *testing.T) {
	var body bytes.Buffer
	// Pages 1 & 2 reference missing Pages obj 100; Page 3 references missing Pages obj 200.
	body.Write(makeMinimalPageObjects("Subtree A Page 1", 10, 100, 11, 12))
	body.Write(makeMinimalPageObjects("Subtree A Page 2", 20, 100, 21, 22))
	body.Write(makeMinimalPageObjects("Subtree B Page 3", 30, 200, 31, 32))

	cajData := makeCAJBlob(t, 3, nil, body.Bytes())
	pdfBytes, err := ConvertToPDF(context.Background(), cajData)
	if err != nil {
		t.Fatalf("ConvertToPDF failed: %v", err)
	}

	doc, err := pdf.Open(bytes.NewReader(pdfBytes), int64(len(pdfBytes)), pdf.Options{})
	if err != nil {
		t.Fatalf("pdf.Open failed: %v", err)
	}
	defer doc.Close()

	if doc.NumPages() != 3 {
		t.Fatalf("NumPages = %d, want 3", doc.NumPages())
	}
	ft2, err := zotero.Fulltext(context.Background(), doc, []int{2})
	if err != nil || !strings.Contains(ft2.Text, "Subtree B Page 3") {
		t.Fatalf("Page(2) text = %q (err=%v)", ft2.Text, err)
	}
}

func TestConvertKDH(t *testing.T) {
	// Build a valid base PDF first via CAJ helper.
	var body bytes.Buffer
	body.Write(makeMinimalPageObjects("KDH Decrypted Text", 10, 2, 11, 12))
	basePDF, err := ConvertToPDF(context.Background(), makeCAJBlob(t, 1, nil, body.Bytes()))
	if err != nil {
		t.Fatalf("build base PDF: %v", err)
	}

	// Wrap into KDH format: "KDH " + 250 padding bytes + XOR("FZHMEI") + trailing garbage.
	kdh := make([]byte, 254+len(basePDF)+16)
	copy(kdh[0:4], []byte("KDH "))
	payload := append(append([]byte(nil), basePDF...), []byte("GARBAGE_TAIL_123")...)
	for i, b := range payload {
		kdh[254+i] = b ^ kdhPassphrase[i%len(kdhPassphrase)]
	}

	outPDF, err := ConvertToPDF(context.Background(), kdh)
	if err != nil {
		t.Fatalf("ConvertToPDF(KDH) failed: %v", err)
	}
	doc, err := pdf.Open(bytes.NewReader(outPDF), int64(len(outPDF)), pdf.Options{})
	if err != nil {
		t.Fatalf("pdf.Open(KDH) failed: %v", err)
	}
	defer doc.Close()
	if doc.NumPages() != 1 {
		t.Fatalf("NumPages = %d, want 1", doc.NumPages())
	}
	ft, err := zotero.Fulltext(context.Background(), doc, []int{0})
	if err != nil || !strings.Contains(ft.Text, "KDH Decrypted Text") {
		t.Fatalf("KDH text = %q (err=%v), want KDH Decrypted Text", ft.Text, err)
	}
}

func makeTestJPEG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func makeHNTextRecord(t *testing.T, text string, figures [][4]int, compress bool) []byte {
	t.Helper()
	var raw bytes.Buffer
	for _, fig := range figures {
		var rec [28]byte
		binary.LittleEndian.PutUint16(rec[0:2], 0x800A)
		binary.LittleEndian.PutUint16(rec[4:6], uint16(fig[0]))
		binary.LittleEndian.PutUint16(rec[6:8], uint16(fig[1]))
		binary.LittleEndian.PutUint16(rec[8:10], uint16(fig[2]))
		binary.LittleEndian.PutUint16(rec[10:12], uint16(fig[3]))
		raw.Write(rec[:])
	}
	for _, r := range text {
		gb := makeGB18030(t, string(r))
		var rec [8]byte
		binary.LittleEndian.PutUint16(rec[0:2], 0x8001)
		if len(gb) == 2 {
			rec[6] = gb[1]
			rec[7] = gb[0]
		} else if len(gb) == 1 {
			rec[6] = gb[0]
			rec[7] = 0
		}
		raw.Write(rec[:])
	}
	if !compress {
		return raw.Bytes()
	}
	var comp bytes.Buffer
	zw := zlib.NewWriter(&comp)
	_, _ = zw.Write(raw.Bytes())
	_ = zw.Close()

	var out bytes.Buffer
	out.Write([]byte{0x03, 0x80, 0xE0, 0x16, 0x03, 0x80, 0xF7, 0x20})
	out.WriteString("COMPRESSTEXT")
	var sz [4]byte
	binary.LittleEndian.PutUint32(sz[:], uint32(raw.Len()))
	out.Write(sz[:])
	out.Write(comp.Bytes())
	return out.Bytes()
}

func makeHNBlob(t *testing.T, c8 bool, tocs []TOCEntry, pageTexts [][]byte, pageImgs [][]struct {
	typ  int
	data []byte
}) []byte {
	t.Helper()
	pageNum := len(pageImgs)
	var tocEnd int
	if c8 {
		tocEnd = 0x50
	} else {
		tocEnd = 0x15C + len(tocs)*tocEntrySize
	}
	pageTableSize := pageNum * 20
	dataStart := tocEnd + pageTableSize

	buf := make([]byte, dataStart)
	if c8 {
		buf[0] = 0xC8
		binary.LittleEndian.PutUint32(buf[0x08:0x0C], uint32(pageNum))
	} else {
		copy(buf[0:4], []byte("HN\x00\x00"))
		binary.LittleEndian.PutUint32(buf[0x90:0x94], uint32(pageNum))
		binary.LittleEndian.PutUint32(buf[0x158:0x15C], uint32(len(tocs)))
		for i, tc := range tocs {
			copy(buf[0x15C+i*tocEntrySize:], makeTOCEntryBytes(t, tc.Title, tc.Page, tc.Level))
		}
	}

	for i := 0; i < pageNum; i++ {
		pageDataOff := len(buf)
		var txt []byte
		if i < len(pageTexts) {
			txt = pageTexts[i]
		}
		buf = append(buf, txt...)

		for _, im := range pageImgs[i] {
			imgHdrOff := len(buf)
			var hdr [12]byte
			binary.LittleEndian.PutUint32(hdr[0:4], uint32(im.typ))
			binary.LittleEndian.PutUint32(hdr[4:8], uint32(imgHdrOff+12))
			binary.LittleEndian.PutUint32(hdr[8:12], uint32(len(im.data)))
			buf = append(buf, hdr[:]...)
			buf = append(buf, im.data...)
		}

		infoOff := tocEnd + i*20
		binary.LittleEndian.PutUint32(buf[infoOff:infoOff+4], uint32(pageDataOff))
		binary.LittleEndian.PutUint32(buf[infoOff+4:infoOff+8], uint32(len(txt)))
		binary.LittleEndian.PutUint16(buf[infoOff+8:infoOff+10], uint16(len(pageImgs[i])))
		binary.LittleEndian.PutUint16(buf[infoOff+10:infoOff+12], uint16(i+1))
	}
	return buf
}

func makeJBIGImageChunk(w, h int, stream []byte) []byte {
	hdr := make([]byte, 48)
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(w))
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(h))
	binary.LittleEndian.PutUint16(hdr[12:14], 1)
	binary.LittleEndian.PutUint16(hdr[14:16], 1)
	return append(hdr, stream...)
}

func makeMinimalJBIG2Stream(w, h uint32) []byte {
	// Segment 0: Page Information (type 48), 19 bytes payload.
	var pagePayload [19]byte
	binary.BigEndian.PutUint32(pagePayload[0:4], w)
	binary.BigEndian.PutUint32(pagePayload[4:8], h)
	binary.BigEndian.PutUint32(pagePayload[8:12], 300)
	binary.BigEndian.PutUint32(pagePayload[12:16], 300)
	pagePayload[16] = 0 // default pixel = 0 (white)

	var out bytes.Buffer
	// Segment header: number(4), flags(1)=48, referred(1)=0, page(1)=1, length(4)=19
	var sh [11]byte
	binary.BigEndian.PutUint32(sh[0:4], 0)
	sh[4] = 48
	sh[5] = 0
	sh[6] = 1
	binary.BigEndian.PutUint32(sh[7:11], uint32(len(pagePayload)))
	out.Write(sh[:])
	out.Write(pagePayload[:])
	return out.Bytes()
}

func TestConvertHN_JPEG_JBIG_JBIG2_AndTextExtract(t *testing.T) {
	jpg1 := makeTestJPEG(t, 120, 160, color.RGBA{255, 0, 0, 255})
	jpg2 := makeTestJPEG(t, 120, 160, color.RGBA{0, 0, 255, 255})
	jbig1Chunk := makeJBIGImageChunk(32, 16, []byte{0x00, 0x00, 0x00, 0x00})
	jbig2Chunk := makeJBIGImageChunk(32, 16, makeMinimalJBIG2Stream(32, 16))

	txt1 := makeHNTextRecord(t, "知网扫描文献第一页", [][4]int{{0, 0, 120, 160}, {10, 20, 40, 40}}, true)
	txt2 := makeHNTextRecord(t, "第二页正文内容", nil, false)

	tocs := []TOCEntry{
		{Title: "摘要", Page: 1, Level: 1},
		{Title: "正文", Page: 2, Level: 1},
	}

	pageImgs := [][]struct {
		typ  int
		data []byte
	}{
		// Page 1: 4 images = 2 redundant copies of 2 images (tests findRedundantImages + overlay!)
		{
			{typ: 1, data: jpg1},
			{typ: 2, data: jpg2},
			{typ: 1, data: jpg1},
			{typ: 2, data: jpg2},
		},
		// Page 2: JBIG1 image
		{
			{typ: 0, data: jbig1Chunk},
		},
		// Page 3: JBIG2 image
		{
			{typ: 3, data: jbig2Chunk},
		},
	}

	hnData := makeHNBlob(t, false, tocs, [][]byte{txt1, txt2, nil}, pageImgs)

	// 1. Direct text extraction (no image decoding needed).
	text, pages, err := ExtractText(context.Background(), hnData)
	if err != nil {
		t.Fatalf("ExtractText(HN) failed: %v", err)
	}
	if pages != 3 {
		t.Fatalf("ExtractText pages = %d, want 3", pages)
	}
	if !strings.Contains(text, "知网扫描文献第一页") || !strings.Contains(text, "第二页正文内容") {
		t.Fatalf("unexpected extracted HN text: %q", text)
	}

	// 2. Full HN -> PDF conversion (JPEG + JBIG1 + JBIG2 + redundant dedup + TOC).
	pdfBytes, err := ConvertToPDF(context.Background(), hnData)
	if err != nil {
		t.Fatalf("ConvertToPDF(HN) failed: %v", err)
	}
	doc, err := pdf.Open(bytes.NewReader(pdfBytes), int64(len(pdfBytes)), pdf.Options{})
	if err != nil {
		t.Fatalf("pdf.Open(HN) failed: %v", err)
	}
	defer doc.Close()
	if doc.NumPages() != 3 {
		t.Fatalf("NumPages = %d, want 3 (deduped overlay page + JBIG1 + JBIG2)", doc.NumPages())
	}
	outlines := zotero.Outline(doc)
	if len(outlines) != 2 || outlines[0].Title != "摘要" || outlines[1].Title != "正文" {
		t.Fatalf("unexpected HN outlines: %+v", outlines)
	}
}

func TestConvertC8(t *testing.T) {
	jpg := makeTestJPEG(t, 64, 96, color.RGBA{0, 128, 0, 255})
	c8Data := makeHNBlob(t, true, nil, [][]byte{nil}, [][]struct {
		typ  int
		data []byte
	}{
		{{typ: 1, data: jpg}},
	})

	if Detect(c8Data) != FormatC8 {
		t.Fatalf("Detect = %v, want FormatC8", Detect(c8Data))
	}
	pdfBytes, err := ConvertToPDF(context.Background(), c8Data)
	if err != nil {
		t.Fatalf("ConvertToPDF(C8) failed: %v", err)
	}
	doc, err := pdf.Open(bytes.NewReader(pdfBytes), int64(len(pdfBytes)), pdf.Options{})
	if err != nil {
		t.Fatalf("pdf.Open(C8) failed: %v", err)
	}
	defer doc.Close()
	if doc.NumPages() != 1 {
		t.Fatalf("NumPages = %d, want 1", doc.NumPages())
	}
}

func TestConvertErrorsAndSafety(t *testing.T) {
	if _, err := ConvertToPDF(context.Background(), []byte("TEB\x00data")); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("TEB err = %v, want ErrUnsupported", err)
	}
	if _, err := ConvertToPDF(context.Background(), []byte("CAJ\x00short")); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short CAJ err = %v, want ErrInvalid", err)
	}
	if _, err := ConvertToPDF(context.Background(), append([]byte("KDH "), make([]byte, 300)...)); !errors.Is(err, ErrEncrypted) {
		t.Fatalf("garbage KDH err = %v, want ErrEncrypted", err)
	}
	// Context cancellation respected.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ConvertToPDF(ctx, []byte("CAJ\x00")); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled err = %v, want context.Canceled", err)
	}
	// JBIG invalid dimensions must error safely without panic.
	if _, err := DecodeJBIG(context.Background(), nil, 0, 10, 4); !errors.Is(err, ErrInvalid) {
		t.Fatalf("DecodeJBIG invalid dim err = %v, want ErrInvalid", err)
	}
	if _, err := DecodeJBIG(context.Background(), nil, 100000, 100000, 4); !errors.Is(err, ErrInvalid) {
		t.Fatalf("DecodeJBIG huge dim err = %v, want ErrInvalid", err)
	}
	// P1-3: oversized stride must be rejected instead of allocating huge line buffers.
	if _, err := DecodeJBIG(context.Background(), nil, 16000, 1, 131070000); !errors.Is(err, ErrInvalid) {
		t.Fatalf("DecodeJBIG oversized stride err = %v, want ErrInvalid", err)
	}
}

// P1-1 regression: a /Page dictionary containing a "stream" substring (e.g. /BitstreamVeraSans)
// must NOT be truncated before its closing >>.
func TestConvertCAJ_StreamSubstringInPageDict(t *testing.T) {
	stream := "BT /BitstreamVeraSans 12 Tf 72 720 Td (Bitstream Font Page) Tj ET"
	var body bytes.Buffer
	fmt.Fprintf(&body, "12 0 obj\r\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\r\nendobj\r\n")
	fmt.Fprintf(&body, "11 0 obj\r\n<< /Length %d >>\r\nstream\r\n%s\r\nendstream\r\nendobj\r\n", len(stream), stream)
	// Put /BitstreamVeraSans BEFORE /Type /Page /Parent to prove the whole dict survives.
	fmt.Fprintf(&body, "10 0 obj\r\n<< /Resources << /Font << /BitstreamVeraSans 12 0 R >> >> /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 11 0 R >>\r\nendobj\r\n")

	cajData := makeCAJBlob(t, 1, nil, body.Bytes())
	pdfBytes, err := ConvertToPDF(context.Background(), cajData)
	if err != nil {
		t.Fatalf("ConvertToPDF failed on /BitstreamVeraSans page: %v", err)
	}
	doc, err := pdf.Open(bytes.NewReader(pdfBytes), int64(len(pdfBytes)), pdf.Options{})
	if err != nil {
		t.Fatalf("pdf.Open failed: %v", err)
	}
	defer doc.Close()
	if doc.NumPages() != 1 {
		t.Fatalf("NumPages = %d, want 1", doc.NumPages())
	}
	ft, err := zotero.Fulltext(context.Background(), doc, []int{0})
	if err != nil || !strings.Contains(ft.Text, "Bitstream Font Page") {
		t.Fatalf("text = %q (err=%v), want Bitstream Font Page", ft.Text, err)
	}
}

// P2-2 regression: incremental updates (duplicate object numbers) must not duplicate pages,
// and an existing valid /Catalog (with extra keys like /PageLabels) must be preserved via trailer /Root.
func TestConvertCAJ_IncrementalDedupAndCatalogPreserve(t *testing.T) {
	var body bytes.Buffer
	// Earlier broken catalog at low object number 1 (must NOT be picked by trailer).
	body.WriteString("1 0 obj\r\n<< /Type /Catalog /Pages 999 0 R >>\r\nendobj\r\n")
	// Page 10 appears twice (incremental update): old text then updated text.
	body.Write(makeMinimalPageObjects("Stale Version Text", 10, 2, 11, 12))
	body.Write(makeMinimalPageObjects("Latest Updated Text", 10, 2, 13, 12))
	// Existing Catalog at object 50 points to missing root Pages 2 and carries /PageLabels.
	body.WriteString("50 0 obj\r\n<< /Type /Catalog /Pages 2 0 R /PageLabels << /Nums [0 << /S /r >>] >> >>\r\nendobj\r\n")

	cajData := makeCAJBlob(t, 1, nil, body.Bytes())
	pdfBytes, err := ConvertToPDF(context.Background(), cajData)
	if err != nil {
		t.Fatalf("ConvertToPDF failed: %v", err)
	}
	doc, err := pdf.Open(bytes.NewReader(pdfBytes), int64(len(pdfBytes)), pdf.Options{})
	if err != nil {
		t.Fatalf("pdf.Open failed: %v", err)
	}
	defer doc.Close()
	if doc.NumPages() != 1 {
		t.Fatalf("NumPages = %d, want 1 (deduplicated)", doc.NumPages())
	}
	ft, err := zotero.Fulltext(context.Background(), doc, []int{0})
	if err != nil || !strings.Contains(ft.Text, "Latest Updated Text") {
		t.Fatalf("text = %q (err=%v), want Latest Updated Text", ft.Text, err)
	}
	rootRef, _ := doc.COS().Trailer()["Root"].(cos.Ref)
	cat, ok := cos.AsDict(doc.COS().Resolve(rootRef))
	if !ok || cat["PageLabels"] == nil {
		t.Fatalf("expected preserved /PageLabels on catalog, got %+v", cat)
	}
}

// P1-2 & P2-5 regression: 2 (mod 4)-byte unknown records must resync cleanly,
// oldStyle (0x8001/0x8070) records must decode, and HN 0xC800 no-TOC variant must convert.
func TestHN_Mod4Resync_OldStyle_And_NoTOC(t *testing.T) {
	// 1. Unknown 2-byte record (0x8002) preceding 0x800A figure and 0x8001 Chinese text.
	var sec bytes.Buffer
	sec.Write([]byte{0x02, 0x80}) // 2-byte unknown record -> previously broke 0 (mod 4) alignment!
	sec.Write(makeHNTextRecord(t, "对齐恢复成功", [][4]int{{0, 0, 100, 100}}, false))
	gotText, gotFigs := parseHNPage(sec.Bytes(), false)
	if !strings.Contains(gotText, "对齐恢复成功") {
		t.Fatalf("parseHNPage after 2-byte unknown record lost text: %q", gotText)
	}
	if len(gotFigs) != 1 || gotFigs[0] != [4]int{0, 0, 100, 100} {
		t.Fatalf("parseHNPage after 2-byte unknown record lost figures: %+v", gotFigs)
	}

	// 2. oldStyle (0x8001 + 0x8070 multi-char blocks).
	var oldSec bytes.Buffer
	writeOldBlock := func(code uint16, s string) {
		var hdr [4]byte
		binary.LittleEndian.PutUint16(hdr[0:2], code)
		oldSec.Write(hdr[:])
		for _, r := range s {
			gb := makeGB18030(t, string(r))
			var ch [4]byte
			ch[2] = gb[1]
			ch[3] = gb[0]
			oldSec.Write(ch[:])
		}
	}
	writeOldBlock(0x8001, "旧版第一段")
	writeOldBlock(0x8070, "旧版第二段")
	oldText, _ := parseHNPage(oldSec.Bytes(), true)
	if !strings.Contains(oldText, "旧版第一段") || !strings.Contains(oldText, "旧版第二段") {
		t.Fatalf("oldStyle parseHNPage = %q", oldText)
	}

	// 3. HN 0xC800 no-TOC variant (tocEndOffset = 0xD8).
	jpg := makeTestJPEG(t, 64, 64, color.RGBA{0, 200, 0, 255})
	dataStart := 0xD8 + 20
	hnNoTOC := make([]byte, dataStart)
	copy(hnNoTOC[0:6], []byte{'H', 'N', 0x00, 0x00, 0xC8, 0x00})
	binary.LittleEndian.PutUint32(hnNoTOC[0x90:0x94], 1)
	imgHdrOff := len(hnNoTOC)
	var ihdr [12]byte
	binary.LittleEndian.PutUint32(ihdr[0:4], 1)
	binary.LittleEndian.PutUint32(ihdr[4:8], uint32(imgHdrOff+12))
	binary.LittleEndian.PutUint32(ihdr[8:12], uint32(len(jpg)))
	hnNoTOC = append(hnNoTOC, ihdr[:]...)
	hnNoTOC = append(hnNoTOC, jpg...)
	binary.LittleEndian.PutUint32(hnNoTOC[0xD8:0xDC], uint32(imgHdrOff))
	binary.LittleEndian.PutUint32(hnNoTOC[0xDC:0xE0], 0)
	binary.LittleEndian.PutUint16(hnNoTOC[0xE0:0xE2], 1)
	binary.LittleEndian.PutUint16(hnNoTOC[0xE2:0xE4], 1)

	pdfBytes, err := ConvertToPDF(context.Background(), hnNoTOC)
	if err != nil {
		t.Fatalf("ConvertToPDF(HN no-TOC 0xC800) failed: %v", err)
	}
	doc, err := pdf.Open(bytes.NewReader(pdfBytes), int64(len(pdfBytes)), pdf.Options{})
	if err != nil || doc.NumPages() != 1 {
		t.Fatalf("pdf.Open(HN no-TOC) pages=%d err=%v", doc.NumPages(), err)
	}
	doc.Close()
}

// P1-3 & P2-3 regression: malformed bpp=65535 JBIG1 and negative textSize must return ErrInvalid safely.
func TestConvertHN_MalformedJBIGBPPAndNegativeTextSize(t *testing.T) {
	// 1. 60-byte JBIG1 with w=16000, h=1, bpp=65535 (previously attempted ~3.27 GiB allocation).
	badJBIG := make([]byte, 60)
	binary.LittleEndian.PutUint32(badJBIG[4:8], 16000)
	binary.LittleEndian.PutUint32(badJBIG[8:12], 1)
	binary.LittleEndian.PutUint16(badJBIG[12:14], 1)
	binary.LittleEndian.PutUint16(badJBIG[14:16], 65535)
	hnBadBPP := makeHNBlob(t, false, nil, [][]byte{nil}, [][]struct {
		typ  int
		data []byte
	}{
		{{typ: 0, data: badJBIG}},
	})
	if _, err := ConvertToPDF(context.Background(), hnBadBPP); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ConvertToPDF(bpp=65535) err = %v, want ErrInvalid", err)
	}

	// 2. Negative textSize in HN page info table.
	jpg := makeTestJPEG(t, 32, 32, color.RGBA{10, 20, 30, 255})
	hnNeg := makeHNBlob(t, false, nil, [][]byte{nil}, [][]struct {
		typ  int
		data []byte
	}{
		{{typ: 1, data: jpg}},
	})
	// Overwrite page 0 textSize (at 0x15C + 4) with -16.
	neg := int32(-16)
	binary.LittleEndian.PutUint32(hnNeg[0x15C+4:0x15C+8], uint32(neg))
	if _, err := ConvertToPDF(context.Background(), hnNeg); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ConvertToPDF(negative textSize) err = %v, want ErrInvalid", err)
	}
}

// Minimal QM arithmetic encoder matching CNKI's JBigCodec for deterministic round-trip testing.
type jbigTestEncoder struct {
	a, c    uint32
	ct      int
	sc      int
	buffer  byte
	hasBuf  bool
	out     []byte
	mps     [0x1000]uint8
	st      [0x1000]uint8
}

func newJBIGTestEncoder() *jbigTestEncoder {
	return &jbigTestEncoder{a: 0x10000, ct: 11}
}

func (e *jbigTestEncoder) byteOut() {
	temp := e.c >> 19
	if temp > 0xFF {
		if e.hasBuf {
			e.out = append(e.out, e.buffer+1)
		}
		for e.sc > 0 {
			e.out = append(e.out, 0x00)
			e.sc--
		}
		e.buffer = byte(temp & 0xFF)
		e.hasBuf = true
	} else if temp == 0xFF {
		e.sc++
	} else {
		if e.hasBuf {
			e.out = append(e.out, e.buffer)
		}
		for e.sc > 0 {
			e.out = append(e.out, 0xFF)
			e.sc--
		}
		e.buffer = byte(temp)
		e.hasBuf = true
	}
	e.c &= 0x7FFFF
	e.ct = 8
}

func (e *jbigTestEncoder) renorm() {
	for {
		e.a <<= 1
		e.c <<= 1
		e.ct--
		if e.ct == 0 {
			e.byteOut()
		}
		if e.a > 0x7FFF {
			break
		}
	}
}

func (e *jbigTestEncoder) encode(cx, pix int) {
	cx &= 0xFFF
	stCX := e.st[cx]
	lsz := jbigLSZ[stCX]
	e.a -= lsz
	if uint8(pix) == e.mps[cx] {
		if e.a <= 0x7FFF {
			if e.a < lsz {
				e.c += e.a
				e.a = lsz
			}
			e.st[cx] = jbigNMPS[stCX]
			e.renorm()
		}
	} else {
		if e.a >= lsz {
			e.c += e.a
			e.a = lsz
		}
		if jbigSWITCH[stCX] == 1 {
			e.mps[cx] ^= 1
		}
		e.st[cx] = jbigNLPS[stCX]
		e.renorm()
	}
}

func (e *jbigTestEncoder) flush() []byte {
	// Clear final bits and emit remaining bytes.
	e.c <<= uint(e.ct)
	e.byteOut()
	e.c <<= 8
	e.byteOut()
	if e.hasBuf {
		e.out = append(e.out, e.buffer)
	}
	for e.sc > 0 {
		e.out = append(e.out, 0xFF)
		e.sc--
	}
	e.out = append(e.out, 0, 0, 0, 0)
	return e.out
}

func encodeTestJBIGBitmap(w, h int, blackAt func(x, y int) bool) []byte {
	enc := newJBIGTestEncoder()
	bpl := ((w + 31) >> 5) << 2
	out := make([]byte, h*bpl)
	getBit := func(line, col int) int {
		if col < 0 || col >= w || line < 0 {
			return 0
		}
		if line >= h {
			line = h - 1
		}
		idx := bpl*(h-line-1) + col/3
		if out[idx]&byte(0x80>>uint(col&7)) != 0 {
			return 1
		}
		return 0
	}
	getCX := func(line, col int) int {
		v4 := 2 * getBit(line-1, col+2)
		v5 := 2 * (getBit(line-1, col+1) + v4)
		v6 := 8 * (getBit(line-1, col) + v5)
		v7 := 2 * (getBit(line-2, col+1) + v6)
		return 2 * (getBit(line-2, col) + v7)
	}

	prev2 := make([]byte, w+8)
	prev1 := make([]byte, w+8)
	cur := make([]byte, w+8)
	for row := 0; row < h; row++ {
		enc.encode(0x29c, 0) // non-typical explicit line
		clear(cur)
		cx := getCX(row, 0)
		scanOff := bpl * (h - 1 - row)
		for x := 0; x < w; x++ {
			pix := 0
			if blackAt(x, row) {
				pix = 1
			}
			enc.encode(cx, pix)
			v13 := (cx >> 1) & 0xFDFF
			if pix == 1 {
				out[scanOff+(x>>3)] |= byte(1 << uint(7-(x&7)))
				v13 |= 0x200
				cur[x] = 1
			}
			v11 := v13 | 4
			if prev2[x+2] != 1 {
				v11 &^= 4
			}
			cx = v11 | 0x80
			if prev1[x+3] != 1 {
				cx &^= 0x80
			}
		}
		prev2, prev1, cur = prev1, cur, prev2
	}
	return enc.flush()
}

func makeTopBlackJBIG2Stream(w, h uint32) []byte {
	var out bytes.Buffer
	writeSeg := func(num uint32, typ byte, payload []byte) {
		var sh [11]byte
		binary.BigEndian.PutUint32(sh[0:4], num)
		sh[4] = typ
		sh[5] = 0
		sh[6] = 1
		binary.BigEndian.PutUint32(sh[7:11], uint32(len(payload)))
		out.Write(sh[:])
		out.Write(payload)
	}
	// Segment 0: Page Info (default pixel = 0 -> white).
	var pi [19]byte
	binary.BigEndian.PutUint32(pi[0:4], w)
	binary.BigEndian.PutUint32(pi[4:8], h)
	binary.BigEndian.PutUint32(pi[8:12], 300)
	binary.BigEndian.PutUint32(pi[12:16], 300)
	writeSeg(0, 48, pi[:])

	// Segment 1: Immediate Generic Region covering top half (y=0..h/2) with op=3 (XNOR)
	// and MMR (CCITT Group 4) all-zero rows (each 1-bit is V(0) = unchanged white row)
	// -> XNOR(0, 0) = 1 (solid black) on every pixel of the top half!
	var gr bytes.Buffer
	var rinfo [17]byte
	binary.BigEndian.PutUint32(rinfo[0:4], w)
	binary.BigEndian.PutUint32(rinfo[4:8], h/2)
	binary.BigEndian.PutUint32(rinfo[8:12], 0)
	binary.BigEndian.PutUint32(rinfo[12:16], 0)
	rinfo[16] = 3 // XNOR
	gr.Write(rinfo[:])
	gr.WriteByte(1) // flags: MMR=1 (no AT bytes needed)
	// h/2 rows of V(0) = '1' bit each, followed by EOFB (000000000001 000000000001).
	for i := 0; i < int((h/2+7)/8); i++ {
		gr.WriteByte(0xFF)
	}
	gr.Write([]byte{0x00, 0x10, 0x01})
	writeSeg(1, 38, gr.Bytes())
	return out.Bytes()
}

func makeSplitJPEG(t *testing.T, w, h int, top, bottom color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		c := top
		if y >= h/2 {
			c = bottom
		}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func renderPDFPage(t *testing.T, pdfBytes []byte, page int) *image.RGBA {
	t.Helper()
	doc, err := (pdfengine.Engine{}).Open(context.Background(), bytes.NewReader(pdfBytes), int64(len(pdfBytes)))
	if err != nil {
		t.Fatalf("pdfengine.Open: %v", err)
	}
	defer doc.Close()
	sz, err := doc.Size(page)
	if err != nil {
		t.Fatalf("Size(%d): %v", page, err)
	}
	dst := image.NewRGBA(image.Rect(0, 0, int(sz.W*2+0.5), int(sz.H*2+0.5)))
	if err := doc.Render(context.Background(), pdfapi.RenderRequest{Page: page, Scale: 2}, dst); err != nil {
		t.Fatalf("Render(%d): %v", page, err)
	}
	return dst
}

// P2-5: Non-hollow pixel-level rendering verification of JPEG (normal + upside-down),
// multi-image overlay coordinates, JBIG1 arithmetic decoding, and JBIG2 decoding.
func TestConvertHN_PixelRenderingVerification(t *testing.T) {
	red := color.RGBA{230, 20, 20, 255}
	blue := color.RGBA{20, 20, 230, 255}
	green := color.RGBA{20, 220, 20, 255}
	white := color.RGBA{250, 250, 250, 255}

	normalJPG := makeSplitJPEG(t, 120, 160, red, blue)
	upsideDownJPG := makeSplitJPEG(t, 120, 160, blue, red) // stored inverted -> renders red top, blue bottom
	bgWhiteJPG := makeTestJPEG(t, 200, 200, white)
	overlayGreenJPG := makeTestJPEG(t, 80, 80, green)

	jbig1Bits := encodeTestJBIGBitmap(64, 64, func(x, y int) bool { return y < 32 })
	jbig1Chunk := makeJBIGImageChunk(64, 64, jbig1Bits)
	jbig2Chunk := makeJBIGImageChunk(64, 64, makeTopBlackJBIG2Stream(64, 64))

	overlayText := makeHNTextRecord(t, "叠加页", [][4]int{
		{0, 0, 200, 200},
		{25, 25, 80, 80}, // top-left inset (~10px at 300dpi)
	}, false)

	hnData := makeHNBlob(t, false, nil, [][]byte{nil, nil, overlayText, nil, nil}, [][]struct {
		typ  int
		data []byte
	}{
		{{typ: 1, data: normalJPG}},                          // Page 0: normal JPEG (top red, bottom blue)
		{{typ: 2, data: upsideDownJPG}},                      // Page 1: upside-down JPEG -> flips to top red, bottom blue
		{{typ: 1, data: bgWhiteJPG}, {typ: 1, data: overlayGreenJPG}}, // Page 2: overlay green on white bg
		{{typ: 0, data: jbig1Chunk}},                         // Page 3: JBIG1 top black, bottom white
		{{typ: 3, data: jbig2Chunk}},                         // Page 4: JBIG2 top black, bottom white
	})

	pdfBytes, err := ConvertToPDF(context.Background(), hnData)
	if err != nil {
		t.Fatalf("ConvertToPDF failed: %v", err)
	}

	assertTopRedBottomBlue := func(label string, img *image.RGBA) {
		b := img.Bounds()
		top := img.RGBAAt(b.Dx()/2, b.Dy()/4)
		bot := img.RGBAAt(b.Dx()/2, b.Dy()*3/4)
		if top.R < 180 || top.B > 80 {
			t.Fatalf("%s top pixel = %+v, want red", label, top)
		}
		if bot.B < 180 || bot.R > 80 {
			t.Fatalf("%s bottom pixel = %+v, want blue", label, bot)
		}
	}

	assertTopBlackBottomWhite := func(label string, img *image.RGBA) {
		b := img.Bounds()
		top := img.RGBAAt(b.Dx()/2, b.Dy()/4)
		bot := img.RGBAAt(b.Dx()/2, b.Dy()*3/4)
		if top.R > 40 || top.G > 40 || top.B > 40 {
			t.Fatalf("%s top pixel = %+v, want black", label, top)
		}
		if bot.R < 215 || bot.G < 215 || bot.B < 215 {
			t.Fatalf("%s bottom pixel = %+v, want white", label, bot)
		}
	}

	assertTopRedBottomBlue("JPEG normal (type 1)", renderPDFPage(t, pdfBytes, 0))
	assertTopRedBottomBlue("JPEG upside-down (type 2)", renderPDFPage(t, pdfBytes, 1))

	overlayImg := renderPDFPage(t, pdfBytes, 2)
	ob := overlayImg.Bounds()
	ovPix := overlayImg.RGBAAt(ob.Dx()/4, ob.Dy()/4)
	bgPix := overlayImg.RGBAAt(ob.Dx()*7/8, ob.Dy()*7/8)
	if ovPix.G < 180 || ovPix.R > 80 {
		t.Fatalf("overlay top-left pixel = %+v, want green", ovPix)
	}
	if bgPix.R < 215 || bgPix.G < 215 || bgPix.B < 215 {
		t.Fatalf("overlay bottom-right pixel = %+v, want white background", bgPix)
	}

	assertTopBlackBottomWhite("JBIG1 (type 0)", renderPDFPage(t, pdfBytes, 3))
	assertTopBlackBottomWhite("JBIG2 (type 3)", renderPDFPage(t, pdfBytes, 4))
}
