package langtr

import (
	"strings"
	"unicode/utf8"
)

type chunk struct {
	text string
	para bool
}

func splitChunks(text string, max int) []chunk {
	if max <= 0 {
		max = 1800
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	var out []chunk
	for _, para := range strings.Split(text, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		start := true
		for para != "" {
			if runeLen(para) <= max {
				out = append(out, chunk{text: para, para: start})
				break
			}
			cut := cutPoint(para, max)
			piece := strings.TrimSpace(para[:cut])
			if piece == "" {
				cut = runeCut(para, max)
				piece = strings.TrimSpace(para[:cut])
			}
			if piece != "" {
				out = append(out, chunk{text: piece, para: start})
				start = false
			}
			para = strings.TrimSpace(para[cut:])
		}
	}
	return out
}

func joinChunks(parts []chunk, texts []string, to string) string {
	var sb strings.Builder
	cjk := isCJKTarget(to)
	for i, t := range texts {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if sb.Len() > 0 {
			switch {
			case i < len(parts) && parts[i].para:
				sb.WriteString("\n")
			case !cjk:
				sb.WriteString(" ")
			}
		}
		sb.WriteString(t)
	}
	return sb.String()
}

func cutPoint(s string, max int) int {
	end := runeCut(s, max)
	seg := s[:end]
	if i := lastSentenceEnd(seg); i > 0 && i*3 >= end {
		return i
	}
	if i := strings.LastIndexByte(seg, ' '); i > 0 && i*3 >= end {
		return i + 1
	}
	return end
}

func lastSentenceEnd(s string) int {
	best := 0
	for i, r := range s {
		if sentenceEnd(r) {
			best = i + utf8.RuneLen(r)
		}
	}
	return best
}

func runeCut(s string, max int) int {
	n := 0
	for i := range s {
		if n >= max {
			return i
		}
		n++
	}
	return len(s)
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }
