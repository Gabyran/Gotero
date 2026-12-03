package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gotero/internal/connector"
	"gotero/internal/sync"
)

func (s *Store) UpdateItem(ctx context.Context, libraryID int, data connector.ItemData) (connector.Item, error) {
	typ, err := s.libraryType(libraryID)
	if err != nil {
		return connector.Item{}, err
	}
	lib := syncLibrary(libraryID, typ)
	data = data.Clone()
	if data.Key == "" || data.ItemType == "" {
		return connector.Item{}, fmt.Errorf("store: update needs key and item type")
	}
	prev, _, _, err := s.readItem(lib, data.Key)
	if err != nil {
		return connector.Item{}, err
	}
	if prev == nil {
		return connector.Item{}, connector.ErrNotFound
	}
	data.Version = prev.Version + 1
	if data.DateAdded == "" {
		data.DateAdded = prev.DateAdded
	}
	data.DateModified = nowSQL()
	raw, err := json.Marshal(data)
	if err != nil {
		return connector.Item{}, err
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return connector.Item{}, err
	}
	if err := s.PutObject(ctx, lib, sync.TypeItem, &sync.Object{Key: data.Key, Version: data.Version, Synced: false, Data: obj}); err != nil {
		return connector.Item{}, err
	}
	return s.connectorItem(lib, data.Key)
}

func (s *Store) ItemLibrary(id int64) (int, string, error) {
	r, err := s.Query(`SELECT library, key FROM items WHERE id=?`, id)
	if err != nil {
		return 0, "", err
	}
	if !r.Next() {
		return 0, "", fmt.Errorf("item %d not found", id)
	}
	return int(r.Int("library")), r.Str("key"), nil
}

func (s *Store) ItemIDByKey(libraryID int, key string) (int64, error) {
	r, err := s.Query(`SELECT id FROM items WHERE library=? AND key=?`, libraryID, key)
	if err != nil {
		return 0, err
	}
	if !r.Next() {
		return 0, nil
	}
	return r.Int("id"), nil
}

func (s *Store) CollectionRef(id int64) (int, string, error) {
	r, err := s.Query(`SELECT library, key FROM collections WHERE id=?`, id)
	if err != nil {
		return 0, "", err
	}
	if !r.Next() {
		return 0, "", connector.ErrNotFound
	}
	return int(r.Int("library")), r.Str("key"), nil
}

func (s *Store) TopItemIDs(coll int64) ([]int64, error) {
	var r *Rows
	var err error
	switch coll {
	case CollAll:
		r, err = s.Query(`SELECT id FROM items WHERE deleted=0 AND listable=1 AND parent=0 ORDER BY title COLLATE NOCASE`)
	default:
		r, err = s.Query(`WITH RECURSIVE sub(id) AS (SELECT ? UNION SELECT c.id FROM collections c JOIN sub ON c.parent=sub.id)
			SELECT DISTINCT i.id FROM items i JOIN collection_items ci ON ci.item=i.id
			WHERE ci.coll IN (SELECT id FROM sub) AND i.deleted=0 AND i.parent=0 AND i.type<>'annotation' ORDER BY i.title COLLATE NOCASE`, coll)
	}
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, r.Len())
	for r.Next() {
		out = append(out, r.Int("id"))
	}
	return out, nil
}

func (s *Store) StoragePath(key, filename string) string {
	return filepath.Join(s.dir, "storage", key, filepath.Base(filename))
}

func (s *Store) AttachmentStoragePath(id int64) (string, error) {
	path, _, err := s.AttachmentPath(id)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", fmt.Errorf("store: attachment %d has no file", id)
	}
	var key string
	if strings.HasPrefix(path, "storage:") {
		if key, err = s.ItemKey(id); err != nil {
			return "", err
		}
	}
	return s.resolveAttachmentFile(key, path)
}

func (s *Store) RenameAttachmentFile(id int64, newName string) (string, error) {
	ref, err := s.itemRef(id)
	if err != nil {
		return "", err
	}
	if ref.typ != "attachment" {
		return "", fmt.Errorf("store: item %d is not an attachment", id)
	}
	path, _, err := s.AttachmentPath(id)
	if err != nil {
		return "", err
	}
	oldPath, err := s.resolveAttachmentFile(ref.key, path)
	if err != nil {
		return "", err
	}
	if oldPath == "" {
		return "", fmt.Errorf("找不到文件：%s", path)
	}
	oldStat, err := os.Stat(oldPath)
	if err != nil {
		return "", s.missingAttachmentFile(path, oldPath)
	}
	oldName := filepath.Base(oldPath)
	name, err := attachmentFileName(newName, filepath.Ext(oldName))
	if err != nil {
		return "", err
	}
	if name == oldName {
		return name, nil
	}
	newPath := filepath.Join(filepath.Dir(oldPath), name)
	if st, err := os.Stat(newPath); err == nil && !os.SameFile(st, oldStat) {
		return "", fmt.Errorf("文件已存在：%s", name)
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		return "", err
	}
	stored := newPath
	switch {
	case strings.HasPrefix(path, "storage:"):
		stored = "storage:" + name
	case strings.HasPrefix(path, "attachments:"):
		rel := strings.TrimPrefix(path, "attachments:")
		stored = "attachments:" + filepath.Join(filepath.Dir(rel), name)
	}
	if err := s.setAttachmentPath(id, stored); err != nil {
		os.Rename(newPath, oldPath)
		return "", err
	}
	err = s.patchItem(id, func(d map[string]any) {
		if strings.HasPrefix(path, "storage:") {
			d["filename"] = name
			if _, ok := d["path"]; ok {
				d["path"] = stored
			}
		} else {
			d["path"] = stored
		}
		d["dateModified"] = time.Now().UTC().Format("2006-01-02T15:04:05Z")
	})
	if err != nil {
		s.setAttachmentPath(id, path)
		os.Rename(newPath, oldPath)
		return "", err
	}
	return name, nil
}

func (s *Store) setAttachmentPath(id int64, path string) error {
	return s.Exec(`UPDATE attachments SET path=? WHERE item=?`, path, id)
}

func attachmentFileName(name, ext string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("文件名不能为空")
	}
	if name == "." || name == ".." {
		return "", fmt.Errorf("文件名不能为空")
	}
	if strings.ContainsAny(name, "/:") {
		return "", fmt.Errorf("文件名不能包含 / 或 :")
	}
	if ext != "" && filepath.Ext(name) == "" {
		name += ext
	}
	return name, nil
}
