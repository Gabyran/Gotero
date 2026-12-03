package store

import (
	"path/filepath"
	"testing"
)

func TestJournalRankRoundTrip(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "g.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SaveJournalRank(JournalRankRow{Key: "nature", Name: "Nature", Data: `{"o":{}}`, Found: true, Fetched: 7}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveJournalRank(JournalRankRow{Key: "nature", Name: "Nature", Fetched: 9}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.LoadJournalRanks()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Found || rows[0].Fetched != 9 || rows[0].Name != "Nature" {
		t.Fatalf("rows = %+v", rows)
	}
}
