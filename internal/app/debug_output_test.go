//go:build mygo_v0_pending

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func debugTestApp(t *testing.T, limit int) (*App, *bytes.Buffer) {
	t.Helper()
	a := &App{dir: t.TempDir()}
	buf := &bytes.Buffer{}
	a.dbg.limit = limit
	a.dbg.out = buf
	a.helpMenuItems()
	return a, buf
}

func TestAppVersionMatchesManifest(t *testing.T) {
	data, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Version == "" {
		t.Fatal("mygo.json has no version")
	}
	if appVersionFallback != cfg.Version {
		t.Fatalf("fallback version %q, mygo.json says %q", appVersionFallback, cfg.Version)
	}
	if v := appVersion(); v == "" {
		t.Fatal("appVersion returned nothing")
	}
}

func TestDebugOutputRedactsAndPersistsToLog(t *testing.T) {
	a, buf := debugTestApp(t, 50)
	disabledKey := "disabled-" + "val-123"
	liveBearer := "live-" + "bearer-999"
	urlPass := "pw" + "999"

	// Disabled debug UI still persists redacted runtime logs to gotero.log.
	if a.dbg.record(3, "startup api_key="+disabledKey) {
		t.Fatal("expected record to return false when debug output is disabled")
	}
	a.dbg.setEnabled(true)
	if !a.dbg.record(3, "Authorization: Bearer "+liveBearer+" url=https://alice:"+urlPass+"@example.com/dav") {
		t.Fatal("expected record to return true when debug output is enabled")
	}

	for _, leaked := range []string{disabledKey, liveBearer, urlPass} {
		if strings.Contains(a.dbg.text(), leaked) || strings.Contains(buf.String(), leaked) {
			t.Fatalf("secret %q leaked into memory/stream output", leaked)
		}
	}

	raw, err := os.ReadFile(filepath.Join(logsDir(a.dir), runtimeLogName))
	if err != nil {
		t.Fatal(err)
	}
	disk := string(raw)
	if !strings.Contains(disk, "api_key=***") || !strings.Contains(disk, "Authorization: Bearer ***") || !strings.Contains(disk, "https://alice:***@example.com/dav") {
		t.Fatalf("unexpected persisted log content:\n%s", disk)
	}
	for _, leaked := range []string{disabledKey, liveBearer, urlPass} {
		if strings.Contains(disk, leaked) {
			t.Fatalf("secret %q leaked on disk:\n%s", leaked, disk)
		}
	}
}

func TestDebugOutputViewExportButton(t *testing.T) {
	a, _ := debugTestApp(t, 50)
	uiSecret := "ui-secret-" + "pw"
	crashTok := "crash-" + "tok-1"

	a.dbg.setEnabled(true)
	a.dbg.record(3, fmt.Sprintf(`request {"password":%q}`, uiSecret))
	if _, err := writeCrashReport(a.dir, "panic token="+crashTok, []byte("trace")); err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(t.TempDir(), "diag.txt")
	var gotOpts mygo.SaveDialogOptions
	a.imp.saveDlg = func(o mygo.SaveDialogOptions) (string, error) {
		gotOpts = o
		return outPath, nil
	}

	tt := ui.NewTester(a.debugOutputView, 760, 520)
	tt.Frame()
	if err := tt.Click("导出脱敏诊断日志…"); err != nil {
		t.Fatalf("click export: %v", err)
	}
	tt.Frame()

	if gotOpts.Title == "" || gotOpts.DefaultPath == "" {
		t.Fatalf("unexpected SaveDialogOptions: %+v", gotOpts)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	exported := string(raw)
	if strings.Contains(exported, uiSecret) || strings.Contains(exported, crashTok) {
		t.Fatalf("secret leaked in exported file:\n%s", exported)
	}
	if !strings.Contains(exported, `"password":"***"`) || !strings.Contains(exported, "token=***") {
		t.Fatalf("expected redacted entries in exported file:\n%s", exported)
	}

	if err := tt.Click("清空"); err != nil {
		t.Fatalf("click clear: %v", err)
	}
	if a.dbg.count() != 0 {
		t.Fatalf("expected debug output cleared, got %d lines", a.dbg.count())
	}
}
