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

func readTStore(t *testing.T) (string, string) {
	t.Helper()
	db := filepath.Join(t.TempDir(), "gotero.db")
	st, err := store.Open(db)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()

	if _, err := st.CreateCollectionIn(1, "Machine Learning", 0); err != nil {
		t.Fatalf("create collection: %v", err)
	}
	collections, err := st.Collections(ctx, 1)
	if err != nil {
		t.Fatalf("collections: %v", err)
	}
	collKey := ""
	for _, c := range collections {
		if c.Name == "Machine Learning" {
			collKey = c.Key
		}
	}
	if collKey == "" {
		t.Fatal("collection key not found")
	}

	paper := connector.ItemData{
		Key:         "PAPER001",
		ItemType:    "journalArticle",
		Title:       "Attention Is All You Need",
		Creators:    []connector.Creator{{CreatorType: "author", FirstName: "Ashish", LastName: "Vaswani"}},
		Tags:        []connector.Tag{{Tag: "attention"}},
		Collections: []string{collKey},
	}
	paper.SetField("date", "2017-06-12")
	paper.SetField("abstractNote", "The dominant sequence transduction models are based on complex recurrent networks.")
	attachment := connector.ItemData{
		Key:         "ATTACH01",
		ItemType:    "attachment",
		ParentItem:  "PAPER001",
		Title:       "Full Text PDF",
		ContentType: "application/pdf",
		LinkMode:    "imported_url",
	}
	if _, err := st.SaveItems(ctx, 1, []connector.ItemData{paper, attachment}); err != nil {
		t.Fatalf("save items: %v", err)
	}
	attachmentID, err := st.ItemIDByKey(1, "ATTACH01")
	if err != nil || attachmentID == 0 {
		t.Fatalf("attachment id = %d, err = %v", attachmentID, err)
	}
	if err := st.SetItemFullText(attachmentID, "abcdefghij"); err != nil {
		t.Fatalf("set fulltext: %v", err)
	}
	annotation := reader.Annotation{
		Key: "ANNOT01",
		Data: reader.AnnotationData{
			ItemType:            "annotation",
			ParentItem:          "ATTACH01",
			AnnotationType:      "highlight",
			AnnotationText:      "multi-head\nattention",
			AnnotationComment:   "key idea",
			AnnotationColor:     "#ffd400",
			AnnotationPageLabel: "3",
		},
	}
	if err := st.SaveAnnotation(ctx, annotation); err != nil {
		t.Fatalf("save annotation: %v", err)
	}
	return db, collKey
}

func readTRun(t *testing.T, db string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	handled, code := run(args, &env{DB: db, Stdout: &stdout, Stderr: &stderr, Ctx: context.Background()})
	if !handled {
		t.Fatalf("command %v not handled", args)
	}
	return code, stdout.String(), stderr.String()
}

func TestReadSearchText(t *testing.T) {
	db, _ := readTStore(t)
	code, out, errOut := readTRun(t, db, "search", "attention")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	line := "PAPER001\t2017-06-12\tVaswani, Ashish\tAttention Is All You Need\n"
	if out != line {
		t.Fatalf("output = %q, want %q", out, line)
	}
	code, out, errOut = readTRun(t, db, "search", "attention", "--limit", "1")
	if code != 0 || out != line {
		t.Fatalf("limit run: code = %d, output = %q, stderr = %q", code, out, errOut)
	}
}

func TestReadSearchJSON(t *testing.T) {
	db, _ := readTStore(t)
	code, out, errOut := readTRun(t, db, "search", "attention", "--json")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	var items []struct {
		Key      string   `json:"key"`
		ItemType string   `json:"itemType"`
		Title    string   `json:"title"`
		Creators []string `json:"creators"`
		Date     string   `json:"date"`
	}
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("decode json: %v, output = %q", err, out)
	}
	if len(items) != 1 || items[0].Key != "PAPER001" || items[0].Title != "Attention Is All You Need" {
		t.Fatalf("items = %+v", items)
	}
	if len(items[0].Creators) != 1 || items[0].Creators[0] != "Vaswani, Ashish" {
		t.Fatalf("creators = %+v", items[0].Creators)
	}
}

func TestReadSearchJSONEmpty(t *testing.T) {
	db, _ := readTStore(t)
	code, out, errOut := readTRun(t, db, "search", "zzzznothing", "--json")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if strings.TrimSpace(out) != "[]" {
		t.Fatalf("output = %q", out)
	}
}

func TestReadShowText(t *testing.T) {
	db, collKey := readTStore(t)
	code, out, errOut := readTRun(t, db, "show", "PAPER001")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	want := strings.Join([]string{
		"Attention Is All You Need",
		"key: PAPER001",
		"type: journalArticle",
		"date: 2017-06-12",
		"creators: Vaswani, Ashish",
		"tags: attention",
		"collections: " + collKey,
		"ATTACH01\tapplication/pdf\tFull Text PDF",
		"",
		"The dominant sequence transduction models are based on complex recurrent networks.",
		"",
	}, "\n")
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestReadShowJSON(t *testing.T) {
	db, _ := readTStore(t)
	code, out, errOut := readTRun(t, db, "show", "PAPER001", "--json")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	var item struct {
		Key         string `json:"key"`
		ItemType    string `json:"itemType"`
		Title       string `json:"title"`
		Date        string `json:"date"`
		Abstract    string `json:"abstract"`
		Tags        []string
		Collections []string
		Attachments []struct {
			Key         string `json:"key"`
			Title       string `json:"title"`
			ContentType string `json:"contentType"`
		} `json:"attachments"`
	}
	if err := json.Unmarshal([]byte(out), &item); err != nil {
		t.Fatalf("decode json: %v, output = %q", err, out)
	}
	if item.Key != "PAPER001" || item.Tags[0] != "attention" || len(item.Attachments) != 1 {
		t.Fatalf("item = %+v", item)
	}
	if item.Attachments[0].Key != "ATTACH01" || item.Attachments[0].ContentType != "application/pdf" {
		t.Fatalf("attachments = %+v", item.Attachments)
	}
	if !strings.Contains(item.Abstract, "recurrent networks") {
		t.Fatalf("abstract = %q", item.Abstract)
	}
}

func TestReadShowMissingKeyFails(t *testing.T) {
	db, _ := readTStore(t)
	code, out, errOut := readTRun(t, db, "show", "NOPE0000")
	if code != 1 {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errOut)
	}
	if !strings.Contains(errOut, "gotero:") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestReadTextText(t *testing.T) {
	db, _ := readTStore(t)
	code, out, errOut := readTRun(t, db, "text", "PAPER001", "--offset", "2", "--length", "3")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if out != "cde\n" {
		t.Fatalf("output = %q", out)
	}
}

func TestReadTextJSON(t *testing.T) {
	db, _ := readTStore(t)
	code, out, errOut := readTRun(t, db, "text", "PAPER001", "--offset", "2", "--length", "3", "--json")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	var got struct {
		Text  string `json:"text"`
		Total int    `json:"total"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode json: %v, output = %q", err, out)
	}
	if got.Text != "cde" || got.Total != 10 {
		t.Fatalf("got = %+v", got)
	}
}

func TestReadAnnotationsText(t *testing.T) {
	db, _ := readTStore(t)
	code, out, errOut := readTRun(t, db, "annotations", "PAPER001")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	want := "3\thighlight\tmulti-head attention\tkey idea\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
}

func TestReadAnnotationsJSON(t *testing.T) {
	db, _ := readTStore(t)
	code, out, errOut := readTRun(t, db, "annotations", "PAPER001", "--json")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	var list []struct {
		Type      string `json:"type"`
		Text      string `json:"text"`
		Comment   string `json:"comment"`
		PageLabel string `json:"pageLabel"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("decode json: %v, output = %q", err, out)
	}
	if len(list) != 1 || list[0].PageLabel != "3" || list[0].Type != "highlight" || list[0].Text != "multi-head\nattention" {
		t.Fatalf("list = %+v", list)
	}
}

func TestReadCollectionsText(t *testing.T) {
	db, collKey := readTStore(t)
	code, out, errOut := readTRun(t, db, "collections")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	want := collKey + "\t1\tMachine Learning\n"
	if out != want {
		t.Fatalf("output = %q, want %q", out, want)
	}
	code, out, errOut = readTRun(t, db, "collections", collKey)
	if code != 0 {
		t.Fatalf("items: code = %d, stderr = %q", code, errOut)
	}
	if out != "PAPER001\t2017-06-12\tVaswani, Ashish\tAttention Is All You Need\n" {
		t.Fatalf("items output = %q", out)
	}
}

func TestReadCollectionsJSON(t *testing.T) {
	db, collKey := readTStore(t)
	code, out, errOut := readTRun(t, db, "collections", "--json")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	var list []struct {
		Key       string `json:"key"`
		Name      string `json:"name"`
		ItemCount int    `json:"itemCount"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("decode json: %v, output = %q", err, out)
	}
	if len(list) != 1 || list[0].Key != collKey || list[0].Name != "Machine Learning" || list[0].ItemCount != 1 {
		t.Fatalf("list = %+v", list)
	}
	code, out, errOut = readTRun(t, db, "collections", collKey, "--json")
	if code != 0 {
		t.Fatalf("items: code = %d, stderr = %q", code, errOut)
	}
	var items []struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("decode items: %v, output = %q", err, out)
	}
	if len(items) != 1 || items[0].Key != "PAPER001" {
		t.Fatalf("items = %+v", items)
	}
}

func TestReadMissingArgumentsUsage(t *testing.T) {
	db, _ := readTStore(t)
	for _, args := range [][]string{
		{"search"},
		{"show"},
		{"text"},
		{"annotations"},
		{"search", "--json"},
		{"show", "--json"},
	} {
		code, _, errOut := readTRun(t, db, args...)
		if code != 2 {
			t.Fatalf("args %v: code = %d, stderr = %q", args, code, errOut)
		}
		if !strings.Contains(errOut, "usage:") {
			t.Fatalf("args %v: stderr = %q", args, errOut)
		}
	}
}

func TestReadUnknownCommandNotHandled(t *testing.T) {
	db, _ := readTStore(t)
	var stdout, stderr bytes.Buffer
	handled, code := run([]string{"nosuchcommand"}, &env{DB: db, Stdout: &stdout, Stderr: &stderr, Ctx: context.Background()})
	if !handled {
		t.Fatalf("handled = false, want true")
	}
	if code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "unknown command") {
		t.Fatalf("stderr = %q", stderr.String())
	}
}

func TestReadMissingDBFails(t *testing.T) {
	db := filepath.Join(t.TempDir(), "empty", "gotero.db")
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := readTRun(t, db, "search", "attention")
	if code != 1 {
		t.Fatalf("code = %d, stderr = %q", code, errOut)
	}
	if !strings.Contains(errOut, "gotero:") {
		t.Fatalf("stderr = %q", errOut)
	}
}
