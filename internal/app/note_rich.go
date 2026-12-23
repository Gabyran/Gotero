package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"gotero/internal/note"
)

type calloutLook struct {
	label  string
	accent s.Color
	bg     s.Color
}

func noteCalloutLook(kind string, dark bool) calloutLook {
	switch kind {
	case "tip":
		if dark {
			return calloutLook{label: tr("提示"), accent: s.Hex("#34d399"), bg: s.RGBA(16, 185, 129, 0.14)}
		}
		return calloutLook{label: tr("提示"), accent: s.Hex("#059669"), bg: s.RGBA(16, 185, 129, 0.09)}
	case "important":
		if dark {
			return calloutLook{label: tr("重要"), accent: s.Hex("#a78bfa"), bg: s.RGBA(139, 92, 246, 0.15)}
		}
		return calloutLook{label: tr("重要"), accent: s.Hex("#7c3aed"), bg: s.RGBA(124, 58, 237, 0.08)}
	case "warning":
		if dark {
			return calloutLook{label: tr("警告"), accent: s.Hex("#fbbf24"), bg: s.RGBA(245, 158, 11, 0.15)}
		}
		return calloutLook{label: tr("警告"), accent: s.Hex("#d97706"), bg: s.RGBA(245, 158, 11, 0.10)}
	case "caution":
		if dark {
			return calloutLook{label: tr("注意"), accent: s.Hex("#f87171"), bg: s.RGBA(239, 68, 68, 0.15)}
		}
		return calloutLook{label: tr("注意"), accent: s.Hex("#dc2626"), bg: s.RGBA(220, 38, 38, 0.09)}
	default:
		if dark {
			return calloutLook{label: tr("笔记"), accent: s.Hex("#60a5fa"), bg: s.RGBA(59, 130, 246, 0.15)}
		}
		return calloutLook{label: tr("笔记"), accent: s.Hex("#2563eb"), bg: s.RGBA(37, 99, 235, 0.08)}
	}
}

func noteCalloutParagraphs(e *noteEditor) []string {
	if e == nil || e.doc == nil {
		return nil
	}
	var out []string
	for _, para := range ui.Untrack(e.doc.Text).Paragraphs() {
		out = append(out, note.CalloutOf(para.Style))
	}
	return out
}

func paintNoteCalloutCards(p *ui.Painter, r ui.Rect, boxes []richtext.ParagraphBox, callouts []string, dark bool) {
	walkNoteCalloutGroups(r, boxes, callouts, dark, func(card ui.Rect, look calloutLook, isGroupStart bool) {
		p.Fill(card, look.bg, 6)
	})
}

func paintNoteCalloutAccents(p *ui.Painter, r ui.Rect, boxes []richtext.ParagraphBox, callouts []string, dark bool) {
	walkNoteCalloutGroups(r, boxes, callouts, dark, func(card ui.Rect, look calloutLook, isGroupStart bool) {
		p.Fill(ui.Rect{X: card.X, Y: card.Y, W: 3.5, H: card.H}, look.accent, 2)
		if isGroupStart {
			lbl := p.ShapeText(look.label, s.Of(s.FontSize(11), s.FontWeight(600)), 0)
			p.Text(lbl, card.X+12, card.Y+6, look.accent)
		}
	})
}

func walkNoteCalloutGroups(r ui.Rect, boxes []richtext.ParagraphBox, callouts []string, dark bool, fn func(card ui.Rect, look calloutLook, isGroupStart bool)) {
	if len(boxes) == 0 || len(callouts) == 0 {
		return
	}
	i := 0
	for i < len(boxes) {
		idx := boxes[i].Index
		if idx < 0 || idx >= len(callouts) || callouts[idx] == "" {
			i++
			continue
		}
		kind := callouts[idx]
		j := i + 1
		for j < len(boxes) {
			nidx := boxes[j].Index
			if nidx < 0 || nidx >= len(callouts) || callouts[nidx] != kind || nidx != boxes[j-1].Index+1 {
				break
			}
			j++
		}
		first := boxes[i]
		last := boxes[j-1]
		isGroupStart := first.Index == 0 || callouts[first.Index-1] != kind
		topPad := float32(8)
		if isGroupStart {
			topPad = 24
		}
		card := ui.Rect{
			X: r.X,
			Y: r.Y + first.Top - topPad,
			W: r.W,
			H: (last.Top + last.Height) - first.Top + topPad + 10,
		}
		fn(card, noteCalloutLook(kind, dark), isGroupStart)
		i = j
	}
}

func (e *noteEditor) convertTypedBlocks() bool {
	if e == nil || e.doc == nil || e.note == nil || e.note.ReadOnly || e.viewOnly {
		return false
	}
	txt := ui.Untrack(e.doc.Text)
	spans := collectParaSpans(txt)
	if len(spans) == 0 {
		return false
	}

	hrIdx := -1
	calloutIdx := -1
	calloutKind := ""
	calloutRest := ""

	for i, ps := range spans {
		if ps.para.Style.CodeBlock || ps.para.Style.Row != richtext.NoRow {
			continue
		}
		if hrIdx < 0 && ps.plain && i+1 < len(spans) {
			trimmed := strings.TrimSpace(ps.text)
			if trimmed == "---" || trimmed == "***" || trimmed == "___" {
				hrIdx = i
			}
		}
		if calloutIdx < 0 && note.CalloutOf(ps.para.Style) == "" {
			src := ps.text
			if ps.para.Style.Quote {
				if kind, rest, ok := note.ParseCalloutMarker(src); ok {
					calloutIdx = i
					calloutKind = kind
					calloutRest = rest
				}
			} else if after, ok := strings.CutPrefix(strings.TrimLeft(src, " \t"), ">"); ok {
				if kind, rest, ok := note.ParseCalloutMarker(after); ok {
					calloutIdx = i
					calloutKind = kind
					calloutRest = rest
				}
			}
		}
	}

	if hrIdx < 0 && calloutIdx < 0 {
		return false
	}

	e.doc.BreakUndoCoalescing()
	e.doc.Edit(func(ed *richtext.Edit) {
		_, caret := ed.Selection()
		if calloutIdx >= 0 {
			curSpans := collectParaSpans(ed.Text())
			if calloutIdx < len(curSpans) {
				ps := curSpans[calloutIdx]
				oldLen := ps.end - ps.start
				ed.ReplaceString(ps.start, ps.end, calloutRest, richtext.Attributes{})
				newLen := len([]rune(calloutRest))
				ed.FormatParagraphs(ps.start, ps.start, func(st *richtext.ParagraphStyle) {
					*st = note.WithCallout(*st, calloutKind)
				})
				if caret >= ps.end {
					caret += newLen - oldLen
				} else if caret > ps.start {
					caret = ps.start + newLen
				}
			}
		}
		if hrIdx >= 0 {
			curSpans := collectParaSpans(ed.Text())
			if hrIdx < len(curSpans) {
				ps := curSpans[hrIdx]
				oldLen := ps.end - ps.start
				att := note.NewHRAttachment()
				e.dressHRAttachment(att)
				ed.ReplaceString(ps.start, ps.end, string(richtext.ObjectReplacement), richtext.Attributes{Attachment: att})
				baseSt := ps.para.Style
				ed.FormatParagraphs(ps.start, ps.start, func(st *richtext.ParagraphStyle) {
					*st = note.HRStyle(baseSt)
				})
				if caret >= ps.end {
					caret += 1 - oldLen
				} else if caret > ps.start {
					caret = ps.start + 1
				}
			}
		}
		maxPos := ed.Text().Len()
		if caret < 0 {
			caret = 0
		}
		if caret > maxPos {
			caret = maxPos
		}
		ed.Select(caret, caret)
	})
	return true
}

func (e *noteEditor) dressHRAttachment(at *richtext.Attachment) {
	at.Width = e.cardCitationWidth()
	at.Height = 14
	at.Draw = func(p *ui.Painter, r ui.Rect) {
		col := e.atomColor
		if !col.IsSet() {
			col = s.Hex("#999999")
		}
		p.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2, W: r.W, H: 1}, col.Alpha(0.28), 0)
	}
}
