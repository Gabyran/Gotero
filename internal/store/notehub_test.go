package store

import (
	"context"
	"slices"
	"testing"

	"gotero/internal/sync"
)

func hubStore(t *testing.T) *Store {
	t.Helper()
	st := noteLinksStore(t)
	ctx := context.Background()
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := st.PutObject(ctx, userLib, sync.TypeItem, &sync.Object{Key: key, Version: 2, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ATT00001", map[string]any{"itemType": "attachment", "parentItem": "BOOK0001", "linkMode": "imported_file",
		"title": "La casa.pdf", "contentType": "application/pdf", "filename": "paper.pdf"})
	put("ANNO0001", map[string]any{"itemType": "annotation", "parentItem": "ATT00001", "annotationType": "highlight",
		"annotationText": "时间与空间", "annotationColor": "#ffd400", "annotationPageLabel": "12",
		"tags": []any{map[string]any{"tag": "方法"}}, "dateAdded": "2024-03-01 10:00:00"})
	put("ANNO0002", map[string]any{"itemType": "annotation", "parentItem": "ATT00001", "annotationType": "note",
		"annotationComment": "这里是重点", "annotationColor": "#ff6666", "annotationPageLabel": "13",
		"dateAdded": "2024-03-02 10:00:00"})
	put("NOTE0003", map[string]any{"itemType": "note",
		"note":      `<div data-schema-version="9"><h1>随手记</h1><p>无关内容</p></div>`,
		"dateAdded": "2024-04-01 00:00:00", "dateModified": "2024-04-01 00:00:00"})
	if err := st.Exec(`INSERT INTO tags(item, name, type) VALUES((SELECT id FROM items WHERE key='NOTE0001'), '方法', 0)`); err != nil {
		t.Fatal(err)
	}
	return st
}

func hubKeys(rows []HubRow) []int64 {
	var out []int64
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func TestHubRowsGroupsAndFilters(t *testing.T) {
	st := hubStore(t)
	all, err := st.HubRows(HubFilter{Library: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("rows %d, want 4: %+v", len(all), all)
	}
	bookID, _ := st.ItemIDByKey(1, "BOOK0001")
	var highlight, groupHit bool
	for _, r := range all {
		switch r.Kind {
		case "annotation":
			if r.GroupID != bookID || r.GroupTitle != "La casa de los espejos" {
				t.Fatalf("annotation grouped wrong: %+v", r)
			}
			if r.Type == 1 {
				highlight = true
				if !slices.Contains(r.Tags, "方法") || r.Page != "12" {
					t.Fatalf("annotation row %+v", r)
				}
			}
		case "note":
			if r.GroupID == bookID {
				groupHit = true
			}
		}
	}
	if !highlight || !groupHit {
		t.Fatalf("missing rows: highlight %v note %v", highlight, groupHit)
	}

	byItem, err := st.HubRows(HubFilter{Library: 1, Item: bookID})
	if err != nil {
		t.Fatal(err)
	}
	if len(byItem) != 3 {
		t.Fatalf("item scope %d: %+v", len(byItem), byItem)
	}
	for _, r := range byItem {
		if r.GroupID != bookID {
			t.Fatalf("out of scope row %+v", r)
		}
	}

	byKind, err := st.HubRows(HubFilter{Library: 1, Kind: "highlight"})
	if err != nil || len(byKind) != 1 || byKind[0].Type != 1 {
		t.Fatalf("highlight filter %+v %v", byKind, err)
	}
	if byKind, err = st.HubRows(HubFilter{Library: 1, Kind: "note"}); err != nil || len(byKind) != 3 {
		t.Fatalf("note filter %+v %v", byKind, err)
	}
	byColor, err := st.HubRows(HubFilter{Library: 1, Color: "#FFD400"})
	if err != nil || len(byColor) != 1 || byColor[0].Color != "#ffd400" {
		t.Fatalf("color filter %+v %v", byColor, err)
	}
	byTag, err := st.HubRows(HubFilter{Library: 1, Tag: "方法"})
	if err != nil || len(byTag) != 2 {
		t.Fatalf("tag filter %+v %v", byTag, err)
	}
	byQuery, err := st.HubRows(HubFilter{Library: 1, Query: "重点"})
	if err != nil || len(byQuery) != 1 || byQuery[0].Comment != "这里是重点" {
		t.Fatalf("query filter %+v %v", byQuery, err)
	}
	byDate, err := st.HubRows(HubFilter{Library: 1, Since: "2024-03-15"})
	if err != nil {
		t.Fatal(err)
	}
	if got := hubKeys(byDate); len(got) != 1 {
		var keys []string
		for _, r := range byDate {
			keys = append(keys, r.Title)
		}
		t.Fatalf("date filter %v", keys)
	}
}

func TestHubRowsSortsByGroup(t *testing.T) {
	st := hubStore(t)
	rows, err := st.HubRows(HubFilter{Library: 1})
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, r := range rows {
		if len(titles) == 0 || titles[len(titles)-1] != r.GroupTitle {
			titles = append(titles, r.GroupTitle)
		}
	}
	if !slices.IsSorted(titles) {
		t.Fatalf("groups not sorted: %v", titles)
	}
}
