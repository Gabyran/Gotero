package note

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func TestRoundTripKeepsZoteroFormatting(t *testing.T) {
	in := `<div data-schema-version="9"><h1>标题</h1>
<p>普通 <strong>粗体</strong> <em>斜体</em> <u>下划线</u> <span style="text-decoration: line-through">删除</span> x<sup>2</sup> H<sub>2</sub>O <a href="https://example.org/a?b=1&amp;c=2" rel="noopener noreferrer nofollow">链接</a> <code>code</code></p>
<h2>二级</h2>
<ul>
<li>
一
</li>
<li>
<p>二</p>
<ul>
<li>
二点一
</li>
</ul>
</li>
</ul>
<ol>
<li>
甲
</li>
</ol>
<blockquote>
<p>引用<strong><em>重</em></strong></p>
</blockquote>
<p style="text-align: center">居中</p>
<p></p>
<p>第一行<br>第二行</p>
<p>空&nbsp;&nbsp;格 &amp; &lt;tag&gt;</p>
<pre>a := 1
b := 2</pre>
<p></p>
</div>`
	n := Parse(in)
	if n.ReadOnly {
		t.Fatalf("plain Zotero note opened read-only:\n%s\n%s", Canon(in), Canon(n.HTML(n.Text)))
	}
	out := n.HTML(n.Text)
	if Canon(out) != Canon(in) {
		t.Fatalf("round trip changed the note:\n%s\n---\n%s", Canon(in), Canon(out))
	}
	if Parse(out).HTML(Parse(out).Text) != out {
		t.Fatal("second round trip differs")
	}
	for _, want := range []string{
		`<div data-schema-version="9"><h1>标题</h1>` + "\n",
		`<strong>粗体</strong>`, `<em>斜体</em>`, `<u>下划线</u>`, `<span style="text-decoration: line-through">删除</span>`,
		`x<sup>2</sup>`, `H<sub>2</sub>O`, `<a href="https://example.org/a?b=1&amp;c=2" rel="noopener noreferrer nofollow">链接</a>`, `<code>code</code>`,
		"<ul>\n<li>\n一\n</li>\n<li>\n<p>二</p>\n<ul>\n<li>\n二点一\n</li>\n</ul>\n</li>\n</ul>\n",
		"<ol>\n<li>\n甲\n</li>\n</ol>\n",
		"<blockquote>\n<p>引用<strong><em>重</em></strong></p>\n</blockquote>\n",
		`<p style="text-align: center">居中</p>`, "<p></p>\n", `<p>第一行<br>第二行</p>`, `空&nbsp;&nbsp;格 &amp; &lt;tag&gt;`,
		"<pre>a := 1\nb := 2</pre>\n<p></p>\n</div>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
func TestUnsupportedContentOpensReadOnly(t *testing.T) {
	for _, in := range []string{
		`<div data-schema-version="9"><table><tbody><tr><td>a</td></tr></tbody></table></div>`,
		`<div data-schema-version="9"><p><span style="color: #ff2020">红字</span></p></div>`,
		`<div data-schema-version="9"><p><span class="highlight" data-annotation="%7B%7D" style="color: red">“texto”</span></p></div>`,
		`<div data-schema-version="9"><p><a href="https://x.org"><span class="highlight" data-annotation="%7B%7D">“texto”</span></a></p></div>`,
		`<div data-schema-version="9"><p dir="rtl">x</p></div>`,
		`<div data-schema-version="9"><ul><li><p>a</p><p>b</p></li></ul></div>`,
	} {
		if n := Parse(in); !n.ReadOnly || n.Newer {
			t.Errorf("not read-only: %s", in)
		}
	}
	n := Parse(`<div data-schema-version="99"><p>x</p></div>`)
	if !n.ReadOnly || !n.Newer {
		t.Error("note of a newer schema is editable")
	}
}
func TestNewAndEmptyNotes(t *testing.T) {
	n := Parse("")
	if n.ReadOnly || n.Text.Len() != 0 {
		t.Fatalf("empty note: %+v", n)
	}
	if got := n.HTML(richtext.Text{}); got != "" {
		t.Errorf("empty text gives %q", got)
	}
	if got := n.HTML(richtext.NewText("")); got != "" {
		t.Errorf("empty paragraph gives %q", got)
	}
	got := n.HTML(richtext.TextOf(
		richtext.Paragraph{Style: richtext.ParagraphStyle{Heading: 2}, Runs: []richtext.Run{{Text: "读书笔记"}}},
		richtext.Paragraph{Style: richtext.ParagraphStyle{Align: ui.End}, Runs: []richtext.Run{{Text: "e\u0301"}}},
	))
	want := `<div data-schema-version="9"><h2>读书笔记</h2>` + "\n" + `<p style="text-align: right">é</p>` + "\n</div>"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
