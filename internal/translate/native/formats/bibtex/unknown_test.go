package bibtex_test

import (
	"context"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

func importedExtra(t *testing.T, keep bool, bib string) string {
	t.Helper()
	res, err := native.NewService(nil).Import(context.Background(), []byte(bib), translate.ImportOptions{Filename: "a.bib", KeepUnknownFields: keep})
	if err != nil {
		t.Fatal(err)
	}
	extra, _ := res.Items[0]["extra"].(string)
	return extra
}

const conferenceBib = `@inproceedings{k,
  title = {Paper}, location = {New York}, venue = {Las Vegas}, eventdate = {2016-06-27},
  articleno = {12}, owner = {me}, timestamp = {2020}, bdsk-url-1 = {x}, archiveprefix = {arXiv}
}`

func TestUnknownFieldsAreKeptInExtraOnRequest(t *testing.T) {
	want := "event-date: 2016-06-27\narticleno: 12\nevent-place: Las Vegas"
	if got := importedExtra(t, true, conferenceBib); got != want {
		t.Errorf("extra %q, want %q", got, want)
	}
	if got := importedExtra(t, false, conferenceBib); got != "event-place: New York" {
		t.Errorf("default extra %q, want the old output", got)
	}
}
