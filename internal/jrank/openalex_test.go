package jrank

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newFreeClient(ts *httptest.Server) *FreeClient {
	c := NewFreeClient()
	c.endpoint = ts.URL
	c.interval = 0
	return c
}

func TestFreeLookupByISSN(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("filter"); got != "issn:0028-0836" {
			t.Errorf("filter = %q", got)
		}
		if r.URL.Query().Get("select") == "" {
			t.Error("select should be set")
		}
		w.Write(readSample(t, "openalex_issn.json"))
	}))
	defer ts.Close()
	f, found, err := newFreeClient(ts).Lookup(context.Background(), "Nature", "0028-0836")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if f.H != 1861 || f.Cited != 24.19 || f.ISSN != "0028-0836" {
		t.Fatalf("free = %+v", f)
	}
}

func TestFreeLookupByNameSearchesDisplayName(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("filter")
		if !strings.Contains(q, "display_name.search:") || !strings.Contains(q, "type:journal") {
			t.Errorf("filter = %q", q)
		}
		w.Write(readSample(t, "openalex_search.json"))
	}))
	defer ts.Close()
	f, found, err := newFreeClient(ts).Lookup(context.Background(), "Revista de Filología Española", "")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if f.Cited != 0.26 || f.H != 22 || !f.DOAJ || !f.Scielo {
		t.Fatalf("free = %+v", f)
	}
	if got := FreeShort(f); got != "被引 0.26 · DOAJ · SciELO" {
		t.Fatalf("short = %s", got)
	}
}

func TestFreeLookupRejectsOtherJournals(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(readSample(t, "openalex_search.json"))
	}))
	defer ts.Close()
	if _, found, err := newFreeClient(ts).Lookup(context.Background(), "Nature", ""); err != nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestFreeLookupEmpty(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(readSample(t, "openalex_empty.json"))
	}))
	defer ts.Close()
	if _, found, err := newFreeClient(ts).Lookup(context.Background(), "Some Journal", ""); err != nil || found {
		t.Fatalf("found=%v err=%v", found, err)
	}
}

func TestFreeLookupHTTPError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer ts.Close()
	if _, _, err := newFreeClient(ts).Lookup(context.Background(), "Nature", ""); err == nil {
		t.Fatal("expected an error")
	}
}

func TestFreeRequestsAreSpaced(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(readSample(t, "openalex_empty.json"))
	}))
	defer ts.Close()
	c := newFreeClient(ts)
	c.interval = 30 * time.Millisecond
	start := time.Now()
	for i := 0; i < 3; i++ {
		if _, _, err := c.Lookup(context.Background(), "X", ""); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 60*time.Millisecond {
		t.Fatalf("three requests took only %v", d)
	}
}

func TestFreeBadgesNeverCallThemselvesImpactFactor(t *testing.T) {
	for _, b := range FreeBadges(Free{Cited: 2.5, H: 10, DOAJ: true}) {
		if strings.Contains(b.Text, "影响因子") || strings.Contains(b.Text, "IF") {
			t.Fatalf("misleading label: %s", b.Text)
		}
		if b.Src != FreeSourceName {
			t.Fatalf("%s should carry its source", b.Text)
		}
	}
}
