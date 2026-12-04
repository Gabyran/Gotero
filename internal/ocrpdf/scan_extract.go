package ocrpdf

import (
	"context"
	"math"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/filter"
	"gotero/internal/pdf/geom"
)

// scannedPageInfo describes a page whose visible content consists solely of a
// single raster image XObject (the standard layout of scanned PDFs).
type scannedPageInfo struct {
	stream      *cos.Stream
	imgW, imgH  int
	ctm         geom.Matrix // maps unit image square [0,1]x[0,1] to PDF user space
	nativeScale float64     // pixels per PDF point at native image resolution
	directOK    bool        // safe to pass raw DCT/JPX stream bytes directly to native OCR
}

// inspectScannedPage inspects a page's content stream to see if it is a pure
// single-image scan. It never decodes image bytes.
func inspectScannedPage(doc *pdf.Document, p *pdf.Page) (scannedPageInfo, bool) {
	if doc == nil || p == nil || p.Resources == nil {
		return scannedPageInfo{}, false
	}
	xobjs, _ := cos.AsDict(doc.COS().Resolve(p.Resources["XObject"]))
	if len(xobjs) == 0 {
		return scannedPageInfo{}, false
	}
	content, err := p.Contents()
	if err != nil || len(content) == 0 {
		return scannedPageInfo{}, false
	}

	parser := cos.NewParser(content)
	lx := parser.Lexer()
	ctm := geom.Identity
	var stack []geom.Matrix
	var args []cos.Object

	var foundName cos.Name
	var foundCTM geom.Matrix
	doCount := 0

	for {
		o, err := parser.Parse()
		if err != nil {
			if lx.Pos() >= len(content) {
				break
			}
			return scannedPageInfo{}, false
		}
		kw, ok := o.(cos.Keyword)
		if !ok {
			if len(args) < 32 {
				args = append(args, o)
			}
			continue
		}
		switch string(kw) {
		case "q":
			stack = append(stack, ctm)
		case "Q":
			if len(stack) > 0 {
				ctm = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			}
		case "cm":
			if len(args) >= 6 {
				var m geom.Matrix
				valid := true
				for i := 0; i < 6; i++ {
					v, ok := cos.AsFloat(args[len(args)-6+i])
					if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
						valid = false
						break
					}
					m[i] = v
				}
				if valid {
					ctm = m.Mul(ctm)
				}
			}
		case "Do":
			if len(args) == 0 {
				return scannedPageInfo{}, false
			}
			name, ok := args[len(args)-1].(cos.Name)
			if !ok {
				return scannedPageInfo{}, false
			}
			doCount++
			if doCount > 1 {
				return scannedPageInfo{}, false
			}
			foundName = name
			foundCTM = ctm
		case "Tj", "TJ", "'", "\"",
			"S", "s", "f", "F", "f*", "B", "B*", "b", "b*",
			"BI", "sh":
			// Page has text, painted vector paths, inline images, or shadings.
			return scannedPageInfo{}, false
		}
		args = args[:0]
	}

	if doCount != 1 {
		return scannedPageInfo{}, false
	}
	stream, ok := doc.COS().Resolve(xobjs[foundName]).(*cos.Stream)
	if !ok || stream == nil {
		return scannedPageInfo{}, false
	}
	if sub, _ := cos.AsName(stream.Dict["Subtype"]); sub != "Image" {
		return scannedPageInfo{}, false
	}
	if im, _ := cos.AsBool(stream.Dict["ImageMask"]); im {
		return scannedPageInfo{}, false
	}
	imgW, okW := cos.AsInt(stream.Dict["Width"])
	imgH, okH := cos.AsInt(stream.Dict["Height"])
	if !okW || !okH || imgW <= 0 || imgH <= 0 {
		return scannedPageInfo{}, false
	}

	rectW := math.Hypot(foundCTM[0], foundCTM[1])
	rectH := math.Hypot(foundCTM[2], foundCTM[3])
	if rectW <= 0 || rectH <= 0 {
		return scannedPageInfo{}, false
	}
	nativeScale := math.Max(float64(imgW)/rectW, float64(imgH)/rectH)
	info := scannedPageInfo{
		stream:      stream,
		imgW:        int(imgW),
		imgH:        int(imgH),
		ctm:         foundCTM,
		nativeScale: nativeScale,
	}

	// Determine whether raw compressed JPEG/JP2 bytes can be sent directly to
	// native OCR without software decoding or resampling.
	if p.Rotate == 0 &&
		foundCTM[0] > 0 && foundCTM[3] > 0 &&
		math.Abs(foundCTM[1]) < 1e-4 && math.Abs(foundCTM[2]) < 1e-4 &&
		stream.Dict["SMask"] == nil && stream.Dict["Mask"] == nil &&
		!hasCustomDecode(doc.COS(), stream.Dict) &&
		isStandardDirectColorSpace(doc.COS(), stream.Dict) &&
		isDirectEncodedFilter(doc.COS(), stream.Dict) &&
		imageFitsCropBox(foundCTM, p.CropBox) {
		info.directOK = true
	}

	return info, true
}

func isDirectEncodedFilter(d *cos.Doc, dict cos.Dict) bool {
	f := d.Resolve(dict["Filter"])
	switch v := f.(type) {
	case cos.Name:
		return v == "DCTDecode" || v == "JPXDecode"
	case cos.Array:
		if len(v) == 1 {
			if n, ok := d.Resolve(v[0]).(cos.Name); ok {
				return n == "DCTDecode" || n == "JPXDecode"
			}
		}
	}
	return false
}

func isStandardDirectColorSpace(d *cos.Doc, dict cos.Dict) bool {
	cs := d.Resolve(dict["ColorSpace"])
	if cs == nil {
		// JPXDecode images may omit ColorSpace and embed it in the codestream.
		return true
	}
	if n, ok := cs.(cos.Name); ok {
		return n == "DeviceRGB" || n == "DeviceGray"
	}
	if arr, ok := cs.(cos.Array); ok && len(arr) >= 2 {
		if n, _ := d.Resolve(arr[0]).(cos.Name); n == "ICCBased" {
			if s, ok := d.Resolve(arr[1]).(*cos.Stream); ok && s != nil {
				if comps, ok := cos.AsInt(s.Dict["N"]); ok && (comps == 1 || comps == 3) {
					return true
				}
			}
		}
	}
	return false
}

func hasCustomDecode(d *cos.Doc, dict cos.Dict) bool {
	dec, ok := cos.AsArray(d.Resolve(dict["Decode"]))
	if !ok || len(dec) == 0 {
		return false
	}
	if len(dec)%2 != 0 {
		return true
	}
	for i := 0; i < len(dec); i += 2 {
		lo, okLo := cos.AsFloat(dec[i])
		hi, okHi := cos.AsFloat(dec[i+1])
		if !okLo || !okHi || math.Abs(lo) > 1e-6 || math.Abs(hi-1) > 1e-6 {
			return true
		}
	}
	return false
}

func imageFitsCropBox(ctm geom.Matrix, crop geom.Rect) bool {
	if crop.Empty() {
		return true
	}
	imgRect := ctm.TransformRect(geom.Rect{X0: 0, Y0: 0, X1: 1, Y1: 1}).Normalize()
	if imgRect.Empty() {
		return false
	}
	tolX := crop.Width() * 0.02
	tolY := crop.Height() * 0.02
	return imgRect.X0 >= crop.X0-tolX && imgRect.Y0 >= crop.Y0-tolY &&
		imgRect.X1 <= crop.X1+tolX && imgRect.Y1 <= crop.Y1+tolY
}

func extractDirectImageData(ctx context.Context, doc *pdf.Document, info scannedPageInfo) ([]byte, cos.Name, bool) {
	if !info.directOK || info.stream == nil {
		return nil, "", false
	}
	data, f, _, err := doc.COS().ImageStreamDataCtx(ctx, info.stream, filter.DefaultLimit)
	if err != nil || len(data) == 0 {
		return nil, "", false
	}
	if f != "DCTDecode" && f != "JPXDecode" {
		return nil, "", false
	}
	return data, f, true
}

// imageToPDFMatrix maps top-left pixel coordinates [0,imgW]x[0,imgH] of a
// single-image scanned page directly into PDF user space.
func imageToPDFMatrix(info scannedPageInfo) geom.Matrix {
	// (px, py) -> (px/imgW, 1 - py/imgH) -> ctm
	toUnit := geom.Matrix{
		1.0 / float64(info.imgW), 0,
		0, -1.0 / float64(info.imgH),
		0, 1,
	}
	return toUnit.Mul(info.ctm)
}
