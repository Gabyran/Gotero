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
func TestRichTablesColorsHRTasksEditable(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{
			name: "header and body table with alignment and inline marks",
			in: `<div data-schema-version="9"><table>
<thead><tr><th style="text-align: center">字段</th><th style="text-align: right">内容</th></tr></thead>
<tbody>
<tr><td style="text-align: center"><strong>标题</strong></td><td style="text-align: right">第一行<br>第二行</td></tr>
<tr><td style="text-align: center"><span style="color: #193c47">作者</span></td><td style="text-align: right"><em>张三</em></td></tr>
</tbody>
</table></div>`,
			want: []string{"<table>", "<thead>", "<th ", "<tbody>", "<strong>标题</strong>", "第一行<br>第二行", "color: #193c47"},
		},
		{
			name: "body-only Zotero table with border and collapse style",
			in: `<div data-schema-version="9"><table border="1" style="border-collapse: collapse; width: 100%;"><tbody><tr><td style="width: 30%;">项目</td><td style="width: 70%;">值</td></tr></tbody></table></div>`,
			want: []string{"<table>", "<tbody>", "<td>项目</td>", "<td>值</td>"},
		},
		{
			name: "text color background color mark and styled heading",
			in: `<div data-schema-version="9"><h1 style="color: #193c47; background-color: #eef9fd">文献阅读日志</h1>
<p><span style="color: #ff2020">红字</span> <span style="background-color: rgb(255, 243, 163)">高亮</span> <mark>标记</mark> <font color="blue">蓝字</font></p>
<hr>
<pre><code>fmt.Println("hi")</code></pre>
<ul><li><input type="checkbox" checked> 已完成</li><li><input type="checkbox"> 待办</li></ul>
</div>`,
			want: []string{"color: #193c47", "background-color: #eef9fd", "color: #ff2020", "background-color: #fff3a3", "color: #0000ff", "<hr>", "<pre>fmt.Println", `type="checkbox" checked`, `type="checkbox"`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := Parse(tc.in)
			if n.ReadOnly {
				t.Fatalf("opened read-only:\nIN:\n%s\nOUT:\n%s\nRAW_OUT:\n%s", Canon(tc.in), Canon(n.HTML(n.Text)), n.HTML(n.Text))
			}
			out := n.HTML(n.Text)
			again := Parse(out)
			if again.ReadOnly || again.HTML(again.Text) != out {
				t.Fatalf("second round trip not fixed point:\n1: %s\n2: %s", out, again.HTML(again.Text))
			}
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
		})
	}
}

func TestUnsupportedContentOpensReadOnly(t *testing.T) {
	for _, in := range []string{
		`<div data-schema-version="9"><table><tbody><tr><td colspan="2">merged</td></tr></tbody></table></div>`,
		`<div data-schema-version="9"><p><span class="highlight" data-annotation="%7B%7D" style="color: red">“texto”</span></p></div>`,
		`<div data-schema-version="9"><p dir="rtl">x</p></div>`,
		`<div data-schema-version="9"><ul><li><p>a</p><p>b</p></li></ul></div>`,
		`<div data-schema-version="9"><p style="padding: 8px; border-left: 3px solid #193c47">callout</p></div>`,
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
