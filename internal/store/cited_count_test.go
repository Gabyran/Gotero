package store

import (
	"path/filepath"
	"testing"
)

func TestCitedCountRoundTrip(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "g.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SaveCitedCount(CitedCountRow{Key: "doi:10.1/a", Data: `{"c":3}`, Fetched: 7}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCitedCount(CitedCountRow{Key: "doi:10.1/a", Data: `{"c":9}`, Fetched: 11}); err != nil {
		t.Fatal(err)
	}
	rows, err := s.LoadCitedCounts()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Data != `{"c":9}` || rows[0].Fetched != 11 {
		t.Fatalf("rows = %+v", rows)
	}
}
