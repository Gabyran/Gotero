package app

import (
	"context"
	"strings"
	"testing"

	"gotero/internal/itemdata"
	"gotero/internal/sync"
)

func mergeApp(t *testing.T) (*App, map[string]int64) {
	t.Helper()
	a, _ := searchApp(t)
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := a.st.PutObject(context.Background(), fixtureLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMDUP01", map[string]any{"itemType": "book", "title": "Obra Duplicada", "publisher": "Editorial Uno",
		"dateAdded": "2020-01-01 00:00:00", "dateModified": "2020-01-01 00:00:00"})
	put("ITEMDUP02", map[string]any{"itemType": "book", "title": "obra duplicada", "publisher": "Editorial Dos",
		"dateAdded": "2021-01-01 00:00:00", "dateModified": "2021-01-01 00:00:00"})
	ids := map[string]int64{
		"ITEMDUP01": itemID(t, a.st, "ITEMDUP01"),
		"ITEMDUP02": itemID(t, a.st, "ITEMDUP02"),
	}
	a.refreshLibrary(0)
	return a, ids
}

func TestMergePane(t *testing.T) {
	a, ids := mergeApp(t)
	if len(a.mergeGroupOf(ids["ITEMDUP01"])) == 0 {
		needsWP(t, "WP-2b", "mergeGroupOf / detailPane")
	}
	a.goNav("duplicates")
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.SetScale(2)
	tt.Frame()
	for _, want := range []string{"2 个重复条目", "主条目", "合并 2 个条目"} {
		if !tt.HasText(want) {
			t.Fatalf("merge pane missing %q: %v", want, tt.Texts())
		}
	}
	if a.merge.master != ids["ITEMDUP01"] {
		t.Fatalf("default master %d, want oldest %d", a.merge.master, ids["ITEMDUP01"])
	}
	if err := tt.Click("2021-01-01"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.merge.master != ids["ITEMDUP02"] {
		t.Fatalf("master not switched: %d", a.merge.master)
	}
	if err := tt.Click("选择" + fieldName("publisher")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Editorial Uno"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.merge.pick["publisher"] != "Editorial Uno" {
		t.Fatalf("pick %v", a.merge.pick)
	}
	if err := tt.Click("合并 2 个条目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	md, err := a.st.ItemData(ids["ITEMDUP02"])
	if err != nil {
		t.Fatal(err)
	}
	if itemdata.String(md["publisher"]) != "Editorial Uno" {
		t.Fatalf("publisher %q", itemdata.String(md["publisher"]))
	}
	if groups, err := a.st.FindDuplicates(0); err != nil || len(groups) != 0 {
		t.Fatalf("duplicates left: %v %v", groups, err)
	}
	if a.sig().nav.Peek() != "duplicates" || a.sig().selID.Peek() != 0 {
		t.Fatalf("should stay in duplicates: nav %q sel %d", a.sig().nav.Peek(), a.sig().selID.Peek())
	}
	if tt.HasText("合并 2 个条目") {
		t.Fatal("merge pane still shown")
	}
}

func dateApp(t *testing.T) (*App, map[string]int64) {
	t.Helper()
	a, _ := searchApp(t)
	put := func(key string, data map[string]any) {
		t.Helper()
		data["key"] = key
		if err := a.st.PutObject(context.Background(), fixtureLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
			t.Fatal(err)
		}
	}
	put("ITEMDATE1", map[string]any{"itemType": "book", "title": "Fecha Rara", "date": "1964-01-01 1964-01-01",
		"dateAdded": "2020-01-01 00:00:00", "dateModified": "2020-01-01 00:00:00"})
	put("ITEMDATE2", map[string]any{"itemType": "book", "title": "fecha rara", "date": "1964-01-01 1964",
		"dateAdded": "2021-01-01 00:00:00", "dateModified": "2021-01-01 00:00:00"})
	ids := map[string]int64{
		"ITEMDATE1": itemID(t, a.st, "ITEMDATE1"),
		"ITEMDATE2": itemID(t, a.st, "ITEMDATE2"),
	}
	a.refreshLibrary(0)
	return a, ids
}

func TestMergeDateDisplay(t *testing.T) {
	a, ids := dateApp(t)
	if len(a.mergeGroupOf(ids["ITEMDATE1"])) == 0 {
		needsWP(t, "WP-2b", "mergeGroupOf / detailPane")
	}
	a.goNav("duplicates")
	tt := newV1Tester(t, a.mainTestView, 1240, 780)
	tt.SetScale(2)
	tt.Frame()
	if a.merge.master != ids["ITEMDATE1"] {
		t.Fatalf("master %d", a.merge.master)
	}
	for _, tx := range tt.Texts() {
		if strings.Contains(tx, "1964-01-01 1964") {
			t.Fatalf("raw multipart date shown: %q", tx)
		}
	}
	if !tt.HasText("1964-01-01") {
		t.Fatalf("display date missing: %v", tt.Texts())
	}
	if tt.HasText("选择日期") {
		t.Fatal("picker shown for dates that display the same")
	}
	if err := a.st.SetField(ids["ITEMDATE2"], "date", "1965-00-00 1965"); err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	tt.Frame()
	if !tt.HasText("选择日期") {
		t.Fatalf("date picker missing: %v", tt.Texts())
	}
	if err := tt.Click("选择日期"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, tx := range tt.Texts() {
		if strings.Contains(tx, "1965-00-00") {
			t.Fatalf("raw date in options: %q", tx)
		}
	}
	if err := tt.Click("使用 1965"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.merge.pick["date"] != "1965-00-00 1965" {
		t.Fatalf("pick %v", a.merge.pick)
	}
	if err := tt.Click("合并 2 个条目"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	r, err := a.st.Query(`SELECT val AS v FROM fields WHERE item=? AND name='date'`, ids["ITEMDATE1"])
	if err != nil || !r.Next() {
		t.Fatalf("date field: %v", err)
	}
	if got := r.Str("v"); got != "1965-00-00 1965" {
		t.Fatalf("date written %q", got)
	}
}
