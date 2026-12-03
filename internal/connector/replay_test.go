package connector

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestReplaySaveWebpageItemWithPDFAndSnapshot(t *testing.T) {
	e := newTestEnv(t)

	resp, _ := e.postJSONFile("/connector/saveItems", "saveItems_article.json")
	expectStatus(t, resp, 201)

	resp, body := e.postJSONFile("/connector/getSelectedCollection", "saveItems_article.json")
	expectStatus(t, resp, 200)
	if !strings.Contains(string(body), `"filesEditable":true`) {
		t.Fatalf("expected filesEditable true, got %s", body)
	}

	pdf := readFixture(t, "test.pdf")
	metadata := readFixture(t, "metadata_saveAttachment.json")
	resp, _ = e.request(http.MethodPost, "/connector/saveAttachment?sessionID=sess-webpage-001", pdf, "application/pdf",
		map[string]string{"X-Metadata": string(metadata)})
	expectStatus(t, resp, 201)

	resp, _ = e.postJSONFile("/connector/saveSingleFile", "saveSingleFile_webpage.json")
	expectStatus(t, resp, 201)

	items := e.items()
	if len(items) != 3 {
		t.Fatalf("expected parent + pdf + snapshot, got %d items: %s", len(items), itemTitles(items))
	}
	parent := findItem(t, items, "The Political Economy of Coffee Trade in Andalusia")
	if parent.Data.ItemType != "journalArticle" {
		t.Fatalf("itemType = %q", parent.Data.ItemType)
	}
	if parent.Data.Field("DOI") != "10.1234/rea.2023.42.3" {
		t.Fatalf("DOI not preserved: %q", parent.Data.Field("DOI"))
	}
	if parent.Data.Field("publicationTitle") != "Revista de la Bruma" {
		t.Fatalf("publicationTitle not preserved")
	}
	if len(parent.Data.Creators) != 2 || parent.Data.Creators[0].LastName != "Elguera" {
		t.Fatalf("creators not preserved: %+v", parent.Data.Creators)
	}
	if len(parent.Data.Tags) != 2 || parent.Data.Tags[0].Tag != "coffee" || parent.Data.Tags[0].Type != 1 {
		t.Fatalf("automatic tags not preserved: %+v", parent.Data.Tags)
	}
	if len(parent.Data.Collections) != 1 || parent.Data.Collections[0] != e.coll2.Key {
		t.Fatalf("parent not filed into selected collection: %+v", parent.Data.Collections)
	}
	if _, ok := parent.Data.Extra["attachments"]; ok {
		t.Fatalf("connector attachments field should not be stored on the item")
	}
	if _, ok := parent.Data.Extra["id"]; ok {
		t.Fatalf("connector id should not be stored as a data field")
	}

	children := findChild(t, items, parent.Key)
	if len(children) != 2 {
		t.Fatalf("expected 2 children, got %d", len(children))
	}
	var pdfItem, snapshotItem Item
	for _, child := range children {
		switch child.Data.ContentType {
		case "application/pdf":
			pdfItem = child
		case "text/html":
			snapshotItem = child
		}
	}
	if pdfItem.Key == "" || pdfItem.Data.Title != "Full Text PDF" {
		t.Fatalf("pdf attachment not saved: %+v", pdfItem.Data)
	}
	if !strings.HasSuffix(pdfItem.Data.Filename, ".pdf") {
		t.Fatalf("pdf filename = %q", pdfItem.Data.Filename)
	}
	file, err := e.store.File(context.Background(), pdfItem.Key)
	if err != nil {
		t.Fatalf("stored pdf: %v", err)
	}
	if string(file.Data) != string(pdf) {
		t.Fatalf("stored pdf bytes differ (%d vs %d)", len(file.Data), len(pdf))
	}
	if file.ContentType != "application/pdf" {
		t.Fatalf("pdf content type = %q", file.ContentType)
	}
	if snapshotItem.Key == "" || !strings.HasSuffix(snapshotItem.Data.Filename, ".html") {
		t.Fatalf("snapshot attachment not saved: %+v", snapshotItem.Data)
	}
	snapshotFile, err := e.store.File(context.Background(), snapshotItem.Key)
	if err != nil {
		t.Fatalf("stored snapshot: %v", err)
	}
	if !strings.Contains(string(snapshotFile.Data), "Coffee prices hit a ten-year high") {
		t.Fatalf("snapshot bytes not stored")
	}
}

func TestReplaySaveSnapshotFlow(t *testing.T) {
	e := newTestEnv(t)

	resp, _ := e.postJSONFile("/connector/saveSnapshot", "saveSnapshot.json")
	expectStatus(t, resp, 201)

	resp, _ = e.postJSONFile("/connector/saveSingleFile", "saveSingleFile_snapshot.json")
	expectStatus(t, resp, 201)

	items := e.items()
	if len(items) != 2 {
		t.Fatalf("expected webpage + snapshot, got %s", itemTitles(items))
	}
	var parent Item
	for _, it := range items {
		if it.Data.ItemType == "webpage" {
			parent = it
		}
	}
	if parent.Key == "" {
		t.Fatalf("webpage item not saved: %s", itemTitles(items))
	}
	if parent.Data.Title != "Coffee prices hit a ten-year high" {
		t.Fatalf("title = %q", parent.Data.Title)
	}
	if parent.Data.URL != "https://www.example.com/news/coffee-prices" {
		t.Fatalf("url = %q", parent.Data.URL)
	}
	if parent.Data.AccessDate == "" {
		t.Fatalf("accessDate should be set")
	}
	if len(parent.Data.Collections) != 1 || parent.Data.Collections[0] != e.coll2.Key {
		t.Fatalf("collections = %+v", parent.Data.Collections)
	}
	children := findChild(t, items, parent.Key)
	if len(children) != 1 {
		t.Fatalf("expected single snapshot child, got %d", len(children))
	}
	if children[0].Data.ContentType != "text/html" {
		t.Fatalf("snapshot content type = %q", children[0].Data.ContentType)
	}
}

func TestReplayTranslatorNotesBecomeChildren(t *testing.T) {
	e := newTestEnv(t)
	resp, _ := e.postJSONFile("/connector/saveItems", "saveItems_with_note.json")
	expectStatus(t, resp, 201)
	items := e.items()
	parent := findItem(t, items, "Coffee and Cognition")
	children := findChild(t, items, parent.Key)
	if len(children) != 1 {
		t.Fatalf("expected one child note, got %d", len(children))
	}
	if children[0].Data.ItemType != ItemTypeNote || children[0].Data.Note != "<p>Randomized trial, n=120.</p>" {
		t.Fatalf("note child = %+v", children[0].Data)
	}
	if _, ok := parent.Data.Extra["notes"]; ok {
		t.Fatalf("notes should not remain as a data field")
	}
}

func TestReplayMultipleItemsAndChildAttachments(t *testing.T) {
	e := newTestEnv(t)

	resp, _ := e.postJSONFile("/connector/saveItems", "saveItems_multiple.json")
	expectStatus(t, resp, 201)

	pdf := readFixture(t, "test.pdf")
	metadata := readFixture(t, "metadata_saveAttachment_second.json")
	resp, _ = e.request(http.MethodPost, "/connector/saveAttachment?sessionID="+fixtureSessionID(t, "saveItems_multiple.json"), pdf, "application/pdf",
		map[string]string{"X-Metadata": string(metadata)})
	expectStatus(t, resp, 201)

	items := e.items()
	if len(items) != 3 {
		t.Fatalf("expected 2 parents + 1 attachment, got %s", itemTitles(items))
	}
	book := findItem(t, items, "Coffee in the Atlantic World")
	article := findItem(t, items, "Caravans of Beans")
	if len(findChild(t, items, book.Key)) != 0 {
		t.Fatalf("book should have no children")
	}
	children := findChild(t, items, article.Key)
	if len(children) != 1 {
		t.Fatalf("article children = %d", len(children))
	}
	if children[0].Data.Title != "Caravans of Beans - Full Text PDF" {
		t.Fatalf("attachment title = %q", children[0].Data.Title)
	}
	if children[0].Data.ContentType != "application/pdf" {
		t.Fatalf("attachment content type = %q", children[0].Data.ContentType)
	}
}

func TestReplayUpdateSessionChangesCollectionTagsAndNote(t *testing.T) {
	e := newTestEnv(t)

	resp, _ := e.postJSONFile("/connector/saveItems", "saveItems_article.json")
	expectStatus(t, resp, 201)

	pdf := readFixture(t, "test.pdf")
	metadata := readFixture(t, "metadata_saveAttachment.json")
	resp, _ = e.request(http.MethodPost, "/connector/saveAttachment?sessionID=sess-webpage-001", pdf, "application/pdf",
		map[string]string{"X-Metadata": string(metadata)})
	expectStatus(t, resp, 201)

	resp, body := e.postJSONFile("/connector/updateSession", "updateSession_tags_note.json")
	expectStatus(t, resp, 200)
	if strings.TrimSpace(string(body)) != "{}" {
		t.Fatalf("updateSession body = %s", body)
	}

	items := e.items()
	parent := findItem(t, items, "The Political Economy of Coffee Trade in Andalusia")
	if len(parent.Data.Collections) != 1 || parent.Data.Collections[0] != e.coll1.Key {
		t.Fatalf("item not moved to Collection One: %+v", parent.Data.Collections)
	}
	if len(parent.Data.Tags) != 4 {
		t.Fatalf("tags = %+v", parent.Data.Tags)
	}
	if parent.Data.Tags[0].Tag != "coffee" || parent.Data.Tags[0].Type != 1 {
		t.Fatalf("automatic tags should be kept first: %+v", parent.Data.Tags)
	}
	if parent.Data.Tags[2].Tag != "A" || parent.Data.Tags[3].Tag != "B" {
		t.Fatalf("manual tags not applied: %+v", parent.Data.Tags)
	}
	var note *Item
	for i := range items {
		if items[i].Data.ItemType == ItemTypeNote {
			note = &items[i]
		}
	}
	if note == nil {
		t.Fatalf("child note not created")
	}
	if note.Data.Note != "Test note" || note.Data.ParentItem != parent.Key {
		t.Fatalf("note = %+v", note.Data)
	}

	resp, _ = e.postJSONFile("/connector/updateSession", "updateSession_array_tags.json")
	expectStatus(t, resp, 200)

	items = e.items()
	parent = findItem(t, items, "The Political Economy of Coffee Trade in Andalusia")
	if parent.Data.Collections[0] != e.coll2.Key {
		t.Fatalf("item not moved back to Collection Two: %+v", parent.Data.Collections)
	}
	if len(parent.Data.Tags) != 5 {
		t.Fatalf("array tags not applied: %+v", parent.Data.Tags)
	}
	for _, it := range items {
		if it.Data.ItemType == ItemTypeNote {
			t.Fatalf("erasing the note should delete it: %+v", it.Data)
		}
	}
	if len(findChild(t, items, parent.Key)) != 1 {
		t.Fatalf("attachment should survive session update")
	}
}

func TestReadOnlyLibraryIsRejected(t *testing.T) {
	store := NewMemoryStore(Library{ID: 1, Type: LibraryTypeUser, Name: "My Library", Editable: false, FilesEditable: false})
	sel := &StaticSelection{store: store}
	_ = sel.SelectTarget(context.Background(), "L1")
	srv, err := New(Config{Store: store, Selection: sel})
	if err != nil {
		t.Fatal(err)
	}
	e := &testEnv{t: t, srv: srv, store: store, sel: sel}
	ts := newLocalServer(t, srv)
	e.ts = ts

	resp, body := e.postJSONFile("/connector/saveItems", "saveItems_article.json")
	expectStatus(t, resp, 500)
	expectContains(t, body, `"libraryEditable":false`)
}

func itemTitles(items []Item) string {
	titles := make([]string, 0, len(items))
	for _, it := range items {
		titles = append(titles, it.Data.ItemType+":"+it.Data.Title)
	}
	return strings.Join(titles, ", ")
}

func marshalJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
