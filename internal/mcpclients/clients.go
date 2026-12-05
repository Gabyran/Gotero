package mcpclients

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

const ServerName = "gotero"

type Transport string

const (
	TransportHTTP  Transport = "http"
	TransportStdio Transport = "stdio"
)

// Env configures host paths and Gotero endpoints for scanning and writing MCP client configs.
type Env struct {
	Home         string
	AppData      string
	OS           string
	Endpoint     string
	StdioCommand string
	StdioArgs    []string
}

// DefaultEnv returns an Env populated from the current host environment.
func DefaultEnv(endpoint string) Env {
	home, _ := os.UserHomeDir()
	cmd := "gotero"
	if exe, err := os.Executable(); err == nil && exe != "" {
		base := strings.ToLower(filepath.Base(exe))
		// Avoid baking ephemeral go test binaries into user agent configs.
		if !strings.HasSuffix(base, ".test") && !strings.HasSuffix(base, ".test.exe") {
			cmd = exe
		}
	}
	return Env{
		Home:         home,
		AppData:      os.Getenv("APPDATA"),
		OS:           runtime.GOOS,
		Endpoint:     endpoint,
		StdioCommand: cmd,
		StdioArgs:    []string{"mcp"},
	}
}

func (e Env) normalized() Env {
	if e.OS == "" {
		e.OS = runtime.GOOS
	}
	if e.StdioCommand == "" {
		e.StdioCommand = "gotero"
	}
	if len(e.StdioArgs) == 0 {
		e.StdioArgs = []string{"mcp"}
	}
	return e
}

// Client describes a detected local AI agent and its Gotero MCP connection state.
type Client struct {
	ID          string
	Name        string
	ConfigPath  string
	DisplayPath string
	Transport   Transport
	Installed   bool
	Connected   bool
	ReadErr     string
}

// FormatSnippet is a copyable MCP config snippet for the "Other apps" tab.
type FormatSnippet struct {
	ID      string
	Name    string
	Hint    string
	Content string
}

type configKind int

const (
	kindJSON configKind = iota
	kindTOML
)

type clientSpec struct {
	id        string
	name      string
	kind      configKind
	transport Transport
	rootKey   string // top-level map key in JSON/TOML, e.g. "mcpServers", "mcp", "context_servers", "mcp_servers"
	paths     func(e Env) (configPath string, detectPaths []string)
	entry     func(e Env) map[string]any
}

var specs = []clientSpec{
	{
		id:        "claude",
		name:      "Claude Code",
		kind:      kindJSON,
		transport: TransportHTTP,
		rootKey:   "mcpServers",
		paths: func(e Env) (string, []string) {
			cfgDir := os.Getenv("CLAUDE_CONFIG_DIR")
			if cfgDir != "" && e.Home == homeOrEmpty() {
				p := filepath.Join(cfgDir, ".claude.json")
				return p, []string{p, cfgDir}
			}
			p := filepath.Join(e.Home, ".claude.json")
			return p, []string{p, filepath.Join(e.Home, ".claude")}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"type": "http", "url": e.Endpoint}
		},
	},
	{
		id:        "codex",
		name:      "Codex",
		kind:      kindTOML,
		transport: TransportHTTP,
		rootKey:   "mcp_servers",
		paths: func(e Env) (string, []string) {
			dir := filepath.Join(e.Home, ".codex")
			p := filepath.Join(dir, "config.toml")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"url": e.Endpoint}
		},
	},
	{
		id:        "cursor",
		name:      "Cursor",
		kind:      kindJSON,
		transport: TransportHTTP,
		rootKey:   "mcpServers",
		paths: func(e Env) (string, []string) {
			dir := filepath.Join(e.Home, ".cursor")
			p := filepath.Join(dir, "mcp.json")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"url": e.Endpoint}
		},
	},
	{
		id:        "opencode",
		name:      "OpenCode",
		kind:      kindJSON,
		transport: TransportHTTP,
		rootKey:   "mcp",
		paths: func(e Env) (string, []string) {
			dir := filepath.Join(e.Home, ".config", "opencode")
			p := filepath.Join(dir, "opencode.json")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"type": "remote", "url": e.Endpoint, "enabled": true}
		},
	},
	{
		id:        "claude-desktop",
		name:      "Claude Desktop",
		kind:      kindJSON,
		transport: TransportStdio,
		rootKey:   "mcpServers",
		paths: func(e Env) (string, []string) {
			var dir string
			switch e.OS {
			case "darwin":
				dir = filepath.Join(e.Home, "Library", "Application Support", "Claude")
			case "windows":
				base := e.AppData
				if base == "" {
					base = filepath.Join(e.Home, "AppData", "Roaming")
				}
				dir = filepath.Join(base, "Claude")
			default:
				dir = filepath.Join(e.Home, ".config", "Claude")
			}
			p := filepath.Join(dir, "claude_desktop_config.json")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"command": e.StdioCommand, "args": slices.Clone(e.StdioArgs)}
		},
	},
	{
		id:        "gemini",
		name:      "Gemini CLI",
		kind:      kindJSON,
		transport: TransportHTTP,
		rootKey:   "mcpServers",
		paths: func(e Env) (string, []string) {
			dir := filepath.Join(e.Home, ".gemini")
			p := filepath.Join(dir, "settings.json")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"httpUrl": e.Endpoint}
		},
	},
	{
		id:        "windsurf",
		name:      "Windsurf",
		kind:      kindJSON,
		transport: TransportHTTP,
		rootKey:   "mcpServers",
		paths: func(e Env) (string, []string) {
			dir := filepath.Join(e.Home, ".codeium", "windsurf")
			p := filepath.Join(dir, "mcp_config.json")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"serverUrl": e.Endpoint}
		},
	},
	{
		id:        "zed",
		name:      "Zed",
		kind:      kindJSON,
		transport: TransportHTTP,
		rootKey:   "context_servers",
		paths: func(e Env) (string, []string) {
			dir := filepath.Join(e.Home, ".config", "zed")
			p := filepath.Join(dir, "settings.json")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"url": e.Endpoint}
		},
	},
	{
		id:        "alma",
		name:      "Alma",
		kind:      kindJSON,
		transport: TransportHTTP,
		rootKey:   "mcpServers",
		paths: func(e Env) (string, []string) {
			dir := filepath.Join(e.Home, ".config", "alma")
			p := filepath.Join(dir, "mcp.json")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"type": "http", "url": e.Endpoint}
		},
	},
	{
		id:        "bub",
		name:      "Bub",
		kind:      kindJSON,
		transport: TransportHTTP,
		rootKey:   "mcpServers",
		paths: func(e Env) (string, []string) {
			dir := filepath.Join(e.Home, ".bub")
			p := filepath.Join(dir, "mcp.json")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"url": e.Endpoint, "transport": "http"}
		},
	},
	{
		id:        "kimi",
		name:      "Kimi CLI",
		kind:      kindJSON,
		transport: TransportHTTP,
		rootKey:   "mcpServers",
		paths: func(e Env) (string, []string) {
			dir := filepath.Join(e.Home, ".kimi")
			p := filepath.Join(dir, "mcp.json")
			return p, []string{p, dir}
		},
		entry: func(e Env) map[string]any {
			return map[string]any{"url": e.Endpoint, "transport": "http"}
		},
	},
}

func homeOrEmpty() string {
	h, _ := os.UserHomeDir()
	return h
}

func shortPath(p, home string) string {
	if home == "" {
		return p
	}
	cleanHome := filepath.Clean(home)
	cleanP := filepath.Clean(p)
	if cleanP == cleanHome {
		return "~"
	}
	prefix := cleanHome + string(filepath.Separator)
	if strings.HasPrefix(cleanP, prefix) {
		return "~/" + filepath.ToSlash(strings.TrimPrefix(cleanP, prefix))
	}
	return p
}

func pathExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// Scan detects installed local AI agents and inspects whether Gotero is connected in each.
func Scan(env Env) []Client {
	e := env.normalized()
	if e.Home == "" {
		return nil
	}
	out := make([]Client, 0, len(specs))
	for _, sp := range specs {
		cfgPath, detectPaths := sp.paths(e)
		installed := false
		for _, dp := range detectPaths {
			if pathExists(dp) {
				installed = true
				break
			}
		}
		if !installed {
			continue
		}
		connected, readErr := inspectClient(sp, cfgPath)
		c := Client{
			ID:          sp.id,
			Name:        sp.name,
			ConfigPath:  cfgPath,
			DisplayPath: shortPath(cfgPath, e.Home),
			Transport:   sp.transport,
			Installed:   true,
			Connected:   connected,
		}
		if readErr != nil {
			c.ReadErr = readErr.Error()
		}
		out = append(out, c)
	}
	return out
}

func findSpec(id string) (clientSpec, bool) {
	for _, sp := range specs {
		if sp.id == id {
			return sp, true
		}
	}
	return clientSpec{}, false
}

// Connect writes Gotero's MCP entry into the specified client's native config file.
func Connect(env Env, id string) error {
	e := env.normalized()
	sp, ok := findSpec(id)
	if !ok {
		return fmt.Errorf("unknown MCP client %q", id)
	}
	cfgPath, _ := sp.paths(e)
	switch sp.kind {
	case kindJSON:
		return upsertJSON(cfgPath, sp.rootKey, ServerName, sp.entry(e))
	case kindTOML:
		return upsertCodexTOML(cfgPath, ServerName, e.Endpoint)
	default:
		return fmt.Errorf("unsupported config format for %q", id)
	}
}

// Disconnect removes Gotero's MCP entry from the specified client's native config file.
func Disconnect(env Env, id string) error {
	e := env.normalized()
	sp, ok := findSpec(id)
	if !ok {
		return fmt.Errorf("unknown MCP client %q", id)
	}
	cfgPath, _ := sp.paths(e)
	switch sp.kind {
	case kindJSON:
		return removeJSON(cfgPath, sp.rootKey, ServerName)
	case kindTOML:
		return removeCodexTOML(cfgPath, ServerName)
	default:
		return fmt.Errorf("unsupported config format for %q", id)
	}
}

// ConnectAll connects every detected, currently unconnected client that has a readable config.
func ConnectAll(env Env) ([]string, error) {
	clients := Scan(env)
	var connected []string
	var errs []error
	for _, cl := range clients {
		if cl.Connected || cl.ReadErr != "" {
			continue
		}
		if err := Connect(env, cl.ID); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", cl.Name, err))
			continue
		}
		connected = append(connected, cl.Name)
	}
	return connected, errors.Join(errs...)
}

// Snippets returns standard copyable MCP configuration snippets for the "Other apps" tab.
func Snippets(env Env) []FormatSnippet {
	e := env.normalized()
	ep := e.Endpoint
	return []FormatSnippet{
		{
			ID:   "json",
			Name: "通用 JSON",
			Hint: "Claude Code、Cursor、Cline 等",
			Content: "{\n" +
				"  \"mcpServers\": {\n" +
				"    \"gotero\": {\n" +
				"      \"type\": \"http\",\n" +
				"      \"url\": \"" + ep + "\"\n" +
				"    }\n" +
				"  }\n" +
				"}",
		},
		{
			ID:      "toml",
			Name:    "TOML",
			Hint:    "Codex CLI (~/.codex/config.toml)",
			Content: fmt.Sprintf("[mcp_servers.gotero]\nurl = %q", ep),
		},
		{
			ID:   "vscode",
			Name: "VS Code",
			Hint: ".vscode/mcp.json",
			Content: "{\n" +
				"  \"servers\": {\n" +
				"    \"gotero\": {\n" +
				"      \"type\": \"http\",\n" +
				"      \"url\": \"" + ep + "\"\n" +
				"    }\n" +
				"  }\n" +
				"}",
		},
		{
			ID:   "windsurf",
			Name: "Windsurf",
			Hint: "mcp_config.json",
			Content: "{\n" +
				"  \"mcpServers\": {\n" +
				"    \"gotero\": {\n" +
				"      \"serverUrl\": \"" + ep + "\"\n" +
				"    }\n" +
				"  }\n" +
				"}",
		},
	}
}

func inspectClient(sp clientSpec, path string) (bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return false, nil
	}
	switch sp.kind {
	case kindJSON:
		var root map[string]json.RawMessage
		if err := json.Unmarshal(b, &root); err != nil {
			return false, fmt.Errorf("配置文件不是有效 JSON")
		}
		raw, ok := root[sp.rootKey]
		if !ok || len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
			return false, nil
		}
		var servers map[string]json.RawMessage
		if err := json.Unmarshal(raw, &servers); err != nil {
			return false, fmt.Errorf("配置文件中的 %s 字段无效", sp.rootKey)
		}
		_, exists := servers[ServerName]
		return exists, nil
	case kindTOML:
		var root map[string]any
		if _, err := toml.Decode(string(b), &root); err != nil {
			return false, fmt.Errorf("配置文件不是有效 TOML")
		}
		servers, ok := root[sp.rootKey].(map[string]any)
		if !ok {
			return false, nil
		}
		_, exists := servers[ServerName]
		return exists, nil
	default:
		return false, nil
	}
}

func upsertJSON(path, rootKey, name string, entry map[string]any) error {
	root := map[string]json.RawMessage{}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(b)) > 0 {
			if err := json.Unmarshal(b, &root); err != nil {
				return fmt.Errorf("无法解析 %s：%w", filepath.Base(path), err)
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	servers := map[string]json.RawMessage{}
	if raw, ok := root[rootKey]; ok && len(bytes.TrimSpace(raw)) > 0 && string(bytes.TrimSpace(raw)) != "null" {
		if err := json.Unmarshal(raw, &servers); err != nil {
			return fmt.Errorf("无法解析 %s 中的 %s：%w", filepath.Base(path), rootKey, err)
		}
	}

	entryBytes, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	servers[name] = json.RawMessage(entryBytes)

	serversBytes, err := json.Marshal(servers)
	if err != nil {
		return err
	}
	root[rootKey] = json.RawMessage(serversBytes)

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	return writeFileAtomic(path, out, mode)
}

func removeJSON(path, rootKey, name string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	root := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &root); err != nil {
		return fmt.Errorf("无法解析 %s：%w", filepath.Base(path), err)
	}
	raw, ok := root[rootKey]
	if !ok || len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil
	}
	servers := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &servers); err != nil {
		return fmt.Errorf("无法解析 %s 中的 %s：%w", filepath.Base(path), rootKey, err)
	}
	if _, exists := servers[name]; !exists {
		return nil
	}
	delete(servers, name)
	serversBytes, err := json.Marshal(servers)
	if err != nil {
		return err
	}
	root[rootKey] = json.RawMessage(serversBytes)
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	return writeFileAtomic(path, out, info.Mode().Perm())
}

// upsertCodexTOML updates or appends [mcp_servers.<name>] while preserving all other TOML tables and comments.
func upsertCodexTOML(path, name, endpoint string) error {
	mode := os.FileMode(0o644)
	var raw string
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(b)) > 0 {
			var check map[string]any
			if _, err := toml.Decode(string(b), &check); err != nil {
				return fmt.Errorf("无法解析 %s：%w", filepath.Base(path), err)
			}
		}
		raw = string(b)
	} else if !os.IsNotExist(err) {
		return err
	}

	cleaned := stripTOMLSection(raw, "mcp_servers."+name)
	block := fmt.Sprintf("[mcp_servers.%s]\nurl = %q\n", name, endpoint)

	var out string
	trimmed := strings.TrimRight(cleaned, "\r\n")
	if trimmed == "" {
		out = block
	} else {
		out = trimmed + "\n\n" + block
	}
	return writeFileAtomic(path, []byte(out), mode)
}

func removeCodexTOML(path, name string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	var check map[string]any
	if _, err := toml.Decode(string(b), &check); err != nil {
		return fmt.Errorf("无法解析 %s：%w", filepath.Base(path), err)
	}
	cleaned := stripTOMLSection(string(b), "mcp_servers."+name)
	if cleaned == string(b) {
		return nil
	}
	return writeFileAtomic(path, []byte(cleaned), info.Mode().Perm())
}

// stripTOMLSection removes [section] and any [section.*] subtables while keeping every other line and comment intact.
func stripTOMLSection(src, section string) string {
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	skipping := false
	for _, line := range lines {
		if hdr, ok := parseTOMLTableHeader(line); ok {
			if hdr == section || strings.HasPrefix(hdr, section+".") {
				skipping = true
				continue
			}
			skipping = false
		}
		if skipping {
			continue
		}
		out = append(out, line)
	}
	res := strings.Join(out, "\n")
	// Collapse excessive blank lines left where the section was removed.
	for strings.Contains(res, "\n\n\n") {
		res = strings.ReplaceAll(res, "\n\n\n", "\n\n")
	}
	res = strings.TrimRight(res, "\n")
	if res != "" {
		res += "\n"
	}
	return res
}

func parseTOMLTableHeader(line string) (string, bool) {
	s := strings.TrimSpace(line)
	if !strings.HasPrefix(s, "[") {
		return "", false
	}
	if idx := strings.IndexByte(s, '#'); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if strings.HasPrefix(s, "[[") && strings.HasSuffix(s, "]]") {
		s = strings.TrimSpace(s[2 : len(s)-2])
	} else if strings.HasSuffix(s, "]") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	} else {
		return "", false
	}
	// Normalize spaces around dots and quotes around simple keys.
	parts := strings.Split(s, ".")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		p = strings.Trim(p, `"'`)
		parts[i] = p
	}
	return strings.Join(parts, "."), true
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".gotero-mcp-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	ok = true
	return nil
}
