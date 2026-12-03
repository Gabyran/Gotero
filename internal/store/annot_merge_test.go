package store

import (
	"context"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/reader"
)

func annotMergeFixture(t *testing.T) (*Store, string, []string) {
	t.Helper()
	st := openTestStore(t)
	ctx := context.Background()
	parent, err := st.SaveItems(ctx, 1, []connector.ItemData{{ItemType: "book", Title: "Libro"}})
	if err != nil {
		t.Fatal(err)
	}
	atts, err := st.SaveItems(ctx, 1, []connector.ItemData{{
		ItemType: "attachment", ParentItem: parent[0].Key, Title: "PDF",
		LinkMode: "imported_file", ContentType: "application/pdf", Filename: "a.pdf",
	}})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for i, key := range []string{"ANN00001", "ANN00002", "ANN00003"} {
		a := reader.Annotation{Key: key, Data: reader.AnnotationData{
			Key: key, ItemType: "annotation", ParentItem: atts[0].Key, AnnotationType: "highlight",
			AnnotationText: "texto", AnnotationColor: "#ffd400", AnnotationPageLabel: "1",
			AnnotationSortIndex: "0000" + string(rune('1'+i)), AnnotationPosition: `{"pageIndex":0,"rects":[]}`,
		}}
		if err := st.SaveAnnotation(ctx, a); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key)
	}
	return st, atts[0].Key, keys
}

func TestAnnotationMergePersistsAndSkips(t *testing.T) {
	st, att, keys := annotMergeFixture(t)
	ctx := context.Background()
	if err := st.SetAnnotationMerge(ctx, att, keys[:2], "g1"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAnnotationMerge(ctx, att, keys[2:], AnnotationMergeSkip); err != nil {
		t.Fatal(err)
	}
	got, err := st.AnnotationMerges(ctx, att)
	if err != nil {
		t.Fatal(err)
	}
	if got[keys[0]] != "g1" || got[keys[1]] != "g1" || got[keys[2]] != AnnotationMergeSkip {
		t.Fatalf("merges = %+v", got)
	}
	if err := st.SetAnnotationMerge(ctx, att, keys[:2], ""); err != nil {
		t.Fatal(err)
	}
	got, _ = st.AnnotationMerges(ctx, att)
	if _, ok := got[keys[0]]; ok {
		t.Fatalf("cleared merge still there: %+v", got)
	}
	if err := st.SetAnnotationMerge(ctx, att, []string{"NOPE0001"}, "g2"); err != nil {
		t.Fatal(err)
	}
}

func TestAnnotationMergeDroppedWithAnnotation(t *testing.T) {
	st, att, keys := annotMergeFixture(t)
	ctx := context.Background()
	if err := st.SetAnnotationMerge(ctx, att, keys[:2], "g1"); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteAnnotation(ctx, keys[0]); err != nil {
		t.Fatal(err)
	}
	got, err := st.AnnotationMerges(ctx, att)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got[keys[0]]; ok || got[keys[1]] != "g1" {
		t.Fatalf("merges after delete = %+v", got)
	}
}

func TestReaderAttachmentsSiblings(t *testing.T) {
	st, first, _ := annotMergeFixture(t)
	ctx := context.Background()
	parent, err := st.ReaderAttachments(ctx, first)
	if err != nil || len(parent) != 1 || parent[0].Key != first || parent[0].ContentType != "application/pdf" {
		t.Fatalf("attachments = %+v %v", parent, err)
	}
	pr, err := st.Query(`SELECT p.key AS key FROM items i JOIN items p ON p.id=i.parent WHERE i.key=?`, first)
	if err != nil || !pr.Next() {
		t.Fatalf("parent: %v", err)
	}
	parentKey := pr.Str("key")
	atts, err := st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "attachment", ParentItem: parentKey, Title: "EPUB", LinkMode: "imported_file", ContentType: "application/epub+zip", Filename: "b.epub"},
		{ItemType: "attachment", ParentItem: parentKey, Title: "nota", LinkMode: "imported_file", ContentType: "text/html", Filename: "c.html"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Exec(`INSERT INTO fulltext_doc(item, total_pages) VALUES((SELECT id FROM items WHERE key=?), 321)`, atts[0].Key); err != nil {
		t.Fatal(err)
	}
	list, err := st.ReaderAttachments(ctx, first)
	if err != nil || len(list) != 2 {
		t.Fatalf("siblings = %+v %v", list, err)
	}
	if list[0].Key != first || list[1].Key != atts[0].Key || list[1].Pages != 321 || list[1].Title != "EPUB" {
		t.Fatalf("siblings = %+v", list)
	}
}
