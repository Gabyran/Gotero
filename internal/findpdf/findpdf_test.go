package findpdf

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testPDF = "%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n"

func testOptions(oaURL string) Options {
	return Options{
		OASearchURL:     oaURL,
		Timeout:         5 * time.Second,
		SameDomainDelay: -1,
	}
}

func emptyOAServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "[]")
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writeHTML(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, "<html><head>"+body+"</head><body></body></html>")
}

func TestFindDOIUsesCitationPDFURL(t *testing.T) {
	var pdfHits int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/doi/10.1234/example":
			writeHTML(w, fmt.Sprintf(`<meta name="citation_pdf_url" content="%s/files/paper.pdf">`, srv.URL))
		case "/files/paper.pdf":
			atomic.AddInt32(&pdfHits, 1)
			w.Header().Set("Content-Type", "application/pdf")
			io.WriteString(w, testPDF)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opt := testOptions(emptyOAServer(t).URL)
	opt.DOIBaseURL = srv.URL + "/doi/"

	res, err := Find(context.Background(), Input{DOI: "doi:10.1234/example"}, opt)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if res.Method != "doi" {
		t.Errorf("method = %q, want doi", res.Method)
	}
	if res.URL != srv.URL+"/files/paper.pdf" {
		t.Errorf("url = %q", res.URL)
	}
	if !strings.HasPrefix(string(res.Data), "%PDF") {
		t.Errorf("data is not a PDF: %q", res.Data)
	}
	if pdfHits != 1 {
		t.Errorf("pdf hits = %d, want 1", pdfHits)
	}
}

func TestFindFallsBackToOpenAccess(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/doi/10.1234/nopdf":
			writeHTML(w, `<title>publisher page</title>`)
		case "/item":
			http.NotFound(w, r)
		case "/oa.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			io.WriteString(w, testPDF)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var oaCalls int32
	oa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&oaCalls, 1)
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "10.1234/nopdf") {
			t.Errorf("oa request body = %q", body)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `[{"url":%q,"version":"publishedVersion"}]`, srv.URL+"/oa.pdf")
	}))
	defer oa.Close()

	opt := testOptions(oa.URL)
	opt.DOIBaseURL = srv.URL + "/doi/"

	res, err := Find(context.Background(), Input{DOI: "10.1234/nopdf", URL: srv.URL + "/item"}, opt)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if res.Method != "oa" {
		t.Errorf("method = %q, want oa", res.Method)
	}
	if res.URL != srv.URL+"/oa.pdf" {
		t.Errorf("url = %q", res.URL)
	}
	if oaCalls != 1 {
		t.Errorf("oa calls = %d, want 1", oaCalls)
	}
}

func TestFindSavesTempFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		io.WriteString(w, testPDF)
	}))
	defer srv.Close()

	opt := testOptions(emptyOAServer(t).URL)
	opt.TempDir = t.TempDir()

	res, err := Find(context.Background(), Input{URL: srv.URL + "/paper.pdf"}, opt)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if res.Path == "" || res.Data != nil {
		t.Fatalf("path = %q, data = %q", res.Path, res.Data)
	}
	got, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if !strings.HasPrefix(string(got), "%PDF") {
		t.Errorf("saved file is not a PDF: %q", got)
	}
}

func TestFindRejectsPDFContentTypeWithoutMagic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		io.WriteString(w, "<html>登录后下载</html>")
	}))
	defer srv.Close()

	_, err := Find(context.Background(), Input{URL: srv.URL + "/fake.pdf"}, testOptions(emptyOAServer(t).URL))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}
