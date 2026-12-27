package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"gotero/internal/control"
	"gotero/internal/ops"
	"gotero/internal/store"
	"gotero/internal/uri"
)

var Version = "0.1.0"

var ocrHookMu sync.Mutex

type env struct {
	DataDir          string
	DB               string
	ExplicitDB       bool
	LibraryID        int
	JSON             bool
	Debug            bool
	DebugText        bool
	SkipBundledFiles bool
	Stdout           io.Writer
	Stderr           io.Writer
	Stdin            io.Reader
	Ctx              context.Context
	Reg              *ops.Registry
}

type command struct {
	Name  string
	Usage string
	Run   func(e *env, args []string) int
}

type MainHooks struct {
	Migrate  func(args []string, defaultDataDir string) error
	Backfill func(args []string, defaultDB string) error
	Fulltext func(args []string, defaultDB string) error
}

var commands = map[string]*command{}

func register(c *command) { commands[c.Name] = c }

func Run(args []string, dataDir string) (bool, int) {
	handled, code, _ := RunMain(args, dataDir, MainHooks{})
	return handled, code
}

func RunMain(args []string, dataDir string, hooks MainHooks) (bool, int, string) {
	cleanDir := ""
	if strings.TrimSpace(dataDir) != "" {
		cleanDir = filepath.Clean(dataDir)
	}
	db := ""
	if cleanDir != "" {
		db = filepath.Join(cleanDir, "gotero.db")
	}
	e := &env{
		DataDir: cleanDir,
		DB:      db,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Stdin:   os.Stdin,
		Ctx:     context.Background(),
	}
	return runMain(args, e, hooks)
}

func run(args []string, e *env) (bool, int) {
	handled, code, _ := runMain(args, e, MainHooks{})
	return handled, code
}

func runMain(args []string, e *env, hooks MainHooks) (bool, int, string) {
	e.ensureDefaults()
	if len(args) == 0 {
		return false, 0, e.effectiveDataDir()
	}
	if uri.HasScheme(args[0]) {
		return false, 0, e.effectiveDataDir()
	}

	rest, helpRequested, parseErr := parseGlobalFlags(args, e)
	if parseErr != nil {
		e.JSON = e.JSON || hasJSONFlag(args)
		return true, e.failCode(2, ops.ErrInvalidInput, parseErr), ""
	}
	if helpRequested {
		e.printHelp()
		return true, 0, ""
	}
	if len(rest) == 0 {
		if !e.JSON && !e.ExplicitDB && e.LibraryID == 0 && (e.Debug || e.DebugText || e.SkipBundledFiles) {
			return false, 0, e.effectiveDataDir()
		}
		return true, e.failCode(2, ops.ErrInvalidInput, errors.New("missing command; run `gotero help` or `gotero gui`")), ""
	}

	sub := rest[0]
	subArgs := rest[1:]

	switch sub {
	case "gui":
		if len(subArgs) > 0 {
			e.JSON = e.JSON || hasJSONFlag(subArgs)
			return true, e.failCode(2, ops.ErrInvalidInput, fmt.Errorf("unexpected arguments for gui: %s", strings.Join(subArgs, " "))), ""
		}
		return false, 0, e.effectiveDataDir()
	case "help":
		e.printHelp()
		return true, 0, ""
	case "migrate":
		if hooks.Migrate != nil {
			if err := hooks.Migrate(subArgs, e.effectiveDataDir()); err != nil {
				return true, e.failCode(1, nil, fmt.Errorf("migrate: %w", err)), ""
			}
			return true, 0, ""
		}
	case "backfill":
		if hooks.Backfill != nil {
			if err := hooks.Backfill(subArgs, e.effectiveDB()); err != nil {
				return true, e.failCode(1, nil, fmt.Errorf("backfill: %w", err)), ""
			}
			return true, 0, ""
		}
	case "fulltext":
		if hooks.Fulltext != nil {
			if err := hooks.Fulltext(subArgs, e.effectiveDB()); err != nil {
				return true, e.failCode(1, nil, fmt.Errorf("fulltext: %w", err)), ""
			}
			return true, 0, ""
		}
	}

	c, ok := commands[sub]
	if !ok {
		e.JSON = e.JSON || hasJSONFlag(subArgs)
		return true, e.failCode(2, ops.ErrInvalidInput, fmt.Errorf("unknown command %q; run `gotero help`", sub)), ""
	}
	return true, c.Run(e, subArgs), ""
}

func (e *env) ensureDefaults() {
	if e.Stdout == nil {
		e.Stdout = os.Stdout
	}
	if e.Stderr == nil {
		e.Stderr = os.Stderr
	}
	if e.Stdin == nil {
		e.Stdin = os.Stdin
	}
	if e.Ctx == nil {
		e.Ctx = context.Background()
	}
}

func (e *env) opsRegistry() *ops.Registry {
	if e.Reg != nil {
		return e.Reg
	}
	e.Reg = ops.NewRegistry()
	return e.Reg
}

func (e *env) effectiveDataDir() string {
	if strings.TrimSpace(e.DataDir) != "" {
		return filepath.Clean(e.DataDir)
	}
	if strings.TrimSpace(e.DB) != "" && !e.ExplicitDB && filepath.Base(e.DB) == "gotero.db" {
		return filepath.Clean(filepath.Dir(e.DB))
	}
	return ""
}

func (e *env) effectiveDB() string {
	if strings.TrimSpace(e.DB) != "" {
		return filepath.Clean(e.DB)
	}
	if dir := e.effectiveDataDir(); dir != "" {
		return filepath.Join(dir, "gotero.db")
	}
	return ""
}

func (e *env) usesExternalDB() bool {
	if !e.ExplicitDB || strings.TrimSpace(e.DB) == "" {
		return false
	}
	dir := strings.TrimSpace(e.DataDir)
	if dir == "" {
		return true
	}
	return filepath.Clean(e.DB) != filepath.Clean(filepath.Join(dir, "gotero.db"))
}

func parseGlobalBoolFlag(flagName, val string, hasEq bool) (bool, error) {
	if !hasEq {
		return true, nil
	}
	b, err := strconv.ParseBool(val)
	if err != nil {
		return false, fmt.Errorf("invalid %s value %q", flagName, val)
	}
	return b, nil
}

func parseGlobalFlags(args []string, e *env) ([]string, bool, error) {
	i := 0
	for i < len(args) {
		arg := args[i]
		if arg == "--" {
			i++
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			break
		}
		if arg == "-h" || arg == "--help" {
			return nil, true, nil
		}
		name, val, hasEq := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		switch name {
		case "json":
			b, err := parseGlobalBoolFlag("--json", val, hasEq)
			if err != nil {
				return nil, false, err
			}
			e.JSON = b
			i++
		case "debug":
			b, err := parseGlobalBoolFlag("--debug", val, hasEq)
			if err != nil {
				return nil, false, err
			}
			e.Debug = b
			i++
		case "debug-text":
			b, err := parseGlobalBoolFlag("--debug-text", val, hasEq)
			if err != nil {
				return nil, false, err
			}
			e.DebugText = b
			i++
		case "skip-bundled-files":
			b, err := parseGlobalBoolFlag("--skip-bundled-files", val, hasEq)
			if err != nil {
				return nil, false, err
			}
			e.SkipBundledFiles = b
			i++
		case "ZoteroDebug":
			b, err := parseGlobalBoolFlag("-ZoteroDebug", val, hasEq)
			if err != nil {
				return nil, false, err
			}
			e.Debug = b
			fmt.Fprintln(e.Stderr, "gotero: warning: -ZoteroDebug is deprecated; use --debug instead")
			i++
		case "ZoteroDebugText":
			b, err := parseGlobalBoolFlag("-ZoteroDebugText", val, hasEq)
			if err != nil {
				return nil, false, err
			}
			e.DebugText = b
			fmt.Fprintln(e.Stderr, "gotero: warning: -ZoteroDebugText is deprecated; use --debug-text instead")
			i++
		case "ZoteroSkipBundledFiles":
			b, err := parseGlobalBoolFlag("-ZoteroSkipBundledFiles", val, hasEq)
			if err != nil {
				return nil, false, err
			}
			e.SkipBundledFiles = b
			fmt.Fprintln(e.Stderr, "gotero: warning: -ZoteroSkipBundledFiles is deprecated; use --skip-bundled-files instead")
			i++
		case "data-dir":
			if !hasEq {
				if i+1 >= len(args) {
					return nil, false, errors.New("missing value for --data-dir")
				}
				i++
				val = args[i]
			}
			if strings.TrimSpace(val) == "" {
				return nil, false, errors.New("empty value for --data-dir")
			}
			e.DataDir = filepath.Clean(val)
			if !e.ExplicitDB {
				e.DB = filepath.Join(e.DataDir, "gotero.db")
			}
			i++
		case "db":
			if !hasEq {
				if i+1 >= len(args) {
					return nil, false, errors.New("missing value for --db")
				}
				i++
				val = args[i]
			}
			if strings.TrimSpace(val) == "" {
				return nil, false, errors.New("empty value for --db")
			}
			e.DB = filepath.Clean(val)
			e.ExplicitDB = true
			i++
		case "library":
			if !hasEq {
				if i+1 >= len(args) {
					return nil, false, errors.New("missing value for --library")
				}
				i++
				val = args[i]
			}
			id, err := strconv.Atoi(val)
			if err != nil || id < 0 {
				return nil, false, fmt.Errorf("invalid --library value %q", val)
			}
			e.LibraryID = id
			i++
		default:
			return nil, false, fmt.Errorf("unknown flag %q", arg)
		}
	}
	return args[i:], false, nil
}

func hasJSONFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--json" || a == "-json" || a == "--json=true" || a == "-json=true" {
			return true
		}
	}
	return false
}

func (e *env) printHelp() {
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Fprintln(e.Stdout, "用法: gotero [--data-dir 目录] [--db 文件] [--library ID] [--json] [--debug] [--debug-text] [--skip-bundled-files] <命令> [参数]")
	fmt.Fprintln(e.Stdout, "gotero gui")
	for _, name := range names {
		fmt.Fprintln(e.Stdout, commands[name].Usage)
	}
}

func (e *env) fail(err error) int {
	return e.failCode(1, err, err)
}

func (e *env) failJSON(asJSON bool, err error) int {
	if asJSON {
		e.JSON = true
	}
	return e.failCode(1, err, err)
}

func (e *env) failCode(code int, sentinel error, err error) int {
	if err == nil {
		err = errors.New("unknown error")
	}
	fmt.Fprintln(e.Stderr, "gotero:", err)
	if e.JSON {
		errCode := "internal"
		if sentinel != nil {
			errCode = ops.ErrorCode(sentinel)
		} else {
			errCode = ops.ErrorCode(err)
		}
		_ = e.writeJSON(e.Stdout, map[string]any{
			"ok":    false,
			"code":  errCode,
			"error": err.Error(),
		})
	}
	return code
}

func (e *env) usage(c *command) int {
	fmt.Fprintln(e.Stderr, "usage:", c.Usage)
	if e.JSON {
		_ = e.writeJSON(e.Stdout, map[string]any{
			"ok":    false,
			"code":  "invalid_input",
			"error": "usage: " + c.Usage,
		})
	}
	return 2
}

func (e *env) usageMsg(msg string) int {
	fmt.Fprintln(e.Stderr, "usage:", msg)
	if e.JSON {
		_ = e.writeJSON(e.Stdout, map[string]any{
			"ok":    false,
			"code":  "invalid_input",
			"error": "usage: " + msg,
		})
	}
	return 2
}

func (e *env) writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (e *env) printJSON(v any) int {
	if err := e.writeJSON(e.Stdout, v); err != nil {
		return e.fail(err)
	}
	return 0
}

func (e *env) printRawJSON(raw json.RawMessage) int {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		trimmed = []byte("null")
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, trimmed, "", "  "); err != nil {
		fmt.Fprintln(e.Stdout, string(trimmed))
		return 0
	}
	buf.WriteByte('\n')
	_, err := e.Stdout.Write(buf.Bytes())
	if err != nil {
		return e.fail(err)
	}
	return 0
}

func execAction(e *env, action string, args any) (json.RawMessage, ops.ChangeSet, error) {
	e.ensureDefaults()
	rawArgs, err := marshalActionArgs(args)
	if err != nil {
		return nil, ops.ChangeSet{}, err
	}

	if !e.usesExternalDB() {
		if dataDir := e.effectiveDataDir(); dataDir != "" {
			if cli, ok := control.Discover(e.Ctx, dataDir); ok {
				resp, err := cli.Exec(e.Ctx, action, rawArgs, e.LibraryID)
				if err != nil {
					return nil, ops.ChangeSet{}, err
				}
				return resp.Data, resp.Changes, nil
			}
		}
	}

	reg := e.opsRegistry()
	act, ok := reg.Get(action)
	if !ok {
		return nil, ops.ChangeSet{}, fmt.Errorf("%w: unknown action %q", ops.ErrNotFound, action)
	}

	var st *store.Store
	if !canRunWithoutDB(act.Name, rawArgs) {
		dbPath := e.effectiveDB()
		if needsWritableStore(act) {
			st, err = store.Open(dbPath)
		} else {
			st, err = store.OpenRO(dbPath)
		}
		if err != nil {
			return nil, ops.ChangeSet{}, err
		}
		defer st.Close()
	}

	if act.Name == "pdf.ocr" && ocrRecognize != nil {
		ocrHookMu.Lock()
		old := ops.OCRRecognize
		ops.OCRRecognize = ocrRecognize
		defer func() {
			ops.OCRRecognize = old
			ocrHookMu.Unlock()
		}()
	}

	opEnv := &ops.Env{
		Store:     st,
		DataDir:   e.effectiveDataDir(),
		LibraryID: e.LibraryID,
	}
	res, err := reg.Execute(e.Ctx, opEnv, act.Name, rawArgs)
	if err != nil {
		return nil, ops.ChangeSet{}, err
	}
	dataRaw, err := json.Marshal(res.Data)
	if err != nil {
		return nil, ops.ChangeSet{}, err
	}
	return dataRaw, res.Changes, nil
}

func marshalActionArgs(args any) (json.RawMessage, error) {
	switch v := args.(type) {
	case nil:
		return json.RawMessage("{}"), nil
	case json.RawMessage:
		trimmed := bytes.TrimSpace(v)
		if len(trimmed) == 0 || string(trimmed) == "null" {
			return json.RawMessage("{}"), nil
		}
		return trimmed, nil
	case []byte:
		trimmed := bytes.TrimSpace(v)
		if len(trimmed) == 0 || string(trimmed) == "null" {
			return json.RawMessage("{}"), nil
		}
		return json.RawMessage(trimmed), nil
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ops.ErrInvalidInput, err)
		}
		return raw, nil
	}
}

func needsWritableStore(act ops.Action) bool {
	return act.Access != ops.AccessRead
}

func canRunWithoutDB(actionName string, rawArgs json.RawMessage) bool {
	switch actionName {
	case "pdf.ocr", "pdf.outline.show", "pdf.outline.detect", "pdf.outline.toc", "pdf.outline.apply":
		var in struct {
			Key  string `json:"key"`
			Path string `json:"path"`
		}
		if json.Unmarshal(rawArgs, &in) == nil {
			return strings.TrimSpace(in.Key) == "" && strings.TrimSpace(in.Path) != ""
		}
	}
	return false
}

func parseFlagsPermissive(fs *flag.FlagSet, args []string) error {
	type boolFlagger interface {
		IsBoolFlag() bool
	}
	isBool := func(name string) bool {
		f := fs.Lookup(name)
		if f == nil {
			return false
		}
		bf, ok := f.Value.(boolFlagger)
		return ok && bf.IsBoolFlag()
	}

	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			pos = append(pos, a)
			continue
		}
		flags = append(flags, a)
		if strings.Contains(a, "=") {
			continue
		}
		name := strings.TrimLeft(a, "-")
		if fs.Lookup(name) != nil && !isBool(name) && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return fs.Parse(append(flags, pos...))
}

func isFileTarget(target string) bool {
	info, err := os.Stat(target)
	return err == nil && !info.IsDir()
}

func writeFileAtomic(path string, data []byte) error {
	return ops.WriteFileAtomic(path, data)
}

func readJSONInput(e *env, inputStr, inputFile string) (json.RawMessage, error) {
	inputStr = strings.TrimSpace(inputStr)
	inputFile = strings.TrimSpace(inputFile)
	if inputStr != "" && inputFile != "" {
		return nil, fmt.Errorf("%w: cannot specify both --input and --input-file", ops.ErrInvalidInput)
	}
	var raw []byte
	var err error
	switch {
	case inputStr == "-" || inputFile == "-":
		raw, err = io.ReadAll(e.Stdin)
	case inputFile != "":
		raw, err = os.ReadFile(inputFile)
	case inputStr != "":
		raw = []byte(inputStr)
	default:
		return json.RawMessage("{}"), nil
	}
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage("{}"), nil
	}
	if !json.Valid(trimmed) {
		return nil, fmt.Errorf("%w: invalid JSON input", ops.ErrInvalidInput)
	}
	return json.RawMessage(trimmed), nil
}
