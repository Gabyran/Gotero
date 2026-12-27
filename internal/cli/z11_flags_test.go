package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestZ11KebabCaseDebugAndRuntimeFlags(t *testing.T) {
	dir := t.TempDir()

	for _, args := range [][]string{
		{"-debug", "version"},
		{"--debug", "version"},
		{"-debug-text", "version"},
		{"--debug-text", "version"},
		{"-skip-bundled-files", "version"},
		{"--skip-bundled-files", "version"},
		{"--debug", "--debug-text", "--skip-bundled-files", "--json", "version"},
	} {
		handled, code, stdout, stderr := unifiedRun(t, dir, "", args...)
		if !handled || code != 0 {
			t.Fatalf("%v: handled=%v code=%d stderr=%q", args, handled, code, stderr)
		}
		if stderr != "" {
			t.Fatalf("%v: unexpected stderr %q", args, stderr)
		}
		if args[len(args)-2] == "--json" {
			var ver map[string]string
			if err := json.Unmarshal([]byte(stdout), &ver); err != nil || ver["version"] != Version {
				t.Fatalf("%v: invalid json stdout %q: %v", args, stdout, err)
			}
		} else if !strings.Contains(stdout, Version) {
			t.Fatalf("%v: stdout = %q", args, stdout)
		}
	}

	var stdout, stderr bytes.Buffer
	e := &env{
		DataDir: dir,
		DB:      filepath.Join(dir, "gotero.db"),
		Stdout:  &stdout,
		Stderr:  &stderr,
		Stdin:   strings.NewReader(""),
		Ctx:     context.Background(),
	}
	handled, code := run([]string{"--debug", "--debug-text", "--skip-bundled-files", "gui"}, e)
	if handled || code != 0 {
		t.Fatalf("kebab flags with gui: handled=%v code=%d stderr=%q", handled, code, stderr.String())
	}
	if !e.Debug || !e.DebugText || !e.SkipBundledFiles {
		t.Fatalf("flags not recorded on env: debug=%v debugText=%v skipBundled=%v", e.Debug, e.DebugText, e.SkipBundledFiles)
	}

	handled, code, _, guiStderr := unifiedRun(t, dir, "", "--debug")
	if handled || code != 0 || guiStderr != "" {
		t.Fatalf("bare --debug launch: handled=%v code=%d stderr=%q", handled, code, guiStderr)
	}
}

func TestZ11LegacyDebugFlagsEmitDeprecationWarning(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		oldFlag string
		newFlag string
	}{
		{"-ZoteroDebug", "--debug"},
		{"-ZoteroDebugText", "--debug-text"},
		{"-ZoteroSkipBundledFiles", "--skip-bundled-files"},
	}
	for _, tc := range cases {
		var stdout, stderr bytes.Buffer
		e := &env{
			DataDir: dir,
			DB:      filepath.Join(dir, "gotero.db"),
			Stdout:  &stdout,
			Stderr:  &stderr,
			Stdin:   strings.NewReader(""),
			Ctx:     context.Background(),
		}
		handled, code := run([]string{tc.oldFlag, "version"}, e)
		if !handled || code != 0 {
			t.Fatalf("%s: handled=%v code=%d stderr=%q", tc.oldFlag, handled, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), Version) {
			t.Fatalf("%s: stdout = %q", tc.oldFlag, stdout.String())
		}
		warn := stderr.String()
		if !strings.Contains(strings.ToLower(warn), "deprecated") || !strings.Contains(warn, tc.oldFlag) || !strings.Contains(warn, tc.newFlag) {
			t.Fatalf("%s: deprecation warning = %q, want mention of deprecated, %s, and %s", tc.oldFlag, warn, tc.oldFlag, tc.newFlag)
		}
	}
}
