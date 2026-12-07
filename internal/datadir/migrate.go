package datadir

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type Kind int

const (
	Missing Kind = iota
	Empty
	Library
	Other
)

const stagePrefix = ".gotero-migrate-"

type header [16]byte

var sqliteHeader = header{'S', 'Q', 'L', 'i', 't', 'e', ' ', 'f', 'o', 'r', 'm', 'a', 't', ' ', '3', 0}

func Inspect(dir string) (Kind, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return Missing, nil
		}
		return Missing, err
	}
	if len(entries) == 0 {
		return Empty, nil
	}
	fi, err := os.Stat(filepath.Join(dir, Database))
	if err == nil && fi.Mode().IsRegular() && fi.Size() > 0 {
		return Library, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return Other, err
	}
	return Other, nil
}

func IsLibrary(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, Database))
	return err == nil && fi.Mode().IsRegular() && fi.Size() > 0
}

var (
	migrateRemove = os.Remove
	migrateRename = os.Rename
)

func Migrate(src, dst string) error {
	src, dst = filepath.Clean(src), filepath.Clean(dst)
	if SamePath(src, dst) {
		return nil
	}
	if IsRoot(dst) {
		return fmt.Errorf("datadir: 不能直接使用磁盘根目录 %s，请选择磁盘下的子文件夹", dst)
	}
	if Within(dst, src) || Within(src, dst) {
		return fmt.Errorf("datadir: %s 和 %s 不能互相包含", src, dst)
	}
	if !IsLibrary(src) {
		return fmt.Errorf("datadir: %s 里没有 %s，不是 gotero 数据目录", src, Database)
	}
	dstExisted := false
	entries, err := os.ReadDir(dst)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
	} else {
		dstExisted = true
		if len(entries) > 0 {
			return fmt.Errorf("datadir: %s 不是空目录", dst)
		}
	}
	parent := filepath.Dir(dst)
	if !dstExisted {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return err
		}
	}
	stagedInsideDst := false
	stage, err := os.MkdirTemp(parent, stagePrefix+"*")
	if err != nil {
		if !dstExisted {
			return err
		}
		// Parent directory may not be writable (e.g. restricted drive root or mount point),
		// while the empty target directory itself is writable.
		stage, err = os.MkdirTemp(dst, stagePrefix+"*")
		if err != nil {
			return err
		}
		stagedInsideDst = true
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		os.RemoveAll(stage)
		return err
	}
	committed := false
	defer func() {
		if !committed {
			os.RemoveAll(stage)
		}
	}()
	if err := copyDataDir(src, stage); err != nil {
		return err
	}
	if err := verifyDatabase(filepath.Join(stage, Database)); err != nil {
		return err
	}
	if !stagedInsideDst {
		if !dstExisted {
			if err := migrateRename(stage, dst); err != nil {
				return err
			}
			committed = true
			return nil
		}
		// Fast atomic path: remove empty dst and rename stage into place.
		if err := clearDir(dst); err == nil {
			if err := migrateRename(stage, dst); err == nil {
				committed = true
				return nil
			} else {
				_ = os.MkdirAll(dst, 0o755)
			}
		}
	}
	// Fallback when dst cannot be removed/replaced (e.g. open in Windows Explorer or mount point):
	// verify dst is still empty (ignoring our own staging folder if staged inside dst), then
	// move top-level entries from stage into dst and roll back on any failure.
	if err := ensureEmptyExcept(dst, stage); err != nil {
		return err
	}
	if err := moveEntriesInto(stage, dst); err != nil {
		return err
	}
	_ = os.RemoveAll(stage)
	committed = true
	return nil
}

func ensureEmptyExcept(dir, allowedChild string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	allowed := ""
	if allowedChild != "" && SamePath(filepath.Dir(allowedChild), dir) {
		allowed = filepath.Base(allowedChild)
	}
	for _, e := range entries {
		if allowed != "" && SamePath(e.Name(), allowed) {
			continue
		}
		return fmt.Errorf("datadir: %s 不是空目录", dir)
	}
	return nil
}

func moveEntriesInto(stage, dst string) error {
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	var moved []string
	rollback := func() {
		for _, name := range moved {
			_ = os.RemoveAll(filepath.Join(dst, name))
		}
	}
	for _, entry := range entries {
		name := entry.Name()
		if err := migrateRename(filepath.Join(stage, name), filepath.Join(dst, name)); err != nil {
			rollback()
			return err
		}
		moved = append(moved, name)
	}
	return nil
}

func within(dir, parent string) bool {
	rel, err := filepath.Rel(parent, dir)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func clearDir(dir string) error {
	if err := migrateRemove(dir); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("datadir: %s 不是空目录: %w", dir, err)
	}
	return nil
}

func verifyDatabase(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var h header
	if _, err := io.ReadFull(f, h[:]); err != nil {
		return fmt.Errorf("datadir: %s 无法读取: %w", path, err)
	}
	if h != sqliteHeader {
		return errors.New("datadir: 复制出的 " + Database + " 不是 SQLite 数据库")
	}
	return nil
}

func copyDataDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if skipEntry(d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(path, target)
	})
}

func skipEntry(d os.DirEntry) bool {
	name := d.Name()
	if d.IsDir() && strings.HasPrefix(name, stagePrefix) {
		return true
	}
	if name == Database+"-shm" {
		return true
	}
	return strings.HasSuffix(name, ".lock")
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
