package xpi

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gotero/internal/connector"
	"gotero/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "gotero.sqlite"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func addItem(t *testing.T, st *store.Store, libraryID int, key, itemType, title string) int64 {
	t.Helper()
	if _, err := st.SaveItems(context.Background(), libraryID, []connector.ItemData{
		{Key: key, ItemType: itemType, Title: title},
	}); err != nil {
		t.Fatalf("save item %s: %v", key, err)
	}
	id, err := st.ItemIDByKey(libraryID, key)
	if err != nil || id == 0 {
		t.Fatalf("item id for %s = %d, err = %v", key, id, err)
	}
	return id
}

func TestStoreLibraryItem(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "BOOK0001", "book", "Go in Action")
	if err := st.EditItem(id, func(data map[string]any) error {
		data["publisher"] = "Manning"
		return nil
	}); err != nil {
		t.Fatalf("edit item: %v", err)
	}
	if err := st.SetTags(id, []string{"golang", "reading"}); err != nil {
		t.Fatalf("set tags: %v", err)
	}

	lib := NewStoreLibrary(st, 1)
	d, ok := lib.Item(id)
	if !ok {
		t.Fatalf("item %d not found", id)
	}
	if d.ID != id || d.Key != "BOOK0001" || d.LibraryID != 1 {
		t.Errorf("item identity = %+v", d)
	}
	if d.ItemType != "book" {
		t.Errorf("item type = %q, want book", d.ItemType)
	}
	if d.Deleted {
		t.Error("item marked deleted")
	}
	if got := d.Fields["title"]; got != "Go in Action" {
		t.Errorf("title = %q, want %q", got, "Go in Action")
	}
	if got := d.Fields["publisher"]; got != "Manning" {
		t.Errorf("publisher = %q, want %q", got, "Manning")
	}
	for _, name := range []string{"key", "itemType", "dateAdded", "dateModified"} {
		if _, ok := d.Fields[name]; ok {
			t.Errorf("fields contain %q", name)
		}
	}
	if len(d.Tags) != 2 || !equalTags(d.Tags, []string{"golang", "reading"}) {
		t.Errorf("tags = %v, want [golang reading]", d.Tags)
	}
}

func TestStoreLibraryItemIDsSkipsDeleted(t *testing.T) {
	st := openTestStore(t)
	first := addItem(t, st, 1, "ITEM0001", "journalArticle", "first")
	second := addItem(t, st, 1, "ITEM0002", "journalArticle", "second")
	trashed := addItem(t, st, 1, "ITEM0003", "journalArticle", "trashed")
	other := addItem(t, st, 2, "ITEM0004", "journalArticle", "other library")
	if err := st.TrashItems([]int64{trashed}); err != nil {
		t.Fatalf("trash item: %v", err)
	}

	lib := NewStoreLibrary(st, 1)
	ids := lib.ItemIDs()
	if len(ids) != 2 || ids[0] != first || ids[1] != second {
		t.Fatalf("ids = %v, want [%d %d]", ids, first, second)
	}
	for _, id := range ids {
		if id == trashed || id == other {
			t.Errorf("ids contain %d", id)
		}
	}
	d, ok := lib.Item(trashed)
	if !ok || !d.Deleted {
		t.Errorf("trashed item = %+v, ok = %v", d, ok)
	}
	if _, ok := lib.Item(other); ok {
		t.Errorf("item %d from another library is visible", other)
	}
}

func TestStoreLibrarySaveItemFields(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "BOOK0002", "book", "Old Title")
	if err := st.EditItem(id, func(data map[string]any) error {
		data["publisher"] = "Old Publisher"
		return nil
	}); err != nil {
		t.Fatalf("edit item: %v", err)
	}

	lib := NewStoreLibrary(st, 1)
	err := lib.SaveItem(&ItemData{
		ID:        id,
		LibraryID: 1,
		ItemType:  "journalArticle",
		Fields: map[string]string{
			"title":     "New Title",
			"key":       "HACKED01",
			"itemType":  "journalArticle",
			"dateAdded": "2000-01-01T00:00:00Z",
		},
	})
	if err != nil {
		t.Fatalf("save item: %v", err)
	}
	err = lib.SaveItem(&ItemData{
		ID:        id,
		LibraryID: 1,
		Fields:    map[string]string{"extra": "Read_Status: Reading"},
	})
	if err != nil {
		t.Fatalf("save item again: %v", err)
	}

	raw, err := st.ItemData(id)
	if err != nil {
		t.Fatalf("read item data: %v", err)
	}
	if got, _ := raw["title"].(string); got != "New Title" {
		t.Errorf("title = %q, want %q", got, "New Title")
	}
	if got, _ := raw["publisher"].(string); got != "Old Publisher" {
		t.Errorf("publisher = %q, want %q", got, "Old Publisher")
	}
	if got, _ := raw["extra"].(string); got != "Read_Status: Reading" {
		t.Errorf("extra = %q, want %q", got, "Read_Status: Reading")
	}
	if got, _ := raw["key"].(string); got != "BOOK0002" {
		t.Errorf("key = %q, want %q", got, "BOOK0002")
	}
	if got, _ := raw["itemType"].(string); got != "book" {
		t.Errorf("itemType = %q, want %q", got, "book")
	}
	if got, _ := raw["dateAdded"].(string); got == "2000-01-01T00:00:00Z" {
		t.Errorf("dateAdded was overwritten")
	}
}

func TestStoreLibrarySaveItemTags(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "BOOK0003", "book", "Tagged")
	if err := st.SetTags(id, []string{"old", "keep"}); err != nil {
		t.Fatalf("set tags: %v", err)
	}

	lib := NewStoreLibrary(st, 1)
	if err := lib.SaveItem(&ItemData{
		ID:          id,
		LibraryID:   1,
		TagsAdded:   []string{"new", "other"},
		TagsRemoved: []string{"old"},
	}); err != nil {
		t.Fatalf("save item: %v", err)
	}
	d, ok := lib.Item(id)
	if !ok {
		t.Fatalf("item %d not found", id)
	}
	if !equalTags(d.Tags, []string{"keep", "new", "other"}) {
		t.Errorf("tags = %v, want [keep new other]", d.Tags)
	}

	if err := lib.SaveItem(&ItemData{ID: id, LibraryID: 1, Tags: []string{"ignored"}}); err != nil {
		t.Fatalf("save without tag changes: %v", err)
	}
	d, _ = lib.Item(id)
	if !equalTags(d.Tags, []string{"keep", "new", "other"}) {
		t.Errorf("tags after no-op save = %v", d.Tags)
	}
}

func TestStoreLibrarySaveItemDeleteTrashes(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "BOOK0004", "book", "Keep Me")

	lib := NewStoreLibrary(st, 1)
	if err := lib.SaveItem(&ItemData{
		ID:        id,
		LibraryID: 1,
		Deleted:   true,
		Fields:    map[string]string{"title": "Gone"},
	}); err != nil {
		t.Fatalf("save deleted item: %v", err)
	}
	d, ok := lib.Item(id)
	if !ok || !d.Deleted {
		t.Fatalf("item after delete = %+v, ok = %v", d, ok)
	}
	if got := d.Fields["title"]; got != "Gone" {
		t.Errorf("title = %q, want %q", got, "Gone")
	}
	if err := lib.UntrashItems([]int64{id}); err != nil {
		t.Fatalf("untrash: %v", err)
	}
	if d, _ := lib.Item(id); d == nil || d.Deleted {
		t.Fatalf("item after untrash = %+v", d)
	}
}

func TestStoreLibraryItemMissing(t *testing.T) {
	st := openTestStore(t)
	lib := NewStoreLibrary(st, 1)
	if d, ok := lib.Item(999); ok || d != nil {
		t.Errorf("missing item = %+v, ok = %v", d, ok)
	}
	if err := lib.SaveItem(&ItemData{ID: 999, LibraryID: 1, Fields: map[string]string{"title": "x"}}); err == nil {
		t.Error("save missing item returned no error")
	}
}

func TestReadingListStoreLibrary(t *testing.T) {
	dir := os.Getenv("GOTERO_XPI_DIR")
	if dir == "" {
		t.Skip("GOTERO_XPI_DIR 未设置")
	}
	st := openTestStore(t)
	id := addItem(t, st, 1, "RL000001", "journalArticle", "A paper")
	if err := st.EditItem(id, func(data map[string]any) error {
		data["extra"] = "Read_Status: To Read"
		return nil
	}); err != nil {
		t.Fatalf("edit item: %v", err)
	}

	lib := NewStoreLibrary(st, 1)
	p, err := Open(filepath.Join(dir, "reading-list", "plugin.xpi"), lib, filepath.Join(t.TempDir(), "prefs.json"))
	if err != nil {
		t.Fatalf("open reading-list: %v", err)
	}
	ctx, cancel := startupCtx(t)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatalf("startup: %v\nmissing: %v", err, p.Missing())
	}
	t.Logf("logs: %v", p.Logs())
	t.Logf("registrations: %+v", p.Registrations())
	t.Logf("missing: %v", p.Missing())

	dataKey, value := p.Column(0)
	if dataKey == "" {
		t.Fatal("column 0 has no dataKey")
	}
	t.Logf("column dataKey: %s", dataKey)
	got, err := value(id)
	if err != nil {
		t.Fatalf("column value: %v", err)
	}
	if got != "To Read" {
		t.Errorf("column value = %q, want %q", got, "To Read")
	}

	if err := p.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
}

const storeTestBootstrap = `
var hook = {};

function startup() {
  hook.item = Zotero.Items.get(%d);
}

function saveTitle() {
  hook.item.setField("title", "Plugin Title");
  return hook.item.saveTx();
}

function saveSameTitle() {
  hook.item.setField("title", hook.item.getField("title"));
  return hook.item.saveTx();
}

function saveTag() {
  hook.item.addTag("Y");
  return hook.item.saveTx();
}
`

func openStoreTestPlugin(t *testing.T, itemID int64, lib Library) *Plugin {
	t.Helper()
	src := filepath.Join(t.TempDir(), "test-plugin.xpi")
	writeXPI(t, src, "test-plugin@example.com", "Test Plugin", fmt.Sprintf(storeTestBootstrap, itemID))
	p, err := Open(src, lib, filepath.Join(t.TempDir(), "prefs.json"))
	if err != nil {
		t.Fatalf("open test plugin: %v", err)
	}
	t.Cleanup(p.Close)
	ctx, cancel := startupCtx(t)
	defer cancel()
	if err := p.Startup(ctx); err != nil {
		t.Fatalf("startup test plugin: %v", err)
	}
	return p
}

func TestSaveKeepsConcurrentFieldEdit(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "XPI00001", "book", "Original Title")
	if err := st.EditItem(id, func(data map[string]any) error {
		data["publisher"] = "Old Publisher"
		return nil
	}); err != nil {
		t.Fatalf("edit item: %v", err)
	}

	lib := NewStoreLibrary(st, 1)
	p := openStoreTestPlugin(t, id, lib)

	if err := st.EditItem(id, func(data map[string]any) error {
		data["publisher"] = "UI Publisher"
		return nil
	}); err != nil {
		t.Fatalf("concurrent edit: %v", err)
	}
	runHook(t, p, "saveTitle")

	raw, err := st.ItemData(id)
	if err != nil {
		t.Fatalf("read item: %v", err)
	}
	if got, _ := raw["title"].(string); got != "Plugin Title" {
		t.Errorf("title = %q, want %q", got, "Plugin Title")
	}
	if got, _ := raw["publisher"].(string); got != "UI Publisher" {
		t.Errorf("publisher = %q, want %q", got, "UI Publisher")
	}
}

func TestSaveNoChangeDoesNotTouchItem(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "XPI00002", "book", "Steady Title")

	lib := NewStoreLibrary(st, 1)
	p := openStoreTestPlugin(t, id, lib)

	raw, err := st.ItemData(id)
	if err != nil {
		t.Fatalf("read item: %v", err)
	}
	before, _ := raw["dateModified"].(string)
	if before == "" {
		t.Fatal("dateModified is empty")
	}
	time.Sleep(1100 * time.Millisecond)

	runHook(t, p, "saveSameTitle")

	raw, err = st.ItemData(id)
	if err != nil {
		t.Fatalf("read item: %v", err)
	}
	after, _ := raw["dateModified"].(string)
	if after != before {
		t.Errorf("dateModified = %q, want %q", after, before)
	}
	if got, _ := raw["title"].(string); got != "Steady Title" {
		t.Errorf("title = %q, want %q", got, "Steady Title")
	}
}

func TestSaveKeepsConcurrentTag(t *testing.T) {
	st := openTestStore(t)
	id := addItem(t, st, 1, "XPI00003", "book", "Tagged Title")
	if err := st.SetTags(id, []string{"base"}); err != nil {
		t.Fatalf("set tags: %v", err)
	}

	lib := NewStoreLibrary(st, 1)
	p := openStoreTestPlugin(t, id, lib)

	if err := st.SetTags(id, []string{"base", "X"}); err != nil {
		t.Fatalf("concurrent tags: %v", err)
	}
	runHook(t, p, "saveTag")

	got, ok := lib.Item(id)
	if !ok {
		t.Fatalf("item %d not found", id)
	}
	if !equalTags(got.Tags, []string{"base", "X", "Y"}) {
		t.Errorf("tags = %v, want [base X Y]", got.Tags)
	}
}
