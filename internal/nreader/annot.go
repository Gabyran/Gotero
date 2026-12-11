package nreader

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"gotero/internal/pdfapi"
)

const (
	TypeHighlight = "highlight"
	TypeUnderline = "underline"
	TypeNote      = "note"
	TypeImage     = "image"
	TypeInk       = "ink"
	TypeText      = "text"
)

var Colors = []string{
	"#ffd400",
	"#ff6666",
	"#5fb236",
	"#2ea8e5",
	"#a28ae5",
	"#e56eee",
	"#f19837",
	"#aaaaaa",
}

const DefaultColor = "#ffd400"

type Point struct {
	X float32
	Y float32
}

type Annotation struct {
	Key          string
	Type         string
	Text         string
	Comment      string
	Color        string
	AuthorName   string
	Page         int
	PageLabel    string
	SortIndex    string
	Rects        []pdfapi.Rect
	FontSize     float32
	Rotation     float32
	Paths        [][]Point
	Position     string
	Tags         []string
	DateAdded    string
	DateModified string
	External     bool
}

type Position struct {
	PageIndex int          `json:"pageIndex"`
	FontSize  float64      `json:"fontSize,omitempty"`
	Rotation  float64      `json:"rotation,omitempty"`
	Rects     [][4]float64 `json:"rects"`
}

type TextPos struct {
	Page     int
	Rects    []pdfapi.Rect
	FontSize float32
	Rotation float32
}

func ParseTextPosition(raw string, pageH float32) (TextPos, error) {
	var p Position
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			return TextPos{}, err
		}
	}
	rects := make([]pdfapi.Rect, 0, len(p.Rects))
	for _, r := range p.Rects {
		rects = append(rects, pdfapi.Rect{X0: float32(r[0]), Y0: float32(r[1]), X1: float32(r[2]), Y1: float32(r[3])})
	}
	return TextPos{Page: p.PageIndex, Rects: FromPDF(rects, pageH), FontSize: float32(p.FontSize), Rotation: float32(p.Rotation)}, nil
}

func PositionJSON(page int, rects []pdfapi.Rect, pageH float32) json.RawMessage {
	p := Position{PageIndex: page, Rects: make([][4]float64, 0, len(rects))}
	for _, r := range ToPDF(rects, pageH) {
		p.Rects = append(p.Rects, [4]float64{round2(r.X0), round2(r.Y0), round2(r.X1), round2(r.Y1)})
	}
	raw, _ := json.Marshal(p)
	return raw
}

func TextPositionJSON(page int, rects []pdfapi.Rect, pageH, fontSize, rotation float32) json.RawMessage {
	p := Position{PageIndex: page, FontSize: float64(fontSize), Rotation: float64(rotation), Rects: make([][4]float64, 0, len(rects))}
	for _, r := range ToPDF(rects, pageH) {
		p.Rects = append(p.Rects, [4]float64{round2(r.X0), round2(r.Y0), round2(r.X1), round2(r.Y1)})
	}
	raw, _ := json.Marshal(p)
	return raw
}

type InkPosition struct {
	PageIndex int         `json:"pageIndex"`
	Width     float64     `json:"width"`
	Paths     [][]float64 `json:"paths"`
}

func InkPositionJSON(page int, paths [][]Point, pageH float32) json.RawMessage {
	ip := InkPosition{PageIndex: page, Width: 0.5, Paths: make([][]float64, 0, len(paths))}
	for _, path := range paths {
		flat := make([]float64, 0, len(path)*2)
		for _, p := range path {
			flat = append(flat, round2(p.X), round2(pageH-p.Y))
		}
		ip.Paths = append(ip.Paths, flat)
	}
	raw, _ := json.Marshal(ip)
	return raw
}

func ParseInkPosition(raw string, pageH float32) (int, [][]Point, error) {
	var ip InkPosition
	if err := json.Unmarshal([]byte(raw), &ip); err != nil {
		return 0, nil, err
	}
	out := make([][]Point, 0, len(ip.Paths))
	for _, flat := range ip.Paths {
		path := make([]Point, 0, len(flat)/2)
		for i := 0; i+1 < len(flat); i += 2 {
			path = append(path, Point{X: float32(flat[i]), Y: pageH - float32(flat[i+1])})
		}
		out = append(out, path)
	}
	return ip.PageIndex, out, nil
}

func (a Annotation) InkBounds() pdfapi.Rect {
	var out pdfapi.Rect
	first := true
	for _, path := range a.Paths {
		for _, p := range path {
			r := pdfapi.Rect{X0: p.X, Y0: p.Y, X1: p.X, Y1: p.Y}
			if first {
				out = r
				first = false
			} else {
				out = out.Union(r)
			}
		}
	}
	return out
}

func ToPDF(rects []pdfapi.Rect, pageH float32) []pdfapi.Rect {
	out := make([]pdfapi.Rect, 0, len(rects))
	for _, r := range rects {
		out = append(out, pdfapi.Rect{X0: r.X0, Y0: pageH - r.Y1, X1: r.X1, Y1: pageH - r.Y0})
	}
	return out
}

func FromPDF(rects []pdfapi.Rect, pageH float32) []pdfapi.Rect {
	return ToPDF(rects, pageH)
}

func round2(f float32) float64 {
	return math.Round(float64(f)*100) / 100
}

func ParsePosition(raw string, pageH float32) (int, []pdfapi.Rect, error) {
	if raw == "" {
		return 0, nil, nil
	}
	var p Position
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return 0, nil, err
	}
	rects := make([]pdfapi.Rect, 0, len(p.Rects))
	for _, r := range p.Rects {
		rects = append(rects, pdfapi.Rect{X0: float32(r[0]), Y0: float32(r[1]), X1: float32(r[2]), Y1: float32(r[3])})
	}
	return p.PageIndex, FromPDF(rects, pageH), nil
}

func TopMostRect(rects []pdfapi.Rect) (pdfapi.Rect, bool) {
	if len(rects) == 0 {
		return pdfapi.Rect{}, false
	}
	sorted := append([]pdfapi.Rect(nil), rects...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].X1 > sorted[j].X1 })
	return sorted[0], true
}

func SortIndex(pageIndex, offset int, rects []pdfapi.Rect) string {
	top := float64(0)
	if r, ok := TopMostRect(rects); ok {
		top = float64(r.Y0)
		if top < 0 {
			top = 0
		}
	}
	return fmt.Sprintf("%05d|%06d|%05d", clampInt(pageIndex, 0, 99999), clampInt(offset, 0, 999999), int(math.Floor(top)))
}

func (a Annotation) SortIndexFor(offset int) string {
	if a.SortIndex != "" {
		return a.SortIndex
	}
	return SortIndex(a.Page, offset, a.Rects)
}

func (a Annotation) Bounds() pdfapi.Rect {
	if len(a.Rects) == 0 {
		return pdfapi.Rect{}
	}
	u := a.Rects[0]
	for _, r := range a.Rects[1:] {
		u = u.Union(r)
	}
	return u
}

func (t *TextLayer) OffsetOf(page int, rect pdfapi.Rect) int {
	if t == nil {
		return 0
	}
	p, ok := t.CachedPage(page)
	if !ok || len(p.Chars) == 0 {
		return 0
	}
	loc := p.Hit(rect.X0, rect.Y0+(rect.Y1-rect.Y0)/2)
	return loc.Offset
}

func (t *TextLayer) CachedPage(page int) (*PageText, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p, ok := t.pages[page]
	return p, ok
}

func (a Annotation) Valid() bool {
	switch a.Type {
	case TypeHighlight, TypeUnderline, TypeNote, TypeImage, TypeInk, TypeText:
		return true
	}
	return false
}

func ColorHex(c string) string {
	if c == "" {
		return DefaultColor
	}
	return c
}
