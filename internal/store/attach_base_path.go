package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gotero/internal/sync"
)

type BaseAttachmentPathPlan struct {
	ToRelative []int64
	ToAbsolute []int64
}

func (p BaseAttachmentPathPlan) Count() int {
	return len(p.ToRelative) + len(p.ToAbsolute)
}

type attachmentPathMove struct {
	id     int64
	stored string
}

func (s *Store) PlanBaseAttachmentPathChange(newBase string) (BaseAttachmentPathPlan, error) {
	moves, err := s.attachmentPathMoves(strings.TrimSpace(newBase), false)
	if err != nil {
		return BaseAttachmentPathPlan{}, err
	}
	return classifyAttachmentPathMoves(moves), nil
}

func (s *Store) PlanClearBaseAttachmentPath() (BaseAttachmentPathPlan, error) {
	moves, err := s.attachmentPathMoves("", true)
	if err != nil {
		return BaseAttachmentPathPlan{}, err
	}
	return classifyAttachmentPathMoves(moves), nil
}

func classifyAttachmentPathMoves(moves []attachmentPathMove) BaseAttachmentPathPlan {
	var plan BaseAttachmentPathPlan
	for _, mv := range moves {
		if strings.HasPrefix(mv.stored, "attachments:") {
			plan.ToRelative = append(plan.ToRelative, mv.id)
		} else {
			plan.ToAbsolute = append(plan.ToAbsolute, mv.id)
		}
	}
	return plan
}

func (s *Store) ApplyBaseAttachmentPathChange(newBase string) (BaseAttachmentPathPlan, error) {
	newBase = strings.TrimSpace(newBase)
	if newBase == "" {
		return BaseAttachmentPathPlan{}, fmt.Errorf("store: base attachment path is empty")
	}
	moves, err := s.attachmentPathMoves(newBase, false)
	if err != nil {
		return BaseAttachmentPathPlan{}, err
	}
	stmts, err := s.attachmentPathStmts(moves)
	if err != nil {
		return BaseAttachmentPathPlan{}, err
	}
	stmts = append(stmts, Stmt{SQL: `INSERT INTO prefs(k, v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`,
		Args: []any{BaseAttachmentPathPref, newBase}})
	stmts = append(stmts, Stmt{SQL: `INSERT INTO prefs(k, v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`,
		Args: []any{SaveRelativeAttachmentPathPref, "true"}})
	if err := s.Batch(stmts); err != nil {
		return BaseAttachmentPathPlan{}, err
	}
	return classifyAttachmentPathMoves(moves), nil
}

func (s *Store) ClearBaseAttachmentPath() (BaseAttachmentPathPlan, error) {
	moves, err := s.attachmentPathMoves("", true)
	if err != nil {
		return BaseAttachmentPathPlan{}, err
	}
	stmts, err := s.attachmentPathStmts(moves)
	if err != nil {
		return BaseAttachmentPathPlan{}, err
	}
	stmts = append(stmts, Stmt{SQL: `INSERT INTO prefs(k, v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`,
		Args: []any{BaseAttachmentPathPref, ""}})
	stmts = append(stmts, Stmt{SQL: `INSERT INTO prefs(k, v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`,
		Args: []any{SaveRelativeAttachmentPathPref, "false"}})
	if err := s.Batch(stmts); err != nil {
		return BaseAttachmentPathPlan{}, err
	}
	return classifyAttachmentPathMoves(moves), nil
}

func (s *Store) linkedAttachmentStoredPath(path string) string {
	if path == "" || strings.HasPrefix(path, "attachments:") || !s.PrefBool(SaveRelativeAttachmentPathPref, false) {
		return path
	}
	base := s.BaseAttachmentDir()
	if base == "" || !filepath.IsAbs(path) || !attachmentPathInside(base, path) {
		return path
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "" || rel == "." {
		return path
	}
	return "attachments:" + rel
}

func (s *Store) attachmentPathMoves(newBase string, clear bool) ([]attachmentPathMove, error) {
	oldBase := s.BaseAttachmentDir()
	r, err := s.Query(`SELECT item, path FROM attachments WHERE link_mode='linked_file' OR link_mode=2 ORDER BY item`)
	if err != nil {
		return nil, err
	}
	type linkedRow struct {
		id   int64
		path string
	}
	rows := make([]linkedRow, 0, r.Len())
	for r.Next() {
		rows = append(rows, linkedRow{id: r.Int("item"), path: r.Str("path")})
	}
	var moves []attachmentPathMove
	for _, row := range rows {
		stored := row.path
		rel := ""
		if strings.HasPrefix(stored, "attachments:") {
			rel = strings.TrimPrefix(stored, "attachments:")
		}
		if clear {
			if rel == "" || oldBase == "" {
				continue
			}
			moves = append(moves, attachmentPathMove{id: row.id, stored: filepath.Join(oldBase, rel)})
			continue
		}
		if newBase == "" {
			continue
		}
		if rel != "" {
			if _, err := os.Stat(filepath.Join(newBase, rel)); err == nil {
				continue
			}
		}
		var file string
		switch {
		case rel != "":
			if oldBase != "" {
				file = filepath.Join(oldBase, rel)
			}
		case filepath.IsAbs(stored):
			file = stored
		}
		if file == "" {
			continue
		}
		if attachmentPathInside(newBase, file) {
			inside, relErr := filepath.Rel(newBase, file)
			if relErr != nil || inside == "" || inside == "." {
				continue
			}
			moves = append(moves, attachmentPathMove{id: row.id, stored: "attachments:" + inside})
			continue
		}
		if rel != "" {
			moves = append(moves, attachmentPathMove{id: row.id, stored: file})
		}
	}
	return moves, nil
}

func attachmentPathInside(dir, file string) bool {
	rel, err := filepath.Rel(dir, file)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *Store) attachmentPathStmts(moves []attachmentPathMove) ([]Stmt, error) {
	stmts := make([]Stmt, 0, len(moves)*3)
	for _, mv := range moves {
		ref, err := s.itemRef(mv.id)
		if err != nil {
			return nil, err
		}
		data, err := s.itemData(ref)
		if err != nil {
			return nil, err
		}
		data["path"] = mv.stored
		if _, ok := data["key"]; !ok {
			data["key"] = ref.key
		}
		if _, ok := data["version"]; !ok {
			data["version"] = ref.version
		}
		raw, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		stmts = append(stmts,
			Stmt{SQL: `UPDATE attachments SET path=? WHERE item=?`, Args: []any{mv.stored, mv.id}},
			Stmt{SQL: `UPDATE items SET synced=0 WHERE id=?`, Args: []any{mv.id}},
			Stmt{SQL: `INSERT INTO sync_object(lib, type, key, version, synced, json) VALUES(?,?,?,?,?,?)
				ON CONFLICT(lib, type, key) DO UPDATE SET version=excluded.version, synced=excluded.synced, json=excluded.json`,
				Args: []any{libKey(ref.lib), string(sync.TypeItem), ref.key, ref.version, 0, string(raw)}},
		)
	}
	return stmts, nil
}
