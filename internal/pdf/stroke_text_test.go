package pdf

import (
	"image"
	"testing"

	"gotero/internal/pdf/font"
)

func darkFraction(img *image.RGBA, r image.Rectangle) float64 {
	r = r.Intersect(img.Bounds())
	if r.Empty() {
		return 0
	}
	dark := 0
	total := r.Dx() * r.Dy()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := px(img, x, y)
			if c[0] < 128 && c[1] < 128 && c[2] < 128 {
				dark++
			}
		}
	}
	return float64(dark) / float64(total)
}

func inkSum(img *image.RGBA, r image.Rectangle) int64 {
	r = r.Intersect(img.Bounds())
	var sum int64
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := px(img, x, y)
			sum += int64(255 - (c[0]+c[1]+c[2])/3)
		}
	}
	return sum
}

func TestStrokedTextUsesUserSpaceLineWidth(t *testing.T) {
	res := "<< /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >>"

	cases := []struct {
		name    string
		content string
		scale   float64
	}{
		{
			name:    "Tf_stroke_only_Tr1",
			content: "q 0 G 0.5 w BT /F1 36 Tf 1 Tr 30 35 Td (O) Tj ET Q",
			scale:   2,
		},
		{
			name:    "Tf_faux_bold_Tr2",
			content: "q 0 g 0 G 0.5 w BT /F1 36 Tf 2 Tr 30 35 Td (O) Tj ET Q",
			scale:   2,
		},
		{
			name:    "Tm_scaled_faux_bold_Tr2",
			content: "q 0 g 0 G 0.5 w BT /F1 1 Tf 2 Tr 36 0 0 36 30 35 Tm (O) Tj ET Q",
			scale:   2,
		},
		{
			name:    "CTM_scaled_faux_bold_Tr2",
			content: "q 0.12 0 0 0.12 0 0 cm 0 g 0 G 4.167 w BT /F1 300 Tf 2 Tr 250 291.67 Td (O) Tj ET Q",
			scale:   2,
		},
		{
			name:    "Tz_horizontal_scale_Tr2",
			content: "q 0 g 0 G 0.5 w BT /F1 36 Tf 100 Tz 2 Tr 30 35 Td (O) Tj ET Q",
			scale:   2,
		},
	}

	var tfBoldImg, tmBoldImg *image.RGBA
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := buildPDFPage("/MediaBox [0 0 100 100]", []byte(tc.content), res)
			img := renderTest(t, data, tc.scale)
			if tc.name == "Tf_faux_bold_Tr2" {
				tfBoldImg = img
			}
			if tc.name == "Tm_scaled_faux_bold_Tr2" {
				tmBoldImg = img
			}

			// Glyph "O" at (30,35) size 36pt spans roughly x=[31..57], y=[35..61] in PDF coords,
			// which in top-down image coords at scale=2 is x=[62..114], y=[78..130].
			// The interior counter center is around PDF (44, 48) -> image (88, 104).
			expectPx(t, img, 88, 104, [3]int{255, 255, 255}, 5)

			// Well outside the glyph (PDF (15, 50) -> image (30, 100)) must stay white
			// (no giant miter spikes or over-scaled stroke bleed).
			expectPx(t, img, 30, 100, [3]int{255, 255, 255}, 5)

			// Glyph region should have visible ink, but far from a solid black block.
			box := image.Rect(60, 74, 118, 134)
			frac := darkFraction(img, box)
			if frac < 0.03 || frac > 0.55 {
				t.Errorf("dark fraction in glyph box = %.3f, want in (0.03, 0.55)", frac)
			}
		})
	}

	// Tf-scaled and Tm-scaled stroked text must render identically when their glyph-to-user
	// matrices match, because line width is in user space rather than text space.
	if tfBoldImg != nil && tmBoldImg != nil {
		diff := 0
		b := tfBoldImg.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if !closeTo(px(tfBoldImg, x, y), px(tmBoldImg, x, y), 1) {
					diff++
				}
			}
		}
		if diff > 0 {
			t.Errorf("Tf-scaled vs Tm-scaled Tr 2 differed in %d pixels, want 0", diff)
		}
	}
}

func TestStrokedTextEdgeCases(t *testing.T) {
	res := "<< /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >>"

	t.Run("zero_width_Tr1_hairline_visible", func(t *testing.T) {
		data := buildPDFPage("/MediaBox [0 0 100 100]", []byte("q 0 G 0 w BT /F1 36 Tf 1 Tr 30 35 Td (O) Tj ET Q"), res)
		img := renderTest(t, data, 2)
		box := image.Rect(60, 74, 118, 134)
		frac := darkFraction(img, box)
		if frac < 0.02 || frac > 0.40 {
			t.Errorf("zero-width Tr 1 dark fraction = %.3f, want in (0.02, 0.40)", frac)
		}
		expectPx(t, img, 88, 104, [3]int{255, 255, 255}, 5)
	})

	t.Run("subpixel_faux_bold_not_clamped_to_1px", func(t *testing.T) {
		// At scale=0.5, a 12pt "O" is ~6px tall; 0.2pt faux-bold stroke is 0.1px wide.
		// If MinLineWidth=1 were applied to non-zero text strokes, w would inflate 10x to
		// 2.0pt (1px) and more than double the total glyph ink.
		regular := buildPDFPage("/MediaBox [0 0 100 100]", []byte("q 0 g BT /F1 12 Tf 0 Tr 30 40 Td (O) Tj ET Q"), res)
		bold := buildPDFPage("/MediaBox [0 0 100 100]", []byte("q 0 g 0 G 0.2 w BT /F1 12 Tf 2 Tr 30 40 Td (O) Tj ET Q"), res)
		imgReg := renderTest(t, regular, 0.5)
		imgBold := renderTest(t, bold, 0.5)

		regInk := inkSum(imgReg, imgReg.Bounds())
		boldInk := inkSum(imgBold, imgBold.Bounds())
		if regInk == 0 {
			t.Fatal("regular glyph produced zero ink")
		}
		ratio := float64(boldInk) / float64(regInk)
		if ratio < 1.02 || ratio > 1.45 {
			t.Errorf("subpixel faux-bold ink ratio = %.3f (bold=%d reg=%d), want in (1.02, 1.45)", ratio, boldInk, regInk)
		}
	})

	t.Run("dashed_stroke_evaluated_in_user_space", func(t *testing.T) {
		solid := buildPDFPage("/MediaBox [0 0 100 100]", []byte("q 0 G 0.6 w BT /F1 48 Tf 1 Tr 35 25 Td (I) Tj ET Q"), res)
		dashed := buildPDFPage("/MediaBox [0 0 100 100]", []byte("q 0 G 0.6 w [3 3] 0 d BT /F1 48 Tf 1 Tr 35 25 Td (I) Tj ET Q"), res)
		imgSolid := renderTest(t, solid, 2)
		imgDashed := renderTest(t, dashed, 2)

		solidInk := inkSum(imgSolid, imgSolid.Bounds())
		dashedInk := inkSum(imgDashed, imgDashed.Bounds())
		if solidInk == 0 {
			t.Fatal("solid stroked glyph produced zero ink")
		}
		ratio := float64(dashedInk) / float64(solidInk)
		if ratio < 0.30 || ratio > 0.70 {
			t.Errorf("dashed/solid stroked text ink ratio = %.3f (dashed=%d solid=%d), want in (0.30, 0.70)", ratio, dashedInk, solidInk)
		}
	})

	t.Run("zero_size_stroked_text_draws_nothing", func(t *testing.T) {
		data := buildPDFPage("/MediaBox [0 0 100 100]", []byte("q 0 G 4 w 1 J BT /F1 0 Tf 1 Tr 50 50 Td (O) Tj ET Q"), res)
		img := renderTest(t, data, 1)
		if ink := inkSum(img, img.Bounds()); ink != 0 {
			t.Errorf("zero-size stroked text produced ink = %d, want 0", ink)
		}
	})
}

func TestStrokedCJKFauxBoldNotBlackBlocks(t *testing.T) {
	if font.SystemCJK("GB1", true) == nil && font.SystemCJK("GB1", false) == nil {
		t.Skip("no system CJK font available")
	}

	// Build a Type0 CIDFont using UniGB-UTF16-H for Songti (F1) and Heiti (F2),
	// matching how Word/WPS emit faux-bold Chinese headers and headings ("摘 要").
	// UTF-16BE: 摘 = 6458, space = 0020, 要 = 8981.
	extra := []tobj{
		// 5: F1 Songti Type0
		{dict: "<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UTF16-H /DescendantFonts [6 0 R] >>"},
		// 6: F1 CIDFont
		{dict: "<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> /DW 1000 /FontDescriptor << /Type /FontDescriptor /FontName /STSong-Light /Flags 6 /FontBBox [0 -200 1000 900] >> >>"},
		// 7: F2 Heiti Type0
		{dict: "<< /Type /Font /Subtype /Type0 /BaseFont /STHeiti /Encoding /UniGB-UTF16-H /DescendantFonts [8 0 R] >>"},
		// 8: F2 CIDFont
		{dict: "<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STHeiti /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> /DW 1000 /FontDescriptor << /Type /FontDescriptor /FontName /STHeiti /Flags 4 /FontBBox [0 -200 1000 900] >> >>"},
	}

	content := `
q
0 g 0 G
0.3 w
BT /F1 10.5 Tf 2 Tr 80 120 Td <645800208981> Tj ET
0.75 w 20 112 m 200 112 l S
0.5 w 20 109 m 200 109 l S
0.5 w
BT /F2 16 Tf 2 Tr 70 65 Td <645800208981> Tj ET
BT /F1 10.5 Tf 0 Tr 80 25 Td <645800208981> Tj ET
Q
`
	res := "<< /Font << /F1 5 0 R /F2 7 0 R >> >>"
	data := buildPDFPage("/MediaBox [0 0 220 150]", []byte(content), res, extra...)
	img := renderTest(t, data, 2)

	// 16pt Heiti faux-bold heading "摘": PDF x=[70..86], y=[65..81] -> image x=[140..172], y=[138..170].
	headingBox := image.Rect(140, 138, 172, 170)
	headingFrac := darkFraction(img, headingBox)
	if headingFrac < 0.15 || headingFrac > 0.72 {
		t.Errorf("16pt CJK faux-bold heading dark fraction = %.3f, want in (0.15, 0.72)", headingFrac)
	}

	// 10.5pt Songti faux-bold header "摘": PDF x=[80..91], y=[120..131] -> image x=[160..182], y=[38..60].
	headerBox := image.Rect(160, 38, 182, 60)
	headerFrac := darkFraction(img, headerBox)
	if headerFrac < 0.10 || headerFrac > 0.65 {
		t.Errorf("10.5pt CJK faux-bold header dark fraction = %.3f, want in (0.10, 0.65)", headerFrac)
	}

	// Margin directly above header "摘" (PDF y=138 -> image y=24) must stay white (no miter spikes).
	for x := 155; x <= 190; x++ {
		if c := px(img, x, 24); !closeTo(c, [3]int{255, 255, 255}, 5) {
			t.Errorf("unexpected ink above header at (%d,24) = %v", x, c)
			break
		}
	}
}
