package caj

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"image/color"
	"image/jpeg"
	"io"
	"strings"

	"golang.org/x/text/encoding/simplifiedchinese"
	"gotero/internal/pdf"
	"gotero/internal/pdf/filter/jbig2"
	"gotero/internal/pdf/zotero"
)

const (
	maxHNPages         = 50_000
	maxHNTextBytes     = 32 << 20
	hnDefaultDPI       = 300.0
	hnFigureCoordScale = 2.473
)

type hnHeader struct {
	pageNum      int
	tocEndOffset int
}

type hnPageInfo struct {
	dataOffset     int
	textSize       int
	imagesPerPage  int
	pageNo         int
	unk2           int
	nextDataOffset int
}

type hnImage struct {
	width      int
	height     int
	bpc        int
	colorSpace string // DeviceGray, DeviceRGB, DeviceCMYK
	filter     string // DCTDecode or FlateDecode
	data       []byte
	flip       bool // true if stored upside-down (JPEG type 2)
}

type hnPDFPage struct {
	images  []hnImage
	figures [][4]int // non-nil when len(images) > 1 and overlaid onto images[0]
}

func parseHNHeader(data []byte) (hnHeader, error) {
	switch Detect(data) {
	case FormatC8:
		if len(data) < 0x50 {
			return hnHeader{}, ErrInvalid
		}
		pageNum := int(int32(binary.LittleEndian.Uint32(data[0x08:0x0C])))
		if pageNum <= 0 || pageNum > maxHNPages {
			return hnHeader{}, fmt.Errorf("%w: invalid C8 page count %d", ErrInvalid, pageNum)
		}
		return hnHeader{pageNum: pageNum, tocEndOffset: 0x50}, nil

	case FormatHN:
		if len(data) < 0x94 {
			return hnHeader{}, ErrInvalid
		}
		pageNum := int(int32(binary.LittleEndian.Uint32(data[0x90:0x94])))
		if pageNum <= 0 || pageNum > maxHNPages {
			return hnHeader{}, fmt.Errorf("%w: invalid HN page count %d", ErrInvalid, pageNum)
		}
		if isHNNoTOC(data) {
			if len(data) < 0xD8 {
				return hnHeader{}, ErrInvalid
			}
			return hnHeader{pageNum: pageNum, tocEndOffset: 0xD8}, nil
		}
		if len(data) < 0x15C {
			return hnHeader{}, ErrInvalid
		}
		tocNum := int(int32(binary.LittleEndian.Uint32(data[0x158:0x15C])))
		if tocNum < 0 || tocNum > maxTOCEntries {
			return hnHeader{}, fmt.Errorf("%w: invalid HN TOC count %d", ErrInvalid, tocNum)
		}
		tocEnd := int64(0x15C) + int64(tocNum)*tocEntrySize
		if tocEnd > int64(len(data)) {
			return hnHeader{}, ErrInvalid
		}
		return hnHeader{pageNum: pageNum, tocEndOffset: int(tocEnd)}, nil

	default:
		return hnHeader{}, ErrUnsupported
	}
}

func readHNPageInfos(data []byte, hdr hnHeader) ([]hnPageInfo, error) {
	tableEnd := int64(hdr.tocEndOffset) + int64(hdr.pageNum)*20
	if tableEnd > int64(len(data)) {
		return nil, ErrInvalid
	}
	infos := make([]hnPageInfo, hdr.pageNum)
	for i := 0; i < hdr.pageNum; i++ {
		off := hdr.tocEndOffset + i*20
		rec := data[off : off+20]
		info := hnPageInfo{
			dataOffset:     int(int32(binary.LittleEndian.Uint32(rec[0:4]))),
			textSize:       int(int32(binary.LittleEndian.Uint32(rec[4:8]))),
			imagesPerPage:  int(int16(binary.LittleEndian.Uint16(rec[8:10]))),
			pageNo:         int(int16(binary.LittleEndian.Uint16(rec[10:12]))),
			unk2:           int(int32(binary.LittleEndian.Uint32(rec[12:16]))),
			nextDataOffset: int(int32(binary.LittleEndian.Uint32(rec[16:20]))),
		}
		if info.dataOffset < 0 || info.textSize < 0 || info.dataOffset > len(data) || info.textSize > len(data)-info.dataOffset {
			return nil, fmt.Errorf("%w: invalid HN page %d bounds", ErrInvalid, i+1)
		}
		infos[i] = info
	}
	return infos, nil
}

func readHNTextSection(data []byte, info hnPageInfo) ([]byte, error) {
	if info.textSize == 0 {
		return nil, nil
	}
	if info.dataOffset < 0 || info.textSize < 0 || info.dataOffset > len(data) || info.textSize > len(data)-info.dataOffset {
		return nil, ErrInvalid
	}
	sec := data[info.dataOffset : info.dataOffset+info.textSize]
	coff := -1
	if len(sec) >= 24 && bytes.Equal(sec[8:20], []byte("COMPRESSTEXT")) {
		coff = 8
	} else if len(sec) >= 16 && bytes.Equal(sec[0:12], []byte("COMPRESSTEXT")) {
		coff = 0
	}
	if coff < 0 {
		return sec, nil
	}
	zr, err := zlib.NewReader(bytes.NewReader(sec[16+coff:]))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, maxHNTextBytes+1))
	if err != nil {
		return nil, err
	}
	if len(out) > maxHNTextBytes {
		return nil, fmt.Errorf("%w: decompressed HN text too large", ErrInvalid)
	}
	return out, nil
}

func parseHNPage(sec []byte, oldStyle bool) (string, [][4]int) {
	var sb strings.Builder
	var figures [][4]int
	dec := simplifiedchinese.GB18030.NewDecoder()

	decodePair := func(hi, lo byte) string {
		code := uint16(hi)<<8 | uint16(lo)
		switch code {
		case 0xA389:
			return "\t"
		case 0xA38A:
			return "\n"
		case 0xA38D:
			return "\r"
		case 0xA3A0:
			return " "
		}
		if hi == 0 && lo == 0 {
			return ""
		}
		if hi == 0 && lo < 0x80 {
			return string([]byte{lo})
		}
		if out, err := dec.Bytes([]byte{hi, lo}); err == nil {
			return string(out)
		}
		return ""
	}

	off := 0
	n := len(sec)
	for off <= n-2 {
		code := binary.LittleEndian.Uint16(sec[off : off+2])
		off += 2
		switch {
		case code == 0x800A:
			if off+26 > n {
				return cleanHNText(sb.String()), figures
			}
			ox := int(binary.LittleEndian.Uint16(sec[off+2 : off+4]))
			oy := int(binary.LittleEndian.Uint16(sec[off+4 : off+6]))
			sx := int(binary.LittleEndian.Uint16(sec[off+6 : off+8]))
			sy := int(binary.LittleEndian.Uint16(sec[off+8 : off+10]))
			figures = append(figures, [4]int{ox, oy, sx, sy})
			off += 26

		case !oldStyle && code == 0x8001:
			if off+6 > n {
				return cleanHNText(sb.String()), figures
			}
			sb.WriteString(decodePair(sec[off+5], sec[off+4]))
			off += 6

		case oldStyle && (code == 0x8001 || code == 0x8070):
			off += 2
			if code == 0x8001 {
				sb.WriteByte('\n')
			}
			for off+4 <= n {
				if sec[off+1] == 0x80 {
					break
				}
				sb.WriteString(decodePair(sec[off+3], sec[off+2]))
				off += 4
			}

		default:
			// Advance only the 2 bytes already consumed by the dispatch code so any
			// 2 (mod 4)-byte unknown record resynchronizes on the next 0x8001/0x800A marker.
		}
	}
	return cleanHNText(sb.String()), figures
}

func cleanHNText(s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	s = strings.ReplaceAll(s, "\r", "")
	return s
}

func findRedundantImages(data []byte, initialOffset, imagesPerPage int) int {
	var stride int
	switch imagesPerPage {
	case 4:
		stride = 2
	case 9:
		stride = 3
	case 16:
		stride = 4
	case 25:
		stride = 5
	case 36:
		stride = 6
	case 49:
		stride = 7
	case 64:
		stride = 8
	case 81:
		stride = 9
	case 100:
		stride = 10
	default:
		return imagesPerPage
	}

	sizes := make([]int, 0, imagesPerPage)
	cur := initialOffset
	for j := 0; j < imagesPerPage; j++ {
		if cur < 0 || cur > len(data) || len(data)-cur < 12 {
			return imagesPerPage
		}
		imgOff := int(int32(binary.LittleEndian.Uint32(data[cur+4 : cur+8])))
		imgSize := int(int32(binary.LittleEndian.Uint32(data[cur+8 : cur+12])))
		if imgSize < 0 || imgOff < 0 || imgOff > len(data) || imgSize > len(data)-imgOff {
			return imagesPerPage
		}
		if j >= stride && imgSize != sizes[j-stride] {
			return imagesPerPage
		}
		sizes = append(sizes, imgSize)
		cur = imgOff + imgSize
	}
	return stride
}

func extractHNText(ctx context.Context, data []byte) (string, int, error) {
	hdr, err := parseHNHeader(data)
	if err != nil {
		return "", 0, err
	}
	infos, err := readHNPageInfos(data, hdr)
	if err != nil {
		return "", 0, err
	}
	var sb strings.Builder
	for i, info := range infos {
		if ctx != nil && i&15 == 0 {
			if err := ctx.Err(); err != nil {
				return "", i, err
			}
		}
		sec, err := readHNTextSection(data, info)
		if err != nil || len(sec) == 0 {
			continue
		}
		oldStyle := info.nextDataOffset > info.dataOffset
		text, _ := parseHNPage(sec, oldStyle)
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(text)
	}
	return sb.String(), hdr.pageNum, nil
}

func convertHN(ctx context.Context, data []byte) ([]byte, error) {
	hdr, err := parseHNHeader(data)
	if err != nil {
		return nil, err
	}
	infos, err := readHNPageInfos(data, hdr)
	if err != nil {
		return nil, err
	}

	var pages []hnPDFPage
	for i, info := range infos {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		var figures [][4]int
		if sec, err := readHNTextSection(data, info); err == nil && len(sec) > 0 {
			oldStyle := info.nextDataOffset > info.dataOffset
			_, figures = parseHNPage(sec, oldStyle)
		}

		curOff := info.dataOffset + info.textSize
		imgCount := info.imagesPerPage
		if imgCount <= 0 {
			continue
		}
		imgCount = findRedundantImages(data, curOff, imgCount)

		pageImgs := make([]hnImage, 0, imgCount)
		for j := 0; j < imgCount; j++ {
			if curOff < 0 || curOff > len(data) || len(data)-curOff < 12 {
				return nil, fmt.Errorf("%w: truncated HN image header on page %d", ErrInvalid, i+1)
			}
			imgType := int(int32(binary.LittleEndian.Uint32(data[curOff : curOff+4])))
			imgOff := int(int32(binary.LittleEndian.Uint32(data[curOff+4 : curOff+8])))
			imgSize := int(int32(binary.LittleEndian.Uint32(data[curOff+8 : curOff+12])))
			if imgOff < 0 || imgSize <= 0 || imgOff > len(data) || imgSize > len(data)-imgOff {
				return nil, fmt.Errorf("%w: invalid HN image bounds on page %d", ErrInvalid, i+1)
			}
			raw := data[imgOff : imgOff+imgSize]
			curOff = imgOff + imgSize

			img, err := decodeHNImage(ctx, imgType, raw)
			if err != nil {
				return nil, fmt.Errorf("page %d image %d: %w", i+1, j+1, err)
			}
			pageImgs = append(pageImgs, img)
		}

		if len(pageImgs) == 0 {
			continue
		}
		if len(pageImgs) > 1 && len(figures) >= len(pageImgs) && figures[0][0] == 0 && figures[0][1] == 0 {
			pages = append(pages, hnPDFPage{
				images:  pageImgs,
				figures: figures[:len(pageImgs)],
			})
		} else {
			for _, img := range pageImgs {
				pages = append(pages, hnPDFPage{images: []hnImage{img}})
			}
		}
	}

	if len(pages) == 0 {
		return nil, ErrPureTextHN
	}

	pdfBytes, err := buildImagePDF(pages)
	if err != nil {
		return nil, err
	}

	toc, _ := ParseTOC(data)
	if len(toc) > 0 {
		if withOutlines, oerr := attachOutlines(ctx, pdfBytes, toc); oerr == nil {
			pdfBytes = withOutlines
		}
	}
	return pdfBytes, nil
}

func decodeHNImage(ctx context.Context, imgType int, raw []byte) (hnImage, error) {
	switch imgType {
	case 0: // JBIG1 (CNKI JBigCodec)
		if len(raw) <= 48 {
			return hnImage{}, fmt.Errorf("%w: JBIG image too short", ErrInvalid)
		}
		w := int(binary.LittleEndian.Uint32(raw[4:8]))
		h := int(binary.LittleEndian.Uint32(raw[8:12]))
		bpp := int(binary.LittleEndian.Uint16(raw[14:16]))
		if bpp != 0 && bpp != 1 {
			return hnImage{}, fmt.Errorf("%w: unsupported JBIG bpp %d", ErrInvalid, bpp)
		}
		if w <= 0 || h <= 0 || w > maxJBIGDimension || h > maxJBIGDimension {
			return hnImage{}, fmt.Errorf("%w: invalid JBIG dimensions %dx%d", ErrInvalid, w, h)
		}
		bpl := ((w + 31) >> 5) << 2
		bits, err := DecodeJBIG(ctx, raw[48:], w, h, bpl)
		if err != nil {
			return hnImage{}, err
		}
		comp, err := flateCompress(bits)
		if err != nil {
			return hnImage{}, err
		}
		return hnImage{
			width:      w,
			height:     h,
			bpc:        1,
			colorSpace: "DeviceGray",
			filter:     "FlateDecode",
			data:       comp,
			flip:       false,
		}, nil

	case 1, 2: // JPEG (1 = normal, 2 = upside-down)
		w, h, cs, err := parseJPEGHeader(raw)
		if err != nil {
			return hnImage{}, err
		}
		return hnImage{
			width:      w,
			height:     h,
			bpc:        8,
			colorSpace: cs,
			filter:     "DCTDecode",
			data:       raw,
			flip:       imgType == 2,
		}, nil

	case 3: // JBIG2
		if len(raw) <= 48 {
			return hnImage{}, fmt.Errorf("%w: JBIG2 image too short", ErrInvalid)
		}
		bits, w, h, err := jbig2.Decode(ctx, raw[48:], nil)
		if err != nil {
			return hnImage{}, fmt.Errorf("jbig2 decode: %w", err)
		}
		if w <= 0 || h <= 0 {
			return hnImage{}, fmt.Errorf("%w: empty JBIG2 page", ErrInvalid)
		}
		comp, err := flateCompress(bits)
		if err != nil {
			return hnImage{}, err
		}
		return hnImage{
			width:      w,
			height:     h,
			bpc:        1,
			colorSpace: "DeviceGray",
			filter:     "FlateDecode",
			data:       comp,
			flip:       false,
		}, nil

	default:
		return hnImage{}, fmt.Errorf("%w: unknown HN image type %d", ErrUnsupported, imgType)
	}
}

func parseJPEGHeader(raw []byte) (width, height int, colorSpace string, err error) {
	cfg, decErr := jpeg.DecodeConfig(bytes.NewReader(raw))
	if decErr == nil && cfg.Width > 0 && cfg.Height > 0 {
		switch cfg.ColorModel {
		case color.GrayModel:
			return cfg.Width, cfg.Height, "DeviceGray", nil
		case color.CMYKModel:
			return cfg.Width, cfg.Height, "DeviceCMYK", nil
		default:
			return cfg.Width, cfg.Height, "DeviceRGB", nil
		}
	}
	// Fallback: scan JPEG SOF0/SOF1/SOF2 markers directly.
	for i := 0; i+9 < len(raw); i++ {
		if raw[i] != 0xFF {
			continue
		}
		m := raw[i+1]
		if m == 0xC0 || m == 0xC1 || m == 0xC2 {
			h := int(binary.BigEndian.Uint16(raw[i+5 : i+7]))
			w := int(binary.BigEndian.Uint16(raw[i+7 : i+9]))
			comp := int(raw[i+9])
			if w > 0 && h > 0 {
				cs := "DeviceRGB"
				if comp == 1 {
					cs = "DeviceGray"
				} else if comp == 4 {
					cs = "DeviceCMYK"
				}
				return w, h, cs, nil
			}
		}
	}
	return 0, 0, "", fmt.Errorf("%w: invalid JPEG image (%v)", ErrInvalid, decErr)
}

func flateCompress(raw []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildImagePDF(pages []hnPDFPage) ([]byte, error) {
	if len(pages) == 0 {
		return nil, ErrNoPages
	}

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")

	// Object 1: Catalog, Object 2: Pages.
	offsets := []int{0} // 1-based object offsets (offsets[0] unused)
	allocObj := func() int {
		id := len(offsets)
		offsets = append(offsets, 0)
		return id
	}
	writeObj := func(id int, body []byte) {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n", id)
		buf.Write(body)
		buf.WriteString("\nendobj\n")
	}

	catalogID := allocObj() // 1
	pagesID := allocObj()   // 2
	pageIDs := make([]int, 0, len(pages))

	for _, pg := range pages {
		bg := pg.images[0]
		pageW := float64(bg.width) * 72.0 / hnDefaultDPI
		pageH := float64(bg.height) * 72.0 / hnDefaultDPI
		if pageW < 3 {
			pageW = 595
		}
		if pageH < 3 {
			pageH = 842
		}

		imgIDs := make([]int, len(pg.images))
		for k, im := range pg.images {
			id := allocObj()
			imgIDs[k] = id
			var obj bytes.Buffer
			fmt.Fprintf(&obj, "<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent %d /Filter /%s /Length %d >>\nstream\n",
				im.width, im.height, im.colorSpace, im.bpc, im.filter, len(im.data))
			obj.Write(im.data)
			obj.WriteString("\nendstream")
			writeObj(id, obj.Bytes())
		}

		var content strings.Builder
		if bg.flip {
			fmt.Fprintf(&content, "q\n%.4f 0 0 %.4f 0 %.4f cm\n/Im0 Do\nQ\n", pageW, -pageH, pageH)
		} else {
			fmt.Fprintf(&content, "q\n%.4f 0 0 %.4f 0 0 cm\n/Im0 Do\nQ\n", pageW, pageH)
		}

		for k := 1; k < len(pg.images); k++ {
			im := pg.images[k]
			imW := float64(im.width) * 72.0 / hnDefaultDPI
			imH := float64(im.height) * 72.0 / hnDefaultDPI
			ox := float64(pg.figures[k][0]) / hnDefaultDPI * 72.0 / hnFigureCoordScale
			oy := float64(pg.figures[k][1]) / hnDefaultDPI * 72.0 / hnFigureCoordScale
			if im.flip {
				fmt.Fprintf(&content, "q\n%.4f 0 0 %.4f %.4f %.4f cm\n/Im%d Do\nQ\n", imW, -imH, ox, pageH-oy, k)
			} else {
				fmt.Fprintf(&content, "q\n%.4f 0 0 %.4f %.4f %.4f cm\n/Im%d Do\nQ\n", imW, imH, ox, pageH-oy-imH, k)
			}
		}

		contentBytes := []byte(content.String())
		contentID := allocObj()
		var cObj bytes.Buffer
		fmt.Fprintf(&cObj, "<< /Length %d >>\nstream\n", len(contentBytes))
		cObj.Write(contentBytes)
		cObj.WriteString("\nendstream")
		writeObj(contentID, cObj.Bytes())

		var xobj strings.Builder
		xobj.WriteString("<<")
		for k, id := range imgIDs {
			fmt.Fprintf(&xobj, " /Im%d %d 0 R", k, id)
		}
		xobj.WriteString(" >>")

		pageID := allocObj()
		pageIDs = append(pageIDs, pageID)
		pageBody := fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %.4f %.4f] /Resources << /XObject %s >> /Contents %d 0 R >>",
			pagesID, pageW, pageH, xobj.String(), contentID)
		writeObj(pageID, []byte(pageBody))
	}

	var kids strings.Builder
	kids.WriteByte('[')
	for i, id := range pageIDs {
		if i > 0 {
			kids.WriteByte(' ')
		}
		fmt.Fprintf(&kids, "%d 0 R", id)
	}
	kids.WriteByte(']')

	writeObj(pagesID, []byte(fmt.Sprintf("<< /Type /Pages /Kids %s /Count %d >>", kids.String(), len(pageIDs))))
	writeObj(catalogID, []byte(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesID)))

	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", len(offsets))
	buf.WriteString("0000000000 65535 f \n")
	for i := 1; i < len(offsets); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		len(offsets), catalogID, xrefOffset)

	return buf.Bytes(), nil
}

func attachOutlines(ctx context.Context, pdfBytes []byte, toc []TOCEntry) ([]byte, error) {
	if len(toc) == 0 {
		return pdfBytes, nil
	}
	doc, err := pdf.Open(bytes.NewReader(pdfBytes), int64(len(pdfBytes)), pdf.Options{})
	if err != nil {
		return nil, err
	}
	defer doc.Close()
	outlines := BuildOutlines(toc, doc.NumPages())
	if len(outlines) == 0 {
		return pdfBytes, nil
	}
	return zotero.WriteOutline(ctx, doc, outlines)
}
