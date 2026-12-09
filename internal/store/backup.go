package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

const (
	backupBaseName        = "gotero.db"
	defaultBackupKeep     = 3
	defaultBackupInterval = 24 * time.Hour
)

type BackupInfo struct {
	Name       string
	Path       string
	Generation int
	Size       int64
	ModTime    time.Time
}

func (s *Store) QuickCheck(ctx context.Context) error {
	if s == nil || s.db == nil {
		return sqlite.ErrClosed
	}
	if ctx == nil {
		ctx = s.ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return quickCheckDB(ctx, s.db)
}

func quickCheckDB(ctx context.Context, db *sqlite.DB) error {
	r, err := db.Query(ctx, `PRAGMA quick_check`)
	if err != nil {
		return fmt.Errorf("quick_check: %w", err)
	}
	if len(r.Values) == 0 {
		return errors.New("quick_check: empty result")
	}
	var problems []string
	for _, row := range r.Values {
		if len(row) == 0 {
			problems = append(problems, "empty row")
			continue
		}
		msg := strings.TrimSpace(toString(row[0]))
		if !strings.EqualFold(msg, "ok") {
			problems = append(problems, msg)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("quick_check failed: %s", strings.Join(problems, "; "))
	}
	return nil
}

func verifyBackupFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat backup %s: %w", path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("backup %s is a directory", path)
	}
	if info.Size() == 0 {
		return fmt.Errorf("backup %s is empty", path)
	}
	ctx := context.Background()
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{ReadOnly: true, BusyTimeout: 5_000_000_000})
	if err != nil {
		return fmt.Errorf("open backup %s: %w", path, err)
	}
	defer db.Close()
	if err := integrityCheckDB(ctx, db); err != nil {
		return err
	}
	if _, err := db.Query(ctx, `SELECT count(*) FROM sqlite_master`); err != nil {
		return fmt.Errorf("read backup schema %s: %w", path, err)
	}
	return nil
}

func integrityCheckDB(ctx context.Context, db *sqlite.DB) error {
	r, err := db.Query(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return fmt.Errorf("integrity_check: %w", err)
	}
	if len(r.Values) == 0 {
		return errors.New("integrity_check: empty result")
	}
	var problems []string
	for _, row := range r.Values {
		if len(row) == 0 {
			problems = append(problems, "empty row")
			continue
		}
		msg := strings.TrimSpace(toString(row[0]))
		if !strings.EqualFold(msg, "ok") {
			problems = append(problems, msg)
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("integrity_check failed: %s", strings.Join(problems, "; "))
	}
	return nil
}

func (s *Store) BackupRotate(keep int) (string, error) {
	if s == nil || s.db == nil {
		return "", sqlite.ErrClosed
	}
	if strings.TrimSpace(s.dir) == "" || strings.TrimSpace(s.path) == "" {
		return "", errors.New("backup: empty store path")
	}
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	return s.backupRotateLocked(keep)
}

func (s *Store) backupRotateLocked(keep int) (string, error) {
	if keep <= 0 {
		keep = defaultBackupKeep
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return "", fmt.Errorf("backup mkdir: %w", err)
	}

	stageDir, err := os.MkdirTemp(s.dir, "."+backupBaseName+".bak.tmp.*")
	if err != nil {
		return "", fmt.Errorf("backup temp dir: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(stageDir)
	}()

	stageDB := filepath.Join(stageDir, backupBaseName)
	if err := s.snapshotToFile(stageDB); err != nil {
		return "", err
	}
	if err := verifyBackupFile(stageDB); err != nil {
		return "", fmt.Errorf("verify backup: %w", err)
	}

	for i := keep - 1; i >= 2; i-- {
		src := backupPathForGen(s.dir, i-1)
		dst := backupPathForGen(s.dir, i)
		if err := replaceFileRename(src, dst); err != nil {
			return "", fmt.Errorf("rotate backup %d->%d: %w", i-1, i, err)
		}
	}
	if keep >= 2 {
		src := backupPathForGen(s.dir, 0)
		dst := backupPathForGen(s.dir, 1)
		if err := replaceFileRename(src, dst); err != nil {
			return "", fmt.Errorf("rotate backup 0->1: %w", err)
		}
	}

	latest := backupPathForGen(s.dir, 0)
	_ = os.Remove(latest)
	if err := os.Rename(stageDB, latest); err != nil {
		return "", fmt.Errorf("install backup: %w", err)
	}

	pruneBackupsBeyond(s.dir, keep)
	return latest, nil
}

const snapshotMaxAttempts = 3

type dbFileStamp struct {
	exists  bool
	size    int64
	modTime time.Time
}

type dbSnapshotStamps struct {
	db      dbFileStamp
	wal     dbFileStamp
	journal dbFileStamp
}

func readDBFileStamp(path string) (dbFileStamp, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return dbFileStamp{}, nil
		}
		return dbFileStamp{}, err
	}
	return dbFileStamp{
		exists:  true,
		size:    info.Size(),
		modTime: info.ModTime(),
	}, nil
}

func readSnapshotStamps(dbPath string) (dbSnapshotStamps, error) {
	dbStamp, err := readDBFileStamp(dbPath)
	if err != nil {
		return dbSnapshotStamps{}, err
	}
	walStamp, err := readDBFileStamp(dbPath + "-wal")
	if err != nil {
		return dbSnapshotStamps{}, err
	}
	journalStamp, err := readDBFileStamp(dbPath + "-journal")
	if err != nil {
		return dbSnapshotStamps{}, err
	}
	return dbSnapshotStamps{db: dbStamp, wal: walStamp, journal: journalStamp}, nil
}

func (a dbFileStamp) equal(b dbFileStamp) bool {
	return a.exists == b.exists && a.size == b.size && a.modTime.Equal(b.modTime)
}

func (a dbSnapshotStamps) equal(b dbSnapshotStamps) bool {
	return a.db.equal(b.db) && a.wal.equal(b.wal) && a.journal.equal(b.journal)
}

func removeSnapshotFiles(dst string) {
	_ = os.Remove(dst)
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		_ = os.Remove(dst + suffix)
	}
}

func (s *Store) snapshotToFile(dst string) error {
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	var lastErr error
	for attempt := 0; attempt < snapshotMaxAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(10 * time.Millisecond)
		}
		removeSnapshotFiles(dst)
		err := s.snapshotAttempt(ctx, dst)
		if err == nil {
			return nil
		}
		lastErr = err
		removeSnapshotFiles(dst)
	}
	return lastErr
}

func (s *Store) snapshotAttempt(ctx context.Context, dst string) error {
	s.opMu.Lock()
	_, _ = s.db.Query(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	before, stampErr := readSnapshotStamps(s.path)
	var copyErr error
	if stampErr == nil {
		copyErr = copyBackupFile(s.path, dst)
		if copyErr == nil {
			for _, suffix := range []string{"-wal", "-journal"} {
				srcSide := s.path + suffix
				if _, err := os.Stat(srcSide); err == nil {
					if err := copyBackupFile(srcSide, dst+suffix); err != nil && !os.IsNotExist(err) {
						copyErr = err
						break
					}
				}
			}
		}
	}
	var after dbSnapshotStamps
	var afterErr error
	if stampErr == nil && copyErr == nil {
		after, afterErr = readSnapshotStamps(s.path)
	}
	s.opMu.Unlock()

	if stampErr != nil {
		return fmt.Errorf("snapshot stat before: %w", stampErr)
	}
	if copyErr != nil {
		return fmt.Errorf("snapshot copy: %w", copyErr)
	}
	if afterErr != nil {
		return fmt.Errorf("snapshot stat after: %w", afterErr)
	}
	if !before.equal(after) {
		return errors.New("snapshot source modified during copy")
	}

	tmpDB, err := sqlite.Open(ctx, dst, sqlite.OpenOptions{BusyTimeout: 5_000_000_000})
	if err != nil {
		return fmt.Errorf("snapshot open: %w", err)
	}
	_, _ = tmpDB.Query(ctx, `PRAGMA journal_mode=DELETE`)
	if _, err := tmpDB.Execute(ctx, `VACUUM`); err != nil {
		_ = tmpDB.Close()
		return fmt.Errorf("snapshot vacuum: %w", err)
	}
	if err := integrityCheckDB(ctx, tmpDB); err != nil {
		_ = tmpDB.Close()
		return fmt.Errorf("snapshot integrity_check: %w", err)
	}
	if err := tmpDB.Close(); err != nil {
		return fmt.Errorf("snapshot close: %w", err)
	}
	return nil
}

func (s *Store) BackupIfDue(minInterval time.Duration, keep int) (string, bool, error) {
	if s == nil || s.db == nil {
		return "", false, sqlite.ErrClosed
	}
	if strings.TrimSpace(s.dir) == "" {
		return "", false, errors.New("backup: empty store directory")
	}
	if minInterval <= 0 {
		minInterval = defaultBackupInterval
	}

	s.backupMu.Lock()
	defer s.backupMu.Unlock()

	latest := backupPathForGen(s.dir, 0)
	info, err := os.Stat(latest)
	if err == nil {
		if time.Since(info.ModTime()) < minInterval {
			return "", false, nil
		}
	} else if !os.IsNotExist(err) {
		return "", false, err
	}

	path, err := s.backupRotateLocked(keep)
	if err != nil {
		return "", false, err
	}
	return path, true, nil
}

func ListBackups(dir string) ([]BackupInfo, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("list backups: empty directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []BackupInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		gen, ok := parseBackupGeneration(e.Name())
		if !ok {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, err
		}
		out = append(out, BackupInfo{
			Name:       e.Name(),
			Path:       filepath.Join(dir, e.Name()),
			Generation: gen,
			Size:       info.Size(),
			ModTime:    info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Generation < out[j].Generation
	})
	return out, nil
}

func RestoreFromBackup(dbPath, backupPath string) error {
	if strings.TrimSpace(dbPath) == "" || strings.TrimSpace(backupPath) == "" {
		return errors.New("restore backup: empty path")
	}
	if err := verifyBackupFile(backupPath); err != nil {
		return fmt.Errorf("restore verify backup: %w", err)
	}

	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("restore mkdir: %w", err)
	}

	tmpPath := filepath.Join(dir, fmt.Sprintf("%s.restore.tmp.%d.%d", filepath.Base(dbPath), os.Getpid(), time.Now().UnixNano()))
	defer func() {
		_ = os.Remove(tmpPath)
	}()
	if err := copyBackupFile(backupPath, tmpPath); err != nil {
		return fmt.Errorf("restore copy backup: %w", err)
	}
	if err := verifyBackupFile(tmpPath); err != nil {
		return fmt.Errorf("restore verify copied file: %w", err)
	}

	var corruptPath string
	if _, err := os.Stat(dbPath); err == nil {
		corruptPath = uniqueCorruptPath(dbPath, time.Now())
		if err := os.Rename(dbPath, corruptPath); err != nil {
			return fmt.Errorf("restore preserve existing db: %w", err)
		}
		for _, ext := range []string{"-wal", "-shm"} {
			sidecar := dbPath + ext
			if _, err := os.Stat(sidecar); err == nil {
				_ = os.Rename(sidecar, corruptPath+ext)
			}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("restore stat db: %w", err)
	}

	if err := os.Rename(tmpPath, dbPath); err != nil {
		if corruptPath != "" {
			_ = os.Rename(corruptPath, dbPath)
		}
		return fmt.Errorf("restore install db: %w", err)
	}
	return nil
}

func backupPathForGen(dir string, gen int) string {
	if gen <= 0 {
		return filepath.Join(dir, backupBaseName+".bak")
	}
	return filepath.Join(dir, fmt.Sprintf("%s.%d.bak", backupBaseName, gen))
}

func parseBackupGeneration(name string) (int, bool) {
	if name == backupBaseName+".bak" {
		return 0, true
	}
	prefix := backupBaseName + "."
	suffix := ".bak"
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return 0, false
	}
	mid := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
	if mid == "" {
		return 0, false
	}
	n, err := strconv.Atoi(mid)
	if err != nil || n < 1 || strconv.Itoa(n) != mid {
		return 0, false
	}
	return n, true
}

func replaceFileRename(src, dst string) error {
	if _, err := os.Stat(src); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	_ = os.Remove(dst)
	return os.Rename(src, dst)
}

func pruneBackupsBeyond(dir string, keep int) {
	list, err := ListBackups(dir)
	if err != nil {
		return
	}
	for _, b := range list {
		if b.Generation >= keep {
			_ = os.Remove(b.Path)
		}
	}
}

func uniqueCorruptPath(dbPath string, now time.Time) string {
	base := fmt.Sprintf("%s.corrupt.%s", dbPath, now.UTC().Format("20060102-150405"))
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return base
	}
	for i := 1; ; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
}

func copyBackupFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
