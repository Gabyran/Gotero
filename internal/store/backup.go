package store

import (
	"context"
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

type BackupInfo struct {
	Name       string
	Path       string
	Generation int
	Size       int64
	ModTime    time.Time
}

func (s *Store) QuickCheck(ctx context.Context) error {
	return errNotImplemented
}

func (s *Store) BackupRotate(keep int) (string, error) {
	return "", errNotImplemented
}

func (s *Store) BackupIfDue(minInterval time.Duration, keep int) (string, bool, error) {
	return "", false, errNotImplemented
}

func ListBackups(dir string) ([]BackupInfo, error) {
	return nil, errNotImplemented
}

func RestoreFromBackup(dbPath, backupPath string) error {
	return errNotImplemented
}
