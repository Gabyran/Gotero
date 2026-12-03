package recognize

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"io"
	"path"
	"regexp"
	"strings"

	"gotero/internal/pdf"
)

type Identifier struct {
	Type  string
	Value string
}

func (id Identifier) String() string {
	if id.Type == "ISBN" {
		return "ISBN " + id.Value
	}
	return id.Value
}

var (
	doiRE    = regexp.MustCompile(`10\.[0-9]{4,}/[^\s"<>]*[^\s.,;"<>]`)
	isbnRE   = regexp.MustCompile(`(?i)ISBN(?:-1[03])?[^0-9A-Z]{0,12}((?:97[89][\s\-\x{2010}-\x{2015}]*)?(?:[0-9][\s\-\x{2010}-\x{2015}]*){9}[0-9X])`)
	dashesRE = regexp.MustCompile(`[\s\-\x{00AD}\x{2010}-\x{2015}\x{2212}]+`)
)

func DOI(text string) string {
	for _, m := range doiRE.FindAllString(text, -1) {
		m = trimDOI(m)
		if strings.Contains(m, "/") && len(m) > 8 {
			return m
		}
	}
	return ""
}

func trimDOI(s string) string {
	for {
		last := s[len(s)-1]
		var open byte
		switch last {
		case ')':
			open = '('
		case ']':
			open = '['
		case '}':
			open = '{'
		case '\'', ':':
			s = s[:len(s)-1]
			continue
		default:
			return s
		}
		if strings.Count(s, string(open)) >= strings.Count(s, string(last)) {
			return s
		}
		s = s[:len(s)-1]
		s = strings.TrimRight(s, ".,;")
	}
}

func ISBN(text string) string {
	for _, m := range isbnRE.FindAllStringSubmatch(text, -1) {
		if v := CleanISBN(m[1]); v != "" {
			return v
		}
	}
	return ""
}

func CleanISBN(s string) string {
	s = strings.ToUpper(dashesRE.ReplaceAllString(s, ""))
	switch len(s) {
	case 10:
		sum := 0
		for i, r := range s {
			v := int(r - '0')
			if r == 'X' && i == 9 {
				v = 10
			} else if r < '0' || r > '9' {
				return ""
			}
			sum += v * (10 - i)
		}
		if sum%11 == 0 {
			return s
		}
	case 13:
		if !strings.HasPrefix(s, "978") && !strings.HasPrefix(s, "979") {
			return ""
		}
		sum := 0
		for i, r := range s {
			if r < '0' || r > '9' {
				return ""
			}
			w := 1
			if i%2 == 1 {
				w = 3
			}
			sum += int(r-'0') * w
		}
		if sum%10 == 0 {
			return s
		}
	}
	return ""
}

func Find(text string) (Identifier, bool) {
	if v := DOI(text); v != "" {
		return Identifier{Type: "DOI", Value: v}, true
	}
	if v := ISBN(text); v != "" {
		return Identifier{Type: "ISBN", Value: v}, true
	}
	return Identifier{}, false
}

func PDFPages(ctx context.Context, file string, n int) ([]string, error) {
	doc, err := pdf.OpenFile(file, pdf.Options{})
	if err != nil {
		return nil, err
	}
	defer doc.Close()
	var out []string
	for i := 0; i < n && i < doc.NumPages(); i++ {
		p, err := doc.Page(i)
		if err != nil {
			return out, err
		}
		tp, err := p.TextPage(ctx)
		if err != nil {
			continue
		}
		out = append(out, tp.String())
	}
	return out, nil
}

func PDF(ctx context.Context, file string) (Identifier, bool, error) {
	pages, err := PDFPages(ctx, file, 2)
	if err != nil && len(pages) == 0 {
		return Identifier{}, false, err
	}
	for _, p := range pages {
		if v := DOI(p); v != "" {
			return Identifier{Type: "DOI", Value: v}, true, nil
		}
	}
	for _, p := range pages {
		if v := ISBN(p); v != "" {
			return Identifier{Type: "ISBN", Value: v}, true, nil
		}
	}
	return Identifier{}, false, nil
}

func EPUB(file string) (Identifier, bool, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return Identifier{}, false, err
	}
	defer z.Close()
	read := func(name string) ([]byte, error) {
		f, err := z.Open(name)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, 4<<20))
	}
	var container struct {
		Rootfiles []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	raw, err := read("META-INF/container.xml")
	if err != nil {
		return Identifier{}, false, err
	}
	if err := xml.Unmarshal(raw, &container); err != nil || len(container.Rootfiles) == 0 {
		return Identifier{}, false, err
	}
	opf, err := read(path.Clean(container.Rootfiles[0].Path))
	if err != nil {
		return Identifier{}, false, err
	}
	var pkg struct {
		IDs []struct {
			Scheme string `xml:"scheme,attr"`
			Value  string `xml:",chardata"`
		} `xml:"metadata>identifier"`
	}
	xml.Unmarshal(opf, &pkg)
	for _, id := range pkg.IDs {
		v := strings.TrimSpace(id.Value)
		low := strings.ToLower(v)
		if d := DOI(v); d != "" {
			return Identifier{Type: "DOI", Value: d}, true, nil
		}
		if strings.EqualFold(id.Scheme, "isbn") || strings.Contains(low, "isbn") {
			if i := CleanISBN(strings.TrimPrefix(strings.TrimPrefix(low, "urn:isbn:"), "isbn:")); i != "" {
				return Identifier{Type: "ISBN", Value: i}, true, nil
			}
		}
	}
	return Identifier{}, false, nil
}
