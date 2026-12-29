package store

import (
	"context"
	"reflect"
	"testing"

	"gotero/internal/connector"
)

func changesFixture(t *testing.T) (*Store, string, int64) {
	t.Helper()
	st, _ := dupFixture(t)
	saved, err := st.SaveItems(context.Background(), 1, []connector.ItemData{{
		ItemType: "conferencePaper", Title: "Paper",
		Creators: []connector.Creator{{CreatorType: "author", FirstName: "Al", LastName: "Old"}},
		Extra:    map[string]any{"pages": "1-2", "citationKey": "keep2020"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.ItemIDByKey(1, saved[0].Key)
	if err != nil {
		t.Fatal(err)
	}
	return st, saved[0].Key, id
}

func requireFields(t *testing.T, st *Store, id int64, want map[string]any) {
	t.Helper()
	data, err := st.ItemData(id)
	if err != nil {
		t.Fatal(err)
	}
	for field, value := range want {
		if !reflect.DeepEqual(data[field], value) {
			t.Errorf("%s = %#v, want %#v", field, data[field], value)
		}
	}
}

func TestItemChangesApplyAndRevert(t *testing.T) {
	st, key, id := changesFixture(t)
	ctx := context.Background()
	oldAuthor := []any{map[string]any{"creatorType": "author", "firstName": "Al", "lastName": "Old"}}
	newAuthor := []any{map[string]any{"creatorType": "author", "firstName": "Nia", "lastName": "New"}}
	res, err := st.ApplyItemChanges(ctx, 1, []ItemChange{{Key: key, Fields: []FieldChange{
		{Field: "place", Before: "", After: "Rome"},
		{Field: "pages", Before: "1-2", After: "3-4"},
		{Field: "creators", Before: oldAuthor, After: newAuthor},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Applied) != 1 || res.Skipped != 0 {
		t.Fatalf("result %+v", res)
	}
	requireFields(t, st, id, map[string]any{"place": "Rome", "pages": "3-4", "creators": newAuthor, "citationKey": "keep2020", "title": "Paper"})

	if _, err := st.ApplyItemChanges(ctx, 1, res.Reversed()); err != nil {
		t.Fatal(err)
	}
	requireFields(t, st, id, map[string]any{"place": nil, "pages": "1-2", "creators": oldAuthor, "citationKey": "keep2020"})
}

func TestItemChangesLeaveNewerEditsAlone(t *testing.T) {
	st, key, id := changesFixture(t)
	ctx := context.Background()
	res, err := st.ApplyItemChanges(ctx, 1, []ItemChange{{Key: key, Fields: []FieldChange{
		{Field: "place", Before: "", After: "Rome"},
		{Field: "pages", Before: "9-9", After: "3-4"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped != 1 {
		t.Errorf("skipped %d, want 1", res.Skipped)
	}
	requireFields(t, st, id, map[string]any{"place": "Rome", "pages": "1-2"})

	if err := st.SetField(id, "place", "Oslo"); err != nil {
		t.Fatal(err)
	}
	back, err := st.ApplyItemChanges(ctx, 1, res.Reversed())
	if err != nil {
		t.Fatal(err)
	}
	if back.Skipped != 1 || len(back.Applied) != 0 {
		t.Errorf("revert %+v, want the edited field skipped", back)
	}
	requireFields(t, st, id, map[string]any{"place": "Oslo"})
}

func TestItemChangesSkipTrashedAndMissingItems(t *testing.T) {
	st, key, id := changesFixture(t)
	if err := st.TrashItems([]int64{id}); err != nil {
		t.Fatal(err)
	}
	fields := []FieldChange{{Field: "place", Before: "", After: "Rome"}}
	res, err := st.ApplyItemChanges(context.Background(), 1, []ItemChange{{Key: key, Fields: fields}, {Key: "NOSUCH01", Fields: fields}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped != 2 || len(res.Applied) != 0 {
		t.Errorf("result %+v, want both skipped", res)
	}
}

func TestItemChangesRejectFieldsTheTypeLacks(t *testing.T) {
	st, key, id := changesFixture(t)
	_, err := st.ApplyItemChanges(context.Background(), 1, []ItemChange{{Key: key, Fields: []FieldChange{
		{Field: "place", Before: "", After: "Rome"}, {Field: "itemType", Before: "conferencePaper", After: "book"},
	}}})
	if err == nil {
		t.Fatal("changing itemType was accepted")
	}
	requireFields(t, st, id, map[string]any{"place": nil, "itemType": "conferencePaper"})
}
