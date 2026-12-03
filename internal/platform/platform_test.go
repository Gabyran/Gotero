package platform

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"darwin", Darwin},
		{"windows", Windows},
		{"linux", Linux},
		{"freebsd", Linux},
		{"", Linux},
	} {
		if got := Normalize(c.in); got != c.want {
			t.Errorf("Normalize(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestShortcut(t *testing.T) {
	cases := []struct {
		goos string
		mods Mod
		key  string
		want string
	}{
		{"darwin", ModCmd, "O", "⌘O"},
		{"darwin", ModCmd | ModShift, "A", "⌘⇧A"},
		{"darwin", ModCmd | ModAlt, "F", "⌘⌥F"},
		{"windows", ModCmd, "O", "Ctrl+O"},
		{"windows", ModCmd | ModShift, "A", "Ctrl+Shift+A"},
		{"windows", ModShift, "Tab", "Shift+Tab"},
		{"linux", ModCmd | ModAlt, "F", "Ctrl+Alt+F"},
		{"windows", 0, "F5", "F5"},
		{"windows", ModCmd | ModShift, "", "Ctrl+Shift"},
		{"darwin", ModCmd | ModShift, "", "⌘⇧"},
	}
	for _, c := range cases {
		if got := Shortcut(c.goos, c.mods, c.key); got != c.want {
			t.Errorf("Shortcut(%q, %b, %q) = %q, want %q", c.goos, c.mods, c.key, got, c.want)
		}
	}
}

func TestTerms(t *testing.T) {
	cases := []struct {
		fn                     func(string) string
		darwin, windows, linux string
	}{
		{RevealLabel, "在访达中显示", "在资源管理器中显示", "在文件管理器中显示"},
		{FileManager, "访达", "资源管理器", "文件管理器"},
	}
	for _, c := range cases {
		if got := c.fn(Darwin); got != c.darwin {
			t.Errorf("darwin: %q, want %q", got, c.darwin)
		}
		if got := c.fn(Windows); got != c.windows {
			t.Errorf("windows: %q, want %q", got, c.windows)
		}
		if got := c.fn(Linux); got != c.linux {
			t.Errorf("linux: %q, want %q", got, c.linux)
		}
	}
}

func TestFontStack(t *testing.T) {
	if got := FontStack(Darwin, FontSans); !strings.Contains(got, "PingFang SC") || !strings.Contains(got, "sans-serif") {
		t.Errorf("darwin sans: %q", got)
	}
	if got := FontStack(Windows, FontSans); !strings.Contains(got, "Microsoft YaHei UI") || !strings.Contains(got, "Segoe UI") {
		t.Errorf("windows sans: %q", got)
	}
	if got := FontStack(Windows, FontMono); !strings.Contains(got, "Consolas") {
		t.Errorf("windows mono: %q", got)
	}
	if got := FontStack(Windows, FontSerif); !strings.Contains(got, "Georgia") || !strings.Contains(got, "SimSun") {
		t.Errorf("windows serif: %q", got)
	}
	if got := FontStack(Linux, FontSerif); !strings.Contains(got, "Noto Serif CJK") {
		t.Errorf("linux serif: %q", got)
	}
	if got := FontFamily(Darwin, FontMono); got != "Menlo" {
		t.Errorf("darwin mono family: %q", got)
	}
	if got := FontFamily(Windows, FontSans); got != "Microsoft YaHei UI" {
		t.Errorf("windows sans family: %q", got)
	}
}

func TestConfigDir(t *testing.T) {
	home := filepath.Join("/home", "gabi")
	appData := filepath.Join("/users", "gabi", "AppData", "Roaming")
	if got, want := ConfigDir(Darwin, home, ""), filepath.Join(home, ".config", "gotero"); got != want {
		t.Errorf("darwin: %q, want %q", got, want)
	}
	if got, want := ConfigDir(Linux, home, ""), filepath.Join(home, ".config", "gotero"); got != want {
		t.Errorf("linux: %q, want %q", got, want)
	}
	if got, want := ConfigDir(Windows, home, appData), filepath.Join(appData, "Gotero"); got != want {
		t.Errorf("windows: %q, want %q", got, want)
	}
	if got, want := ConfigDir(Windows, home, ""), filepath.Join(home, "AppData", "Roaming", "Gotero"); got != want {
		t.Errorf("windows without APPDATA: %q, want %q", got, want)
	}
}

func TestDataDir(t *testing.T) {
	home := filepath.Join("/home", "gabi")
	local := filepath.Join("/users", "gabi", "AppData", "Local")
	if got, want := DataDir(Darwin, home, ""), filepath.Join(home, "Gotero"); got != want {
		t.Errorf("darwin: %q, want %q", got, want)
	}
	if got, want := DataDir(Windows, home, local), filepath.Join(local, "Gotero"); got != want {
		t.Errorf("windows: %q, want %q", got, want)
	}
	if got, want := DataDir(Windows, home, ""), filepath.Join(home, "AppData", "Local", "Gotero"); got != want {
		t.Errorf("windows without LOCALAPPDATA: %q, want %q", got, want)
	}
}

func TestWithin(t *testing.T) {
	if !Within(filepath.Join("a", "b", "c"), filepath.Join("a", "b")) {
		t.Error("nested path is not within its parent")
	}
	if Within("/a/b", "/a/b") {
		t.Error("a directory is within itself")
	}
	if Within("/a/bc", "/a/b") {
		t.Error("a sibling with a shared prefix is within")
	}
}
