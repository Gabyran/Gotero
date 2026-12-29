package bibtex

import "strings"

var unknownFieldLabels = map[string]string{
	"eventdate":     "event-date",
	"origdate":      "original-date",
	"origtitle":     "original-title",
	"origpublisher": "original-publisher",
	"origlocation":  "original-publisher-place",
}

var bookkeepingFields = map[string]bool{
	"acmid": true, "added-at": true, "archiveprefix": true, "bibsource": true, "biburl": true,
	"collaborator": true, "crossref": true, "date-added": true, "date-modified": true, "entryset": true,
	"eprintclass": true, "execute": true, "groups": true, "hyphenation": true, "ids": true,
	"interhash": true, "internal-note": true, "intrahash": true, "issue_date": true, "langid": true,
	"langidopts": true, "numpages": true, "options": true, "owner": true, "posted-at": true,
	"presort": true, "primaryclass": true, "printed": true, "priority": true, "qualityassured": true,
	"ranking": true, "readstatus": true, "related": true, "relatedtype": true, "relevance": true,
	"sortkey": true, "sortname": true, "sorttitle": true, "sortyear": true, "timestamp": true,
	"xdata": true, "xref": true,
}

var bookkeepingPrefixes = []string{"__", "bdsk-", "citeulike-", "mendeley-", "opt", "zotero-"}

func (it *convItem) keepUnknown(field, value string) {
	value = strings.Join(strings.Fields(value), " ")
	if field == "" || value == "" || bookkeepingFields[field] {
		return
	}
	for _, prefix := range bookkeepingPrefixes {
		if strings.HasPrefix(field, prefix) {
			return
		}
	}
	if field == "venue" {
		it.venue = value
		return
	}
	label := unknownFieldLabels[field]
	if label == "" {
		label = field
	}
	it.extra = append(it.extra, Extra{Field: label, Value: value})
}
