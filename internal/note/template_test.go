package note

import (
	"strings"
	"testing"
	"time"
)

func sampleTemplateCtx() TemplateContext {
	return TemplateContext{
		Key:      "ABCD1234",
		ItemType: "journalArticle",
		Title:    "Attention Is All You Need",
		Creators: []TemplateCreator{
			{FirstName: "Ashish", LastName: "Vaswani", CreatorType: "author"},
			{FirstName: "Noam", LastName: "Shazeer", CreatorType: "author"},
		},
		Fields: map[string]string{
			"title":            "Attention Is All You Need",
			"date":             "2017-06-12",
			"publicationTitle": "NeurIPS",
			"DOI":              "10.48550/arXiv.1706.03762",
			"abstractNote":     "The dominant sequence transduction models...",
		},
		Tags:        []string{"Transformer", "NLP"},
		Collections: []string{"Deep Learning"},
		CiteKey:     "vaswani2017attention",
		Annotations: []TemplateAnnotation{
			{Type: "highlight", Text: "Self-attention connects all positions", Comment: "核心机制", Page: "2", Color: "#ffd400"},
		},
		Now: time.Date(2026, 12, 6, 11, 30, 0, 0, time.UTC),
	}
}

func TestBuiltinTemplatesRenderDirectlyEditable(t *testing.T) {
	ctx := sampleTemplateCtx()
	for _, tpl := range BuiltinTemplates() {
		t.Run(tpl.ID, func(t *testing.T) {
			out, err := RenderTemplate(tpl, ctx)
			if err != nil {
				t.Fatalf("RenderTemplate(%s): %v", tpl.ID, err)
			}
			if out == "" {
				t.Fatalf("RenderTemplate(%s) returned empty HTML", tpl.ID)
			}
			parsed := Parse(out)
			if parsed.ReadOnly {
				t.Fatalf("rendered built-in template %s opened read-only!\nHTML:\n%s\nCanon IN:\n%s\nCanon OUT:\n%s",
					tpl.ID, out, Canon(out), Canon(parsed.HTML(parsed.Text)))
			}
		})
	}
}

func TestRenderBetterNotesHTMLAndJSExpressions(t *testing.T) {
	raw := `// @beforeloop-begin
// @beforeloop-end
// @default-begin
<h1 style="color: #193c47; background-color: #eef9fd">${topItem.getField('title')}</h1>
<table border="1" style="border-collapse: collapse; width: 100%;">
<tbody>
<tr><td><strong>作者</strong></td><td>${topItem.getCreators().map((v) => v.firstName + " " + v.lastName).join("; ")}</td></tr>
<tr><td><strong>年份</strong></td><td>${{
  let d = topItem.getField("date");
  return d ? d.slice(0, 4) : "未知";
}}$</td></tr>
<tr><td><strong>标签</strong></td><td>${topItem.getTags().map(t => t.tag).join(", ")}</td></tr>
</tbody>
</table>
<hr/>
<p>摘要：${topItem.getField('abstractNote')}</p>
// @default-end`

	tpl := ParseBetterNotesTemplate("[Item] 文献精读模板", raw)
	if tpl.Scope != TemplateScopeItem {
		t.Fatalf("scope = %q, want item", tpl.Scope)
	}
	if tpl.Format != TemplateFormatHTML {
		t.Fatalf("format = %q, want html", tpl.Format)
	}

	out, err := RenderTemplate(tpl, sampleTemplateCtx())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Attention Is All You Need",
		"Ashish Vaswani; Noam Shazeer",
		"2017",
		"Transformer, NLP",
		"The dominant sequence transduction models...",
		"<table>",
		"<hr>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered note missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "@default-begin") || strings.Contains(out, "${") {
		t.Errorf("rendered note still contains directives or raw expressions:\n%s", out)
	}
	if parsed := Parse(out); parsed.ReadOnly {
		t.Fatalf("rendered Better Notes template note opened read-only:\n%s", out)
	}
}

func TestRenderBetterNotesMarkdownTemplateAndTimeoutSafety(t *testing.T) {
	mdTpl := ParseBetterNotesTemplate("[Text] 文献阅读日志", `// @use-markdown
# 文献阅读日志 - {{today}}

| 文献 | 年份 | 标签 |
| --- | --- | --- |
| ${topItem.getField("title")} | {{year}} | {{tags}} |

- [x] 已读摘要
- [ ] 精读方法
`)
	if mdTpl.Scope != TemplateScopeStandalone || mdTpl.Format != TemplateFormatMarkdown {
		t.Fatalf("unexpected template metadata: %+v", mdTpl)
	}
	out, err := RenderTemplate(mdTpl, sampleTemplateCtx())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"2026-12-06", "Attention Is All You Need", "2017", "<table>", "<thead>", `type="checkbox" checked`} {
		if !strings.Contains(out, want) {
			t.Errorf("markdown template output missing %q:\n%s", want, out)
		}
	}
	if parsed := Parse(out); parsed.ReadOnly {
		t.Fatalf("rendered markdown template note opened read-only:\n%s", out)
	}

	bad := Template{Name: "loop", Format: TemplateFormatHTML, Content: `<p>前${{ while(true){} }}$后</p>`}
	start := time.Now()
	got, err := RenderTemplate(bad, sampleTemplateCtx())
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("infinite loop took too long: %v", time.Since(start))
	}
	if !strings.Contains(got, "前后") {
		t.Errorf("expected graceful fallback, got: %s", got)
	}
}

func TestParseBetterNotesYAMLAndMergeTemplates(t *testing.T) {
	yamlSrc := `name: "[Item] 精读卡片"
content: |-
  <h1>${topItem.getField("title")}</h1>
  <p>DOI: {{doi}}</p>
---
name: "[Text] 周报"
content: |-
  // @use-markdown
  # 周报 {{today}}
`
	tpls, err := ParseTemplateFile("shared.yml", yamlSrc)
	if err != nil {
		t.Fatal(err)
	}
	if len(tpls) != 2 {
		t.Fatalf("got %d templates, want 2: %+v", len(tpls), tpls)
	}
	if tpls[0].Name != "[Item] 精读卡片" || tpls[0].Scope != TemplateScopeItem {
		t.Errorf("tpl[0] = %+v", tpls[0])
	}
	if tpls[1].Name != "[Text] 周报" || tpls[1].Scope != TemplateScopeStandalone || tpls[1].Format != TemplateFormatMarkdown {
		t.Errorf("tpl[1] = %+v", tpls[1])
	}

	raw, err := MarshalTemplates(tpls, nil)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _ := LoadTemplates(raw)
	if len(loaded) != 2+len(BuiltinTemplates()) {
		t.Fatalf("loaded %d templates, want %d", len(loaded), 2+len(BuiltinTemplates()))
	}

	_, changed := MergeImportedTemplates(loaded, tpls)
	if changed != 0 {
		t.Fatalf("re-importing identical templates reported %d changes", changed)
	}
}

func TestMarkdownToNoteHTMLIsEditable(t *testing.T) {
	md := "# 导入的笔记\n\n这是**粗体**与*斜体*。\n\n| 列一 | 列二 |\n| --- | --- |\n| A | B |\n\n- [ ] 待办项\n"
	html := MarkdownToNoteHTML(md)
	if !strings.Contains(html, "<h1>导入的笔记</h1>") || !strings.Contains(html, "<table>") {
		t.Fatalf("unexpected markdown HTML:\n%s", html)
	}
	if n := Parse(html); n.ReadOnly {
		t.Fatalf("imported markdown note opened read-only:\n%s", html)
	}
}

func TestMarkdownToNoteHTMLPreservesLatexMath(t *testing.T) {
	md := strings.Join([]string{
		"# 公式笔记",
		"",
		"行内 $a_i + b_j = c_k$ 与 \\(E = mc^2\\)，以及代码 `\\(raw\\)`。",
		"",
		"$$",
		`\frac{a+b}{c+d}`,
		"$$",
		"",
		`\[`,
		`\sqrt{x^2 + y^2}`,
		`\]`,
		"",
		"```",
		`$not_math$`,
		"```",
	}, "\n")

	html := MarkdownToNoteHTML(md)
	n := Parse(html)
	if n.ReadOnly {
		t.Fatalf("imported math markdown opened read-only:\n%s", html)
	}
	atoms := collectMathAtoms(n)
	want := []struct {
		latex string
		block bool
	}{
		{latex: "a_i + b_j = c_k", block: false},
		{latex: "E = mc^2", block: false},
		{latex: `\frac{a+b}{c+d}`, block: true},
		{latex: `\sqrt{x^2 + y^2}`, block: true},
	}
	if len(atoms) != len(want) {
		t.Fatalf("got %d math atoms, want %d:\nHTML:\n%s\natoms: %+v", len(atoms), len(want), html, atoms)
	}
	for i, w := range want {
		if atoms[i].Latex != w.latex || atoms[i].Block != w.block {
			t.Fatalf("atom[%d] = {Latex:%q Block:%v}, want {Latex:%q Block:%v}", i, atoms[i].Latex, atoms[i].Block, w.latex, w.block)
		}
	}
	if !strings.Contains(html, `<code>\(raw\)</code>`) {
		t.Fatalf("inline code math was not preserved:\n%s", html)
	}
	if !strings.Contains(html, "<pre>$not_math$</pre>") {
		t.Fatalf("fenced code math was not preserved:\n%s", html)
	}
}
