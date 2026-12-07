package datadir

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"gotero/internal/platform"
)

const (
	EnvVar      = "GOTERO_DATA"
	EnvConfig   = "GOTERO_CONFIG"
	DefaultName = "Gotero"
	Database    = "gotero.db"
	Storage     = "storage"
	stateName   = "datadir.json"
)

type State struct {
	DataDir   string `json:"dataDir,omitempty"`
	Pending   string `json:"pending,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

func Home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

func Default() string {
	return DefaultFor(runtime.GOOS, Home(), os.Getenv("LOCALAPPDATA"))
}

func DefaultFor(goos, home, localAppData string) string {
	return platform.DataDir(goos, home, localAppData)
}

func ConfigDir() string {
	if v := strings.TrimSpace(os.Getenv(EnvConfig)); v != "" {
		return v
	}
	return ConfigDirFor(runtime.GOOS, Home(), os.Getenv("APPDATA"))
}

func ConfigDirFor(goos, home, appData string) string {
	return platform.ConfigDir(goos, home, appData)
}

func StatePath(configDir string) string {
	return filepath.Join(configDir, stateName)
}

func Load(configDir string) State {
	var s State
	raw, err := os.ReadFile(StatePath(configDir))
	if err != nil {
		return State{}
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return State{}
	}
	return s
}

func Save(configDir string, s State) error {
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	path := StatePath(configDir)
	tmp, err := os.CreateTemp(configDir, ".datadir-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

func SetDataDir(configDir, dir string) error {
	s := Load(configDir)
	s.DataDir = filepath.Clean(dir)
	s.Pending = ""
	s.LastError = ""
	return Save(configDir, s)
}

func SetPending(configDir, dir string) error {
	s := Load(configDir)
	s.Pending = filepath.Clean(dir)
	s.LastError = ""
	return Save(configDir, s)
}

func ClearPending(configDir string) error {
	s := Load(configDir)
	if s.Pending == "" && s.LastError == "" {
		return nil
	}
	s.Pending = ""
	s.LastError = ""
	return Save(configDir, s)
}

func LastError(configDir string) string {
	return strings.TrimSpace(Load(configDir).LastError)
}

func SetLastError(configDir, msg string) error {
	s := Load(configDir)
	s.LastError = strings.TrimSpace(msg)
	return Save(configDir, s)
}

func ClearLastError(configDir string) error {
	s := Load(configDir)
	if s.LastError == "" {
		return nil
	}
	s.LastError = ""
	return Save(configDir, s)
}

func SamePath(a, b string) bool {
	return samePathFor(runtime.GOOS, a, b)
}

func samePathFor(goos, a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return a == b
	}
	if platform.Normalize(goos) == platform.Windows {
		a = normalizeWinPath(a)
		b = normalizeWinPath(b)
		return strings.EqualFold(a, b)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func IsRoot(dir string) bool {
	return isRootFor(runtime.GOOS, dir)
}

func isRootFor(goos, dir string) bool {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return false
	}
	if platform.Normalize(goos) == platform.Windows {
		p := normalizeWinPath(dir)
		// Drive root like "C:\" or "D:"
		if len(p) == 3 && isASCIIAlpha(p[0]) && p[1] == ':' && p[2] == '\\' {
			return true
		}
		if len(p) == 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
			return true
		}
		// UNC share root like "\\server\share"
		if strings.HasPrefix(p, `\\`) {
			rest := strings.Trim(strings.TrimPrefix(p, `\\`), `\`)
			parts := strings.Split(rest, `\`)
			return len(parts) <= 2
		}
		return p == `\`
	}
	clean := filepath.Clean(dir)
	return filepath.Dir(clean) == clean
}

func Within(dir, parent string) bool {
	return withinFor(runtime.GOOS, dir, parent)
}

func withinFor(goos, dir, parent string) bool {
	dir, parent = strings.TrimSpace(dir), strings.TrimSpace(parent)
	if dir == "" || parent == "" {
		return false
	}
	if platform.Normalize(goos) == platform.Windows {
		d := strings.ToLower(normalizeWinPath(dir))
		p := strings.ToLower(normalizeWinPath(parent))
		if d == p {
			return false
		}
		if !strings.HasSuffix(p, `\`) {
			p += `\`
		}
		return strings.HasPrefix(d, p)
	}
	return within(filepath.Clean(dir), filepath.Clean(parent))
}

func normalizeWinPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "/", `\`)
	isUNC := strings.HasPrefix(p, `\\`)
	var parts []string
	trimmed := p
	if isUNC {
		trimmed = strings.TrimPrefix(p, `\\`)
	}
	for _, seg := range strings.Split(trimmed, `\`) {
		switch seg {
		case "", ".":
			continue
		case "..":
			if len(parts) > 0 && !(len(parts) == 1 && len(parts[0]) == 2 && parts[0][1] == ':') {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, seg)
		}
	}
	if isUNC {
		return `\\` + strings.Join(parts, `\`)
	}
	if len(parts) == 0 {
		return `\`
	}
	if len(parts) == 1 && len(parts[0]) == 2 && isASCIIAlpha(parts[0][0]) && parts[0][1] == ':' {
		return parts[0] + `\`
	}
	out := strings.Join(parts, `\`)
	if strings.HasPrefix(p, `\`) && !(len(parts[0]) == 2 && parts[0][1] == ':') {
		out = `\` + out
	}
	return out
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// CheckWritable verifies that dir (or its nearest existing ancestor if dir does
// not exist yet) allows creating files, without creating dir or leaving probes.
func CheckWritable(dir string) error {
	dir = filepath.Clean(strings.TrimSpace(dir))
	if dir == "" || dir == "." {
		return os.ErrInvalid
	}
	probeDir := dir
	for {
		fi, err := os.Stat(probeDir)
		if err == nil {
			if !fi.IsDir() {
				return os.ErrInvalid
			}
			break
		}
		if !os.IsNotExist(err) {
			return err
		}
		parent := filepath.Dir(probeDir)
		if parent == probeDir {
			return err
		}
		probeDir = parent
	}
	f, err := os.CreateTemp(probeDir, ".gotero-write-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

func Environment() string {
	return filepath.Clean(strings.TrimSpace(os.Getenv(EnvVar)))
}

func FromEnvironment() bool {
	return strings.TrimSpace(os.Getenv(EnvVar)) != ""
}

func Resolve() string {
	if FromEnvironment() {
		return Environment()
	}
	return ResolveSaved(ConfigDir())
}

func ResolveSaved(configDir string) string {
	if d := strings.TrimSpace(Load(configDir).DataDir); d != "" {
		return filepath.Clean(d)
	}
	return Default()
}
