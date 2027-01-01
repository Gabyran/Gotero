package biblatex

import (
	"regexp"
	"slices"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

func TestExportWritesTheFieldsChosenForEachType(t *testing.T) {
	item := translate.Item{
		"itemType": "conferencePaper", "title": "Deep Residual Learning", "citationKey": "he2016",
		"creators":         []any{map[string]any{"creatorType": "author", "firstName": "Kaiming", "lastName": "He"}},
		"proceedingsTitle": "Computer Vision", "conferenceName": "CVPR", "date": "2016-06-27", "pages": "770-778",
		"eventPlace": "Las Vegas", "place": "New York", "publisher": "IEEE", "DOI": "10.1109/x", "language": "en",
	}
	out := export(native.ExportInput{Items: []translate.Item{item}, Options: map[string]any{"omitFields": `{"conferencePaper":["address","pages"]}`}})
	var names []string
	for _, match := range regexp.MustCompile(`(?m)^\t([a-z]+) = `).FindAllStringSubmatch(out, -1) {
		names = append(names, match[1])
	}
	slices.Sort(names)
	if want := []string{"author", "booktitle", "date", "eventtitle", "location", "pages", "title", "venue"}; !slices.Equal(names, want) {
		t.Errorf("fields = %v, want %v\n%s", names, want, out)
	}
	if !regexp.MustCompile(`venue = \{Las Vegas\}`).MatchString(out) || !regexp.MustCompile(`location = \{New York\}`).MatchString(out) {
		t.Errorf("places are mixed up:\n%s", out)
	}
}

func TestExportAlwaysNamesTheBooksAuthor(t *testing.T) {
	item := translate.Item{
		"itemType": "bookSection", "title": "Paths", "citationKey": "lin2009", "bookTitle": "Graphs", "date": "2009", "publisher": "Springer",
		"creators": []any{
			map[string]any{"creatorType": "author", "firstName": "Mei", "lastName": "Lin"},
			map[string]any{"creatorType": "bookAuthor", "firstName": "Jane", "lastName": "Doe"},
		},
	}
	out := export(native.ExportInput{Items: []translate.Item{item}, Options: map[string]any{"omitFields": `{"bookSection":[]}`}})
	if !regexp.MustCompile(`bookauthor = \{Doe, Jane\}`).MatchString(out) {
		t.Errorf("the book lost its author:\n%s", out)
	}
}
