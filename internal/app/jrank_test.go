package app

import (
	"context"
	"sort"
	"testing"
	"time"

	"gotero/internal/jrank"
	"gotero/internal/store"
)

func TestJRankVenue(t *testing.T) {
	fields := map[string]string{"publicationTitle": " Nature ", "proceedingsTitle": "NeurIPS"}
	get := func(n string) string { return fields[n] }
	if got := jrankVenue("journalArticle", get); got != "Nature" {
		t.Fatalf("journal = %q", got)
	}
	if got := jrankVenue("conferencePaper", get); got != "NeurIPS" {
		t.Fatalf("conference = %q", got)
	}
	if got := jrankVenue("book", get); got != "" {
		t.Fatalf("book = %q", got)
	}
}

func TestJRankVenueFieldPicksFilledField(t *testing.T) {
	get := func(n string) string {
		if n == "conferenceName" {
			return "NeurIPS"
		}
		return ""
	}
	if got := jrankVenueField("conferencePaper", get); got != "conferenceName" {
		t.Fatalf("field = %q", got)
	}
	if got := jrankVenueField("book", get); got != "" {
		t.Fatalf("book field = %q", got)
	}
}

type jrankCacheStub struct{ rows []store.JournalRankRow }

func (s jrankCacheStub) LoadJournalRanks() ([]store.JournalRankRow, error) { return s.rows, nil }
func (jrankCacheStub) SaveJournalRank(store.JournalRankRow) error          { return nil }

type jrankLookupStub struct{}

func (jrankLookupStub) Lookup(context.Context, string, string) (jrank.Rank, bool, error) {
	return jrank.Rank{}, false, nil
}
func (jrankLookupStub) Verify(context.Context, string) error { return nil }

func TestJRankSortBestFirstAndEmptyLast(t *testing.T) {
	now := nowUnixForTest()
	rows := []store.JournalRankRow{
		{Key: jrank.Normalize("Low"), Name: "Low", Found: true, Fetched: now, Data: `{"o":{"sciif":"2.1","sci":"Q3"}}`},
		{Key: jrank.Normalize("High"), Name: "High", Found: true, Fetched: now, Data: `{"o":{"sciif":"48.5","sci":"Q1"}}`},
		{Key: jrank.Normalize("Mid"), Name: "Mid", Found: true, Fetched: now, Data: `{"o":{"sciif":"10.7","sci":"Q2"}}`},
	}
	svc := jrank.NewService(jrankCacheStub{rows: rows}, jrankLookupStub{}, nil)
	defer svc.Close()
	svc.SetKey("stub")
	a := &App{jrank: svc, rowExtra: map[int64]store.RowExtra{}}
	list := []store.Row{}
	for i, name := range []string{"Low", "None", "High", "Mid"} {
		id := int64(i + 1)
		list = append(list, store.Row{ID: id, Type: "journalArticle", Title: name})
		a.rowExtra[id] = store.RowExtra{Fields: map[string]string{"publicationTitle": name}}
	}
	a.rowExtra[2] = store.RowExtra{}
	sortByKind := func(rows []store.Row, kind string, desc bool) string {
		got := append([]store.Row(nil), rows...)
		sort.SliceStable(got, func(i, j int) bool {
			va, vb := a.jrankSortValue(got[i], kind), a.jrankSortValue(got[j], kind)
			if (va == "") != (vb == "") {
				return va != ""
			}
			if desc {
				return va > vb
			}
			return va < vb
		})
		out := ""
		for _, r := range got {
			out += r.Title + " "
		}
		return out
	}
	for _, kind := range []string{jrankKindIF, jrankKindRank} {
		if got := sortByKind(list, kind, false); got != "High Mid Low None " {
			t.Fatalf("%s asc = %s", kind, got)
		}
		if got := sortByKind(list, kind, true); got != "Low Mid High None " {
			t.Fatalf("%s desc = %s", kind, got)
		}
	}
}

func nowUnixForTest() int64 { return time.Now().Unix() }
