package pdf

import (
	"bytes"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
	"gotero/internal/pdf/render"
)

const (
	guardMaxChannelDiff   = 2
	guardMaxDiffRatio     = 0.01
	guardSeamHalfWidth    = 2
	guardSyntheticDots    = 10200
	guardGoldenDir        = "testdata/vectorguard"
	guardUpdateEnv        = "GOTERO_UPDATE_VECTOR_GUARD"
	guardSampleEnv        = "GOTERO_VECTOR_SAMPLE"
	guardHeavyFormMinSize = 1 << 20
)

var (
	guardOncePDF sync.Once
	guardPDFData []byte

	guardDarkTheme = &render.Theme{
		Background: [3]uint8{24, 26, 30},
		Foreground: [3]uint8{230, 232, 236},
	}
	guardSepiaTheme = &render.Theme{
		Background: [3]uint8{244, 236, 216},
		Foreground: [3]uint8{62, 47, 32},
	}
)

type guardObj struct {
	dict     string
	stream   []byte
	compress bool
}

type guardCancelAfter struct {
	context.Context
	left int32
}

func (c *guardCancelAfter) Err() error {
	if atomic.AddInt32(&c.left, -1) < 0 {
		return context.Canceled
	}
	return nil
}

type guardDiffStats struct {
	total     int
	nonzero   int
	overTol   int
	maxDiff   int
	worstX    int
	worstY    int
	worstGot  [4]uint8
	worstWant [4]uint8
}

func guardSyntheticPDF() []byte {
	guardOncePDF.Do(func() {
		guardPDFData = guardBuildVectorPDF()
	})
	return guardPDFData
}

func guardZlibCompress(raw []byte) []byte {
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	if err != nil {
		panic(err)
	}
	if _, err := zw.Write(raw); err != nil {
		panic(err)
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func guardBuildPureDotsStream() []byte {
	var b bytes.Buffer
	b.Grow(guardSyntheticDots * 240)
	b.WriteString("0.25 w 1 J 1 j\n")
	var rng uint32 = 0x51a7c3d9
	nextU := func() float64 {
		rng ^= rng << 13
		rng ^= rng >> 17
		rng ^= rng << 5
		return float64(rng&0xFFFFFF) / float64(0x1000000)
	}
	r := 1.35
	k := r * 0.55228475
	circle := fmt.Sprintf(
		"0 %.3f m %.3f %.3f %.3f %.3f %.3f 0 c %.3f %.3f %.3f %.3f 0 %.3f c %.3f %.3f %.3f %.3f %.3f 0 c %.3f %.3f %.3f %.3f 0 %.3f c h",
		-r, k, -r, r, -k, r,
		r, k, k, r, r,
		-k, r, -r, k, -r,
		-r, -k, -k, -r, -r,
	)
	colors := [3]struct{ fill, stroke string }{
		{"0.12 0.36 0.78 rg", "0.05 0.16 0.42 RG"},
		{"0.88 0.38 0.14 rg", "0.48 0.16 0.04 RG"},
		{"0.09 0.58 0.52 rg", "0.03 0.28 0.24 RG"},
	}
	groupSize := guardSyntheticDots / 3
	for g := 0; g < 3; g++ {
		fmt.Fprintf(&b, "%s %s\n", colors[g].fill, colors[g].stroke)
		start := g * groupSize
		end := start + groupSize
		if g == 2 {
			end = guardSyntheticDots
		}
		for i := start; i < end; i++ {
			t := float64(i-start) / float64(end-start)
			x := 4.0 + t*242.0 + (nextU()-0.5)*10.0
			phase := t*4.0*math.Pi + float64(g)*1.7
			baseY := 34.0 + float64(g)*34.0 + 20.0*math.Sin(phase)
			y := baseY + (nextU()-0.5)*18.0
			if i%257 == 0 {
				x = -4.5 + nextU()*262.0
				y = -4.5 + nextU()*146.0
			}
			fmt.Fprintf(&b, "q 1 0 0 1 %.2f %.2f cm %s f %s S Q\n", x, y, circle, circle)
		}
	}
	return b.Bytes()
}

func guardBuildCurvesStream() []byte {
	var b bytes.Buffer
	b.Grow(32768)
	b.WriteString("q\n")
	b.WriteString("0.75 w 1 J 1 j 0.84 0.12 0.18 RG\n")
	for i := 0; i < 1200; i++ {
		t := float64(i) / 1199.0
		x := 6.0 + t*238.0
		y := 68.0 + 36.0*math.Sin(t*6.0*math.Pi) + 12.0*math.Cos(t*19.0*math.Pi)
		if i == 0 {
			fmt.Fprintf(&b, "%.2f %.2f m\n", x, y)
		} else {
			fmt.Fprintf(&b, "%.2f %.2f l\n", x, y)
		}
	}
	b.WriteString("S\n")
	b.WriteString("0.65 w [4 2] 1.5 d 0.10 0.52 0.22 RG\n")
	for i := 0; i < 600; i++ {
		t := float64(i) / 599.0
		x := 6.0 + t*238.0
		y := 68.0 + 28.0*math.Cos(t*5.0*math.Pi+0.7)
		if i == 0 {
			fmt.Fprintf(&b, "%.2f %.2f m\n", x, y)
		} else {
			fmt.Fprintf(&b, "%.2f %.2f l\n", x, y)
		}
	}
	b.WriteString("S\n")
	b.WriteString("[] 0 d\n")
	b.WriteString("q\n")
	b.WriteString("15 10 60 40 re 28 18 34 24 re W* n\n")
	b.WriteString("0.94 0.78 0.18 rg 12 8 66 44 re f\n")
	b.WriteString("Q\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildLegendStream() []byte {
	var b bytes.Buffer
	b.WriteString("q\n")
	b.WriteString("/GSAlpha82 gs 0.97 0.98 1.0 rg 0 0 88 38 re f\n")
	b.WriteString("0.5 w 0.25 0.30 0.38 RG 0 0 88 38 re S\n")
	b.WriteString("0.12 0.36 0.78 rg 6 26 6 6 re f\n")
	b.WriteString("0.88 0.38 0.14 rg 6 16 6 6 re f\n")
	b.WriteString("0.09 0.58 0.52 rg 6 6 6 6 re f\n")
	b.WriteString("0.1 0.1 0.12 rg\n")
	b.WriteString("BT /F1 6.5 Tf 8 TL 0.2 Tc 0.5 Tw 102 Tz 16 27 Td (Band A) Tj T* (Band B) ' 0.3 0.1 (Band C) \" 0 Tc 0 Tw 100 Tz ET\n")
	b.WriteString("BT /GSFont gs 1.5 Ts 54 27 Td (k1) Tj 0 Ts 3 Tr (INVIS) Tj 0 Tr ET\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildLabelsStream() []byte {
	var b bytes.Buffer
	b.WriteString("q\n")
	b.WriteString("% BT /F1 12 Tf 10 10 Td (COMMENT_FAKE) Tj ET\n")
	b.WriteString("0.08 0.10 0.14 rg\n")
	b.WriteString("BT /F3 8.5 Tf 26 162 Td (Vector Scatter Plot 2026) Tj ET\n")
	b.WriteString("BT /F2 6.5 Tf 24 9 Td [(0)-180(50)-180(100)-180(150)] TJ ET\n")
	b.WriteString("BT /F1 7 Tf 0 1 -1 0 11 54 Tm (Latency ms) Tj ET\n")
	b.WriteString("BT /F1 5.5 Tf 145 9 Td (Op \\(BT ET Do cm\\) \\\\ok) Tj ET\n")
	b.WriteString("BT /F2 5.5 Tf 256 9 Td <484558> Tj ET\n")
	b.WriteString("q 10 0 0 10 274 160 cm BI /W 5 /H 1 /BPC 8 /CS /G ID BT Tj EI Q\n")
	b.WriteString("q 1 0 0 1 178 116 cm /FmLegend Do Q\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildPlotStream() []byte {
	var b bytes.Buffer
	b.WriteString("q\n")
	b.WriteString("0.985 0.990 0.996 rg 0 0 288 175 re f\n")
	b.WriteString("0.4 w 0.80 0.84 0.90 RG [2 2] 0 d\n")
	for x := 24; x <= 274; x += 50 {
		fmt.Fprintf(&b, "%d 22 m %d 158 l S\n", x, x)
	}
	for y := 22; y <= 158; y += 34 {
		fmt.Fprintf(&b, "24 %d m 274 %d l S\n", y, y)
	}
	b.WriteString("[] 0 d 0.7 w 0.18 0.22 0.28 RG 24 22 250 136 re S\n")
	b.WriteString("q 24 22 250 136 re W n /FmPureDots Do /FmCurves Do Q\n")
	b.WriteString("/FmLabels Do\n")
	b.WriteString("/OC /OCOn BDC q 0.08 0.68 0.36 rg 256 161 18 10 re f Q EMC\n")
	b.WriteString("/OC /OCOff BDC q 0.95 0.05 0.85 rg 40 40 180 90 re f Q EMC\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildTransGroupStream() []byte {
	var b bytes.Buffer
	b.WriteString("q\n")
	b.WriteString("/GSAlpha45 gs\n")
	b.WriteString("0.90 0.18 0.18 rg 6 6 28 28 re f\n")
	b.WriteString("0.14 0.35 0.92 rg 20 14 28 28 re f\n")
	b.WriteString("1.2 w 0.05 0.55 0.20 RG 4 20 m 52 20 l S\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildBlendStream() []byte {
	var b bytes.Buffer
	b.WriteString("q\n")
	b.WriteString("0.20 0.75 0.88 rg 4 4 48 16 re f\n")
	b.WriteString("0.92 0.22 0.56 rg 12 14 36 22 re f\n")
	b.WriteString("0.10 0.12 0.16 rg BT /F1 6.5 Tf 8 24 Td (BLEND) Tj ET\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildLumMaskStream() []byte {
	var b bytes.Buffer
	b.WriteString("q\n")
	b.WriteString("1 1 1 rg 0 0 28 42 re f\n")
	b.WriteString("0.45 0.45 0.45 rg 28 0 14 42 re f\n")
	b.WriteString("0.08 0.08 0.08 rg 42 0 14 42 re f\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildAlphaMaskStream() []byte {
	var b bytes.Buffer
	b.WriteString("q\n")
	b.WriteString("/GSAlpha82 gs 0 0 0 rg 0 0 28 42 re f\n")
	b.WriteString("/GSAlpha45 gs 0 0 0 rg 28 0 28 42 re f\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildMaskedStream() []byte {
	var b bytes.Buffer
	b.WriteString("q\n")
	b.WriteString("0.15 0.25 0.85 rg 0 0 56 42 re f\n")
	b.WriteString("1.0 w 0.98 0.82 0.12 RG\n")
	for x := 4; x < 56; x += 8 {
		fmt.Fprintf(&b, "%d 2 m %d 40 l S\n", x, x)
	}
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildHiddenOCStream() []byte {
	var b bytes.Buffer
	b.WriteString("q 1.0 0.92 0.05 rg 0 0 280 280 re f 4 w 0.95 0.05 0.05 RG 0 0 m 280 280 l 0 280 m 280 0 l S Q\n")
	return b.Bytes()
}

func guardBuildBackdropCommands(x, y, w, h float64) string {
	var b bytes.Buffer
	sw := w / 6.0
	stripes := [6]string{
		"0.98 0.86 0.42 rg",
		"0.46 0.86 0.94 rg",
		"0.96 0.62 0.56 rg",
		"0.62 0.90 0.64 rg",
		"0.86 0.72 0.96 rg",
		"0.95 0.78 0.48 rg",
	}
	for i := 0; i < 6; i++ {
		fmt.Fprintf(&b, "%s %.2f %.2f %.2f %.2f re f\n", stripes[i], x+float64(i)*sw, y, sw+0.5, h)
	}
	return b.String()
}

func guardBuildPage0Content() []byte {
	var b bytes.Buffer
	b.WriteString("q 0.45 0 0 0.45 0 0 cm\n")
	b.WriteString("0.08 0.10 0.14 rg\n")
	b.WriteString("BT /F3 9.5 Tf 16 385 Td (Gotero Vector Guard Synthetic Page) Tj ET\n")
	b.WriteString("q 1 0 0 1 16 205 cm /FmPlot Do Q\n")
	b.WriteString("q 0.54 0 0 0.54 148.35 22.65 cm /FmPlot Do Q\n")
	b.WriteString("q 152 128 148 62 re W n 0.96 0.97 0.99 rg 152 128 148 62 re f 1 0 0 1 128 106 cm /FmPureDots Do Q\n")
	b.WriteString("0.5 w 0.3 0.35 0.45 RG 152 128 148 62 re S\n")
	b.WriteString("q\n")
	b.WriteString(guardBuildBackdropCommands(16, 22, 122, 168))
	b.WriteString("q 1 0 0 1 20 142 cm /FmTransGroup Do Q\n")
	b.WriteString("q /GSAlpha45 gs 1 0 0 1 78 142 cm /FmTransGroup Do Q\n")
	b.WriteString("q /GSMultiply gs 1 0 0 1 20 92 cm /FmBlend Do Q\n")
	b.WriteString("q /GSScreen gs 1 0 0 1 78 92 cm /FmBlend Do Q\n")
	b.WriteString("q 1 0 0 1 20 32 cm /GSSMaskLum gs /FmMasked Do Q\n")
	b.WriteString("q 1 0 0 1 78 32 cm /GSSMaskAlpha gs /FmMasked Do Q\n")
	b.WriteString("/FmHiddenOC Do\n")
	b.WriteString("/OC /OCOff BDC q 1 0 0 1 20 92 cm /FmBlend Do Q EMC\n")
	b.WriteString("Q\n")
	b.WriteString("0.08 0.10 0.14 rg\n")
	b.WriteString("BT /F1 6.5 Tf 16 8 Td (Scale & Position Reference) Tj ET\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildPage1Content() []byte {
	var b bytes.Buffer
	b.WriteString("q 0.6 0 0 0.6 0 0 cm\n")
	b.WriteString(guardBuildBackdropCommands(10, 10, 220, 140))
	b.WriteString("q 16 84 96 58 re W n /GSAlpha45 gs 0.42 0 0 0.42 12 82 cm /FmPureDots Do Q\n")
	b.WriteString("q 124 84 96 58 re W n /GSMultiply gs 0.42 0 0 0.42 120 82 cm /FmPureDots Do Q\n")
	b.WriteString("q 16 18 96 58 re W n 1.72 0 0 1.40 16 18 cm /GSSMaskLum gs 0.244 0 0 0.30 -2.3 -1.4 cm /FmPureDots Do Q\n")
	b.WriteString("q 124 18 96 58 re W n 0.42 0 0 0.42 120 16 cm /FmPureDots Do Q\n")
	b.WriteString("/OC /OCOff BDC q 124 18 96 58 re W n 0.42 0 0 0.42 120 16 cm /FmHiddenOC Do Q EMC\n")
	b.WriteString("Q\n")
	return b.Bytes()
}

func guardBuildPage2PureDotsOnlyContent() []byte {
	return []byte("q 1 0 0 1 10 10 cm /FmPureDots Do Q\n")
}

func guardBuildVectorPDF() []byte {
	commonRes := "<< /Font << /F1 8 0 R /F2 9 0 R /F3 10 0 R >> " +
		"/ExtGState << /GSAlpha45 13 0 R /GSAlpha82 14 0 R /GSMultiply 15 0 R /GSScreen 16 0 R /GSSMaskLum 17 0 R /GSSMaskAlpha 18 0 R /GSFont 19 0 R >> " +
		"/Properties << /OCOn 11 0 R /OCOff 12 0 R >> " +
		"/XObject << /FmPureDots 20 0 R /FmCurves 21 0 R /FmLegend 22 0 R /FmLabels 23 0 R /FmPlot 24 0 R /FmTransGroup 25 0 R /FmBlend 26 0 R /FmMasked 29 0 R /FmHiddenOC 30 0 R >> >>"

	objs := []guardObj{
		{dict: "<< /Type /Catalog /Pages 2 0 R /OCProperties << /OCGs [11 0 R 12 0 R] /D << /BaseState /ON /ON [11 0 R] /OFF [12 0 R] >> >> >>"},
		{dict: "<< /Type /Pages /Kids [3 0 R 5 0 R 7 0 R] /Count 3 >>"},
		{dict: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 144 180] /Contents 4 0 R /Resources " + commonRes + " >>"},
		{dict: "<< >>", stream: guardBuildPage0Content(), compress: true},
		{dict: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 144 96] /Contents 6 0 R /Resources " + commonRes + " >>"},
		{dict: "<< >>", stream: guardBuildPage1Content(), compress: true},
		{dict: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 280 160] /Contents 31 0 R /Resources " + commonRes + " >>"},
		{dict: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>"},
		{dict: "<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>"},
		{dict: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>"},
		{dict: "<< /Type /OCG /Name (LayerVisible) >>"},
		{dict: "<< /Type /OCG /Name (LayerHidden) >>"},
		{dict: "<< /Type /ExtGState /ca 0.45 /CA 0.65 >>"},
		{dict: "<< /Type /ExtGState /ca 0.82 /CA 0.90 >>"},
		{dict: "<< /Type /ExtGState /BM /Multiply >>"},
		{dict: "<< /Type /ExtGState /BM /Screen >>"},
		{dict: "<< /Type /ExtGState /SMask << /Type /Mask /S /Luminosity /G 27 0 R >> >>"},
		{dict: "<< /Type /ExtGState /SMask << /Type /Mask /S /Alpha /G 28 0 R >> >>"},
		{dict: "<< /Type /ExtGState /Font [9 0 R 6] >>"},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 250 136] /Matrix [1 0 0 1 24 22] /Resources " + commonRes + " >>", stream: guardBuildPureDotsStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 250 136] /Matrix [1 0 0 1 24 22] /Resources " + commonRes + " >>", stream: guardBuildCurvesStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 88 38] /Matrix [1 0 0 1 4 2] /Resources " + commonRes + " >>", stream: guardBuildLegendStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 288 175] /Resources " + commonRes + " >>", stream: guardBuildLabelsStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 288 175] /Resources " + commonRes + " >>", stream: guardBuildPlotStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 56 46] /Group << /S /Transparency /I true >> /Resources " + commonRes + " >>", stream: guardBuildTransGroupStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 56 42] /Resources " + commonRes + " >>", stream: guardBuildBlendStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 56 42] /Group << /S /Transparency /CS /DeviceRGB /I true >> /Resources " + commonRes + " >>", stream: guardBuildLumMaskStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 56 42] /Group << /S /Transparency /CS /DeviceRGB /I true >> /Resources " + commonRes + " >>", stream: guardBuildAlphaMaskStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 56 42] /Resources " + commonRes + " >>", stream: guardBuildMaskedStream(), compress: true},
		{dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 280 280] /OC 12 0 R /Resources " + commonRes + " >>", stream: guardBuildHiddenOCStream(), compress: true},
		{dict: "<< >>", stream: guardBuildPage2PureDotsOnlyContent(), compress: true},
	}

	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = b.Len()
		if o.stream != nil {
			raw := o.stream
			filter := ""
			if o.compress {
				raw = guardZlibCompress(raw)
				filter = " /Filter /FlateDecode"
			}
			d := o.dict[:len(o.dict)-2] + fmt.Sprintf("%s /Length %d >>", filter, len(raw))
			fmt.Fprintf(&b, "%d 0 obj\n%s\nstream\n", i+1, d)
			b.Write(raw)
			b.WriteString("\nendstream\nendobj\n")
		} else {
			fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o.dict)
		}
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

func guardOpenSynthetic(t testing.TB) *Document {
	t.Helper()
	doc, err := OpenBytes(guardSyntheticPDF(), Options{})
	if err != nil {
		t.Fatalf("open synthetic vector PDF: %v", err)
	}
	return doc
}

func guardRenderFull(t testing.TB, doc *Document, pageIdx int, opt RenderOptions) *image.RGBA {
	t.Helper()
	p, err := doc.Page(pageIdx)
	if err != nil {
		t.Fatalf("page %d: %v", pageIdx, err)
	}
	scale := opt.Scale
	if scale <= 0 {
		scale = 1
	}
	w, h := p.Size()
	if NormalizeRotate(p.Rotate+opt.Rotate)%180 == 90 {
		w, h = h, w
	}
	img := image.NewRGBA(image.Rect(0, 0, int(math.Round(w*scale)), int(math.Round(h*scale))))
	if err := p.Render(context.Background(), img, opt); err != nil {
		t.Fatalf("render page %d: %v", pageIdx, err)
	}
	return img
}

func guardGoldenPath(name string) string {
	return filepath.Join(guardGoldenDir, name)
}

func guardWritePNG(t testing.TB, path string, img *image.RGBA) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func guardLoadPNG(t testing.TB, name string) *image.RGBA {
	t.Helper()
	path := guardGoldenPath(name)
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("missing baseline golden %s: %v", path, err)
	}
	defer f.Close()
	decoded, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode golden %s: %v", path, err)
	}
	b := decoded.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			r, g, bl, a := decoded.At(b.Min.X+x, b.Min.Y+y).RGBA()
			o := out.PixOffset(x, y)
			out.Pix[o] = uint8(r >> 8)
			out.Pix[o+1] = uint8(g >> 8)
			out.Pix[o+2] = uint8(bl >> 8)
			out.Pix[o+3] = uint8(a >> 8)
		}
	}
	return out
}

func guardLoadOrUpdatePNG(t testing.TB, name string, got *image.RGBA) *image.RGBA {
	t.Helper()
	if os.Getenv(guardUpdateEnv) == "1" {
		guardWritePNG(t, guardGoldenPath(name), got)
		return got
	}
	return guardLoadPNG(t, name)
}

func guardDiffRGBA(got, want *image.RGBA, region image.Rectangle) guardDiffStats {
	var st guardDiffStats
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			goff := got.PixOffset(x, y)
			woff := want.PixOffset(x, y)
			gp := got.Pix[goff : goff+4]
			wp := want.Pix[woff : woff+4]
			d := 0
			for c := 0; c < 4; c++ {
				cd := int(gp[c]) - int(wp[c])
				if cd < 0 {
					cd = -cd
				}
				if cd > d {
					d = cd
				}
			}
			st.total++
			if d > 0 {
				st.nonzero++
			}
			if d > guardMaxChannelDiff {
				st.overTol++
			}
			if d > st.maxDiff {
				st.maxDiff = d
				st.worstX = x
				st.worstY = y
				copy(st.worstGot[:], gp)
				copy(st.worstWant[:], wp)
			}
		}
	}
	return st
}

func guardAssertImageMatches(t testing.TB, label string, got, want *image.RGBA) {
	t.Helper()
	if got.Bounds().Size() != want.Bounds().Size() {
		t.Fatalf("%s: size mismatch got=%v want=%v", label, got.Bounds().Size(), want.Bounds().Size())
	}
	st := guardDiffRGBA(got, want, image.Rect(0, 0, want.Bounds().Dx(), want.Bounds().Dy()))
	ratio := float64(st.nonzero) / float64(max(1, st.total))
	if st.maxDiff > guardMaxChannelDiff || ratio > guardMaxDiffRatio {
		t.Errorf("%s: pixel guard failed: maxChannelDiff=%d (limit %d), nonzero=%d/%d (%.4f%%, limit %.2f%%), overTol=%d, worst at (%d,%d) got=%v want=%v",
			label, st.maxDiff, guardMaxChannelDiff, st.nonzero, st.total, ratio*100, guardMaxDiffRatio*100, st.overTol,
			st.worstX, st.worstY, st.worstGot, st.worstWant)
	}
}

func guardAssertGolden(t testing.TB, label, goldenName string, got *image.RGBA) {
	t.Helper()
	want := guardLoadOrUpdatePNG(t, goldenName, got)
	guardAssertImageMatches(t, label, got, want)
}

func guardRenderStitchedTiles(t testing.TB, doc *Document, pageIdx int, scale float64, tileW, tileH int, reverse bool) (*image.RGBA, []int, []int) {
	t.Helper()
	p, err := doc.Page(pageIdx)
	if err != nil {
		t.Fatalf("page %d: %v", pageIdx, err)
	}
	pw, ph := p.Size()
	fullW, fullH := int(math.Round(pw*scale)), int(math.Round(ph*scale))
	stitched := image.NewRGBA(image.Rect(0, 0, fullW, fullH))

	type tileSpec struct{ x0, y0, w, h int }
	var specs []tileSpec
	var seamX, seamY []int
	for y := 0; y < fullH; y += tileH {
		if y > 0 {
			seamY = append(seamY, y)
		}
		th := min(tileH, fullH-y)
		for x := 0; x < fullW; x += tileW {
			if y == 0 && x > 0 {
				seamX = append(seamX, x)
			}
			tw := min(tileW, fullW-x)
			specs = append(specs, tileSpec{x0: x, y0: y, w: tw, h: th})
		}
	}
	if reverse {
		for i, j := 0, len(specs)-1; i < j; i, j = i+1, j-1 {
			specs[i], specs[j] = specs[j], specs[i]
		}
	}
	for _, sp := range specs {
		dst := image.NewRGBA(image.Rect(0, 0, sp.w, sp.h))
		area := geom.Rect{
			X0: float64(sp.x0) / scale,
			Y0: float64(sp.y0) / scale,
			X1: float64(sp.x0+sp.w) / scale,
			Y1: float64(sp.y0+sp.h) / scale,
		}
		if err := p.Render(context.Background(), dst, RenderOptions{Scale: scale, Area: area}); err != nil {
			t.Fatalf("render tile (%d,%d,%dx%d): %v", sp.x0, sp.y0, sp.w, sp.h, err)
		}
		for row := 0; row < sp.h; row++ {
			so := dst.PixOffset(0, row)
			do := stitched.PixOffset(sp.x0, sp.y0+row)
			copy(stitched.Pix[do:do+sp.w*4], dst.Pix[so:so+sp.w*4])
		}
	}
	return stitched, seamX, seamY
}

func guardCheckTileSeams(t testing.TB, label string, stitched, ref *image.RGBA, seamX, seamY []int) {
	t.Helper()
	b := stitched.Bounds()
	var total, diffGe2, maxDiff, maxStepDiff int
	var worstX, worstY int
	var worstGot, worstWant [4]uint8
	checkRegion := func(r image.Rectangle) {
		r = r.Intersect(b)
		if r.Empty() {
			return
		}
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				goff := stitched.PixOffset(x, y)
				roff := ref.PixOffset(x, y)
				gp := stitched.Pix[goff : goff+4]
				rp := ref.Pix[roff : roff+4]
				d := 0
				for c := 0; c < 4; c++ {
					cd := int(gp[c]) - int(rp[c])
					if cd < 0 {
						cd = -cd
					}
					if cd > d {
						d = cd
					}
				}
				total++
				if d >= 2 {
					diffGe2++
				}
				if d > maxDiff {
					maxDiff = d
					worstX, worstY = x, y
					copy(worstGot[:], gp)
					copy(worstWant[:], rp)
				}
			}
		}
	}
	checkStep := func(x0, y0, x1, y1 int) {
		if !image.Pt(x0, y0).In(b) || !image.Pt(x1, y1).In(b) {
			return
		}
		g0 := stitched.Pix[stitched.PixOffset(x0, y0):][:4]
		g1 := stitched.Pix[stitched.PixOffset(x1, y1):][:4]
		r0 := ref.Pix[ref.PixOffset(x0, y0):][:4]
		r1 := ref.Pix[ref.PixOffset(x1, y1):][:4]
		for c := 0; c < 4; c++ {
			sd := (int(g1[c]) - int(g0[c])) - (int(r1[c]) - int(r0[c]))
			if sd < 0 {
				sd = -sd
			}
			if sd > maxStepDiff {
				maxStepDiff = sd
			}
		}
	}
	for _, sx := range seamX {
		checkRegion(image.Rect(sx-guardSeamHalfWidth, b.Min.Y, sx+guardSeamHalfWidth, b.Max.Y))
		for y := b.Min.Y; y < b.Max.Y; y++ {
			checkStep(sx-1, y, sx, y)
		}
	}
	for _, sy := range seamY {
		checkRegion(image.Rect(b.Min.X, sy-guardSeamHalfWidth, b.Max.X, sy+guardSeamHalfWidth))
		for x := b.Min.X; x < b.Max.X; x++ {
			checkStep(x, sy-1, x, sy)
		}
	}
	ratio := float64(diffGe2) / float64(max(1, total))
	if maxDiff > guardMaxChannelDiff || maxStepDiff > guardMaxChannelDiff || ratio > guardMaxDiffRatio {
		t.Errorf("%s seam guard failed: maxChannelDiff=%d maxStepDiff=%d (limit %d), diff>=2=%d/%d (%.4f%%, limit %.2f%%), worst at (%d,%d) got=%v want=%v",
			label, maxDiff, maxStepDiff, guardMaxChannelDiff, diffGe2, total, ratio*100, guardMaxDiffRatio*100, worstX, worstY, worstGot, worstWant)
	}
}

func guardMaybeParallel(t *testing.T) {
	if os.Getenv(guardUpdateEnv) != "1" {
		t.Parallel()
	}
}

func TestVectorGuardSyntheticIsomorphic(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()
	if doc.NumPages() != 3 {
		t.Fatalf("NumPages = %d, want 3", doc.NumPages())
	}
	p0, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	xo, ok := cos.AsDict(doc.Resolve(p0.Resources["XObject"]))
	if !ok {
		t.Fatal("missing XObject dict")
	}
	dotsStream, ok := doc.Resolve(xo["FmPureDots"]).(*cos.Stream)
	if !ok {
		t.Fatal("missing FmPureDots stream")
	}
	dotsRaw, err := doc.COS().StreamData(dotsStream)
	if err != nil {
		t.Fatalf("decompress FmPureDots: %v", err)
	}
	if len(dotsRaw) < 2<<20 {
		t.Fatalf("FmPureDots decompressed size = %d, want >= 2MB", len(dotsRaw))
	}
	if cCount := bytes.Count(dotsRaw, []byte(" c ")); cCount < guardSyntheticDots*8 {
		t.Fatalf("FmPureDots cubic curve count = %d, want >= %d", cCount, guardSyntheticDots*8)
	}
}

func TestVectorGuardFirstAndRepeat(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	first0 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1})
	guardAssertGolden(t, "page0_first_s1", "page0_s1.png", first0)

	second0 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1})
	guardAssertGolden(t, "page0_second_s1", "page0_s1.png", second0)
	guardAssertImageMatches(t, "page0_second_vs_first", second0, first0)

	first1 := guardRenderFull(t, doc, 1, RenderOptions{Scale: 1})
	guardAssertGolden(t, "page1_effects_first_s1", "page1_s1.png", first1)

	second1 := guardRenderFull(t, doc, 1, RenderOptions{Scale: 1})
	guardAssertGolden(t, "page1_effects_second_s1", "page1_s1.png", second1)
}

func TestVectorGuardTiles(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	stitchedCold, seamX, seamY := guardRenderStitchedTiles(t, doc, 0, 2.0, 135, 185, false)
	fullAfterTiles := guardRenderFull(t, doc, 0, RenderOptions{Scale: 2.0})
	golden := guardLoadOrUpdatePNG(t, "page0_s2.png", fullAfterTiles)
	guardAssertImageMatches(t, "tiles_cold_vs_golden", stitchedCold, golden)
	guardCheckTileSeams(t, "tiles_cold_vs_golden", stitchedCold, golden, seamX, seamY)
	guardAssertImageMatches(t, "full_after_tiles_vs_golden", fullAfterTiles, golden)
	guardCheckTileSeams(t, "tiles_cold_vs_full", stitchedCold, fullAfterTiles, seamX, seamY)

	stitchedWarm, seamX2, seamY2 := guardRenderStitchedTiles(t, doc, 0, 2.0, 135, 185, true)
	guardAssertImageMatches(t, "tiles_warm_reverse_vs_golden", stitchedWarm, golden)
	guardCheckTileSeams(t, "tiles_warm_reverse_vs_golden", stitchedWarm, golden, seamX2, seamY2)
	guardCheckTileSeams(t, "tiles_warm_reverse_vs_full", stitchedWarm, fullAfterTiles, seamX2, seamY2)
}

func TestVectorGuardScales(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	s1 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
	guardAssertGolden(t, "scale_1.0_first", "page0_s1.png", s1)

	s15 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.5})
	guardAssertGolden(t, "scale_1.5", "page0_s15.png", s15)

	s2 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 2.0})
	guardAssertGolden(t, "scale_2.0", "page0_s2.png", s2)

	s1Again := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
	guardAssertGolden(t, "scale_1.0_after_multi", "page0_s1.png", s1Again)
}

func TestVectorGuardRotate(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	r0 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Rotate: 0})
	guardAssertGolden(t, "rotate_0", "page0_s1.png", r0)

	r90 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Rotate: 90})
	guardAssertGolden(t, "rotate_90", "page0_s1_r90.png", r90)

	r180 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Rotate: 180})
	guardAssertGolden(t, "rotate_180", "page0_s1_r180.png", r180)

	r270 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Rotate: 270})
	guardAssertGolden(t, "rotate_270", "page0_s1_r270.png", r270)

	r0Again := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Rotate: 0})
	guardAssertGolden(t, "rotate_0_after", "page0_s1.png", r0Again)
}

func TestVectorGuardThemes(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	light := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
	guardAssertGolden(t, "theme_light_1", "page0_s1.png", light)

	dark := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Theme: guardDarkTheme})
	guardAssertGolden(t, "theme_dark_1", "page0_s1_dark.png", dark)

	sepia := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Theme: guardSepiaTheme})
	guardAssertGolden(t, "theme_sepia_1", "page0_s1_sepia.png", sepia)

	light2 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
	guardAssertGolden(t, "theme_light_2", "page0_s1.png", light2)

	dark2 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Theme: guardDarkTheme})
	guardAssertGolden(t, "theme_dark_2", "page0_s1_dark.png", dark2)

	st := guardDiffRGBA(light, dark, light.Bounds())
	if st.maxDiff < 100 || float64(st.nonzero)/float64(st.total) < 0.5 {
		t.Fatalf("dark theme did not meaningfully diverge from light: maxDiff=%d nonzero=%d/%d", st.maxDiff, st.nonzero, st.total)
	}
}

func TestVectorGuardConcurrent(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	wantLight := guardLoadPNG(t, "page0_s1.png")
	wantDark := guardLoadPNG(t, "page0_s1_dark.png")
	p0, err := doc.Page(0)
	if err != nil {
		t.Fatal(err)
	}
	w, h := p0.Size()
	iw, ih := int(math.Round(w)), int(math.Round(h))

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 10)

	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			dst := image.NewRGBA(image.Rect(0, 0, iw, ih))
			if err := p0.Render(context.Background(), dst, RenderOptions{Scale: 1.0}); err != nil {
				errs <- fmt.Errorf("light worker %d: %w", id, err)
				return
			}
			st := guardDiffRGBA(dst, wantLight, dst.Bounds())
			ratio := float64(st.nonzero) / float64(max(1, st.total))
			if st.maxDiff > guardMaxChannelDiff || ratio > guardMaxDiffRatio {
				errs <- fmt.Errorf("light worker %d diff: max=%d nonzero=%d/%d", id, st.maxDiff, st.nonzero, st.total)
			}
		}(i)
	}

	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			dst := image.NewRGBA(image.Rect(0, 0, iw, ih))
			if err := p0.Render(context.Background(), dst, RenderOptions{Scale: 1.0, Theme: guardDarkTheme}); err != nil {
				errs <- fmt.Errorf("dark worker %d: %w", id, err)
				return
			}
			st := guardDiffRGBA(dst, wantDark, dst.Bounds())
			ratio := float64(st.nonzero) / float64(max(1, st.total))
			if st.maxDiff > guardMaxChannelDiff || ratio > guardMaxDiffRatio {
				errs <- fmt.Errorf("dark worker %d diff: max=%d nonzero=%d/%d", id, st.maxDiff, st.nonzero, st.total)
			}
		}(i)
	}

	tiles := []image.Rectangle{
		image.Rect(0, 0, 88, 108),
		image.Rect(56, 72, iw, ih),
	}
	for i, tr := range tiles {
		wg.Add(1)
		go func(id int, r image.Rectangle) {
			defer wg.Done()
			<-start
			dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
			area := geom.Rect{X0: float64(r.Min.X), Y0: float64(r.Min.Y), X1: float64(r.Max.X), Y1: float64(r.Max.Y)}
			if err := p0.Render(context.Background(), dst, RenderOptions{Scale: 1.0, Area: area}); err != nil {
				errs <- fmt.Errorf("tile worker %d: %w", id, err)
				return
			}
			crop := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
			for y := 0; y < r.Dy(); y++ {
				so := wantLight.PixOffset(r.Min.X, r.Min.Y+y)
				do := crop.PixOffset(0, y)
				copy(crop.Pix[do:do+r.Dx()*4], wantLight.Pix[so:so+r.Dx()*4])
			}
			st := guardDiffRGBA(dst, crop, dst.Bounds())
			ratio := float64(st.nonzero) / float64(max(1, st.total))
			if st.maxDiff > guardMaxChannelDiff || ratio > guardMaxDiffRatio {
				errs <- fmt.Errorf("tile worker %d diff: max=%d nonzero=%d/%d", id, st.maxDiff, st.nonzero, st.total)
			}
		}(i, tr)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		if _, err := p0.Chars(context.Background()); err != nil {
			errs <- fmt.Errorf("text worker: %w", err)
		}
	}()

	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestVectorGuardCancelAndRerender(t *testing.T) {
	guardMaybeParallel(t)
	t.Run("sequential", func(t *testing.T) {
		doc := guardOpenSynthetic(t)
		defer doc.Close()
		p0, err := doc.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		w, h := p0.Size()
		dst := image.NewRGBA(image.Rect(0, 0, int(math.Round(w)), int(math.Round(h))))

		cctx := &guardCancelAfter{Context: context.Background(), left: 8}
		if err := p0.Render(cctx, dst, RenderOptions{Scale: 1.0}); !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled on mid-render cancel, got %v", err)
		}

		after1 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
		guardAssertGolden(t, "after_cancel_1", "page0_s1.png", after1)

		after2 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
		guardAssertGolden(t, "after_cancel_2", "page0_s1.png", after2)
	})

	t.Run("concurrent_singleflight", func(t *testing.T) {
		doc := guardOpenSynthetic(t)
		defer doc.Close()
		p0, err := doc.Page(0)
		if err != nil {
			t.Fatal(err)
		}
		w, h := p0.Size()
		iw, ih := int(math.Round(w)), int(math.Round(h))
		want := guardLoadOrUpdatePNG(t, "page0_s1.png", guardRenderFull(t, guardOpenSynthetic(t), 0, RenderOptions{Scale: 1.0}))

		start := make(chan struct{})
		var wg sync.WaitGroup
		errs := make(chan error, 8)

		for _, limit := range []int32{4, 12} {
			wg.Add(1)
			go func(lim int32) {
				defer wg.Done()
				<-start
				dst := image.NewRGBA(image.Rect(0, 0, iw, ih))
				cctx := &guardCancelAfter{Context: context.Background(), left: lim}
				_ = p0.Render(cctx, dst, RenderOptions{Scale: 1.0})
			}(limit)
		}

		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				<-start
				dst := image.NewRGBA(image.Rect(0, 0, iw, ih))
				if err := p0.Render(context.Background(), dst, RenderOptions{Scale: 1.0}); err != nil {
					errs <- fmt.Errorf("live waiter %d failed: %w", id, err)
					return
				}
				st := guardDiffRGBA(dst, want, dst.Bounds())
				ratio := float64(st.nonzero) / float64(max(1, st.total))
				if st.maxDiff > guardMaxChannelDiff || ratio > guardMaxDiffRatio {
					errs <- fmt.Errorf("live waiter %d corrupted: max=%d nonzero=%d/%d", id, st.maxDiff, st.nonzero, st.total)
				}
			}(i)
		}

		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}

		after := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
		guardAssertImageMatches(t, "after_concurrent_cancel", after, want)
	})
}

func TestVectorGuardPurgeCache(t *testing.T) {
	guardMaybeParallel(t)
	doc := guardOpenSynthetic(t)
	defer doc.Close()

	beforeLight := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
	guardAssertGolden(t, "before_purge_light", "page0_s1.png", beforeLight)

	beforeDark := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Theme: guardDarkTheme})
	guardAssertGolden(t, "before_purge_dark", "page0_s1_dark.png", beforeDark)

	doc.PurgeCache()
	if g, gb, imgs, ib := doc.cache.Stats(); g != 0 || gb != 0 || imgs != 0 || ib != 0 {
		t.Fatalf("cache not empty after PurgeCache: glyphs=%d(%dB) images=%d(%dB)", g, gb, imgs, ib)
	}

	afterLight := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
	guardAssertGolden(t, "after_purge_light", "page0_s1.png", afterLight)

	afterDark := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0, Theme: guardDarkTheme})
	guardAssertGolden(t, "after_purge_dark", "page0_s1_dark.png", afterDark)

	afterLight2 := guardRenderFull(t, doc, 0, RenderOptions{Scale: 1.0})
	guardAssertGolden(t, "after_purge_light_warm", "page0_s1.png", afterLight2)
}

func guardLoadSampleBytes(b *testing.B) []byte {
	b.Helper()
	path := os.Getenv(guardSampleEnv)
	if path == "" {
		b.Skip("set " + guardSampleEnv + " to run vector PDF benchmarks")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		b.Fatalf("read %s: %v", path, err)
	}
	return raw
}

func guardFormRect(doc *Document, o cos.Object) (geom.Rect, bool) {
	arr, ok := cos.AsArray(doc.Resolve(o))
	if !ok || len(arr) < 4 {
		return geom.Rect{}, false
	}
	var v [4]float64
	for i := 0; i < 4; i++ {
		f, ok := cos.AsFloat(doc.Resolve(arr[i]))
		if !ok {
			return geom.Rect{}, false
		}
		v[i] = f
	}
	return geom.Rect{X0: v[0], Y0: v[1], X1: v[2], Y1: v[3]}.Normalize(), true
}

func guardFormMatrix(doc *Document, o cos.Object) geom.Matrix {
	arr, ok := cos.AsArray(doc.Resolve(o))
	if !ok || len(arr) != 6 {
		return geom.Identity
	}
	var m geom.Matrix
	for i := 0; i < 6; i++ {
		f, ok := cos.AsFloat(doc.Resolve(arr[i]))
		if !ok {
			return geom.Identity
		}
		m[i] = f
	}
	return m
}

func guardTransformRect(r geom.Rect, m geom.Matrix) geom.Rect {
	pts := [4]geom.Point{
		m.Apply(geom.Point{X: r.X0, Y: r.Y0}),
		m.Apply(geom.Point{X: r.X1, Y: r.Y0}),
		m.Apply(geom.Point{X: r.X1, Y: r.Y1}),
		m.Apply(geom.Point{X: r.X0, Y: r.Y1}),
	}
	out := geom.Rect{X0: pts[0].X, Y0: pts[0].Y, X1: pts[0].X, Y1: pts[0].Y}
	for _, pt := range pts[1:] {
		out.X0 = math.Min(out.X0, pt.X)
		out.Y0 = math.Min(out.Y0, pt.Y)
		out.X1 = math.Max(out.X1, pt.X)
		out.Y1 = math.Max(out.Y1, pt.Y)
	}
	return out
}

func guardFindHeavyFormBoxes(p *Page) []geom.Rect {
	doc := p.doc
	base := p.Transform(0)
	var boxes []geom.Rect
	visited := map[*cos.Stream]bool{}

	var walk func(content []byte, res cos.Dict, ctm geom.Matrix, depth int)
	walk = func(content []byte, res cos.Dict, ctm geom.Matrix, depth int) {
		if depth > 12 {
			return
		}
		cp := cos.NewContentParser(content)
		lx := cp.Lexer()
		var args []cos.Object
		var stack []geom.Matrix
		for {
			o, err := cp.Parse()
			if err != nil {
				if lx.Pos() >= len(content) {
					break
				}
				lx.SetPos(lx.Pos() + 1)
				args = args[:0]
				continue
			}
			kw, ok := o.(cos.Keyword)
			if !ok {
				if len(args) < 32 {
					args = append(args, o)
				}
				continue
			}
			switch kw {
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
						f, ok := cos.AsFloat(args[len(args)-6+i])
						if !ok {
							valid = false
							break
						}
						m[i] = f
					}
					if valid {
						ctm = m.Mul(ctm)
					}
				}
			case "Do":
				if len(args) > 0 && res != nil {
					if name, ok := args[len(args)-1].(cos.Name); ok {
						if xo, ok := cos.AsDict(doc.Resolve(res["XObject"])); ok {
							if s, ok := doc.Resolve(xo[name]).(*cos.Stream); ok {
								if sub, _ := cos.AsName(doc.Resolve(s.Dict["Subtype"])); sub == "Form" {
									fm := guardFormMatrix(doc, s.Dict["Matrix"]).Mul(ctm)
									data, _ := doc.COS().StreamData(s)
									if len(data) >= guardHeavyFormMinSize {
										if bb, ok := guardFormRect(doc, s.Dict["BBox"]); ok {
											boxes = append(boxes, guardTransformRect(bb, fm))
										}
									} else if !visited[s] {
										visited[s] = true
										fres, _ := cos.AsDict(doc.Resolve(s.Dict["Resources"]))
										if fres == nil {
											fres = res
										}
										walk(data, fres, fm, depth+1)
										delete(visited, s)
									}
								}
							}
						}
					}
				}
			}
			args = args[:0]
		}
	}

	content, _ := p.Contents()
	walk(content, p.Resources, base, 0)
	return boxes
}

func guardPickSampleTiles(b *testing.B, p *Page, scale float64, tilePx int) (miss geom.Rect, hit1 geom.Rect, hit2 geom.Rect) {
	b.Helper()
	boxes := guardFindHeavyFormBoxes(p)
	if len(boxes) == 0 {
		b.Fatalf("no heavy Form XObject (>= %d bytes) found on page %d", guardHeavyFormMinSize, p.Index+1)
	}
	pw, ph := p.Size()
	fullW, fullH := int(math.Ceil(pw*scale)), int(math.Ceil(ph*scale))
	var hits []geom.Rect
	var misses []geom.Rect
	for y := 0; y < fullH; y += tilePx {
		for x := 0; x < fullW; x += tilePx {
			area := geom.Rect{
				X0: float64(x) / scale,
				Y0: float64(y) / scale,
				X1: float64(x+tilePx) / scale,
				Y1: float64(y+tilePx) / scale,
			}
			intersects := false
			for _, bx := range boxes {
				if !area.Intersect(bx).Empty() {
					intersects = true
					break
				}
			}
			if intersects {
				hits = append(hits, area)
			} else {
				misses = append(misses, area)
			}
		}
	}
	if len(misses) == 0 {
		b.Fatalf("no non-intersecting %dpx tile at scale %.1f on page %d", tilePx, scale, p.Index+1)
	}
	if len(hits) == 0 {
		b.Fatalf("no intersecting %dpx tile at scale %.1f on page %d", tilePx, scale, p.Index+1)
	}
	miss = misses[0]
	hit1 = hits[0]
	hit2 = hits[len(hits)-1]
	return miss, hit1, hit2
}

func BenchmarkVectorGuardT1_ReRender(b *testing.B) {
	raw := guardLoadSampleBytes(b)
	for _, tc := range []struct {
		name string
		page int
	}{
		{"p07", 6},
		{"p09", 8},
	} {
		b.Run(tc.name, func(b *testing.B) {
			doc, err := OpenBytes(raw, Options{})
			if err != nil {
				b.Fatal(err)
			}
			defer doc.Close()
			p, err := doc.Page(tc.page)
			if err != nil {
				b.Fatal(err)
			}
			dst := pageImage(p, 2)
			opt := RenderOptions{Scale: 2}
			if err := p.Render(context.Background(), dst, opt); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := p.Render(context.Background(), dst, opt); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkVectorGuardT2_TileMiss(b *testing.B) {
	raw := guardLoadSampleBytes(b)
	for _, tc := range []struct {
		name string
		page int
	}{
		{"p07", 6},
		{"p09", 8},
	} {
		b.Run(tc.name, func(b *testing.B) {
			probeDoc, err := OpenBytes(raw, Options{})
			if err != nil {
				b.Fatal(err)
			}
			probePage, err := probeDoc.Page(tc.page)
			if err != nil {
				probeDoc.Close()
				b.Fatal(err)
			}
			miss, _, _ := guardPickSampleTiles(b, probePage, 6, 1024)
			probeDoc.Close()

			doc, err := OpenBytes(raw, Options{})
			if err != nil {
				b.Fatal(err)
			}
			defer doc.Close()
			p, err := doc.Page(tc.page)
			if err != nil {
				b.Fatal(err)
			}
			dst := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
			opt := RenderOptions{Scale: 6, Area: miss}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := p.Render(context.Background(), dst, opt); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkVectorGuardT2_TileHitCached(b *testing.B) {
	raw := guardLoadSampleBytes(b)
	for _, tc := range []struct {
		name string
		page int
	}{
		{"p07", 6},
		{"p09", 8},
	} {
		b.Run(tc.name, func(b *testing.B) {
			probeDoc, err := OpenBytes(raw, Options{})
			if err != nil {
				b.Fatal(err)
			}
			probePage, err := probeDoc.Page(tc.page)
			if err != nil {
				probeDoc.Close()
				b.Fatal(err)
			}
			_, hit1, hit2 := guardPickSampleTiles(b, probePage, 6, 1024)
			probeDoc.Close()

			doc, err := OpenBytes(raw, Options{})
			if err != nil {
				b.Fatal(err)
			}
			defer doc.Close()
			p, err := doc.Page(tc.page)
			if err != nil {
				b.Fatal(err)
			}
			dst := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
			if err := p.Render(context.Background(), dst, RenderOptions{Scale: 6, Area: hit1}); err != nil {
				b.Fatal(err)
			}
			opt := RenderOptions{Scale: 6, Area: hit2}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := p.Render(context.Background(), dst, opt); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkVectorGuardT3_ColdRender(b *testing.B) {
	raw := guardLoadSampleBytes(b)
	for _, tc := range []struct {
		name string
		page int
	}{
		{"p07", 6},
		{"p09", 8},
	} {
		b.Run(tc.name, func(b *testing.B) {
			opt := RenderOptions{Scale: 2}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				doc, err := OpenBytes(raw, Options{})
				if err != nil {
					b.Fatal(err)
				}
				p, err := doc.Page(tc.page)
				if err != nil {
					doc.Close()
					b.Fatal(err)
				}
				dst := pageImage(p, 2)
				b.StartTimer()
				if err := p.Render(context.Background(), dst, opt); err != nil {
					b.StopTimer()
					doc.Close()
					b.Fatal(err)
				}
				b.StopTimer()
				doc.Close()
				b.StartTimer()
			}
		})
	}
}

func BenchmarkVectorGuardT4_ColdText(b *testing.B) {
	raw := guardLoadSampleBytes(b)
	for _, tc := range []struct {
		name string
		page int
	}{
		{"p07", 6},
		{"p09", 8},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				doc, err := OpenBytes(raw, Options{})
				if err != nil {
					b.Fatal(err)
				}
				p, err := doc.Page(tc.page)
				if err != nil {
					doc.Close()
					b.Fatal(err)
				}
				b.StartTimer()
				if _, err := p.Chars(context.Background()); err != nil {
					b.StopTimer()
					doc.Close()
					b.Fatal(err)
				}
				b.StopTimer()
				doc.Close()
				b.StartTimer()
			}
		})
	}
}

func BenchmarkVectorGuardT5_NormalPages(b *testing.B) {
	raw := guardLoadSampleBytes(b)
	normalPages := []int{0, 1, 2, 3, 4, 5, 7, 9, 12, 13, 14}
	opt := RenderOptions{Scale: 2}

	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		rendered := 0
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			doc, err := OpenBytes(raw, Options{})
			if err != nil {
				b.Fatal(err)
			}
			var pages []*Page
			var dsts []*image.RGBA
			for _, idx := range normalPages {
				if idx >= doc.NumPages() {
					continue
				}
				p, err := doc.Page(idx)
				if err != nil {
					doc.Close()
					b.Fatal(err)
				}
				pages = append(pages, p)
				dsts = append(dsts, pageImage(p, 2))
			}
			b.StartTimer()
			for j, p := range pages {
				if err := p.Render(context.Background(), dsts[j], opt); err != nil {
					b.StopTimer()
					doc.Close()
					b.Fatal(err)
				}
				rendered++
			}
			b.StopTimer()
			doc.Close()
			b.StartTimer()
		}
		if rendered > 0 {
			b.ReportMetric(float64(b.Elapsed().Microseconds())/1000/float64(rendered), "ms/page")
		}
	})

	b.Run("warm", func(b *testing.B) {
		doc, err := OpenBytes(raw, Options{})
		if err != nil {
			b.Fatal(err)
		}
		defer doc.Close()
		var pages []*Page
		var dsts []*image.RGBA
		for _, idx := range normalPages {
			if idx >= doc.NumPages() {
				continue
			}
			p, err := doc.Page(idx)
			if err != nil {
				b.Fatal(err)
			}
			dst := pageImage(p, 2)
			if err := p.Render(context.Background(), dst, opt); err != nil {
				b.Fatal(err)
			}
			pages = append(pages, p)
			dsts = append(dsts, dst)
		}
		b.ReportAllocs()
		b.ResetTimer()
		rendered := 0
		for i := 0; i < b.N; i++ {
			for j, p := range pages {
				if err := p.Render(context.Background(), dsts[j], opt); err != nil {
					b.Fatal(err)
				}
				rendered++
			}
		}
		if rendered > 0 {
			b.ReportMetric(float64(b.Elapsed().Microseconds())/1000/float64(rendered), "ms/page")
		}
	})
}
