package pdf2zh

import (
	"bytes"
	"math"

	"gotero/internal/pdf"
	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/geom"
)

type gfxState struct {
	ctm geom.Matrix
	tl  float64
}

// eraseBlocksFromContentStream rewrites a PDF page content stream to remove
// text-showing operators (Tj, TJ, ', ") whose visual positions fall inside any
// translated prose block (and outside protected regions), while leaving all
// vector graphics, figures, shading, formulas, and non-translated text intact.
//
// Crucially, text positioning operators (Tm, Td, TD, T*, Tf, TL) are preserved
// so remaining text/formulas never shift position.
func eraseBlocksFromContentStream(p *pdf.Page, orig []byte, blocks []translatedBlock, protected []geom.Rect) ([]byte, []bool, int) {
	erasedBlock := make([]bool, len(blocks))
	if len(orig) == 0 || len(blocks) == 0 || p == nil {
		return orig, erasedBlock, 0
	}

	pageM := p.Transform(0)
	lex := cos.NewLexer(orig)

	var out bytes.Buffer
	out.Grow(len(orig))

	// State tracking
	st := gfxState{ctm: geom.Identity}
	var stack []gfxState
	inText := false
	tm := geom.Identity
	tlm := geom.Identity

	// Collect current statement's raw byte span + parsed operands.
	type operand struct {
		kind cos.TokKind
		num  float64
		hasN bool
		str  string
	}
	var ops []operand
	stmtStart := 0
	lastCopied := 0
	erasedOps := 0

	flushKeep := func(end int) {
		if end > lastCopied {
			out.Write(orig[lastCopied:end])
			lastCopied = end
		}
	}

	checkPointInBlocks := func(pt geom.Point) int {
		// Never erase anything inside an explicitly protected formula/figure box.
		for _, pr := range protected {
			if pt.X >= pr.X0-1 && pt.X <= pr.X1+1 && pt.Y >= pr.Y0-1 && pt.Y <= pr.Y1+1 {
				return -1
			}
		}
		for i, tb := range blocks {
			r := tb.Block.Bounds
			padY := math.Max(2.5, tb.Block.FontSize*0.35)
			padX := math.Max(2.0, tb.Block.FontSize*0.25)
			if pt.X >= r.X0-padX && pt.X <= r.X1+padX && pt.Y >= r.Y0-padY && pt.Y <= r.Y1+padY {
				return i
			}
		}
		return -1
	}

	numAt := func(idx int) (float64, bool) {
		if idx < 0 || idx >= len(ops) || !ops[idx].hasN {
			return 0, false
		}
		return ops[idx].num, true
	}

	for {
		lex.SkipSpace()
		tokStart := lex.Pos()
		if len(ops) == 0 {
			stmtStart = tokStart
		}
		tok, err := lex.Next()
		if err != nil || tok.Kind == cos.TokEOF {
			break
		}
		tokEnd := lex.Pos()

		switch tok.Kind {
		case cos.TokInt:
			ops = append(ops, operand{kind: tok.Kind, num: float64(tok.Int), hasN: true})
			continue
		case cos.TokReal:
			ops = append(ops, operand{kind: tok.Kind, num: tok.Real, hasN: true})
			continue
		case cos.TokName, cos.TokString:
			ops = append(ops, operand{kind: tok.Kind, str: string(tok.Data)})
			continue
		case cos.TokArrayOpen:
			skipNested(lex, cos.TokArrayOpen, cos.TokArrayClose)
			ops = append(ops, operand{kind: cos.TokArrayOpen})
			continue
		case cos.TokDictOpen:
			skipNested(lex, cos.TokDictOpen, cos.TokDictClose)
			ops = append(ops, operand{kind: cos.TokDictOpen})
			continue
		case cos.TokKeyword:
			kw := string(tok.Data)
			// Handle inline image data (BI ... ID <binary> EI) safely without losing sync.
			if kw == "BI" {
				if !skipInlineImage(lex, orig) {
					// Bail safely on malformed inline image: return original untouched.
					return orig, make([]bool, len(blocks)), 0
				}
				ops = ops[:0]
				continue
			}

			switch kw {
			case "q":
				stack = append(stack, st)
			case "Q":
				if len(stack) > 0 {
					st = stack[len(stack)-1]
					stack = stack[:len(stack)-1]
				}
			case "cm":
				if len(ops) >= 6 {
					a, ok0 := numAt(len(ops) - 6)
					b, ok1 := numAt(len(ops) - 5)
					c, ok2 := numAt(len(ops) - 4)
					d, ok3 := numAt(len(ops) - 3)
					e, ok4 := numAt(len(ops) - 2)
					f, ok5 := numAt(len(ops) - 1)
					if ok0 && ok1 && ok2 && ok3 && ok4 && ok5 {
						st.ctm = geom.Matrix{a, b, c, d, e, f}.Mul(st.ctm)
					}
				}
			case "BT":
				inText = true
				tm = geom.Identity
				tlm = geom.Identity
			case "ET":
				inText = false
			case "TL":
				if v, ok := numAt(len(ops) - 1); ok {
					st.tl = v
				}
			case "Td":
				if len(ops) >= 2 {
					tx, ok0 := numAt(len(ops) - 2)
					ty, ok1 := numAt(len(ops) - 1)
					if ok0 && ok1 {
						tlm = geom.Translate(tx, ty).Mul(tlm)
						tm = tlm
					}
				}
			case "TD":
				if len(ops) >= 2 {
					tx, ok0 := numAt(len(ops) - 2)
					ty, ok1 := numAt(len(ops) - 1)
					if ok0 && ok1 {
						st.tl = -ty
						tlm = geom.Translate(tx, ty).Mul(tlm)
						tm = tlm
					}
				}
			case "Tm":
				if len(ops) >= 6 {
					a, ok0 := numAt(len(ops) - 6)
					b, ok1 := numAt(len(ops) - 5)
					c, ok2 := numAt(len(ops) - 4)
					d, ok3 := numAt(len(ops) - 3)
					e, ok4 := numAt(len(ops) - 2)
					f, ok5 := numAt(len(ops) - 1)
					if ok0 && ok1 && ok2 && ok3 && ok4 && ok5 {
						tlm = geom.Matrix{a, b, c, d, e, f}
						tm = tlm
					}
				}
			case "T*":
				tlm = geom.Translate(0, -st.tl).Mul(tlm)
				tm = tlm
			case "Tj", "TJ", "'", "\"":
				if inText {
					if kw == "'" || kw == "\"" {
						tlm = geom.Translate(0, -st.tl).Mul(tlm)
						tm = tlm
					}
					// Transform current text origin into visual top-down coordinates.
					pdfPt := tm.Mul(st.ctm).Apply(geom.Point{X: 0, Y: 0})
					visPt := pageM.Apply(pdfPt)
					if bi := checkPointInBlocks(visPt); bi >= 0 {
						flushKeep(stmtStart)
						if kw == "'" || kw == "\"" {
							out.WriteString(" T* ")
						}
						lastCopied = tokEnd
						erasedBlock[bi] = true
						erasedOps++
					}
				}
			}
			ops = ops[:0]
		}
	}

	if erasedOps == 0 {
		return orig, erasedBlock, 0
	}
	flushKeep(len(orig))
	return out.Bytes(), erasedBlock, erasedOps
}

func skipNested(lex *cos.Lexer, openKind, closeKind cos.TokKind) {
	depth := 1
	for depth > 0 {
		tok, err := lex.Next()
		if err != nil || tok.Kind == cos.TokEOF {
			return
		}
		if tok.Kind == openKind {
			depth++
		} else if tok.Kind == closeKind {
			depth--
		}
	}
}

// skipInlineImage advances past BI ... ID <data> EI safely.
func skipInlineImage(lex *cos.Lexer, b []byte) bool {
	// Advance until keyword ID.
	for {
		tok, err := lex.Next()
		if err != nil || tok.Kind == cos.TokEOF {
			return false
		}
		if tok.Kind == cos.TokKeyword && string(tok.Data) == "ID" {
			break
		}
	}
	pos := lex.Pos()
	if pos < len(b) && (b[pos] == ' ' || b[pos] == '\n' || b[pos] == '\r') {
		pos++
	}
	for i := pos; i+2 < len(b); i++ {
		if (b[i] == ' ' || b[i] == '\n' || b[i] == '\r' || b[i] == '\t') &&
			b[i+1] == 'E' && b[i+2] == 'I' &&
			(i+3 == len(b) || cos.IsSpace(b[i+3]) || cos.IsDelimiter(b[i+3])) {
			lex.SetPos(i + 3)
			return true
		}
	}
	return false
}
