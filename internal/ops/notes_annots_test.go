package ops

import (
	"context"
	"slices"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/store"
)

func seedNotesAnnotsStore(t *testing.T, st *store.Store) (collKey string) {
	t.Helper()
	ctx := context.Background()
	collID, err := st.CreateCollectionIn(1, "Reading Notes", 0)
	if err != nil {
		t.Fatalf("CreateCollectionIn: %v", err)
	}
	_, collKey, err = st.CollectionRef(collID)
	if err != nil {
		t.Fatalf("CollectionRef: %v", err)
	}
	items := []connector.ItemData{
		{
			Key:         "BOOK0001",
			ItemType:    "book",
			Title:       "Ficciones",
			Collections: []string{collKey},
		},
		{
			Key:         "ATT00001",
			ItemType:    "attachment",
			ParentItem:  "BOOK0001",
			Title:       "ficciones.pdf",
			ContentType: "application/pdf",
			LinkMode:    "imported_url",
		},
		{
			Key:      "BOOK0002",
			ItemType: "book",
			Title:    "No Attachments Book",
		},
	}
	if _, err := st.SaveItems(ctx, 1, items); err != nil {
		t.Fatalf("SaveItems: %v", err)
	}
	return collKey
}

func TestNotesAnnotsActionsRegistered(t *testing.T) {
	reg := NewRegistry()
	pairs := []struct {
		name string
		mcp  string
		acc  Access
	}{
		{"note.list", "list_notes", AccessRead},
		{"note.get", "get_note", AccessRead},
		{"note.create", "create_note", AccessWrite},
		{"note.update", "update_note", AccessWrite},
		{"note.backlinks", "get_note_backlinks", AccessRead},
		{"annotation.list", "get_annotations", AccessRead},
		{"annotation.create", "create_annotation", AccessWrite},
		{"annotation.update", "update_annotation", AccessWrite},
		{"annotation.delete", "delete_annotation", AccessWrite},
	}
	for _, p := range pairs {
		a, ok := reg.Get(p.name)
		if !ok {
			t.Fatalf("missing action %s", p.name)
		}
		if a.MCPName != p.mcp || a.Access != p.acc {
			t.Fatalf("action %s = (%s, %s), want (%s, %s)", p.name, a.MCPName, a.Access, p.mcp, p.acc)
		}
		if _, ok := reg.GetByMCP(p.mcp); !ok {
			t.Fatalf("missing MCP name %s", p.mcp)
		}
	}
}

func TestNoteActionsAndBacklinks(t *testing.T) {
	reg, env, _ := newOrgTestEnv(t)
	collKey := seedNotesAnnotsStore(t, env.Store)

	// Cannot specify both parentKey and collectionKey
	execActionErr(t, reg, env, "note.create", map[string]any{
		"parentKey":     "BOOK0001",
		"collectionKey": collKey,
		"html":          "<p>bad</p>",
	}, ErrInvalidInput)

	// Create child note
	resChild := execOrgAction(t, reg, env, "note.create", map[string]any{
		"parentKey": "BOOK0001",
		"html":      `<p>Summary of Ficciones</p>`,
	})
	var childNote noteDTO
	decodeResultData(t, resChild, &childNote)
	if childNote.Key == "" || childNote.ParentKey != "BOOK0001" || childNote.Title != "Summary of Ficciones" {
		t.Fatalf("childNote = %+v", childNote)
	}
	if !resChild.Changes.LibraryDirty || !resChild.Changes.NotesChanged ||
		!slices.Contains(resChild.Changes.ItemKeys, childNote.Key) ||
		!slices.Contains(resChild.Changes.ItemKeys, "BOOK0001") {
		t.Fatalf("childNote changes = %+v", resChild.Changes)
	}

	// Create collection note
	resColl := execOrgAction(t, reg, env, "create_note", map[string]any{
		"collectionKey": collKey,
		"html":          `<h1>Standalone</h1><p>Links to <a href="gotero://item/BOOK0001">Ficciones</a></p>`,
	})
	var collNote noteDTO
	decodeResultData(t, resColl, &collNote)
	if collNote.Key == "" || collNote.ParentKey != "" || collNote.Title != "Standalone" {
		t.Fatalf("collNote = %+v", collNote)
	}
	if !resColl.Changes.LibraryDirty || !resColl.Changes.NotesChanged || !slices.Equal(resColl.Changes.CollectionKeys, []string{collKey}) {
		t.Fatalf("collNote changes = %+v", resColl.Changes)
	}

	// Get note & error cases
	var gotNote noteDTO
	decodeResultData(t, execOrgAction(t, reg, env, "note.get", map[string]any{"key": childNote.Key}), &gotNote)
	if gotNote.HTML != `<p>Summary of Ficciones</p>` || gotNote.ParentKey != "BOOK0001" {
		t.Fatalf("gotNote = %+v", gotNote)
	}
	execActionErr(t, reg, env, "note.get", map[string]any{"key": "BOOK0001"}, ErrNotFound)
	execActionErr(t, reg, env, "note.get", map[string]any{"key": "MISSING1"}, ErrNotFound)

	// List notes (all + query)
	var listOut struct {
		Notes []noteSummaryDTO `json:"notes"`
	}
	decodeResultData(t, execOrgAction(t, reg, env, "note.list", nil), &listOut)
	if len(listOut.Notes) != 2 {
		t.Fatalf("notes = %+v", listOut.Notes)
	}
	decodeResultData(t, execOrgAction(t, reg, env, "list_notes", map[string]any{"query": "Standalone", "limit": 10}), &listOut)
	if len(listOut.Notes) != 1 || listOut.Notes[0].Key != collNote.Key {
		t.Fatalf("filtered notes = %+v", listOut.Notes)
	}

	// Backlinks before update
	var blOut struct {
		Key       string           `json:"key"`
		Backlinks []noteSummaryDTO `json:"backlinks"`
	}
	decodeResultData(t, execOrgAction(t, reg, env, "note.backlinks", map[string]any{"key": "BOOK0001"}), &blOut)
	if blOut.Key != "BOOK0001" || len(blOut.Backlinks) != 1 || blOut.Backlinks[0].Key != collNote.Key {
		t.Fatalf("backlinks = %+v", blOut)
	}

	// Update note
	newHTML := `<p>Updated link <a href="gotero://item/BOOK0002">Other</a></p>`
	resUpd := execOrgAction(t, reg, env, "note.update", map[string]any{"key": collNote.Key, "html": newHTML})
	var updNote noteDTO
	decodeResultData(t, resUpd, &updNote)
	if updNote.Title != "Updated link Other" || updNote.HTML != newHTML {
		t.Fatalf("updNote = %+v", updNote)
	}
	if !resUpd.Changes.LibraryDirty || !resUpd.Changes.NotesChanged || !slices.Equal(resUpd.Changes.ItemKeys, []string{collNote.Key}) {
		t.Fatalf("updNote changes = %+v", resUpd.Changes)
	}

	// Backlinks reflect update
	decodeResultData(t, execOrgAction(t, reg, env, "get_note_backlinks", map[string]any{"key": "BOOK0001"}), &blOut)
	if len(blOut.Backlinks) != 0 {
		t.Fatalf("expected 0 backlinks on BOOK0001, got %+v", blOut.Backlinks)
	}
	decodeResultData(t, execOrgAction(t, reg, env, "get_note_backlinks", map[string]any{"key": "BOOK0002"}), &blOut)
	if len(blOut.Backlinks) != 1 || blOut.Backlinks[0].Key != collNote.Key {
		t.Fatalf("expected backlink on BOOK0002, got %+v", blOut)
	}
}

func TestAnnotationActions(t *testing.T) {
	reg, env, _ := newOrgTestEnv(t)
	seedNotesAnnotsStore(t, env.Store)

	// Validation checks on create
	execActionErr(t, reg, env, "annotation.create", map[string]any{"attachmentKey": "BOOK0001"}, ErrInvalidInput)
	execActionErr(t, reg, env, "annotation.create", map[string]any{"attachmentKey": "MISSING1"}, ErrNotFound)
	execActionErr(t, reg, env, "annotation.create", map[string]any{"attachmentKey": "ATT00001", "type": "bogus"}, ErrInvalidInput)
	execActionErr(t, reg, env, "annotation.create", map[string]any{"attachmentKey": "ATT00001", "position": "not-json"}, ErrInvalidInput)

	// Create annotation with position object
	resCreate := execOrgAction(t, reg, env, "annotation.create", map[string]any{
		"attachmentKey": "ATT00001",
		"text":          "The Library of Babel",
		"comment":       "First quote",
		"pageLabel":     "12",
		"position":      map[string]any{"pageIndex": 11, "rects": [][]float64{{10, 20, 30, 40}}},
	})
	var created struct {
		Key           string `json:"key"`
		Type          string `json:"type"`
		Text          string `json:"text"`
		Comment       string `json:"comment"`
		Color         string `json:"color"`
		PageLabel     string `json:"pageLabel"`
		AttachmentKey string `json:"attachmentKey"`
		Position      string `json:"position"`
	}
	decodeResultData(t, resCreate, &created)
	if len(created.Key) != 8 || created.Type != "highlight" || created.Color != "#ffd400" || created.AttachmentKey != "ATT00001" {
		t.Fatalf("created = %+v", created)
	}
	for i := 0; i < len(created.Key); i++ {
		if !strings.ContainsRune("23456789ABCDEFGHIJKLMNPQRSTUVWXYZ", rune(created.Key[i])) {
			t.Fatalf("invalid Zotero key char in %q", created.Key)
		}
	}
	if !resCreate.Changes.LibraryDirty || !slices.Equal(resCreate.Changes.AnnotationsKeys, []string{"ATT00001"}) {
		t.Fatalf("create changes = %+v", resCreate.Changes)
	}

	// List via parent item key and via attachment key
	for _, key := range []string{"BOOK0001", "ATT00001"} {
		var listOut struct {
			Annotations []annotationDTO `json:"annotations"`
		}
		decodeResultData(t, execOrgAction(t, reg, env, "get_annotations", map[string]any{"key": key}), &listOut)
		if len(listOut.Annotations) != 1 || listOut.Annotations[0].Key != created.Key || listOut.Annotations[0].AttachmentKey != "ATT00001" {
			t.Fatalf("annotations(%s) = %+v", key, listOut.Annotations)
		}
	}

	// Item with no attachments returns empty slice
	var emptyOut struct {
		Annotations []annotationDTO `json:"annotations"`
	}
	decodeResultData(t, execOrgAction(t, reg, env, "annotation.list", map[string]any{"key": "BOOK0002"}), &emptyOut)
	if len(emptyOut.Annotations) != 0 {
		t.Fatalf("expected empty annotations, got %+v", emptyOut.Annotations)
	}

	// Partial update preserves existing text & pageLabel
	resUpd := execOrgAction(t, reg, env, "annotation.update", map[string]any{
		"key":     created.Key,
		"comment": "Revised note",
		"color":   "#ff6666",
	})
	var updated annotationDTO
	decodeResultData(t, resUpd, &updated)
	if updated.Text != "The Library of Babel" || updated.Comment != "Revised note" || updated.Color != "#ff6666" || updated.PageLabel != "12" {
		t.Fatalf("updated = %+v", updated)
	}
	if !resUpd.Changes.LibraryDirty || !slices.Equal(resUpd.Changes.AnnotationsKeys, []string{"ATT00001"}) {
		t.Fatalf("update changes = %+v", resUpd.Changes)
	}

	// Update nonexistent annotation
	execActionErr(t, reg, env, "annotation.update", map[string]any{"key": "MISSING1", "comment": "x"}, ErrNotFound)

	// Delete annotation
	resDel := execOrgAction(t, reg, env, "annotation.delete", map[string]any{"key": created.Key})
	if !resDel.Changes.LibraryDirty || !slices.Equal(resDel.Changes.AnnotationsKeys, []string{"ATT00001"}) {
		t.Fatalf("delete changes = %+v", resDel.Changes)
	}
	execActionErr(t, reg, env, "annotation.delete", map[string]any{"key": created.Key}, ErrNotFound)

	decodeResultData(t, execOrgAction(t, reg, env, "annotation.list", map[string]any{"key": "ATT00001"}), &emptyOut)
	if len(emptyOut.Annotations) != 0 {
		t.Fatalf("expected empty annotations after delete, got %+v", emptyOut.Annotations)
	}
}
