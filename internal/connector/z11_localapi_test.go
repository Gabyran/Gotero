package connector

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
)

const z11ApiTestStyleXML = `<?xml version="1.0" encoding="utf-8"?>
<style xmlns="http://purl.org/net/xbiblio/csl" class="in-text" version="1.0" default-locale="en-US">
  <info>
    <title>Z11 Ephemeral Test Style</title>
    <id>http://www.zotero.org/styles/z11-ephemeral</id>
    <updated>2025-01-01T00:00:00+00:00</updated>
  </info>
  <citation>
    <layout prefix="(" suffix=")" delimiter="; ">
      <group delimiter=", ">
        <names variable="author">
          <name form="short"/>
        </names>
        <date variable="issued">
          <date-part name="year"/>
        </date>
      </group>
    </layout>
  </citation>
  <bibliography>
    <layout suffix=".">
      <group delimiter=". ">
        <names variable="author">
          <name/>
        </names>
        <date variable="issued" prefix="(" suffix=")">
          <date-part name="year"/>
        </date>
        <text variable="title"/>
      </group>
    </layout>
  </bibliography>
</style>`

type z11ApiSettingsStub struct {
	values map[string]SyncedSetting
}

func (s z11ApiSettingsStub) SyncedSettings(_ context.Context, _ int) (map[string]SyncedSetting, error) {
	out := make(map[string]SyncedSetting, len(s.values))
	for k, v := range s.values {
		out[k] = v
	}
	return out, nil
}

func z11ApiSeedItem(t *testing.T, e *testEnv) string {
	t.Helper()
	saved, err := e.store.SaveItems(context.Background(), 1, []ItemData{{
		Key:      "Z11ITEM1",
		ItemType: "journalArticle",
		Title:    "Local API Style Caching",
		Creators: []Creator{{CreatorType: "author", FirstName: "Ada", LastName: "Lovelace"}},
		Extra:    map[string]any{"date": "2025"},
	}})
	if err != nil || len(saved) != 1 {
		t.Fatalf("seed item: %v", err)
	}
	return saved[0].Key
}

func TestLocalAPIOnDemandStyleFetchCachesWithoutPermanentInstall(t *testing.T) {
	var hits atomic.Int32
	styleSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/z11-ephemeral.csl" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(z11ApiTestStyleXML))
	}))
	t.Cleanup(styleSrv.Close)

	reg := NewStyleRegistry(NewHTTPStyleFetcher(styleSrv.URL, styleSrv.Client()))
	e := newTestEnv(t, func(cfg *Config) {
		cfg.Styles = reg
	})
	itemKey := z11ApiSeedItem(t, e)

	resp, body := e.get("/api/users/0/items?format=bib&style=z11-ephemeral", nil)
	expectStatus(t, resp, 200)
	expectContains(t, body, "Lovelace")
	expectContains(t, body, "Local API Style Caching")
	if got := hits.Load(); got != 1 {
		t.Fatalf("style server hits after first request = %d, want 1", got)
	}

	resp, body = e.get("/api/users/0/items/"+itemKey+"?format=citation&style=z11-ephemeral", nil)
	expectStatus(t, resp, 200)
	expectContains(t, body, "Lovelace")
	expectContains(t, body, "2025")
	if got := hits.Load(); got != 1 {
		t.Fatalf("style server hits after cached request = %d, want 1", got)
	}

	resp, body = e.get("/api/users/0/items?include=data,bib,citation&style=z11-ephemeral", nil)
	expectStatus(t, resp, 200)
	items := decodeJSON[[]map[string]any](t, body)
	if len(items) != 1 {
		t.Fatalf("include items = %d, want 1", len(items))
	}
	if bib, _ := items[0]["bib"].(string); bib == "" {
		t.Fatalf("missing bib in include response: %v", items[0])
	}
	if cit, _ := items[0]["citation"].(string); cit == "" {
		t.Fatalf("missing citation in include response: %v", items[0])
	}

	if installed := reg.InstalledStyles(); len(installed) != 0 {
		t.Fatalf("on-demand style leaked into permanent installed list: %v", installed)
	}
	if reg.HasInstalledStyle("z11-ephemeral") || reg.HasInstalledStyle("http://www.zotero.org/styles/z11-ephemeral") {
		t.Fatalf("HasInstalledStyle should be false for ephemeral cached style")
	}
	if cached := reg.CachedStyles(); !slices.Contains(cached, "http://www.zotero.org/styles/z11-ephemeral") {
		t.Fatalf("CachedStyles = %v, want ephemeral style", cached)
	}

	resp, _ = e.get("/api/users/0/items?format=bib&style=missing-style", nil)
	expectStatus(t, resp, 400)

	resp, _ = e.request(http.MethodPost, "/connector/installStyle", []byte(z11ApiTestStyleXML), "application/xml", nil)
	expectStatus(t, resp, 201)
	if !reg.HasInstalledStyle("http://www.zotero.org/styles/z11-ephemeral") {
		t.Fatalf("explicit installStyle did not add permanent installed style: %v", reg.InstalledStyles())
	}
}

func TestLocalAPISyncedSettingsEndpoints(t *testing.T) {
	e := newTestEnv(t)
	e.srv.SetSettingsProvider(z11ApiSettingsStub{
		values: map[string]SyncedSetting{
			"tagColors": {
				Value: []map[string]any{
					{"name": "Important", "color": "#FF0000"},
				},
				Version: 5,
			},
			"lastPageIndex_ITEM1": {
				Value:   12,
				Version: 3,
			},
		},
	})

	resp, body := e.get("/api/users/0/settings", nil)
	expectStatus(t, resp, 200)
	expectHeader(t, resp, "Last-Modified-Version", "5")
	all := decodeJSON[map[string]SyncedSetting](t, body)
	if _, ok := all["tagColors"]; !ok {
		t.Fatalf("settings missing tagColors: %v", all)
	}
	if all["tagColors"].Version != 5 {
		t.Fatalf("tagColors version = %d, want 5", all["tagColors"].Version)
	}
	if _, ok := all["automaticSnapshots"]; !ok {
		t.Fatalf("settings missing base sync preference automaticSnapshots: %v", all)
	}

	resp, body = e.get("/api/users/0/settings?since=3", nil)
	expectStatus(t, resp, 200)
	since := decodeJSON[map[string]SyncedSetting](t, body)
	if len(since) != 1 || since["tagColors"].Version != 5 {
		t.Fatalf("since=3 settings = %v", since)
	}

	resp, body = e.get("/api/users/0/settings/tagColors", nil)
	expectStatus(t, resp, 200)
	single := decodeJSON[SyncedSetting](t, body)
	if single.Version != 5 {
		t.Fatalf("single setting = %+v", single)
	}

	resp, _ = e.get("/api/users/0/settings/nonexistent", nil)
	expectStatus(t, resp, 404)
}
