package flowdoc

import (
	"errors"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

var ErrOutsideContent = errors.New("flowdoc: range outside readable content")

type Kind int

const (
	KindParagraph Kind = iota
	KindHeading
	KindListItem
	KindQuote
	KindPre
	KindImage
	KindRule
	KindTableRow
	KindCaption
)

type Options struct {
	LoadResource func(href string) ([]byte, error)
	Readable     bool
}

type Image struct {
	Src    string
	Alt    string
	Width  int
	Height int
	Inline bool
	Node   *html.Node

	hidden      bool
	hasVisible  bool
	hiddenImage *Image
}

type Span struct {
	Text       string
	Bold       bool
	Italic     bool
	Underline  bool
	Strike     bool
	Code       bool
	Sup        bool
	Sub        bool
	SmallCaps  bool
	Scale      float32
	Color      string
	Background string
	Href       string
	Image      *Image
	Footnote   bool
	Start      int
	Node       *html.Node
	NodeOffset int
}

type Block struct {
	Kind            Kind
	Level           int
	Depth           int
	Marker          string
	Align           string
	Indent          float32
	FirstLineIndent float32
	Spans           []Span
	Cells           [][]Span
	CellAlign       []string
	CellRowspan     []int
	Header          bool
	BreakBefore     bool
	RTL             bool
	Image           *Image
	IDs             []string
	Start           int
	End             int
	Node            *html.Node

	hidden      bool
	hasVisible  bool
	hiddenImage *Image
}

type Doc struct {
	Title  string
	Blocks []Block
	RTL    bool

	root      *html.Node
	text      string
	pieces    []piece
	nodes     map[*html.Node]*textNode
	blockIDs  map[string]int
	images    []*Image
	imageAt   map[*html.Node]int
	imageNode map[int]*html.Node
	readable  bool
}

type Range struct {
	Start int
	End   int
}

func (b Block) Text() string {
	if b.Cells != nil {
		parts := make([]string, len(b.Cells))
		for i, cell := range b.Cells {
			parts[i] = textOfSpans(cell)
		}
		return strings.Join(parts, "\t")
	}
	return textOfSpans(b.Spans)
}

func (d *Doc) Images() []*Image {
	if d == nil {
		return nil
	}
	out := make([]*Image, len(d.images))
	copy(out, d.images)
	return out
}

func (d *Doc) FootnoteText(href string) (string, bool) {
	if d == nil {
		return "", false
	}
	id := strings.TrimSpace(href)
	if i := strings.LastIndexByte(id, '#'); i >= 0 {
		id = id[i+1:]
	}
	if id == "" {
		return "", false
	}
	i := d.BlockByID(id)
	if i < 0 || i >= len(d.Blocks) {
		return "", false
	}
	return strings.TrimSpace(d.Blocks[i].Text()), true
}

func (d *Doc) Text() string {
	if d == nil {
		return ""
	}
	return d.text
}

func (d *Doc) BlockAt(offset int) int {
	if d == nil || len(d.Blocks) == 0 {
		return -1
	}
	if offset < 0 {
		offset = 0
	}
	i := sort.Search(len(d.Blocks), func(i int) bool {
		return d.Blocks[i].Start > offset
	})
	if i == 0 {
		return 0
	}
	return i - 1
}

func (d *Doc) BlockByID(id string) int {
	if d == nil {
		return -1
	}
	if i, ok := d.blockIDs[id]; ok {
		return i
	}
	return -1
}

func (d *Doc) Find(query string, caseSensitive, wholeWord bool) []Range {
	if d == nil || query == "" {
		return nil
	}
	text := d.text
	src := []rune(text)
	pat := []rune(query)
	if !caseSensitive {
		src = foldRunes(src)
		pat = foldRunes(pat)
	}
	if len(pat) == 0 || len(src) < len(pat) {
		return nil
	}
	u16 := make([]int, len(src)+1)
	for i, r := range src {
		u16[i+1] = u16[i] + utf16LenRune(r)
	}
	var out []Range
	for i := 0; i+len(pat) <= len(src); {
		match := true
		for j := range pat {
			if src[i+j] != pat[j] {
				match = false
				break
			}
		}
		if match {
			okStart := wholeWord == false || wordBoundary(src, i, i+len(pat))
			if okStart && !strings.Contains(string(src[i:i+len(pat)]), "\n") {
				out = append(out, Range{Start: u16[i], End: u16[i+len(pat)]})
			}
			i += len(pat)
		} else {
			i++
		}
	}
	return out
}

func foldRunes(rs []rune) []rune {
	out := make([]rune, len(rs))
	for i, r := range rs {
		out[i] = unicode.ToLower(r)
	}
	return out
}

func wordBoundary(rs []rune, start, end int) bool {
	if start > 0 && isWordRune(rs[start-1]) {
		return false
	}
	if end < len(rs) && isWordRune(rs[end]) {
		return false
	}
	return true
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// NewDirect constructs an indexed Doc directly from structured blocks without
// serializing to HTML and parsing back through net/html.
func NewDirect(title string, blocks []Block) *Doc {
	d := &Doc{
		Title:    title,
		Blocks:   blocks,
		blockIDs: make(map[string]int, len(blocks)),
	}
	var buf strings.Builder
	pos := 0
	for i := range d.Blocks {
		blk := &d.Blocks[i]
		blk.Start = pos
		for _, id := range blk.IDs {
			if id != "" {
				if _, exists := d.blockIDs[id]; !exists {
					d.blockIDs[id] = i
				}
			}
		}
		if blk.Image != nil {
			d.images = append(d.images, blk.Image)
		}
		if blk.Cells != nil {
			for ci := range blk.Cells {
				if ci > 0 {
					buf.WriteByte('\t')
					pos++
				}
				for si := range blk.Cells[ci] {
					sp := &blk.Cells[ci][si]
					sp.Start = pos
					if sp.Image != nil {
						d.images = append(d.images, sp.Image)
					}
					if sp.Text != "" {
						buf.WriteString(sp.Text)
						pos += utf16Len(sp.Text)
					}
				}
			}
		} else {
			for si := range blk.Spans {
				sp := &blk.Spans[si]
				sp.Start = pos
				if sp.Image != nil {
					d.images = append(d.images, sp.Image)
				}
				if sp.Text != "" {
					buf.WriteString(sp.Text)
					pos += utf16Len(sp.Text)
				}
			}
		}
		blk.End = pos
		buf.WriteByte('\n')
		pos++
	}
	d.text = buf.String()
	return d
}

