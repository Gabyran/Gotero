package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/store"
)

func bibcliTRun(t *testing.T, db, cmd string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	e := &env{DB: db, Stdout: &out, Stderr: &errOut, Ctx: context.Background()}
	_, code := run(append([]string{cmd}, args...), e)
	return code, out.String(), errOut.String()
}

func bibcliTSetCiteKey(t *testing.T, st *store.Store, itemKey, citeKey string) {
	t.Helper()
	id, err := st.ItemIDByKey(1, itemKey)
	if err != nil {
		t.Fatalf("item id: %v", err)
	}
	if id == 0 {
		t.Fatalf("item %s not found", itemKey)
	}
	if err := st.SetField(id, "citationKey", citeKey); err != nil {
		t.Fatalf("set citationKey: %v", err)
	}
}

func TestExportBibMissingOut(t *testing.T) {
	db, _ := mdTStore(t)
	code, _, errOut := bibcliTRun(t, db, "export-bib")
	if code != 2 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "usage:") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestExportBibBadFormat(t *testing.T) {
	db, _ := mdTStore(t)
	out := filepath.Join(t.TempDir(), "refs.bib")
	code, _, errOut := bibcliTRun(t, db, "export-bib", "--out", out, "--format", "ris")
	if code != 2 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "usage:") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestExportBibJSON(t *testing.T) {
	db, _ := mdTStore(t)
	out := filepath.Join(t.TempDir(), "refs.bib")
	code, stdout, errOut := bibcliTRun(t, db, "export-bib", "--out", out, "--json")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("json: %v (%s)", err, stdout)
	}
	for _, field := range []string{"path", "count", "changed"} {
		if _, ok := got[field]; !ok {
			t.Fatalf("missing %q in %s", field, stdout)
		}
	}
	if got["path"] != out {
		t.Fatalf("path = %v, want %s", got["path"], out)
	}
}

func TestExportBibUnknownCollection(t *testing.T) {
	db, _ := mdTStore(t)
	out := filepath.Join(t.TempDir(), "refs.bib")
	code, _, errOut := bibcliTRun(t, db, "export-bib", "--out", out, "--collection", "不存在")
	if code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "找不到分类") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestExportBibDuplicateCollection(t *testing.T) {
	db, st := mdTStore(t)
	if _, err := st.CreateCollection("Poetry", 0); err != nil {
		t.Fatalf("create collection: %v", err)
	}
	if _, err := st.CreateCollection("poetry", 0); err != nil {
		t.Fatalf("create collection: %v", err)
	}
	out := filepath.Join(t.TempDir(), "refs.bib")
	code, _, errOut := bibcliTRun(t, db, "export-bib", "--out", out, "--collection", "POETRY")
	if code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "改名") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestCiteKeyJSON(t *testing.T) {
	db, st := mdTStore(t)
	bibcliTSetCiteKey(t, st, "PAPER001", "vaswani2017")
	code, stdout, errOut := bibcliTRun(t, db, "citekey", "PAPER001", "--json")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	var got citeKeyResult
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("json: %v (%s)", err, stdout)
	}
	if got.Key != "PAPER001" || got.CitationKey != "vaswani2017" {
		t.Fatalf("result = %+v", got)
	}
}

func TestCiteKeyText(t *testing.T) {
	db, st := mdTStore(t)
	bibcliTSetCiteKey(t, st, "PAPER001", "vaswani2017")
	code, stdout, errOut := bibcliTRun(t, db, "citekey", "PAPER001")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if strings.TrimSpace(stdout) != "vaswani2017" {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestCiteKeyUnknownItem(t *testing.T) {
	db, _ := mdTStore(t)
	code, _, errOut := bibcliTRun(t, db, "citekey", "NOPE0001")
	if code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "找不到条目") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestCiteKeyMissingArg(t *testing.T) {
	db, _ := mdTStore(t)
	code, _, errOut := bibcliTRun(t, db, "citekey")
	if code != 2 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "usage:") {
		t.Fatalf("stderr = %q", errOut)
	}
}
