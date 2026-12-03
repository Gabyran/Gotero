package store

import (
	"context"
	"slices"
	"testing"

	"gotero/internal/sync"
)

var groupLib = sync.Library{Type: sync.GroupLibrary, ID: 2}

func seedCompleteLib(t *testing.T, st *Store, lib sync.Library, key, publisher string, creators ...CreatorMatch) int64 {
	t.Helper()
	cs := make([]any, 0, len(creators))
	for _, c := range creators {
		cs = append(cs, map[string]any{"creatorType": "author", "lastName": c.Last, "firstName": c.First})
	}
	if err := st.PutObject(context.Background(), lib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: map[string]any{
		"itemType": "book", "title": "T" + key, "publisher": publisher,
		"creators":     cs,
		"dateAdded":    "2024-01-01T00:00:00Z",
		"dateModified": "2024-01-02T00:00:00Z",
	}}); err != nil {
		t.Fatal(err)
	}
	id, err := st.itemID(lib, key)
	if err != nil || id == 0 {
		t.Fatalf("item id %d %v", id, err)
	}
	return id
}

func TestCompleteFieldValuePrefixLibraryScope(t *testing.T) {
	st := openTestStore(t)
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(2, 'group', 0)`); err != nil {
		t.Fatal(err)
	}
	seedCompleteLib(t, st, userLib, "BOOKSCOPEA", "Éditions Azur")
	seedCompleteLib(t, st, groupLib, "BOOKSCOPEC", "Éditions Boréal")

	got, err := st.FieldValuePrefix(1, "publisher", "é", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Éditions Azur"}) {
		t.Fatalf("user library = %v", got)
	}

	got, err = st.FieldValuePrefix(2, "publisher", "é", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Éditions Boréal"}) {
		t.Fatalf("group library = %v", got)
	}

	got, err = st.FieldValuePrefix(1, "publisher", "ED", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Éditions Azur"}) {
		t.Fatalf("ascii prefix = %v", got)
	}
}

func TestCompleteFieldValuePrefixAccent(t *testing.T) {
	st := openTestStore(t)
	seedCompleteLib(t, st, userLib, "BOOKACC01", "Éditions du Large")
	seedCompleteLib(t, st, userLib, "BOOKACC02", "Eclipses")
	seedCompleteLib(t, st, userLib, "BOOKACC03", "Café Central")

	for _, prefix := range []string{"é", "É", "e"} {
		got, err := st.FieldValuePrefix(1, "publisher", prefix, CompleteLimit)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, []string{"Eclipses", "Éditions du Large"}) {
			t.Fatalf("prefix %q = %v", prefix, got)
		}
	}

	got, err := st.FieldValuePrefix(1, "publisher", "éd", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Éditions du Large"}) {
		t.Fatalf("accented prefix = %v", got)
	}

	got, err = st.FieldValuePrefix(1, "publisher", "caf", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Café Central"}) {
		t.Fatalf("inner accent = %v", got)
	}
}

func TestCompleteCreatorPrefixExcludesItemCreators(t *testing.T) {
	st := openTestStore(t)
	if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(2, 'group', 0)`); err != nil {
		t.Fatal(err)
	}
	id := seedCompleteLib(t, st, userLib, "BOOKSCOPEA", "",
		CreatorMatch{Last: "Ondarre", First: "Alfa"})
	seedCompleteLib(t, st, userLib, "BOOKSCOPEB", "",
		CreatorMatch{Last: "Ondarre", First: "Gamma"},
		CreatorMatch{Last: "López", First: "Amelia"})
	seedCompleteLib(t, st, groupLib, "BOOKSCOPEC", "Éditions Boréal",
		CreatorMatch{Last: "Ondarre", First: "Delta"},
		CreatorMatch{Last: "Évora", First: "Ana"})

	got, err := st.CreatorLastPrefix(1, 0, "", "Ond", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	want := []CreatorMatch{{Last: "Ondarre", First: "Alfa"}, {Last: "Ondarre", First: "Gamma"}}
	if !slices.Equal(got, want) {
		t.Fatalf("all libraries = %v", got)
	}

	got, err = st.CreatorLastPrefix(1, id, "author", "Ond", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []CreatorMatch{{Last: "Ondarre", First: "Gamma"}}) {
		t.Fatalf("item creators not excluded = %v", got)
	}

	got, err = st.CreatorLastPrefix(1, 0, "", "ev", CompleteLimit)
	if err != nil || len(got) != 0 {
		t.Fatalf("group creator leaked into user library: %v %v", got, err)
	}
	got, err = st.CreatorLastPrefix(2, 0, "", "év", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []CreatorMatch{{Last: "Évora", First: "Ana"}}) {
		t.Fatalf("accent creator = %v", got)
	}

	first, err := st.CreatorFirstPrefix(1, id, "author", "A", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(first, []string{"Amelia"}) {
		t.Fatalf("first names = %v", first)
	}
	first, err = st.CreatorFirstPrefix(1, 0, "author", "A", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(first, []string{"Alfa", "Amelia"}) {
		t.Fatalf("first names without exclusion = %v", first)
	}
}

func TestCompleteCreatorPrefixExcludesItemFullNames(t *testing.T) {
	st := openTestStore(t)
	id := seedCompleteLib(t, st, userLib, "BOOKSCOPEA", "")
	if err := st.PutObject(context.Background(), userLib, sync.TypeItem, &sync.Object{Key: "BOOKSCOPEB", Version: 1, Synced: true, Data: map[string]any{
		"itemType": "book", "title": "TB",
		"creators": []any{
			map[string]any{"creatorType": "author", "name": "Colectivo Sur"},
			map[string]any{"creatorType": "editor", "name": "Colectivo Norte"},
		},
		"dateAdded":    "2024-01-01T00:00:00Z",
		"dateModified": "2024-01-02T00:00:00Z",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO creators(item, ord, first, last, mode, role, last_fold, first_fold) VALUES(?, 0, '', 'Colectivo Sur', 1, 'author', ?, '')`,
		id, Fold("Colectivo Sur")); err != nil {
		t.Fatal(err)
	}

	got, err := st.CreatorFullPrefix(1, 0, "author", "Colectivo", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Colectivo Norte", "Colectivo Sur"}) {
		t.Fatalf("full names = %v", got)
	}

	got, err = st.CreatorFullPrefix(1, id, "author", "Colectivo", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Colectivo Norte"}) {
		t.Fatalf("full names not excluded = %v", got)
	}
}
