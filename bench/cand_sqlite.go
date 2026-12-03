package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gotero/tokenize"

	_ "modernc.org/sqlite"
)

type stmt struct {
	sql  string
	args []any
}

type conn interface {
	Exec(sql string, args ...any) error
	Query(sql string, args ...any) ([]string, [][]any, error)
	Close() error
}

type bulk interface {
	Bulk(stmts []stmt) error
}

type sqlStore struct {
	dir    string
	file   string
	c      conn
	native bool
}

func newSQLStore(native bool) *sqlStore { return &sqlStore{native: native} }

func (s *sqlStore) Name() string {
	if s.native {
		return "sqlite-native"
	}
	return "sqlite-modernc"
}

func (s *sqlStore) Open(dir string) error {
	s.dir = dir
	s.file = filepath.Join(dir, "gotero.db")
	if s.native {
		c, err := openNative(s.file)
		if err != nil {
			return err
		}
		s.c = c
	} else {
		c, err := openModernc(s.file)
		if err != nil {
			return err
		}
		s.c = c
	}
	for _, p := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		"PRAGMA page_size=8192",
		"PRAGMA cache_size=-32000",
	} {
		if err := s.c.Exec(p); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
	}
	return nil
}

const ddl = `
CREATE TABLE items(id INTEGER PRIMARY KEY, key TEXT, type TEXT, title TEXT, creators TEXT, date TEXT, added TEXT, modified TEXT);
CREATE TABLE colls(id INTEGER PRIMARY KEY, name TEXT, parent INTEGER);
CREATE TABLE members(coll INTEGER, item INTEGER, PRIMARY KEY(coll,item));
CREATE VIRTUAL TABLE fts USING fts5(title, creators, body, tokenize='unicode61');
`

func (s *sqlStore) Import(c *Corpus) error {
	for _, d := range strings.Split(ddl, ";") {
		if strings.TrimSpace(d) == "" {
			continue
		}
		if err := s.c.Exec(d); err != nil {
			return fmt.Errorf("ddl %q: %w", d, err)
		}
	}
	var stmts []stmt
	add := func(q string, args ...any) {
		stmts = append(stmts, stmt{sql: q, args: args})
	}
	for _, d := range c.Docs {
		add(`INSERT INTO items(id,key,type,title,creators,date,added,modified) VALUES(?,?,?,?,?,?,?,?)`,
			d.ID, d.Key, d.Type, d.Title, d.Creators, d.Date, d.Added, d.Modified)
		add(`INSERT INTO fts(rowid,title,creators,body) VALUES(?,?,?,?)`,
			d.ID, tokenize.Index(d.Title), tokenize.Index(d.Creators), tokenize.Index(d.Text))
	}
	for _, cl := range c.Colls {
		add(`INSERT INTO colls(id,name,parent) VALUES(?,?,?)`, cl.ID, cl.Name, cl.Parent)
	}
	for cid, ids := range c.Mem {
		for _, id := range ids {
			add(`INSERT INTO members(coll,item) VALUES(?,?)`, cid, id)
		}
	}
	if b, ok := s.c.(bulk); ok {
		if err := b.Bulk(stmts); err != nil {
			return fmt.Errorf("bulk: %w", err)
		}
	} else {
		if err := s.c.Exec("BEGIN"); err != nil {
			return fmt.Errorf("begin: %w", err)
		}
		for i, st := range stmts {
			if err := s.c.Exec(st.sql, st.args...); err != nil {
				return fmt.Errorf("stmt %d: %w", i, err)
			}
		}
		if err := s.c.Exec("COMMIT"); err != nil {
			return fmt.Errorf("commit: %w", err)
		}
	}
	if err := s.c.Exec("PRAGMA optimize"); err != nil {
		return fmt.Errorf("optimize: %w", err)
	}
	return nil
}

func (s *sqlStore) Search(q string, limit int) ([]Hit, error) {
	expr, like := tokenize.Query(q)
	if expr == "" {
		if like == "" {
			return nil, nil
		}
		_, vals, err := s.c.Query(`SELECT id,title,creators FROM items WHERE title LIKE ? OR creators LIKE ? LIMIT ?`, like, like, limit)
		if err != nil {
			return nil, err
		}
		return hits(vals), nil
	}
	_, vals, err := s.c.Query(`SELECT i.id, i.title, i.creators FROM fts f JOIN items i ON i.id=f.rowid
		WHERE fts MATCH ? ORDER BY bm25(fts, 6.0, 3.0, 1.0) LIMIT ?`, expr, limit)
	if err != nil {
		return nil, err
	}
	return hits(vals), nil
}

func hits(vals [][]any) []Hit {
	out := make([]Hit, 0, len(vals))
	for _, v := range vals {
		out = append(out, Hit{ID: v[0].(int64), Title: str(v[1]), Creators: str(v[2])})
	}
	return out
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	}
	return fmt.Sprint(v)
}

func (s *sqlStore) Collections() ([]CollRow, error) {
	_, vals, err := s.c.Query(`SELECT c.id, c.name, (SELECT count(*) FROM members m WHERE m.coll=c.id) FROM colls c ORDER BY c.id`)
	if err != nil {
		return nil, err
	}
	out := make([]CollRow, 0, len(vals))
	for _, v := range vals {
		out = append(out, CollRow{ID: v[0].(int64), Name: str(v[1]), Count: int(v[2].(int64))})
	}
	return out, nil
}

func (s *sqlStore) ItemList(coll int64, sortBy string) ([]Row, error) {
	_, vals, err := s.c.Query(`SELECT i.id, i.title, i.creators, i.date FROM members m JOIN items i ON i.id=m.item WHERE m.coll=? ORDER BY i.title LIMIT 5000`, coll)
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(vals))
	for _, v := range vals {
		out = append(out, Row{ID: v[0].(int64), Title: str(v[1]), Creators: str(v[2]), Date: str(v[3])})
	}
	return out, nil
}

func (s *sqlStore) Close() error { return s.c.Close() }

func (s *sqlStore) SizeBytes() int64 {
	var n int64
	filepath.Walk(s.dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			n += info.Size()
		}
		return nil
	})
	return n
}

type moderncConn struct{ db *sql.DB }

func openModernc(path string) (conn, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return &moderncConn{db: db}, nil
}

func (c *moderncConn) Exec(q string, args ...any) error {
	_, err := c.db.Exec(q, args...)
	return err
}

func (c *moderncConn) Query(q string, args ...any) ([]string, [][]any, error) {
	rows, err := c.db.Query(q, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, err
	}
	var out [][]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, err
		}
		out = append(out, vals)
	}
	return cols, out, rows.Err()
}

func (c *moderncConn) Close() error { return c.db.Close() }
