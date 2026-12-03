package store

import (
	"fmt"
	"strings"
)

type MatrixColumn struct {
	ID   int64
	Name string
	Ord  int
}

func (s *Store) MatrixColumns() ([]MatrixColumn, error) {
	r, err := s.Query(`SELECT id, name, ord FROM matrix_columns ORDER BY ord, id`)
	if err != nil {
		return nil, err
	}
	out := make([]MatrixColumn, 0, r.Len())
	for r.Next() {
		out = append(out, MatrixColumn{ID: r.Int("id"), Name: r.Str("name"), Ord: int(r.Int("ord"))})
	}
	return out, nil
}

func (s *Store) AddMatrixColumn(name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("store: empty matrix column name")
	}
	var ord int64
	if r, err := s.Query(`SELECT COALESCE(MAX(ord), -1) + 1 AS n FROM matrix_columns`); err == nil && r.Next() {
		ord = r.Int("n")
	}
	if err := s.Exec(`INSERT INTO matrix_columns(name, ord) VALUES(?,?)`, name, ord); err != nil {
		return 0, err
	}
	r, err := s.Query(`SELECT id FROM matrix_columns WHERE name=? ORDER BY id DESC LIMIT 1`, name)
	if err != nil {
		return 0, err
	}
	if !r.Next() {
		return 0, fmt.Errorf("store: matrix column %q did not persist", name)
	}
	return r.Int("id"), nil
}

func (s *Store) RenameMatrixColumn(id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("store: empty matrix column name")
	}
	return s.Exec(`UPDATE matrix_columns SET name=? WHERE id=?`, name, id)
}

func (s *Store) DeleteMatrixColumn(id int64) error {
	return s.Batch([]Stmt{
		{SQL: `DELETE FROM matrix_cells WHERE col=?`, Args: []any{id}},
		{SQL: `DELETE FROM matrix_columns WHERE id=?`, Args: []any{id}},
	})
}

func (s *Store) MoveMatrixColumn(id int64, to int) error {
	cols, err := s.MatrixColumns()
	if err != nil {
		return err
	}
	from := -1
	for i, c := range cols {
		if c.ID == id {
			from = i
		}
	}
	if from < 0 {
		return fmt.Errorf("store: matrix column %d not found", id)
	}
	if to < 0 {
		to = 0
	}
	if to >= len(cols) {
		to = len(cols) - 1
	}
	if to == from {
		return nil
	}
	col := cols[from]
	cols = append(cols[:from], cols[from+1:]...)
	cols = append(cols[:to], append([]MatrixColumn{col}, cols[to:]...)...)
	stmts := make([]Stmt, 0, len(cols))
	for i, c := range cols {
		stmts = append(stmts, Stmt{SQL: `UPDATE matrix_columns SET ord=? WHERE id=?`, Args: []any{i, c.ID}})
	}
	return s.Batch(stmts)
}

func (s *Store) MatrixCells(items []int64, cols []int64) (map[int64]map[int64]string, error) {
	out := map[int64]map[int64]string{}
	if len(items) == 0 || len(cols) == 0 {
		return out, nil
	}
	r, err := s.Query(`SELECT item, col, val FROM matrix_cells WHERE item IN (` + joinIDs(items) + `) AND col IN (` + joinIDs(cols) + `)`)
	if err != nil {
		return nil, err
	}
	for r.Next() {
		item, col := r.Int("item"), r.Int("col")
		if out[item] == nil {
			out[item] = map[int64]string{}
		}
		out[item][col] = r.Str("val")
	}
	return out, nil
}

func (s *Store) MatrixCell(item, col int64) (string, error) {
	r, err := s.Query(`SELECT val FROM matrix_cells WHERE item=? AND col=?`, item, col)
	if err != nil {
		return "", err
	}
	if r.Next() {
		return r.Str("val"), nil
	}
	return "", nil
}

func (s *Store) SetMatrixCell(item, col int64, val string) error {
	if strings.TrimSpace(val) == "" {
		return s.Exec(`DELETE FROM matrix_cells WHERE item=? AND col=?`, item, col)
	}
	return s.Exec(`INSERT INTO matrix_cells(item, col, val) VALUES(?,?,?) ON CONFLICT(item, col) DO UPDATE SET val=excluded.val`, item, col, val)
}
