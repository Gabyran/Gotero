package store

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"gotero/internal/sync"
)

func seedCompleteItem(t *testing.T, st *Store, key, publisher, place, publication, language string, creators ...CreatorMatch) int64 {
	t.Helper()
	cs := make([]any, 0, len(creators))
	for _, c := range creators {
		cs = append(cs, map[string]any{"creatorType": "author", "lastName": c.Last, "firstName": c.First})
	}
	data := map[string]any{
		"itemType": "book", "title": "T" + key, "publisher": publisher, "place": place,
		"publicationTitle": publication, "language": language,
		"creators":     cs,
		"dateAdded":    "2024-01-01T00:00:00Z",
		"dateModified": "2024-01-02T00:00:00Z",
	}
	if err := st.PutObject(context.Background(), userLib, sync.TypeItem, &sync.Object{Key: key, Version: 1, Synced: true, Data: data}); err != nil {
		t.Fatal(err)
	}
	id, err := st.itemID(userLib, key)
	if err != nil || id == 0 {
		t.Fatalf("item id %d %v", id, err)
	}
	return id
}

func TestCompleteFieldValuePrefixOrder(t *testing.T) {
	st := openTestStore(t)
	seedCompleteItem(t, st, "BOOKC001", "Cantábrico", "Ciudad Nueva", "Revista Atlántica", "es")
	seedCompleteItem(t, st, "BOOKC002", "Cantábrico", "Costa", "Revista Atlántica", "es")
	seedCompleteItem(t, st, "BOOKC003", "Cauce Editora", "Cádiz", "Cuadernos", "pt")
	seedCompleteItem(t, st, "BOOKC004", "Delta", "Córdoba", "Cartas", "fr")
	seedCompleteItem(t, st, "BOOKC005", "cauce menor", "", "", "")

	got, err := st.FieldValuePrefix(1, "publisher", "C", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Cantábrico", "Cauce Editora", "cauce menor"}
	if !slices.Equal(got, want) {
		t.Fatalf("publisher = %v, want %v", got, want)
	}

	got, err = st.FieldValuePrefix(1, "publisher", "Cauce", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Cauce Editora", "cauce menor"}) {
		t.Fatalf("publisher prefix = %v", got)
	}

	got, err = st.FieldValuePrefix(1, "publisher", "ca", 2)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Cantábrico", "Cauce Editora"}) {
		t.Fatalf("limited = %v", got)
	}

	got, err = st.FieldValuePrefix(1, "publisher", "zzz", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("no match = %v", got)
	}

	got, err = st.FieldValuePrefix(1, "publisher", "", CompleteLimit)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty prefix = %v %v", got, err)
	}
}

func TestCompleteFieldValuePrefixChinese(t *testing.T) {
	st := openTestStore(t)
	seedCompleteItem(t, st, "BOOKH001", "", "", "", "语言学")
	seedCompleteItem(t, st, "BOOKH002", "", "", "", "语文")
	seedCompleteItem(t, st, "BOOKH003", "", "", "", "语音学")
	seedCompleteItem(t, st, "BOOKH004", "", "", "", "文献学")

	got, err := st.FieldValuePrefix(1, "language", "语", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"语文", "语言学", "语音学"}; !slices.Equal(got, want) {
		t.Fatalf("language = %v, want %v", got, want)
	}

	got, err = st.FieldValuePrefix(1, "language", "语文", CompleteLimit)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"语文"}) {
		t.Fatalf("language prefix = %v", got)
	}
}

func TestCompleteFieldValuePrefixLargeLibrary(t *testing.T) {
	st := openTestStore(t)
	const n = 10000
	for start := 0; start < n; start += 1000 {
		stmts := make([]Stmt, 0, 2000)
		for i := start; i < start+1000; i++ {
			id := i + 1
			publisher, lastName := fmt.Sprintf("Editorial %05d", i), fmt.Sprintf("Apellido %05d", i)
			stmts = append(stmts,
				Stmt{SQL: `INSERT INTO items(id, key, library, type, title, added, modified) VALUES(?,?,?,?,?,?,?)`,
					Args: []any{id, fmt.Sprintf("BOOK%05d", id), 1, "book", "T", "2024-01-01T00:00:00Z", "2024-01-02T00:00:00Z"}},
				Stmt{SQL: `INSERT INTO fields(item, name, val, val_fold) VALUES(?,?,?,?)`, Args: []any{id, "publisher", publisher, Fold(publisher)}},
				Stmt{SQL: `INSERT INTO creators(item, ord, first, last, mode, role, last_fold, first_fold) VALUES(?,?,?,?,?,?,?,?)`, Args: []any{id, 0, "Ana", lastName, 0, "author", Fold(lastName), Fold("Ana")}},
			)
		}
		if err := st.Batch(stmts); err != nil {
			t.Fatal(err)
		}
	}

	start := time.Now()
	for i := 0; i < 20; i++ {
		got, err := st.FieldValuePrefix(1, "publisher", "Editorial 0", CompleteLimit)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != CompleteLimit || got[0] != "Editorial 00000" {
			t.Fatalf("values = %v", got)
		}
		if _, err := st.CreatorLastPrefix(1, 0, "", "Apellido 0", CompleteLimit); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start) / 20; d > 20*time.Millisecond {
		t.Fatalf("autocomplete query took %v", d)
	}
}
