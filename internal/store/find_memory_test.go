package store

import (
	"fmt"
	"path/filepath"
	"testing"
)

func TestSearchCorpusLazyAndReleasable(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "gotero.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var stmts []Stmt
	// Use sparse IDs to verify batch range scanning handles gaps cleanly.
	ids := []int64{1, 2, 3, 50000, 50001}
	for _, id := range ids {
		stmts = append(stmts,
			Stmt{SQL: `INSERT INTO items(id, library, key, type, parent, title, date, added, modified, deleted, listable) VALUES(?,1,?,?,?,?,?,?,?,0,1)`,
				Args: []any{id, fmt.Sprintf("KEY%05d", id), "journalArticle", 0, fmt.Sprintf("Paper %d", id), "2025-01-01", "2025-01-01", "2025-01-01"}},
			Stmt{SQL: `INSERT INTO fields(item, name, val) VALUES(?,?,?)`, Args: []any{id, "title", fmt.Sprintf("Memory Study %d", id)}},
			Stmt{SQL: `INSERT INTO fields(item, name, val) VALUES(?,?,?)`, Args: []any{id, "date", "2025-01-01"}},
		)
	}
	if err := st.Batch(stmts); err != nil {
		t.Fatal(err)
	}

	// WarmFind should NOT eagerly allocate the in-memory search corpus.
	st.WarmFind()
	st.fnd.mu.Lock()
	hasCorpus := st.fnd.c != nil
	st.fnd.mu.Unlock()
	if hasCorpus {
		t.Fatal("WarmFind eagerly built in-memory corpus; want lazy on-demand build")
	}

	// Find builds the corpus on demand and matches across sparse IDs.
	res, err := st.Find([]Condition{{Condition: "quicksearch-fields", Operator: "contains", Value: "Memory Study 50001"}}, FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Match[50001] || len(res.Match) != 1 {
		t.Fatalf("unexpected Find match: %+v", res.Match)
	}

	// ReleaseSearchCache frees the in-memory corpus cleanly.
	st.ReleaseSearchCache()
	st.fnd.mu.Lock()
	hasCorpus = st.fnd.c != nil
	st.fnd.mu.Unlock()
	if hasCorpus {
		t.Fatal("ReleaseSearchCache did not clear in-memory corpus")
	}
}
