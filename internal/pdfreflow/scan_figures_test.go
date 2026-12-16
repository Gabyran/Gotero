package pdfreflow

import (
	"strings"
	"testing"

	"gotero/internal/pdfapi"
)

func scanOCRLine(x0, y0, x1, size float32, text string) Line {
	return Line{
		Text: text,
		Size: size,
		OCR:  true,
		Rect: pdfapi.Rect{X0: x0, Y0: y0, X1: x1, Y1: y0 + size},
	}
}

func rectsOverlap(a, b pdfapi.Rect) bool {
	return min(a.X1, b.X1) > max(a.X0, b.X0) && min(a.Y1, b.Y1) > max(a.Y0, b.Y0)
}

func TestScannedVerticalGapFigureWithoutCaptionDropsNoise(t *testing.T) {
	wantRect := pdfapi.Rect{X0: 145, Y0: 185, X1: 465, Y1: 318}
	probed := 0
	page := Page{
		W: 612,
		H: 792,
		Lines: []Line{
			scanOCRLine(72, 100, 535, 11.0, "Hold the deck in your left hand as shown in Figure 2 and keep the"),
			scanOCRLine(72, 116, 532, 10.6, "index finger curled lightly along the front edge of the packet."),
			scanOCRLine(72, 132, 310, 11.2, "This grip conceals the natural break."),
			scanOCRLine(220, 198, 242, 9.5, "KS"),
			scanOCRLine(315, 244, 338, 10.0, "있."),
			scanOCRLine(430, 286, 446, 9.0, "16"),
			scanOCRLine(162, 298, 188, 9.4, "А23"),
			scanOCRLine(72, 345, 536, 11.0, "Now turn the top two cards over together as one smooth single unit"),
			scanOCRLine(72, 361, 528, 10.8, "while rotating your wrist toward the audience so the edges stay"),
			scanOCRLine(72, 377, 290, 11.0, "perfectly squared throughout the move."),
		},
		InkBox: func(cand pdfapi.Rect) (pdfapi.Rect, bool) {
			probed++
			if cand.Y0 <= 190 && cand.Y1 >= 315 {
				return wantRect, true
			}
			return pdfapi.Rect{}, false
		},
	}

	res := Build([]Page{page})
	if probed == 0 {
		t.Fatal("expected InkBox to be probed for vertical gap")
	}

	var kinds []Kind
	var figs []Block
	var paras []Block
	for _, blk := range res.Blocks {
		kinds = append(kinds, blk.Kind)
		switch blk.Kind {
		case Figure:
			figs = append(figs, blk)
		case Para:
			paras = append(paras, blk)
		}
	}

	if len(figs) != 1 {
		t.Fatalf("expected 1 Figure block, got %d (blocks=%+v)", len(figs), res.Blocks)
	}
	if figs[0].Rect != wantRect {
		t.Fatalf("figure rect = %+v, want %+v", figs[0].Rect, wantRect)
	}
	if len(paras) != 2 {
		t.Fatalf("expected 2 separate Para blocks around figure, got %d: %+v", len(paras), paras)
	}
	if len(kinds) != 3 || kinds[0] != Para || kinds[1] != Figure || kinds[2] != Para {
		t.Fatalf("reading order kinds = %v, want [Para Figure Para]", kinds)
	}
	for _, blk := range res.Blocks {
		for _, junk := range []string{"KS", "있.", "16", "А23"} {
			if strings.Contains(blk.Text, junk) {
				t.Errorf("figure noise %q leaked into block %+v", junk, blk)
			}
		}
	}
	for _, u := range res.Units() {
		for _, junk := range []string{"KS", "있.", "16", "А23"} {
			if strings.Contains(u.Text, junk) {
				t.Errorf("figure noise %q leaked into translation unit %+v", junk, u)
			}
		}
	}
}

func TestScannedTopAndBottomGapFiguresAndBlankWhitespaceRejection(t *testing.T) {
	topFig := pdfapi.Rect{X0: 150, Y0: 88, X1: 460, Y1: 215}
	botFig := pdfapi.Rect{X0: 140, Y0: 460, X1: 470, Y1: 660}

	p1 := Page{
		W: 612,
		H: 792,
		Lines: []Line{
			scanOCRLine(260, 140, 282, 9.5, "KS"),
			scanOCRLine(72, 245, 535, 11.0, "This chapter ends with a concise summary of the classic pass and"),
			scanOCRLine(72, 261, 490, 10.8, "the timing cues required to mask every finger movement cleanly."),
		},
		InkBox: func(cand pdfapi.Rect) (pdfapi.Rect, bool) {
			if cand.Y0 <= 95 && cand.Y1 >= 210 {
				return topFig, true
			}
			return pdfapi.Rect{}, false
		},
	}

	p2 := Page{
		W: 612,
		H: 792,
		Lines: []Line{
			scanOCRLine(72, 100, 535, 11.0, "Examine the final hand position illustrated below before trying"),
			scanOCRLine(72, 116, 510, 10.9, "to accelerate the turnover in front of a live table audience."),
			scanOCRLine(290, 550, 312, 9.2, "10"),
		},
		InkBox: func(cand pdfapi.Rect) (pdfapi.Rect, bool) {
			if cand.Y0 <= 465 && cand.Y1 >= 655 {
				return botFig, true
			}
			return pdfapi.Rect{}, false
		},
	}

	res := Build([]Page{p1, p2})

	var p1Blocks, p2Blocks []Block
	for _, blk := range res.Blocks {
		if blk.Page == 0 {
			p1Blocks = append(p1Blocks, blk)
		} else if blk.Page == 1 {
			p2Blocks = append(p2Blocks, blk)
		}
	}

	if len(p1Blocks) != 2 || p1Blocks[0].Kind != Figure || p1Blocks[1].Kind != Para {
		t.Fatalf("page 0 blocks = %+v, want [Figure, Para] with no false bottom figure", p1Blocks)
	}
	if p1Blocks[0].Rect != topFig {
		t.Fatalf("page 0 figure rect = %+v, want %+v", p1Blocks[0].Rect, topFig)
	}
	if len(p2Blocks) != 2 || p2Blocks[0].Kind != Para || p2Blocks[1].Kind != Figure {
		t.Fatalf("page 1 blocks = %+v, want [Para, Figure]", p2Blocks)
	}
	if p2Blocks[1].Rect != botFig {
		t.Fatalf("page 1 figure rect = %+v, want %+v", p2Blocks[1].Rect, botFig)
	}
}

func TestScannedSideBySideHalfColumnFiguresLeftAndRight(t *testing.T) {
	t.Run("leftTextRightFigure", func(t *testing.T) {
		rightFig := pdfapi.Rect{X0: 325, Y0: 168, X1: 525, Y1: 288}
		page := Page{
			W: 612,
			H: 792,
			Lines: []Line{
				scanOCRLine(72, 100, 536, 11.0, "Before executing the turnover, establish a clean pinky break beneath"),
				scanOCRLine(72, 116, 534, 10.8, "the top two cards while squaring the deck with your right fingers."),
				scanOCRLine(72, 165, 286, 11.0, "Grip the right edge between thumb"),
				scanOCRLine(72, 181, 288, 10.7, "and middle finger as shown at the"),
				scanOCRLine(72, 197, 284, 11.1, "right while the index finger bends"),
				scanOCRLine(72, 213, 287, 10.9, "gently across the center back of"),
				scanOCRLine(72, 229, 250, 11.0, "the double card packet cleanly."),
				scanOCRLine(380, 195, 404, 9.5, "QH"),
				scanOCRLine(460, 245, 474, 9.0, "7"),
				scanOCRLine(72, 320, 536, 11.0, "Once the packet clears the deck, lower it flush onto the top surface"),
				scanOCRLine(72, 336, 480, 10.9, "without pausing or drawing attention to your fingertips."),
			},
			InkBox: func(cand pdfapi.Rect) (pdfapi.Rect, bool) {
				if cand.X0 >= 285 && cand.X1 >= 500 && rectsOverlap(cand, rightFig) {
					return rightFig, true
				}
				return pdfapi.Rect{}, false
			},
		}

		res := Build([]Page{page})
		var figs []Block
		var paras []Block
		var kinds []Kind
		for _, blk := range res.Blocks {
			kinds = append(kinds, blk.Kind)
			if blk.Kind == Figure {
				figs = append(figs, blk)
			} else if blk.Kind == Para {
				paras = append(paras, blk)
			}
		}
		if len(figs) != 1 || figs[0].Rect != rightFig {
			t.Fatalf("figs = %+v, want 1 figure with rect %+v", figs, rightFig)
		}
		if len(paras) != 3 {
			t.Fatalf("expected 3 intact Para blocks (top, narrow, bottom), got %d: %+v", len(paras), paras)
		}
		if !strings.Contains(paras[1].Text, "Grip the right edge") || !strings.Contains(paras[1].Text, "double card packet cleanly.") {
			t.Fatalf("narrow left paragraph broken: %q", paras[1].Text)
		}
		if len(kinds) != 4 || kinds[0] != Para || kinds[1] != Para || kinds[2] != Figure || kinds[3] != Para {
			t.Fatalf("order kinds = %v, want [Para Para Figure Para]", kinds)
		}
		for _, p := range paras {
			if strings.Contains(p.Text, "QH") || strings.Contains(p.Text, " 7 ") {
				t.Errorf("side figure noise leaked into para: %q", p.Text)
			}
		}
	})

	t.Run("rightTextLeftFigure", func(t *testing.T) {
		leftFig := pdfapi.Rect{X0: 82, Y0: 168, X1: 288, Y1: 288}
		page := Page{
			W: 612,
			H: 792,
			Lines: []Line{
				scanOCRLine(72, 100, 536, 11.0, "Keep the deck tilted slightly downward so spectators seated across"),
				scanOCRLine(72, 116, 534, 10.8, "the table never glimpse the separated back corner."),
				scanOCRLine(320, 165, 536, 11.0, "Check the thumb alignment first."),
				scanOCRLine(320, 181, 535, 10.8, "Notice how the left palm frames"),
				scanOCRLine(320, 197, 534, 11.1, "the lower packet while the upper"),
				scanOCRLine(320, 213, 536, 10.9, "cards pivot around the outer edge"),
				scanOCRLine(320, 229, 470, 11.0, "in a single continuous arc."),
				scanOCRLine(155, 210, 178, 9.5, "KS"),
				scanOCRLine(72, 320, 536, 11.0, "Practice this motion slowly in front of a mirror until the turnover"),
				scanOCRLine(72, 336, 460, 10.9, "looks indistinguishable from turning a single card."),
			},
			InkBox: func(cand pdfapi.Rect) (pdfapi.Rect, bool) {
				if cand.X1 <= 325 && rectsOverlap(cand, leftFig) {
					return leftFig, true
				}
				return pdfapi.Rect{}, false
			},
		}

		res := Build([]Page{page})
		var figs []Block
		var paras []Block
		for _, blk := range res.Blocks {
			if blk.Kind == Figure {
				figs = append(figs, blk)
			} else if blk.Kind == Para {
				paras = append(paras, blk)
			}
		}
		if len(figs) != 1 || figs[0].Rect != leftFig {
			t.Fatalf("figs = %+v, want 1 figure with rect %+v", figs, leftFig)
		}
		if len(paras) != 3 {
			t.Fatalf("expected 3 intact Para blocks, got %d: %+v", len(paras), paras)
		}
		if !strings.Contains(paras[1].Text, "Check the thumb alignment first.") || !strings.Contains(paras[1].Text, "single continuous arc.") {
			t.Fatalf("right narrow paragraph broken: %q", paras[1].Text)
		}
		for _, p := range paras {
			if strings.Contains(p.Text, "KS") {
				t.Errorf("left figure noise leaked into para: %q", p.Text)
			}
		}
	})
}

func TestScannedFiguresSkipDocLayoutCoveredRegions(t *testing.T) {
	figRect := pdfapi.Rect{X0: 120, Y0: 175, X1: 490, Y1: 315}
	formulaRect := pdfapi.Rect{X0: 150, Y0: 420, X1: 460, Y1: 510}
	probedCovered := 0

	page := Page{
		W: 612,
		H: 792,
		Lines: []Line{
			scanOCRLine(72, 100, 536, 11.0, "The diagram below shows the layout detected by DocLayout-YOLO."),
			scanOCRLine(72, 116, 480, 10.8, "Scanned fallback must skip regions already covered by layout."),
			scanOCRLine(250, 230, 275, 9.5, "KS"),
			scanOCRLine(72, 340, 536, 11.0, "Between the figure and the isolated formula sits normal body text"),
			scanOCRLine(72, 356, 520, 10.9, "which connects the two protected layout elements cleanly."),
			scanOCRLine(200, 455, 380, 10.5, "E = mc^2"),
			scanOCRLine(72, 540, 536, 11.0, "The concluding paragraph closes the section without any extra"),
			scanOCRLine(72, 556, 470, 10.8, "duplicate figures emitted for covered regions."),
		},
		Layout: []LayoutRegion{
			{Kind: RegionFigure, Rect: figRect, Conf: 0.95},
			{Kind: RegionFormula, Rect: formulaRect, Conf: 0.94},
		},
		InkBox: func(cand pdfapi.Rect) (pdfapi.Rect, bool) {
			if rectsOverlap(cand, figRect) || rectsOverlap(cand, formulaRect) {
				probedCovered++
				return cand, true
			}
			return pdfapi.Rect{}, false
		},
	}

	res := Build([]Page{page})
	figs, formulas := 0, 0
	for _, blk := range res.Blocks {
		if blk.Kind == Figure {
			figs++
		}
		if blk.Kind == Formula {
			formulas++
		}
	}
	if figs != 1 {
		t.Fatalf("expected 1 Figure (no duplicate), got %d: %+v", figs, res.Blocks)
	}
	if formulas != 1 {
		t.Fatalf("expected 1 Formula, got %d", formulas)
	}
	if probedCovered != 0 {
		t.Fatalf("InkBox should not be called on DocLayout-covered regions, called %d times", probedCovered)
	}
}

func TestScannedNilInkBoxDegradationAndInlineRefFallback(t *testing.T) {
	t.Run("blankGapNoRefNoFigure", func(t *testing.T) {
		page := Page{
			W: 612,
			H: 792,
			Lines: []Line{
				scanOCRLine(72, 100, 536, 11.0, "This section ends cleanly with wide vertical breathing room"),
				scanOCRLine(72, 116, 480, 10.8, "before the next topic starts lower down on the same page."),
				scanOCRLine(72, 340, 536, 11.0, "Another topic opens here without mentioning any illustration"),
				scanOCRLine(72, 356, 470, 10.9, "and with no InkBox attached to probe the white gap."),
			},
		}
		res := Build([]Page{page})
		for _, blk := range res.Blocks {
			if blk.Kind == Figure {
				t.Fatalf("unexpected Figure on blank gap without InkBox: %+v", blk)
			}
		}
	})

	t.Run("noiseClusterWithInlineRefFallback", func(t *testing.T) {
		page := Page{
			W: 612,
			H: 792,
			Lines: []Line{
				scanOCRLine(72, 100, 536, 11.0, "Position the thumb across the upper corner as shown in Figure 3"),
				scanOCRLine(72, 116, 490, 10.8, "before sliding the top card smoothly off the squared packet."),
				scanOCRLine(230, 210, 252, 9.5, "KS"),
				scanOCRLine(340, 260, 356, 9.2, "16"),
				scanOCRLine(72, 345, 536, 11.0, "Release pressure once the card passes the outer fingertip."),
			},
		}
		res := Build([]Page{page})
		figs := 0
		for _, blk := range res.Blocks {
			if blk.Kind == Figure {
				figs++
			}
			if strings.Contains(blk.Text, "KS") || strings.Contains(blk.Text, "16") {
				t.Errorf("noise leaked into block %+v", blk)
			}
		}
		if figs != 1 {
			t.Fatalf("expected 1 conservative fallback Figure with inline ref + noise cluster, got %d (blocks=%+v)", figs, res.Blocks)
		}
	})
}

func TestScannedOrphanOCRNoiseOutsideFiguresFilteredAndParaSplit(t *testing.T) {
	figRect := pdfapi.Rect{X0: 150, Y0: 250, X1: 460, Y1: 370}
	page := Page{
		W: 612,
		H: 792,
		Lines: []Line{
			scanOCRLine(72, 92, 130, 16.0, "导论"),
			scanOCRLine(72, 126, 535, 11.0, "First paragraph starts right below the heading and continues cleanly"),
			scanOCRLine(72, 142, 532, 10.8, "to the end of its sentence without breaking before the short word"),
			scanOCRLine(72, 158, 108, 11.0, "done."),
			scanOCRLine(480, 190, 488, 9.0, "|"),
			scanOCRLine(510, 208, 520, 9.0, "x"),
			scanOCRLine(72, 224, 530, 11.0, "Second paragraph ends right before the figure without punctuation"),
			scanOCRLine(72, 400, 536, 11.0, "third paragraph sits below the figure and must never be glued to"),
			scanOCRLine(72, 416, 480, 10.9, "the unfinished line above the illustration."),
			scanOCRLine(420, 480, 444, 9.2, "있."),
			scanOCRLine(460, 510, 480, 9.2, "А2"),
			scanOCRLine(390, 540, 398, 9.0, "•"),
		},
		InkBox: func(cand pdfapi.Rect) (pdfapi.Rect, bool) {
			if rectsOverlap(cand, figRect) {
				return figRect, true
			}
			return pdfapi.Rect{}, false
		},
	}

	res := Build([]Page{page})

	var foundHeading, foundDone bool
	var paras []Block
	figs := 0
	for _, blk := range res.Blocks {
		if blk.Kind == Heading && blk.Text == "导论" {
			foundHeading = true
		}
		if blk.Kind == Figure {
			figs++
		}
		if blk.Kind == Para {
			paras = append(paras, blk)
			if strings.Contains(blk.Text, "done.") {
				foundDone = true
			}
		}
		for _, junk := range []string{"|", "있.", "А2", "•"} {
			if strings.Contains(blk.Text, junk) {
				t.Errorf("orphan OCR noise %q leaked into block %+v", junk, blk)
			}
		}
		if strings.TrimSpace(blk.Text) == "x" {
			t.Errorf("orphan single-char OCR noise %q leaked as standalone block", blk.Text)
		}
	}
	if !foundHeading {
		t.Fatalf("legitimate CJK heading dropped: %+v", res.Blocks)
	}
	if !foundDone {
		t.Fatalf("legitimate short paragraph-ending word 'done.' dropped: %+v", res.Blocks)
	}
	if figs != 1 {
		t.Fatalf("expected 1 Figure, got %d", figs)
	}
	if len(paras) != 3 {
		t.Fatalf("expected 3 separate Para blocks (figure must prevent gluing), got %d: %+v", len(paras), paras)
	}
	if strings.Contains(paras[1].Text, "third paragraph") {
		t.Fatalf("paragraph above figure was glued to paragraph below figure: %q", paras[1].Text)
	}
}
