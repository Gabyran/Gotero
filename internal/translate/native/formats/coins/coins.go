package coins

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	id       = "05d07af9-105a-4572-99f6-a8e231c0daef"
	label    = "COinS"
	target   = ""
	priority = 310
)

func init() {
	native.Register(native.Format{
		ID:       id,
		Label:    label,
		Target:   target,
		Priority: priority,
		Export:   exportData,
	})
}

type contextObject struct {
	version string
	entries []string
}

func (c *contextObject) mapTag(value any, tag string, flags ...bool) {
	raw := len(flags) > 0 && flags[0]
	text := textValue(value)
	if text == "" {
		return
	}
	if c.version == "1.0" && !raw {
		tag = "rft." + tag
	}
	c.entries = append(c.entries, tag+"="+encodeURIComponent(text))
}

func textValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if !typed {
			return ""
		}
		return "true"
	case float64:
		if typed == 0 {
			return ""
		}
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		if typed == 0 {
			return ""
		}
		return strconv.Itoa(typed)
	}
	return ""
}

var pmidRe = regexp.MustCompile(`(?:\n|^)PMID:\s*(\d+)`)

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	parser, err := cite.NewDateParser("en-US")
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, item := range in.Items {
		co := contextObject{version: "1.0"}
		buildContextObject(&co, item, parser)
		if len(co.entries) == 0 {
			continue
		}
		out.WriteString("<span class='Z3988' title='" + htmlSpecialChars(strings.Join(co.entries, "&")) + "'></span>\n")
	}
	return out.String(), nil
}

func buildContextObject(co *contextObject, item translate.Item, parser *cite.DateParser) {
	itemType, _ := item["itemType"].(string)
	pmid := ""
	if extra, _ := item["extra"].(string); extra != "" {
		if match := pmidRe.FindStringSubmatch(extra); match != nil {
			pmid = match[1]
		}
	}
	co.mapTag("Z39.88-2004", "url_ver", true)
	co.mapTag("Z39.88-2004", "ctx_ver", true)
	co.mapTag("info:sid/zotero.org:2", "rfr_id", true)
	if doi := field(item, "DOI"); doi != "" {
		co.mapTag("info:doi/"+doi, "rft_id", true)
	}
	if isbn := field(item, "ISBN"); isbn != "" {
		co.mapTag("urn:isbn:"+isbn, "rft_id", true)
	}
	if pmid != "" {
		co.mapTag("info:pmid/"+pmid, "rft_id", true)
	}

	switch itemType {
	case "journalArticle":
		co.mapTag("info:ofi/fmt:kev:mtx:journal", "rft_val_fmt", true)
		co.mapTag("article", "genre")
		co.mapTag(field(item, "title"), "atitle")
		co.mapTag(field(item, "publicationTitle"), "jtitle")
		co.mapTag(field(item, "journalAbbreviation"), "stitle")
		co.mapTag(field(item, "volume"), "volume")
		co.mapTag(field(item, "issue"), "issue")
	case "book", "bookSection", "conferencePaper", "report":
		co.mapTag("info:ofi/fmt:kev:mtx:book", "rft_val_fmt", true)
		switch itemType {
		case "book":
			co.mapTag("book", "genre")
			co.mapTag(field(item, "title"), "btitle")
		case "conferencePaper":
			co.mapTag("proceeding", "genre")
			co.mapTag(field(item, "title"), "atitle")
			co.mapTag(field(item, "proceedingsTitle"), "btitle")
		case "report":
			co.mapTag("report", "genre")
			co.mapTag(field(item, "seriesTitle"), "series")
			co.mapTag(field(item, "title"), "btitle")
		default:
			co.mapTag("bookitem", "genre")
			co.mapTag(field(item, "title"), "atitle")
			co.mapTag(field(item, "publicationTitle"), "btitle")
		}
		co.mapTag(field(item, "place"), "place")
		co.mapTag(field(item, "publisher"), "publisher")
		co.mapTag(field(item, "edition"), "edition")
		co.mapTag(field(item, "series"), "series")
	case "thesis":
		co.mapTag("info:ofi/fmt:kev:mtx:dissertation", "rft_val_fmt", true)
		co.mapTag(field(item, "title"), "title")
		co.mapTag(field(item, "publisher"), "inst")
		co.mapTag(field(item, "type"), "degree")
	case "patent":
		co.mapTag("info:ofi/fmt:kev:mtx:patent", "rft_val_fmt", true)
		co.mapTag(field(item, "title"), "title")
		co.mapTag(field(item, "assignee"), "assignee")
		co.mapTag(field(item, "patentNumber"), "number")
		if issueDate := field(item, "issueDate"); issueDate != "" {
			co.mapTag(strToISO(parser, issueDate), "date")
		}
	default:
		co.mapTag("info:ofi/fmt:kev:mtx:dc", "rft_val_fmt", true)
		co.mapTag(itemType, "type")
		co.mapTag(field(item, "title"), "title")
		co.mapTag(field(item, "publicationTitle"), "source")
		co.mapTag(field(item, "rights"), "rights")
		co.mapTag(field(item, "publisher"), "publisher")
		co.mapTag(field(item, "abstractNote"), "description")
		if doi := field(item, "DOI"); doi != "" {
			co.mapTag("urn:doi:"+doi, "identifier")
		} else if url := field(item, "url"); url != "" {
			co.mapTag(url, "identifier")
		}
	}

	creators, _ := item["creators"].([]any)
	if len(creators) > 0 {
		first := firstCreator(creators, itemType)
		if first != nil {
			lastName := creatorLastName(first)
			firstName := textValue(first["firstName"])
			if itemType == "patent" {
				co.mapTag(firstName, "invfirst")
				co.mapTag(lastName, "invlast")
			} else {
				co.mapTag(firstName, "aufirst")
				co.mapTag(lastName, "aulast")
			}
		}
		for _, raw := range creators {
			creator, _ := raw.(map[string]any)
			firstName := textValue(creator["firstName"])
			lastName := creatorLastName(creator)
			value := lastName
			if firstName != "" {
				value = firstName + " " + lastName
			}
			tag := "au"
			if itemType == "patent" {
				tag = "inventor"
			}
			co.mapTag(value, tag)
		}
	}

	if date := field(item, "date"); date != "" {
		tag := "date"
		if itemType == "patent" {
			tag = "appldate"
		}
		co.mapTag(strToISO(parser, date), tag)
	}
	if pages := field(item, "pages"); pages != "" {
		co.mapTag(pages, "pages")
		parts := pageSeparatorRe.Split(pages, -1)
		if len(parts) > 1 {
			co.mapTag(parts[0], "spage")
			co.mapTag(parts[1], "epage")
		}
	}
	co.mapTag(field(item, "numPages"), "tpages")
	co.mapTag(field(item, "ISBN"), "isbn")
	co.mapTag(field(item, "ISSN"), "issn")
	co.mapTag(field(item, "language"), "language")
}

func field(item translate.Item, name string) string {
	if value := textValue(item[name]); value != "" {
		return value
	}
	itemType, _ := item["itemType"].(string)
	table := native.Schema()
	for _, candidate := range table.Fields(itemType) {
		if candidate == name {
			continue
		}
		if table.BaseField(itemType, candidate) != name {
			continue
		}
		if value := textValue(item[candidate]); value != "" {
			return value
		}
	}
	return ""
}

func creatorLastName(creator map[string]any) string {
	if lastName := textValue(creator["lastName"]); lastName != "" {
		return lastName
	}
	return textValue(creator["name"])
}

var pageSeparatorRe = regexp.MustCompile(`[-–]`)

func firstCreator(creators []any, itemType string) map[string]any {
	primary := native.Schema().PrimaryCreatorType(itemType)
	for _, raw := range creators {
		creator, _ := raw.(map[string]any)
		creatorType, _ := creator["creatorType"].(string)
		if creatorType == primary || creatorType == "author" {
			return creator
		}
	}
	for _, raw := range creators {
		creator, _ := raw.(map[string]any)
		if creatorType, _ := creator["creatorType"].(string); creatorType == "editor" {
			return creator
		}
	}
	return nil
}

func strToISO(parser *cite.DateParser, value string) string {
	date := parser.StrToDate(value)
	if date.Year == "" {
		return ""
	}
	out := lpad(date.Year, 4)
	if date.HasMonth {
		out += "-" + lpad(strconv.Itoa(date.Month+1), 2)
		if date.HasDay && date.Day != 0 {
			out += "-" + lpad(strconv.Itoa(date.Day), 2)
		}
	}
	return out
}

func lpad(value string, length int) string {
	for len(value) < length {
		value = "0" + value
	}
	return value
}

func htmlSpecialChars(value string) string {
	value = strings.ReplaceAll(value, "&", "&amp;")
	value = strings.ReplaceAll(value, "\"", "&quot;")
	value = strings.ReplaceAll(value, "'", "&apos;")
	value = strings.ReplaceAll(value, "<", "&lt;")
	value = strings.ReplaceAll(value, ">", "&gt;")
	return value
}

func encodeURIComponent(value string) string {
	var out strings.Builder
	for _, b := range []byte(value) {
		if isUnreservedByte(b) {
			out.WriteByte(b)
			continue
		}
		out.WriteString("%")
		out.WriteString(strings.ToUpper(hexByte(b)))
	}
	return out.String()
}

func isUnreservedByte(b byte) bool {
	if b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' {
		return true
	}
	switch b {
	case '-', '_', '.', '!', '~', '*', '\'', '(', ')':
		return true
	}
	return false
}

func hexByte(b byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[b>>4], digits[b&0x0f]})
}
