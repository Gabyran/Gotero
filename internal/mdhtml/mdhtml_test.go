package mdhtml

import (
	"bytes"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

func renderResults(t *testing.T, res *Result) string {
	t.Helper()
	body := findNode(res.Root, "body")
	if body == nil {
		t.Fatal("no body")
	}
	var b strings.Builder
	for c := body.FirstChild; c != nil; c = c.NextSibling {
		var buf bytes.Buffer
		if err := html.Render(&buf, c); err != nil {
			t.Fatal(err)
		}
		b.WriteString(buf.String())
	}
	return b.String()
}

func findNode(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if got := findNode(c, tag); got != nil {
			return got
		}
	}
	return nil
}

func TestMarkdownBlocksAndInline(t *testing.T) {
	cases := []struct {
		name string
		md   string
		want string
	}{
		{
			name: "atx heading",
			md:   "# Título uno\n\nTexto.",
			want: `<h1 id="título-uno">Título uno</h1><p>Texto.</p>`,
		},
		{
			name: "setext heading",
			md:   "Capítulo\n=====\n\nOtra\n---",
			want: `<h1 id="capítulo">Capítulo</h1><h2 id="otra">Otra</h2>`,
		},
		{
			name: "heading with code and chinese",
			md:   "## 中文 `código` 标题",
			want: `<h2 id="中文-código-标题">中文 <code>código</code> 标题</h2>`,
		},
		{
			name: "emphasis",
			md:   "un *énfasis* y **fuerte** y ***ambos*** y _bajo_ y __doble__",
			want: `<p>un <em>énfasis</em> y <strong>fuerte</strong> y <em><strong>ambos</strong></em> y <em>bajo</em> y <strong>doble</strong></p>`,
		},
		{
			name: "cjk emphasis",
			md:   "中文**加粗**中文和*斜体*字",
			want: `<p>中文<strong>加粗</strong>中文和<em>斜体</em>字</p>`,
		},
		{
			name: "strike and highlight",
			md:   "~~tachado~~ y ==marcado==",
			want: `<p><del>tachado</del> y <mark>marcado</mark></p>`,
		},
		{
			name: "inline code",
			md:   "usa `a<b>c` aquí",
			want: `<p>usa <code>a&lt;b&gt;c</code> aquí</p>`,
		},
		{
			name: "fenced code",
			md:   "```go\nif x < 2 {\n}\n```",
			want: `<pre><code class="language-go">if x &lt; 2 {` + "\n" + `}` + "\n" + `</code></pre>`,
		},
		{
			name: "indented code",
			md:   "    linea uno\n    linea dos",
			want: `<pre><code>linea uno` + "\n" + `linea dos` + "\n" + `</code></pre>`,
		},
		{
			name: "blockquote",
			md:   "> cita uno\n>\n> cita dos\n\n> > anidada",
			want: `<blockquote><p>cita uno</p><p>cita dos</p></blockquote><blockquote><blockquote><p>anidada</p></blockquote></blockquote>`,
		},
		{
			name: "unordered list",
			md:   "- uno\n- dos\n  - dos.a",
			want: `<ul><li>uno</li><li>dos<ul><li>dos.a</li></ul></li></ul>`,
		},
		{
			name: "ordered list start",
			md:   "3. tres\n4. cuatro",
			want: `<ol start="3"><li>tres</li><li>cuatro</li></ol>`,
		},
		{
			name: "loose list",
			md:   "- uno\n\n- dos",
			want: `<ul><li>uno</li><li>dos</li></ul>`,
		},
		{
			name: "task list",
			md:   "- [ ] pendiente\n- [x] hecho",
			want: `<ul><li class="task-list-item">☐ pendiente</li><li class="task-list-item">☑ hecho</li></ul>`,
		},
		{
			name: "table",
			md:   "| Nombre | Edad |\n| :--- | ---: |\n| Ana | 3 |\n| Luis | 12 |",
			want: `<table><thead><tr><th style="text-align:left">Nombre</th><th style="text-align:right">Edad</th></tr></thead><tbody><tr><td style="text-align:left">Ana</td><td style="text-align:right">3</td></tr><tr><td style="text-align:left">Luis</td><td style="text-align:right">12</td></tr></tbody></table>`,
		},
		{
			name: "link inline",
			md:   "[ir](https://example.org \"título\") y <https://auto.example>",
			want: `<p><a href="https://example.org" title="título">ir</a> y <a href="https://auto.example">https://auto.example</a></p>`,
		},
		{
			name: "link reference",
			md:   "[uno][ref] y [ref]\n\n[ref]: https://example.org/x",
			want: `<p><a href="https://example.org/x">uno</a> y <a href="https://example.org/x">ref</a></p>`,
		},
		{
			name: "image",
			md:   "![paisaje](fotos/a.png)",
			want: `<p><img src="fotos/a.png" alt="paisaje"/></p>`,
		},
		{
			name: "wikilink",
			md:   "ver [[Nota interna|la nota]] y [[Otra]]",
			want: `<p>ver <a href="#nota-interna">la nota</a> y <a href="#otra">Otra</a></p>`,
		},
		{
			name: "hr escapes entities",
			md:   "a \\* b &amp; c\n\n---",
			want: `<p>a * b &amp; c</p><hr/>`,
		},
		{
			name: "hard break",
			md:   "uno  \ndos\\\ntres",
			want: `<p>uno<br/>` + "\n" + `dos<br/>` + "\n" + `tres</p>`,
		},
		{
			name: "math inline and block",
			md:   "energía $E=mc^2$\n\n$$\na^2+b^2\n$$",
			want: `<p>energía <code>E=mc^2</code></p><pre><code class="language-math">a^2+b^2</code></pre>`,
		},
		{
			name: "footnote",
			md:   "texto[^1] más\n\n[^1]: la nota",
			want: `<p>texto<a href="#fn-1" role="doc-noteref"><sup>1</sup></a> más</p><hr/><p id="fn-1"><sup>1</sup> la nota</p>`,
		},
		{
			name: "inline html",
			md:   "antes <b>fuerte</b> después <script>x()</script>",
			want: `<p>antes <b>fuerte</b> después </p>`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Parse([]byte(tc.md), Options{})
			got := renderResults(t, res)
			if got != tc.want {
				t.Fatalf("md=%q\n got %s\nwant %s", tc.md, got, tc.want)
			}
		})
	}
}

func TestMarkdownFrontMatterTitleAndEncoding(t *testing.T) {
	res := Parse([]byte("---\ntitle: Mi nota\nauthor: Ana\n---\n\n# Otro\n"), Options{})
	if res.Title != "Mi nota" {
		t.Fatalf("title = %q", res.Title)
	}
	if got := renderResults(t, res); strings.Contains(got, "title:") || strings.Contains(got, "author:") {
		t.Fatalf("front matter rendered: %s", got)
	}
	res = Parse([]byte("# Primer título\n"), Options{})
	if res.Title != "Primer título" {
		t.Fatalf("fallback title = %q", res.Title)
	}
	gbk, _, err := transform.Bytes(simplifiedchinese.GBK.NewEncoder(), []byte("# 中文标题\n\n正文内容"))
	if err != nil {
		t.Fatal(err)
	}
	res = Parse(gbk, Options{})
	if res.Title != "中文标题" {
		t.Fatalf("gbk title = %q", res.Title)
	}
	res = Parse(append([]byte{0xEF, 0xBB, 0xBF}, []byte("# BOM\n")...), Options{})
	if res.Title != "BOM" {
		t.Fatalf("bom title = %q", res.Title)
	}
}

func TestMarkdownImageResolver(t *testing.T) {
	opts := Options{ResolveImage: func(src string) (string, int, int, bool) {
		if src == "foto.png" {
			return "/tmp/nota/foto.png", 40, 30, true
		}
		return "", 0, 0, false
	}}
	res := Parse([]byte("![ok](foto.png) y ![falta](otra.png) y ![web](https://x/y.png)"), opts)
	got := renderResults(t, res)
	for _, want := range []string{
		`<img src="/tmp/nota/foto.png" alt="ok" width="40" height="30"/>`,
		`［图片：falta］`,
		`<img src="https://x/y.png" alt="web"/>`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestMarkdownDeterministic(t *testing.T) {
	src := "# A\n\n- uno\n- dos\n\n| a | b |\n| - | - |\n| 1 | 2 |\n\n[enlace](x)"
	first := renderResults(t, Parse([]byte(src), Options{}))
	for i := 0; i < 3; i++ {
		if got := renderResults(t, Parse([]byte(src), Options{})); got != first {
			t.Fatalf("run %d differs: %s vs %s", i, got, first)
		}
	}
}

func TestMarkdownHeadingSlugs(t *testing.T) {
	res := Parse([]byte("# Hola, mundo!\n# Hola, mundo!\n## 中文：标点！\n"), Options{})
	got := renderResults(t, res)
	for _, want := range []string{`id="hola-mundo"`, `id="hola-mundo-1"`, `id="中文标点"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}

func TestMarkdownNestedListParagraphs(t *testing.T) {
	res := Parse([]byte("- primero\n\n  segundo párrafo\n\n- otro\n"), Options{})
	got := renderResults(t, res)
	if !strings.Contains(got, "<li>primero<p>segundo párrafo</p></li>") {
		t.Fatalf("nested paragraph list: %s", got)
	}
}

func TestMarkdownLargeFile(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 20000; i++ {
		b.WriteString("Párrafo número ")
		b.WriteString(itoa(i))
		b.WriteString(" con **negrita** y [enlace](https://e.org/x).\n\n")
	}
	res := Parse([]byte(b.String()), Options{})
	if res == nil || res.Root.FirstChild == nil {
		t.Fatal("no output")
	}
}

func BenchmarkMarkdownLarge(b *testing.B) {
	var buf strings.Builder
	for i := 0; i < 20000; i++ {
		buf.WriteString("Párrafo número ")
		buf.WriteString(itoa(i))
		buf.WriteString(" con **negrita** y [enlace](https://e.org/x).\n\n")
	}
	src := []byte(buf.String())
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Parse(src, Options{})
	}
}
