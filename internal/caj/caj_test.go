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
	"gotero/internal/pdf/zotero"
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
}
