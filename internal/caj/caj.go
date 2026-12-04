package caj

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
)

var kdhPassphrase = []byte("FZHMEI")

// ConvertToPDF converts a CNKI CAJ/HN/C8/KDH/PDF-in-CAJ byte stream into a standard PDF.
// The original input slice is never modified.
func ConvertToPDF(ctx context.Context, data []byte) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch Detect(data) {
	case FormatPDF:
		return convertPDF(ctx, data)
	case FormatCAJ:
		return convertCAJ(ctx, data)
	case FormatHN, FormatC8:
		return convertHN(ctx, data)
	case FormatKDH:
		return convertKDH(ctx, data)
	case FormatTEB:
		return nil, fmt.Errorf("%w: TEB 格式暂不支持", ErrUnsupported)
	default:
		return nil, fmt.Errorf("%w: 无法识别的文件头", ErrUnsupported)
	}
}

// ExtractText extracts text directly from HN/C8 containers without rasterizing page images.
// For PDF-backed containers (CAJ/KDH/PDF), it returns ErrUnsupported so callers can convert
// to PDF and run the standard PDF text extractor.
func ExtractText(ctx context.Context, data []byte) (string, int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	switch Detect(data) {
	case FormatHN, FormatC8:
		return extractHNText(ctx, data)
	default:
		return "", 0, ErrUnsupported
	}
}

func convertPDF(ctx context.Context, data []byte) ([]byte, error) {
	trimmed := data
	if bytes.HasPrefix(trimmed, []byte{0xEF, 0xBB, 0xBF}) {
		trimmed = trimmed[3:]
	}
	doc, err := pdf.Open(bytes.NewReader(trimmed), int64(len(trimmed)), pdf.Options{})
	if err != nil {
		if errors.Is(err, cos.ErrPassword) {
			return nil, ErrEncrypted
		}
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	pages := doc.NumPages()
	doc.Close()
	if pages <= 0 {
		return nil, ErrNoPages
	}
	out := make([]byte, len(trimmed))
	copy(out, trimmed)
	return out, nil
}

func convertKDH(ctx context.Context, data []byte) ([]byte, error) {
	const headerLen = 254
	if len(data) <= headerLen {
		return nil, fmt.Errorf("%w: KDH 文件过短", ErrInvalid)
	}
	src := data[headerLen:]
	dec := make([]byte, len(src))
	for i, b := range src {
		dec[i] = b ^ kdhPassphrase[i%len(kdhPassphrase)]
	}

	pdfStart := bytes.Index(dec, []byte("%PDF-"))
	if pdfStart < 0 {
		return nil, ErrEncrypted
	}
	dec = dec[pdfStart:]
	if eofPos := bytes.LastIndex(dec, []byte("%%EOF")); eofPos >= 0 {
		dec = dec[:eofPos+5]
	}

	clean, err := rewriteAndValidatePDF(ctx, dec)
	if err != nil {
		return nil, err
	}
	return clean, nil
}

func convertCAJ(ctx context.Context, data []byte) ([]byte, error) {
	if len(data) < 0x114 {
		return nil, fmt.Errorf("%w: CAJ 文件头不完整", ErrInvalid)
	}
	pageNum := int(int32(binary.LittleEndian.Uint32(data[0x10:0x14])))
	pdfStart, err := locateCAJPDFStart(data)
	if err != nil {
		return nil, err
	}
	pdfEnd := bytes.LastIndex(data[pdfStart:], []byte("endobj"))
	if pdfEnd < 0 {
		return nil, fmt.Errorf("%w: CAJ 内嵌 PDF 缺少 endobj", ErrInvalid)
	}
	body := data[pdfStart : pdfStart+pdfEnd+len("endobj")]

	var raw bytes.Buffer
	if !bytes.HasPrefix(body, []byte("%PDF-")) {
		raw.WriteString("%PDF-1.3\r\n")
	}
	raw.Write(body)
	raw.WriteString("\r\n")

	repaired, err := repairCAJPageTree(ctx, raw.Bytes(), pageNum)
	if err != nil {
		return nil, err
	}

	clean, err := rewriteAndValidatePDF(ctx, repaired)
	if err != nil {
		return nil, err
	}

	toc, _ := ParseTOC(data)
	if len(toc) > 0 {
		if withOutlines, oerr := attachOutlines(ctx, clean, toc); oerr == nil {
			clean = withOutlines
		}
	}
	return clean, nil
}

func locateCAJPDFStart(data []byte) (int, error) {
	// Primary method: indirect pointer at 0x14 -> 4-byte offset to PDF start.
	if len(data) >= 0x18 {
		ptr := int(int32(binary.LittleEndian.Uint32(data[0x14:0x18])))
		if ptr >= 0 && ptr+4 <= len(data) {
			start := int(int32(binary.LittleEndian.Uint32(data[ptr : ptr+4])))
			if start > 0 && start < len(data) && looksLikePDFBody(data[start:]) {
				return start, nil
			}
		}
	}

	// Fallback: search right after TOC entries for %PDF- or first indirect object.
	searchFrom := 0x114
	if len(data) >= 0x114 {
		tocNum := int(int32(binary.LittleEndian.Uint32(data[0x110:0x114])))
		if tocNum >= 0 && tocNum <= maxTOCEntries {
			cand := int64(0x114) + int64(tocNum)*tocEntrySize
			if cand < int64(len(data)) {
				searchFrom = int(cand)
			}
		}
	}
	tail := data[searchFrom:]
	if idx := bytes.Index(tail, []byte("%PDF-")); idx >= 0 {
		return searchFrom + idx, nil
	}
	if idx := findFirstIndirectObj(tail); idx >= 0 {
		return searchFrom + idx, nil
	}
	return 0, fmt.Errorf("%w: 无法定位 CAJ 内嵌 PDF 数据", ErrInvalid)
}

func looksLikePDFBody(b []byte) bool {
	s := bytes.TrimLeft(b[:min(len(b), 64)], " \t\r\n")
	if bytes.HasPrefix(s, []byte("%PDF-")) {
		return true
	}
	return findFirstIndirectObj(b[:min(len(b), 256)]) >= 0
}

func findFirstIndirectObj(b []byte) int {
	for i := 0; i < len(b); {
		j := bytes.Index(b[i:], []byte(" obj"))
		if j < 0 {
			return -1
		}
		p := i + j
		i = p + 4
		if p+4 < len(b) && cos.IsRegular(b[p+4]) {
			continue
		}
		// Walk backward over "<num> <gen>".
		q := p - 1
		for q >= 0 && cos.IsSpace(b[q]) {
			q--
		}
		ge := q + 1
		for q >= 0 && b[q] >= '0' && b[q] <= '9' {
			q--
		}
		gs := q + 1
		if gs == ge || ge-gs > 5 {
			continue
		}
		for q >= 0 && cos.IsSpace(b[q]) {
			q--
		}
		ne := q + 1
		if ne == gs {
			continue
		}
		for q >= 0 && b[q] >= '0' && b[q] <= '9' {
			q--
		}
		ns := q + 1
		if ns == ne || ne-ns > 10 {
			continue
		}
		if q >= 0 && cos.IsRegular(b[q]) {
			continue
		}
		return ns
	}
	return -1
}

type scannedObj struct {
	num       uint32
	typ       string // Catalog, Pages, Page, etc.
	parentNum uint32
	hasParent bool
	count     int
	pagesRef  uint32 // for Catalog /Pages
}

const maxPDFObjectNum = 1 << 22

func repairCAJPageTree(ctx context.Context, raw []byte, headerPageNum int) ([]byte, error) {
	scanned, err := scanIndirectObjects(ctx, raw)
	if err != nil {
		return nil, err
	}
	if len(scanned) == 0 {
		return nil, fmt.Errorf("%w: CAJ 内嵌 PDF 无有效对象", ErrInvalid)
	}

	// Deduplicate incrementally updated objects, keeping each object's latest definition
	// while preserving deterministic first-appearance order.
	var objs []scannedObj
	objIndex := make(map[uint32]int, len(scanned))
	for _, o := range scanned {
		if idx, dup := objIndex[o.num]; dup {
			objs[idx] = o
		} else {
			objIndex[o.num] = len(objs)
			objs = append(objs, o)
		}
	}

	exists := make(map[uint32]*scannedObj, len(objs))
	var maxNum uint32
	var catalogs []*scannedObj
	var pagesObjs []*scannedObj
	var pageObjs []*scannedObj

	for i := range objs {
		o := &objs[i]
		if o.num > maxNum {
			maxNum = o.num
		}
		exists[o.num] = o
		switch o.typ {
		case "Catalog":
			catalogs = append(catalogs, o)
		case "Pages":
			pagesObjs = append(pagesObjs, o)
		case "Page":
			pageObjs = append(pageObjs, o)
		}
	}

	// Collect all referenced /Parent object numbers in deterministic appearance order.
	var parentOrder []uint32
	parentSeen := map[uint32]bool{}
	kidsByParent := map[uint32][]*scannedObj{}
	for i := range objs {
		o := &objs[i]
		if !o.hasParent || o.parentNum == 0 {
			continue
		}
		if o.typ != "Page" && o.typ != "Pages" {
			continue
		}
		kidsByParent[o.parentNum] = append(kidsByParent[o.parentNum], o)
		if !parentSeen[o.parentNum] {
			parentSeen[o.parentNum] = true
			parentOrder = append(parentOrder, o.parentNum)
		}
	}

	var existingParents []uint32
	var missingParents []uint32
	for _, p := range parentOrder {
		if _, ok := exists[p]; ok {
			existingParents = append(existingParents, p)
		} else {
			missingParents = append(missingParents, p)
		}
	}

	// If a valid Catalog already points to an existing Pages object and no parent is missing,
	// point trailer /Root directly at it without overwriting its extra entries.
	var validCatalogNum uint32
	for _, cat := range catalogs {
		if cat.pagesRef != 0 {
			if target, ok := exists[cat.pagesRef]; ok && target.typ == "Pages" && len(missingParents) == 0 {
				validCatalogNum = cat.num
			}
		}
	}

	var out bytes.Buffer
	out.Write(raw)

	if validCatalogNum != 0 {
		fmt.Fprintf(&out, "\r\ntrailer\r\n<< /Root %d 0 R >>\r\n%%%%EOF\n", validCatalogNum)
		return out.Bytes(), nil
	}

	allocNum := func() uint32 {
		for {
			maxNum++
			if _, used := exists[maxNum]; !used && !parentSeen[maxNum] {
				exists[maxNum] = &scannedObj{num: maxNum}
				return maxNum
			}
		}
	}

	kidCount := func(kids []*scannedObj) int {
		total := 0
		for _, k := range kids {
			if k.typ == "Pages" && k.count > 0 {
				total += k.count
			} else {
				total++
			}
		}
		return total
	}

	writePagesObj := func(num uint32, parent uint32, kidNums []uint32, count int) {
		var ks strings.Builder
		ks.WriteByte('[')
		for i, kn := range kidNums {
			if i > 0 {
				ks.WriteByte(' ')
			}
			fmt.Fprintf(&ks, "%d 0 R", kn)
		}
		ks.WriteByte(']')
		if parent != 0 {
			fmt.Fprintf(&out, "%d 0 obj\r\n<< /Type /Pages /Parent %d 0 R /Kids %s /Count %d >>\r\nendobj\r\n",
				num, parent, ks.String(), count)
		} else {
			fmt.Fprintf(&out, "%d 0 obj\r\n<< /Type /Pages /Kids %s /Count %d >>\r\nendobj\r\n",
				num, ks.String(), count)
		}
	}

	var rootPagesNum uint32

	switch {
	case len(missingParents) > 1:
		// Multiple missing intermediate /Pages nodes -> synthesize each plus a new root /Pages.
		rootPagesNum = allocNum()
		totalCount := 0
		for _, mp := range missingParents {
			kids := kidsByParent[mp]
			nums := make([]uint32, 0, len(kids))
			for _, k := range kids {
				nums = append(nums, k.num)
			}
			c := kidCount(kids)
			totalCount += c
			writePagesObj(mp, rootPagesNum, nums, c)
		}
		if totalCount == 0 && headerPageNum > 0 {
			totalCount = headerPageNum
		}
		writePagesObj(rootPagesNum, 0, missingParents, totalCount)

	case len(missingParents) == 1:
		// Single missing root /Pages object referenced by pages or sub-Pages nodes.
		rootPagesNum = missingParents[0]
		kids := kidsByParent[rootPagesNum]
		nums := make([]uint32, 0, len(kids))
		for _, k := range kids {
			nums = append(nums, k.num)
		}
		c := kidCount(kids)
		if c == 0 && headerPageNum > 0 {
			c = headerPageNum
		}
		writePagesObj(rootPagesNum, 0, nums, c)

	case len(existingParents) > 0:
		// Root /Pages exists; pick the one without a /Parent (or first existing Pages).
		for _, p := range existingParents {
			if o := exists[p]; o != nil && !o.hasParent {
				rootPagesNum = p
				break
			}
		}
		if rootPagesNum == 0 {
			for _, o := range pagesObjs {
				if !o.hasParent {
					rootPagesNum = o.num
					break
				}
			}
		}
		if rootPagesNum == 0 {
			rootPagesNum = existingParents[0]
		}

	case len(pageObjs) > 0:
		// No /Parent links at all; wrap loose /Type /Page objects under a synthetic /Pages root.
		rootPagesNum = allocNum()
		nums := make([]uint32, 0, len(pageObjs))
		for _, p := range pageObjs {
			nums = append(nums, p.num)
		}
		writePagesObj(rootPagesNum, 0, nums, len(nums))

	default:
		return nil, ErrNoPages
	}

	// Preserve an existing Catalog if it already points to rootPagesNum (keeping /PageLabels, /Names, /Metadata).
	var catalogNum uint32
	for _, cat := range catalogs {
		if cat.pagesRef == rootPagesNum {
			catalogNum = cat.num
		}
	}
	if catalogNum == 0 {
		if len(catalogs) > 0 {
			catalogNum = catalogs[len(catalogs)-1].num
		} else {
			catalogNum = allocNum()
		}
		fmt.Fprintf(&out, "%d 0 obj\r\n<< /Type /Catalog /Pages %d 0 R >>\r\nendobj\r\n", catalogNum, rootPagesNum)
	}
	fmt.Fprintf(&out, "trailer\r\n<< /Root %d 0 R >>\r\n%%%%EOF\n", catalogNum)
	return out.Bytes(), nil
}

// scanIndirectObjects scans top-level PDF indirect objects while skipping stream payloads.
func scanIndirectObjects(ctx context.Context, raw []byte) ([]scannedObj, error) {
	var objs []scannedObj
	n := len(raw)
	i := 0
	steps := 0
	for i < n {
		steps++
		if ctx != nil && steps&63 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		j := bytes.Index(raw[i:], []byte(" obj"))
		if j < 0 {
			break
		}
		p := i + j
		afterObj := p + 4
		if afterObj < n && cos.IsRegular(raw[afterObj]) {
			i = afterObj
			continue
		}

		// Verify "<num> <gen>" immediately precedes " obj".
		q := p - 1
		for q >= 0 && cos.IsSpace(raw[q]) {
			q--
		}
		ge := q + 1
		for q >= 0 && raw[q] >= '0' && raw[q] <= '9' {
			q--
		}
		gs := q + 1
		if gs == ge || ge-gs > 5 {
			i = afterObj
			continue
		}
		for q >= 0 && cos.IsSpace(raw[q]) {
			q--
		}
		ne := q + 1
		if ne == gs {
			i = afterObj
			continue
		}
		for q >= 0 && raw[q] >= '0' && raw[q] <= '9' {
			q--
		}
		ns := q + 1
		if ns == ne || ne-ns > 10 {
			i = afterObj
			continue
		}
		if q >= 0 && cos.IsRegular(raw[q]) {
			i = afterObj
			continue
		}

		num, ok := parseObjectNum(raw[ns:ne])
		if !ok {
			i = afterObj
			continue
		}
		bodyStart := afterObj

		// Find end of this object, skipping any embedded stream ... endstream section.
		// Search for "stream" only inside the current object window [searchPos, searchPos+nextEndObj)
		// to avoid O(N^2) scanning across large files.
		searchPos := bodyStart
		endObjPos := -1
		for searchPos < n {
			nextEndObj := bytes.Index(raw[searchPos:], []byte("endobj"))
			if nextEndObj < 0 {
				break
			}
			window := raw[searchPos : searchPos+nextEndObj]
			nextStream := bytes.Index(window, []byte("stream"))
			if nextStream >= 0 {
				absStream := searchPos + nextStream
				isEndStream := absStream >= 3 && bytes.Equal(raw[absStream-3:absStream], []byte("end"))
				if !isEndStream && isStreamKeyword(raw, absStream) {
					es := bytes.Index(raw[absStream+6:], []byte("endstream"))
					if es >= 0 {
						searchPos = absStream + 6 + es + len("endstream")
						continue
					}
				}
				searchPos = absStream + 6
				continue
			}
			endObjPos = searchPos + nextEndObj
			break
		}

		var dictBytes []byte
		if endObjPos >= 0 {
			dictBytes = raw[bodyStart:endObjPos]
			i = endObjPos + len("endobj")
		} else {
			dictBytes = raw[bodyStart:min(bodyStart+4096, n)]
			i = n
		}

		// cos.NewParser stops naturally at the closing ">>" of the object dictionary,
		// so we must NOT truncate on raw "stream" substrings (which breaks names like /BitstreamVeraSans).
		so := scannedObj{num: num}
		if parsed, err := cos.NewParser(dictBytes).Parse(); err == nil {
			if d, ok := parsed.(cos.Dict); ok {
				if t, ok := d["Type"].(cos.Name); ok {
					so.typ = string(t)
				}
				if ref, ok := d["Parent"].(cos.Ref); ok {
					so.parentNum = ref.Num
					so.hasParent = true
				}
				if c, ok := d["Count"].(cos.Int); ok {
					so.count = int(c)
				}
				if ref, ok := d["Pages"].(cos.Ref); ok {
					so.pagesRef = ref.Num
				}
			}
		}
		objs = append(objs, so)
	}
	return objs, nil
}

func isStreamKeyword(b []byte, pos int) bool {
	if pos > 0 && cos.IsRegular(b[pos-1]) {
		return false
	}
	end := pos + len("stream")
	if end >= len(b) {
		return false
	}
	return b[end] == '\r' || b[end] == '\n'
}

func parseObjectNum(b []byte) (uint32, bool) {
	var v uint64
	for _, c := range b {
		v = v*10 + uint64(c-'0')
		if v >= maxPDFObjectNum {
			return 0, false
		}
	}
	if v == 0 {
		return 0, false
	}
	return uint32(v), true
}

func rewriteAndValidatePDF(ctx context.Context, raw []byte) ([]byte, error) {
	cdoc, err := cos.OpenBytes(raw, cos.Options{})
	if err != nil {
		if errors.Is(err, cos.ErrPassword) {
			return nil, ErrEncrypted
		}
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	clean, err := cdoc.Rewrite(ctx)
	cdoc.Close()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}

	pdoc, err := pdf.Open(bytes.NewReader(clean), int64(len(clean)), pdf.Options{})
	if err != nil {
		if errors.Is(err, cos.ErrPassword) {
			return nil, ErrEncrypted
		}
		return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	pages := pdoc.NumPages()
	pdoc.Close()
	if pages <= 0 {
		return nil, ErrNoPages
	}
	return clean, nil
}
