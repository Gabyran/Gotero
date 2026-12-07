//go:build mygo_v0_pending

package app

import (
	"strings"
	"testing"

	"gotero/model"
)

func TestReportHTMLEscapesAndStrips(t *testing.T) {
	items := []reportItem{{
		Type:     "book",
		Title:    "Título <b>roto</b>",
		Creators: []model.Creator{{Last: "Ensayo", First: "Ana", Role: "author"}},
		Fields: []model.Field{
			{Name: "title", Value: "ignored"},
			{Name: "date", Value: "2020-00-00 Verano"},
			{Name: "publisher", Value: "Editorial <Roja>"},
			{Name: "url", Value: "https://example.org/a?x=1&y=2"},
			{Name: "DOI", Value: "doi:10.1000/x<y"},
			{Name: "abstractNote", Value: "  "},
		},
		Tags:        []string{"etiqueta <rara>"},
		Notes:       []string{`<p>hola <b>mundo</b></p><script>alert(1)</script><p onclick="malo()">p</p><iframe src="x"></iframe><a href=" java&#9;script:malo2()">enlace</a>`},
		Attachments: []string{"scan <1>.pdf"},
		Related:     []string{"Otra <obra>"},
	}, {
		Type:  "journalArticle",
		Title: "Segundo trabajo",
	}}
	doc := reportHTML(items)
	for _, want := range []string{
		"<title>Zotero 报告</title>",
		"Título &lt;b&gt;roto&lt;/b&gt;",
		"Segundo trabajo",
		"作者",
		"Verano",
		"Editorial &lt;Roja&gt;",
		`<a href="https://example.org/a?x=1&amp;y=2">https://example.org/a?x=1&amp;y=2</a>`,
		`<a href="https://doi.org/10.1000/x%3Cy">10.1000/x&lt;y</a>`,
		"etiqueta &lt;rara&gt;",
		"<p>hola <b>mundo</b></p>",
		"<p>p</p>",
		"附件：",
		"相关：",
		"scan &lt;1&gt;.pdf",
		"Otra &lt;obra&gt;",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("report lacks %q: %s", want, doc)
		}
	}
	for _, bad := range []string{"<script", "alert(1)", "onclick", "<iframe", "malo2", ">attachments<", ">related<", "摘要", "<th>title</th>"} {
		if strings.Contains(doc, bad) {
			t.Fatalf("report keeps %q: %s", bad, doc)
		}
	}
	if n := strings.Count(doc, "<h2>"); n != 2 {
		t.Fatalf("%d sections, want 2: %s", n, doc)
	}
	if n := strings.Count(doc, "Título"); n != 1 {
		t.Fatalf("title shown %d times: %s", n, doc)
	}
}
