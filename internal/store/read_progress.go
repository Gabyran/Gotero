package store

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	ReadKindPDF  = "pdf"
	ReadKindFlow = "flow"

	readProgressChunk = 200
	readProgressTotal = 1000
)

type ReadProgress struct {
	Item    int64
	Parent  int64
	Kind    string
	Pct     int
	Pos     int
	Total   int
	Updated int64
}

func progressPct(pos, total int) int {
	if pos <= 0 || total <= 0 {
		return 0
	}
	pct := (pos*200 + total) / (2 * total)
	if pct > 100 {
		return 100
	}
	if pct < 1 {
		return 1
	}
	return pct
}

func progressMarks(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func progressArgs(ids []int64) []any {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return args
}

func progressChunks(ids []int64, each func([]int64) error) error {
	for len(ids) > 0 {
		n := readProgressChunk
		if n > len(ids) {
			n = len(ids)
		}
		if err := each(ids[:n]); err != nil {
			return err
		}
		ids = ids[n:]
	}
	return nil
}

func (s *Store) SaveReadProgress(key, kind string, pos, total int) (ReadProgress, bool) {
	pct := progressPct(pos, total)
	if pct <= 0 {
		return ReadProgress{}, false
	}
	id, err := s.annotationItemID(key)
	if err != nil || id == 0 {
		return ReadProgress{}, false
	}
	now := time.Now().Unix()
	err = s.Exec(`INSERT INTO read_progress(item, kind, pct, pos, total, updated) VALUES(?,?,?,?,?,?)
		ON CONFLICT(item) DO UPDATE SET
			kind=excluded.kind,
			pos=CASE WHEN excluded.pct>=read_progress.pct THEN excluded.pos ELSE read_progress.pos END,
			total=CASE WHEN excluded.pct>=read_progress.pct THEN excluded.total ELSE read_progress.total END,
			pct=MAX(read_progress.pct, excluded.pct),
			updated=excluded.updated`, id, kind, pct, pos, total, now)
	if err != nil {
		return ReadProgress{}, false
	}
	p, ok := s.ReadProgressItem(id)
	return p, ok
}

func (s *Store) ReadProgressItem(id int64) (ReadProgress, bool) {
	r, err := s.Query(`SELECT p.item, i.parent, p.kind, p.pct, p.pos, p.total, p.updated
		FROM read_progress p JOIN items i ON i.id=p.item WHERE p.item=?`, id)
	if err != nil || !r.Next() {
		return ReadProgress{}, false
	}
	return progressRow(r), true
}

func progressRow(r *Rows) ReadProgress {
	return ReadProgress{
		Item:    r.Int("item"),
		Parent:  r.Int("parent"),
		Kind:    r.Str("kind"),
		Pct:     int(r.Int("pct")),
		Pos:     int(r.Int("pos")),
		Total:   int(r.Int("total")),
		Updated: r.Int("updated"),
	}
}

func (s *Store) ReadProgressBatch(ids []int64) ([]ReadProgress, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	const selectProgress = `SELECT p.item, i.parent, p.kind, p.pct, p.pos, p.total, p.updated
		FROM read_progress p JOIN items i ON i.id=p.item`
	if len(ids) > readProgressChunk {
		r, err := s.Query(selectProgress)
		if err != nil {
			return nil, err
		}
		if r.Len() == 0 {
			return nil, nil
		}
		want := make(map[int64]bool, len(ids))
		for _, id := range ids {
			want[id] = true
		}
		out := make([]ReadProgress, 0, r.Len())
		for r.Next() {
			row := progressRow(r)
			if want[row.Item] || want[row.Parent] {
				out = append(out, row)
			}
		}
		return out, nil
	}
	out := make([]ReadProgress, 0, len(ids))
	err := progressChunks(ids, func(chunk []int64) error {
		marks := progressMarks(len(chunk))
		for _, q := range []string{selectProgress + ` WHERE i.parent IN (` + marks + `)`, selectProgress + ` WHERE p.item IN (` + marks + `)`} {
			r, err := s.Query(q, progressArgs(chunk)...)
			if err != nil {
				return err
			}
			for r.Next() {
				out = append(out, progressRow(r))
			}
		}
		return nil
	})
	return out, err
}

func (s *Store) readTargets(ids []int64) ([]int64, error) {
	var out []int64
	err := progressChunks(ids, func(chunk []int64) error {
		marks := progressMarks(len(chunk))
		args := append(progressArgs(chunk), progressArgs(chunk)...)
		r, err := s.Query(`SELECT id FROM items WHERE deleted=0 AND type='attachment'
			AND (id IN (`+marks+`) OR parent IN (`+marks+`))`, args...)
		if err != nil {
			return err
		}
		for r.Next() {
			out = append(out, r.Int("id"))
		}
		return nil
	})
	return out, err
}

func (s *Store) MarkReadProgress(ids []int64) (int, error) {
	targets, err := s.readTargets(ids)
	if err != nil || len(targets) == 0 {
		return 0, err
	}
	now := time.Now().Unix()
	stmts := make([]Stmt, len(targets))
	for i, id := range targets {
		stmts[i] = Stmt{SQL: `INSERT INTO read_progress(item, kind, pct, pos, total, updated) VALUES(?,'',100,0,0,?)
			ON CONFLICT(item) DO UPDATE SET
				pct=100,
				pos=CASE WHEN read_progress.total>0 THEN read_progress.total ELSE read_progress.pos END,
				updated=excluded.updated`, Args: []any{id, now}}
	}
	if err := s.Batch(stmts); err != nil {
		return 0, err
	}
	return len(targets), nil
}

func (s *Store) ClearReadProgress(ids []int64) (int, error) {
	n := 0
	err := progressChunks(ids, func(chunk []int64) error {
		marks := progressMarks(len(chunk))
		args := append(progressArgs(chunk), progressArgs(chunk)...)
		r, err := s.Query(`SELECT count(*) AS n FROM read_progress WHERE item IN (`+marks+`)
			OR item IN (SELECT id FROM items WHERE parent IN (`+marks+`))`, args...)
		if err != nil {
			return err
		}
		if r.Next() {
			n += int(r.Int("n"))
		}
		return s.clearReadProgressItems(chunk)
	})
	return n, err
}

func (s *Store) clearReadProgressItems(ids []int64) error {
	return progressChunks(ids, func(chunk []int64) error {
		marks := progressMarks(len(chunk))
		args := append(progressArgs(chunk), progressArgs(chunk)...)
		return s.Exec(`DELETE FROM read_progress WHERE item IN (`+marks+`)
			OR item IN (SELECT id FROM items WHERE parent IN (`+marks+`))`, args...)
	})
}

type progressSeed struct {
	item  int64
	kind  string
	pct   int
	pos   int
	total int
}

func (s *Store) BackfillReadProgress() (int, error) {
	r, err := s.Query(`SELECT v.item, v.state, a.content_type AS ct, coalesce(f.total_pages,0) AS pages
		FROM view_state v
		JOIN items i ON i.id=v.item
		JOIN attachments a ON a.item=i.id
		LEFT JOIN fulltext_doc f ON f.item=i.id
		WHERE i.deleted=0 AND a.content_type IN ('application/pdf','application/caj','application/epub+zip','text/html','application/xhtml+xml')
		AND NOT EXISTS(SELECT 1 FROM read_progress p WHERE p.item=v.item)`)
	if err != nil {
		return 0, err
	}
	var seeds []progressSeed
	for r.Next() {
		var st struct {
			PageIndex *int `json:"pageIndex"`
			Pct       int  `json:"pct"`
		}
		if json.Unmarshal([]byte(r.Str("state")), &st) != nil {
			continue
		}
		if ct := r.Str("ct"); ct == "application/pdf" || ct == "application/caj" {
			if st.PageIndex == nil {
				continue
			}
			pages := int(r.Int("pages"))
			pct := progressPct(*st.PageIndex+1, pages)
			if pct <= 0 {
				continue
			}
			seeds = append(seeds, progressSeed{item: r.Int("item"), kind: ReadKindPDF, pct: pct, pos: *st.PageIndex + 1, total: pages})
			continue
		}
		if st.Pct <= 0 || st.Pct > 100 {
			continue
		}
		seeds = append(seeds, progressSeed{item: r.Int("item"), kind: ReadKindFlow, pct: st.Pct, pos: st.Pct * readProgressTotal / 100, total: readProgressTotal})
	}
	now := time.Now().Unix()
	stmts := make([]Stmt, 0, len(seeds))
	for _, sd := range seeds {
		stmts = append(stmts, Stmt{SQL: `INSERT INTO read_progress(item, kind, pct, pos, total, updated) VALUES(?,?,?,?,?,?)
			ON CONFLICT(item) DO NOTHING`, Args: []any{sd.item, sd.kind, sd.pct, sd.pos, sd.total, now}})
	}
	if err := s.Batch(stmts); err != nil {
		return 0, err
	}
	return len(stmts), nil
}
