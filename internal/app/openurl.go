//go:build mygo_v0_pending

package app

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"gotero/internal/cite"
	"gotero/internal/store"
	"gotero/model"
)

const (
	prefOpenURLResolver = "openURL.resolver"
	prefOpenURLName     = "openURL.name"

	openURLResolversURL = "https://www.zotero.org/support/locate/openurl_resolvers"
)

type openURLField struct {
	Tag   string
	Value string
}

func encodeURIComponent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '!', c == '~', c == '*', c == '\'', c == '(', c == ')':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

var openURLPMIDRe = regexp.MustCompile(`(?:\n|^)PMID:\s*(\d+)`)

func atoiOr(s string, fallback int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return fallback
}

func openURLPMID(d *store.Detail) string {
	if m := openURLPMIDRe.FindStringSubmatch(fieldValue(d.Fields, "extra")); m != nil {
		return m[1]
	}
	return ""
}

var openURLISODateRe = regexp.MustCompile(`^(\d{4})(?:-(\d{1,2}))?(?:-(\d{1,2}))?$`)

func openURLDateISO(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if m := openURLISODateRe.FindStringSubmatch(s); m != nil {
		out := m[1]
		if m[2] != "" {
			out += fmt.Sprintf("-%02d", atoiOr(m[2], 0))
		}
		if m[3] != "" {
			out += fmt.Sprintf("-%02d", atoiOr(m[3], 0))
		}
		return out
	}
	p, err := cite.NewDateParser("zh-CN")
	if err != nil {
		return s
	}
	r := p.StrToDate(s)
	if r.Year == "" {
		return s
	}
	switch {
	case !r.HasMonth:
		return r.Year
	case !r.HasDay:
		return fmt.Sprintf("%s-%02d", r.Year, r.Month)
	}
	return fmt.Sprintf("%s-%02d-%02d", r.Year, r.Month, r.Day)
}

func openURLPages(pages string) (first, last string) {
	parts := strings.FieldsFunc(pages, func(r rune) bool { return r == '-' || r == '\u2013' })
	if len(parts) > 1 {
		return parts[0], parts[1]
	}
	return "", ""
}

func openURLPrimaryRole(typ string) string {
	switch typ {
	case "patent":
		return "inventor"
	case "film":
		return "director"
	}
	return "author"
}

func openURLFirstCreator(d *store.Detail) (model.Creator, bool) {
	primary := openURLPrimaryRole(d.Type)
	for _, c := range d.Creators {
		if c.Role == primary || c.Role == "author" {
			return c, true
		}
	}
	for _, c := range d.Creators {
		if c.Role == "editor" {
			return c, true
		}
	}
	return model.Creator{}, false
}

func (a *App) openURLResolver() string {
	return strings.TrimSpace(a.st.Pref(prefOpenURLResolver, ""))
}

func openURLContextEntries(d *store.Detail) []openURLField {
	var out []openURLField
	add := func(tag, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		out = append(out, openURLField{Tag: tag, Value: value})
	}
	add("url_ver", "Z39.88-2004")
	add("ctx_ver", "Z39.88-2004")
	add("rfr_id", "info:sid/zotero.org:2")
	if doi := cleanDOI(fieldValue(d.Fields, "DOI")); doi != "" {
		add("rft_id", "info:doi/"+doi)
	}
	if isbn := fieldValue(d.Fields, "ISBN"); isbn != "" {
		add("rft_id", "urn:isbn:"+isbn)
	}
	if pmid := openURLPMID(d); pmid != "" {
		add("rft_id", "info:pmid/"+pmid)
	}

	switch d.Type {
	case "journalArticle":
		add("rft_val_fmt", "info:ofi/fmt:kev:mtx:journal")
		add("rft.genre", "article")
		add("rft.atitle", d.Title)
		add("rft.jtitle", fieldValue(d.Fields, "publicationTitle"))
		add("rft.stitle", fieldValue(d.Fields, "journalAbbreviation"))
		add("rft.volume", fieldValue(d.Fields, "volume"))
		add("rft.issue", fieldValue(d.Fields, "issue"))
	case "book", "bookSection", "conferencePaper", "report":
		add("rft_val_fmt", "info:ofi/fmt:kev:mtx:book")
		switch d.Type {
		case "book":
			add("rft.genre", "book")
			add("rft.btitle", d.Title)
		case "conferencePaper":
			add("rft.genre", "proceeding")
			add("rft.atitle", d.Title)
			add("rft.btitle", fieldValue(d.Fields, "proceedingsTitle"))
		case "report":
			add("rft.genre", "report")
			add("rft.series", fieldValue(d.Fields, "seriesTitle"))
			add("rft.btitle", d.Title)
		default:
			add("rft.genre", "bookitem")
			add("rft.atitle", d.Title)
			add("rft.btitle", fieldValue(d.Fields, "publicationTitle"))
		}
		add("rft.place", fieldValue(d.Fields, "place"))
		add("rft.publisher", fieldValue(d.Fields, "publisher"))
		add("rft.edition", fieldValue(d.Fields, "edition"))
		add("rft.series", fieldValue(d.Fields, "series"))
	case "thesis":
		add("rft_val_fmt", "info:ofi/fmt:kev:mtx:dissertation")
		add("rft.title", d.Title)
		add("rft.inst", fieldValue(d.Fields, "publisher"))
		add("rft.degree", fieldValue(d.Fields, "type"))
	case "patent":
		add("rft_val_fmt", "info:ofi/fmt:kev:mtx:patent")
		add("rft.title", d.Title)
		add("rft.assignee", fieldValue(d.Fields, "assignee"))
		add("rft.number", fieldValue(d.Fields, "patentNumber"))
		add("rft.date", openURLDateISO(d.Date))
	default:
		add("rft_val_fmt", "info:ofi/fmt:kev:mtx:dc")
		add("rft.type", d.Type)
		add("rft.title", d.Title)
		add("rft.source", fieldValue(d.Fields, "publicationTitle"))
		add("rft.rights", fieldValue(d.Fields, "rights"))
		add("rft.publisher", fieldValue(d.Fields, "publisher"))
		add("rft.description", fieldValue(d.Fields, "abstractNote"))
		if doi := cleanDOI(fieldValue(d.Fields, "DOI")); doi != "" {
			add("rft.identifier", "urn:doi:"+doi)
		} else {
			add("rft.identifier", fieldValue(d.Fields, "url"))
		}
	}

	if len(d.Creators) > 0 {
		patent := d.Type == "patent"
		if first, ok := openURLFirstCreator(d); ok {
			switch {
			case first.Mode == 1 && patent:
				add("rft.invlast", first.Last)
			case first.Mode == 1:
				add("rft.aucorp", first.Last)
			case patent:
				add("rft.invfirst", first.First)
				add("rft.invlast", first.Last)
			default:
				add("rft.aufirst", first.First)
				add("rft.aulast", first.Last)
			}
		}
		for _, c := range d.Creators {
			name := strings.TrimSpace(c.First + " " + c.Last)
			if patent {
				add("rft.inventor", name)
			} else {
				add("rft.au", name)
			}
		}
	}

	if d.Type != "patent" {
		add("rft.date", openURLDateISO(d.Date))
	}
	if pages := fieldValue(d.Fields, "pages"); pages != "" {
		add("rft.pages", pages)
		if first, last := openURLPages(pages); first != "" {
			add("rft.spage", first)
			add("rft.epage", last)
		}
	}
	add("rft.tpages", fieldValue(d.Fields, "numPages"))
	add("rft.isbn", fieldValue(d.Fields, "ISBN"))
	add("rft.issn", fieldValue(d.Fields, "ISSN"))
	add("rft.language", fieldValue(d.Fields, "language"))
	return out
}

func openURLContextObject(d *store.Detail) string {
	entries := openURLContextEntries(d)
	parts := make([]string, 0, len(entries))
	for _, e := range entries {
		parts = append(parts, e.Tag+"="+encodeURIComponent(e.Value))
	}
	return strings.Join(parts, "&")
}

func openURLResolve(base string, d *store.Detail) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	co := openURLContextObject(d)
	if co == "" {
		return ""
	}
	if !strings.HasSuffix(base, "?") {
		switch {
		case strings.Contains(base, "login?url="):
			base += "?"
		case strings.Contains(base, "?"):
			base += "&"
		default:
			base += "?"
		}
	}
	return base + co
}

func (a *App) openExternalURL(u string) {
	if u == "" {
		return
	}
	open := mygo.Shell.OpenExternal
	if a.openURL != nil {
		open = a.openURL
	}
	if err := open(u); err != nil {
		a.setStatus(err.Error())
	}
}
