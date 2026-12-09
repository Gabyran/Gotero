package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"gotero/internal/cite"
	"gotero/internal/i18n"
)

func testStyleRepoServer(t *testing.T) *httptest.Server {
	t.Helper()
	apaXML, err := os.ReadFile(filepath.Join("..", "cite", "testdata", "styles", "apa.csl"))
	if err != nil {
		t.Fatal(err)
	}
	gbXML, err := os.ReadFile(filepath.Join("..", "cite", "testdata", "styles", "china-national-standard-gb-t-7714-2015-numeric.csl"))
	if err != nil {
		t.Fatal(err)
	}
	gbParsed, err := cite.ParseStyle(string(gbXML))
	if err != nil {
		t.Fatal(err)
	}
	apaParsed, err := cite.ParseStyle(string(apaXML))
	if err != nil {
		t.Fatal(err)
	}
	customNumeric := strings.ReplaceAll(
		strings.ReplaceAll(string(gbXML), gbParsed.ID, "http://example.org/styles/custom-numeric-repo"),
		gbParsed.Title,
		"Custom Numeric Repo Style",
	)
	customAuthorDate := strings.ReplaceAll(
		strings.ReplaceAll(string(apaXML), apaParsed.ID, "http://example.org/styles/custom-apa-repo"),
		apaParsed.Title,
		"Custom APA Repo Style",
	)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/index.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]cite.RepoEntry{
				{Slug: "custom-apa-repo", Title: "Custom APA Repo Style"},
				{Slug: "custom-numeric-repo", Title: "Custom Numeric Repo Style"},
			})
		case "/custom-apa-repo.csl":
			_, _ = w.Write([]byte(customAuthorDate))
		case "/custom-numeric-repo.csl":
			_, _ = w.Write([]byte(customNumeric))
		default:
			http.NotFound(w, r)
		}
	}))
}

func waitStyleRepoText(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		tt.Frame()
		if tt.HasText(text) {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for %q; got texts: %v", text, tt.Texts())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestStyleRepoSearchPreviewAndInstall(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.ZhCN)

	srv := testStyleRepoServer(t)
	defer srv.Close()

	a := st2cApp(t)
	client := cite.NewRepoClient(filepath.Join(t.TempDir(), "repo-cache.json"))
	client.IndexURL = srv.URL + "/index.json"
	client.RawBaseURL = srv.URL
	a.setStyleRepoClient(client)

	tt := newV1Tester(t, a.styleRepoView, 820, 580)
	waitStyleRepoText(t, tt, "Custom APA Repo Style")
	if !tt.HasText("Custom Numeric Repo Style") {
		t.Fatalf("missing second style entry: %v", tt.Texts())
	}

	searchField, ok := tt.AccessByRole(ui.RoleTextField, "搜索样式")
	if !ok {
		t.Fatalf("search field not found: %v", tt.Texts())
	}
	tt.ClickAt(ui.Point{
		X: searchField.Bounds.X + searchField.Bounds.W/2,
		Y: searchField.Bounds.Y + searchField.Bounds.H/2,
	})
	tt.Type("numeric")
	tt.Frame()
	if !tt.HasText("Custom Numeric Repo Style") {
		t.Fatalf("filtered style missing: %v", tt.Texts())
	}
	if tt.HasText("Custom APA Repo Style") {
		t.Fatalf("non-matching style not filtered out: %v", tt.Texts())
	}

	if err := tt.Click("Custom Numeric Repo Style"); err != nil {
		t.Fatal(err)
	}
	waitStyleRepoText(t, tt, "Deep Learning")
	if !tt.HasText("文内引文") || !tt.HasText("参考文献表") {
		t.Fatalf("preview headings missing: %v", tt.Texts())
	}

	if err := tt.Click("安装"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	ctx := context.Background()
	installed, err := a.st.Get(ctx, "http://example.org/styles/custom-numeric-repo")
	if err != nil {
		t.Fatalf("installed style not found in store: %v", err)
	}
	if installed.Title != "Custom Numeric Repo Style" || installed.FileName != "custom-numeric-repo.csl" {
		t.Fatalf("unexpected installed style metadata: %+v", installed)
	}
	if !tt.HasText("已安装") {
		t.Fatalf("installed status badge/hint missing: %v", tt.Texts())
	}
}

func TestStyleManagerEntryAndEnUSBilingual(t *testing.T) {
	defer i18n.SetLocale(i18n.DefaultLocale)
	i18n.SetLocale(i18n.EnUS)

	srv := testStyleRepoServer(t)
	defer srv.Close()

	a := st2cApp(t)
	externalCalled := false
	a.openURL = func(url string) error {
		externalCalled = true
		return nil
	}
	client := cite.NewRepoClient(filepath.Join(t.TempDir(), "repo-cache.json"))
	client.IndexURL = srv.URL + "/index.json"
	client.RawBaseURL = srv.URL
	a.setStyleRepoClient(client)

	if got := styleRepoEntryLabel(); got != "Get Additional Styles…" {
		t.Fatalf("styleRepoEntryLabel() = %q, want Get Additional Styles…", got)
	}

	a.openStylesPage()
	if externalCalled {
		t.Fatal("openStylesPage should open native UI instead of calling external browser")
	}

	tt := newV1Tester(t, a.styleRepoView, 820, 580)
	waitStyleRepoText(t, tt, "Custom APA Repo Style")
	if err := tt.Click("Custom APA Repo Style"); err != nil {
		t.Fatal(err)
	}
	waitStyleRepoText(t, tt, "Deep Learning")

	for _, want := range []string{"Get Additional Styles", "Citation", "Bibliography", "Install"} {
		if !tt.HasText(want) {
			t.Fatalf("en-US style repo UI missing %q: %v", want, tt.Texts())
		}
	}
	for _, s := range tt.Texts() {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				t.Fatalf("en-US style repo UI contains Han text %q", s)
			}
		}
	}
}
