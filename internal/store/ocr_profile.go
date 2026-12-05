package store

import (
	"strings"
	"unicode"
)

// LibraryOCRProfile summarizes the language script distribution and scanned-PDF
// volume of the local Gotero library so OCR settings can recommend the best
// recognition model automatically without reading PDF files from disk.
type LibraryOCRProfile struct {
	TotalItems      int // non-deleted listable items
	PDFCount        int // non-deleted PDF attachments
	ScannedPDFCount int // PDFs in fulltext_doc with pages > 0 and very sparse text
	CJKItems        int // Chinese / Japanese / Korean items
	EnglishItems    int // English / plain ASCII Latin items
	AccentedLatin   int // non-English Latin items (es, fr, de, pt, it, ...)
}

// ChangeGen returns a monotonically increasing mutation counter for cache
// invalidation in UI views.
func (s *Store) ChangeGen() int64 {
	return s.gen.Load()
}

// LibraryOCRProfile inspects local library metadata (item titles, language
// fields, PDF attachments, and indexed fulltext sparsity) to build a fast
// profile for OCR model recommendation.
func (s *Store) LibraryOCRProfile() (LibraryOCRProfile, error) {
	var p LibraryOCRProfile

	r, err := s.Query(`SELECT count(*) AS n FROM items WHERE deleted=0 AND listable=1`)
	if err != nil {
		return p, err
	}
	if r.Next() {
		p.TotalItems = int(r.Int("n"))
	}
	if p.TotalItems == 0 {
		return p, nil
	}

	// Sample up to 2000 most recent listable items for script classification.
	rows, err := s.Query(`SELECT i.title AS title, COALESCE(f.val, '') AS lang
		FROM items i
		LEFT JOIN fields f ON f.item=i.id AND f.name='language'
		WHERE i.deleted=0 AND i.listable=1
		ORDER BY i.id DESC
		LIMIT 2000`)
	if err != nil {
		return p, err
	}
	for rows.Next() {
		switch classifyLibraryItemScript(rows.Str("lang"), rows.Str("title")) {
		case scriptCJK:
			p.CJKItems++
		case scriptAccentedLatin:
			p.AccentedLatin++
		case scriptEnglish:
			p.EnglishItems++
		}
	}

	// Count PDF attachments and likely scanned PDFs (indexed pages with < 30 chars/page).
	pr, err := s.Query(`SELECT
		count(*) AS pdfs,
		COALESCE(SUM(CASE WHEN fd.total_pages > 0 AND fd.indexed_chars < fd.total_pages * 30 THEN 1 ELSE 0 END), 0) AS scanned
		FROM attachments a
		JOIN items i ON i.id=a.item
		LEFT JOIN fulltext_doc fd ON fd.item=a.item
		WHERE i.deleted=0 AND lower(a.content_type)='application/pdf'`)
	if err != nil {
		return p, err
	}
	if pr.Next() {
		p.PDFCount = int(pr.Int("pdfs"))
		p.ScannedPDFCount = int(pr.Int("scanned"))
	}
	return p, nil
}

type itemScript uint8

const (
	scriptUnknown itemScript = iota
	scriptCJK
	scriptEnglish
	scriptAccentedLatin
)

var nonEnglishLatinLangs = map[string]bool{
	"es": true, "fr": true, "de": true, "pt": true, "it": true, "nl": true,
	"pl": true, "tr": true, "sv": true, "da": true, "nb": true, "no": true,
	"fi": true, "cs": true, "ro": true, "hu": true, "vi": true, "ca": true,
	"eu": true, "gl": true, "sk": true, "sl": true, "hr": true, "et": true,
	"lv": true, "lt": true, "is": true,
	"spanish": true, "español": true, "french": true, "français": true,
	"german": true, "deutsch": true, "portuguese": true, "português": true,
	"italian": true, "italiano": true, "dutch": true, "nederlands": true,
	"polish": true, "turkish": true, "swedish": true, "vietnamese": true,
	"西班牙语": true, "法语": true, "德语": true, "葡萄牙语": true, "意大利语": true,
}

var cjkLangNames = map[string]bool{
	"zh": true, "ja": true, "jp": true, "ko": true, "kr": true,
	"chinese": true, "japanese": true, "korean": true,
	"中文": true, "简体中文": true, "繁体中文": true, "汉语": true, "日语": true, "韩语": true,
	"日本語": true, "한국어": true,
}

var englishLangNames = map[string]bool{
	"en": true, "eng": true, "english": true, "英语": true, "英文": true,
}

func classifyLibraryItemScript(langField, title string) itemScript {
	// 1. Prefer explicit language metadata when recognizable.
	if s := classifyLangField(langField); s != scriptUnknown {
		// Even if language says "en", a title containing Han/Kana/Hangul indicates
		// a CJK/bilingual item that needs CJK recognition.
		if s != scriptCJK && containsCJK(title) {
			return scriptCJK
		}
		return s
	}

	// 2. Fall back to title script inspection.
	hasASCII := false
	hasAccented := false
	for _, r := range title {
		if isCJKRune(r) {
			return scriptCJK
		}
		if unicode.Is(unicode.Latin, r) {
			if r > 127 {
				hasAccented = true
			} else {
				hasASCII = true
			}
		}
	}
	if hasAccented {
		return scriptAccentedLatin
	}
	if hasASCII {
		return scriptEnglish
	}
	return scriptUnknown
}

func classifyLangField(raw string) itemScript {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return scriptUnknown
	}
	// Handle compound values like "zh-CN; en-US" or "en, fr".
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '/' || r == '|'
	})
	var best itemScript
	for _, part := range parts {
		tok := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(part, "_", "-")))
		if tok == "" {
			continue
		}
		primary, _, _ := strings.Cut(tok, "-")
		switch {
		case cjkLangNames[tok] || cjkLangNames[primary]:
			return scriptCJK
		case nonEnglishLatinLangs[tok] || nonEnglishLatinLangs[primary]:
			best = scriptAccentedLatin
		case englishLangNames[tok] || englishLangNames[primary]:
			if best == scriptUnknown {
				best = scriptEnglish
			}
		}
	}
	return best
}

func containsCJK(s string) bool {
	for _, r := range s {
		if isCJKRune(r) {
			return true
		}
	}
	return false
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}
