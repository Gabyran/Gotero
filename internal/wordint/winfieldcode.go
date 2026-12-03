package wordint

import (
	"strconv"
	"strings"
)

const (
	winFieldPrefix        = " ADDIN ZOTERO_"
	winFieldLegacyPrefix  = " CSL_"
	winFieldPlaceholder   = "{Citation}"
	winBookmarkPrefix     = "ZOTERO_"
	winBookmarkLegacyCode = "CSL_"
	winBookmarkRefBase    = "ZOTERO_BREF"
	winUndoRecordName     = "Gotero Command"

	winFieldQuoteType  = 35
	winCollapseStart   = 1
	winCollapseEnd     = 0
	winCharacterUnit   = 1
	winGoToField       = 7
	winStyleParagraph  = 1
	winNoProtection    = -1
	winMainTextStory   = 1
	winFootnoteStory   = 2
	winEndnoteStory    = 3
	winRevisionsFinal  = 0
	winTabAlignLeft    = 0
	winTabLeaderSpaces = 0
	winNoteStyleEnum   = -266
	winNoteStyleName   = "Bibliography"
	winFootnoteStyEnum = -30
	winFootnoteStyName = "Footnote Text"
	winEndnoteStyEnum  = -44
	winEndnoteStyName  = "Endnote Text"
	winVersionUndoRec  = 14
	winVersionRevisns  = 15
)

var (
	winFieldPrefixes    = []string{winFieldPrefix, winFieldLegacyPrefix}
	winBookmarkPrefixes = []string{winBookmarkPrefix, winBookmarkLegacyCode}
	winExportMarkers    = []string{"ZOTERO_TRANSFER_DOCUMENT", "ZOTERO_EXPORTED_DOCUMENT"}
	winImportDocPrefix  = "DOCUMENT_PREFERENCES "
	winImportItemPrefix = "ITEM CSL_CITATION "
	winImportBiblPrefix = "BIBL "
	winImportLinkURL    = "https://www.zotero.org/"
	winLinkPlaceholder  = 6
)

func winTrimCodeSuffix(code string) string {
	return strings.TrimSuffix(code, " ")
}

func winStripFieldCode(raw string) (string, bool) {
	for _, prefix := range winFieldPrefixes {
		if i := strings.Index(raw, prefix); i >= 0 {
			return winTrimCodeSuffix(raw[i+len(prefix):]), true
		}
	}
	return "", false
}

func winFormatFieldCode(code string) string {
	return winFieldPrefix + code + " "
}

func winStripBookmarkCode(raw string) (string, bool) {
	for _, prefix := range winBookmarkPrefixes {
		if i := strings.Index(raw, prefix); i >= 0 {
			return winTrimCodeSuffix(raw[i+len(prefix):]), true
		}
	}
	return "", false
}

func winFormatBookmarkCode(code string) string {
	return winBookmarkPrefix + code
}

func winIsBookmarkName(name string) bool {
	return strings.HasPrefix(name, winBookmarkPrefix) || strings.HasPrefix(name, winBookmarkLegacyCode)
}

func winNoteTypeFromStory(story int32) int {
	switch story {
	case winFootnoteStory:
		return NoteFootnote
	case winEndnoteStory:
		return NoteEndnote
	}
	return NoteNone
}

func winCompareFieldPos(aText, aNote, bText, bNote int32) int {
	if aText < bText {
		return -1
	}
	if bText < aText {
		return 1
	}
	if aNote < bNote {
		return -1
	}
	if bNote < aNote {
		return 1
	}
	return 0
}

func winFieldsAdjacent(aEnd, bStart int32) bool {
	return aEnd == bStart
}

func winStoryNoteTypes() []int {
	return []int{NoteNone, NoteFootnote, NoteEndnote}
}

func winStoryIndexForNote(noteType int) int {
	if noteType == NoteFootnote {
		return winFootnoteStory
	}
	if noteType == NoteEndnote {
		return winEndnoteStory
	}
	return winMainTextStory
}

func winDocNameMatches(a, b string) bool {
	left := winDocNameKey(a)
	right := winDocNameKey(b)
	if left == "" || right == "" {
		return false
	}
	if left == right {
		return true
	}
	return winDocBaseName(left) == winDocBaseName(right)
}

func winDocNameKey(name string) string {
	out := strings.TrimSpace(name)
	out = strings.ReplaceAll(out, "/", "\\")
	return strings.ToLower(out)
}

func winDocBaseName(name string) string {
	if i := strings.LastIndex(name, "\\"); i >= 0 {
		return name[i+1:]
	}
	return name
}

func winPlaceholderMatch(address string, placeholders []string) bool {
	addr := strings.TrimSpace(address)
	if addr == "" {
		return false
	}
	for _, id := range placeholders {
		if id == "" {
			continue
		}
		if strings.HasSuffix(addr, id) {
			return true
		}
	}
	return false
}

func winParseVersion(s string) int32 {
	head := strings.TrimSpace(s)
	if i := strings.IndexAny(head, "."); i >= 0 {
		head = head[:i]
	}
	n, err := strconv.Atoi(head)
	if err != nil {
		return 0
	}
	return int32(n)
}
