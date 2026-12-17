package store

import (
	"context"
	_ "embed"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/plugins/sqlite"
)

//go:embed schema.sql
var schemaSQL string

type Store struct {
	db         *sqlite.DB
	ctx        context.Context
	dir        string
	path       string
	gen        atomic.Int64
	closed     atomic.Bool
	changeMu   sync.Mutex
	changeSubs map[uint64]chan struct{}
	changeSeq  uint64
	fnd        finder
	webdav     *webdavSyncState
	prefMu     sync.RWMutex
	prefVals   map[string]string
	prefLoaded bool
	prefSeq    uint64
	opMu       sync.RWMutex
	backupMu   sync.Mutex
}

func (s *Store) SubscribeChanges() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	if s == nil {
		return ch, func() {}
	}
	s.changeMu.Lock()
	if s.changeSubs == nil {
		s.changeSubs = map[uint64]chan struct{}{}
	}
	s.changeSeq++
	id := s.changeSeq
	s.changeSubs[id] = ch
	s.changeMu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			s.changeMu.Lock()
			delete(s.changeSubs, id)
			s.changeMu.Unlock()
		})
	}
}

func (s *Store) notifyChanges() {
	s.changeMu.Lock()
	for _, ch := range s.changeSubs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.changeMu.Unlock()
}

func Open(path string) (*Store, error) {
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{BusyTimeout: 5_000_000_000})
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, ctx: context.Background(), dir: filepath.Dir(path), path: path}
	for _, stmt := range strings.Split(schemaSQL, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := db.Execute(s.ctx, stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("schema: %w", err)
		}
	}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	cols := map[string]bool{}
	r, err := s.Query(`PRAGMA table_info(items)`)
	if err != nil {
		return err
	}
	for r.Next() {
		cols[r.Str("name")] = true
	}
	if !cols["parent_key"] {
		if err := s.Exec(`ALTER TABLE items ADD COLUMN parent_key TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if !cols["listable"] {
		if err := s.Exec(`ALTER TABLE items ADD COLUMN listable INTEGER NOT NULL DEFAULT 1`); err != nil {
			return err
		}
		if err := s.Exec(`UPDATE items SET listable=0 WHERE type IN ('annotation','attachment','note')`); err != nil {
			return err
		}
		if err := s.Exec(`CREATE INDEX IF NOT EXISTS items_list ON items(listable, title)`); err != nil {
			return err
		}
	}
	if err := s.Exec(`UPDATE items SET listable=1 WHERE listable=0 AND parent=0 AND parent_key='' AND type IN ('attachment','note')`); err != nil {
		return err
	}
	ccols := map[string]bool{}
	cr, err := s.Query(`PRAGMA table_info(collections)`)
	if err != nil {
		return err
	}
	for cr.Next() {
		ccols[cr.Str("name")] = true
	}
	if !ccols["parent_key"] {
		if err := s.Exec(`ALTER TABLE collections ADD COLUMN parent_key TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if err := s.migrateCompleteFold(); err != nil {
		return err
	}
	return s.initWebDAVSync()
}

func OpenRO(path string) (*Store, error) {
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: 5_000_000_000})
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, ctx: context.Background(), dir: filepath.Dir(path)}
	_, _ = db.Execute(s.ctx, `PRAGMA cache_size=-2000`)
	_, _ = db.Execute(s.ctx, `PRAGMA temp_store=FILE`)
	_, _ = db.Execute(s.ctx, `PRAGMA mmap_size=0`)
	return s, nil
}

func OpenRaw(path string) (*Store, error) {
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{BusyTimeout: 5_000_000_000})
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, ctx: context.Background(), dir: filepath.Dir(path)}
	_, _ = db.Execute(s.ctx, `PRAGMA cache_size=-2000`)
	_, _ = db.Execute(s.ctx, `PRAGMA temp_store=FILE`)
	_, _ = db.Execute(s.ctx, `PRAGMA mmap_size=0`)
	return s, nil
}

func (s *Store) ShrinkMemory() {
	if s == nil || s.db == nil {
		return
	}
	_, _ = s.db.Execute(s.ctx, `PRAGMA shrink_memory`)
}

func (s *Store) Close() error {
	s.closed.Store(true)
	s.ReleaseSearchCache()
	return s.db.Close()
}

type Stmt struct {
	SQL  string
	Args []any
}

func containsPrefsSQL(q string) bool {
	return strings.Contains(strings.ToLower(q), "prefs")
}

func (s *Store) Exec(q string, args ...any) error {
	s.opMu.RLock()
	s.gen.Add(1)
	_, err := s.db.Execute(s.ctx, q, args...)
	s.opMu.RUnlock()
	if err == nil {
		if containsPrefsSQL(q) {
			s.invalidatePrefs()
		}
		s.notifyChanges()
	}
	return err
}

func (s *Store) Batch(stmts []Stmt) error {
	if len(stmts) == 0 {
		return nil
	}
	s.opMu.RLock()
	s.gen.Add(1)
	touchesPrefs := false
	out := make([]sqlite.Statement, len(stmts))
	for i, st := range stmts {
		if !touchesPrefs && containsPrefsSQL(st.SQL) {
			touchesPrefs = true
		}
		out[i] = sqlite.Statement{SQL: st.SQL, Args: st.Args}
	}
	_, err := s.db.Transaction(s.ctx, out)
	s.opMu.RUnlock()
	if err == nil {
		if touchesPrefs {
			s.invalidatePrefs()
		}
		s.notifyChanges()
	}
	return err
}

type Rows struct {
	cols []string
	vals [][]any
	i    int
}

func (s *Store) Query(q string, args ...any) (*Rows, error) {
	if s == nil || s.db == nil {
		return nil, sqlite.ErrClosed
	}
	r, err := s.db.Query(s.ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return &Rows{cols: r.Columns, vals: r.Values, i: -1}, nil
}

func (r *Rows) Next() bool {
	if r.i+1 >= len(r.vals) {
		return false
	}
	r.i++
	return true
}

func (r *Rows) idx(name string) int {
	for i, c := range r.cols {
		if c == name {
			return i
		}
	}
	return -1
}

func (r *Rows) Int(name string) int64 {
	i := r.idx(name)
	if i < 0 {
		return 0
	}
	return toInt(r.vals[r.i][i])
}

func (r *Rows) Str(name string) string {
	i := r.idx(name)
	if i < 0 {
		return ""
	}
	return toString(r.vals[r.i][i])
}

func (r *Rows) Len() int { return len(r.vals) }

func toInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case nil:
		return 0
	}
	return 0
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return fmt.Sprint(x)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}
