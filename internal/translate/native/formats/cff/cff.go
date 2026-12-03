package cff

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
	id       = "e782b521-99ed-47c7-b021-62351a0a4f91"
	label    = "CFF"
	target   = "cff"
	priority = 100

	referencesID       = "99A6641F-A8C2-4923-9BBB-0DA87F1E5187"
	referencesLabel    = "CFF References"
	referencesTarget   = "cff"
	referencesPriority = 100
)

var (
	doiRe     = regexp.MustCompile(`10(?:\.[0-9]{4,})?/[^\s]*[^\s.,]`)
	doiExtra  = regexp.MustCompile(`(?i)^doi:`)
	pmcidRe   = regexp.MustCompile(`(?i)pmcid:\s*(\S+)`)
	pmcidTest = regexp.MustCompile(`(?i)^pmcid:`)
)

func init() {
	native.Register(native.Format{
		ID:       id,
		Label:    label,
		Target:   target,
		Priority: priority,
		Export:   exportData,
	})
	native.Register(native.Format{
		ID:       referencesID,
		Label:    referencesLabel,
		Target:   referencesTarget,
		Priority: referencesPriority,
		Export:   exportReferences,
	})
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	parser, err := cite.NewDateParser("en-US")
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.WriteString("# This CITATION.cff file was generated with Zotero.\n")
	for _, item := range in.Items {
		itemType, _ := item["itemType"].(string)
		if itemType != "dataset" && itemType != "computerProgram" {
			continue
		}
		fields := newFields()
		title := textValue(item["title"])
		fields.add("title", " >-\n  "+title)
		fields.add("abstract", textValue(item["abstractNote"]))
		kind := "software"
		if itemType == "dataset" {
			kind = "dataset"
		}
		fields.add("type", kind)
		fields.add("license", textValue(item["rights"]))
		fields.add("version", textValue(item["versionNumber"]))
		fields.add("url", textValue(item["url"]))
		fields.add("keywords", writeKeywords(item))

		extra := textValue(item["extra"])
		doi := textValue(item["DOI"])
		if doi == "" && !native.Schema().ValidField(itemType, "DOI") && doiExtra.MatchString(extra) {
			doi = cleanDOI(extra)
		}
		fields.add("authors", writeAuthors(item["creators"]))
		if date := textValue(item["date"]); date != "" {
			fields.add("date-released", strToISO(parser, date))
		}
		fields.add("identifiers", writeDOI(doi))

		out.WriteString("\ncff-version: 1.2.0\nmessage: >-\n  If you use this " + kind + ", please cite it using the metadata from this file.\n")
		for _, entry := range fields.order {
			value := fields.values[entry]
			if value == "" {
				continue
			}
			if entry == "authors" || entry == "keywords" {
				out.WriteString(entry + ": " + value)
				continue
			}
			out.WriteString(entry + ": " + value + "\n")
		}
	}
	return out.String(), nil
}

func exportReferences(ctx context.Context, in native.ExportInput) (string, error) {
	parser, err := cite.NewDateParser("en-US")
	if err != nil {
		return "", err
	}
	const spacing = "    "
	var out strings.Builder
	out.WriteString("# This CITATION.cff reference content was generated from Zotero.\n")
	out.WriteString("references:\n")
	for _, item := range in.Items {
		itemType := textValue(item["itemType"])
		fields := newFields()
		fields.add("title", ">-\n"+spacing+"  "+textValue(item["title"])+"\n")
		fields.add("abstract", textValue(item["abstractNote"]))
		fields.add("type", itemType)
		fields.add("license", textValue(item["rights"]))
		fields.add("version", textValue(item["versionNumber"]))
		fields.add("collection_title", textValue(item["proceedingsTitle"]))
		fields.add("conference", textValue(item["conferenceName"]))
		fields.add("copyright", textValue(item["rights"]))
		fields.add("database", textValue(item["libraryCatalog"]))
		fields.add("date_accessed", textValue(item["accessDate"]))
		fields.add("edition", textValue(item["edition"]))
		fields.add("editors_series", textValue(item["series"]))
		fields.add("format", textValue(item["format"]))
		fields.add("institution", textValue(item["institution"]))
		fields.add("isbn", textValue(item["ISBN"]))
		fields.add("issn", textValue(item["ISSN"]))
		fields.add("issue", textValue(item["issue"]))
		fields.add("issue_date", textValue(item["issueDate"]))
		fields.add("journal", textValue(item["journalAbbreviation"]))
		fields.add("languages", writeArray([]string{textValue(item["language"])}, spacing))
		fields.add("location", textValue(item["archiveLocation"]))
		fields.add("medium", textValue(item["medium"]))
		fields.add("number", textValue(item["number"]))
		fields.add("number_volumes", textValue(item["numberOfVolumes"]))
		fields.add("pages", textValue(item["pages"]))
		if extra := textValue(item["extra"]); pmcidTest.MatchString(extra) {
			if match := pmcidRe.FindStringSubmatch(extra); match != nil {
				fields.add("pmcid", match[0])
			}
		}
		fields.add("publisher", textValue(item["publisher"]))
		fields.add("repository", textValue(item["repository"]))
		fields.add("section", textValue(item["section"]))
		fields.add("thesis_type", textValue(item["thesisType"]))
		fields.add("volume", textValue(item["volume"]))
		fields.add("url", textValue(item["url"]))
		fields.add("keywords", writeArray(tagNames(item), spacing))
		switch itemType {
		case "letter", "email", "instantMessage":
			fields.add("senders", writeCreators(item["creators"], spacing))
		default:
			fields.add("authors", writeCreators(item["creators"], spacing))
		}
		fields.add("editors", writeCreators(item["creators"], spacing))
		fields.add("recipients", writeCreators(item["creators"], spacing))
		fields.add("translators", writeCreators(item["creators"], spacing))
		if date := textValue(item["date"]); date != "" {
			if itemType == "dataset" || itemType == "computerProgram" {
				fields.add("date-released", strToISO(parser, date))
			}
			fields.add("date-published", strToISO(parser, date))
		}
		doi := textValue(item["DOI"])
		if doi == "" && !native.Schema().ValidField(itemType, "DOI") && doiExtra.MatchString(textValue(item["extra"])) {
			doi = cleanDOI(textValue(item["extra"]))
		}
		fields.add("identifiers", writeReferencesDOI(doi, spacing))

		out.WriteString("  - ")
		for _, entry := range fields.order {
			value := fields.values[entry]
			if value == "" {
				continue
			}
			switch entry {
			case "title":
				out.WriteString(entry + ": " + value)
			case "abstract":
				out.WriteString(spacing + entry + ": |" + indentLines(value, spacing+"  ") + "\n")
			default:
				out.WriteString(spacing + strings.Replace(entry, "_", "-", 1) + ": " + value + "\n")
			}
		}
	}
	return out.String(), nil
}

func indentLines(value, indent string) string {
	lines := strings.Split(value, "\n")
	var out strings.Builder
	out.WriteString("\n" + indent)
	out.WriteString(strings.Join(lines, "\n"+indent))
	return out.String()
}

func tagNames(item translate.Item) []string {
	tags, _ := item["tags"].([]any)
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		if tag, ok := raw.(map[string]any); ok {
			name := textValue(tag["tag"])
			if name == "" {
				name = textValue(tag["name"])
			}
			out = append(out, name)
			continue
		}
		out = append(out, textValue(raw))
	}
	return out
}

func writeArray(values []string, spacing string) string {
	if len(values) == 0 {
		return ""
	}
	out := "\n"
	for _, value := range values {
		if value == "" {
			continue
		}
		out += spacing + "  - " + value + "\n"
	}
	return strings.TrimSuffix(out, "\n")
}

func writeCreators(value any, spacing string) string {
	creators, _ := value.([]any)
	if len(creators) == 0 {
		return ""
	}
	out := "\n"
	for _, raw := range creators {
		creator, _ := raw.(map[string]any)
		out += spacing + "  - family-names: " + creatorLastName(creator) + "\n"
		if firstName := textValue(creator["firstName"]); firstName != "" {
			out += spacing + "    given-names: " + firstName + "\n"
		}
	}
	return strings.TrimSuffix(out, "\n")
}

func writeReferencesDOI(doi, spacing string) string {
	if doi == "" {
		return ""
	}
	return "\n" + spacing + "  - type: doi\n" + spacing + "    value: " + doi
}

type fields struct {
	order  []string
	values map[string]string
}

func newFields() *fields {
	return &fields{values: map[string]string{}}
}

func (f *fields) add(name, value string) {
	if _, ok := f.values[name]; !ok {
		f.order = append(f.order, name)
	}
	f.values[name] = value
}

func writeKeywords(item translate.Item) string {
	tags, _ := item["tags"].([]any)
	if len(tags) == 0 {
		return ""
	}
	out := "\n"
	for _, raw := range tags {
		tag, _ := raw.(map[string]any)
		out += "  - " + textValue(tag["tag"]) + "\n"
	}
	return out
}

func writeAuthors(value any) string {
	creators, _ := value.([]any)
	var authors []map[string]any
	for _, raw := range creators {
		creator, _ := raw.(map[string]any)
		creatorType := textValue(creator["creatorType"])
		if creatorType == "author" || creatorType == "programmer" {
			authors = append(authors, creator)
		}
	}
	if len(authors) == 0 {
		return ""
	}
	out := "\n"
	for _, author := range authors {
		out += "  - family-names: " + creatorLastName(author) + "\n"
		if firstName := textValue(author["firstName"]); firstName != "" {
			out += "    given-names: " + firstName + "\n"
		}
	}
	return out
}

func writeDOI(doi string) string {
	if doi == "" {
		return ""
	}
	return "\n  - type: doi\n    value: " + doi + "\n"
}

func creatorLastName(creator map[string]any) string {
	if lastName := textValue(creator["lastName"]); lastName != "" {
		return lastName
	}
	return textValue(creator["name"])
}

func cleanDOI(value string) string {
	location := doiRe.FindStringIndex(value)
	if location == nil {
		return ""
	}
	return value[location[0]:location[1]]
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

func textValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	}
	return ""
}
