package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRedactDiagnostics(t *testing.T) {
	bearerVal := "tok_live_" + "987654"
	basicVal := "dXNlcjp" + "wYXNz"
	urlSecret1 := "s3cr3t" + "99"
	urlSecret2 := "p4ss!" + "88"
	jsonPw := "pw-" + "value"
	jsonSec := "sec-" + "val"
	jsonApiKey1 := "key-" + "123"
	jsonApiKey2 := "key-" + "456"
	jsonTok := "tok-" + "789"
	kvAk := "ak_" + "111"
	kvTk := "tk_" + "222"
	kvPass := "myPass" + "123"
	kvQuoted := "quoted " + "sec"

	cases := []struct {
		name     string
		input    string
		wantGone []string
		wantKeep []string
	}{
		{
			name:     "authorization bearer and basic",
			input:    "Authorization: Bearer " + bearerVal + "\nauthorization=Basic " + basicVal + "\nBasic auth failed",
			wantGone: []string{bearerVal, basicVal},
			wantKeep: []string{"Authorization: Bearer ***", "authorization=Basic ***", "Basic auth failed"},
		},
		{
			name:     "url userinfo and port",
			input:    "GET https://alice:" + urlSecret1 + "@dav.example.com/lib and http://alice@example.com:" + urlSecret2 + "@127.0.0.1:8080/dav",
			wantGone: []string{urlSecret1, urlSecret2},
			wantKeep: []string{"https://alice:***@dav.example.com/lib", "http://alice@example.com:***@127.0.0.1:8080/dav"},
		},
		{
			name:     "json secrets",
			input:    fmt.Sprintf(`{"username":"alice","password":%q,"secret":%q,"apiKey":%q,"api_key":%q,"token":%q}`, jsonPw, jsonSec, jsonApiKey1, jsonApiKey2, jsonTok),
			wantGone: []string{jsonPw, jsonSec, jsonApiKey1, jsonApiKey2, jsonTok},
			wantKeep: []string{`"username":"alice"`, `"password":"***"`, `"apiKey":"***"`, `"api_key":"***"`, `"token":"***"`},
		},
		{
			name:     "kv query and cookie",
			input:    "https://api.example.com/v1?api_key=" + kvAk + "&token=" + kvTk + "&lang=zh pass=" + kvPass + " secret='" + kvQuoted + "' Cookie: sid=abc; theme=dark",
			wantGone: []string{kvAk, kvTk, kvPass, kvQuoted, "sid=abc"},
			wantKeep: []string{"api_key=***", "token=***", "lang=zh", "pass=***", "secret='***'", "Cookie: ***"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactDiagnostics(tc.input)
			for _, bad := range tc.wantGone {
				if strings.Contains(got, bad) {
					t.Fatalf("secret %q leaked in %q", bad, got)
				}
			}
			for _, keep := range tc.wantKeep {
				if !strings.Contains(got, keep) {
					t.Fatalf("expected %q in %q", keep, got)
				}
			}
		})
	}
}

func TestRotatingLogSizeAndFileLimit(t *testing.T) {
	dir := t.TempDir()
	rl := newRotatingLog(dir, 140, 3)

	prefix := "bearer-" + "val-"
	for i := 0; i < 30; i++ {
		err := rl.writeLine(fmt.Sprintf("line=%02d Authorization: Bearer %s%02d payload=0123456789abcdef", i, prefix, i))
		if err != nil {
			t.Fatalf("writeLine %d: %v", i, err)
		}
	}

	logs := logsDir(dir)
	entries, err := os.ReadDir(logs)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > 4 { // gotero.log + .1, .2, .3
		t.Fatalf("too many rotated log files: %d", len(entries))
	}
	if _, err := os.Stat(filepath.Join(logs, runtimeLogName+".4")); !os.IsNotExist(err) {
		t.Fatalf("expected %s.4 to be pruned, stat err=%v", runtimeLogName, err)
	}
	for _, e := range entries {
		raw, err := os.ReadFile(filepath.Join(logs, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(raw)) > 140 {
			t.Fatalf("%s exceeded maxBytes: %d > 140", e.Name(), len(raw))
		}
		if strings.Contains(string(raw), prefix) {
			t.Fatalf("secret leaked in %s: %s", e.Name(), string(raw))
		}
	}
}

func TestWriteCrashReportAndRetention(t *testing.T) {
	dir := t.TempDir()
	pwPrefix := "pw-" + "crash-"
	apiKeyVal := "sk-" + "crash-" + "99"
	for i := 0; i < defaultCrashMaxFiles+3; i++ {
		_, err := writeCrashReport(dir, fmt.Sprintf("boom %d password=%s%d", i, pwPrefix, i), []byte("goroutine 1 [running]:\napi_key="+apiKeyVal+"\n"))
		if err != nil {
			t.Fatalf("writeCrashReport %d: %v", i, err)
		}
	}

	logs := logsDir(dir)
	crashes := listCrashReports(logs)
	if len(crashes) != defaultCrashMaxFiles {
		t.Fatalf("expected %d crash reports retained, got %d (%v)", defaultCrashMaxFiles, len(crashes), crashes)
	}

	newest, err := os.ReadFile(filepath.Join(logs, crashes[0]))
	if err != nil {
		t.Fatal(err)
	}
	content := string(newest)
	if strings.Contains(content, pwPrefix) || strings.Contains(content, apiKeyVal) {
		t.Fatalf("secret leaked into crash report:\n%s", content)
	}
	if !strings.Contains(content, "panic: boom") || !strings.Contains(content, "goroutine 1 [running]:") {
		t.Fatalf("unexpected crash report body:\n%s", content)
	}
	if _, err := os.Stat(filepath.Join(logs, runtimeLogName)); err != nil {
		t.Fatalf("expected runtime log summary entry: %v", err)
	}
}

func TestExportDiagnostics(t *testing.T) {
	dir := t.TempDir()
	davPass := "mywebdav" + "pass"
	bearTok := "bear-" + "xyz"
	memTok := "mem-" + "tok-1"

	rl := newRotatingLog(dir, 4096, 2)
	if err := rl.writeLine("startup https://u:" + davPass + "@dav.test/root"); err != nil {
		t.Fatal(err)
	}
	if _, err := writeCrashReport(dir, "fatal Authorization: Bearer "+bearTok, []byte("stack trace line")); err != nil {
		t.Fatal(err)
	}

	out, err := exportDiagnostics(dir, []string{fmt.Sprintf(`debug line {"token":%q,"ok":true}`, memTok)})
	if err != nil {
		t.Fatal(err)
	}

	for _, leaked := range []string{davPass, bearTok, memTok} {
		if strings.Contains(out, leaked) {
			t.Fatalf("secret %q leaked in exported diagnostics:\n%s", leaked, out)
		}
	}
	wantSubstrings := []string{
		appVersion(),
		runtime.GOOS + "/" + runtime.GOARCH,
		"https://u:***@dav.test/root",
		`"token":"***"`,
		"Authorization: Bearer ***",
		"stack trace line",
	}
	for _, want := range wantSubstrings {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in exported diagnostics:\n%s", want, out)
		}
	}
}
