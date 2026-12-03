package rtfscan

import (
	"regexp"
	"strings"
)

const namePattern = `(?:\p{L}\p{M}*(?:[\p{L}\p{M}'’\-·]*\p{L}\p{M}*)?|\p{Lu}\.(?:\p{Lu}\.)*)(?:\p{Zs}+(?:\p{L}\p{M}*(?:[\p{L}\p{M}'’\-·]*\p{L}\p{M}*)?|\p{Lu}\.(?:\p{Lu}\.)*))*`

const creatorPattern = `((?:(?:` + namePattern + `, )*` + namePattern + `(?:,? and|,? &|,) )?` + namePattern + `)(,? et al\.?)?`

const titlePattern = `(?:"(?:([^"]*?),")|"(?:([^"]*)",)|“(?:([^”]*?),”|([^”]*)”,)|„(?:([^“]*?),“|([^“]*)“,)|„(?:([^”]*?),”|([^”]*)”,)|‟(?:([^”]*?),”|([^”]*)”,))`

const titleGroups = 10

var (
	citationPartRe   = regexp.MustCompile(`(?s)(?P<cite>(?:(?P<creators>` + creatorPattern + `),? )?(?:(?P<title>` + titlePattern + `) )?(?P<date>[0-9]{4})(?:\p{Ll})?)(?:,(?: pp?.?)? (?P<pages>[^ )\\}]+))?(?:; |\\\}|$|\z)`)
	suppressedPartRe = regexp.MustCompile(`^\\\{([0-9]{4})(?:\p{Ll})?\\\}$`)
	suppressedCiteRe = regexp.MustCompile(`((\p{L}[^ .,;]+)(,? et al\.?)? (?:\\\{([0-9]{4})(?:\p{Ll})?\\\}))$`)

	citationGroupStart = `\{`
)

type CitationData struct {
	Creators string
	Title    string
	Date     string
}

type Citation struct {
	Strings        []string
	Pages          []string
	Data           []CitationData
	SuppressAuthor bool
	Start          int
	End            int
}

func ParseCitations(content string) []Citation {
	var out []Citation
	lastEnd := 0
	for pos := 0; pos < len(content); {
		rel := strings.Index(content[pos:], citationGroupStart)
		if rel < 0 {
			break
		}
		start := pos + rel
		if isEscaped(content, start) {
			pos = start + 1
			continue
		}
		rel = strings.Index(content[start:], `\}`)
		if rel < 0 {
			break
		}
		end := start + rel + 2
		slice := stripRTFControls(content[start:end])

		if suppressedPartRe.MatchString(slice) {
			from := start - 100
			if from < lastEnd {
				from = lastEnd
			}
			if from < 0 {
				from = 0
			}
			if sm := suppressedCiteRe.FindStringSubmatch(content[from:end]); sm != nil {
				out = append(out, Citation{
					Strings:        []string{unescapeBraces(sm[1])},
					Pages:          []string{""},
					Data:           []CitationData{{Creators: sm[2], Date: sm[4]}},
					SuppressAuthor: true,
					Start:          start,
					End:            end,
				})
				lastEnd = end
				pos = end
				continue
			}
		}

		citation := Citation{Start: start, End: end}
		creatorsIdx := citationPartRe.SubexpIndex("creators")
		titleIdx := citationPartRe.SubexpIndex("title")
		dateIdx := citationPartRe.SubexpIndex("date")
		pagesIdx := citationPartRe.SubexpIndex("pages")
		for _, m := range citationPartRe.FindAllStringSubmatch(slice, -1) {
			title := ""
			for _, g := range m[titleIdx+1 : titleIdx+1+titleGroups] {
				if g != "" {
					title = g
					break
				}
			}
			citation.Strings = append(citation.Strings, unescapeBraces(m[1]))
			citation.Pages = append(citation.Pages, m[pagesIdx])
			citation.Data = append(citation.Data, CitationData{
				Creators: m[creatorsIdx],
				Title:    title,
				Date:     m[dateIdx],
			})
		}
		out = append(out, citation)
		lastEnd = end
		pos = end
	}
	return out
}

func unescapeBraces(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, `\{`, "{"), `\}`, "}")
}

func stripRTFControls(rtf string) string {
	var b strings.Builder
	for i := 0; i < len(rtf); i++ {
		c := rtf[i]
		if c == '\\' && !isEscaped(rtf, i) && i+1 < len(rtf) {
			next := rtf[i+1]
			switch {
			case next == '{' || next == '}':
				b.WriteByte(c)
				b.WriteByte(next)
				i++
			case isLetterByte(next):
				j := i + 1
				for j < len(rtf) && isLetterByte(rtf[j]) {
					j++
				}
				if j < len(rtf) && (rtf[j] == '-' || isDigitByte(rtf[j])) {
					if rtf[j] == '-' {
						j++
					}
					for j < len(rtf) && isDigitByte(rtf[j]) {
						j++
					}
				}
				if j < len(rtf) && rtf[j] == ' ' {
					j++
				}
				i = j - 1
			default:
				if strings.IndexByte("~_-|:*", next) >= 0 {
					i++
				} else {
					b.WriteByte(c)
				}
			}
			continue
		}
		if c == '{' || c == '}' || c == '\n' || c == '\r' {
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

func isLetterByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
