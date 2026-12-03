package rtfscan

import (
	"strings"
)

const BibliographyPlaceholder = `\{Bibliography\}`

type Renderer interface {
	NoteStyle() bool
	Citation(c Citation) (string, error)
	Bibliography() (string, error)
}

type FormatOptions struct {
	DisplayAs string
}

func ReplaceCitations(content string, citations []Citation, r Renderer, opt FormatOptions) (string, error) {
	isNote := r.NoteStyle()
	parts := make([]string, 0, len(citations)*2+1)
	lastEnd := 0
	for _, c := range citations {
		if len(c.Strings) == 0 {
			parts = append(parts, content[lastEnd:c.End])
			lastEnd = c.End
			continue
		}
		rendered, err := r.Citation(c)
		if err != nil {
			return "", err
		}
		if isNote && c.Start != 0 && content[c.Start-1] == ' ' {
			parts = append(parts, content[lastEnd:c.Start-1])
		} else {
			parts = append(parts, content[lastEnd:c.Start])
		}
		lastEnd = c.End
		if isNote && c.End < len(content) && strings.IndexByte(".,!?", content[c.End]) >= 0 {
			parts = append(parts, string(content[c.End]))
			lastEnd++
		}
		if isNote {
			if opt.DisplayAs == "endnotes" {
				parts = append(parts, `{\super\chftn}\ftnbj {\footnote\ftnalt {\super\chftn } `+rendered+`}`)
			} else {
				parts = append(parts, `{\super\chftn}\ftnbj {\footnote {\super\chftn } `+rendered+`}`)
			}
			continue
		}
		parts = append(parts, rendered)
	}
	parts = append(parts, content[lastEnd:])
	content = strings.Join(parts, "")

	bibliography, err := r.Bibliography()
	if err != nil {
		return "", err
	}
	if bibliography != "" {
		bibliography = trimBibliography(bibliography)
		linebreak := "\r\n"
		if !strings.Contains(content, "\r\n") {
			bibliography = strings.ReplaceAll(bibliography, "\r\n", "\n")
			linebreak = "\n"
		}
		if strings.Contains(content, BibliographyPlaceholder) {
			content = strings.Replace(content, BibliographyPlaceholder, bibliography, 1)
		} else {
			bibliography = linebreak + `\` + linebreak + `\` + linebreak + bibliography
			if n := leadingBraces(content); n > 0 {
				closing := strings.Repeat("}", n)
				trimmed := strings.TrimRight(content, " \t\r\n")
				if strings.HasSuffix(trimmed, closing) {
					content = trimmed[:len(trimmed)-n] + bibliography + closing + content[len(trimmed):]
				} else {
					content += bibliography
				}
			} else {
				content += bibliography
			}
		}
	}
	return content, nil
}

func leadingBraces(content string) int {
	n := 0
	for n < len(content) && content[n] == '{' {
		n++
	}
	return n
}

func trimBibliography(bib string) string {
	if strings.HasPrefix(bib, `{\rtf`) {
		bib = bib[5:]
		if strings.HasSuffix(bib, "}") {
			bib = bib[:len(bib)-1]
		}
	}
	return bib
}
