package nreader

import (
	"strings"
	"unicode/utf8"
)

type SearchOptions struct {
	CaseSensitive bool
	WholeWord     bool
}

func foldSearch(s string, opt SearchOptions) string {
	if opt.CaseSensitive {
		return s
	}
	return strings.ToLower(s)
}

type searchCharType int

const (
	searchSpace searchCharType = iota
	searchAlpha
	searchPunct
	searchHan
	searchKatakana
	searchHiragana
	searchHalfwidthKatakana
	searchThai
)

func isASCIILetter(c int) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func searchRuneType(r rune) searchCharType {
	c := int(r)
	if c < 0x2e80 {
		if c&0xff80 == 0 {
			switch c {
			case 0x20, 0x09, 0x0d, 0x0a:
				return searchSpace
			}
			if isASCIILetter(c) || c >= '0' && c <= '9' || c == '_' {
				return searchAlpha
			}
			return searchPunct
		}
		if c&0xff80 == 0x0e00 {
			return searchThai
		}
		if c == 0xa0 {
			return searchSpace
		}
		return searchAlpha
	}
	switch {
	case c >= 0x3400 && c <= 0x9fff, c >= 0xf900 && c <= 0xfaff:
		return searchHan
	case c >= 0x30a0 && c <= 0x30ff:
		return searchKatakana
	case c >= 0x3040 && c <= 0x309f:
		return searchHiragana
	case c >= 0xff60 && c <= 0xff9f:
		return searchHalfwidthKatakana
	}
	return searchAlpha
}

func entireWordAt(text string, start, end int) bool {
	if start < 0 || end > len(text) || start >= end {
		return false
	}
	first, _ := utf8.DecodeRuneInString(text[start:])
	last, _ := utf8.DecodeLastRuneInString(text[:end])
	if prev, size := utf8.DecodeLastRuneInString(text[:start]); size > 0 && searchRuneType(prev) == searchRuneType(first) {
		return false
	}
	if next, size := utf8.DecodeRuneInString(text[end:]); size > 0 && searchRuneType(next) == searchRuneType(last) {
		return false
	}
	return true
}
