package bibtex

import (
	"context"
	"regexp"
	"strconv"

	"gotero/internal/translate/native"
)

func init() {
	native.Register(native.Format{
		ID:       "9cb70025-a888-4a29-a210-93ec52da40d4",
		Label:    "BibTeX",
		Target:   "bib",
		Priority: 200,
		DisplayOptions: map[string]any{
			"exportCharset":          "UTF-8",
			"exportNotes":            true,
			"exportFileData":         false,
			"useJournalAbbreviation": false,
		},
		Detect: Detect,
		Import: Import,
		Export: Export,
	})
}

var detectRe = regexp.MustCompile(`^\s*@[a-zA-Z]+[({]`)

func Detect(text string) bool {
	runes := []rune(text)
	inComment := false
	block := ""
	for i, chr := range runes {
		if inComment && chr != '\r' && chr != '\n' {
			continue
		}
		inComment = false
		switch {
		case chr == '%':
			block = ""
			inComment = true
		case (chr == '\n' || chr == '\r' || i == len(runes)-1) && block != "":
			if detectRe.MatchString(block) {
				return true
			}
			block = ""
		case !isSpaceRune(chr):
			block += string(chr)
		}
	}
	return false
}

func Import(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	p := newParser(in.Text)
	p.parse()
	items, atts := native.APIJSONAllWithAttachments(p.items)
	return &native.ImportOutput{Items: items, Attachments: atts}, nil
}

func Export(ctx context.Context, in native.ExportInput) (string, error) {
	return ExportFormat(in)
}

func atoi(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}

func itoa(n int) string {
	return strconv.Itoa(n)
}

func ParseExtraFields(extra string) []Extra {
	return parseExtraFields(extra)
}

func ExtraFieldsToString(extra []Extra) string {
	return extraFieldsToString(extra)
}

func BuildCiteKey(item map[string]any, extra []Extra, citekeys map[string]bool) (string, []Extra) {
	return buildCiteKey(item, extra, citekeys)
}

func StrToDate(value string) (year string, month int, hasMonth bool) {
	parsed := strToDate(value)
	return parsed.year, parsed.month, parsed.ok
}

func StrToISO(value string) string {
	return strToISO(value)
}

func OptionBool(options map[string]any, name string) bool {
	return optionBool(options, name)
}

func TidyAccents(s string) string {
	return tidyAccents(s)
}
