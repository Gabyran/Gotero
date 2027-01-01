package bibtex

import (
	"regexp"
	"slices"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

var writtenField = regexp.MustCompile(`(?m)^\t([a-z]+) = `)

func writtenFields(t *testing.T, item translate.Item, options map[string]any) []string {
	t.Helper()
	out, err := ExportFormat(native.ExportInput{Items: []translate.Item{item}, Options: options})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, match := range writtenField.FindAllStringSubmatch(out, -1) {
		names = append(names, match[1])
	}
	slices.Sort(names)
	return names
}

func TestExportWritesTheFieldsChosenForEachType(t *testing.T) {
	const chosen = `{"journalArticle":["volume","number","pages"],"conferencePaper":["address","pages"]}`
	people := []any{
		map[string]any{"creatorType": "author", "firstName": "Kaiming", "lastName": "He"},
		map[string]any{"creatorType": "editor", "firstName": "Given", "lastName": "Family"},
	}
	conference := translate.Item{
		"itemType": "conferencePaper", "title": "Deep Residual Learning", "creators": people, "citationKey": "he2016",
		"proceedingsTitle": "Computer Vision", "date": "2016-06-27", "pages": "770-778", "volume": "4", "series": "Vision",
		"eventPlace": "Las Vegas", "place": "New York", "publisher": "IEEE", "DOI": "10.1109/x", "shortTitle": "Residual", "extra": "a remark",
	}
	journal := translate.Item{
		"itemType": "journalArticle", "title": "Deep learning", "creators": people, "citationKey": "lecun2015",
		"publicationTitle": "Nature", "date": "2015-05-28", "volume": "521", "issue": "7553", "pages": "436-444",
		"ISSN": "1476-4687", "url": "https://example.org/a", "accessDate": "2020-01-01", "section": "Review",
	}
	options := map[string]any{"omitFields": chosen}
	if got, want := writtenFields(t, conference, options), []string{"address", "author", "booktitle", "pages", "title", "year"}; !slices.Equal(got, want) {
		t.Errorf("conference fields = %v, want %v", got, want)
	}
	if got, want := writtenFields(t, journal, options), []string{"author", "journal", "number", "pages", "title", "volume", "year"}; !slices.Equal(got, want) {
		t.Errorf("journal fields = %v, want %v", got, want)
	}
}

func TestExportKeepsFilesAndNotesWithAChoicePerType(t *testing.T) {
	item := translate.Item{
		"itemType": "journalArticle", "title": "T", "citationKey": "t",
		"notes":       []any{map[string]any{"note": "a note"}},
		"attachments": []any{map[string]any{"title": "PDF", "localPath": "/tmp/a.pdf", "mimeType": "application/pdf"}},
	}
	got := writtenFields(t, item, map[string]any{"omitFields": `{"journalArticle":[]}`, "exportNotes": true})
	if want := []string{"annote", "file", "title"}; !slices.Equal(got, want) {
		t.Errorf("fields = %v, want %v", got, want)
	}
}

func TestExportAddressPrefersWhereTheConferenceWasHeld(t *testing.T) {
	item := translate.Item{"itemType": "conferencePaper", "title": "T", "citationKey": "t", "eventPlace": "Las Vegas", "place": "New York"}
	out, err := ExportFormat(native.ExportInput{Items: []translate.Item{item}})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`address = \{Las Vegas\}`).MatchString(out) || regexp.MustCompile("New York").MatchString(out) {
		t.Errorf("address is not where the conference was held:\n%s", out)
	}
}

func TestExportAddressSkipsABlankConferencePlace(t *testing.T) {
	item := translate.Item{"itemType": "conferencePaper", "title": "T", "citationKey": "t", "eventPlace": "  ", "place": "New York"}
	out, err := ExportFormat(native.ExportInput{Items: []translate.Item{item}})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`address = \{New York\}`).MatchString(out) {
		t.Errorf("a blank conference place hid the publisher's place:\n%s", out)
	}
}
