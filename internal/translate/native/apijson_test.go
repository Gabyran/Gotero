package native

import "testing"

func TestAPIJSON(t *testing.T) {
	out := APIJSON(map[string]any{
		"itemType":         "thesis",
		"title":            "T",
		"publisher":        "Some University",
		"publicationTitle": "dropped",
		"creators": []any{
			map[string]any{"firstName": "A", "lastName": "B", "creatorType": "author"},
			map[string]any{"lastName": "Org", "creatorType": "nobody", "fieldMode": float64(1)},
		},
		"tags":  []any{"x", map[string]any{"tag": "y"}, ""},
		"notes": []any{map[string]any{"note": "<p>n</p>"}},
	})
	if len(out) != 2 {
		t.Fatalf("want parent and note, got %d", len(out))
	}
	p := out[0]
	if p["university"] != "Some University" || p["title"] != "T" {
		t.Fatalf("fields: %+v", p)
	}
	if _, ok := p["publicationTitle"]; ok {
		t.Fatalf("invalid field kept: %+v", p)
	}
	creators := p["creators"].([]any)
	if len(creators) != 2 || creators[1].(map[string]any)["name"] != "Org" || creators[1].(map[string]any)["creatorType"] != "author" {
		t.Fatalf("creators: %+v", creators)
	}
	if len(p["tags"].([]any)) != 2 {
		t.Fatalf("tags: %+v", p["tags"])
	}
	if out[1]["parentItem"] != p["key"] || out[1]["itemType"] != "note" {
		t.Fatalf("note: %+v", out[1])
	}
	if len(p["key"].(string)) != 8 {
		t.Fatalf("key: %v", p["key"])
	}
}
