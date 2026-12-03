package connector

import (
	"net/http"
	"strings"
	"testing"
)

func (e *testEnv) get(path string, headers map[string]string) (*http.Response, []byte) {
	e.t.Helper()
	return e.request(http.MethodGet, path, nil, "", headers)
}

func TestLocalAPIItemsAndPagination(t *testing.T) {
	e := newTestEnv(t)
	resp, _ := e.postJSONFile("/connector/saveItems", "saveItems_multiple.json")
	expectStatus(t, resp, 201)

	resp, body := e.get("/api/users/0/items", nil)
	expectStatus(t, resp, 200)
	expectHeader(t, resp, "Total-Results", "2")
	items := decodeJSON[[]map[string]any](t, body)
	if len(items) != 2 {
		t.Fatalf("items length = %d", len(items))
	}
	first := items[0]
	if _, ok := first["key"]; !ok {
		t.Fatalf("item missing key: %v", first)
	}
	data := first["data"].(map[string]any)
	if data["itemType"] == "" {
		t.Fatalf("item missing data.itemType: %v", data)
	}

	resp, body = e.get("/api/users/0/items?limit=1&start=0", nil)
	expectStatus(t, resp, 200)
	expectHeader(t, resp, "Total-Results", "2")
	link := resp.Header.Get("Link")
	if !strings.Contains(link, `rel="next"`) || !strings.Contains(link, `rel="last"`) {
		t.Fatalf("Link header = %q", link)
	}
	paged := decodeJSON[[]map[string]any](t, body)
	if len(paged) != 1 {
		t.Fatalf("paged items = %d", len(paged))
	}

	resp, body = e.get("/api/users/0/items?limit=1&start=1", nil)
	expectStatus(t, resp, 200)
	paged = decodeJSON[[]map[string]any](t, body)
	if len(paged) != 1 || paged[0]["key"] == items[0]["key"] {
		t.Fatalf("second page wrong: %v", paged)
	}

	resp, body = e.get("/api/users/0/items?sort=title&direction=asc", nil)
	expectStatus(t, resp, 200)
	sorted := decodeJSON[[]map[string]any](t, body)
	if len(sorted) != 2 {
		t.Fatalf("sorted items = %d", len(sorted))
	}
	title0 := sorted[0]["data"].(map[string]any)["title"].(string)
	if !strings.HasPrefix(title0, "Caravans") {
		t.Fatalf("sort=title asc first item = %q", title0)
	}

	resp, body = e.get("/api/users/0/items?sort=bogus", nil)
	expectStatus(t, resp, 400)
	expectContains(t, body, "Invalid 'sort' value")

	resp, body = e.get("/api/users/0/items?since=0", nil)
	expectStatus(t, resp, 200)
	expectHeader(t, resp, "Total-Results", "2")

	resp, body = e.get("/api/users/0/items?since=1", nil)
	expectStatus(t, resp, 200)
	sinceItems := decodeJSON[[]map[string]any](t, body)
	if len(sinceItems) != 0 {
		t.Fatalf("since filter should drop version-1 items, got %d", len(sinceItems))
	}

	key := items[0]["key"].(string)
	resp, body = e.get("/api/users/0/items/"+key, nil)
	expectStatus(t, resp, 200)
	single := decodeJSON[map[string]any](t, body)
	if single["key"] != key {
		t.Fatalf("single item key = %v", single["key"])
	}

	resp, _ = e.get("/api/users/0/items/ZZZZZZZZ", nil)
	expectStatus(t, resp, 404)

	resp, body = e.get("/api/users/0/items/"+key+"/children", nil)
	expectStatus(t, resp, 200)
	expectHeader(t, resp, "Total-Results", "0")

	resp, _ = e.get("/api/users/0/items?itemType=book", nil)
	expectStatus(t, resp, 200)
	expectHeader(t, resp, "Total-Results", "1")
}
