package bibtex

import (
	"strings"
	"testing"

	"gotero/internal/connector"
)

const chosenByType = `{"journalArticle":["volume","number","pages"],"conferencePaper":["address","pages"]}`

func conferenceItem() connector.Item {
	it := mkItem("he2016", "conferencePaper", map[string]any{
		"citationKey":      "he2016",
		"title":            "Deep Residual Learning",
		"proceedingsTitle": "Computer Vision and Pattern Recognition",
		"date":             "2016-06-27",
		"volume":           "4",
		"pages":            "770-778",
		"series":           "Vision Series",
		"publisher":        "IEEE",
		"place":            "New York",
		"eventPlace":       "Las Vegas, USA",
		"DOI":              "10.1109/CVPR.2016.90",
		"ISBN":             "978-1-4673-8851-1",
	}, []connector.Creator{
		{CreatorType: "author", FirstName: "Kaiming", LastName: "He"},
		{CreatorType: "editor", FirstName: "Given", LastName: "Family"},
	})
	return it
}

func TestConferenceKeepsOnlyTheFieldsChosenForConferences(t *testing.T) {
	want := `@inproceedings{he2016,
  title = {Deep Residual Learning},
  author = {He, Kaiming},
  booktitle = {Computer Vision and Pattern Recognition},
  year = {2016},
  pages = {770-778},
  address = {Las Vegas, USA},
}
`
	wantEqual(t, renderOne(t, conferenceItem(), Options{Omit: []string{chosenByType}}), want)
}

func TestJournalKeepsOnlyTheFieldsChosenForJournals(t *testing.T) {
	want := `@article{smith2020,
  title = {{DNA} Repair in Cells},
  author = {Smith, John},
  journal = {Journal of Tests},
  year = {2020},
  volume = {12},
  number = {3},
  pages = {1--10},
}
`
	wantEqual(t, renderOne(t, journalItem(), Options{Omit: []string{chosenByType}}), want)
}

func TestTheSameChoiceCoversBibLaTeXNames(t *testing.T) {
	journal := `@article{smith2020,
  title = {{DNA} Repair in Cells},
  author = {Smith, John},
  journaltitle = {Journal of Tests},
  date = {2020-05-01},
  volume = {12},
  number = {3},
  pages = {1--10},
}
`
	wantEqual(t, renderOne(t, journalItem(), Options{BibLaTeX: true, Omit: []string{chosenByType}}), journal)
	conference := `@inproceedings{he2016,
  title = {Deep Residual Learning},
  author = {He, Kaiming},
  booktitle = {Computer Vision and Pattern Recognition},
  date = {2016-06-27},
  pages = {770-778},
  location = {New York},
  venue = {Las Vegas, USA},
}
`
	wantEqual(t, renderOne(t, conferenceItem(), Options{BibLaTeX: true, Omit: []string{chosenByType}}), conference)
}

func TestTypesWithoutAChoiceKeepEverything(t *testing.T) {
	book := mkItem("hastie2009", "book", map[string]any{
		"citationKey": "hastie2009", "title": "Statistical Learning", "publisher": "Springer", "place": "New York",
		"ISBN": "978-0-387-84857-0", "abstractNote": "Summary",
	}, nil)
	got := renderOne(t, book, Options{Omit: []string{chosenByType}})
	for _, want := range []string{"publisher = {Springer}", "address = {New York}", "isbn = {978-0-387-84857-0}", "abstract = {Summary}"} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %q:\n%s", want, got)
		}
	}
}

func TestConferenceAddressPrefersWhereItWasHeld(t *testing.T) {
	if got := renderOne(t, conferenceItem(), Options{}); !strings.Contains(got, "address = {Las Vegas, USA}") || strings.Contains(got, "New York") {
		t.Fatalf("address is not where the conference was held:\n%s", got)
	}
	it := conferenceItem()
	delete(it.Data.Extra, "eventPlace")
	if got := renderOne(t, it, Options{}); !strings.Contains(got, "address = {New York}") {
		t.Fatalf("address did not fall back to the publisher's place:\n%s", got)
	}
}

func TestSeriesAndMonthAreWritten(t *testing.T) {
	got := renderOne(t, conferenceItem(), Options{})
	for _, want := range []string{"\n  series = {Vision Series},\n", "\n  month = jun,\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	latex := renderOne(t, conferenceItem(), Options{BibLaTeX: true})
	if !strings.Contains(latex, "series = {Vision Series}") || strings.Contains(latex, "month") {
		t.Errorf("BibLaTeX keeps the month inside date:\n%s", latex)
	}
	written := renderOne(t, mkItem("b", "book", map[string]any{"title": "T", "date": "June 27, 2016"}, nil), Options{})
	if !strings.Contains(written, "month = jun") {
		t.Errorf("a month written in words was missed:\n%s", written)
	}
	yearOnly := renderOne(t, mkItem("a", "book", map[string]any{"title": "T", "date": "2016"}, nil), Options{})
	if strings.Contains(yearOnly, "month") {
		t.Errorf("a bare year has no month:\n%s", yearOnly)
	}
}
