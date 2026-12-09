package ocr

import (
	"image"
	"sort"
	"strings"
	"unicode"
)

type rawWord struct {
	Text   string
	Bounds image.Rectangle
}

type rawLine struct {
	Text  string
	Words []rawWord
}

func buildLines(raw []rawLine) []Line {
	lines := make([]Line, 0, len(raw))
	for _, rl := range raw {
		words := make([]Word, 0, len(rl.Words))
		var box image.Rectangle
		for _, rw := range rl.Words {
			text := strings.TrimSpace(rw.Text)
			if text == "" || rw.Bounds.Empty() {
				continue
			}
			words = append(words, Word{Text: text, Bounds: rw.Bounds})
			if box.Empty() {
				box = rw.Bounds
			} else {
				box = box.Union(rw.Bounds)
			}
		}
		text := strings.TrimSpace(rl.Text)
		if text == "" {
			parts := make([]string, 0, len(words))
			for _, w := range words {
				parts = append(parts, w.Text)
			}
			text = strings.Join(parts, " ")
		}
		if text == "" || box.Empty() {
			continue
		}
		lines = append(lines, Line{Text: text, Confidence: 1, Bounds: box, Words: words})
	}
	sortOCRResult(lines)
	return lines
}

func sortOCRResult(lines []Line) {
	sort.SliceStable(lines, func(i, j int) bool {
		a, b := lines[i].Bounds, lines[j].Bounds
		half := min(a.Dy(), b.Dy()) / 2
		if absInt(a.Min.Y-b.Min.Y) <= half {
			return a.Min.X < b.Min.X
		}
		return a.Min.Y < b.Min.Y
	})
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func textScore(lines []Line) int {
	n := 0
	for _, l := range lines {
		for _, r := range l.Text {
			if !unicode.IsSpace(r) {
				n++
			}
		}
	}
	return n
}

func stickyQualityOK(lines []Line, baseline int) bool {
	total := 0
	clean := 0
	for _, l := range lines {
		for _, r := range l.Text {
			if unicode.IsSpace(r) {
				continue
			}
			total++
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				clean++
			}
		}
	}
	if total < 40 {
		return false
	}
	if baseline > 0 && total < baseline/2 {
		return false
	}

	return clean*10 >= total*7
}
