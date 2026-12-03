package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const BaseAttachmentPathPref = "baseAttachmentPath"

const SaveRelativeAttachmentPathPref = "saveRelativeAttachmentPath"

const (
	baseDirMissingHint = "未设置链接附件基础目录，请在“设置”的“高级”中设置"
	baseDirCheckHint   = "请检查链接附件基础目录设置"
)

func (s *Store) BaseAttachmentDir() string {
	return strings.TrimSpace(s.Pref(BaseAttachmentPathPref, ""))
}

func (s *Store) resolveAttachmentFile(key, path string) (string, error) {
	switch {
	case path == "":
		return "", nil
	case strings.HasPrefix(path, "storage:"):
		return s.StoragePath(key, strings.TrimPrefix(path, "storage:")), nil
	case strings.HasPrefix(path, "attachments:"):
		base := s.BaseAttachmentDir()
		if base == "" {
			return "", fmt.Errorf("找不到文件：%s（%s）", path, baseDirMissingHint)
		}
		rel := strings.TrimPrefix(path, "attachments:")
		if rel == "" {
			return "", nil
		}
		return filepath.Join(base, rel), nil
	case filepath.IsAbs(path):
		return path, nil
	}
	return filepath.Join(s.dir, "storage", path), nil
}

func (s *Store) missingAttachmentFile(path, file string) error {
	if strings.HasPrefix(path, "attachments:") {
		return fmt.Errorf("找不到文件：%s（%s：%s）", file, baseDirCheckHint, s.BaseAttachmentDir())
	}
	return fmt.Errorf("找不到文件：%s", file)
}

func (s *Store) AttachmentLocalPath(id int64) (string, error) {
	path, _, err := s.AttachmentPath(id)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	var key string
	if strings.HasPrefix(path, "storage:") {
		if key, err = s.ItemKey(id); err != nil {
			return "", err
		}
	}
	file, err := s.resolveAttachmentFile(key, path)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(file); err != nil {
		return "", s.missingAttachmentFile(path, file)
	}
	return file, nil
}
