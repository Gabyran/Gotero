package zotero

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

type Position struct {
	PageIndex     int         `json:"pageIndex"`
	Rects         [][]float64 `json:"rects,omitempty"`
	NextPageRects [][]float64 `json:"nextPageRects,omitempty"`
	Paths         [][]float64 `json:"paths,omitempty"`
	Width         float64     `json:"width,omitempty"`
	Rotation      float64     `json:"rotation,omitempty"`
	FontSize      float64     `json:"fontSize,omitempty"`
}

type Annotation struct {
	ID           string   `json:"id,omitempty"`
	Type         string   `json:"type"`
	Position     Position `json:"position"`
	DateModified string   `json:"dateModified"`
	AuthorName   string   `json:"authorName"`
	Comment      string   `json:"comment"`
	Color        string   `json:"color"`
	Tags         []string `json:"tags"`
	Transferable bool     `json:"transferable"`
	PageLabel    string   `json:"pageLabel,omitempty"`
	Text         string   `json:"text,omitempty"`
	SortIndex    string   `json:"sortIndex,omitempty"`
}

func (p Position) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"pageIndex":`)
	b.WriteString(strconv.Itoa(p.PageIndex))
	field := func(k string, v any) {
		b.WriteString(`,"` + k + `":`)
		j, _ := json.Marshal(v)
		b.Write(j)
	}
	switch {
	case p.Paths != nil:
		field("paths", p.Paths)
		field("width", p.Width)
	case p.FontSize != 0:
		field("rotation", p.Rotation)
		field("fontSize", p.FontSize)
		field("rects", nonNil(p.Rects))
	default:
		field("rects", nonNil(p.Rects))
		if p.NextPageRects != nil {
			field("nextPageRects", p.NextPageRects)
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func nonNil(r [][]float64) [][]float64 {
	if r == nil {
		return [][]float64{}
	}
	return r
}

func SortIndex(pageIndex, offset int, top float64) string {
	part := func(n, w int) string {
		s := strconv.Itoa(n)
		if len(s) > w {
			s = s[:w]
		}
		return strings.Repeat("0", w-len(s)) + s
	}
	if math.IsNaN(top) {
		return part(pageIndex, 5) + "|" + part(offset, 6) + "|00NaN"
	}
	t := int(math.Floor(top))
	if top < 0 {
		t = 0
	}
	return part(pageIndex, 5) + "|" + part(offset, 6) + "|" + part(t, 5)
}
