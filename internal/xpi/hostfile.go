package xpi

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

func init() {
	registerHostModule(func(pl *Plugin, h *goja.Object) {
		rt := pl.rt

		h.Set("pathJoin", func(parts []string) string {
			return joinPath(parts)
		})
		h.Set("pathJoinRelative", func(root, rel string) (string, error) {
			if isAbsPath(rel) {
				return "", plainError("相对路径不能是绝对路径：%s", rel)
			}
			return joinPath([]string{root, rel}), nil
		})
		h.Set("pathParent", func(s string, depth int) string {
			return parentPath(s, depth)
		})
		h.Set("pathFilename", baseName)
		h.Set("pathNormalize", cleanPath)
		h.Set("pathIsAbsolute", isAbsPath)
		h.Set("pathSplit", splitPath)
		h.Set("pathSplitRelative", func(s, root string) ([]string, error) {
			return splitRelativePath(s, root)
		})
		h.Set("pathToRelative", relativePath)
		h.Set("pathToFileURI", func(s string) string {
			u := url.URL{Scheme: "file", Path: s}
			return u.String()
		})
		h.Set("pathFromFileURI", fileURIPath)
		h.Set("dirPath", pl.fileDirPath)

		h.Set("fsStat", statPath)
		h.Set("fsTarget", func(s string) (string, error) {
			target, err := os.Readlink(s)
			if err != nil {
				return "", err
			}
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(s), target)
			}
			return target, nil
		})
		h.Set("fsRead", func(s string) (goja.Value, error) {
			b, err := os.ReadFile(s)
			if err != nil {
				return nil, wrapOSError(err, s)
			}
			return rt.ToValue(rt.NewArrayBuffer(b)), nil
		})
		h.Set("fsReadUTF8", func(s string) (string, error) {
			b, err := os.ReadFile(s)
			if err != nil {
				return "", wrapOSError(err, s)
			}
			return string(b), nil
		})
		h.Set("fsList", listPath)
		h.Set("pathSep", func() string {
			return string(os.PathSeparator)
		})
		h.Set("reveal", func(path string) {
			pl.UI().ShowFile(path)
		})
		h.Set("fsLaunch", launchFile)
		h.Set("fsRemove", func(path string, recursive bool) error {
			return removePath(path, false, recursive)
		})
		h.Set("fsMkdir", func(path string) error {
			return makeDirPath(path, true, true)
		})
		h.Set("fsCreate", createPath)
		h.Set("fsMove", movePath)
		h.Set("fsCopy", copyPath)

		h.Set("ioRead", func(path string, maxBytes, offset int64) goja.Value {
			return pl.async(func() (any, error) {
				return readPath(path, maxBytes, offset)
			})
		})
		h.Set("ioReadUTF8", func(path string, maxBytes, offset int64) goja.Value {
			return pl.async(func() (any, error) {
				b, err := readPath(path, maxBytes, offset)
				if err != nil {
					return nil, err
				}
				return string(b), nil
			})
		})
		h.Set("ioWriteSync", func(path string, data goja.Value, mode string, noOverwrite bool, tmpPath string) error {
			b, err := toBytes(data, rt)
			if err != nil {
				return err
			}
			return writePath(path, b, mode, noOverwrite, tmpPath)
		})
		h.Set("httpGetText", func(rawURL string) goja.Value {
			return pl.async(func() (any, error) {
				return httpGetText(rawURL)
			})
		})
		h.Set("ioWrite", func(path string, data goja.Value, mode string, noOverwrite bool, tmpPath string) goja.Value {
			return pl.async(func() (any, error) {
				b, err := toBytes(data, rt)
				if err != nil {
					return nil, err
				}
				return nil, writePath(path, b, mode, noOverwrite, tmpPath)
			})
		})
		h.Set("ioWriteUTF8", func(path, text, mode string, noOverwrite bool, tmpPath string) goja.Value {
			return pl.async(func() (any, error) {
				return nil, writePath(path, []byte(text), mode, noOverwrite, tmpPath)
			})
		})
		h.Set("ioExists", func(path string) goja.Value {
			return pl.async(func() (any, error) {
				_, err := os.Stat(path)
				if err == nil {
					return true, nil
				}
				if errors.Is(err, fs.ErrNotExist) {
					return false, nil
				}
				return false, wrapOSError(err, path)
			})
		})
		h.Set("ioStat", func(path string) goja.Value {
			return pl.async(func() (any, error) {
				return statPath(path)
			})
		})
		h.Set("ioRemove", func(path string, ignoreAbsent, recursive bool) goja.Value {
			return pl.async(func() (any, error) {
				return nil, removePath(path, ignoreAbsent, recursive)
			})
		})
		h.Set("ioMakeDir", func(path string, ignoreExisting, createAncestors bool) goja.Value {
			return pl.async(func() (any, error) {
				return nil, makeDirPath(path, ignoreExisting, createAncestors)
			})
		})
		h.Set("ioMove", func(from, to string, noOverwrite bool) goja.Value {
			return pl.async(func() (any, error) {
				return nil, movePath(from, to, noOverwrite)
			})
		})
		h.Set("ioCopy", func(from, to string, recursive, noOverwrite bool) goja.Value {
			return pl.async(func() (any, error) {
				return nil, copyPath(from, to, recursive, noOverwrite)
			})
		})
		h.Set("ioChildren", func(path string) goja.Value {
			return pl.async(func() (any, error) {
				return listPath(path)
			})
		})
		h.Set("ioSetPermissions", func(path string, mode int) goja.Value {
			return pl.async(func() (any, error) {
				return nil, wrapOSError(os.Chmod(path, fs.FileMode(mode)), path)
			})
		})
		h.Set("ioSetModificationTime", func(path string, ms int64) goja.Value {
			return pl.async(func() (any, error) {
				t := time.UnixMilli(ms)
				return nil, wrapOSError(os.Chtimes(path, t, t), path)
			})
		})
		h.Set("ioCreateUniqueFile", func(parent, prefix, suffix string, mode int) goja.Value {
			return pl.async(func() (any, error) {
				return createUniquePath(parent, prefix, suffix, fs.FileMode(mode), false)
			})
		})
		streams := &streamTable{files: map[int64]*os.File{}}
		h.Set("fsStreamOpen", func(path string, flags, perm int) (int64, error) {
			return streams.open(path, flags, perm)
		})
		h.Set("fsStreamWrite", func(id int64, text string) (int64, error) {
			n, err := streams.write(id, []byte(text))
			return int64(n), err
		})
		h.Set("fsStreamFlush", func(id int64) error {
			return streams.flush(id)
		})
		h.Set("fsStreamClose", func(id int64) error {
			return streams.close(id)
		})
		h.Set("ioCreateUniqueDir", func(parent, prefix string, mode int) goja.Value {
			return pl.async(func() (any, error) {
				return createUniquePath(parent, prefix, "", fs.FileMode(mode), true)
			})
		})
	})
}

func fileErrorf(name, format string, args ...any) error {
	return errors.New(name + "|" + fmt.Sprintf(format, args...))
}

func plainError(format string, args ...any) error {
	return fileErrorf("Error", format, args...)
}

func wrapOSError(err error, path string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return fileErrorf("NotFoundError", "%s", path)
	case errors.Is(err, fs.ErrExist):
		return fileErrorf("NoModificationAllowedError", "%s", path)
	case errors.Is(err, fs.ErrPermission):
		return fileErrorf("NotAllowedError", "%s", path)
	}
	return err
}

func toBytes(v goja.Value, rt *goja.Runtime) ([]byte, error) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil, nil
	}
	switch x := v.Export().(type) {
	case goja.ArrayBuffer:
		return x.Bytes(), nil
	case []byte:
		return x, nil
	case string:
		return []byte(x), nil
	}
	obj := v.ToObject(rt)
	if obj == nil {
		return nil, plainError("写入数据无法解析")
	}
	length := int(obj.Get("length").ToInteger())
	out := make([]byte, length)
	for i := 0; i < length; i++ {
		out[i] = byte(obj.Get(fmt.Sprint(i)).ToInteger())
	}
	return out, nil
}

func joinPath(parts []string) string {
	var out string
	for _, part := range parts {
		if part == "" {
			continue
		}
		if out == "" {
			out = part
			continue
		}
		out = strings.TrimRight(out, "/\\") + string(os.PathSeparator) + strings.TrimLeft(part, "/\\")
	}
	if out == "" {
		return ""
	}
	return cleanPath(out)
}

func cleanPath(s string) string {
	if s == "" {
		return ""
	}
	if isAbsPath(s) {
		cleaned := filepath.Clean(s)
		if strings.HasSuffix(s, "/") && cleaned != string(os.PathSeparator) {
			cleaned += string(os.PathSeparator)
		}
		return cleaned
	}
	return filepath.Clean(s)
}

func isAbsPath(s string) bool {
	return filepath.IsAbs(s) || strings.HasPrefix(s, "/")
}

func parentPath(s string, depth int) string {
	if depth < 1 {
		depth = 1
	}
	out := cleanPath(s)
	for i := 0; i < depth; i++ {
		dir := filepath.Dir(out)
		if dir == out {
			return ""
		}
		out = dir
	}
	if out == "." {
		return ""
	}
	return out
}

func baseName(s string) string {
	if s == "" {
		return ""
	}
	trimmed := strings.TrimRight(s, "/\\")
	if trimmed == "" {
		return string(os.PathSeparator)
	}
	return filepath.Base(trimmed)
}

func isPathSep(r rune) bool {
	return r == '/' || (os.PathSeparator == '\\' && r == '\\')
}

func splitPath(s string) []string {
	out := []string{}
	if s == "" {
		return out
	}
	if isAbsPath(s) {
		out = append(out, "")
	}
	for _, part := range strings.FieldsFunc(s, isPathSep) {
		if part == "." {
			continue
		}
		out = append(out, part)
	}
	return out
}

func splitRelativePath(s, root string) ([]string, error) {
	rel, err := relativePath(s, root)
	if err != nil {
		return nil, err
	}
	if rel == "" {
		return []string{}, nil
	}
	return strings.Split(rel, "/"), nil
}

func relativePath(s, root string) (string, error) {
	cleaned := cleanPath(s)
	base := cleanPath(root)
	if base == "" {
		return filepath.ToSlash(cleaned), nil
	}
	if cleaned == base {
		return "", nil
	}
	prefix := strings.TrimRight(base, string(os.PathSeparator)) + string(os.PathSeparator)
	if !strings.HasPrefix(cleaned, prefix) {
		return "", fileErrorf("InvalidModificationError", "%s 不在 %s 内", s, root)
	}
	return filepath.ToSlash(cleaned[len(prefix):]), nil
}

func fileURIPath(spec string) (string, error) {
	u, err := url.Parse(spec)
	if err != nil {
		return "", err
	}
	if u.Scheme != "file" {
		return "", plainError("不是 file URI：%s", spec)
	}
	if u.Host != "" && u.Host != "localhost" {
		return "//" + u.Host + u.Path, nil
	}
	return u.Path, nil
}

func (p *Plugin) fileDirPath(name string) string {
	home, _ := os.UserHomeDir()
	switch name {
	case "profile", "localProfile":
		return p.DataDir()
	case "temp":
		return os.TempDir()
	case "home":
		return home
	case "desktop":
		return filepath.Join(home, "Desktop")
	case "downloads":
		return filepath.Join(home, "Downloads")
	case "appData":
		if dir, err := os.UserConfigDir(); err == nil {
			return dir
		}
		return home
	case "data":
		return filepath.Dir(filepath.Dir(filepath.Dir(p.dataDir)))
	case "storage":
		return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(p.dataDir))), "storage")
	case "lib", "system":
		if exe, err := os.Executable(); err == nil {
			return filepath.Dir(exe)
		}
		return string(os.PathSeparator)
	}
	return ""
}

func statPath(path string) (map[string]any, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, wrapOSError(err, path)
	}
	typ := "regular"
	if info.IsDir() {
		typ = "directory"
	}
	out := map[string]any{
		"path":         path,
		"size":         info.Size(),
		"type":         typ,
		"lastModified": info.ModTime().UnixMilli(),
		"creationTime": creationMillis(info),
		"permissions":  int(info.Mode().Perm()),
		"hidden":       strings.HasPrefix(filepath.Base(path), "."),
		"writable":     info.Mode().Perm()&0o200 != 0,
		"special":      !info.IsDir() && !info.Mode().IsRegular(),
	}
	if link, err := os.Lstat(path); err == nil {
		out["symlink"] = link.Mode()&os.ModeSymlink != 0
	}
	return out, nil
}

func creationMillis(info os.FileInfo) int64 {
	fallback := info.ModTime().UnixMilli()
	v := reflect.ValueOf(info.Sys())
	if v.Kind() == reflect.Ptr {
		if v.IsNil() {
			return fallback
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return fallback
	}
	for _, name := range []string{"Birthtimespec", "Birthtim", "Ctimespec", "Ctim"} {
		f := v.FieldByName(name)
		if !f.IsValid() || f.Kind() != reflect.Struct {
			continue
		}
		sec := f.FieldByName("Sec")
		nsec := f.FieldByName("Nsec")
		if !sec.IsValid() || !nsec.IsValid() || !sec.CanInt() || !nsec.CanInt() {
			continue
		}
		return sec.Int()*1000 + nsec.Int()/1e6
	}
	return fallback
}

func readPath(path string, maxBytes, offset int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, wrapOSError(err, path)
	}
	defer f.Close()
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return nil, wrapOSError(err, path)
		}
	}
	if maxBytes >= 0 {
		return io.ReadAll(io.LimitReader(f, maxBytes))
	}
	return io.ReadAll(f)
}

func writePath(path string, data []byte, mode string, noOverwrite bool, tmpPath string) error {
	switch mode {
	case "", "overwrite", "create", "append", "appendOrCreate":
	default:
		return plainError("未知写入模式：%s", mode)
	}
	if noOverwrite && mode != "append" && mode != "appendOrCreate" {
		if _, err := os.Lstat(path); err == nil {
			return fileErrorf("NoModificationAllowedError", "%s", path)
		}
	}
	flags := os.O_WRONLY | os.O_CREATE
	switch mode {
	case "append", "appendOrCreate":
		flags |= os.O_APPEND
		if mode == "append" {
			if _, err := os.Stat(path); err != nil {
				return wrapOSError(err, path)
			}
		}
	case "create":
		flags |= os.O_EXCL
	default:
		flags |= os.O_TRUNC
	}
	target := path
	if tmpPath != "" {
		target = tmpPath
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(target, flags, 0o644)
	if err != nil {
		return wrapOSError(err, target)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return wrapOSError(err, target)
	}
	if err := f.Close(); err != nil {
		return wrapOSError(err, target)
	}
	if tmpPath != "" && tmpPath != path {
		if err := os.Rename(tmpPath, path); err != nil {
			os.Remove(tmpPath)
			return wrapOSError(err, path)
		}
	}
	return nil
}

func listPath(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, wrapOSError(err, path)
	}
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, filepath.Join(path, entry.Name()))
	}
	return out, nil
}

func removePath(path string, ignoreAbsent, recursive bool) error {
	_, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && ignoreAbsent {
			return nil
		}
		return wrapOSError(err, path)
	}
	if recursive {
		if err := os.RemoveAll(path); err != nil {
			return wrapOSError(err, path)
		}
		return nil
	}
	return wrapOSError(os.Remove(path), path)
}

func makeDirPath(path string, ignoreExisting, createAncestors bool) error {
	info, err := os.Stat(path)
	switch {
	case err == nil:
		if info.IsDir() {
			if ignoreExisting {
				return nil
			}
			return fileErrorf("NoModificationAllowedError", "%s", path)
		}
		return fileErrorf("NoModificationAllowedError", "%s", path)
	case !errors.Is(err, fs.ErrNotExist):
		return wrapOSError(err, path)
	}
	if createAncestors {
		if err := os.MkdirAll(path, 0o755); err != nil {
			return wrapOSError(err, path)
		}
		return nil
	}
	return wrapOSError(os.Mkdir(path, 0o755), path)
}

func createPath(path string, typ int, mode int) (err error) {
	perm := fs.FileMode(mode)
	if perm == 0 {
		perm = 0o644
	}
	_, err = os.Lstat(path)
	if err == nil {
		return fileErrorf("NS_ERROR_FILE_ALREADY_EXISTS", "%s", path)
	}
	if typ == 1 {
		if err := os.MkdirAll(path, perm|0o111); err != nil {
			return wrapOSError(err, path)
		}
		return nil
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return wrapOSError(err, path)
	}
	return f.Close()
}

func movePath(from, to string, noOverwrite bool) error {
	if _, err := os.Stat(from); err != nil {
		return wrapOSError(err, from)
	}
	if noOverwrite {
		if _, err := os.Lstat(to); err == nil {
			return fileErrorf("NoModificationAllowedError", "%s", to)
		}
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	if err := copyTree(from, to, true); err != nil {
		return err
	}
	return removePath(from, false, true)
}

func copyPath(from, to string, recursive, noOverwrite bool) error {
	info, err := os.Stat(from)
	if err != nil {
		return wrapOSError(err, from)
	}
	if noOverwrite {
		if _, err := os.Lstat(to); err == nil {
			return fileErrorf("NoModificationAllowedError", "%s", to)
		}
	}
	if info.IsDir() {
		if !recursive {
			return fileErrorf("InvalidModificationError", "需要递归复制目录：%s", from)
		}
		return copyTree(from, to, true)
	}
	return copyTree(from, to, false)
}

func copyTree(from, to string, allowDir bool) error {
	src, err := os.Stat(from)
	if err != nil {
		return wrapOSError(err, from)
	}
	if src.IsDir() {
		if !allowDir {
			return fileErrorf("InvalidModificationError", "%s 是目录", from)
		}
		if err := os.MkdirAll(to, src.Mode().Perm()|0o111); err != nil {
			return wrapOSError(err, to)
		}
		entries, err := os.ReadDir(from)
		if err != nil {
			return wrapOSError(err, from)
		}
		for _, entry := range entries {
			if err := copyTree(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name()), true); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return wrapOSError(err, from)
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, src.Mode().Perm())
	if err != nil {
		return wrapOSError(err, to)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return wrapOSError(err, to)
	}
	if err := out.Close(); err != nil {
		return wrapOSError(err, to)
	}
	return nil
}

func createUniquePath(parent, prefix, suffix string, perm fs.FileMode, dir bool) (string, error) {
	if perm == 0 {
		perm = 0o644
	}
	for i := 0; i < 1024; i++ {
		name := prefix + randomToken() + suffix
		candidate := filepath.Join(parent, name)
		var err error
		if dir {
			err = os.Mkdir(candidate, perm|0o111)
		} else {
			var f *os.File
			f, err = os.OpenFile(candidate, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
			if err == nil {
				err = f.Close()
			}
		}
		if err == nil {
			return candidate, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", wrapOSError(err, candidate)
		}
	}
	return "", plainError("无法创建唯一文件名")
}

func randomToken() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%06d", time.Now().UnixNano()%1e6)
	}
	return hex.EncodeToString(b)[:6]
}

func httpGetText(rawURL string) (string, error) {
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Get(rawURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d：%s", resp.StatusCode, rawURL)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func launchFile(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}

type streamTable struct {
	mu    sync.Mutex
	next  int64
	files map[int64]*os.File
}

func (t *streamTable) open(path string, flags, perm int) (int64, error) {
	mode := os.O_WRONLY
	if flags&0x02 == 0 {
		mode = os.O_RDONLY
	}
	if flags&0x08 != 0 {
		mode |= os.O_CREATE
	}
	if flags&0x10 != 0 {
		mode |= os.O_APPEND
	}
	if flags&0x20 != 0 {
		mode |= os.O_TRUNC
	}
	fileMode := os.FileMode(perm & 0o777)
	if fileMode == 0 {
		fileMode = 0o644
	}
	f, err := os.OpenFile(path, mode, fileMode)
	if err != nil {
		return 0, wrapOSError(err, path)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.next++
	id := t.next
	t.files[id] = f
	return id, nil
}

func (t *streamTable) get(id int64) (*os.File, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	f, ok := t.files[id]
	if !ok || f == nil {
		return nil, plainError("输出流已关闭")
	}
	return f, nil
}

func (t *streamTable) write(id int64, data []byte) (int, error) {
	f, err := t.get(id)
	if err != nil {
		return 0, err
	}
	return f.Write(data)
}

func (t *streamTable) flush(id int64) error {
	f, err := t.get(id)
	if err != nil {
		return err
	}
	return f.Sync()
}

func (t *streamTable) close(id int64) error {
	t.mu.Lock()
	f, ok := t.files[id]
	if ok {
		delete(t.files, id)
	}
	t.mu.Unlock()
	if !ok || f == nil {
		return nil
	}
	return f.Close()
}
