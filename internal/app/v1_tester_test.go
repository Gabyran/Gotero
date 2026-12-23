package app

import (
	"context"
	"os"
	"path/filepath"
	gosync "sync"
	"testing"

	"gotero/internal/store"
	"gotero/internal/sync"

	"github.com/egoist/mygo/ui"
)

func shouldWriteTestShots() bool {
	return os.Getenv("GOTERO_WRITE_SHOTS") != ""
}

func newV1Tester(t *testing.T, view func(), w, h float32) *ui.Tester {
	t.Helper()
	ui.TakeTurn(t)
	tt := ui.NewTester(view, w, h)
	t.Cleanup(func() {
		assertTesterClean(t, tt)
		tt.Close()
	})
	return tt
}

func assertTesterClean(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if v := tt.Untracked(); len(v) != 0 {
		t.Errorf("untracked reads: %v", v)
	}
	if v := tt.StaticEffects(); len(v) != 0 {
		t.Errorf("static effects: %v", v)
	}
	if v := tt.OwnedWrites(); len(v) != 0 {
		t.Errorf("owned writes: %v", v)
	}
}

func newV1App(t *testing.T) *App {
	t.Helper()
	return openV1App(t, t.TempDir())
}

func reopenV1App(t *testing.T, a *App) *App {
	t.Helper()
	a.st.Close()
	return openV1App(t, a.dir)
}

func openV1App(t *testing.T, dir string) *App {
	t.Helper()
	dbPath := filepath.Join(dir, "gotero.db")
	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		if err := os.WriteFile(dbPath, emptyStoreTemplate(t), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := &App{dir: dir, st: st, sort: "title", sel: -1, row: -1, hitSel: -1, cmdSel: -1}
	t.Cleanup(a.closeAllTabs)
	return a
}

var (
	emptyStoreTplOnce gosync.Once
	emptyStoreTplData []byte
	emptyStoreTplErr  error

	freshAppTplOnce gosync.Once
	freshAppTplData []byte
	freshAppTplErr  error

	testAppTplOnce gosync.Once
	testAppTplData []byte
	testAppTplErr  error
)

func buildStoreTemplate(seed func(st *store.Store) error) ([]byte, error) {
	tmp, err := os.MkdirTemp("", "gotero-store-tpl-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	p := filepath.Join(tmp, "gotero.db")
	st, err := store.Open(p)
	if err != nil {
		return nil, err
	}
	if seed != nil {
		if err := seed(st); err != nil {
			_ = st.Close()
			return nil, err
		}
	}
	if err := st.Exec(`DELETE FROM webdav_sync_meta WHERE k IN ('device_id', 'device_fingerprint')`); err != nil {
		_ = st.Close()
		return nil, err
	}
	if err := st.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		_ = st.Close()
		return nil, err
	}
	if err := st.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

func emptyStoreTemplate(t *testing.T) []byte {
	t.Helper()
	emptyStoreTplOnce.Do(func() {
		emptyStoreTplData, emptyStoreTplErr = buildStoreTemplate(nil)
	})
	if emptyStoreTplErr != nil {
		t.Fatal(emptyStoreTplErr)
	}
	return emptyStoreTplData
}

func freshAppStoreTemplate(t *testing.T) []byte {
	t.Helper()
	freshAppTplOnce.Do(func() {
		freshAppTplData, freshAppTplErr = buildStoreTemplate(func(st *store.Store) error {
			return st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 0)`)
		})
	})
	if freshAppTplErr != nil {
		t.Fatal(freshAppTplErr)
	}
	return freshAppTplData
}

func testAppStoreTemplate(t *testing.T) []byte {
	t.Helper()
	testAppTplOnce.Do(func() {
		testAppTplData, testAppTplErr = buildStoreTemplate(func(st *store.Store) error {
			if err := st.Exec(`INSERT INTO libraries(id, type, version) VALUES(1, 'user', 10)`); err != nil {
				return err
			}
			ctx := context.Background()
			put := func(typ sync.ObjectType, key string, data map[string]any) error {
				return st.PutObject(ctx, testLib, typ, &sync.Object{Key: key, Version: 3, Synced: true, Data: data})
			}
			if err := put(sync.TypeCollection, "POESIA01", map[string]any{"name": "诗歌", "parentCollection": false}); err != nil {
				return err
			}
			if err := put(sync.TypeCollection, "NOVELA01", map[string]any{"name": "小说", "parentCollection": false}); err != nil {
				return err
			}
			books := []struct{ key, title, last string }{
				{"ITEMAAAA", "雾中的拱门", "张三"},
				{"ITEMBBBB", "海边的灯塔", "李四"},
				{"ITEMCCCC", "旧城的雨", "王五"},
			}
			for _, b := range books {
				data := map[string]any{"itemType": "book", "title": b.title, "date": "1966",
					"creators":    []any{map[string]any{"creatorType": "author", "lastName": b.last, "firstName": "X"}},
					"collections": []any{}, "dateAdded": "2024-01-01 00:00:00", "dateModified": "2024-01-01 00:00:00"}
				if b.key == "ITEMCCCC" {
					data["collections"] = []any{"POESIA01"}
				}
				if err := put(sync.TypeItem, b.key, data); err != nil {
					return err
				}
			}
			if err := put(sync.TypeItem, "NOTEAAAA", map[string]any{"itemType": "note", "parentItem": "ITEMAAAA", "note": "<p>读完于 2020</p>"}); err != nil {
				return err
			}
			return put(sync.TypeItem, "ATTAAAAA", map[string]any{"itemType": "attachment", "parentItem": "ITEMAAAA", "linkMode": "imported_file",
				"title": "雾中的拱门.pdf", "contentType": "application/pdf", "filename": "paper.pdf"})
		})
	})
	if testAppTplErr != nil {
		t.Fatal(testAppTplErr)
	}
	return testAppTplData
}

func drainV1UI(a *App) {
	for {
		a.imp.mu.Lock()
		q := a.imp.queue
		a.imp.queue = nil
		a.imp.mu.Unlock()
		if len(q) == 0 {
			return
		}
		for _, fn := range q {
			fn()
		}
	}
}
