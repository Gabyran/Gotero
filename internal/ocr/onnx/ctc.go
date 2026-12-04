package onnx

import (
	"image"
	"os"
	"strings"
	"unicode"

	"gotero/internal/ocr"
)

// loadVocab builds the CTC character table from an explicit dict file or from
// the ONNX model's embedded "character" custom metadata. Index 0 is always the
// CTC blank token "".
func loadVocab(dictPath string, sess *Session) ([]string, error) {
	var raw string
	if dictPath != "" {
		b, err := os.ReadFile(dictPath)
		if err != nil {
			return nil, err
		}
		raw = string(b)
	} else if sess != nil {
		if meta, ok, err := sess.CustomMetadata("character"); err == nil && ok && meta != "" {
			raw = meta
		}
	}
	return parseVocab(raw), nil
}

func parseVocab(raw string) []string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.TrimRight(raw, "\n")
	if raw == "" {
		return []string{""}
	}
	lines := strings.Split(raw, "\n")
	// Index 0 = CTC blank; indices 1..len(lines) = dict entries; trailing " "
	// is standard in PP-OCRv4/v5/v6 models when numClasses == len(lines)+2.
	vocab := make([]string, 0, len(lines)+2)
	vocab = append(vocab, "")
	vocab = append(vocab, lines...)
	vocab = append(vocab, " ")
	return vocab
}

type ctcChar struct {
	text string
	t0   int
	t1   int
}

// decodeCTCLine performs greedy CTC decoding over one [T x C] logit/probability
// matrix and builds an ocr.Line with word bounding boxes mapped into box.
func decodeCTCLine(logits []float32, steps, classes int, vocab []string, box image.Rectangle, validRatio float64) (ocr.Line, bool) {
	if steps <= 0 || classes <= 0 || len(logits) < steps*classes {
		return ocr.Line{}, false
	}
	if validRatio <= 0 || validRatio > 1 {
		validRatio = 1
	}

	var chars []ctcChar
	var confSum float64
	prevIdx := -1
	for t := 0; t < steps; t++ {
		row := logits[t*classes : (t+1)*classes]
		bestIdx := 0
		bestVal := row[0]
		for c := 1; c < classes; c++ {
			if row[c] > bestVal {
				bestVal = row[c]
				bestIdx = c
			}
		}
		if bestIdx == 0 || bestIdx == prevIdx {
			prevIdx = bestIdx
			continue
		}
		prevIdx = bestIdx
		if bestIdx >= len(vocab) {
			continue
		}
		tok := vocab[bestIdx]
		if tok == "" {
			continue
		}
		chars = append(chars, ctcChar{text: tok, t0: t, t1: t + 1})
		confSum += float64(bestVal)
	}
	if len(chars) == 0 {
		return ocr.Line{}, false
	}

	var fullText strings.Builder
	for _, ch := range chars {
		fullText.WriteString(ch.text)
	}
	trimmed := strings.TrimSpace(fullText.String())
	if trimmed == "" {
		return ocr.Line{}, false
	}

	conf := float32(confSum / float64(len(chars)))
	if conf < 0 {
		conf = 0
	}
	if conf > 1 {
		conf = 1
	}

	words := buildWordsFromCTC(chars, steps, validRatio, box)
	return ocr.Line{
		Text:       trimmed,
		Confidence: conf,
		Bounds:     box,
		Words:      words,
	}, true
}

func buildWordsFromCTC(chars []ctcChar, steps int, validRatio float64, box image.Rectangle) []ocr.Word {
	if len(chars) == 0 || steps <= 0 {
		return nil
	}
	validSteps := float64(steps) * validRatio
	if validSteps < 1 {
		validSteps = 1
	}
	wid := float64(box.Dx())
	spanRect := func(tStart, tEnd int) image.Rectangle {
		f0 := float64(tStart) / validSteps
		f1 := float64(tEnd) / validSteps
		if f0 < 0 {
			f0 = 0
		}
		if f1 > 1 {
			f1 = 1
		}
		x0 := box.Min.X + int(f0*wid)
		x1 := box.Min.X + int(f1*wid)
		if x1 <= x0 {
			x1 = x0 + 1
		}
		if x1 > box.Max.X {
			x1 = box.Max.X
		}
		return image.Rect(x0, box.Min.Y, x1, box.Max.Y)
	}

	var out []ocr.Word
	var cur strings.Builder
	curStart, curEnd := -1, -1
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, ocr.Word{
				Text:   cur.String(),
				Bounds: spanRect(curStart, curEnd),
			})
			cur.Reset()
			curStart, curEnd = -1, -1
		}
	}

	for _, ch := range chars {
		r := []rune(ch.text)
		if len(r) == 1 && unicode.IsSpace(r[0]) {
			flush()
			continue
		}
		if len(r) == 1 && isCJKRune(r[0]) {
			flush()
			out = append(out, ocr.Word{
				Text:   ch.text,
				Bounds: spanRect(ch.t0, ch.t1),
			})
			continue
		}
		if curStart < 0 {
			curStart = ch.t0
		}
		curEnd = ch.t1
		cur.WriteString(ch.text)
	}
	flush()
	return out
}

func isCJKRune(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}
