package pdfreflow

import (
	"strings"
	"testing"

	"gotero/internal/pdfapi"
)

func ocrLine(x0, x1, y, size float32, text string) Line {
	return Line{
		Text: text,
		Size: size,
		OCR:  true,
		Rect: pdfapi.Rect{X0: x0, Y0: y, X1: x1, Y1: y + size},
	}
}

func ocrBodyPage(lines ...Line) Page {
	return Page{W: 600, H: 800, Lines: lines}
}

func ocrBodyProse(startY float32) []Line {
	texts := []string{
		"Hold the deck squared in dealing grip while keeping the fingers",
		"relaxed along the outer right edge of the packet for natural cover.",
		"The spectator names any small number and watches the top packet",
		"as the cards are counted cleanly onto the table without hesitation.",
		"Every movement matches the ordinary rhythm of dealing from the top",
		"so that nothing draws attention away from the final revelation.",
	}
	out := make([]Line, 0, len(texts))
	y := startY
	for i, s := range texts {
		x1 := float32(534)
		if i == 1 || i == 3 || i == 5 {
			x1 = 440
		}
		sz := float32(10.4)
		if i%2 == 1 {
			sz = 10.8
		}
		out = append(out, ocrLine(60, x1, y, sz, s))
		y += 16
	}
	return out
}

func TestBuildTOCSplitColumnsSameY(t *testing.T) {
	toc := ocrBodyPage(
		ocrLine(240, 350, 70, 16, "CONTENTS"),
		ocrLine(100, 180, 120, 12, "Preface"),
		ocrLine(460, 478, 121.5, 12, "\u0456x"),
		ocrLine(100, 260, 145, 12, "Part One: Fundamentals"),
		ocrLine(462, 474, 146, 12, "1"),
		ocrLine(120, 230, 170, 12, "Basic Handling"),
		ocrLine(460, 478, 169, 12, "15"),
		ocrLine(100, 245, 195, 12, "Oil Strike"),
		ocrLine(460, 478, 196, 12, "45"),
		ocrLine(100, 255, 220, 12, "Traveling Together"),
		ocrLine(458, 480, 221, 12, "91"),
	)
	body := ocrBodyPage(ocrBodyProse(100)...)
	res := Build([]Page{toc, body})
	var tocBlk *Block
	for i := range res.Blocks {
		if res.Blocks[i].Kind == TOC {
			tocBlk = &res.Blocks[i]
			break
		}
	}
	if tocBlk == nil {
		t.Fatalf("printed TOC page with split same-Y columns not detected as TOC: %#v", res.Blocks)
	}
	if len(tocBlk.Rows) != 5 {
		t.Fatalf("TOC rows = %#v, want 5 rows", tocBlk.Rows)
	}
	want := [][2]string{
		{"Preface", "ix"},
		{"Part One: Fundamentals", "1"},
		{"Basic Handling", "15"},
		{"Oil Strike", "45"},
		{"Traveling Together", "91"},
	}
	for i, w := range want {
		if tocBlk.Rows[i][0] != w[0] || tocBlk.Rows[i][1] != w[1] {
			t.Errorf("row %d = %#v, want %v", i, tocBlk.Rows[i], w)
		}
	}
}

func TestBuildOCRWatermarkFilteredFromHeadings(t *testing.T) {
	pages := make([]Page, 6)
	for i := range pages {
		var ls []Line
		if i == 2 {
			ls = append(ls, ocrLine(140, 360, 100, 18, "Chapter Two: Sleights"))
		}
		ls = append(ls, ocrBodyProse(150)...)
		if i == 1 || i == 4 {
			ls = append(ls, ocrLine(220, 360, 400, 16, "example.com"))
		}
		wm := "The Best Magic Site"
		if i == 3 {
			wm = "The Best Maglc Site"
		}
		ls = append(ls, ocrLine(180, 410, 660, 16.5, wm))
		pages[i] = ocrBodyPage(ls...)
	}
	res := Build(pages)
	var headings []string
	for _, b := range res.Blocks {
		if b.Kind == Heading {
			headings = append(headings, b.Text)
		}
	}
	if len(headings) != 1 || headings[0] != "Chapter Two: Sleights" {
		t.Fatalf("headings = %#v, want only Chapter Two: Sleights", headings)
	}
	if strings.Contains(strings.ToLower(res.Title), "magic site") || strings.Contains(strings.ToLower(res.Title), "example.com") {
		t.Fatalf("watermark hijacked title: %q", res.Title)
	}
}

func TestBuildOCRLongProseAndWrappedLinesNotHeadings(t *testing.T) {
	p0 := ocrBodyPage(ocrBodyProse(100)...)
	p1Lines := []Line{
		ocrLine(150, 310, 90, 18, "Basic Handling"),
		ocrLine(60, 535, 140, 16.5, "When the spectator returns the chosen card to the center of the deck cleanly."),
		ocrLine(60, 530, 185, 15.5, "Hold the packet lightly in your left hand while preparing to"),
		ocrLine(60, 420, 206, 10.5, "execute the turnover smoothly on the next beat."),
		ocrLine(60, 536, 250, 15.0, "Place the top card quietly onto the table surface"),
	}
	p1Lines = append(p1Lines, ocrBodyProse(300)...)
	p1 := ocrBodyPage(p1Lines...)
	p2 := ocrBodyPage(ocrBodyProse(100)...)

	res := Build([]Page{p0, p1, p2})
	var headings []string
	for _, b := range res.Blocks {
		if b.Kind == Heading {
			headings = append(headings, b.Text)
		}
	}
	if len(headings) != 1 || headings[0] != "Basic Handling" {
		t.Fatalf("headings = %#v, want only Basic Handling", headings)
	}
}

func TestBuildOCRNoiseHeadersAndForeignScriptNotHeadings(t *testing.T) {
	p0 := ocrBodyPage(ocrBodyProse(100)...)
	p1Lines := []Line{
		ocrLine(150, 270, 95, 18, "Oil Strike"),
		ocrLine(60, 180, 145, 17, "82 TITLE"),
		ocrLine(200, 230, 185, 17, "x7"),
		ocrLine(200, 235, 225, 17, "AB"),
		ocrLine(200, 250, 265, 17, "\u0639\u0631\u0628"),
		ocrLine(200, 245, 305, 17, "\ud55c\uae00"),
	}
	p1Lines = append(p1Lines, ocrBodyProse(360)...)
	p1 := ocrBodyPage(p1Lines...)
	p2 := ocrBodyPage(ocrBodyProse(100)...)

	res := Build([]Page{p0, p1, p2})
	var headings []string
	for _, b := range res.Blocks {
		if b.Kind == Heading {
			headings = append(headings, b.Text)
		}
	}
	if len(headings) != 1 || headings[0] != "Oil Strike" {
		t.Fatalf("headings = %#v, want only Oil Strike", headings)
	}
}
