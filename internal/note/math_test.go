package note

import (
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

func TestRenderMathUnicode(t *testing.T) {
	cases := []struct {
		name  string
		latex string
		want  string
	}{
		{
			name:  "greek lowercase",
			latex: `\alpha \beta \gamma \delta \epsilon \zeta \eta \theta \iota \kappa \lambda \mu \nu \xi \pi \rho \sigma \tau \upsilon \phi \chi \psi \omega`,
			want:  "α β γ δ ε ζ η θ ι κ λ μ ν ξ π ρ σ τ υ φ χ ψ ω",
		},
		{
			name:  "greek uppercase",
			latex: `\Gamma \Delta \Theta \Lambda \Xi \Pi \Sigma \Upsilon \Phi \Psi \Omega`,
			want:  "Γ Δ Θ Λ Ξ Π Σ Υ Φ Ψ Ω",
		},
		{
			name:  "operators and relations",
			latex: `\sum \int \prod \infty \le \ge \neq \approx \pm \times \cdot \to \Rightarrow \in \subset \forall \exists \partial \nabla`,
			want:  "∑ ∫ ∏ ∞ ≤ ≥ ≠ ≈ ± × · → ⇒ ∈ ⊂ ∀ ∃ ∂ ∇",
		},
		{
			name:  "superscript simple",
			latex: `x^2`,
			want:  "x²",
		},
		{
			name:  "superscript compound",
			latex: `x^{n+1}`,
			want:  "xⁿ⁺¹",
		},
		{
			name:  "superscript with non-unicode greek fallback",
			latex: `e^{i\pi}`,
			want:  "e^(iπ)",
		},
		{
			name:  "subscript simple",
			latex: `a_i`,
			want:  "aᵢ",
		},
		{
			name:  "subscript compound",
			latex: `x_{n+1}`,
			want:  "xₙ₊₁",
		},
		{
			name:  "sum with subscript and superscript",
			latex: `\sum_{i=1}^n x_i`,
			want:  "∑ᵢ₌₁ⁿ xᵢ",
		},
		{
			name:  "fraction simple",
			latex: `\frac{a}{b}`,
			want:  "a/b",
		},
		{
			name:  "fraction compound",
			latex: `\frac{a+b}{c+d}`,
			want:  "(a+b)/(c+d)",
		},
		{
			name:  "sqrt simple",
			latex: `\sqrt{x}`,
			want:  "√(x)",
		},
		{
			name:  "sqrt compound and nth root",
			latex: `\sqrt{a^2+b^2} + \sqrt[3]{x}`,
			want:  "√(a²+b²) + ³√(x)",
		},
		{
			name:  "text and mathrm wrappers",
			latex: `\text{energy } mc^2 + \mathrm{d}x`,
			want:  "energy mc² + dx",
		},
		{
			name:  "escaped dollar",
			latex: `\$100`,
			want:  "$100",
		},
		{
			name:  "unknown macro preserved",
			latex: `\unknownmacro{x}`,
			want:  `\unknownmacro{x}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RenderMathUnicode(tc.latex); got != tc.want {
				t.Fatalf("RenderMathUnicode(%q) = %q, want %q", tc.latex, got, tc.want)
			}
		})
	}
}

func TestSplitMathTokens(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []MathToken
	}{
		{
			name: "inline formula in chinese prose",
			text: "质能方程 $E = mc^2$ 很重要",
			want: []MathToken{
				{Text: "质能方程 ", Math: false, Block: false},
				{Text: "E = mc^2", Math: true, Block: false},
				{Text: " 很重要", Math: false, Block: false},
			},
		},
		{
			name: "block formula",
			text: "前\n" + `$$\sum_{i=1}^n x_i$$` + "\n后",
			want: []MathToken{
				{Text: "前\n", Math: false, Block: false},
				{Text: `\sum_{i=1}^n x_i`, Math: true, Block: true},
				{Text: "\n后", Math: false, Block: false},
			},
		},
		{
			name: "currency not misparsed as math",
			text: "cost is $5 and $10",
			want: []MathToken{
				{Text: "cost is $5 and $10", Math: false, Block: false},
			},
		},
		{
			name: "currency ranges not misparsed as math",
			text: "Range $5-$10, From $5/$10, Tiers $5,$10, US$5–$10",
			want: []MathToken{
				{Text: "Range $5-$10, From $5/$10, Tiers $5,$10, US$5–$10", Math: false, Block: false},
			},
		},
		{
			name: "whitespace beside inline delimiters ignored",
			text: "$ x$ and $x $ and $ x $",
			want: []MathToken{
				{Text: "$ x$ and $x $ and $ x $", Math: false, Block: false},
			},
		},
		{
			name: "escaped dollar ignored",
			text: `price is \$5 and \$x^2\$`,
			want: []MathToken{
				{Text: `price is \$5 and \$x^2\$`, Math: false, Block: false},
			},
		},
		{
			name: "escaped dollar inside formula",
			text: `$a + \$5$`,
			want: []MathToken{
				{Text: `a + \$5`, Math: true, Block: false},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SplitMathTokens(tc.text)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SplitMathTokens(%q) = %#v, want %#v", tc.text, got, tc.want)
			}
		})
	}
}

func collectMathAtoms(n *Note) []*Atom {
	var out []*Atom
	for _, p := range n.Text.Paragraphs() {
		for _, r := range p.Runs {
			if a, ok := AtomOf(r.Attributes.Attachment); ok && a.Kind == AtomMath {
				out = append(out, a)
			}
		}
	}
	return out
}

func TestParseAndRoundTripHTMLMathTags(t *testing.T) {
	in := `<div data-schema-version="9"><p>Formula <span class="math">$E = mc^2$</span> and <span class="math">$a &lt; b$</span></p>` + "\n" +
		`<pre class="math">$$\sum_{i=1}^n x_i$$</pre>` + "\n</div>"
	n := Parse(in)
	if n.ReadOnly {
		t.Fatalf("math HTML opened read-only:\n%s\n---\n%s", Canon(in), Canon(n.HTML(n.Text)))
	}
	atoms := collectMathAtoms(n)
	if len(atoms) != 3 {
		t.Fatalf("got %d math atoms, want 3", len(atoms))
	}
	if atoms[0].Latex != "E = mc^2" || atoms[0].Block || atoms[0].Label != "E = mc²" {
		t.Fatalf("inline atom 0 = %+v", atoms[0])
	}
	if atoms[1].Latex != "a < b" || atoms[1].Block {
		t.Fatalf("inline atom 1 = %+v", atoms[1])
	}
	if atoms[2].Latex != `\sum_{i=1}^n x_i` || !atoms[2].Block || atoms[2].Label != "∑ᵢ₌₁ⁿ xᵢ" {
		t.Fatalf("block atom 2 = %+v", atoms[2])
	}
	out := n.HTML(n.Text)
	for _, want := range []string{
		`<span class="math">$E = mc^2$</span>`,
		`<span class="math">$a &lt; b$</span>`,
		`<pre class="math">$$\sum_{i=1}^n x_i$$</pre>`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("HTML missing %q:\n%s", want, out)
		}
	}
	again := Parse(out)
	if again.ReadOnly || again.HTML(again.Text) != out {
		t.Fatalf("round trip not fixed point:\n1: %s\n2: %s", out, again.HTML(again.Text))
	}
}

func TestZoteroNativeMathAndLegacyCompat(t *testing.T) {
	zotero := `<div data-schema-version="9"><p>Inline <span class="math">$x^2 + y^2$</span></p>` + "\n" +
		`<pre class="math">$$\frac{a}{b}$$</pre>` + "\n</div>"
	n := Parse(zotero)
	if n.ReadOnly {
		t.Fatalf("Zotero math opened read-only")
	}
	atoms := collectMathAtoms(n)
	if len(atoms) != 2 {
		t.Fatalf("got %d atoms, want 2", len(atoms))
	}
	if atoms[0].Latex != "x^2 + y^2" || atoms[0].Block || RenderMathUnicode(atoms[0].Latex) != "x² + y²" {
		t.Fatalf("inline Zotero atom = %+v", atoms[0])
	}
	if atoms[1].Latex != `\frac{a}{b}` || !atoms[1].Block || RenderMathUnicode(atoms[1].Latex) != "a/b" {
		t.Fatalf("block Zotero atom = %+v", atoms[1])
	}
	if out := n.HTML(n.Text); out != zotero {
		t.Fatalf("Zotero math HTML changed:\n got %s\nwant %s", out, zotero)
	}

	legacy := `<div data-schema-version="9"><p>Legacy <span class="math">x^2</span></p>` + "\n" +
		`<pre class="math">\frac{a}{b}</pre>` + "\n</div>"
	ln := Parse(legacy)
	if ln.ReadOnly {
		t.Fatalf("legacy math opened read-only")
	}
	latoms := collectMathAtoms(ln)
	if len(latoms) != 2 || latoms[0].Latex != "x^2" || latoms[1].Latex != `\frac{a}{b}` {
		t.Fatalf("legacy atoms = %+v", latoms)
	}
	lout := ln.HTML(ln.Text)
	if !strings.Contains(lout, `<span class="math">$x^2$</span>`) || !strings.Contains(lout, `<pre class="math">$$\frac{a}{b}$$</pre>`) {
		t.Fatalf("legacy math not normalized with delimiters:\n%s", lout)
	}
	lagain := Parse(lout)
	if lagain.ReadOnly || lagain.HTML(lagain.Text) != lout {
		t.Fatalf("legacy normalized round trip failed:\n1: %s\n2: %s", lout, lagain.HTML(lagain.Text))
	}
}

func TestCurrencyRangesPreservedInHTML(t *testing.T) {
	in := `<div data-schema-version="9"><p>Range $5-$10 per seat</p>` + "\n" +
		`<p>From $5/$10 tiers, $5,$10, and US$5–$10</p>` + "\n</div>"
	n := Parse(in)
	if n.ReadOnly {
		t.Fatalf("currency note opened read-only")
	}
	if atoms := collectMathAtoms(n); len(atoms) != 0 {
		t.Fatalf("currency ranges created %d math atoms: %+v", len(atoms), atoms)
	}
	if out := n.HTML(n.Text); out != in {
		t.Fatalf("currency HTML changed:\n got %s\nwant %s", out, in)
	}
}

func TestParseAndRoundTripDelimiterMath(t *testing.T) {
	in := `<div data-schema-version="9"><p>质能方程 $E = mc^2$ 与货币 $5 and $10</p>` + "\n" +
		`<p>$$\sum_{i=1}^n x_i$$</p>` + "\n" +
		`<p>转义 \$a^2\$ 和 <code>$b^2$</code></p>` + "\n</div>"
	n := Parse(in)
	if n.ReadOnly {
		t.Fatalf("delimiter math note opened read-only")
	}
	atoms := collectMathAtoms(n)
	if len(atoms) != 2 {
		t.Fatalf("got %d math atoms, want 2: %+v", len(atoms), atoms)
	}
	if atoms[0].Latex != "E = mc^2" || atoms[0].Block {
		t.Fatalf("atom 0 = %+v", atoms[0])
	}
	if atoms[1].Latex != `\sum_{i=1}^n x_i` || !atoms[1].Block {
		t.Fatalf("atom 1 = %+v", atoms[1])
	}
	out := n.HTML(n.Text)
	for _, want := range []string{
		`<span class="math">$E = mc^2$</span>`,
		`<pre class="math">$$\sum_{i=1}^n x_i$$</pre>`,
		`与货币 $5 and $10`,
		`<code>$b^2$</code>`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("HTML missing %q:\n%s", want, out)
		}
	}
	again := Parse(out)
	if again.ReadOnly || again.HTML(again.Text) != out {
		t.Fatalf("second round trip failed:\n1: %s\n2: %s", out, again.HTML(again.Text))
	}

	txt := n.Text
	pos := strings.Index(txt.String(), "与货币")
	rpos := len([]rune(txt.String()[:pos]))
	edited := txt.ReplaceString(rpos, rpos, "导出 ", richtext.Attributes{})
	editedOut := n.HTML(edited)
	if !strings.Contains(editedOut, `<span class="math">$E = mc^2$</span>`) || !strings.Contains(editedOut, `<pre class="math">$$\sum_{i=1}^n x_i$$</pre>`) {
		t.Fatalf("editing dropped math latex source:\n%s", editedOut)
	}
}

func TestIdempotentMathDelimiterStripping(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty inline math span",
			in:   `<div data-schema-version="9"><p><span class="math">$$</span></p>` + "\n</div>",
			want: `<div data-schema-version="9"><p><span class="math">$$</span></p>` + "\n</div>",
		},
		{
			name: "nested dollar inline math span",
			in:   `<div data-schema-version="9"><p><span class="math">$$x$$</span></p>` + "\n</div>",
			want: `<div data-schema-version="9"><p><span class="math">$$x$$</span></p>` + "\n</div>",
		},
		{
			name: "empty block math pre",
			in:   `<div data-schema-version="9"><pre class="math">$$$$</pre>` + "\n</div>",
			want: `<div data-schema-version="9"><pre class="math">$$$$</pre>` + "\n</div>",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cur := tc.in
			for step := 1; step <= 3; step++ {
				n := Parse(cur)
				if n.ReadOnly {
					t.Fatalf("step %d opened read-only for %s", step, cur)
				}
				cur = n.HTML(n.Text)
				if cur != tc.want {
					t.Fatalf("step %d HTML = %q, want %q", step, cur, tc.want)
				}
			}
		})
	}
}

func TestSplitMathTokensLatexParenAndBracket(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []MathToken
	}{
		{
			name: "inline paren delimiter",
			text: `公式 \(E = mc^2\) 显示`,
			want: []MathToken{
				{Text: "公式 ", Math: false, Block: false},
				{Text: "E = mc^2", Math: true, Block: false},
				{Text: " 显示", Math: false, Block: false},
			},
		},
		{
			name: "inline paren with inner spaces",
			text: `解为 \( x + y = 1 \)`,
			want: []MathToken{
				{Text: "解为 ", Math: false, Block: false},
				{Text: "x + y = 1", Math: true, Block: false},
			},
		},
		{
			name: "block bracket delimiter",
			text: "前\n" + `\[\sum_{i=1}^n x_i\]` + "\n后",
			want: []MathToken{
				{Text: "前\n", Math: false, Block: false},
				{Text: `\sum_{i=1}^n x_i`, Math: true, Block: true},
				{Text: "\n后", Math: false, Block: false},
			},
		},
		{
			name: "mixed dollar and latex delimiters in order",
			text: `先 $a^2$ 再 \(b^2\) 最后 \[c^2\]`,
			want: []MathToken{
				{Text: "先 ", Math: false, Block: false},
				{Text: "a^2", Math: true, Block: false},
				{Text: " 再 ", Math: false, Block: false},
				{Text: "b^2", Math: true, Block: false},
				{Text: " 最后 ", Math: false, Block: false},
				{Text: "c^2", Math: true, Block: true},
			},
		},
		{
			name: "escaped backslash before paren or bracket ignored",
			text: `原样 \\(x\\) 与 \\[y\\]`,
			want: []MathToken{
				{Text: `原样 \\(x\\) 与 \\[y\\]`, Math: false, Block: false},
			},
		},
		{
			name: "double backslash before closing bracket inside matrix",
			text: `\[a \\\]`,
			want: []MathToken{
				{Text: `a \\`, Math: true, Block: true},
			},
		},
		{
			name: "empty paren and bracket ignored",
			text: `空 \( \) 与 \[ \]`,
			want: []MathToken{
				{Text: `空 \( \) 与 \[ \]`, Math: false, Block: false},
			},
		},
		{
			name: "unclosed paren and half closed double dollar ignored",
			text: `未闭合 \(x + y 与 $$x$`,
			want: []MathToken{
				{Text: `未闭合 \(x + y 与 $$x$`, Math: false, Block: false},
			},
		},
		{
			name: "left right parens inside inline paren delimiter",
			text: `\(\left(\frac{a}{b}\right)\)`,
			want: []MathToken{
				{Text: `\left(\frac{a}{b}\right)`, Math: true, Block: false},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SplitMathTokens(tc.text)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SplitMathTokens(%q) = %#v, want %#v", tc.text, got, tc.want)
			}
		})
	}
}

func TestParseAndRoundTripLatexParenBracketAndMultilineBlockMath(t *testing.T) {
	in := `<div data-schema-version="9">` +
		`<p>行内 \(E = mc^2\) 与代码 <code>\(raw\)</code></p>` + "\n" +
		`<p>标签 <span class="math">\(x^2\)</span></p>` + "\n" +
		`<pre class="math">\[\frac{a}{b}\]</pre>` + "\n" +
		`<p>\[c^2\]</p>` + "\n" +
		`<p>$$</p>` + "\n" +
		`<p>\sum_{i=1}^n x_i</p>` + "\n" +
		`<p>$$</p>` + "\n" +
		`<p>\[</p>` + "\n" +
		`<p>\frac{u}{v}</p>` + "\n" +
		`<p>\]</p>` + "\n" +
		`<p>$$<br>\sqrt{x}<br>$$</p>` + "\n" +
		`<pre>\[code\]</pre>` + "\n</div>"

	n := Parse(in)
	if n.ReadOnly {
		t.Fatalf("latex paren/bracket/multiline math note opened read-only:\nNORM:\n%s\nOUT:\n%s", Canon(normalizeMathHTML(in)), Canon(n.HTML(n.Text)))
	}
	atoms := collectMathAtoms(n)
	wantAtoms := []struct {
		latex string
		block bool
	}{
		{latex: "E = mc^2", block: false},
		{latex: "x^2", block: false},
		{latex: `\frac{a}{b}`, block: true},
		{latex: "c^2", block: true},
		{latex: `\sum_{i=1}^n x_i`, block: true},
		{latex: `\frac{u}{v}`, block: true},
		{latex: `\sqrt{x}`, block: true},
	}
	if len(atoms) != len(wantAtoms) {
		t.Fatalf("got %d math atoms, want %d: %+v", len(atoms), len(wantAtoms), atoms)
	}
	for i, w := range wantAtoms {
		if atoms[i].Latex != w.latex || atoms[i].Block != w.block {
			t.Fatalf("atom[%d] = {Latex:%q Block:%v}, want {Latex:%q Block:%v}", i, atoms[i].Latex, atoms[i].Block, w.latex, w.block)
		}
	}

	out := n.HTML(n.Text)
	for _, want := range []string{
		`<span class="math">$E = mc^2$</span>`,
		`<code>\(raw\)</code>`,
		`<span class="math">$x^2$</span>`,
		`<pre class="math">$$\frac{a}{b}$$</pre>`,
		`<pre class="math">$$c^2$$</pre>`,
		`<pre class="math">$$\sum_{i=1}^n x_i$$</pre>`,
		`<pre class="math">$$\frac{u}{v}$$</pre>`,
		`<pre class="math">$$\sqrt{x}$$</pre>`,
		`<pre>\[code\]</pre>`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("HTML missing %q:\n%s", want, out)
		}
	}

	again := Parse(out)
	if again.ReadOnly || again.HTML(again.Text) != out {
		t.Fatalf("round trip not fixed point:\n1: %s\n2: %s", out, again.HTML(again.Text))
	}
}
