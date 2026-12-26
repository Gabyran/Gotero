package mdhtml

import (
	"testing"
)

func TestParseMathOptionHandlesLaTeXDelimiters(t *testing.T) {
	cases := []struct {
		name string
		md   string
		opts Options
		want string
	}{
		{
			name: "issue 171 inline paren and multiline bracket math",
			md:   "设竖直方向为 \\(z\\)，初始远处水面为 \\(z=0\\)，轴对称气液界面局部写为\n\n\\[\nr=a(z,t).\n\\]",
			opts: Options{Math: true},
			want: `<p>设竖直方向为 <span class="math-inline">z</span>，初始远处水面为 <span class="math-inline">z=0</span>，轴对称气液界面局部写为</p><div class="math-block">r=a(z,t).</div>`,
		},
		{
			name: "multiline bracket math directly after paragraph without blank line",
			md:   "轴对称气液界面局部写为\n\\[\nr=a(z,t).\n\\]",
			opts: Options{Math: true},
			want: `<p>轴对称气液界面局部写为</p><div class="math-block">r=a(z,t).</div>`,
		},
		{
			name: "single line bracket and dollar display math",
			md:   "\\[ E = mc^2 \\]\n\n$$ \\frac{a_1}{b_2} $$",
			opts: Options{Math: true},
			want: `<div class="math-block">E = mc^2</div><div class="math-block">\frac{a_1}{b_2}</div>`,
		},
		{
			name: "inline dollar math preserves underscores and backslashes",
			md:   "令 $\\alpha_1 + \\beta_2 = \\gamma$ 且 $x^2 > 0$",
			opts: Options{Math: true},
			want: `<p>令 <span class="math-inline">\alpha_1 + \beta_2 = \gamma</span> 且 <span class="math-inline">x^2 &gt; 0</span></p>`,
		},
		{
			name: "display math embedded inside paragraph",
			md:   "结果写为\\[r=a(z,t)\\]以及$$y=kx+b$$结束",
			opts: Options{Math: true},
			want: `<p>结果写为<span class="math-block">r=a(z,t)</span>以及<span class="math-block">y=kx+b</span>结束</p>`,
		},
		{
			name: "multiline dollar math with latex line breaks",
			md:   "$$\na &= 1 \\\\\nb &= 2\n$$",
			opts: Options{Math: true},
			want: `<div class="math-block">a &amp;= 1 \\` + "\n" + `b &amp;= 2</div>`,
		},
		{
			name: "code spans and fenced code stay literal",
			md:   "代码 `\\(z\\)` 和 `$x$`\n\n```\n\\[\nr=a(z,t)\n\\]\n```",
			opts: Options{Math: true},
			want: `<p>代码 <code>\(z\)</code> 和 <code>$x$</code></p><pre><code>\[` + "\n" + `r=a(z,t)` + "\n" + `\]` + "\n" + `</code></pre>`,
		},
		{
			name: "currency and escaped dollar stay plain text",
			md:   "价格 \\$5，区间 $10 and $20 不变",
			opts: Options{Math: true},
			want: `<p>价格 $5，区间 $10 and $20 不变</p>`,
		},
		{
			name: "default options preserve commonmark backslash escape",
			md:   "\\(z\\) and \\[x\\]",
			opts: Options{},
			want: `<p>(z) and [x]</p>`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Parse([]byte(tc.md), tc.opts)
			got := renderResults(t, res)
			if got != tc.want {
				t.Fatalf("\ngot:  %s\nwant: %s", got, tc.want)
			}
		})
	}
}
