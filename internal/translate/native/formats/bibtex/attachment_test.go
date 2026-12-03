package bibtex

import (
	"context"
	"testing"

	"gotero/internal/translate/native"
)

func TestImportAttachmentsFromFileField(t *testing.T) {
	text := "@article{a,\n title={A},\n file={Title:files/47/x.pdf:application/pdf;Second:files/46/y.pdf:application/pdf}\n}\n\n" +
		"@article{b,\n title={B},\n file={Test:E\\:\\\\some\\\\random\\\\folder\\\\test2.pdf:application/pdf}\n}\n\n" +
		"@article{c,\n title={C},\n file={:C$\\backslash$:/Users/me/Mendeley/test.pdf:pdf}\n}\n\n" +
		"@article{d,\n title={D},\n file={:Users/me/Documents/a.pdf:pdf}\n}\n"
	out, err := Import(context.Background(), native.ImportInput{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"Title", "files/47/x.pdf", "application/pdf"},
		{"Second", "files/46/y.pdf", "application/pdf"},
		{"Test", `E:\some\random\folder\test2.pdf`, "application/pdf"},
		{"Attachment", "C:/Users/me/Mendeley/test.pdf", "application/pdf"},
		{"Attachment", "Users/me/Documents/a.pdf", "application/pdf"},
	}
	if len(out.Attachments) != len(want) {
		t.Fatalf("got %d attachments, want %d: %+v", len(out.Attachments), len(want), out.Attachments)
	}
	parents := map[string]bool{}
	for _, item := range out.Items {
		if key, ok := item["key"].(string); ok {
			parents[key] = true
		}
	}
	for i, att := range out.Attachments {
		if att.Title != want[i][0] || att.Path != want[i][1] || att.MimeType != want[i][2] {
			t.Errorf("attachment %d = %+v, want %v", i, att, want[i])
		}
		if !parents[att.ParentKey] {
			t.Errorf("attachment %d parent %q not among items", i, att.ParentKey)
		}
	}
	if len(out.Items) != 4 {
		t.Fatalf("items %+v", out.Items)
	}
}

func TestParseFilePathRecordWindowsPaths(t *testing.T) {
	cases := []struct {
		record string
		title  string
		path   string
		mime   string
	}{
		{`PDF:C:\Users\me\abs.pdf:application/pdf`, "PDF", `C:\Users\me\abs.pdf`, "application/pdf"},
		{`PDF:C:/Users/me/abs.pdf:application/pdf`, "PDF", `C:/Users/me/abs.pdf`, "application/pdf"},
		{`C:\Users\me\abs.pdf`, "Attachment", `C:\Users\me\abs.pdf`, ""},
		{`PDF:\\\\server\\share\\abs.pdf:application/pdf`, "PDF", `\\server\share\abs.pdf`, "application/pdf"},
		{`PDF:sub\dir\abs.pdf:application/pdf`, "PDF", `sub\dir\abs.pdf`, "application/pdf"},
		{`PDF:sub/dir/abs.pdf:application/pdf`, "PDF", `sub/dir/abs.pdf`, "application/pdf"},
		{`PDF:d:\a\b.pdf:pdf`, "PDF", `d:\a\b.pdf`, "application/pdf"},
	}
	for _, c := range cases {
		att := parseFilePathRecord(c.record)
		if att == nil {
			t.Fatalf("parseFilePathRecord(%q) = nil", c.record)
		}
		if att["title"] != c.title || att["path"] != c.path {
			t.Fatalf("parseFilePathRecord(%q) = %+v, want title %q path %q", c.record, att, c.title, c.path)
		}
		if c.mime != "" && att["mimeType"] != c.mime {
			t.Fatalf("parseFilePathRecord(%q) mime = %v, want %q", c.record, att["mimeType"], c.mime)
		}
	}
}

func TestImportAttachmentsWindowsAbsolutePaths(t *testing.T) {
	text := "@article{win,\n title={Windows},\n file={PDF:C:\\Users\\me\\a.pdf:application/pdf;Two:D:/x/y.pdf:pdf}\n}\n"
	out, err := Import(context.Background(), native.ImportInput{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"PDF", `C:\Users\me\a.pdf`, "application/pdf"},
		{"Two", "D:/x/y.pdf", "application/pdf"},
	}
	if len(out.Attachments) != len(want) {
		t.Fatalf("got %d attachments, want %d: %+v", len(out.Attachments), len(want), out.Attachments)
	}
	for i, att := range out.Attachments {
		if att.Title != want[i][0] || att.Path != want[i][1] || att.MimeType != want[i][2] {
			t.Errorf("attachment %d = %+v, want %v", i, att, want[i])
		}
	}
}
