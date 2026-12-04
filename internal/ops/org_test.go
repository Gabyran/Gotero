package ops

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/store"
)

func newOrgTestEnv(t *testing.T) (*Registry, *Env, *[]ChangeSet) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "gotero.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Exec(`INSERT OR IGNORE INTO libraries(id, type, version) VALUES(1, 'user', 0)`); err != nil {
		t.Fatalf("seed library: %v", err)
	}
	var changes []ChangeSet
	env := &Env{
		Store:     st,
		DataDir:   filepath.Dir(dbPath),
		LibraryID: 1,
		OnChange: func(cs ChangeSet) {
			changes = append(changes, cs)
		},
	}
	return NewRegistry(), env, &changes
}

func execOrgAction(t *testing.T, reg *Registry, env *Env, name string, args any) Result {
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
		t.Fatalf("Execute(%s): %v", name, err)
	}
	return res
}

func execActionErr(t *testing.T, reg *Registry, env *Env, name string, args any, wantErr error) {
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
	if !errors.Is(err, wantErr) {
		t.Fatalf("Execute(%s) err = %v, want errors.Is(_, %v)", name, err, wantErr)
	}
}

func decodeResultData(t *testing.T, res Result, dst any) {
	t.Helper()
	b, err := json.Marshal(res.Data)
	if err != nil {
		t.Fatalf("marshal result data: %v", err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatalf("unmarshal result data (%s): %v", string(b), err)
	}
}

func seedOrgItems(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := context.Background()
	items := []connector.ItemData{
		{
			Key:      "ITEM0001",
			ItemType: "journalArticle",
			Title:    "Attention Is All You Need",
			Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ashish", LastName: "Vaswani"}},
			Tags: []connector.Tag{
				{Tag: "transformer", Type: 0},
				{Tag: "auto-nlp", Type: 1},
			},
		},
		{
			Key:      "ITEM0002",
			ItemType: "book",
			Title:    "Deep Learning",
			Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ian", LastName: "Goodfellow"}},
			Tags: []connector.Tag{
				{Tag: "neural", Type: 0},
			},
		},
	}
	items[0].SetField("date", "2017-06-12")
	items[1].SetField("date", "2016-11-18")
	if _, err := st.SaveItems(ctx, 1, items); err != nil {
		t.Fatalf("SaveItems: %v", err)
	}
}

func TestOrgActionsRegistered(t *testing.T) {
	reg := NewRegistry()
	pairs := []struct {
		name string
		mcp  string
		acc  Access
	}{
		{"collection.list", "list_collections", AccessRead},
		{"collection.items", "get_collection_items", AccessRead},
		{"collection.create", "create_collection", AccessWrite},
		{"collection.rename", "rename_collection", AccessWrite},
		{"collection.move", "move_collection", AccessWrite},
		{"collection.delete", "delete_collection", AccessDestructive},
		{"collection.add_items", "add_items_to_collection", AccessWrite},
		{"collection.remove_items", "remove_items_from_collection", AccessWrite},
		{"tag.list", "list_tags", AccessRead},
		{"tag.add", "add_tags", AccessWrite},
		{"tag.remove", "remove_tags", AccessWrite},
		{"tag.rename", "rename_tag", AccessWrite},
		{"tag.merge", "merge_tag", AccessWrite},
		{"tag.delete", "delete_tags", AccessDestructive},
		{"tag.delete_automatic", "delete_automatic_tags", AccessWrite},
		{"search.saved.list", "list_saved_searches", AccessRead},
		{"search.saved.save", "save_search", AccessWrite},
		{"search.saved.delete", "delete_saved_search", AccessWrite},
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

func TestCollectionsCRUDAndMembership(t *testing.T) {
	reg, env, changes := newOrgTestEnv(t)
	seedOrgItems(t, env.Store)

	// Empty list
	var listRes struct {
		Collections []collectionDTO `json:"collections"`
	}
	decodeResultData(t, execOrgAction(t, reg, env, "collection.list", nil), &listRes)
	if len(listRes.Collections) != 0 {
		t.Fatalf("expected empty collections, got %+v", listRes.Collections)
	}

	// Create top & nested collection
	execActionErr(t, reg, env, "collection.create", map[string]any{"name": "  "}, ErrInvalidInput)

	var c1, c2, c3 struct {
		Key       string `json:"key"`
		Name      string `json:"name"`
		ParentKey string `json:"parentKey"`
	}
	res1 := execOrgAction(t, reg, env, "collection.create", map[string]any{"name": "AI Papers"})
	decodeResultData(t, res1, &c1)
	if c1.Key == "" || c1.Name != "AI Papers" || c1.ParentKey != "" {
		t.Fatalf("c1 = %+v", c1)
	}
	if !res1.Changes.LibraryDirty || !slices.Equal(res1.Changes.CollectionKeys, []string{c1.Key}) {
		t.Fatalf("c1 changes = %+v", res1.Changes)
	}

	res2 := execOrgAction(t, reg, env, "create_collection", map[string]any{"name": "Transformers", "parentKey": c1.Key})
	decodeResultData(t, res2, &c2)
	if c2.Key == "" || c2.ParentKey != c1.Key {
		t.Fatalf("c2 = %+v", c2)
	}

	res3 := execOrgAction(t, reg, env, "collection.create", map[string]any{"name": "Books"})
	decodeResultData(t, res3, &c3)

	// Rename
	resRen := execOrgAction(t, reg, env, "collection.rename", map[string]any{"collectionKey": c2.Key, "name": "Attention"})
	if !resRen.Changes.LibraryDirty || !slices.Equal(resRen.Changes.CollectionKeys, []string{c2.Key}) {
		t.Fatalf("rename changes = %+v", resRen.Changes)
	}

	// Invalid move into self
	execActionErr(t, reg, env, "collection.move", map[string]any{"collectionKey": c1.Key, "parentKey": c2.Key}, ErrInvalidInput)

	// Move c2 to top level
	resMove := execOrgAction(t, reg, env, "collection.move", map[string]any{"collectionKey": c2.Key, "parentKey": ""})
	var moved struct {
		Key       string `json:"key"`
		ParentKey string `json:"parentKey"`
	}
	decodeResultData(t, resMove, &moved)
	if moved.ParentKey != "" {
		t.Fatalf("moved = %+v", moved)
	}

	// Add items
	resAdd := execOrgAction(t, reg, env, "collection.add_items", map[string]any{
		"collectionKey": c1.Key,
		"itemKeys":      []string{"ITEM0001", "ITEM0002"},
	})
	var addOut struct {
		CollectionKey string `json:"collectionKey"`
		Added         int    `json:"added"`
	}
	decodeResultData(t, resAdd, &addOut)
	if addOut.Added != 2 || !resAdd.Changes.LibraryDirty || !resAdd.Changes.AutoBibDirty || len(resAdd.Changes.ItemKeys) != 2 {
		t.Fatalf("addOut = %+v, changes = %+v", addOut, resAdd.Changes)
	}

	// List collections with counts
	decodeResultData(t, execOrgAction(t, reg, env, "list_collections", nil), &listRes)
	if len(listRes.Collections) != 3 {
		t.Fatalf("collections len = %d", len(listRes.Collections))
	}
	foundAI := false
	for _, c := range listRes.Collections {
		if c.Key == c1.Key {
			foundAI = true
			if c.ItemCount != 2 {
				t.Fatalf("c1 itemCount = %d, want 2", c.ItemCount)
			}
		}
	}
	if !foundAI {
		t.Fatalf("c1 missing from list: %+v", listRes.Collections)
	}

	// Get collection items via collection_key, collectionKey, and name
	for _, arg := range []map[string]any{
		{"collection_key": c1.Key, "limit": 10},
		{"collectionKey": c1.Key},
		{"collection_key": "AI Papers"},
	} {
		var itemsOut struct {
			Items []itemSummaryDTO `json:"items"`
		}
		decodeResultData(t, execOrgAction(t, reg, env, "get_collection_items", arg), &itemsOut)
		if len(itemsOut.Items) != 2 {
			t.Fatalf("items for %v = %+v", arg, itemsOut.Items)
		}
		if itemsOut.Items[0].Key == "" || itemsOut.Items[0].ItemType == "" || len(itemsOut.Items[0].Creators) == 0 {
			t.Fatalf("unexpected item summary: %+v", itemsOut.Items[0])
		}
	}

	// Remove items
	resRem := execOrgAction(t, reg, env, "collection.remove_items", map[string]any{
		"collectionKey": c1.Key,
		"itemKeys":      []string{"ITEM0002"},
	})
	var remOut struct {
		CollectionKey string `json:"collectionKey"`
		Removed       int    `json:"removed"`
	}
	decodeResultData(t, resRem, &remOut)
	if remOut.Removed != 1 || !resRem.Changes.AutoBibDirty {
		t.Fatalf("remOut = %+v, changes = %+v", remOut, resRem.Changes)
	}

	// Delete collection requires confirm
	execActionErr(t, reg, env, "collection.delete", map[string]any{"collectionKey": c1.Key, "withItems": false, "confirm": false}, ErrConfirmationRequired)
	execActionErr(t, reg, env, "collection.delete", map[string]any{"collectionKey": c1.Key, "withItems": true}, ErrConfirmationRequired)

	// Delete c2 without items
	resDel2 := execOrgAction(t, reg, env, "collection.delete", map[string]any{"collectionKey": c2.Key, "withItems": false, "confirm": true})
	if !resDel2.Changes.LibraryDirty || !resDel2.Changes.AutoBibDirty || !slices.Equal(resDel2.Changes.CollectionKeys, []string{c2.Key}) {
		t.Fatalf("del2 changes = %+v", resDel2.Changes)
	}

	// Delete c1 withItems=true trashes ITEM0001
	execOrgAction(t, reg, env, "collection.delete", map[string]any{"collectionKey": c1.Key, "withItems": true, "confirm": true})
	id1, err := env.Store.ItemIDByKey(1, "ITEM0001")
	if err != nil {
		t.Fatal(err)
	}
	d1, err := env.Store.Detail(id1)
	if err != nil || !d1.Deleted {
		t.Fatalf("expected ITEM0001 trashed, detail=%+v err=%v", d1, err)
	}
	if len(*changes) == 0 {
		t.Fatal("expected OnChange callbacks to be invoked")
	}
}

func TestTagsActions(t *testing.T) {
	reg, env, _ := newOrgTestEnv(t)
	seedOrgItems(t, env.Store)

	// List tags
	var listOut struct {
		Tags []tagDTO `json:"tags"`
	}
	decodeResultData(t, execOrgAction(t, reg, env, "tag.list", nil), &listOut)
	if len(listOut.Tags) != 3 {
		t.Fatalf("tags = %+v", listOut.Tags)
	}
	tagMap := map[string]tagDTO{}
	for _, tg := range listOut.Tags {
		tagMap[tg.Tag] = tg
	}
	if tagMap["auto-nlp"].Type != 1 || tagMap["transformer"].Type != 0 || tagMap["transformer"].NumItems != 1 {
		t.Fatalf("tagMap = %+v", tagMap)
	}

	// Add tags (dedup, preserves existing)
	resAdd := execOrgAction(t, reg, env, "tag.add", map[string]any{
		"itemKeys": []string{"ITEM0001", "ITEM0002"},
		"tags":     []string{"transformer", "ml", "ml"},
	})
	if !resAdd.Changes.LibraryDirty || len(resAdd.Changes.ItemKeys) != 2 {
		t.Fatalf("tag.add changes = %+v", resAdd.Changes)
	}
	id1, _ := env.Store.ItemIDByKey(1, "ITEM0001")
	d1, _ := env.Store.Detail(id1)
	if !slices.Contains(d1.Tags, "transformer") || !slices.Contains(d1.Tags, "auto-nlp") || !slices.Contains(d1.Tags, "ml") {
		t.Fatalf("ITEM0001 tags after add = %v", d1.Tags)
	}

	// Remove tags
	resRem := execOrgAction(t, reg, env, "tag.remove", map[string]any{
		"itemKeys": []string{"ITEM0001"},
		"tags":     []string{"ml"},
	})
	if !resRem.Changes.LibraryDirty || !slices.Equal(resRem.Changes.ItemKeys, []string{"ITEM0001"}) {
		t.Fatalf("tag.remove changes = %+v", resRem.Changes)
	}
	d1, _ = env.Store.Detail(id1)
	if slices.Contains(d1.Tags, "ml") || !slices.Contains(d1.Tags, "transformer") {
		t.Fatalf("ITEM0001 tags after remove = %v", d1.Tags)
	}

	// Rename tag
	resRen := execOrgAction(t, reg, env, "tag.rename", map[string]any{"oldName": "ml", "newName": "machine-learning"})
	if !resRen.Changes.LibraryDirty {
		t.Fatalf("tag.rename changes = %+v", resRen.Changes)
	}

	// Merge tag
	resMerge := execOrgAction(t, reg, env, "tag.merge", map[string]any{"from": "machine-learning", "into": "neural"})
	var mergeOut struct {
		MergedItems int `json:"mergedItems"`
	}
	decodeResultData(t, resMerge, &mergeOut)
	if mergeOut.MergedItems != 1 || !resMerge.Changes.LibraryDirty {
		t.Fatalf("tag.merge = %+v, changes = %+v", mergeOut, resMerge.Changes)
	}

	// Delete automatic tags
	resAuto := execOrgAction(t, reg, env, "tag.delete_automatic", nil)
	var autoOut struct {
		Deleted int `json:"deleted"`
	}
	decodeResultData(t, resAuto, &autoOut)
	if autoOut.Deleted != 1 || !resAuto.Changes.LibraryDirty {
		t.Fatalf("delete_automatic = %+v, changes = %+v", autoOut, resAuto.Changes)
	}
	d1, _ = env.Store.Detail(id1)
	if slices.Contains(d1.Tags, "auto-nlp") || !slices.Contains(d1.Tags, "transformer") {
		t.Fatalf("ITEM0001 tags after delete_automatic = %v", d1.Tags)
	}

	// Delete tags requires confirm
	execActionErr(t, reg, env, "tag.delete", map[string]any{"names": []string{"neural"}, "confirm": false}, ErrConfirmationRequired)
	resDel := execOrgAction(t, reg, env, "tag.delete", map[string]any{"names": []string{"neural"}, "confirm": true})
	if !resDel.Changes.LibraryDirty {
		t.Fatalf("tag.delete changes = %+v", resDel.Changes)
	}
	id2, _ := env.Store.ItemIDByKey(1, "ITEM0002")
	d2, _ := env.Store.Detail(id2)
	if slices.Contains(d2.Tags, "neural") {
		t.Fatalf("ITEM0002 tags after delete = %v", d2.Tags)
	}
}

func TestSavedSearchActions(t *testing.T) {
	reg, env, _ := newOrgTestEnv(t)

	// Create saved search
	resSave := execOrgAction(t, reg, env, "search.saved.save", map[string]any{
		"name": "Transformers",
		"conditions": []map[string]any{
			{"field": "tag", "op": "is", "value": "transformer"},
		},
	})
	var saved savedSearchDTO
	decodeResultData(t, resSave, &saved)
	if saved.Key == "" || saved.Name != "Transformers" || len(saved.Conditions) != 1 || !resSave.Changes.LibraryDirty {
		t.Fatalf("saved = %+v, changes = %+v", saved, resSave.Changes)
	}

	// Update saved search
	resUpd := execOrgAction(t, reg, env, "save_search", map[string]any{
		"key":  saved.Key,
		"name": "Transformers Updated",
		"conditions": []map[string]any{
			{"field": "title", "op": "contains", "value": "Attention"},
		},
	})
	var updated savedSearchDTO
	decodeResultData(t, resUpd, &updated)
	if updated.Key != saved.Key || updated.Name != "Transformers Updated" {
		t.Fatalf("updated = %+v", updated)
	}

	// List saved searches
	var listOut struct {
		Searches []savedSearchDTO `json:"searches"`
	}
	decodeResultData(t, execOrgAction(t, reg, env, "search.saved.list", nil), &listOut)
	if len(listOut.Searches) != 1 || listOut.Searches[0].Key != saved.Key || listOut.Searches[0].Conditions[0].Field != "title" {
		t.Fatalf("listOut = %+v", listOut)
	}

	// Delete saved search
	resDel := execOrgAction(t, reg, env, "search.saved.delete", map[string]any{"key": saved.Key})
	if !resDel.Changes.LibraryDirty {
		t.Fatalf("delete changes = %+v", resDel.Changes)
	}
	execActionErr(t, reg, env, "search.saved.delete", map[string]any{"key": saved.Key}, ErrNotFound)

	decodeResultData(t, execOrgAction(t, reg, env, "list_saved_searches", nil), &listOut)
	if len(listOut.Searches) != 0 {
		t.Fatalf("expected empty searches, got %+v", listOut.Searches)
	}
}
