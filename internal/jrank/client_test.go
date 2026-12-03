package jrank

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const testSecret = "test-secret-not-real"

const okBody = `{"code":200,"msg":"SUCCESS","data":{"customRank":{"rankInfo":[{"uuid":"u1","abbName":"校内","oneRankText":"顶刊","twoRankText":"A"}],"rank":["u1&&&2","zz&&&1"]},"officialRank":{"all":{"sci":"Q1","sciif":"48.5","sciUp":"综合性期刊1区","sciUpTop":"综合性期刊TOP","swufe":"A+"},"select":{"sci":"Q1"}}}}`

const missBody = `{"code":200,"msg":"SUCCESS","data":{"customRank":{"rankInfo":[],"rank":[]},"officialRank":{"all":{},"select":{}}}}`

func newTestClient(ts *httptest.Server) *Client {
	c := NewClient()
	c.endpoint = ts.URL
	c.interval = 0
	return c
}

func TestLookupParsesRank(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("secretKey") != testSecret || r.URL.Query().Get("publicationName") != "Nature" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		w.Write([]byte(okBody))
	}))
	defer ts.Close()
	r, found, err := newTestClient(ts).Lookup(context.Background(), testSecret, "Nature")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if r.Official["sciif"] != "48.5" {
		t.Fatalf("official = %v", r.Official)
	}
	if len(r.Custom) != 1 || r.Custom[0].Name != "校内" || r.Custom[0].Level != "A" {
		t.Fatalf("custom = %v", r.Custom)
	}
	if len(r.Selected) != 1 || r.Selected[0] != "sci" {
		t.Fatalf("selected = %v", r.Selected)
	}
}

func TestLookupBadKey(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"code":40002,"msg":"Key错误","data":null}`))
	}))
	defer ts.Close()
	_, _, err := newTestClient(ts).Lookup(context.Background(), testSecret, "Nature")
	if !errors.Is(err, ErrBadKey) {
		t.Fatalf("err = %v", err)
	}
}

func TestLookupTriesVariants(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("publicationName")
		mu.Lock()
		seen = append(seen, name)
		mu.Unlock()
		if name == "Lancet" {
			w.Write([]byte(okBody))
			return
		}
		w.Write([]byte(missBody))
	}))
	defer ts.Close()
	_, found, err := newTestClient(ts).Lookup(context.Background(), testSecret, "The  Lancet.")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if strings.Join(seen, "|") != "The Lancet|Lancet" {
		t.Fatalf("seen = %v", seen)
	}
}

func TestCandidates(t *testing.T) {
	got := candidates("Science & Education")
	if len(got) != 2 || got[1] != "Science and Education" {
		t.Fatalf("got %v", got)
	}
	got = candidates("Science and Education")
	if len(got) != 2 || got[1] != "Science & Education" {
		t.Fatalf("got %v", got)
	}
	if candidates("  ") != nil {
		t.Fatal("empty name should have no candidates")
	}
	got = candidates("Nature: International Weekly Journal of Science")
	if len(got) != 2 || got[1] != "Nature" {
		t.Fatalf("subtitle variant = %v", got)
	}
}

func TestErrorsNeverContainSecret(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := ts.URL
	ts.Close()
	c := NewClient()
	c.endpoint = url
	c.interval = 0
	_, _, err := c.Lookup(context.Background(), testSecret, "Nature")
	if err == nil {
		t.Fatal("expected a connection error")
	}
	if strings.Contains(err.Error(), testSecret) {
		t.Fatalf("secret leaked: %v", err)
	}
}

func TestUnknownCodeIsError(t *testing.T) {
	if _, err := parse([]byte(`{"code":50000,"msg":"busy","data":null}`)); err == nil || errors.Is(err, ErrBadKey) {
		t.Fatalf("err = %v", err)
	}
}

func TestRequestsAreSpaced(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(missBody))
	}))
	defer ts.Close()
	c := newTestClient(ts)
	c.interval = 40 * time.Millisecond
	start := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := c.fetch(context.Background(), testSecret, "X"); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 80*time.Millisecond {
		t.Fatalf("three requests took only %v", d)
	}
}
