package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (s *Store) ConvertLinkedAttachment(id int64) (string, string, error) {
	ref, err := s.itemRef(id)
	if err != nil {
		return "", "", err
	}
	if ref.typ != "attachment" {
		return "", "", fmt.Errorf("store: item %d is not an attachment", id)
	}
	path, _, err := s.AttachmentPath(id)
	if err != nil {
		return "", "", err
	}
	if strings.HasPrefix(path, "storage:") {
		return "", "", fmt.Errorf("附件已经是存储文件")
	}
	src, err := s.resolveAttachmentFile(ref.key, path)
	if err != nil {
		return "", "", err
	}
	if src == "" {
		return "", "", fmt.Errorf("找不到文件：%s", path)
	}
	if _, err := os.Stat(src); err != nil {
		return "", "", s.missingAttachmentFile(path, src)
	}
	var linkMode string
	if mr, err := s.Query(`SELECT link_mode FROM attachments WHERE item=?`, id); err == nil && mr.Next() {
		linkMode = mr.Str("link_mode")
	}
	name := filepath.Base(src)
	dst := s.StoragePath(ref.key, name)
	if samePath(src, dst) {
		return src, dst, nil
	}
	sum, err := copyFile(src, dst)
	if err != nil {
		return "", "", err
	}
	mtime := int64(0)
	if st, err := os.Stat(dst); err == nil {
		mtime = st.ModTime().UnixMilli()
	}
	err = s.Exec(`UPDATE attachments SET link_mode='imported_file', path=?, hash=?, mtime=?, sync_state=0 WHERE item=?`,
		"storage:"+name, sum, mtime, id)
	if err != nil {
		os.Remove(dst)
		return "", "", err
	}
	restoreRow := func() {
		_ = s.Exec(`UPDATE attachments SET link_mode=?, path=?, hash='', mtime=0, sync_state=0 WHERE item=?`, linkMode, path, id)
	}
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	err = s.patchItem(id, func(d map[string]any) {
		d["linkMode"] = "imported_file"
		d["filename"] = name
		delete(d, "path")
		d["md5"] = sum
		if st, err := os.Stat(dst); err == nil {
			d["mtime"] = st.ModTime().UnixMilli()
		}
		d["dateModified"] = now
	})
	if err != nil {
		restoreRow()
		os.Remove(dst)
		return "", "", err
	}
	return src, dst, nil
}

func samePath(a, b string) bool {
	x, err := filepath.Abs(a)
	if err != nil {
		return false
	}
	y, err := filepath.Abs(b)
	if err != nil {
		return false
	}
	if x == y {
		return true
	}
	xs, err := os.Stat(x)
	if err != nil {
		return false
	}
	ys, err := os.Stat(y)
	if err != nil {
		return false
	}
	return os.SameFile(xs, ys)
}
