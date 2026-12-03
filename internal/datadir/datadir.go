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
	DataDir string `json:"dataDir,omitempty"`
	Pending string `json:"pending,omitempty"`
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
	return Save(configDir, s)
}

func SetPending(configDir, dir string) error {
	s := Load(configDir)
	s.Pending = filepath.Clean(dir)
	return Save(configDir, s)
}

func ClearPending(configDir string) error {
	s := Load(configDir)
	if s.Pending == "" {
		return nil
	}
	s.Pending = ""
	return Save(configDir, s)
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
