package marc

import "regexp"

var (
	trailingCommaRe     = regexp.MustCompile(`,\s*$`)
	trimSubfieldDRe     = regexp.MustCompile(`\x1Fd.+`)
	colonRestRe         = regexp.MustCompile(`:.+`)
	publisherRe         = regexp.MustCompile(`:\s*(.+),\s*\d{4}`)
	yearRe              = regexp.MustCompile(`,\s*(\d{4})`)
	dotRestRe           = regexp.MustCompile(`\..*`)
	editedByRe          = regexp.MustCompile(`Edited by\s+(.+)\.?`)
	editorsSplitRe      = regexp.MustCompile(`\s+and\s+|\s*,\s*|\s*;\s*`)
	pageMarkerRe        = regexp.MustCompile(`[ps]\.\s*(\d+(-\d+)?)`)
	pageRangeRe         = regexp.MustCompile(`(\d+-\d+)`)
	journalRangeRe      = regexp.MustCompile(`(\d\d+-\d+)`)
	bracesRe            = regexp.MustCompile(`[{}]`)
	trailingPunctRe     = regexp.MustCompile(`[.,\s]+$`)
	locatorDateRe       = regexp.MustCompile(`((Jan(uary)?|Feb(ruary)?|Mar(ch)?|Apr(il)?|May|Jun(e)?|Jul(y)?|Aug(ust)?|Sep(tember)?|Oct(ober)?|Nov(ember)?|Dec(ember)?)\.?\s*)?\d{4}`)
	volumeRe            = regexp.MustCompile(`(?i)(?:vol\.|bd\.)\s*(\d+)`)
	issueRe             = regexp.MustCompile(`(?i)(?:vol\.|bd\.)\s*\d+\s*,\s*(?:no\.|nr\.)\s*(\d[\d/]*)`)
	volumeColonRe       = regexp.MustCompile(`(\d+):\d+`)
	issueColonRe        = regexp.MustCompile(`\d+:(\d+)`)
	nonWordAfterCommaRe = regexp.MustCompile(`,\W+`)
	commaSpaceRe        = regexp.MustCompile(`,\s`)
	nonAlphaRe          = regexp.MustCompile(`[^a-zA-Z]+`)
)
