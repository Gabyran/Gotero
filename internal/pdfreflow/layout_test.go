package pdfreflow

import (
	"strings"
	"testing"

	"gotero/internal/flowdoc"
	"gotero/internal/pdfapi"
)

func TestBuildWithDocLayoutFormulaFigureAndAbandon(t *testing.T) {
	page := Page{
		W: 612,
		H: 792,
		Lines: []Line{
			// Watermark / running header inside RegionAbandon
			{Text: "arXiv:1706.03762v7 [cs.CL]", Rect: pdfapi.Rect{X0: 40, Y0: 20, X1: 220, Y1: 32}, Size: 9},
			// Prose before formula
			{Text: "We compute the attention function on a set of queries simultaneously.", Rect: pdfapi.Rect{X0: 72, Y0: 100, X1: 540, Y1: 114}, Size: 11},
			// Garbled math text inside RegionFormula + equation number inside RegionFormulaCaption
			{Text: "Attention(Q,K,V) = softmax(QKT / sqrt(dk))V", Rect: pdfapi.Rect{X0: 150, Y0: 140, X1: 420, Y1: 165}, Size: 11},
			{Text: "(1)", Rect: pdfapi.Rect{X0: 510, Y0: 145, X1: 535, Y1: 160}, Size: 11},
			// Prose after formula
			{Text: "The two most commonly used attention functions are additive and dot-product.", Rect: pdfapi.Rect{X0: 72, Y0: 195, X1: 540, Y1: 209}, Size: 11},
			// Internal diagram labels inside RegionFigure
			{Text: "Multi-Head Attention", Rect: pdfapi.Rect{X0: 180, Y0: 290, X1: 320, Y1: 302}, Size: 9},
			{Text: "Add & Norm", Rect: pdfapi.Rect{X0: 200, Y0: 320, X1: 280, Y1: 332}, Size: 9},
			// External figure caption inside RegionFigureCaption
			{Text: "Figure 1: The Transformer model architecture.", Rect: pdfapi.Rect{X0: 120, Y0: 420, X1: 460, Y1: 434}, Size: 10},
		},
		Layout: []LayoutRegion{
			{Kind: RegionAbandon, Rect: pdfapi.Rect{X0: 35, Y0: 15, X1: 240, Y1: 36}, Conf: 0.92},
			{Kind: RegionFormula, Rect: pdfapi.Rect{X0: 140, Y0: 134, X1: 430, Y1: 172}, Conf: 0.95},
			{Kind: RegionFormulaCaption, Rect: pdfapi.Rect{X0: 505, Y0: 142, X1: 540, Y1: 164}, Conf: 0.90},
			{Kind: RegionFigure, Rect: pdfapi.Rect{X0: 110, Y0: 240, X1: 500, Y1: 410}, Conf: 0.96},
			{Kind: RegionFigureCaption, Rect: pdfapi.Rect{X0: 115, Y0: 416, X1: 470, Y1: 440}, Conf: 0.91},
		},
	}

	res := Build([]Page{page})

	var (
		formulas int
		figures  int
		captions int
		paras    []string
	)
	for _, blk := range res.Blocks {
		switch blk.Kind {
		case Formula:
			formulas++
			// Formula box must include merged equation number (1) up to ~X1=540.
			if blk.Rect.X1 < 535 {
				t.Errorf("formula rect did not merge equation number: %+v", blk.Rect)
			}
		case Figure:
			figures++
		case Caption:
			captions++
			if !strings.Contains(blk.Text, "Figure 1:") {
				t.Errorf("unexpected caption text: %q", blk.Text)
			}
		case Para:
			paras = append(paras, blk.Text)
		}
	}

	if formulas != 1 {
		t.Fatalf("expected 1 Formula block, got %d (blocks=%+v)", formulas, res.Blocks)
	}
	if figures != 1 {
		t.Fatalf("expected 1 Figure block (no duplicate heuristic crop), got %d (blocks=%+v)", figures, res.Blocks)
	}
	if captions != 1 {
		t.Fatalf("expected 1 Caption block, got %d", captions)
	}

	allProse := strings.Join(paras, "\n")
	for _, forbidden := range []string{"arXiv:1706.03762", "softmax(QKT", "Multi-Head Attention", "Add & Norm"} {
		if strings.Contains(allProse, forbidden) {
			t.Errorf("prose leaked protected/abandoned text %q:\n%s", forbidden, allProse)
		}
	}
	for _, want := range []string{"attention function", "additive and dot-product"} {
		if !strings.Contains(allProse, want) {
			t.Errorf("prose missing %q:\n%s", want, allProse)
		}
	}

	// Verify FlowDoc renders Formula and Figure as cropped images and Units() skips them.
	fdoc := res.FlowDoc()
	imgBlocks := 0
	for _, fb := range fdoc.Blocks {
		if fb.Kind == flowdoc.KindImage && fb.Image != nil && strings.HasPrefix(fb.Image.Src, "pdfcrop:") {
			imgBlocks++
		}
	}
	if imgBlocks != 2 {
		t.Fatalf("expected 2 cropped image blocks (1 formula + 1 figure), got %d", imgBlocks)
	}
	for _, u := range res.Units() {
		if u.Kind == Formula || u.Kind == Figure {
			t.Errorf("Units() should not include Formula/Figure block: %+v", u)
		}
	}
}
