package ops

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gotero/internal/store"
)

func newTestEnv(t *testing.T) (*Registry, *Env, *store.Store, *[]ChangeSet) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var changes []ChangeSet
	env := &Env{
		Store: st,
		OnChange: func(cs ChangeSet) {
			changes = append(changes, cs)
		},
	}
	reg := NewRegistry()
	return reg, env, st, &changes
}

func execAction(t *testing.T, reg *Registry, env *Env, name string, args any) Result {
	t.Helper()
	var raw json.RawMessage
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			t.Fatalf("marshal args for %s: %v", name, err)
		}
		raw = b
	}
	res, err := reg.Execute(context.Background(), env, name, raw)
	if err != nil {
		t.Fatalf("execute %s: %v", name, err)
	}
	return res
}

func execExpectErr(t *testing.T, reg *Registry, env *Env, name string, args any, target error) {
	t.Helper()
	var raw json.RawMessage
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			t.Fatalf("marshal args for %s: %v", name, err)
		}
		raw = b
	}
	_, err := reg.Execute(context.Background(), env, name, raw)
	if !errors.Is(err, target) {
		t.Fatalf("execute %s: got err=%v, want errors.Is(_, %v)", name, err, target)
	}
}

func toMap(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return m
}

func TestAllReadAndItemActionsRegistered(t *testing.T) {
	reg := NewRegistry()
	expected := []struct {
		name   string
		mcp    string
		access Access
	}{
		{"item.search", "search_items", AccessRead},
		{"item.get", "get_item", AccessRead},
		{"item.fulltext", "get_item_fulltext", AccessRead},
		{"item.list", "list_items", AccessRead},
		{"library.stats", "get_library_stats", AccessRead},
		{"item.create", "create_item", AccessWrite},
		{"item.update", "update_item", AccessWrite},
		{"item.duplicate", "duplicate_item", AccessWrite},
		{"item.trash", "trash_items", AccessWrite},
		{"item.restore", "restore_items", AccessWrite},
		{"item.erase", "erase_items", AccessDestructive},
		{"trash.empty", "empty_trash", AccessDestructive},
		{"attachment.add", "add_attachment", AccessWrite},
		{"attachment.rename", "rename_attachment", AccessWrite},
		{"item.related.list", "list_related_items", AccessRead},
		{"item.related.add", "add_related_items", AccessWrite},
		{"item.related.remove", "remove_related_items", AccessWrite},
		{"item.duplicates", "find_duplicates", AccessRead},
		{"item.merge", "merge_items", AccessWrite},
		{"item.reindex", "reindex_item", AccessWrite},
	}
	for _, tc := range expected {
		a, ok := reg.Get(tc.name)
		if !ok {
			t.Fatalf("missing action %s", tc.name)
		}
		if a.MCPName != tc.mcp || a.Access != tc.access {
			t.Fatalf("action %s = (%s, %s), want (%s, %s)", tc.name, a.MCPName, a.Access, tc.mcp, tc.access)
		}
		if _, ok := reg.GetByMCP(tc.mcp); !ok {
			t.Fatalf("missing MCP action %s", tc.mcp)
		}
	}
}

func TestItemsCRUDAndReadActions(t *testing.T) {
	reg, env, st, changes := newTestEnv(t)

	// Create a collection for testing collectionKey assignment.
	collID, err := st.CreateCollection("Machine Learning", 0)
	if err != nil {
		t.Fatalf("create collection: %v", err)
	}
	_, collKey, err := st.CollectionRef(collID)
	if err != nil {
		t.Fatalf("collection ref: %v", err)
	}

	// 1. item.create (invalid inputs & valid creation)
	execExpectErr(t, reg, env, "item.create", map[string]any{"itemType": "notAType"}, ErrInvalidInput)
	execExpectErr(t, reg, env, "item.create", map[string]any{"itemType": "attachment"}, ErrInvalidInput)
	execExpectErr(t, reg, env, "item.create", map[string]any{"itemType": "book", "collectionKey": "NOPE0000"}, ErrNotFound)

	resCreate := execAction(t, reg, env, "item.create", map[string]any{
		"itemType": "journalArticle",
		"title":    "Attention Is All You Need",
		"fields": map[string]any{
			"date":             "2017",
			"DOI":              "10.5555/3295222.3295349",
			"publicationTitle": "NeurIPS",
			"abstractNote":     "Transformers rely on attention.",
		},
		"creators": []any{
			map[string]any{"creatorType": "author", "firstName": "Ashish", "lastName": "Vaswani"},
			"Shazeer, Noam",
		},
		"tags":          []string{"transformer", "nlp"},
		"collectionKey": collKey,
	})
	detail, ok := resCreate.Data.(*ItemDetail)
	if !ok {
		t.Fatalf("create result type = %T", resCreate.Data)
	}
	k1 := detail.Key
	if k1 == "" || detail.ItemType != "journalArticle" || detail.Title != "Attention Is All You Need" {
		t.Fatalf("unexpected created detail: %+v", detail)
	}
	if detail.Abstract != "Transformers rely on attention." || detail.Fields["DOI"] != "10.5555/3295222.3295349" {
		t.Fatalf("unexpected fields/abstract: %+v", detail)
	}
	if len(detail.Creators) != 2 || detail.Creators[0] != "Vaswani, Ashish" || detail.Creators[1] != "Shazeer, Noam" {
		t.Fatalf("unexpected creators: %+v", detail.Creators)
	}
	if !slices.Equal(detail.Collections, []string{collKey}) {
		t.Fatalf("unexpected collections: %+v", detail.Collections)
	}
	if !resCreate.Changes.LibraryDirty || !resCreate.Changes.AutoBibDirty || !slices.Equal(resCreate.Changes.ItemKeys, []string{k1}) {
		t.Fatalf("unexpected create changeset: %+v", resCreate.Changes)
	}

	// Verify 100% JSON compatibility on item.get
	execExpectErr(t, reg, env, "item.get", map[string]any{"key": "MISSING1"}, ErrNotFound)
	resGet := execAction(t, reg, env, "get_item", map[string]any{"key": k1})
	gotJSON := toMap(t, resGet.Data)
	for _, field := range []string{"key", "itemType", "title", "creators", "date", "abstract", "fields", "tags", "collections", "attachments"} {
		if _, exists := gotJSON[field]; !exists {
			t.Fatalf("get_item JSON missing %q: %+v", field, gotJSON)
		}
	}

	// 2. item.update (partial update keeps existing creators/tags, then type change & clear tags)
	execExpectErr(t, reg, env, "item.update", map[string]any{"key": "MISSING1", "fields": map[string]string{"title": "X"}}, ErrNotFound)
	resUpd := execAction(t, reg, env, "item.update", map[string]any{
		"key":    k1,
		"fields": map[string]string{"volume": "30"},
	})
	upd := resUpd.Data.(*ItemDetail)
	if upd.Fields["volume"] != "30" || len(upd.Tags) != 2 || len(upd.Creators) != 2 {
		t.Fatalf("partial update lost existing metadata: %+v", upd)
	}
	if !resUpd.Changes.LibraryDirty || !resUpd.Changes.AutoBibDirty || !slices.Equal(resUpd.Changes.ItemKeys, []string{k1}) {
		t.Fatalf("unexpected update changeset: %+v", resUpd.Changes)
	}

	resUpd2 := execAction(t, reg, env, "item.update", map[string]any{
		"key":      k1,
		"itemType": "conferencePaper",
		"tags":     []string{"attention"},
	})
	upd2 := resUpd2.Data.(*ItemDetail)
	if upd2.ItemType != "conferencePaper" || !slices.Equal(upd2.Tags, []string{"attention"}) {
		t.Fatalf("type/tag update failed: %+v", upd2)
	}

	// 3. attachment.add (imported + linked + standalone) & attachment.rename
	tmpDir := t.TempDir()
	srcPDF := filepath.Join(tmpDir, "paper.pdf")
	if err := os.WriteFile(srcPDF, []byte("%PDF-1.4\nhello"), 0o644); err != nil {
		t.Fatal(err)
	}
	execExpectErr(t, reg, env, "attachment.add", map[string]any{"parentKey": k1, "path": filepath.Join(tmpDir, "missing.pdf")}, ErrNotFound)

	resAtt := execAction(t, reg, env, "attachment.add", map[string]any{
		"parentKey": k1,
		"path":      srcPDF,
		"link":      false,
	})
	attMap := toMap(t, resAtt.Data)
	attKey := attMap["key"].(string)
	if attMap["parentKey"] != k1 || attMap["link"] != false {
		t.Fatalf("unexpected attachment.add result: %+v", attMap)
	}
	if !resAtt.Changes.LibraryDirty || !slices.Equal(resAtt.Changes.ItemKeys, []string{k1}) || !slices.Equal(resAtt.Changes.AttachmentKeys, []string{attKey}) {
		t.Fatalf("unexpected attachment.add changeset: %+v", resAtt.Changes)
	}

	// Standalone attachment
	resStandalone := execAction(t, reg, env, "attachment.add", map[string]any{
		"path": srcPDF,
		"link": true,
	})
	saMap := toMap(t, resStandalone.Data)
	saKey := saMap["key"].(string)
	if saKey == "" || saMap["parentKey"] != "" || saMap["link"] != true {
		t.Fatalf("unexpected standalone attachment.add: %+v", saMap)
	}
	if !resStandalone.Changes.LibraryDirty || len(resStandalone.Changes.ItemKeys) != 0 || !slices.Equal(resStandalone.Changes.AttachmentKeys, []string{saKey}) {
		t.Fatalf("unexpected standalone changeset: %+v", resStandalone.Changes)
	}

	// Rename imported attachment
	resRen := execAction(t, reg, env, "attachment.rename", map[string]any{
		"key":  attKey,
		"name": "vaswani2017",
	})
	renMap := toMap(t, resRen.Data)
	if renMap["key"] != attKey || renMap["name"] != "vaswani2017.pdf" {
		t.Fatalf("unexpected attachment.rename result: %+v", renMap)
	}
	if !resRen.Changes.LibraryDirty || !slices.Equal(resRen.Changes.AttachmentKeys, []string{attKey}) {
		t.Fatalf("unexpected rename changeset: %+v", resRen.Changes)
	}

	// 4. Fulltext, Reindex, and Search deduplication by topItem
	attID, err := st.ItemIDByKey(1, attKey)
	if err != nil || attID == 0 {
		t.Fatalf("attID lookup: %d %v", attID, err)
	}
	fullText := "Scaled dot-product attention is computed in parallel across multiple heads."
	if err := st.SetItemFullText(attID, fullText); err != nil {
		t.Fatalf("SetItemFullText: %v", err)
	}

	resReindex := execAction(t, reg, env, "item.reindex", map[string]any{"key": k1})
	reindexMap := toMap(t, resReindex.Data)
	if reindexMap["key"] != k1 {
		t.Fatalf("unexpected reindex result: %+v", reindexMap)
	}
	if !slices.Equal(resReindex.Changes.ItemKeys, []string{k1}) {
		t.Fatalf("unexpected reindex changeset: %+v", resReindex.Changes)
	}

	resFT := execAction(t, reg, env, "item.fulltext", map[string]any{"key": k1, "offset": 7, "length": 11})
	ftMap := toMap(t, resFT.Data)
	if ftMap["key"] != k1 || ftMap["text"] != "dot-product" || int(ftMap["offset"].(float64)) != 7 || int(ftMap["length"].(float64)) != 11 || int(ftMap["nextOffset"].(float64)) != 18 || int(ftMap["total"].(float64)) != len([]rune(fullText)) {
		t.Fatalf("unexpected fulltext response: %+v", ftMap)
	}

	resSearch := execAction(t, reg, env, "item.search", map[string]any{"query": "parallel", "limit": 10})
	searchMap := toMap(t, resSearch.Data)
	items := searchMap["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["key"] != k1 {
		t.Fatalf("search should return parent item %s, got %+v", k1, items)
	}

	// 5. item.duplicate
	resDup := execAction(t, reg, env, "item.duplicate", map[string]any{"key": k1})
	dup := resDup.Data.(*ItemDetail)
	k2 := dup.Key
	if k2 == "" || k2 == k1 || dup.Title != upd2.Title {
		t.Fatalf("unexpected duplicate: %+v", dup)
	}
	if !resDup.Changes.LibraryDirty || !resDup.Changes.AutoBibDirty || !slices.Equal(resDup.Changes.ItemKeys, []string{k2}) {
		t.Fatalf("unexpected duplicate changeset: %+v", resDup.Changes)
	}

	// 6. item.list & library.stats
	execExpectErr(t, reg, env, "item.list", map[string]any{"scope": "invalid"}, ErrInvalidInput)
	execExpectErr(t, reg, env, "item.list", map[string]any{"sort": "invalid"}, ErrInvalidInput)

	resListAll := execAction(t, reg, env, "item.list", map[string]any{"scope": "all", "sort": "creator", "desc": true, "limit": 10})
	listAll := toMap(t, resListAll.Data)["items"].([]any)
	if len(listAll) != 3 { // k1, k2, and standalone attachment saKey
		t.Fatalf("expected 3 listable items in all, got %d: %+v", len(listAll), listAll)
	}

	resListUnfiled := execAction(t, reg, env, "item.list", map[string]any{"scope": "unfiled", "sort": "modified"})
	listUnfiled := toMap(t, resListUnfiled.Data)["items"].([]any)
	if len(listUnfiled) != 2 { // k2 and saKey (k1 is in collKey)
		t.Fatalf("expected 2 unfiled items, got %d: %+v", len(listUnfiled), listUnfiled)
	}

	resStats := execAction(t, reg, env, "library.stats", nil)
	stats := toMap(t, resStats.Data)
	if int(stats["items"].(float64)) != 2 || int(stats["attachments"].(float64)) != 2 || int(stats["collections"].(float64)) != 1 || int(stats["tags"].(float64)) != 1 || int(stats["all"].(float64)) != 3 || int(stats["unfiled"].(float64)) != 2 || int(stats["trash"].(float64)) != 0 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	// 7. item.related.*
	execExpectErr(t, reg, env, "item.related.add", map[string]any{"key": k1, "relatedKey": k1}, ErrInvalidInput)
	resRelAdd := execAction(t, reg, env, "item.related.add", map[string]any{"key": k1, "relatedKey": k2})
	if !resRelAdd.Changes.LibraryDirty || !slices.Equal(resRelAdd.Changes.ItemKeys, []string{k1, k2}) {
		t.Fatalf("unexpected related.add changeset: %+v", resRelAdd.Changes)
	}
	resRelList := execAction(t, reg, env, "item.related.list", map[string]any{"key": k1})
	relList := toMap(t, resRelList.Data)["related"].([]any)
	if len(relList) != 1 || relList[0].(map[string]any)["key"] != k2 {
		t.Fatalf("unexpected related.list: %+v", relList)
	}
	resRelRem := execAction(t, reg, env, "item.related.remove", map[string]any{"key": k1, "relatedKey": k2})
	if !resRelRem.Changes.LibraryDirty || !slices.Equal(resRelRem.Changes.ItemKeys, []string{k1, k2}) {
		t.Fatalf("unexpected related.remove changeset: %+v", resRelRem.Changes)
	}
	resRelList2 := execAction(t, reg, env, "item.related.list", map[string]any{"key": k1})
	if len(toMap(t, resRelList2.Data)["related"].([]any)) != 0 {
		t.Fatalf("related.list should be empty after remove")
	}

	// 8. item.duplicates & item.merge
	resDups := execAction(t, reg, env, "item.duplicates", nil)
	groups := toMap(t, resDups.Data)["groups"].([]any)
	if len(groups) != 1 || len(groups[0].([]any)) != 2 {
		t.Fatalf("expected 1 duplicate group of size 2, got %+v", groups)
	}

	resMerge := execAction(t, reg, env, "item.merge", map[string]any{
		"masterKey": k1,
		"otherKeys": []string{k2},
		"fields":    map[string]string{"title": "Attention Is All You Need (Merged)"},
	})
	merged := resMerge.Data.(*ItemDetail)
	if merged.Key != k1 || merged.Title != "Attention Is All You Need (Merged)" {
		t.Fatalf("unexpected merged item: %+v", merged)
	}
	if !resMerge.Changes.LibraryDirty || !resMerge.Changes.AutoBibDirty || !slices.Equal(resMerge.Changes.ItemKeys, []string{k1, k2}) {
		t.Fatalf("unexpected merge changeset: %+v", resMerge.Changes)
	}

	// 9. item.restore, item.trash, item.erase, trash.empty
	// k2 was trashed by merge; restore it, then trash saKey and k2, verify confirm guards
	resRestore := execAction(t, reg, env, "item.restore", map[string]any{"keys": []string{k2}})
	if int(toMap(t, resRestore.Data)["restored"].(float64)) != 1 {
		t.Fatalf("expected restored=1, got %+v", resRestore.Data)
	}
	if !resRestore.Changes.LibraryDirty || !resRestore.Changes.AutoBibDirty || !slices.Equal(resRestore.Changes.ItemKeys, []string{k2}) {
		t.Fatalf("unexpected restore changeset: %+v", resRestore.Changes)
	}

	resTrash := execAction(t, reg, env, "item.trash", map[string]any{"keys": []string{k2, saKey}})
	if int(toMap(t, resTrash.Data)["trashed"].(float64)) != 2 {
		t.Fatalf("expected trashed=2, got %+v", resTrash.Data)
	}
	if !resTrash.Changes.LibraryDirty || !resTrash.Changes.AutoBibDirty || !slices.Equal(resTrash.Changes.ItemKeys, []string{k2, saKey}) {
		t.Fatalf("unexpected trash changeset: %+v", resTrash.Changes)
	}

	resListTrash := execAction(t, reg, env, "item.list", map[string]any{"scope": "trash"})
	if len(toMap(t, resListTrash.Data)["items"].([]any)) != 2 {
		t.Fatalf("expected 2 items in trash, got %+v", resListTrash.Data)
	}

	// Destructive confirmation required
	execExpectErr(t, reg, env, "item.erase", map[string]any{"keys": []string{k2}, "confirm": false}, ErrConfirmationRequired)
	execExpectErr(t, reg, env, "trash.empty", map[string]any{"confirm": false}, ErrConfirmationRequired)

	// Erase k2 permanently
	resErase := execAction(t, reg, env, "item.erase", map[string]any{"keys": []string{k2}, "confirm": true})
	if int(toMap(t, resErase.Data)["erased"].(float64)) != 1 {
		t.Fatalf("expected erased=1, got %+v", resErase.Data)
	}
	if !resErase.Changes.LibraryDirty || !resErase.Changes.AutoBibDirty || !slices.Equal(resErase.Changes.ItemKeys, []string{k2}) {
		t.Fatalf("unexpected erase changeset: %+v", resErase.Changes)
	}
	execExpectErr(t, reg, env, "item.get", map[string]any{"key": k2}, ErrNotFound)

	// Empty remaining trash (saKey)
	resEmpty := execAction(t, reg, env, "trash.empty", map[string]any{"confirm": true})
	if int(toMap(t, resEmpty.Data)["emptied"].(float64)) != 1 {
		t.Fatalf("expected emptied=1, got %+v", resEmpty.Data)
	}
	if !resEmpty.Changes.LibraryDirty || !resEmpty.Changes.AutoBibDirty {
		t.Fatalf("unexpected empty_trash changeset: %+v", resEmpty.Changes)
	}
	execExpectErr(t, reg, env, "item.get", map[string]any{"key": saKey}, ErrNotFound)

	if len(*changes) == 0 {
		t.Fatal("expected OnChange callbacks to be invoked")
	}
}

func TestItemsEdgeCases(t *testing.T) {
	reg, env, _, _ := newTestEnv(t)

	// Empty search & empty duplicates return empty slices (not null)
	sRes := execAction(t, reg, env, "item.search", map[string]any{"query": ""})
	if len(toMap(t, sRes.Data)["items"].([]any)) != 0 {
		t.Fatalf("expected empty items: %+v", sRes.Data)
	}
	dRes := execAction(t, reg, env, "item.duplicates", nil)
	if len(toMap(t, dRes.Data)["groups"].([]any)) != 0 {
		t.Fatalf("expected empty groups: %+v", dRes.Data)
	}

	// Create book and journalArticle
	b1 := execAction(t, reg, env, "item.create", map[string]any{
		"itemType": "book",
		"title":    "Book One",
		"creators": []any{map[string]any{"creatorType": "author", "name": "MIT Press"}},
		"tags":     []string{"t1", "t2"},
	}).Data.(*ItemDetail)
	j1 := execAction(t, reg, env, "item.create", map[string]any{
		"itemType": "journalArticle",
		"title":    "Article One",
	}).Data.(*ItemDetail)

	// item.fulltext without attachment -> ErrNotFound
	execExpectErr(t, reg, env, "item.fulltext", map[string]any{"key": b1.Key}, ErrNotFound)

	// item.update with explicit empty creators & tags clears them
	b1Upd := execAction(t, reg, env, "item.update", map[string]any{
		"key":      b1.Key,
		"creators": []any{},
		"tags":     []string{},
	}).Data.(*ItemDetail)
	if len(b1Upd.Creators) != 0 || len(b1Upd.Tags) != 0 {
		t.Fatalf("expected creators and tags cleared, got %+v", b1Upd)
	}

	// item.merge mismatched types -> ErrInvalidInput
	execExpectErr(t, reg, env, "item.merge", map[string]any{
		"masterKey": b1.Key,
		"otherKeys": []string{j1.Key},
	}, ErrInvalidInput)
	execExpectErr(t, reg, env, "item.merge", map[string]any{
		"masterKey": b1.Key,
		"otherKeys": []string{b1.Key},
	}, ErrInvalidInput)
}
