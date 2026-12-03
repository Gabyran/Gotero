package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gotero/internal/connector"
	"gotero/internal/store"
)

var pingURL = "http://127.0.0.1:" + strconv.Itoa(connector.DefaultPort) + "/connector/ping"

type env struct {
	DB     string
	Stdout io.Writer
	Stderr io.Writer
	Ctx    context.Context
}

type command struct {
	Name  string
	Usage string
	Run   func(e *env, args []string) int
}

var commands = map[string]*command{}

func register(c *command) { commands[c.Name] = c }

func Run(args []string, dataDir string) (bool, int) {
	return run(args, &env{
		DB:     filepath.Join(dataDir, "gotero.db"),
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Ctx:    context.Background(),
	})
}

func run(args []string, e *env) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		e.printHelp()
		return true, 0
	}
	c, ok := commands[args[0]]
	if !ok {
		return false, 0
	}
	return true, c.Run(e, args[1:])
}

func (e *env) printHelp() {
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintln(e.Stdout, commands[name].Usage)
	}
}

func (e *env) fail(err error) int {
	fmt.Fprintln(e.Stderr, "gotero:", err)
	return 1
}

func (e *env) usage(c *command) int {
	fmt.Fprintln(e.Stderr, "usage:", c.Usage)
	return 2
}

func (e *env) printJSON(v any) int {
	enc := json.NewEncoder(e.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return e.fail(err)
	}
	return 0
}

func defaultLibrary(ctx context.Context, st *store.Store) (int, error) {
	libs, err := st.Libraries(ctx)
	if err != nil {
		return 0, err
	}
	if len(libs) == 0 {
		return 0, errors.New("文库是空的")
	}
	return libs[0].ID, nil
}

func (e *env) openRO() (*store.Store, int, error) {
	st, err := store.OpenRO(e.DB)
	if err != nil {
		return nil, 0, err
	}
	lib, err := defaultLibrary(e.Ctx, st)
	if err != nil {
		st.Close()
		return nil, 0, err
	}
	return st, lib, nil
}

func (e *env) openRW() (*store.Store, int, error) {
	if guiRunning() {
		return nil, 0, errors.New("Gotero 或 Zotero 正在运行，请先退出再修改文库里的文件")
	}
	st, err := store.Open(e.DB)
	if err != nil {
		return nil, 0, err
	}
	lib, err := defaultLibrary(e.Ctx, st)
	if err != nil {
		st.Close()
		return nil, 0, err
	}
	return st, lib, nil
}

func guiRunning() bool {
	client := http.Client{Timeout: 500 * time.Millisecond}
	resp, err := client.Get(pingURL)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}

func isFileTarget(target string) bool {
	info, err := os.Stat(target)
	return err == nil && !info.IsDir()
}

func (e *env) resolveAttachment(st *store.Store, lib int, key string) (int64, string, string, error) {
	id, err := st.ItemIDByKey(lib, key)
	if err != nil {
		return 0, "", "", err
	}
	if id == 0 {
		return 0, "", "", fmt.Errorf("找不到条目 %s", key)
	}
	attKey := key
	if _, typ, err := st.AttachmentPath(id); err != nil || typ != "application/pdf" {
		children, err := st.Children(e.Ctx, lib, key)
		if err != nil {
			return 0, "", "", err
		}
		var pdfs []string
		for _, child := range children {
			if child.Data.ItemType == "attachment" && child.Data.ContentType == "application/pdf" {
				pdfs = append(pdfs, child.Key)
			}
		}
		switch len(pdfs) {
		case 0:
			return 0, "", "", fmt.Errorf("条目 %s 没有 PDF 附件", key)
		case 1:
			attKey = pdfs[0]
		default:
			return 0, "", "", fmt.Errorf("条目 %s 有多个 PDF 附件，请直接指定附件 key：%s", key, strings.Join(pdfs, " "))
		}
		id, err = st.ItemIDByKey(lib, attKey)
		if err != nil {
			return 0, "", "", err
		}
	}
	path, err := st.AttachmentLocalPath(id)
	if err != nil {
		return 0, "", "", err
	}
	if path == "" {
		return 0, "", "", fmt.Errorf("附件 %s 没有本地文件", attKey)
	}
	return id, attKey, path, nil
}

func writeFileAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".gotero-cli-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
