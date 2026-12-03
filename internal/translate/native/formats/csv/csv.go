package csv

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	id       = "25f4c5e2-d790-4daa-a667-797619c7e2f2"
	label    = "CSV"
	target   = "csv"
	priority = 100
)

const (
	recordDelimiter       = "\n"
	fieldDelimiter        = ","
	fieldWrapperCharacter = "\""
	replaceNewlinesWith   = " "
	valueSeparator        = "; "
)

var exportedFields = []string{
	"key",
	"itemType",
	"publicationYear",
	"creators/author",
	"title",
	"publicationTitle",
	"ISBN",
	"ISSN",
	"DOI",
	"url",
	"abstractNote",
	"date",
	"dateAdded",
	"dateModified",
	"accessDate",
	"pages",
	"numPages",
	"issue",
	"volume",
	"numberOfVolumes",
	"journalAbbreviation",
	"shortTitle",
	"series",
	"seriesNumber",
	"seriesText",
	"seriesTitle",
	"publisher",
	"place",
	"language",
	"rights",
	"type",
	"archive",
	"archiveLocation",
	"libraryCatalog",
	"callNumber",
	"extra",
	"notes",
	"attachments/path",
	"attachments/url",
	"tags/own",
	"tags/automatic",
	"creators/editor",
	"creators/seriesEditor",
	"creators/translator",
	"creators/contributor",
	"creators/attorneyAgent",
	"creators/bookAuthor",
	"creators/castMember",
	"creators/commenter",
	"creators/composer",
	"creators/cosponsor",
	"creators/counsel",
	"creators/interviewer",
	"creators/producer",
	"creators/recipient",
	"creators/reviewedAuthor",
	"creators/scriptwriter",
	"creators/wordsBy",
	"creators/guest",
	"number",
	"edition",
	"runningTime",
	"scale",
	"medium",
	"artworkSize",
	"filingDate",
	"applicationNumber",
	"assignee",
	"issuingAuthority",
	"country",
	"meetingName",
	"conferenceName",
	"court",
	"references",
	"reporter",
	"legalStatus",
	"priorityNumbers",
	"programmingLanguage",
	"version",
	"system",
	"code",
	"codeNumber",
	"section",
	"session",
	"committee",
	"history",
	"legislativeBody",
}

var creatorBaseTypes = map[string]string{
	"interviewee":  "author",
	"director":     "author",
	"artist":       "author",
	"sponsor":      "author",
	"contributor":  "author",
	"inventor":     "author",
	"cartographer": "author",
	"performer":    "author",
	"presenter":    "author",
	"podcaster":    "author",
	"programmer":   "author",
}

func init() {
	native.Register(native.Format{
		ID:       id,
		Label:    label,
		Target:   target,
		Priority: priority,
		DisplayOptions: map[string]any{
			"exportCharset": "UTF-8xBOM",
			"exportNotes":   false,
		},
		Export: exportData,
	})
}

func exportData(ctx context.Context, in native.ExportInput) (string, error) {
	exportNotes, _ := in.Options["exportNotes"].(bool)
	parser, err := cite.NewDateParser("en-US")
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.WriteString("\uFEFF")
	out.WriteString(columnHeaders())
	for _, item := range in.Items {
		itemType, _ := item["itemType"].(string)
		if itemType == "note" || itemType == "attachment" {
			continue
		}
		line := ""
		for i, field := range exportedFields {
			if i > 0 {
				line += fieldDelimiter
			}
			line += getValue(item, field, parser, exportNotes)
		}
		out.WriteString(recordDelimiter)
		out.WriteString(line)
	}
	return out.String(), nil
}

func escapeValue(value string) string {
	value = newlineRe.ReplaceAllString(value, replaceNewlinesWith)
	return strings.ReplaceAll(value, fieldWrapperCharacter, fieldWrapperCharacter+fieldWrapperCharacter)
}

func wrap(value string) string {
	return fieldWrapperCharacter + value + fieldWrapperCharacter
}

func columnHeaders() string {
	var out strings.Builder
	for i, field := range exportedFields {
		if i > 0 {
			out.WriteString(fieldDelimiter)
		}
		out.WriteString(fieldWrapperCharacter)
		parts := strings.SplitN(field, "/", 2)
		name := parts[0]
		switch parts[0] {
		case "creators":
			name = parts[1]
		case "tags":
			if parts[1] == "own" {
				name = "Manual Tags"
			} else {
				name = "Automatic Tags"
			}
		case "attachments":
			if parts[1] == "url" {
				name = "Link Attachments"
			} else {
				name = "File Attachments"
			}
		}
		name = capitalize(name)
		out.WriteString(escapeValue(name))
		out.WriteString(fieldWrapperCharacter)
	}
	return out.String()
}

func getValue(item translate.Item, field string, parser *cite.DateParser, exportNotes bool) string {
	parts := strings.SplitN(field, "/", 2)
	switch parts[0] {
	case "key":
		key, _ := item["key"].(string)
		return wrap(escapeValue(key))
	case "publicationYear":
		date, _ := item["date"].(string)
		if date != "" {
			if parsed := parser.StrToDate(date); parsed.Year != "" {
				return wrap(escapeValue(parsed.Year))
			}
		}
		return wrap("")
	case "creators":
		var creators []string
		wanted := parts[1]
		if list, ok := item["creators"].([]any); ok {
			for _, raw := range list {
				creator, _ := raw.(map[string]any)
				creatorType, _ := creator["creatorType"].(string)
				base := creatorBaseTypes[creatorType]
				if creatorType != wanted && base != wanted {
					continue
				}
				lastName, _ := creator["lastName"].(string)
				firstName, _ := creator["firstName"].(string)
				value := lastName
				if firstName != "" {
					value += ", " + firstName
				}
				creators = append(creators, value)
			}
		}
		return wrap(escapeValue(strings.Join(creators, valueSeparator)))
	case "tags":
		var tags []string
		wanted := 0
		if parts[1] == "automatic" {
			wanted = 1
		}
		if list, ok := item["tags"].([]any); ok {
			for _, raw := range list {
				tag, _ := raw.(map[string]any)
				tagType := intValue(tag["type"])
				name, _ := tag["tag"].(string)
				if tagType == wanted {
					tags = append(tags, name)
				}
			}
		}
		return wrap(escapeValue(strings.Join(tags, valueSeparator)))
	case "attachments":
		var paths []string
		if list, ok := item["attachments"].([]any); ok {
			for _, raw := range list {
				attachment, _ := raw.(map[string]any)
				localPath, _ := attachment["localPath"].(string)
				url, _ := attachment["url"].(string)
				if parts[1] == "path" {
					paths = append(paths, localPath)
				} else if parts[1] == "url" && localPath == "" {
					paths = append(paths, url)
				}
			}
		}
		return wrap(escapeValue(strings.Join(paths, valueSeparator)))
	case "notes":
		if !exportNotes {
			return wrap("")
		}
		var notes []string
		if list, ok := item["notes"].([]any); ok {
			for _, raw := range list {
				note, _ := raw.(map[string]any)
				text, _ := note["note"].(string)
				notes = append(notes, text)
			}
		}
		return wrap(escapeValue(strings.Join(notes, valueSeparator)))
	case "date":
		date, _ := item["date"].(string)
		if date != "" {
			if iso, ok := strToISO(parser, date); ok {
				return wrap(iso)
			}
			return wrap(escapeValue(date))
		}
		return wrap("")
	}
	if value, ok := stringField(item, field); ok && value != "" {
		return wrap(escapeValue(value))
	}
	return wrap("")
}

func stringField(item translate.Item, field string) (string, bool) {
	value, ok := item[field]
	if !ok || value == nil {
		return "", false
	}
	switch typed := value.(type) {
	case string:
		return typed, typed != ""
	case bool:
		if !typed {
			return "", false
		}
		return "true", true
	case float64:
		if typed == 0 {
			return "", false
		}
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		if typed == 0 {
			return "", false
		}
		return strconv.Itoa(typed), true
	}
	return fmt.Sprint(value), true
}

func strToISO(parser *cite.DateParser, value string) (string, bool) {
	date := parser.StrToDate(value)
	if date.Year == "" {
		return "", false
	}
	out := lpad(date.Year, 4)
	if date.HasMonth {
		out += "-" + lpad(strconv.Itoa(date.Month+1), 2)
		if date.HasDay && date.Day != 0 {
			out += "-" + lpad(strconv.Itoa(date.Day), 2)
		}
	}
	return out, true
}

func lpad(value string, length int) string {
	for len(value) < length {
		value = "0" + value
	}
	return value
}

func intValue(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	}
	return 0
}

func capitalize(name string) string {
	runes := []rune(name)
	if len(runes) == 0 {
		return name
	}
	if runes[0] >= 'a' && runes[0] <= 'z' {
		runes[0] -= 'a' - 'A'
	}
	var out strings.Builder
	for i, r := range runes {
		if i > 0 && r >= 'A' && r <= 'Z' && runes[i-1] >= 'a' && runes[i-1] <= 'z' {
			out.WriteString(" ")
		}
		out.WriteRune(r)
	}
	return out.String()
}

var newlineRe = regexp.MustCompile(`[\r\n]+`)
