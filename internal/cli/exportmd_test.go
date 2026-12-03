package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotero/internal/connector"
	"gotero/internal/reader"
	"gotero/internal/store"
)

func mdTStore(t *testing.T) (string, *store.Store) {
	t.Helper()
	db := filepath.Join(t.TempDir(), "gotero.db")
	st, err := store.Open(db)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	if _, err := st.SaveItems(context.Background(), 1, []connector.ItemData{
		{
			Key:      "PAPER001",
			ItemType: "journalArticle",
			Title:    "Attention Is All You Need",
			URL:      "https://example.org/paper",
			Creators: []connector.Creator{{CreatorType: "author", FirstName: "Ashish", LastName: "Vaswani"}},
			Tags:     []connector.Tag{{Tag: "nlp"}},
			Extra:    map[string]any{"date": "June 2017", "DOI": "10.1000/xyz"},
		},
		{
			Key:         "ATTACH01",
			ItemType:    "attachment",
			ParentItem:  "PAPER001",
			Title:       "Full Text PDF",
			ContentType: "application/pdf",
			LinkMode:    "imported_url",
		},
	}); err != nil {
		t.Fatalf("save items: %v", err)
	}
	return db, st
}

func mdTAnnotate(t *testing.T, st *store.Store) {
	t.Helper()
	for _, a := range []reader.Annotation{
		{Key: "ANN00001", Data: reader.AnnotationData{
			Key: "ANN00001", ItemType: "annotation", ParentItem: "ATTACH01", AnnotationType: "highlight",
			AnnotationText: "attention replaces recurrence", AnnotationColor: "#ffd400",
			AnnotationPageLabel: "1", AnnotationSortIndex: "00001|000010|00000",
		}},
		{Key: "ANN00002", Data: reader.AnnotationData{
			Key: "ANN00002", ItemType: "annotation", ParentItem: "ATTACH01", AnnotationType: "note",
			AnnotationComment: "个人笔记一条", AnnotationPageLabel: "2", AnnotationSortIndex: "00001|000020|00000",
		}},
	} {
		if err := st.SaveAnnotation(context.Background(), a); err != nil {
			t.Fatalf("save annotation: %v", err)
		}
	}
}

func mdTRun(t *testing.T, db string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	e := &env{DB: db, Stdout: &out, Stderr: &errOut, Ctx: context.Background()}
	_, code := run(append([]string{"export-md"}, args...), e)
	return code, out.String(), errOut.String()
}

func mdTFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read dir: %v", err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestExportMDWritesMarkdown(t *testing.T) {
	db, st := mdTStore(t)
	mdTAnnotate(t, st)
	dir := filepath.Join(t.TempDir(), "out")

	code, out, errOut := mdTRun(t, db, "PAPER001", "--dir", dir)
	if code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	printed := strings.TrimSpace(out)
	if printed == "" {
		t.Fatal("no path printed")
	}
	if filepath.Dir(printed) != dir {
		t.Fatalf("printed path = %q, dir = %q", printed, dir)
	}
	data, err := os.ReadFile(printed)
	if err != nil {
		t.Fatalf("read exported file: %v", err)
	}
	body := string(data)
	for _, want := range []string{
		"Attention Is All You Need",
		"attention replaces recurrence",
		"个人笔记一条",
		"year: \"2017\"",
		"doi: \"10.1000/xyz\"",
		"zotero-key: \"PAPER001\"",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}
}

func TestExportMDJSON(t *testing.T) {
	db, st := mdTStore(t)
	mdTAnnotate(t, st)
	dir := filepath.Join(t.TempDir(), "out")

	code, out, errOut := mdTRun(t, db, "PAPER001", "--dir", dir, "--json")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	var got struct {
		Path        string `json:"path"`
		Annotations int    `json:"annotations"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("json: %v (%s)", err, out)
	}
	if got.Annotations != 2 {
		t.Fatalf("annotations = %d", got.Annotations)
	}
	if _, err := os.Stat(got.Path); err != nil {
		t.Fatalf("stat path %q: %v", got.Path, err)
	}
}

func TestExportMDNoAnnotations(t *testing.T) {
	db, _ := mdTStore(t)
	dir := filepath.Join(t.TempDir(), "out")

	code, out, errOut := mdTRun(t, db, "PAPER001", "--dir", dir)
	if code != 0 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "没有批注") {
		t.Fatalf("stderr = %q", errOut)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("stdout = %q", out)
	}
	if files := mdTFiles(t, dir); len(files) != 0 {
		t.Fatalf("files = %v", files)
	}
}

func TestExportMDUnknownKey(t *testing.T) {
	db, st := mdTStore(t)
	mdTAnnotate(t, st)
	dir := filepath.Join(t.TempDir(), "out")

	code, _, errOut := mdTRun(t, db, "NOPE0001", "--dir", dir)
	if code != 1 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
}

func TestExportMDMissingDir(t *testing.T) {
	db, st := mdTStore(t)
	mdTAnnotate(t, st)

	code, _, errOut := mdTRun(t, db, "PAPER001")
	if code != 2 {
		t.Fatalf("code = %d, stderr = %s", code, errOut)
	}
	if !strings.Contains(errOut, "usage:") {
		t.Fatalf("stderr = %q", errOut)
	}
}
