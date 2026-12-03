package rdf

import (
	"context"
	"sort"
	"strings"
	"testing"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/zoterordf"
	"gotero/internal/translate/native/nativetest"
)

func exportRoundtrip(t *testing.T, items []translate.Item, collections []translate.Collection) []translate.Item {
	t.Helper()
	format, ok := native.FormatByID(zoterordf.ID)
	if !ok || format.Export == nil {
		t.Fatal("Zotero RDF format is not registered")
	}
	data, err := format.Export(context.Background(), native.ExportInput{
		Items:       items,
		Options:     map[string]any{"exportNotes": true, "exportFileData": false},
		Collections: collections,
	})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	out, err := importData(context.Background(), native.ImportInput{Text: data})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	return out.Items
}

var oneWayCreatorTypes = map[string]bool{"producer": true, "castMember": true, "scriptwriter": true}

func comparableCreators(value any) []any {
	list, _ := value.([]any)
	var out []any
	for _, raw := range list {
		creator, _ := raw.(map[string]any)
		if creator == nil {
			continue
		}
		role, _ := creator["creatorType"].(string)
		if oneWayCreatorTypes[role] {
			continue
		}
		out = append(out, raw)
	}
	return out
}

func sortedCreatorKeys(list []any) string {
	keys := make([]string, 0, len(list))
	for _, v := range list {
		keys = append(keys, creatorKey(v))
	}
	sort.Strings(keys)
	return strings.Join(keys, ";")
}

func creatorKey(v any) string {
	c, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	name, _ := c["name"].(string)
	last, _ := c["lastName"].(string)
	first, _ := c["firstName"].(string)
	return name + "|" + last + "|" + first
}

func TestRoundtripItems(t *testing.T) {
	items := nativetest.ExportItems(t)
	got := exportRoundtrip(t, items, nil)

	if len(got) != len(items) {
		t.Fatalf("item count: got %d want %d", len(got), len(items))
	}
	for i, want := range items {
		gotItem := got[i]
		if gotItem["itemType"] != want["itemType"] {
			t.Fatalf("item %d type: got %v want %v", i, gotItem["itemType"], want["itemType"])
		}
		wantTitle, _ := want["title"].(string)
		gotTitle, _ := gotItem["title"].(string)
		if gotTitle != wantTitle {
			t.Fatalf("item %d title: got %q want %q", i, gotTitle, wantTitle)
		}
		wantCreators := comparableCreators(want["creators"])
		gotCreators := comparableCreators(gotItem["creators"])
		if len(gotCreators) != len(wantCreators) {
			t.Fatalf("item %d creators: got %d want %d (%v / %v)", i, len(gotCreators), len(wantCreators), gotCreators, wantCreators)
		}
		if got, want := sortedCreatorKeys(gotCreators), sortedCreatorKeys(wantCreators); got != want {
			t.Fatalf("item %d creators: got %v want %v", i, got, want)
		}
	}
}

func TestRoundtripNotes(t *testing.T) {
	items := []translate.Item{
		{
			"key":      "PARENT01",
			"itemType": "book",
			"title":    "Parent Book",
			"notes": []any{
				map[string]any{"itemID": "1001", "note": "<p>first note</p>"},
				map[string]any{"itemID": "1002", "note": "<p>second note</p>"},
			},
		},
	}
	got := exportRoundtrip(t, items, nil)
	if len(got) != 3 {
		t.Fatalf("item count: got %d want 3", len(got))
	}
	if got[0]["itemType"] != "book" {
		t.Fatalf("parent type: got %v", got[0]["itemType"])
	}
	var notes []string
	for _, item := range got[1:] {
		if item["itemType"] != "note" {
			t.Fatalf("child type: got %v", item["itemType"])
		}
		note, _ := item["note"].(string)
		notes = append(notes, note)
	}
	if len(notes) != 2 || notes[0] != "<p>first note</p>" || notes[1] != "<p>second note</p>" {
		t.Fatalf("notes: got %v", notes)
	}
}

func TestRoundtripCollections(t *testing.T) {
	items := []translate.Item{
		{"key": "ITEMAAAA", "itemType": "book", "title": "In Top"},
		{"key": "ITEMBBBB", "itemType": "book", "title": "In Child"},
	}
	collections := []translate.Collection{
		{
			ID:    7,
			Name:  "Top Level",
			Items: []string{"ITEMAAAA"},
			Children: []translate.Collection{
				{ID: 8, Name: "Second Level", Items: []string{"ITEMBBBB"}},
			},
		},
	}

	format, ok := native.FormatByID(zoterordf.ID)
	if !ok {
		t.Fatal("Zotero RDF format is not registered")
	}
	data, err := format.Export(context.Background(), native.ExportInput{
		Items:       items,
		Options:     map[string]any{"exportNotes": true, "exportFileData": false},
		Collections: collections,
	})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	out, err := importData(context.Background(), native.ImportInput{Text: data})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if len(out.Items) != 2 {
		t.Fatalf("item count: got %d want 2", len(out.Items))
	}
	topKeys := map[string]string{}
	for _, item := range out.Items {
		title, _ := item["title"].(string)
		key, _ := item["key"].(string)
		topKeys[title] = key
	}
	if len(out.Collections) != 1 {
		t.Fatalf("collection count: got %d want 1", len(out.Collections))
	}
	top := out.Collections[0]
	if top.Name != "Top Level" {
		t.Fatalf("collection name: got %q", top.Name)
	}
	if len(top.Items) != 1 || top.Items[0] != topKeys["In Top"] {
		t.Fatalf("collection items: got %v want %q", top.Items, topKeys["In Top"])
	}
	if len(top.Children) != 1 {
		t.Fatalf("child collection count: got %d", len(top.Children))
	}
	child := top.Children[0]
	if child.Name != "Second Level" {
		t.Fatalf("child collection name: got %q", child.Name)
	}
	if len(child.Items) != 1 || child.Items[0] != topKeys["In Child"] {
		t.Fatalf("child collection items: got %v want %q", child.Items, topKeys["In Child"])
	}
}
