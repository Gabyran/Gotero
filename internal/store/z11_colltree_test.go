package store

import (
	"context"
	"slices"
	"testing"

	"gotero/internal/connector"
)

func z11NotesColltreeStore(t *testing.T) *Store {
	t.Helper()
	return openTestStore(t)
}

func TestZ11NotesExportCollectionsIncludesSelfChildrenAndMembership(t *testing.T) {
	st := z11NotesColltreeStore(t)
	ctx := context.Background()

	rootID, err := st.CreateCollection("TopColl", 0)
	if err != nil {
		t.Fatal(err)
	}
	subID, err := st.CreateCollection("SubColl", rootID)
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := st.CreateCollection("OtherColl", 0)
	if err != nil {
		t.Fatal(err)
	}

	saved, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "book", Title: "Alpha"},
		{ItemType: "book", Title: "Beta"},
		{ItemType: "book", Title: "Gamma"},
		{ItemType: "book", Title: "Trashed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	idA, _ := st.ItemIDByKey(1, saved[0].Key)
	idB, _ := st.ItemIDByKey(1, saved[1].Key)
	idC, _ := st.ItemIDByKey(1, saved[2].Key)
	idT, _ := st.ItemIDByKey(1, saved[3].Key)

	if _, err := st.AddToCollection(rootID, []int64{idA, idT}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddToCollection(subID, []int64{idB}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AddToCollection(otherID, []int64{idC}); err != nil {
		t.Fatal(err)
	}
	if err := st.TrashItems([]int64{idT}); err != nil {
		t.Fatal(err)
	}

	nodes, err := st.ExportCollections(rootID)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 1 {
		t.Fatalf("got %d root nodes, want 1", len(nodes))
	}
	got := nodes[0]
	if got.ID != rootID || got.Name != "TopColl" {
		t.Fatalf("root node = %+v", got)
	}
	if !slices.Equal(got.Items, []string{saved[0].Key}) {
		t.Fatalf("root items = %v, want [%s]", got.Items, saved[0].Key)
	}
	if len(got.Children) != 1 || got.Children[0].ID != subID || got.Children[0].Name != "SubColl" {
		t.Fatalf("children = %+v", got.Children)
	}
	if !slices.Equal(got.Children[0].Items, []string{saved[1].Key}) {
		t.Fatalf("sub items = %v, want [%s]", got.Children[0].Items, saved[1].Key)
	}

	all, err := st.ExportCollections(CollAll)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("CollAll got %d top nodes, want 2", len(all))
	}
}
