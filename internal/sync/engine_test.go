package sync

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func testLib() Library {
	return Library{Type: UserLibrary, ID: 12345}
}

func newTestEngine(t *testing.T) (*mockAPI, *Engine, *MemoryStore) {
	t.Helper()
	m := newMockAPI(t)
	store := NewMemoryStore()
	engine := &Engine{Client: m.client(), Store: store}
	engine.Sleep = func(ctx context.Context, d time.Duration) error { return nil }
	return m, engine, store
}

func makeItem(itemType, title string) map[string]any {
	return map[string]any{
		"itemType":     itemType,
		"title":        title,
		"creators":     []any{},
		"tags":         []any{},
		"collections":  []any{},
		"relations":    map[string]any{},
		"dateAdded":    "2026-01-01T00:00:00Z",
		"dateModified": "2026-01-01T00:00:00Z",
		"deleted":      0,
	}
}

func TestFullSyncFirstTime(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()

	m.addObject(lib, TypeCollection, "COLL0001", map[string]any{"key": "COLL0001", "name": "Reading", "parentCollection": false})
	m.addObject(lib, TypeItem, "ITEM0001", makeItem("book", "Book One"))
	m.addObject(lib, TypeItem, "ITEM0002", makeItem("journalArticle", "Article Two"))
	trashed := makeItem("book", "Trashed")
	trashed["deleted"] = 1
	m.addObject(lib, TypeItem, "ITEM0003", trashed)

	m.mu.Lock()
	m.lib(lib).settings["lastPage"] = mockSetting{value: "/items", version: m.lib(lib).version + 1}
	m.lib(lib).version++
	m.mu.Unlock()

	report, err := engine.Run(context.Background(), lib)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Downloaded != 4 {
		t.Fatalf("downloaded = %d, want 4", report.Downloaded)
	}
	if report.Uploaded != 0 {
		t.Fatalf("uploaded = %d, want 0", report.Uploaded)
	}
	if report.Settings != 1 {
		t.Fatalf("settings = %d, want 1", report.Settings)
	}
	version, _ := store.LibraryVersion(context.Background(), lib)
	if version != m.version(lib) {
		t.Fatalf("library version = %d, want %d", version, m.version(lib))
	}
	obj, ok, _ := store.GetObject(context.Background(), lib, TypeItem, "ITEM0001")
	if !ok || !obj.Synced || obj.Data["title"] != "Book One" {
		t.Fatalf("item = %#v ok=%v", obj, ok)
	}
	if obj.Version != m.lib(lib).objects[TypeItem]["ITEM0001"].version {
		t.Fatalf("item version = %d", obj.Version)
	}
	setting, ok, _ := store.GetSetting(context.Background(), lib, "lastPage")
	if !ok || setting.Value != "/items" || !setting.Synced {
		t.Fatalf("setting = %#v ok=%v", setting, ok)
	}
}

func TestIncrementalSyncPullsAndPushes(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()

	m.addObject(lib, TypeItem, "ITEM000A", makeItem("book", "A"))
	m.addObject(lib, TypeItem, "ITEM000B", makeItem("book", "B"))
	m.addObject(lib, TypeItem, "ITEM000C", makeItem("book", "C"))
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("initial sync: %v", err)
	}

	local, _, _ := store.GetObject(ctx, lib, TypeItem, "ITEM000A")
	local.Data["title"] = "A local edit"
	local.Synced = false
	if err := store.PutObject(ctx, lib, TypeItem, local); err != nil {
		t.Fatal(err)
	}

	m.editObject(lib, TypeItem, "ITEM000B", map[string]any{"title": "B remote edit"})
	m.addObject(lib, TypeItem, "ITEM000D", makeItem("book", "D"))
	m.deleteObject(lib, TypeItem, "ITEM000C")

	report, err := engine.Run(ctx, lib)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if report.Uploaded != 1 {
		t.Fatalf("uploaded = %d, want 1", report.Uploaded)
	}
	if report.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", report.Deleted)
	}
	remoteA := m.lib(lib).objects[TypeItem]["ITEM000A"]
	if stringField(remoteA.data, "title") != "A local edit" {
		t.Fatalf("server title = %v", remoteA.data["title"])
	}
	localA, _, _ := store.GetObject(ctx, lib, TypeItem, "ITEM000A")
	if !localA.Synced {
		t.Fatalf("local A not synced")
	}
	localB, _, _ := store.GetObject(ctx, lib, TypeItem, "ITEM000B")
	if stringField(localB.Data, "title") != "B remote edit" {
		t.Fatalf("local B title = %v", localB.Data["title"])
	}
	if _, ok, _ := store.GetObject(ctx, lib, TypeItem, "ITEM000C"); ok {
		t.Fatalf("ITEM000C should be deleted locally")
	}
	if _, ok, _ := store.GetObject(ctx, lib, TypeItem, "ITEM000D"); !ok {
		t.Fatalf("ITEM000D missing")
	}
	version, _ := store.LibraryVersion(ctx, lib)
	if version != m.version(lib) {
		t.Fatalf("library version = %d, want %d", version, m.version(lib))
	}
}

func TestBothSidesModifiedAutoMerge(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()

	item := makeItem("book", "Original title")
	item["publisher"] = "Original publisher"
	m.addObject(lib, TypeItem, "MERGE001", item)
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("initial sync: %v", err)
	}

	local, _, _ := store.GetObject(ctx, lib, TypeItem, "MERGE001")
	local.Data["publisher"] = "Local publisher"
	local.Synced = false
	if err := store.PutObject(ctx, lib, TypeItem, local); err != nil {
		t.Fatal(err)
	}
	m.editObject(lib, TypeItem, "MERGE001", map[string]any{"title": "Remote title"})

	resolverCalled := 0
	engine.Resolver = ConflictResolverFunc(func(ctx context.Context, req ConflictRequest) (ConflictResponse, error) {
		resolverCalled++
		return ConflictResponse{}, errors.New("should not be called")
	})

	report, err := engine.Run(ctx, lib)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if resolverCalled != 0 {
		t.Fatalf("resolver called %d times", resolverCalled)
	}
	if report.Conflicts != 0 {
		t.Fatalf("conflicts = %d", report.Conflicts)
	}
	remote := m.lib(lib).objects[TypeItem]["MERGE001"]
	if stringField(remote.data, "title") != "Remote title" || stringField(remote.data, "publisher") != "Local publisher" {
		t.Fatalf("server item = %v", remote.data)
	}
	if report.Uploaded != 1 {
		t.Fatalf("uploaded = %d, want 1", report.Uploaded)
	}
	local, _, _ = store.GetObject(ctx, lib, TypeItem, "MERGE001")
	if !local.Synced || local.Version != remote.version {
		t.Fatalf("local after merge = %#v, remote version %d", local, remote.version)
	}
}

func TestConflictSameField(t *testing.T) {
	for _, choice := range []ConflictChoice{ChooseRemote, ChooseLocal} {
		t.Run(fmt.Sprint(choice), func(t *testing.T) {
			m, engine, store := newTestEngine(t)
			lib := testLib()
			ctx := context.Background()
			m.addObject(lib, TypeItem, "CONF0001", makeItem("book", "Original"))
			if _, err := engine.Run(ctx, lib); err != nil {
				t.Fatalf("initial sync: %v", err)
			}
			local, _, _ := store.GetObject(ctx, lib, TypeItem, "CONF0001")
			local.Data["title"] = "Local"
			local.Synced = false
			store.PutObject(ctx, lib, TypeItem, local)
			m.editObject(lib, TypeItem, "CONF0001", map[string]any{"title": "Remote"})

			calls := 0
			engine.Resolver = ConflictResolverFunc(func(ctx context.Context, req ConflictRequest) (ConflictResponse, error) {
				calls++
				if req.Key != "CONF0001" || len(req.Fields) != 1 || req.Fields[0].Local.Field != "title" {
					t.Errorf("unexpected conflict request: %#v", req)
				}
				return ConflictResponse{Choice: choice}, nil
			})
			report, err := engine.Run(ctx, lib)
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if calls != 1 {
				t.Fatalf("resolver calls = %d", calls)
			}
			if report.Conflicts != 1 {
				t.Fatalf("report conflicts = %d", report.Conflicts)
			}
			remote := m.lib(lib).objects[TypeItem]["CONF0001"]
			want := "Remote"
			if choice == ChooseLocal {
				want = "Local"
			}
			if stringField(remote.data, "title") != want {
				t.Fatalf("server title = %v, want %s", remote.data["title"], want)
			}
			local, _, _ = store.GetObject(ctx, lib, TypeItem, "CONF0001")
			if stringField(local.Data, "title") != want || !local.Synced {
				t.Fatalf("local = %#v", local)
			}
		})
	}
}

func TestRemoteDeleteLocalModified(t *testing.T) {
	t.Run("remote-wins", func(t *testing.T) {
		m, engine, store := newTestEngine(t)
		lib := testLib()
		ctx := context.Background()
		m.addObject(lib, TypeItem, "DEL00001", makeItem("book", "Original"))
		if _, err := engine.Run(ctx, lib); err != nil {
			t.Fatal(err)
		}
		local, _, _ := store.GetObject(ctx, lib, TypeItem, "DEL00001")
		local.Data["title"] = "Locally edited"
		local.Synced = false
		store.PutObject(ctx, lib, TypeItem, local)
		m.deleteObject(lib, TypeItem, "DEL00001")
		engine.Resolver = ConflictResolverFunc(func(ctx context.Context, req ConflictRequest) (ConflictResponse, error) {
			if !req.RemoteDeleted {
				t.Errorf("expected RemoteDeleted")
			}
			return ConflictResponse{Choice: ChooseRemote}, nil
		})
		if _, err := engine.Run(ctx, lib); err != nil {
			t.Fatalf("sync: %v", err)
		}
		if _, ok, _ := store.GetObject(ctx, lib, TypeItem, "DEL00001"); ok {
			t.Fatalf("item should be gone")
		}
	})
	t.Run("local-wins", func(t *testing.T) {
		m, engine, store := newTestEngine(t)
		lib := testLib()
		ctx := context.Background()
		m.addObject(lib, TypeItem, "DEL00002", makeItem("book", "Original"))
		if _, err := engine.Run(ctx, lib); err != nil {
			t.Fatal(err)
		}
		local, _, _ := store.GetObject(ctx, lib, TypeItem, "DEL00002")
		local.Data["title"] = "Locally edited"
		local.Synced = false
		store.PutObject(ctx, lib, TypeItem, local)
		m.deleteObject(lib, TypeItem, "DEL00002")
		engine.Resolver = ConflictResolverFunc(func(ctx context.Context, req ConflictRequest) (ConflictResponse, error) {
			return ConflictResponse{Choice: ChooseLocal}, nil
		})
		if _, err := engine.Run(ctx, lib); err != nil {
			t.Fatalf("sync: %v", err)
		}
		obj := m.lib(lib).objects[TypeItem]["DEL00002"]
		if obj == nil || stringField(obj.data, "title") != "Locally edited" {
			t.Fatalf("server object = %#v", obj)
		}
	})
}

func TestReadOnlyKeySkipsUploads(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	m.addObject(lib, TypeItem, "RO000001", makeItem("book", "Remote"))
	m.readOnly = true
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("sync: %v", err)
	}
	local, _, _ := store.GetObject(ctx, lib, TypeItem, "RO000001")
	local.Data["title"] = "Local edit"
	local.Synced = false
	store.PutObject(ctx, lib, TypeItem, local)

	report, err := engine.Run(ctx, lib)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if report.Uploaded != 0 {
		t.Fatalf("uploaded = %d", report.Uploaded)
	}
	if stringField(m.lib(lib).objects[TypeItem]["RO000001"].data, "title") != "Remote" {
		t.Fatalf("server should be unchanged")
	}
}

func TestLargeLibrary50k(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 50k library test in short mode")
	}
	m, engine, store := newTestEngine(t)
	lib := testLib()
	const n = 50000
	m.mu.Lock()
	l := m.lib(lib)
	l.objects[TypeItem] = make(map[string]*mockObject, n)
	for i := 0; i < n; i++ {
		key := fmt.Sprintf("BIG%05d", i)
		l.version++
		data := makeItem("book", fmt.Sprintf("Book %d", i))
		data["key"] = key
		data["version"] = l.version
		l.objects[TypeItem][key] = &mockObject{key: key, version: l.version, data: data}
	}
	m.mu.Unlock()

	start := time.Now()
	report, err := engine.Run(context.Background(), lib)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	t.Logf("pulled 50000 items in %v", elapsed)
	if report.Downloaded != n {
		t.Fatalf("downloaded = %d, want %d", report.Downloaded, n)
	}
	version, _ := store.LibraryVersion(context.Background(), lib)
	if version != m.version(lib) {
		t.Fatalf("version = %d, want %d", version, m.version(lib))
	}
	if elapsed > 120*time.Second {
		t.Fatalf("50k pull took too long: %v", elapsed)
	}
	objs, err := store.ListObjects(context.Background(), lib, TypeItem)
	if err != nil || len(objs) != n {
		t.Fatalf("stored items = %d err=%v", len(objs), err)
	}
}

func TestGroupLibrarySync(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := Library{Type: GroupLibrary, ID: 777}
	ctx := context.Background()
	m.addObject(lib, TypeCollection, "GCOLL001", map[string]any{"key": "GCOLL001", "name": "Shared"})
	m.addObject(lib, TypeItem, "GITEM001", makeItem("book", "Shared book"))
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, ok, _ := store.GetObject(ctx, lib, TypeItem, "GITEM001"); !ok {
		t.Fatalf("group item missing")
	}
	local, _, _ := store.GetObject(ctx, lib, TypeItem, "GITEM001")
	local.Data["title"] = "Shared book edited"
	local.Synced = false
	store.PutObject(ctx, lib, TypeItem, local)
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("sync 2: %v", err)
	}
	remote := m.lib(lib).objects[TypeItem]["GITEM001"]
	if stringField(remote.data, "title") != "Shared book edited" {
		t.Fatalf("server title = %v", remote.data["title"])
	}
}

func TestDownloadFailureQueuesForRetry(t *testing.T) {
	m, engine, store := newTestEngine(t)
	lib := testLib()
	ctx := context.Background()
	bad := makeItem("book", "Bad")
	bad["itemType"] = "notAType"
	m.addObject(lib, TypeItem, "BAD00001", bad)

	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if _, ok, _ := store.GetObject(ctx, lib, TypeItem, "BAD00001"); ok {
		t.Fatalf("invalid item should not be saved")
	}
	queued, _ := store.QueuedKeys(ctx, lib, TypeItem)
	if len(queued) != 1 || queued[0] != "BAD00001" {
		t.Fatalf("queue = %v", queued)
	}

	m.editObject(lib, TypeItem, "BAD00001", map[string]any{"itemType": "book"})
	if _, err := engine.Run(ctx, lib); err != nil {
		t.Fatalf("sync retry: %v", err)
	}
	if _, ok, _ := store.GetObject(ctx, lib, TypeItem, "BAD00001"); !ok {
		t.Fatalf("item should be saved after retry")
	}
	queued, _ = store.QueuedKeys(ctx, lib, TypeItem)
	if len(queued) != 0 {
		t.Fatalf("queue not cleared: %v", queued)
	}
}
