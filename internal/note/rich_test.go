package note

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

func TestCalloutRoundTripAndMarkdownImport(t *testing.T) {
	for _, kind := range []string{"note", "tip", "important", "warning", "caution"} {
		in := `<div data-schema-version="9"><blockquote data-callout="` + kind + `">` + "\n<p>要点内容</p>\n</blockquote>\n</div>"
		n := Parse(in)
		if n.ReadOnly {
			t.Fatalf("callout %q opened read-only:\nIN:\n%s\nOUT:\n%s", kind, Canon(in), Canon(n.HTML(n.Text)))
		}
		var gotKind string
		for _, p := range n.Text.Paragraphs() {
			if k := CalloutOf(p.Style); k != "" {
				gotKind = k
			}
		}
		if gotKind != kind {
			t.Fatalf("CalloutOf = %q, want %q", gotKind, kind)
		}
		out := n.HTML(n.Text)
		if !strings.Contains(out, `<blockquote data-callout="`+kind+`">`) {
			t.Fatalf("round-trip HTML lost data-callout=%q:\n%s", kind, out)
		}
		again := Parse(out)
		if again.ReadOnly || again.HTML(again.Text) != out {
			t.Fatalf("callout %q second round-trip failed:\n1: %s\n2: %s", kind, out, again.HTML(again.Text))
		}
	}

	mdHTML := MarkdownToNoteHTML("> [!WARNING]\n> 注意边界条件\n")
	mn := Parse(mdHTML)
	if mn.ReadOnly {
		t.Fatalf("markdown callout opened read-only:\n%s", mdHTML)
	}
	found := false
	for _, p := range mn.Text.Paragraphs() {
		var pb strings.Builder
		for _, r := range p.Runs {
			pb.WriteString(r.Text)
		}
		if CalloutOf(p.Style) == "warning" && strings.Contains(pb.String(), "注意边界条件") {
			found = true
		}
	}
	if !found {
		t.Fatalf("markdown callout not parsed as warning callout:\nHTML:\n%s", mdHTML)
	}
}

func TestCodeBlockLanguageRoundTripAndMarkdownImport(t *testing.T) {
	in := `<div data-schema-version="9"><pre><code class="language-python">def f(x):` + "\n" + `    return x * 2</code></pre>` + "\n</div>"
	n := Parse(in)
	if n.ReadOnly {
		t.Fatalf("code block with language opened read-only:\nIN:\n%s\nOUT:\n%s", Canon(in), Canon(n.HTML(n.Text)))
	}
	langs := []string{}
	for _, p := range n.Text.Paragraphs() {
		if p.Style.CodeBlock {
			langs = append(langs, p.Style.CodeInfo)
		}
	}
	if len(langs) != 2 || langs[0] != "python" || langs[1] != "python" {
		t.Fatalf("code block CodeInfo = %v, want [python python]", langs)
	}
	out := n.HTML(n.Text)
	if !strings.Contains(out, `<pre><code class="language-python">`) {
		t.Fatalf("HTML lost language-python:\n%s", out)
	}
	again := Parse(out)
	if again.ReadOnly || again.HTML(again.Text) != out {
		t.Fatalf("code language round-trip not fixed point:\n1: %s\n2: %s", out, again.HTML(again.Text))
	}

	mdHTML := MarkdownToNoteHTML("```go\nfunc main() {}\n```\n")
	mn := Parse(mdHTML)
	if mn.ReadOnly || !strings.Contains(mdHTML, `<pre><code class="language-go">`) {
		t.Fatalf("markdown fenced code lost language:\n%s", mdHTML)
	}
}

func TestPlainTextAndToMarkdownExport(t *testing.T) {
	in := `<div data-schema-version="9">` +
		`<h1>阅读笔记</h1>` + "\n" +
		`<p>包含 <strong>粗体</strong>、<code>code</code>、行内 <span class="math">$E = mc^2$</span> 与 <a href="https://example.org">链接</a></p>` + "\n" +
		`<pre class="math">$$\frac{a}{b}$$</pre>` + "\n" +
		`<blockquote data-callout="tip"><p>关键直觉</p></blockquote>` + "\n" +
		`<pre><code class="language-go">fmt.Println(1)</code></pre>` + "\n" +
		`<ul><li><input type="checkbox" checked> 已读</li><li><input type="checkbox"> 待复现</li></ul>` + "\n" +
		`<table><thead><tr><th>指标</th><th style="text-align: right">数值</th></tr></thead><tbody><tr><td>BLEU</td><td style="text-align: right">28.4</td></tr></tbody></table>` + "\n" +
		`<hr>` + "\n" +
		`</div>`
	n := Parse(in)
	if n.ReadOnly {
		t.Fatalf("rich note opened read-only:\n%s", Canon(n.HTML(n.Text)))
	}

	plain := PlainText(n.Text)
	if strings.ContainsRune(plain, richtext.ObjectReplacement) {
		t.Fatalf("PlainText leaked object replacement char: %q", plain)
	}
	for _, want := range []string{"阅读笔记", "E = mc²", "a/b", "关键直觉", "fmt.Println(1)", "BLEU"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("PlainText missing %q:\n%s", want, plain)
		}
	}

	md := ToMarkdown(n.Text)
	for _, want := range []string{
		"# 阅读笔记",
		"**粗体**",
		"`code`",
		"$E = mc^2$",
		"[链接](https://example.org)",
		"$$\n\\frac{a}{b}\n$$",
		"> [!TIP]",
		"> 关键直觉",
		"```go\nfmt.Println(1)\n```",
		"- [x] 已读",
		"- [ ] 待复现",
		"| 指标 | 数值 |",
		"| BLEU | 28.4 |",
		"---",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("ToMarkdown missing %q:\n%s", want, md)
		}
	}
}

func TestLayoutMathBoxedAndTextColor(t *testing.T) {
	opts := MathLayoutOptions{BaseSize: 14, Block: true, Measure: testMathMeasurer}
	boxed := LayoutMath(`\boxed{E = mc^2}`, opts)
	polys := findOpsByKind(boxed, MathOpPolyline)
	if len(polys) == 0 || len(polys[0].Points) < 5 {
		t.Fatalf("expected closed rectangle polyline for \\boxed, got %+v", polys)
	}
	bMinX, bMinY, bMaxX, bMaxY := polyBounds(polys[0].Points)
	eOp := findTextOps(boxed, "E")[0]
	if !(bMinX < eOp.X && bMaxX > eOp.X+eOp.W && bMinY < eOp.Y && bMaxY > eOp.Y+eOp.H) {
		t.Fatalf("box [%.1f..%.1f, %.1f..%.1f] does not enclose E [%.1f..%.1f, %.1f..%.1f]",
			bMinX, bMaxX, bMinY, bMaxY, eOp.X, eOp.X+eOp.W, eOp.Y, eOp.Y+eOp.H)
	}

	colored := LayoutMath(`\textcolor{#c43c2b}{x} + y`, opts)
	xOp := findTextOps(colored, "x")[0]
	yOp := findTextOps(colored, "y")[0]
	if xOp.Style.Color != "#c43c2b" {
		t.Fatalf("colored x style.Color = %q, want #c43c2b", xOp.Style.Color)
	}
	if yOp.Style.Color != "" {
		t.Fatalf("uncolored y style.Color = %q, want empty", yOp.Style.Color)
	}
}

func TestNewHRAtomAndStyle(t *testing.T) {
	att := NewHRAttachment()
	a, ok := AtomOf(att)
	if !ok || a.Kind != AtomHR || a.HTML != "<hr>" {
		t.Fatalf("unexpected HR attachment: %+v", a)
	}
	st := HRStyle(richtext.ParagraphStyle{Quote: true, QuoteDepth: 1})
	if st.ID != hrID || !st.Quote || st.QuoteDepth != 1 {
		t.Fatalf("unexpected HRStyle: %+v", st)
	}
}
