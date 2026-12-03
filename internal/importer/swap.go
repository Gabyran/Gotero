package importer

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gotero/internal/store"
)

// Bool returns a pointer to v for optional boolean migration options.
func Bool(v bool) *bool { return &v }

func preserveLocalState(v *bool) bool {
	return v == nil || *v
}

type swapOptions struct {
	beforeSwap         func() error
	preserveLocalState bool
	afterPreserve      func(tmp string) error
}

type preserveReport struct {
	Prefs      int
	Extensions int
	AIConvs    int
}

type prefPair struct {
	Key   string
	Value string
}

func checkLibraryTarget(dest string, replace bool) error {
	if _, err := os.Stat(filepath.Join(dest, "gotero.db")); err == nil && !replace {
		return ErrLibraryExists
	}
	if entries, err := os.ReadDir(dest); err == nil && len(entries) > 0 && !replace {
		return fmt.Errorf("importer: %s 不是空的", dest)
	}
	return nil
}

func swapLibrary(dest, tmp string, opts swapOptions) (string, preserveReport, error) {
	if opts.beforeSwap != nil {
		if err := opts.beforeSwap(); err != nil {
			return "", preserveReport{}, err
		}
	}
	var rep preserveReport
	if opts.preserveLocalState {
		var err error
		rep, err = preserveLocalData(dest, tmp)
		if err != nil {
			return "", rep, err
		}
	}
	if opts.afterPreserve != nil {
		if err := opts.afterPreserve(tmp); err != nil {
			return "", rep, err
		}
	}

	backup := ""
	needBackup := false
	if _, err := os.Stat(filepath.Join(dest, "gotero.db")); err == nil {
		needBackup = true
	} else if entries, err := os.ReadDir(dest); err == nil && len(entries) > 0 {
		needBackup = true
	}

	if needBackup {
		backup = uniqueBackupPath(dest)
		if err := os.Rename(dest, backup); err != nil {
			return "", rep, err
		}
	} else if _, err := os.Stat(dest); err == nil {
		if err := os.Remove(dest); err != nil {
			return "", rep, err
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		if backup != "" {
			if restore := os.Rename(backup, dest); restore != nil {
				return "", rep, fmt.Errorf("%w（旧目录也没能改回去：%v）", err, restore)
			}
		}
		return "", rep, err
	}
	return backup, rep, nil
}

func uniqueBackupPath(dest string) string {
	base := dest + ".before-migration-" + time.Now().Format("20060102-150405")
	if _, err := os.Stat(base); os.IsNotExist(err) {
		return base
	}
	for i := 1; i < 1000; i++ {
		cand := fmt.Sprintf("%s-%d", base, i)
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return fmt.Sprintf("%s-%d", base, time.Now().UnixNano())
}

func preserveLocalData(dest, tmp string) (preserveReport, error) {
	var rep preserveReport

	extCount, err := copyExtensionsDir(filepath.Join(dest, "extensions"), filepath.Join(tmp, "extensions"))
	if err != nil {
		return rep, fmt.Errorf("importer: 保留本地插件失败：%w", err)
	}
	rep.Extensions = extCount

	pairs, err := readPreservablePrefs(filepath.Join(dest, "gotero.db"))
	if err != nil {
		return rep, fmt.Errorf("importer: 读取本地偏好设置失败：%w", err)
	}
	if len(pairs) > 0 {
		db, err := store.Open(filepath.Join(tmp, "gotero.db"))
		if err != nil {
			return rep, fmt.Errorf("importer: 打开新文库写入保留设置失败：%w", err)
		}
		werr := writePreservedPrefs(db, pairs)
		cerr := db.Close()
		if werr != nil {
			return rep, fmt.Errorf("importer: 写入保留设置失败：%w", werr)
		}
		if cerr != nil {
			return rep, fmt.Errorf("importer: 关闭新文库失败：%w", cerr)
		}
		rep.Prefs = len(pairs)
	}
	convs, err := preserveAIConversations(filepath.Join(dest, "gotero.db"), filepath.Join(tmp, "gotero.db"))
	if err != nil {
		return rep, fmt.Errorf("importer: 保留 AI 对话失败：%w", err)
	}
	rep.AIConvs = convs
	return rep, nil
}

func copyExtensionsDir(src, dst string) (int, error) {
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return 0, nil
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, err
	}
	xpis := 0
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := copyFile(path, target); err != nil {
			return err
		}
		if filepath.Dir(rel) == "." && strings.EqualFold(filepath.Ext(d.Name()), ".xpi") {
			xpis++
		}
		return nil
	})
	return xpis, err
}

func readPreservablePrefs(dbPath string) ([]prefPair, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, nil
	}
	tmp, err := os.MkdirTemp("", "gotero-prefs-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	dst := filepath.Join(tmp, "gotero.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		src := dbPath + suffix
		if _, err := os.Stat(src); err != nil {
			if suffix == "" {
				return nil, nil
			}
			continue
		}
		if err := copyFile(src, dst+suffix); err != nil {
			return nil, err
		}
	}
	db, err := store.OpenRO(dst)
	if err != nil {
		return nil, nil
	}
	defer db.Close()

	r, err := db.Query(`SELECT k, v FROM prefs ORDER BY k`)
	if err != nil {
		return nil, nil
	}
	var out []prefPair
	for r.Next() {
		k := r.Str("k")
		if !shouldPreserveLocalPref(k) {
			continue
		}
		out = append(out, prefPair{Key: k, Value: r.Str("v")})
	}
	return out, nil
}

func writePreservedPrefs(db *store.Store, pairs []prefPair) error {
	if len(pairs) == 0 {
		return nil
	}
	stmts := make([]store.Stmt, 0, len(pairs))
	for _, p := range pairs {
		stmts = append(stmts, store.Stmt{
			SQL:  `INSERT INTO prefs(k, v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`,
			Args: []any{p.Key, p.Value},
		})
	}
	return writeChunks(db, stmts, 1000)
}

func shouldPreserveLocalPref(key string) bool {
	if strings.TrimSpace(key) == "" {
		return false
	}
	switch {
	case strings.HasPrefix(key, store.ImportedAnnotationsPref):
		return false
	case strings.HasPrefix(key, "migration."), strings.HasPrefix(key, "meta."):
		return false
	case key == "reader.progressBackfilled":
		return false
	case key == "jrank.batchPending":
		return false
	case key == "sync.webdav.initializedURL", key == "sync.webdav.lastSyncAt", key == "sync.webdav.lastSummary":
		return false
	}
	return true
}
