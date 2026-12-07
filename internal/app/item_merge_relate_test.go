//go:build mygo_v0_pending

package app

import (
	"testing"
)

func TestMergeItemsRejectsMixedTypes(t *testing.T) {
	a, _ := freshApp(t)
	first := addBook(t, a, "Primera prueba", "Ensayo", "2001")
	book := savedItemID(t, a, first.Key)
	doc, err := a.st.CreateItem("document", 0)
	if err != nil {
		t.Fatal(err)
	}
	a.refreshLibrary(0)
	a.mergeItems([]int64{book, doc})
	if a.dupAdhoc != nil {
		t.Fatalf("mixed types entered merge: %v", a.dupAdhoc)
	}
}
