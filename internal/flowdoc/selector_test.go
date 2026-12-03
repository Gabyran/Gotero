package flowdoc

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func allElements(n *html.Node) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode {
				out = append(out, c)
				walk(c)
			}
		}
	}
	walk(n)
	return out
}

func TestSelectorRoundtrip(t *testing.T) {
	src := `<html><body>
<div id="main">
<section class="s"><h2>H</h2><p>one</p><p>two <em>e</em></p></section>
<ul><li>a</li><li>b</li></ul>
<table><tr><td>c</td><td>d</td></tr></table>
<div><span>x</span><span>y</span></div>
</div></body></html>`
	d := mustParse(t, src, Options{})
	body := rootOf(d)
	els := allElements(body)
	if len(els) < 10 {
		t.Fatalf("elements = %d", len(els))
	}
	for _, el := range els {
		sel := SelectorFor(body, el)
		if sel == "" {
			t.Fatalf("no selector for <%s>", el.Data)
		}
		got := QuerySelector(body, sel)
		if got != el {
			t.Fatalf("selector %q matched %v, want %s", sel, got, el.Data)
		}
		if all := QuerySelectorAll(body, sel); len(all) != 1 {
			t.Fatalf("selector %q matched %d nodes", sel, len(all))
		}
	}
}

func TestSelectorIDAndAdjacent(t *testing.T) {
	src := `<html><body><div id="a">1</div><p>2</p><div id="1x">3</div><p>4</p></body></html>`
	d := mustParse(t, src, Options{})
	body := rootOf(d)
	els := allElements(body)
	byText := map[string]*html.Node{}
	for _, el := range els {
		if t := textOfNode(el); t != "" {
			byText[t] = el
		}
	}
	for _, key := range []string{"2", "4"} {
		el := byText[key]
		sel := SelectorFor(body, el)
		if got := QuerySelector(body, sel); got != el {
			t.Fatalf("selector %q for %s matched %v", sel, key, got)
		}
	}
	digit := byText["3"]
	sel := SelectorFor(body, digit)
	if got := QuerySelector(body, sel); got != digit {
		t.Fatalf("digit id selector %q matched %v", sel, got)
	}
	if QuerySelector(body, "#a + p") == nil {
		t.Fatal("adjacent selector not supported")
	}
	if QuerySelector(body, "#1x") != digit {
		t.Fatal("escaped id not supported")
	}
}

func textOfNode(n *html.Node) string {
	var b []byte
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b = append(b, c.Data...)
		}
	}
	return string(b)
}

func TestReaderSelectorForms(t *testing.T) {
	src := `<html><body><div id="m"><p class="a">1</p><p>2</p><p>3</p></div></body></html>`
	d := mustParse(t, src, Options{})
	body := rootOf(d)
	cases := []string{
		"body > div > p:first-child",
		"#m > p:nth-child(2)",
		"#m p:last-of-type",
		"div p:first-of-type",
		".a",
		"*",
	}
	for _, sel := range cases {
		if QuerySelector(body, sel) == nil {
			t.Fatalf("selector %q did not match", sel)
		}
	}
	if got := QuerySelector(body, "#m > p:nth-child(2)"); textOfNode(got) != "2" {
		t.Fatalf("nth-child = %q", textOfNode(got))
	}
}

func TestRangeFromZoteroJSON(t *testing.T) {
	src := `<html><body><div id="m"><p>Hello <b>world</b> again</p><p>Second</p></div></body></html>`
	d := mustParse(t, src, Options{})
	body := rootOf(d)
	got, err := d.RangeFromSelector(body, []byte(`{"type":"CssSelector","value":"#m > p:first-child","refinedBy":{"type":"TextPositionSelector","start":6,"end":11}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s := d.slice(got.Start, got.End); s != "world" {
		t.Fatalf("range = %v %q", got, s)
	}
	if got != (Range{6, 11}) {
		t.Fatalf("range = %v", got)
	}
	full, err := d.RangeFromSelector(body, []byte(`{"type":"CssSelector","value":"#m > p:nth-child(2)"}`))
	if err != nil {
		t.Fatal(err)
	}
	if s := d.slice(full.Start, full.End); s != "Second" {
		t.Fatalf("full = %v %q", full, s)
	}
}

func TestSelectorFromRangeAcrossBlocks(t *testing.T) {
	d := mustParse(t, `<html><body><article><p>alpha</p><p>beta</p></article></body></html>`, Options{})
	body := rootOf(d)
	data, err := d.SelectorFromRange(body, Range{0, 10})
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.RangeFromSelector(body, data)
	if err != nil {
		t.Fatal(err)
	}
	if got != (Range{0, 10}) {
		t.Fatalf("range = %v via %s", got, data)
	}
}

func TestReadableMode(t *testing.T) {
	src := `<html><body>
<nav>menu</nav><header>masthead</header>
<article><h1>Title</h1><p>body <span class="share">share</span></p>
<div id="comments"><p>comment</p></div>
<div role="navigation">rolenav</div><div aria-hidden="true">ariadden</div>
<footer>foot</footer></article>
<aside>side</aside><footer>page foot</footer>
</body></html>`
	d := mustParse(t, src, Options{Readable: true})
	if len(d.Blocks) != 2 {
		t.Fatalf("blocks = %d: %+v", len(d.Blocks), d.Blocks)
	}
	if d.Blocks[0].Kind != KindHeading || textOfSpans(d.Blocks[0].Spans) != "Title" {
		t.Fatalf("heading = %+v", d.Blocks[0])
	}
	if got := textOfSpans(d.Blocks[1].Spans); got != "body" {
		t.Fatalf("para = %q", got)
	}
	var visible strings.Builder
	for _, blk := range d.Blocks {
		visible.WriteString(blk.Text())
		visible.WriteByte('\n')
	}
	for _, bad := range []string{"menu", "masthead", "share", "comment", "side", "page foot", "rolenav", "ariadden"} {
		if strings.Contains(visible.String(), bad) {
			t.Fatalf("readable blocks %q contain %q", visible.String(), bad)
		}
		if !strings.Contains(d.Text(), bad) {
			t.Fatalf("full text %q lost %q", d.Text(), bad)
		}
	}
}

func TestReadableWithoutArticle(t *testing.T) {
	src := `<html><body><h1>Hi</h1><p>text</p><nav>menu</nav><div class="advert">buy</div></body></html>`
	d := mustParse(t, src, Options{Readable: true})
	var visible strings.Builder
	for _, blk := range d.Blocks {
		visible.WriteString(blk.Text())
		visible.WriteByte('\n')
	}
	if got := strings.TrimSuffix(visible.String(), "\n"); got != "Hi\ntext" {
		t.Fatalf("blocks = %q", got)
	}
	if !strings.Contains(d.Text(), "menu") {
		t.Fatalf("full text = %q", d.Text())
	}
	plain := mustParse(t, src, Options{})
	if !strings.Contains(plain.Text(), "menu") {
		t.Fatalf("non-readable text = %q", plain.Text())
	}
}
