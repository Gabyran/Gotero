package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/store"
)

const z11WireEphemeralStyleXML = `<?xml version="1.0" encoding="utf-8"?>
<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0" default-locale="en-US">
  <info>
    <title>Z11 Wire Ephemeral Style</title>
    <id>http://www.zotero.org/styles/z11-wire-ephemeral</id>
    <updated>2025-01-01T00:00:00+00:00</updated>
  </info>
  <citation>
    <layout prefix="[" suffix="]">
      <names variable="author">
        <name form="short"/>
      </names>
    </layout>
  </citation>
  <bibliography>
    <layout suffix=".">
      <group delimiter=" - ">
        <names variable="author">
          <name/>
        </names>
        <text variable="title"/>
      </group>
    </layout>
  </bibliography>
</style>`

func z11WireGet(t *testing.T, baseURL, path string) (int, []byte) {
	t.Helper()
	resp, err := http.Get(baseURL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return resp.StatusCode, body
}

func TestZ11LocalAPIAppWiringOfflineStylesAndSettings(t *testing.T) {
	a := prefsTestApp(t)
	ctx := context.Background()

	if _, err := a.st.SaveItems(ctx, 1, []connector.ItemData{{
		Key:      "WIRE0001",
		ItemType: "journalArticle",
		Title:    "Offline Local API Formatting",
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ada", LastName: "Lovelace"}},
		Extra:    map[string]any{"date": "2025"},
	}}); err != nil {
		t.Fatalf("seed item: %v", err)
	}
	if err := a.st.SetTagColors([]store.TagColor{{Name: "Priority", Color: "#00AA55"}}); err != nil {
		t.Fatalf("set tag colors: %v", err)
	}

	srv, err := connector.New(a.connectorConfig(0, true))
	if err != nil {
		t.Fatalf("connector.New: %v", err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	status, body := z11WireGet(t, ts.URL, "/api/users/0/items?format=bib&style=apa")
	if status != 200 {
		t.Fatalf("GET format=bib&style=apa status = %d, body = %s", status, string(body))
	}
	if !strings.Contains(string(body), "Lovelace") || !strings.Contains(string(body), "Offline Local API Formatting") {
		t.Fatalf("unexpected bib body: %s", string(body))
	}

	status, body = z11WireGet(t, ts.URL, "/api/users/0/items?format=citation&style=apa")
	if status != 200 || !strings.Contains(string(body), "Lovelace") {
		t.Fatalf("GET format=citation&style=apa status=%d body=%s", status, string(body))
	}

	status, body = z11WireGet(t, ts.URL, "/api/users/0/items?include=data,bib&style=apa")
	if status != 200 {
		t.Fatalf("GET include=data,bib status = %d, body = %s", status, string(body))
	}
	var included []map[string]any
	if err := json.Unmarshal(body, &included); err != nil || len(included) != 1 {
		t.Fatalf("decode include response: %v %s", err, string(body))
	}
	if bib, _ := included[0]["bib"].(string); !strings.Contains(bib, "Lovelace") {
		t.Fatalf("missing bib in include response: %v", included[0])
	}
	if _, ok := included[0]["data"].(map[string]any); !ok {
		t.Fatalf("missing data in include response: %v", included[0])
	}

	customStyle, err := cite.ParseStyle(`<?xml version="1.0" encoding="utf-8"?>
<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0" default-locale="en-US">
  <info>
    <title>Store Installed Custom</title>
    <id>http://www.zotero.org/styles/store-installed-custom</id>
    <updated>2025-01-01T00:00:00+00:00</updated>
  </info>
  <citation><layout><text variable="title"/></layout></citation>
  <bibliography><layout><text variable="title"/></layout></bibliography>
</style>`)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.st.Put(ctx, customStyle); err != nil {
		t.Fatalf("store.Put custom style: %v", err)
	}
	status, body = z11WireGet(t, ts.URL, "/api/users/0/items?format=bib&style=store-installed-custom")
	if status != 200 || !strings.Contains(string(body), "Offline Local API Formatting") {
		t.Fatalf("store-installed style status=%d body=%s", status, string(body))
	}

	status, body = z11WireGet(t, ts.URL, "/api/users/0/settings/tagColors")
	if status != 200 || !strings.Contains(string(body), "Priority") {
		t.Fatalf("settings/tagColors status=%d body=%s", status, string(body))
	}

	var hits atomic.Int32
	styleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/z11-wire-ephemeral.csl" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(z11WireEphemeralStyleXML))
	}))
	t.Cleanup(styleSrv.Close)
	srv.SetStyleFetcher(connector.NewHTTPStyleFetcher(styleSrv.URL, styleSrv.Client()))

	status, body = z11WireGet(t, ts.URL, "/api/users/0/items?format=bib&style=z11-wire-ephemeral")
	if status != 200 || !strings.Contains(string(body), "Offline Local API Formatting") {
		t.Fatalf("ephemeral fetch status=%d body=%s", status, string(body))
	}
	status, _ = z11WireGet(t, ts.URL, "/api/users/0/items?format=citation&style=z11-wire-ephemeral")
	if status != 200 || hits.Load() != 1 {
		t.Fatalf("expected 1 fetch hit for cached ephemeral style, got status=%d hits=%d", status, hits.Load())
	}
	if _, err := a.st.Get(ctx, "http://www.zotero.org/styles/z11-wire-ephemeral"); err == nil {
		t.Fatalf("ephemeral style should not be written to permanent store")
	}

	defaultSrv, err := connector.New(connector.Config{
		Store: fullTextStore{Store: a.st, app: a},
		Prefs: a.st,
	})
	if err != nil {
		t.Fatalf("default connector.New: %v", err)
	}
	defaultTS := httptest.NewServer(defaultSrv)
	t.Cleanup(defaultTS.Close)

	status, body = z11WireGet(t, defaultTS.URL, "/api/users/0/items?format=bib&style=apa")
	if status != 200 || !strings.Contains(string(body), "Lovelace") {
		t.Fatalf("default connector.New offline apa status=%d body=%s", status, string(body))
	}
}
