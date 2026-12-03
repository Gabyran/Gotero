package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	hawdb "github.com/nowledge-co/hawdb/bindings/go"
	"gotero/tokenize"
)

type hawdbStore struct {
	dir  string
	db   *hawdb.DB
	note string
}

func newHawDB() *hawdbStore { return &hawdbStore{} }

func (h *hawdbStore) Name() string { return "hawdb" }

func (h *hawdbStore) Open(dir string) error {
	h.dir = filepath.Join(dir, "hawdb")
	db, err := hawdb.Open(h.dir)
	if err != nil {
		return err
	}
	h.db = db
	return nil
}

func (h *hawdbStore) Import(c *Corpus) error {
	for _, ddl := range []string{
		"CREATE INDEX ON :Doc(id)",
		"CREATE INDEX ON :Coll(id)",
	} {
		if err := h.db.Exec(ddl, nil); err != nil {
			return fmt.Errorf("%s: %w", ddl, err)
		}
	}
	if err := h.db.Exec("CREATE FULLTEXT INDEX ON :Doc(body)", nil); err != nil {
		h.note = "fulltext index: " + err.Error()
	}

	const batch = 200
	docs := make([]map[string]any, 0, batch)
	flush := func() error {
		if len(docs) == 0 {
			return nil
		}
		err := h.db.Exec(`UNWIND $rows AS row CREATE (:Doc {id: row.id, key: row.key, title: row.title, creators: row.creators, body: row.body, date: row.date, type: row.type})`,
			map[string]any{"rows": docs})
		docs = docs[:0]
		return err
	}
	for i, d := range c.Docs {
		docs = append(docs, map[string]any{
			"id": int64(d.ID), "key": d.Key, "title": d.Title, "creators": d.Creators,
			"body": tokenize.Index(d.Title + " " + d.Creators + " " + d.Text),
			"date": d.Date, "type": d.Type,
		})
		if len(docs) == batch {
			if err := flush(); err != nil {
				return fmt.Errorf("docs at %d: %w", i, err)
			}
		}
	}
	if err := flush(); err != nil {
		return fmt.Errorf("docs tail: %w", err)
	}

	colls := make([]map[string]any, 0, len(c.Colls))
	for _, cl := range c.Colls {
		colls = append(colls, map[string]any{"id": cl.ID, "name": cl.Name, "parent": cl.Parent})
	}
	if err := h.db.Exec(`UNWIND $rows AS row CREATE (:Coll {id: row.id, name: row.name, parent: row.parent})`, map[string]any{"rows": colls}); err != nil {
		return fmt.Errorf("colls: %w", err)
	}

	mem := make([]map[string]any, 0, batch)
	for cid, ids := range c.Mem {
		for _, id := range ids {
			mem = append(mem, map[string]any{"doc": id, "coll": cid})
			if len(mem) == batch {
				if err := h.db.Exec(`UNWIND $rows AS row MATCH (d:Doc {id: row.doc}), (c:Coll {id: row.coll}) CREATE (d)-[:IN]->(c)`, map[string]any{"rows": mem}); err != nil {
					return fmt.Errorf("members: %w", err)
				}
				mem = mem[:0]
			}
		}
	}
	if len(mem) > 0 {
		if err := h.db.Exec(`UNWIND $rows AS row MATCH (d:Doc {id: row.doc}), (c:Coll {id: row.coll}) CREATE (d)-[:IN]->(c)`, map[string]any{"rows": mem}); err != nil {
			return fmt.Errorf("members tail: %w", err)
		}
	}
	return nil
}

func (h *hawdbStore) Search(q string, limit int) ([]Hit, error) {
	toks := tokenize.Tokens(q)
	if len(toks) == 0 {
		return nil, nil
	}
	params := map[string]any{}
	conds := make([]string, 0, len(toks))
	seen := map[string]bool{}
	for _, t := range toks {
		if seen[t] {
			continue
		}
		seen[t] = true
		name := fmt.Sprintf("t%d", len(conds))
		conds = append(conds, "d.body CONTAINS $"+name)
		params[name] = t
	}
	params["limit"] = int64(limit)
	query := `MATCH (d:Doc) WHERE ` + strings.Join(conds, " AND ") +
		` RETURN d.id AS id, d.title AS title, d.creators AS creators LIMIT 50`
	res, err := h.db.Query(query, params)
	if err != nil {
		return nil, err
	}
	out := make([]Hit, 0, len(res.Rows))
	for _, row := range res.Rows {
		out = append(out, Hit{ID: toI64(row[0]), Title: toStr(row[1]), Creators: toStr(row[2])})
	}
	return out, nil
}

func (h *hawdbStore) Collections() ([]CollRow, error) {
	res, err := h.db.Query(`MATCH (c:Coll) OPTIONAL MATCH (d:Doc)-[:IN]->(c) RETURN c.id AS id, c.name AS name, count(d) AS n ORDER BY c.id`, nil)
	if err != nil {
		return nil, err
	}
	out := make([]CollRow, 0, len(res.Rows))
	for _, row := range res.Rows {
		out = append(out, CollRow{ID: toI64(row[0]), Name: toStr(row[1]), Count: int(toI64(row[2]))})
	}
	return out, nil
}

func (h *hawdbStore) ItemList(coll int64, sortBy string) ([]Row, error) {
	res, err := h.db.Query(`MATCH (d:Doc)-[:IN]->(c:Coll {id: $coll}) RETURN d.id AS id, d.title AS title, d.creators AS creators, d.date AS date ORDER BY d.title LIMIT 5000`, map[string]any{"coll": coll})
	if err != nil {
		return nil, err
	}
	out := make([]Row, 0, len(res.Rows))
	for _, row := range res.Rows {
		out = append(out, Row{ID: toI64(row[0]), Title: toStr(row[1]), Creators: toStr(row[2]), Date: toStr(row[3])})
	}
	return out, nil
}

func (h *hawdbStore) Close() error { return h.db.Close() }

func (h *hawdbStore) SizeBytes() int64 {
	var n int64
	filepath.Walk(h.dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && info.Mode().IsRegular() {
			n += info.Size()
		}
		return nil
	})
	return n
}

func toI64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	}
	return 0
}

func toStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
