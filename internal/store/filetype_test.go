package store

import (
	"context"
	"testing"

	"gotero/internal/sync"
)

func TestFindFileTypeID(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMPDF0", map[string]any{"itemType": "book", "title": "Con PDF"})
	put("ATTPDF00", map[string]any{"itemType": "attachment", "parentItem": "ITEMPDF0", "title": "Full Text PDF",
		"linkMode": "imported_file", "contentType": "application/pdf", "filename": "a.pdf"})
	put("ITEMHTML", map[string]any{"itemType": "book", "title": "Con página"})
	put("ATTHTML0", map[string]any{"itemType": "attachment", "parentItem": "ITEMHTML", "title": "Snapshot",
		"linkMode": "imported_url", "contentType": "text/html", "filename": "b.html"})
	ids := map[string]int64{}
	for _, k := range []string{"ITEMPDF0", "ATTPDF00", "ITEMHTML", "ATTHTML0"} {
		id, err := st.itemID(userLib, k)
		if err != nil || id == 0 {
			t.Fatalf("item %s: %v", k, err)
		}
		ids[k] = id
	}
	c := func(op, val string) []Condition {
		return []Condition{{Condition: "fileTypeID", Operator: op, Value: val}}
	}
	res, err := st.Find(c("is", "3"), FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Match[ids["ATTPDF00"]] || res.Match[ids["ATTHTML0"]] {
		t.Fatalf("fileTypeID is 3: %v", res.Match)
	}
	if len(res.Top) != 1 || res.Top[0] != ids["ITEMPDF0"] {
		t.Fatalf("fileTypeID is 3 tops: %v", res.Top)
	}
	res, err = st.Find(c("isNot", "3"), FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Match[ids["ATTHTML0"]] || res.Match[ids["ATTPDF00"]] {
		t.Fatalf("fileTypeID isNot 3: %v", res.Match)
	}
}
