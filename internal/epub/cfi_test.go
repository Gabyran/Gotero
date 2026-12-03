package epub

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func expectCFI(t *testing.T, s string) CFI {
	t.Helper()
	c, err := ParseCFI(s)
	if err != nil {
		t.Fatalf("ParseCFI(%q): %v", s, err)
	}
	return c
}

func TestParseCFIRoundTrip(t *testing.T) {
	cases := []string{
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1:3)",
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05],/2/1:1,/3:4)",
		"epubcfi(/6/4[chap01ref]!/4[body01]/10[para05]/2/1,:0,:4)",
		"epubcfi(/6/4[chap^[01^]]!/4[body^,01]/10[para05]/2/1:3[note^,x])",
		"epubcfi(/6/2!/4/2/1:0)",
	}
	for _, s := range cases {
		if got := expectCFI(t, s).String(); got != s {
			t.Errorf("round trip %q -> %q", s, got)
		}
	}
	c := expectCFI(t, cases[1])
	if !c.IsRange() || c.Start == nil || c.End == nil {
		t.Fatalf("expected range: %#v", c)
	}
	if c.Start.Terminal.Offset != 1 || c.End.Terminal.Offset != 4 {
		t.Fatalf("range terminals = %#v %#v", c.Start.Terminal, c.End.Terminal)
	}
	if _, err := ParseCFI("/6/4!/4/2"); err == nil {
		t.Fatal("expected wrapper error")
	}
	if _, err := ParseCFI("epubcfi(/6/4!/4/2:3:4)"); err == nil {
		t.Fatal("expected terminal error")
	}
}

func TestCompareCFI(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"epubcfi(/6/4!/4/2/1:1)", "epubcfi(/6/4!/4/2/1:3)", -1},
		{"epubcfi(/6/4!/4/2/1:3)", "epubcfi(/6/4!/4/2/1:1)", 1},
		{"epubcfi(/6/4!/4/2/1:3)", "epubcfi(/6/4!/4/2/1:3)", 0},
		{"epubcfi(/6/2!/4/2/1:9)", "epubcfi(/6/4!/4/2/1:1)", -1},
		{"epubcfi(/6/4!/4/2)", "epubcfi(/6/4!/4/2/1:0)", -1},
		{"epubcfi(/6/4!/4/2/1,:0,:4)", "epubcfi(/6/4!/4/2/1:2)", -1},
		{"epubcfi(/6/4!/4/2/1:9)", "epubcfi(/6/4!/4/2/1,:0,:4)", 1},
	}
	for _, c := range cases {
		if got := CompareCFI(expectCFI(t, c.a), expectCFI(t, c.b)); got != c.want {
			t.Errorf("CompareCFI(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func findTextNode(n *html.Node, sub string) *html.Node {
	if n.Type == html.TextNode && strings.Contains(n.Data, sub) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findTextNode(c, sub); found != nil {
			return found
		}
	}
	return nil
}

func TestCFIFromPositionRoundTrip(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	doc, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	text := findTextNode(doc, "中文内容")
	if text == nil {
		t.Fatal("text node not found")
	}
	cfi := b.CFIFromPosition(0, doc, text, 5)
	want := "epubcfi(/6/2!/4/4/1:5)"
	if cfi != want {
		t.Fatalf("cfi = %q, want %q", cfi, want)
	}
	index, start, end, err := b.ResolveCFI(cfi)
	if err != nil {
		t.Fatal(err)
	}
	if index != 0 || start.Node != text || start.Offset != 5 || end.Node != text || end.Offset != 5 {
		t.Fatalf("resolved = %d %#v %#v", index, start, end)
	}
}

func TestCFIUTF16Offset(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	doc, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	text := findTextNode(doc, "a😀b")
	if text == nil {
		t.Fatal("emoji text not found")
	}
	cfi := b.CFIFromPosition(0, doc, text, 3)
	if !strings.HasSuffix(cfi, "/1:3)") {
		t.Fatalf("cfi = %q", cfi)
	}
	_, start, _, err := b.ResolveCFI(cfi)
	if err != nil {
		t.Fatal(err)
	}
	if start.Node != text || start.Offset != 3 {
		t.Fatalf("resolved = %#v", start)
	}
	if got := utf16ToRuneOffset("a😀b", 3); got != 2 {
		t.Fatalf("rune offset = %d", got)
	}
	if got := runeToUTF16Offset("a😀b", 2); got != 3 {
		t.Fatalf("utf16 offset = %d", got)
	}
}

func TestCFIElementWithID(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	doc, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	para := findElementByID(doc, "para05")
	if para == nil {
		t.Fatal("paragraph not found")
	}
	cfi := b.CFIFromPosition(0, doc, para, 0)
	want := "epubcfi(/6/2!/4/4)"
	if cfi != want {
		t.Fatalf("cfi = %q, want %q", cfi, want)
	}
	index, start, _, err := b.ResolveCFI(cfi)
	if err != nil {
		t.Fatal(err)
	}
	if index != 0 || start.Node != para || start.Offset != 0 {
		t.Fatalf("resolved = %d %#v", index, start)
	}
	asserted := expectCFI(t, "epubcfi(/6/2[chap01ref]!/4/4[para05]/1:5)")
	text := findTextNode(doc, "中文内容")
	_, start, _, err = b.ResolveCFI(asserted.String())
	if err != nil {
		t.Fatal(err)
	}
	if start.Node != text || start.Offset != 5 {
		t.Fatalf("assertion resolved = %#v", start)
	}
}

func TestCFIRangeWithinText(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	doc, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	text := findTextNode(doc, "中文内容")
	if text == nil {
		t.Fatal("text node not found")
	}
	cfi := b.CFIFromRange(0, doc, text, 0, text, 2)
	want := "epubcfi(/6/2!/4/4/1,:0,:2)"
	if cfi != want {
		t.Fatalf("cfi = %q, want %q", cfi, want)
	}
	_, start, end, err := b.ResolveCFI(cfi)
	if err != nil {
		t.Fatal(err)
	}
	if start.Node != text || start.Offset != 0 || end.Node != text || end.Offset != 2 {
		t.Fatalf("resolved = %#v %#v", start, end)
	}
}

func TestCFIRangeAcrossParagraphs(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	doc, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	first := findTextNode(doc, "中文内容")
	second := findTextNode(doc, "a😀b")
	if first == nil || second == nil {
		t.Fatal("text nodes not found")
	}
	cfi := b.CFIFromRange(0, doc, first, 0, second, 2)
	want := "epubcfi(/6/2!/4,/4/1:0,/6/1:2)"
	if cfi != want {
		t.Fatalf("cfi = %q, want %q", cfi, want)
	}
	_, start, end, err := b.ResolveCFI(cfi)
	if err != nil {
		t.Fatal(err)
	}
	if start.Node != first || start.Offset != 0 || end.Node != second || end.Offset != 2 {
		t.Fatalf("resolved = %#v %#v", start, end)
	}
}

func TestCFIAdjacentTextNodes(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	htmlNode := &html.Node{Type: html.ElementNode, Data: "html"}
	body := &html.Node{Type: html.ElementNode, Data: "body"}
	doc := &html.Node{Type: html.DocumentNode}
	doc.AppendChild(htmlNode)
	htmlNode.AppendChild(body)
	t1 := &html.Node{Type: html.TextNode, Data: "你"}
	t2 := &html.Node{Type: html.TextNode, Data: "好世"}
	t3 := &html.Node{Type: html.TextNode, Data: "界"}
	body.AppendChild(t1)
	body.AppendChild(t2)
	body.AppendChild(t3)
	cfi := b.CFIFromPosition(0, doc, t2, 1)
	want := "epubcfi(/6/2!/2/1:2)"
	if cfi != want {
		t.Fatalf("cfi = %q, want %q", cfi, want)
	}
	parsed := expectCFI(t, cfi)
	pos, err := resolveCFIPath(htmlNode, parsed.Path.Steps, parsed.Path.Terminal, false)
	if err != nil {
		t.Fatal(err)
	}
	if pos.Node != t2 || pos.Offset != 1 {
		t.Fatalf("resolved = %#v", pos)
	}
	rangeCFI := b.CFIFromRange(0, doc, t1, 0, t3, 1)
	wantRange := "epubcfi(/6/2!/2/1,:0,:4)"
	if rangeCFI != wantRange {
		t.Fatalf("range cfi = %q, want %q", rangeCFI, wantRange)
	}
	parsedRange := expectCFI(t, rangeCFI)
	endSteps := append(append([]CFIStep(nil), parsedRange.Path.Steps...), parsedRange.End.Steps...)
	end, err := resolveCFIPath(htmlNode, endSteps, parsedRange.End.Terminal, true)
	if err != nil {
		t.Fatal(err)
	}
	if end.Node != t3 || end.Offset != 1 {
		t.Fatalf("range end = %#v", end)
	}
}

func TestSortIndex(t *testing.T) {
	cases := []struct {
		spine, offset int
		want          string
	}{
		{0, 0, "00000|00000000"},
		{3, 12345, "00003|00012345"},
		{12, 9, "00012|00000009"},
		{-1, -5, "00000|00000000"},
	}
	for _, c := range cases {
		if got := SortIndex(c.spine, c.offset); got != c.want {
			t.Errorf("SortIndex(%d, %d) = %q, want %q", c.spine, c.offset, got, c.want)
		}
	}
}

func TestResolveCFIElementOffset(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	doc, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	text := findTextNode(doc, "中文内容")
	_, start, _, err := b.ResolveCFI("epubcfi(/6/2!/4/4:5)")
	if err != nil {
		t.Fatal(err)
	}
	if start.Node != text || start.Offset != 5 {
		t.Fatalf("element offset = %#v", start)
	}
	_, start, _, err = b.ResolveCFI("epubcfi(/6/2!/4/4:100)")
	if err != nil {
		t.Fatal(err)
	}
	want := utf16Len(text.Data)
	if start.Node != text || start.Offset != want {
		t.Fatalf("clamped element offset = %#v, want %d", start, want)
	}
}

func TestResolveCFIRangeElementEnd(t *testing.T) {
	b := bookFromFiles(t, epub3Files())
	doc, err := b.Document(0)
	if err != nil {
		t.Fatal(err)
	}
	first := findTextNode(doc, "中文内容")
	second := findTextNode(doc, "a😀b")
	_, start, end, err := b.ResolveCFI("epubcfi(/6/2!/4,/4/1:0,/6)")
	if err != nil {
		t.Fatal(err)
	}
	if start.Node != first || start.Offset != 0 {
		t.Fatalf("range start = %#v", start)
	}
	if end.Node != second || end.Offset != utf16Len(second.Data) {
		t.Fatalf("range end = %#v", end)
	}
	_, _, end, err = b.ResolveCFI("epubcfi(/6/2!/4,/4/1:0,/6:2)")
	if err != nil {
		t.Fatal(err)
	}
	if end.Node != second || end.Offset != 2 {
		t.Fatalf("range end with offset = %#v", end)
	}
}
