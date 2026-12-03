package main

import (
	"context"

	"github.com/egoist/mygo/plugins/sqlite"
)

type nativeConn struct{ db *sqlite.DB }

func openNative(path string) (conn, error) {
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	if err != nil {
		return nil, err
	}
	return &nativeConn{db: db}, nil
}

func (c *nativeConn) Exec(q string, args ...any) error {
	_, err := c.db.Execute(context.Background(), q, args...)
	return err
}

func (c *nativeConn) Query(q string, args ...any) ([]string, [][]any, error) {
	rows, err := c.db.Query(context.Background(), q, args...)
	if err != nil {
		return nil, nil, err
	}
	return rows.Columns, rows.Values, nil
}

func (c *nativeConn) Bulk(stmts []stmt) error {
	out := make([]sqlite.Statement, len(stmts))
	for i, st := range stmts {
		out[i] = sqlite.Statement{SQL: st.sql, Args: st.args}
	}
	_, err := c.db.Transaction(context.Background(), out)
	return err
}

func (c *nativeConn) Close() error { return c.db.Close() }
