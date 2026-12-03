package langtr

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

func Clean(text string) string {
	s := strings.ReplaceAll(text, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.ReplaceAll(s, "\u00ad", "")
	s = strings.ReplaceAll(s, "\u200b", "")
	s = strings.ReplaceAll(s, "\ufeff", "")
	var sb strings.Builder
	prev := ""
	sep := ""
	blank := false
	for _, raw := range strings.Split(s, "\n") {
		ln := strings.TrimSpace(raw)
		if ln == "" {
			if prev != "" {
				blank = true
			}
			continue
		}
		if prev == "" {
			prev = ln
			continue
		}
		if !blank {
			if j, ok := mergeLine(prev, ln); ok {
				prev = j
				continue
			}
		}
		writeBlock(&sb, prev, sep)
		prev = ln
		if blank {
			sep = "\n\n"
		} else {
			sep = "\n"
		}
		blank = false
	}
	if prev != "" {
		writeBlock(&sb, prev, sep)
	}
	return sb.String()
}

func writeBlock(sb *strings.Builder, text, sep string) {
	if sb.Len() > 0 {
		sb.WriteString(sep)
	}
	sb.WriteString(text)
}

func mergeLine(prev, next string) (string, bool) {
	if prev == "" || next == "" {
		return prev, false
	}
	last, size := utf8.DecodeLastRuneInString(prev)
	first, _ := utf8.DecodeRuneInString(next)
	switch last {
	case '-', '\u2010', '\u2011':
		before := strings.TrimRight(prev[:len(prev)-size], " \t")
		if before == "" {
			return prev, false
		}
		if unicode.IsLetter(first) || unicode.IsDigit(first) {
			return before + next, true
		}
		return prev, false
	}
	if sentenceEnd(last) {
		return prev, false
	}
	if isCJKRune(last) || isCJKRune(first) {
		return prev + next, true
	}
	if unicode.IsLetter(last) || unicode.IsDigit(last) || closesWord(last) {
		return prev + " " + next, true
	}
	if opensWord(last) {
		return prev + next, true
	}
	return prev, false
}

func sentenceEnd(r rune) bool {
	switch r {
	case '.', '!', '?', '\u2026', '\u3002', '\uff01', '\uff1f', '\uff1b', ';', '\u201d', '\u00bb', '\u300d':
		return true
	}
	return false
}

func closesWord(r rune) bool {
	switch r {
	case ',', '\u3001', '\uff0c', ':', '\uff1a', ')', '\uff09', ']', '}', '\u2019', '\u201d', '\u00bb':
		return true
	}
	return false
}

func opensWord(r rune) bool {
	switch r {
	case '(', '\uff08', '[', '\u00ab', '\u201c', '\u300c', '\u300a':
		return true
	}
	return false
}

func isCJKRune(r rune) bool {
	switch {
	case r >= 0x4e00 && r <= 0x9fff:
		return true
	case r >= 0x3400 && r <= 0x4dbf:
		return true
	case r >= 0x3040 && r <= 0x30ff:
		return true
	case r >= 0xac00 && r <= 0xd7af:
		return true
	case r >= 0xf900 && r <= 0xfaff:
		return true
	}
	return false
}
