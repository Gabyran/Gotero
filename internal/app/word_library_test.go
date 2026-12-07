package app

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"gotero/internal/connector"
)

func wordLibApp(t *testing.T) *App {
	t.Helper()
	a := newV1App(t)
	if err := a.st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatal(err)
	}
	return a
}

func wordNeedsItemJSON(t *testing.T, a *App) {
	t.Helper()
	if m, err := a.itemJSON(context.Background(), 1, connector.Item{}); m == nil && err == nil {
		t.Skip("WP-4b: itemJSON 还是占位")
	}
}

func wordLibItem(t *testing.T, a *App, title string) (int64, string) {
	t.Helper()
	saved, err := a.st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "book",
		Title:    title,
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Tomás", LastName: "Booth"}},
		Extra:    map[string]any{"date": "2016"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := a.st.ItemIDByKey(1, saved[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	if id == 0 {
		t.Fatalf("item %s not stored", saved[0].Key)
	}
	return id, saved[0].Key
}

func TestWordLibItemByID(t *testing.T) {
	a := wordLibApp(t)
	wordNeedsItemJSON(t, a)
	id, key := wordLibItem(t, a, "The Craft of Research")
	item, err := (&wordLibrary{a: a}).ItemByID(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if item == nil {
		t.Fatal("no item")
	}
	if item.ID != id || item.Key != key {
		t.Fatalf("item %v", item)
	}
	if got, want := item.CSL["id"], strconv.FormatInt(id, 10); got != want {
		t.Fatalf("csl id %v want %v", got, want)
	}
	if got, _ := item.CSL["title"].(string); got != "The Craft of Research" {
		t.Fatalf("csl title %q", got)
	}
	if len(item.URIs) != 1 || !strings.HasSuffix(item.URIs[0], "/items/"+key) {
		t.Fatalf("uris %v", item.URIs)
	}
	if !strings.Contains(item.URIs[0], "/users/local/") {
		t.Fatalf("uri %q", item.URIs[0])
	}
}

func TestWordLibItemByURIs(t *testing.T) {
	a := wordLibApp(t)
	wordNeedsItemJSON(t, a)
	id, key := wordLibItem(t, a, "Ficciones")
	lib := &wordLibrary{a: a}
	item, err := lib.ItemByURIs(context.Background(), []string{
		"http://zotero.org/users/12345/items/MISSING1",
		"http://zotero.org/groups/99/items/" + key,
	})
	if err != nil {
		t.Fatal(err)
	}
	if item == nil || item.ID != id || item.Key != key {
		t.Fatalf("item %v", item)
	}
	if got, want := item.CSL["id"], strconv.FormatInt(id, 10); got != want {
		t.Fatalf("csl id %v want %v", got, want)
	}
	missing, err := lib.ItemByURIs(context.Background(), []string{
		"http://zotero.org/users/12345/items/MISSING1",
		"http://zotero.org/users/12345/items/MISSING2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if missing != nil {
		t.Fatalf("unexpected item %v", missing)
	}
}

func TestWordLibLocalUserKeyStable(t *testing.T) {
	a := wordLibApp(t)
	first := a.wordLocalUserKey()
	second := a.wordLocalUserKey()
	if first == "" || first != second {
		t.Fatalf("keys %q %q", first, second)
	}
	if len(first) != 8 {
		t.Fatalf("key length %d", len(first))
	}
	for _, r := range first {
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", r) {
			t.Fatalf("key %q", first)
		}
	}
	if got := a.st.Pref(wordLocalUserKeyPref, ""); got != first {
		t.Fatalf("stored key %q", got)
	}
	if a.wordLocalUserKey() != first {
		t.Fatal("key changed")
	}
}

func TestWordLibDefaultStyle(t *testing.T) {
	a := wordLibApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefQuickCopy, "bibliography/text="+wordFallbackStyleID); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefQuickCopyLang, "en-US"); err != nil {
		t.Fatal(err)
	}
	style, locale := a.wordDefaultStyle()
	if style != wordFallbackStyleID || locale != "en-US" {
		t.Fatalf("style %q locale %q", style, locale)
	}
	if err := a.st.SetPref(prefQuickCopy, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetPref(prefQuickCopyLang, ""); err != nil {
		t.Fatal(err)
	}
	style, locale = a.wordDefaultStyle()
	if locale != wordDefaultLocale {
		t.Fatalf("fallback locale %q", locale)
	}
	if _, err := a.st.Get(context.Background(), wordDefaultStyleID); err == nil {
		if style != wordDefaultStyleID {
			t.Fatalf("fallback style %q", style)
		}
	} else if style != wordFallbackStyleID {
		t.Fatalf("fallback style %q", style)
	}
}
