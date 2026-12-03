package zotero

import (
	"context"
	"strings"

	"golang.org/x/text/unicode/norm"

	"gotero/internal/pdf"
	"gotero/internal/pdf/text"
)

type FulltextResult struct {
	Text           string `json:"text"`
	ExtractedPages int    `json:"extractedPages"`
	TotalPages     int    `json:"totalPages"`
}

func pageChars(ctx context.Context, doc *pdf.Document, i int) ([]text.Char, error) {
	p, err := doc.Page(i)
	if err != nil {
		return nil, nil
	}
	chars, err := p.Chars(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, nil
	}
	return chars, nil
}

func Fulltext(ctx context.Context, doc *pdf.Document, pages []int) (*FulltextResult, error) {
	n := doc.NumPages()
	var idx []int
	if pages == nil {
		idx = make([]int, n)
		for i := range idx {
			idx[i] = i
		}
	} else {
		for _, i := range pages {
			if i >= 0 && i < n {
				idx = append(idx, i)
			}
		}
	}
	var b strings.Builder
	for k, i := range idx {
		chars, err := pageChars(ctx, doc, i)
		if err != nil {
			return nil, err
		}
		for _, c := range chars {
			if !c.Ignorable {
				b.WriteString(c.C)
				if c.SpaceAfter || c.LineBreakAfter && !c.ParagraphBreakAfter {
					b.WriteByte(' ')
				}
			}
			if c.ParagraphBreakAfter {
				b.WriteByte('\n')
			}
		}
		b.WriteString("\n\n")
		if k != len(idx)-1 {
			b.WriteByte('\f')
		}
	}
	return &FulltextResult{
		Text:           norm.NFC.String(jsTrim(b.String())),
		ExtractedPages: len(idx),
		TotalPages:     n,
	}, nil
}
