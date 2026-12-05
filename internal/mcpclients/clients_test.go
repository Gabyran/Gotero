package mcpclients

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func testEnv(t *testing.T) Env {
	t.Helper()
	home := t.TempDir()
	return Env{
		Home:         home,
		OS:           "darwin",
		Endpoint:     "http://127.0.0.1:23119/mcp",
		StdioCommand: "/Applications/Gotero.app/Contents/MacOS/gotero",
		StdioArgs:    []string{"mcp"},
	}
}

func TestScanDetectsInstalledOnly(t *testing.T) {
	env := testEnv(t)
	if got := Scan(env); len(got) != 0 {
		t.Fatalf("empty home detected %+v", got)
	}

	// Create Claude Code dir + Codex config + Claude Desktop dir.
	if err := os.MkdirAll(filepath.Join(env.Home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(env.Home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(env.Home, "Library", "Application Support", "Claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := Scan(env)
	if len(got) != 3 {
		t.Fatalf("Scan = %d (%+v), want 3", len(got), got)
	}
	if got[0].ID != "claude" || got[1].ID != "codex" || got[2].ID != "claude-desktop" {
		t.Fatalf("unexpected order: %+v", got)
	}
	if got[2].Transport != TransportStdio {
		t.Fatalf("claude-desktop transport = %q, want stdio", got[2].Transport)
	}
	for _, c := range got {
		if c.Connected {
			t.Fatalf("%s unexpectedly connected", c.ID)
		}
		if !strings.HasPrefix(c.DisplayPath, "~/") {
			t.Fatalf("%s displayPath = %q", c.ID, c.DisplayPath)
		}
	}
}

func TestJSONConnectDisconnectPreservesSiblings(t *testing.T) {
	env := testEnv(t)
	claudePath := filepath.Join(env.Home, ".claude.json")
	initial := `{
  "theme": "light",
  "mcpServers": {
    "github": {
      "type": "http",
      "url": "https://api.github.com/mcp"
    }
  }
}
`
	if err := os.WriteFile(claudePath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := Connect(env, "claude"); err != nil {
		t.Fatalf("Connect claude: %v", err)
	}

	clients := Scan(env)
	if len(clients) != 1 || !clients[0].Connected {
		t.Fatalf("after Connect: %+v", clients)
	}

	raw, err := os.ReadFile(claudePath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	if parsed["theme"] != "light" {
		t.Fatalf("lost sibling key theme: %+v", parsed)
	}
	servers := parsed["mcpServers"].(map[string]any)
	if _, ok := servers["github"]; !ok {
		t.Fatalf("lost sibling server github: %+v", servers)
	}
	gotero := servers["gotero"].(map[string]any)
	if gotero["type"] != "http" || gotero["url"] != env.Endpoint {
		t.Fatalf("gotero entry = %+v", gotero)
	}

	if err := Disconnect(env, "claude"); err != nil {
		t.Fatalf("Disconnect claude: %v", err)
	}
	clients = Scan(env)
	if len(clients) != 1 || clients[0].Connected {
		t.Fatalf("after Disconnect: %+v", clients)
	}
	raw, _ = os.ReadFile(claudePath)
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	servers = parsed["mcpServers"].(map[string]any)
	if _, ok := servers["github"]; !ok {
		t.Fatalf("Disconnect dropped sibling github: %+v", servers)
	}
	if _, ok := servers["gotero"]; ok {
		t.Fatalf("Disconnect left gotero behind: %+v", servers)
	}
}

func TestOpenCodeAndClaudeDesktopFormats(t *testing.T) {
	env := testEnv(t)
	if err := os.MkdirAll(filepath.Join(env.Home, ".config", "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(env.Home, "Library", "Application Support", "Claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Connect(env, "opencode"); err != nil {
		t.Fatal(err)
	}
	if err := Connect(env, "claude-desktop"); err != nil {
		t.Fatal(err)
	}

	ocRaw, err := os.ReadFile(filepath.Join(env.Home, ".config", "opencode", "opencode.json"))
	if err != nil {
		t.Fatal(err)
	}
	var oc map[string]any
	if err := json.Unmarshal(ocRaw, &oc); err != nil {
		t.Fatal(err)
	}
	ocGotero := oc["mcp"].(map[string]any)["gotero"].(map[string]any)
	if ocGotero["type"] != "remote" || ocGotero["url"] != env.Endpoint || ocGotero["enabled"] != true {
		t.Fatalf("opencode entry = %+v", ocGotero)
	}

	cdRaw, err := os.ReadFile(filepath.Join(env.Home, "Library", "Application Support", "Claude", "claude_desktop_config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cd map[string]any
	if err := json.Unmarshal(cdRaw, &cd); err != nil {
		t.Fatal(err)
	}
	cdGotero := cd["mcpServers"].(map[string]any)["gotero"].(map[string]any)
	if cdGotero["command"] != env.StdioCommand {
		t.Fatalf("claude desktop command = %+v", cdGotero)
	}
}

func TestCodexTOMLSurgicalPreservesCommentsAndOtherServers(t *testing.T) {
	env := testEnv(t)
	codexDir := filepath.Join(env.Home, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexPath := filepath.Join(codexDir, "config.toml")
	initial := `# User Codex settings
model = "gpt-5.4"

[mcp_servers.context7]
url = "https://mcp.context7.com/mcp"
`
	if err := os.WriteFile(codexPath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Connect(env, "codex"); err != nil {
		t.Fatalf("Connect codex: %v", err)
	}

	raw, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "# User Codex settings") || !strings.Contains(text, `model = "gpt-5.4"`) {
		t.Fatalf("Connect clobbered comments/settings:\n%s", text)
	}
	if !strings.Contains(text, "[mcp_servers.context7]") {
		t.Fatalf("Connect clobbered context7:\n%s", text)
	}
	var parsed map[string]any
	if _, err := toml.Decode(text, &parsed); err != nil {
		t.Fatalf("invalid TOML: %v\n%s", err, text)
	}
	ms := parsed["mcp_servers"].(map[string]any)
	g := ms["gotero"].(map[string]any)
	if g["url"] != env.Endpoint {
		t.Fatalf("codex gotero url = %v", g["url"])
	}

	// Re-connect should not duplicate the section.
	if err := Connect(env, "codex"); err != nil {
		t.Fatal(err)
	}
	raw2, _ := os.ReadFile(codexPath)
	if strings.Count(string(raw2), "[mcp_servers.gotero]") != 1 {
		t.Fatalf("duplicate section:\n%s", raw2)
	}

	if err := Disconnect(env, "codex"); err != nil {
		t.Fatalf("Disconnect codex: %v", err)
	}
	raw3, _ := os.ReadFile(codexPath)
	if strings.Contains(string(raw3), "mcp_servers.gotero") {
		t.Fatalf("Disconnect left gotero:\n%s", raw3)
	}
	if !strings.Contains(string(raw3), "# User Codex settings") || !strings.Contains(string(raw3), "[mcp_servers.context7]") {
		t.Fatalf("Disconnect damaged other content:\n%s", raw3)
	}
}

func TestCorruptConfigIsNotOverwritten(t *testing.T) {
	env := testEnv(t)
	cursorDir := filepath.Join(env.Home, ".cursor")
	if err := os.MkdirAll(cursorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cursorPath := filepath.Join(cursorDir, "mcp.json")
	if err := os.WriteFile(cursorPath, []byte("{broken json"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := Scan(env)
	if len(got) != 1 || got[0].ReadErr == "" {
		t.Fatalf("expected ReadErr for corrupt json, got %+v", got)
	}
	if err := Connect(env, "cursor"); err == nil {
		t.Fatal("Connect overwrote corrupt json")
	}
	b, _ := os.ReadFile(cursorPath)
	if string(b) != "{broken json" {
		t.Fatalf("corrupt file modified: %q", b)
	}
}

func TestConnectAllAndSnippets(t *testing.T) {
	env := testEnv(t)
	_ = os.MkdirAll(filepath.Join(env.Home, ".claude"), 0o755)
	_ = os.MkdirAll(filepath.Join(env.Home, ".cursor"), 0o755)

	names, err := ConnectAll(env)
	if err != nil {
		t.Fatalf("ConnectAll: %v", err)
	}
	if len(names) != 2 {
		t.Fatalf("ConnectAll connected %v, want 2", names)
	}
	for _, cl := range Scan(env) {
		if !cl.Connected {
			t.Fatalf("%s not connected after ConnectAll", cl.ID)
		}
	}

	snips := Snippets(env)
	if len(snips) < 4 {
		t.Fatalf("Snippets = %d", len(snips))
	}
	for _, s := range snips {
		if !strings.Contains(s.Content, env.Endpoint) {
			t.Fatalf("snippet %s missing endpoint: %q", s.ID, s.Content)
		}
		if s.ID != "toml" {
			var m map[string]any
			if err := json.Unmarshal([]byte(s.Content), &m); err != nil {
				t.Fatalf("snippet %s invalid JSON: %v\n%s", s.ID, err, s.Content)
			}
		} else {
			var m map[string]any
			if _, err := toml.Decode(s.Content, &m); err != nil {
				t.Fatalf("snippet %s invalid TOML: %v\n%s", s.ID, err, s.Content)
			}
		}
	}
}
