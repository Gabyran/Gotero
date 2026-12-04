package connector_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"gotero/internal/connector"
)

func TestCaptureTargetsAndConnectorHierarchy(t *testing.T) {
	store := connector.NewMemoryStore()

	// Intentionally create parent and child collections out of alphabetical/tree order
	// with duplicate sub-collection names ("20 世纪") under different parents.
	lat, err := store.AddCollection(1, "02 拉美文学", "")
	if err != nil {
		t.Fatal(err)
	}
	esp, err := store.AddCollection(1, "01 西班牙文学", "")
	if err != nil {
		t.Fatal(err)
	}
	esp20, err := store.AddCollection(1, "20 世纪", esp.Key)
	if err != nil {
		t.Fatal(err)
	}
	serranilla, err := store.AddCollection(1, "01 Serranilla", esp.Key)
	if err != nil {
		t.Fatal(err)
	}
	cien, err := store.AddCollection(1, "01 Cien años de soledad", lat.Key)
	if err != nil {
		t.Fatal(err)
	}
	magico, err := store.AddCollection(1, "魔幻现实主义", cien.Key)
	if err != nil {
		t.Fatal(err)
	}
	lat20, err := store.AddCollection(1, "20 世纪", lat.Key)
	if err != nil {
		t.Fatal(err)
	}

	sel := connector.NewStaticSelection(store)
	if err := sel.SelectTarget(context.Background(), esp20.TreeViewID()); err != nil {
		t.Fatal(err)
	}

	// 1. Verify /gotero/v1/targets (browser capture extension API).
	env := newCaptureEnv(t, func(cfg *connector.CaptureConfig) {
		cfg.Store = store
		cfg.Selection = sel
	})
	token, _ := env.pairAndGetToken("Chrome", "chrome")

	resp, raw := env.do(http.MethodGet, "/gotero/v1/targets", token, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("targets status = %d: %s", resp.StatusCode, raw)
	}
	var capResp struct {
		Selected struct {
			ID string `json:"id"`
		} `json:"selected"`
		Targets []struct {
			ID       string   `json:"id"`
			Name     string   `json:"name"`
			Level    int      `json:"level"`
			ParentID string   `json:"parentId"`
			Path     []string `json:"path"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(raw, &capResp); err != nil {
		t.Fatal(err)
	}
	if capResp.Selected.ID != esp20.TreeViewID() {
		t.Fatalf("selected = %q, want %q", capResp.Selected.ID, esp20.TreeViewID())
	}

	type wantTarget struct {
		id       string
		name     string
		level    int
		parentID string
		path     []string
	}
	want := []wantTarget{
		{"L1", "My Library", 0, "", []string{"My Library"}},
		{esp.TreeViewID(), "01 西班牙文学", 1, "L1", []string{"01 西班牙文学"}},
		{serranilla.TreeViewID(), "01 Serranilla", 2, esp.TreeViewID(), []string{"01 西班牙文学", "01 Serranilla"}},
		{esp20.TreeViewID(), "20 世纪", 2, esp.TreeViewID(), []string{"01 西班牙文学", "20 世纪"}},
		{lat.TreeViewID(), "02 拉美文学", 1, "L1", []string{"02 拉美文学"}},
		{cien.TreeViewID(), "01 Cien años de soledad", 2, lat.TreeViewID(), []string{"02 拉美文学", "01 Cien años de soledad"}},
		{magico.TreeViewID(), "魔幻现实主义", 3, cien.TreeViewID(), []string{"02 拉美文学", "01 Cien años de soledad", "魔幻现实主义"}},
		{lat20.TreeViewID(), "20 世纪", 2, lat.TreeViewID(), []string{"02 拉美文学", "20 世纪"}},
	}
	if len(capResp.Targets) != len(want) {
		t.Fatalf("len(targets) = %d, want %d: %+v", len(capResp.Targets), len(want), capResp.Targets)
	}
	for i, w := range want {
		got := capResp.Targets[i]
		if got.ID != w.id || got.Name != w.name || got.Level != w.level || got.ParentID != w.parentID || !reflect.DeepEqual(got.Path, w.path) {
			t.Fatalf("capture targets[%d] = %+v, want %+v", i, got, w)
		}
	}

	// 2. Verify /connector/getSelectedCollection (Zotero Connector compat API).
	srv, err := connector.New(connector.Config{
		Store:     store,
		Selection: sel,
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:23119/connector/getSelectedCollection", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Length", "2")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("getSelectedCollection status = %d: %s", rec.Code, rec.Body.String())
	}
	var connResp struct {
		Targets []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Level int    `json:"level"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &connResp); err != nil {
		t.Fatal(err)
	}
	if len(connResp.Targets) != len(want) {
		t.Fatalf("connector len(targets) = %d, want %d", len(connResp.Targets), len(want))
	}
	for i, w := range want {
		got := connResp.Targets[i]
		if got.ID != w.id || got.Name != w.name || got.Level != w.level {
			t.Fatalf("connector targets[%d] = %+v, want {id:%q name:%q level:%d}", i, got, w.id, w.name, w.level)
		}
	}
}
