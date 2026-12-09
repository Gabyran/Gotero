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
	in := `<div data-schema-version="9"><p>Formula <span class="math">E = mc^2</span> and <span class="math">a &lt; b</span></p>` + "\n" +
		`<pre class="math">\sum_{i=1}^n x_i</pre>` + "\n</div>"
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
		`<span class="math">E = mc^2</span>`,
		`<span class="math">a &lt; b</span>`,
		`<pre class="math">\sum_{i=1}^n x_i</pre>`,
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
		`<span class="math">E = mc^2</span>`,
		`<pre class="math">\sum_{i=1}^n x_i</pre>`,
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
	if !strings.Contains(editedOut, `<span class="math">E = mc^2</span>`) || !strings.Contains(editedOut, `<pre class="math">\sum_{i=1}^n x_i</pre>`) {
		t.Fatalf("editing dropped math latex source:\n%s", editedOut)
	}
}
