package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gotero/internal/store"
	"gotero/internal/termbase"
	"gotero/internal/vocab"
)

func init() {
	RegisterDefaults(registerScholarActions)
}

func registerScholarActions(r *Registry) {
	// --- journal ranks / cited counts -------------------------------------
	r.Register(Action{
		Name:        "jrank.list",
		MCPName:     "list_journal_ranks",
		Description: "List cached journal rank records.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			if err := DecodeArgs(raw, &struct{}{}); err != nil {
				return Result{}, err
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			rows, err := st.LoadJournalRanks()
			if err != nil {
				return Result{}, err
			}
			out := make([]map[string]any, 0, len(rows))
			for _, row := range rows {
				out = append(out, map[string]any{
					"key":     row.Key,
					"name":    row.Name,
					"data":    row.Data,
					"found":   row.Found,
					"fetched": row.Fetched,
				})
			}
			return Result{Data: map[string]any{"ranks": out}, Summary: fmt.Sprintf("%d journal ranks", len(out))}, nil
		},
	})

	r.Register(Action{
		Name:        "cited.list",
		MCPName:     "list_cited_counts",
		Description: "List cached citation-count records.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			if err := DecodeArgs(raw, &struct{}{}); err != nil {
				return Result{}, err
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			rows, err := st.LoadCitedCounts()
			if err != nil {
				return Result{}, err
			}
			out := make([]map[string]any, 0, len(rows))
			for _, row := range rows {
				out = append(out, map[string]any{
					"key":     row.Key,
					"data":    row.Data,
					"fetched": row.Fetched,
				})
			}
			return Result{Data: map[string]any{"counts": out}, Summary: fmt.Sprintf("%d cited counts", len(out))}, nil
		},
	})

	// --- comparison matrix -------------------------------------------------
	r.Register(Action{
		Name:        "matrix.columns",
		MCPName:     "list_matrix_columns",
		Description: "List comparison-matrix columns.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			if err := DecodeArgs(raw, &struct{}{}); err != nil {
				return Result{}, err
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			cols, err := st.MatrixColumns()
			if err != nil {
				return Result{}, err
			}
			return Result{Data: map[string]any{"columns": matrixColumnsJSON(cols)}, Summary: fmt.Sprintf("%d columns", len(cols))}, nil
		},
	})

	r.Register(Action{
		Name:        "matrix.column.add",
		MCPName:     "add_matrix_column",
		Description: "Add a comparison-matrix column.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"name": StringProp("column name"),
		}, "name"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				Name string `json:"name"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			name := strings.TrimSpace(in.Name)
			if name == "" {
				return Result{}, fmt.Errorf("%w: name is required", ErrInvalidInput)
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			id, err := st.AddMatrixColumn(name)
			if err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"id": id, "name": name},
				Changes: ChangeSet{LibraryDirty: true},
				Summary: "added column " + name,
			}, nil
		},
	})

	r.Register(Action{
		Name:        "matrix.column.delete",
		MCPName:     "delete_matrix_column",
		Description: "Delete a comparison-matrix column and its cells.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"id": IntProp("column id"),
		}, "id"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				ID int64 `json:"id"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			if in.ID <= 0 {
				return Result{}, fmt.Errorf("%w: id is required", ErrInvalidInput)
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			cols, err := st.MatrixColumns()
			if err != nil {
				return Result{}, err
			}
			found := false
			for _, c := range cols {
				if c.ID == in.ID {
					found = true
					break
				}
			}
			if !found {
				return Result{}, fmt.Errorf("%w: matrix column %d", ErrNotFound, in.ID)
			}
			if err := st.DeleteMatrixColumn(in.ID); err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"deleted": in.ID},
				Changes: ChangeSet{LibraryDirty: true},
				Summary: fmt.Sprintf("deleted column %d", in.ID),
			}, nil
		},
	})

	r.Register(Action{
		Name:        "matrix.get",
		MCPName:     "get_matrix",
		Description: "Read matrix columns and the cells for the given items.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"itemKeys": StringArrayProp("item keys"),
		}, "itemKeys"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				ItemKeys []string `json:"itemKeys"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			if len(in.ItemKeys) == 0 {
				return Result{}, fmt.Errorf("%w: itemKeys is required", ErrInvalidInput)
			}
			st, lib, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			ids, err := ResolveItemIDs(st, lib, in.ItemKeys)
			if err != nil {
				return Result{}, err
			}
			cols, err := st.MatrixColumns()
			if err != nil {
				return Result{}, err
			}
			colIDs := make([]int64, 0, len(cols))
			for _, c := range cols {
				colIDs = append(colIDs, c.ID)
			}
			cells, err := st.MatrixCells(ids, colIDs)
			if err != nil {
				return Result{}, err
			}
			rows := make([]map[string]any, 0, len(ids))
			for i, id := range ids {
				row := map[string]any{"key": in.ItemKeys[i]}
				vals := map[string]string{}
				for colID, val := range cells[id] {
					vals[fmt.Sprintf("%d", colID)] = val
				}
				row["cells"] = vals
				rows = append(rows, row)
			}
			return Result{Data: map[string]any{"columns": matrixColumnsJSON(cols), "rows": rows}}, nil
		},
	})

	r.Register(Action{
		Name:        "matrix.set",
		MCPName:     "set_matrix_cell",
		Description: "Set (or clear) one matrix cell value.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"itemKey":  StringProp("item key"),
			"columnId": IntProp("matrix column id"),
			"value":    StringProp("cell value (empty clears the cell)"),
		}, "itemKey", "columnId", "value"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				ItemKey  string `json:"itemKey"`
				ColumnID int64  `json:"columnId"`
				Value    string `json:"value"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			if in.ColumnID <= 0 {
				return Result{}, fmt.Errorf("%w: columnId is required", ErrInvalidInput)
			}
			st, lib, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			id, err := ResolveItemID(st, lib, in.ItemKey)
			if err != nil {
				return Result{}, err
			}
			cols, err := st.MatrixColumns()
			if err != nil {
				return Result{}, err
			}
			found := false
			for _, c := range cols {
				if c.ID == in.ColumnID {
					found = true
					break
				}
			}
			if !found {
				return Result{}, fmt.Errorf("%w: matrix column %d", ErrNotFound, in.ColumnID)
			}
			if err := st.SetMatrixCell(id, in.ColumnID, in.Value); err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"itemKey": in.ItemKey, "columnId": in.ColumnID, "value": in.Value},
				Changes: ChangeSet{LibraryDirty: true, ItemKeys: []string{in.ItemKey}},
				Summary: "set matrix cell",
			}, nil
		},
	})

	// --- vocabulary --------------------------------------------------------
	r.Register(Action{
		Name:        "vocab.list",
		MCPName:     "list_vocab",
		Description: "List vocabulary entries.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"query":   StringProp("search text (term, lemma, context, translation)"),
			"mastery": IntProp("mastery filter: 0 new, 1 learning, 2 known"),
			"limit":   IntProp("maximum rows (default 200)"),
		}),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				Query   string `json:"query"`
				Mastery *int   `json:"mastery"`
				Limit   int    `json:"limit"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			filter := store.VocabFilter{Query: in.Query, Mastery: -1}
			if in.Mastery != nil {
				if *in.Mastery < vocab.MasteryNew || *in.Mastery > vocab.MasteryKnown {
					return Result{}, fmt.Errorf("%w: mastery %d", ErrInvalidInput, *in.Mastery)
				}
				filter.Mastery = *in.Mastery
			}
			list, err := st.VocabList(filter)
			if err != nil {
				return Result{}, err
			}
			limit := ClampLimit(in.Limit, 200, 5000)
			if len(list) > limit {
				list = list[:limit]
			}
			out := make([]map[string]any, 0, len(list))
			for _, e := range list {
				out = append(out, vocabEntryJSON(e))
			}
			return Result{Data: map[string]any{"entries": out}, Summary: fmt.Sprintf("%d vocab entries", len(out))}, nil
		},
	})

	r.Register(Action{
		Name:        "vocab.add",
		MCPName:     "add_vocab",
		Description: "Add a vocabulary entry.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"term":          StringProp("term"),
			"translation":   StringProp("translation"),
			"context":       StringProp("context sentence"),
			"attachmentKey": StringProp("attachment key the term came from"),
			"page":          IntProp("1-based page number"),
		}, "term"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				Term          string `json:"term"`
				Translation   string `json:"translation"`
				Context       string `json:"context"`
				AttachmentKey string `json:"attachmentKey"`
				Page          *int   `json:"page"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			term := strings.TrimSpace(in.Term)
			if term == "" {
				return Result{}, fmt.Errorf("%w: term is required", ErrInvalidInput)
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			now := time.Now()
			entry := vocab.Entry{
				Term:          term,
				Lemma:         vocab.GuessLemma(term),
				Context:       strings.TrimSpace(in.Context),
				Translation:   strings.TrimSpace(in.Translation),
				AttachmentKey: strings.TrimSpace(in.AttachmentKey),
				Added:         vocab.Stamp(now),
				Mastery:       vocab.MasteryNew,
				Step:          -1,
				Due:           vocab.Today(now),
			}
			if in.Page != nil {
				if *in.Page < 1 {
					return Result{}, fmt.Errorf("%w: page must be >= 1", ErrInvalidInput)
				}
				entry.Pos = fmt.Sprintf("page:%d", *in.Page-1)
				entry.PosLabel = fmt.Sprintf("第 %d 页", *in.Page)
			}
			id, err := st.AddVocab(entry)
			if err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"id": id, "term": term},
				Changes: ChangeSet{LibraryDirty: true},
				Summary: "added vocab " + term,
			}, nil
		},
	})

	r.Register(Action{
		Name:        "vocab.delete",
		MCPName:     "delete_vocab",
		Description: "Delete vocabulary entries by id.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"ids": int64ArrayProp("vocabulary ids"),
		}, "ids"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				IDs []int64 `json:"ids"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			if len(in.IDs) == 0 {
				return Result{}, fmt.Errorf("%w: ids is required", ErrInvalidInput)
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			if err := st.VocabDelete(in.IDs); err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"deleted": len(in.IDs)},
				Changes: ChangeSet{LibraryDirty: true},
				Summary: fmt.Sprintf("deleted %d vocab entries", len(in.IDs)),
			}, nil
		},
	})

	// --- term base ---------------------------------------------------------
	r.Register(Action{
		Name:        "term.list",
		MCPName:     "list_terms",
		Description: "List term-base entries.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{}),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			if err := DecodeArgs(raw, &struct{}{}); err != nil {
				return Result{}, err
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			terms, err := st.Terms()
			if err != nil {
				return Result{}, err
			}
			out := make([]map[string]any, 0, len(terms))
			for _, t := range terms {
				out = append(out, map[string]any{
					"id":   t.ID,
					"src":  t.Src,
					"dst":  t.Dst,
					"pair": t.Pair,
					"note": t.Note,
				})
			}
			return Result{Data: map[string]any{"terms": out}, Summary: fmt.Sprintf("%d terms", len(out))}, nil
		},
	})

	r.Register(Action{
		Name:        "term.add",
		MCPName:     "add_term",
		Description: "Add a term-base entry.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"source": StringProp("source term"),
			"target": StringProp("target term"),
			"note":   StringProp("optional note"),
		}, "source", "target"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				Source string `json:"source"`
				Target string `json:"target"`
				Note   string `json:"note"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			src := strings.TrimSpace(in.Source)
			dst := strings.TrimSpace(in.Target)
			if src == "" || dst == "" {
				return Result{}, fmt.Errorf("%w: source and target are required", ErrInvalidInput)
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			id, err := st.AddTerm(termbase.Term{Src: src, Dst: dst, Note: in.Note})
			if err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"id": id, "src": src, "dst": dst},
				Changes: ChangeSet{LibraryDirty: true},
				Summary: "added term " + src,
			}, nil
		},
	})

	r.Register(Action{
		Name:        "term.delete",
		MCPName:     "delete_term",
		Description: "Delete a term-base entry.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"id": IntProp("term id"),
		}, "id"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				ID int64 `json:"id"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			if in.ID <= 0 {
				return Result{}, fmt.Errorf("%w: id is required", ErrInvalidInput)
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			terms, err := st.Terms()
			if err != nil {
				return Result{}, err
			}
			found := false
			for _, t := range terms {
				if t.ID == in.ID {
					found = true
					break
				}
			}
			if !found {
				return Result{}, fmt.Errorf("%w: term %d", ErrNotFound, in.ID)
			}
			if err := st.DeleteTerm(in.ID); err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"deleted": in.ID},
				Changes: ChangeSet{LibraryDirty: true},
				Summary: fmt.Sprintf("deleted term %d", in.ID),
			}, nil
		},
	})

	// --- preferences -------------------------------------------------------
	r.Register(Action{
		Name:        "prefs.get",
		MCPName:     "get_pref",
		Description: "Read a non-sensitive preference value.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"key":      StringProp("preference key"),
			"fallback": StringProp("value returned when unset"),
		}, "key"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				Key      string `json:"key"`
				Fallback string `json:"fallback"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			key := strings.TrimSpace(in.Key)
			if key == "" {
				return Result{}, fmt.Errorf("%w: key is required", ErrInvalidInput)
			}
			if isProtectedPrefKey(key) {
				return Result{}, fmt.Errorf("%w: preference %q is protected", ErrForbidden, key)
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			return Result{Data: map[string]any{"key": key, "value": st.Pref(key, in.Fallback)}}, nil
		},
	})

	r.Register(Action{
		Name:        "prefs.set",
		MCPName:     "set_pref",
		Description: "Write a non-sensitive preference value.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"key":   StringProp("preference key"),
			"value": StringProp("preference value"),
		}, "key", "value"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				Key   string `json:"key"`
				Value string `json:"value"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			key := strings.TrimSpace(in.Key)
			if key == "" {
				return Result{}, fmt.Errorf("%w: key is required", ErrInvalidInput)
			}
			if isProtectedPrefKey(key) {
				return Result{}, fmt.Errorf("%w: preference %q is protected", ErrForbidden, key)
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			if err := st.SetPref(key, in.Value); err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"key": key, "value": in.Value},
				Changes: ChangeSet{PrefsDirty: true},
				Summary: "set pref " + key,
			}, nil
		},
	})

	// --- sync conflicts ----------------------------------------------------
	r.Register(Action{
		Name:        "sync.conflicts",
		MCPName:     "list_sync_conflicts",
		Description: "List WebDAV sync conflicts.",
		Access:      AccessRead,
		InputSchema: ObjectSchema(map[string]any{
			"unresolvedOnly": BoolProp("only unresolved conflicts (default true)"),
		}),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				UnresolvedOnly *bool `json:"unresolvedOnly"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			unresolvedOnly := true
			if in.UnresolvedOnly != nil {
				unresolvedOnly = *in.UnresolvedOnly
			}
			var conflicts []store.WebDAVConflict
			if unresolvedOnly {
				conflicts, err = st.ListUnresolvedConflicts()
			} else {
				conflicts, err = st.ListConflicts()
			}
			if err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"conflicts": conflicts, "unresolvedOnly": unresolvedOnly},
				Summary: fmt.Sprintf("%d conflicts", len(conflicts)),
			}, nil
		},
	})

	r.Register(Action{
		Name:        "sync.resolve_conflict",
		MCPName:     "resolve_sync_conflict",
		Description: "Mark a sync conflict as resolved.",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{
			"id": IntProp("conflict id"),
		}, "id"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				ID int64 `json:"id"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			if in.ID <= 0 {
				return Result{}, fmt.Errorf("%w: id is required", ErrInvalidInput)
			}
			st, _, err := RequireStore(env)
			if err != nil {
				return Result{}, err
			}
			all, err := st.ListConflicts()
			if err != nil {
				return Result{}, err
			}
			found := false
			for _, c := range all {
				if c.ID == in.ID {
					found = true
					break
				}
			}
			if !found {
				return Result{}, fmt.Errorf("%w: conflict %d", ErrNotFound, in.ID)
			}
			if err := st.ResolveConflict(in.ID); err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"resolved": in.ID},
				Changes: ChangeSet{LibraryDirty: true},
				Summary: fmt.Sprintf("resolved conflict %d", in.ID),
			}, nil
		},
	})

	r.Register(Action{
		Name:        "sync.run",
		MCPName:     "run_sync",
		Description: "Trigger a WebDAV sync (requires a running Gotero instance).",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{}),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			if err := DecodeArgs(raw, &struct{}{}); err != nil {
				return Result{}, err
			}
			if env == nil || env.SyncNow == nil {
				return Result{}, fmt.Errorf("%w: WebDAV sync needs a running Gotero instance (start the app and retry)", ErrForbidden)
			}
			data, err := env.SyncNow(ctx)
			if err != nil {
				return Result{}, err
			}
			return Result{
				Data:    data,
				Changes: ChangeSet{LibraryDirty: true},
				Summary: "sync finished",
			}, nil
		},
	})
}

func matrixColumnsJSON(cols []store.MatrixColumn) []map[string]any {
	out := make([]map[string]any, 0, len(cols))
	for _, c := range cols {
		out = append(out, map[string]any{"id": c.ID, "name": c.Name, "ord": c.Ord})
	}
	return out
}

func vocabEntryJSON(e vocab.Entry) map[string]any {
	out := map[string]any{
		"id":          e.ID,
		"term":        e.Term,
		"lemma":       e.Lemma,
		"context":     e.Context,
		"translation": e.Translation,
		"mastery":     e.Mastery,
		"step":        e.Step,
		"due":         e.Due,
		"added":       e.Added,
	}
	if e.Item != 0 {
		out["item"] = e.Item
	}
	if e.ItemTitle != "" {
		out["itemTitle"] = e.ItemTitle
	}
	if e.AttachmentKey != "" {
		out["attachmentKey"] = e.AttachmentKey
	}
	if e.Pos != "" {
		out["pos"] = e.Pos
	}
	if e.PosLabel != "" {
		out["posLabel"] = e.PosLabel
	}
	if e.Lang != "" {
		out["lang"] = e.Lang
	}
	if e.Reviewed != "" {
		out["reviewed"] = e.Reviewed
	}
	return out
}

func int64ArrayProp(description string) map[string]any {
	return map[string]any{
		"type":        "array",
		"description": description,
		"items":       map[string]any{"type": "integer"},
	}
}

// isProtectedPrefKey rejects credentials, API keys, paired client tokens, and
// security-gate switches from generic prefs.get / prefs.set access.
func isProtectedPrefKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	protectedPrefixes := []string{
		"mcp.",
		"langtr.key.",
		"capture.pairedclients",
	}
	for _, p := range protectedPrefixes {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	protectedExact := map[string]bool{
		"ai.providers":          true,
		"sync.webdav.password":  true,
		"sync.webdav.username":  true,
		"sync.s3.accesskeyid":   true,
		"sync.s3.secretaccesskey": true,
		"jrank.easyscholarkey":  true,
		"search.googlebookskey": true,
	}
	if protectedExact[k] {
		return true
	}
	protectedSubstrings := []string{
		"password",
		"passwd",
		"secret",
		"token",
		"apikey",
		"api_key",
		"api.key",
		"auth",
		"credential",
		"privatekey",
		"private_key",
	}
	for _, sub := range protectedSubstrings {
		if strings.Contains(k, sub) {
			return true
		}
	}
	return false
}
