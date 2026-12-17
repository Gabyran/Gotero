package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
)

type Command struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type Setting struct {
	Key     string   `json:"key"`
	Type    string   `json:"type"`
	Label   string   `json:"label"`
	Default any      `json:"default"`
	Options []string `json:"options"`
	Min     float64  `json:"min"`
	Max     float64  `json:"max"`
	Help    string   `json:"help"`
}

type Manifest struct {
	Name        string    `json:"name"`
	Version     string    `json:"version"`
	Description string    `json:"description"`
	Commands    []Command `json:"commands"`
	Events      []string  `json:"events"`
	Settings    []Setting `json:"settings"`
	Panel       string    `json:"panel"`
}

type fileConfig struct {
	Plugins map[string]fileEntry `toml:"plugins"`
}

type fileEntry struct {
	Enabled  bool           `toml:"enabled"`
	Command  []string       `toml:"command"`
	Settings map[string]any `toml:"settings"`
}

type Entry struct {
	Name     string
	Dir      string
	Manifest Manifest
	Enabled  bool
	Command  []string
	Settings map[string]any
	proc     *proc
	err      string
	missing  bool
}

type Item struct {
	ID       int64
	Key      string
	Type     string
	Title    string
	Date     string
	Creators string
	Tags     []string
	Fields   map[string]string
}

type Host struct {
	cfgPath   string
	plugins   string
	mu        sync.Mutex
	entries   []*Entry
	status    func(string)
	items     func() []Item
	stopWatch chan struct{}
	stopOnce  sync.Once
	lastMod   time.Time
}

var (
	initTimeout    = 30 * time.Second
	commandTimeout = 30 * time.Second
)

func NewHost(cfgPath, pluginsDir string) (*Host, error) {
	h := &Host{cfgPath: cfgPath, plugins: pluginsDir, status: func(string) {}}
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return nil, err
	}
	if _, err := os.Stat(cfgPath); errors.Is(err, os.ErrNotExist) {
		os.WriteFile(cfgPath, []byte(defaultConfig), 0o644)
	}
	if err := h.Reload(); err != nil {
		return h, err
	}
	h.stopWatch = make(chan struct{})
	go h.watch()
	return h, nil
}

const defaultConfig = `# gotero plugins. One file for every plugin: enable, disable and configure.
# Settings the manifest declares appear here; the app edits this file for you.

[plugins.cite]
enabled = true
# command runs the plugin; a relative path is under the app's plugins directory.
command = ["./cite"]

[plugins.cite.settings]
style = "author-date"
`

func (h *Host) OnStatus(fn func(string)) {
	h.mu.Lock()
	h.status = fn
	h.mu.Unlock()
}

func (h *Host) SetItems(fn func() []Item) {
	h.mu.Lock()
	h.items = fn
	h.mu.Unlock()
}

func (h *Host) notify(msg string) {
	h.mu.Lock()
	fn := h.status
	h.mu.Unlock()
	if fn != nil {
		fn(msg)
	}
}

func (h *Host) Reload() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.entries {
		if e.proc != nil {
			e.proc.Close()
			e.proc = nil
		}
	}
	h.entries = nil

	var cfg fileConfig
	if data, err := os.ReadFile(h.cfgPath); err == nil {
		if err := toml.Unmarshal(data, &cfg); err != nil {
			return fmt.Errorf("plugins.toml: %w", err)
		}
	}
	names := make([]string, 0, len(cfg.Plugins))
	for name := range cfg.Plugins {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fc := cfg.Plugins[name]
		e := &Entry{Name: name, Dir: filepath.Join(h.plugins, name), Enabled: fc.Enabled, Settings: fc.Settings}
		if e.Settings == nil {
			e.Settings = map[string]any{}
		}
		data, err := os.ReadFile(filepath.Join(e.Dir, "manifest.json"))
		if err != nil {
			e.missing = true
			e.err = "no manifest.json"
			h.entries = append(h.entries, e)
			continue
		}
		if err := json.Unmarshal(data, &e.Manifest); err != nil {
			e.err = "manifest: " + err.Error()
			h.entries = append(h.entries, e)
			continue
		}
		for _, s := range e.Manifest.Settings {
			if _, ok := e.Settings[s.Key]; !ok && s.Default != nil {
				e.Settings[s.Key] = s.Default
			}
		}
		e.Command = fc.Command
		if len(e.Command) == 0 {
			e.Command = []string{"./" + name}
		}
		if e.Enabled {
			if err := h.start(e); err != nil {
				e.err = err.Error()
			}
		}
		h.entries = append(h.entries, e)
	}
	return nil
}

func (h *Host) start(e *Entry) error {
	argv := append([]string(nil), e.Command...)
	if len(argv) == 0 {
		return errors.New("no command")
	}
	if !filepath.IsAbs(argv[0]) {
		argv[0] = filepath.Join(e.Dir, argv[0])
	}
	if _, err := os.Stat(argv[0]); err != nil {
		return fmt.Errorf("missing executable %s", argv[0])
	}
	p, err := startProc(argv, e.Dir)
	if err != nil {
		return err
	}
	e.proc = p
	init := map[string]any{
		"protocol": 1,
		"plugin":   e.Manifest.Name,
		"settings": e.Settings,
	}
	if _, err := p.Call("initialize", init, initTimeout); err != nil {
		p.Close()
		e.proc = nil
		return fmt.Errorf("initialize: %w", err)
	}
	return nil
}

type PluginInfo struct {
	Name        string
	Version     string
	Description string
	Enabled     bool
	Running     bool
	Error       string
	Missing     bool
	Manifest    Manifest
	Settings    map[string]any
}

func (h *Host) Plugins() []PluginInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]PluginInfo, 0, len(h.entries))
	for _, e := range h.entries {
		out = append(out, PluginInfo{
			Name: e.Name, Version: e.Manifest.Version, Description: e.Manifest.Description,
			Enabled: e.Enabled, Running: e.proc != nil, Error: e.err, Missing: e.missing,
			Manifest: e.Manifest, Settings: e.Settings,
		})
	}
	return out
}

type PluginCommand struct {
	Plugin string
	ID     string
	Title  string
}

func (h *Host) Commands() []PluginCommand {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []PluginCommand
	for _, e := range h.entries {
		if !e.Enabled || e.proc == nil {
			continue
		}
		for _, c := range e.Manifest.Commands {
			out = append(out, PluginCommand{Plugin: e.Name, ID: c.ID, Title: c.Title})
		}
	}
	return out
}

func (h *Host) RunCommand(plugin, command string, item map[string]any) (string, error) {
	h.mu.Lock()
	var e *Entry
	for _, x := range h.entries {
		if x.Name == plugin {
			e = x
		}
	}
	if e == nil || e.proc == nil {
		h.mu.Unlock()
		return "", fmt.Errorf("plugin %q not running", plugin)
	}
	p := e.proc
	settings := e.Settings
	h.mu.Unlock()

	res, err := p.Call("command/run", map[string]any{
		"command":  command,
		"item":     item,
		"settings": settings,
	}, commandTimeout)
	if err != nil {
		return "", err
	}
	var out struct {
		Text string `json:"text"`
	}
	json.Unmarshal(res, &out)
	if out.Text == "" {
		return "", errors.New("plugin returned nothing")
	}
	return out.Text, nil
}

func (h *Host) Emit(event string, payload map[string]any) {
	h.mu.Lock()
	var targets []*proc
	for _, e := range h.entries {
		if e.proc == nil {
			continue
		}
		for _, ev := range e.Manifest.Events {
			if ev == event {
				targets = append(targets, e.proc)
				break
			}
		}
	}
	h.mu.Unlock()
	for _, p := range targets {
		p.Notify("event/"+event, payload)
	}
}

func (h *Host) SetEnabled(name string, on bool) error {
	return h.update(name, func(fc *fileEntry) { fc.Enabled = on })
}

func (h *Host) SetSetting(name, key string, value any) error {
	return h.update(name, func(fc *fileEntry) {
		if fc.Settings == nil {
			fc.Settings = map[string]any{}
		}
		fc.Settings[key] = value
	})
}

func (h *Host) update(name string, fn func(*fileEntry)) error {
	h.mu.Lock()
	var cfg fileConfig
	data, err := os.ReadFile(h.cfgPath)
	if err != nil {
		h.mu.Unlock()
		return err
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		h.mu.Unlock()
		return err
	}
	fc := cfg.Plugins[name]
	fn(&fc)
	cfg.Plugins[name] = fc
	h.mu.Unlock()

	if err := writeConfig(h.cfgPath, cfg); err != nil {
		return err
	}
	return h.Reload()
}

func writeConfig(path string, cfg fileConfig) error {
	var b strings.Builder
	b.WriteString("# gotero plugins. One file for every plugin: enable, disable and configure.\n\n")
	names := make([]string, 0, len(cfg.Plugins))
	for n := range cfg.Plugins {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		e := cfg.Plugins[n]
		fmt.Fprintf(&b, "[plugins.%s]\n", n)
		fmt.Fprintf(&b, "enabled = %v\n", e.Enabled)
		if len(e.Command) > 0 {
			quoted := make([]string, 0, len(e.Command))
			for _, a := range e.Command {
				quoted = append(quoted, fmt.Sprintf("%q", a))
			}
			fmt.Fprintf(&b, "command = [%s]\n", strings.Join(quoted, ", "))
		}
		if len(e.Settings) > 0 {
			fmt.Fprintf(&b, "\n[plugins.%s.settings]\n", n)
			keys := make([]string, 0, len(e.Settings))
			for k := range e.Settings {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&b, "%s = %s\n", k, tomlValue(e.Settings[k]))
			}
		}
		b.WriteString("\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func tomlValue(v any) string {
	switch x := v.(type) {
	case string:
		return fmt.Sprintf("%q", x)
	case bool:
		return fmt.Sprintf("%v", x)
	case int64:
		return fmt.Sprintf("%d", x)
	case int:
		return fmt.Sprintf("%d", x)
	case float64:
		return fmt.Sprintf("%v", x)
	}
	return fmt.Sprintf("%q", fmt.Sprint(v))
}

func (h *Host) watch() {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	stop := h.stopWatch
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			info, err := os.Stat(h.cfgPath)
			if err != nil {
				continue
			}
			if info.ModTime().After(h.lastMod) && !h.lastMod.IsZero() {
				h.lastMod = info.ModTime()
				h.notify("plugins: config changed, reloading")
				h.Reload()
				continue
			}
			h.lastMod = info.ModTime()
		}
	}
}

func (h *Host) Close() {
	h.stopOnce.Do(func() { close(h.stopWatch) })
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.entries {
		if e.proc != nil {
			e.proc.Close()
			e.proc = nil
		}
	}
}
