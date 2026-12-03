package datacite

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"gotero/internal/translate/native"
)

const (
	id       = "b5b5808b-1c61-473d-9a02-e1f5ba7b8eef"
	label    = "Datacite JSON"
	target   = "json"
	priority = 100
)

var mappingTypes = map[string]string{
	"article":                "preprint",
	"book":                   "book",
	"chapter":                "bookSection",
	"article-journal":        "journalArticle",
	"article-magazine":       "magazineArticle",
	"article-newspaper":      "newspaperArticle",
	"thesis":                 "thesis",
	"entry-encyclopedia":     "encyclopediaArticle",
	"entry-dictionary":       "dictionaryEntry",
	"paper-conference":       "conferencePaper",
	"personal_communication": "letter",
	"manuscript":             "manuscript",
	"interview":              "interview",
	"motion_picture":         "film",
	"graphic":                "artwork",
	"webpage":                "webpage",
	"report":                 "report",
	"bill":                   "bill",
	"legal_case":             "case",
	"patent":                 "patent",
	"legislation":            "statute",
	"map":                    "map",
	"post-weblog":            "blogPost",
	"post":                   "forumPost",
	"song":                   "audioRecording",
	"speech":                 "presentation",
	"broadcast":              "radioBroadcast",
	"dataset":                "dataset",
}

var (
	schemaVersionRe = regexp.MustCompile(`^http://datacite\.org/schema/`)
	agencyRe        = regexp.MustCompile(`(?i)datacite`)
	schemaOrgRe     = regexp.MustCompile(`(?i)^(softwaresourcecode|softwareapplication|mobileapplication|videogame|webapplication)$`)
)

func init() {
	native.Register(native.Format{
		ID:       id,
		Label:    label,
		Target:   target,
		Priority: priority,
		Detect:   detect,
		Import:   importData,
	})
}

func detect(text string) bool {
	var data map[string]any
	if json.Unmarshal([]byte(text), &data) != nil {
		return false
	}
	if version, ok := data["schemaVersion"].(string); ok && schemaVersionRe.MatchString(version) {
		return true
	}
	if agency, ok := data["agency"].(string); ok && agencyRe.MatchString(agency) {
		return true
	}
	return false
}

func importData(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	var data map[string]any
	if err := json.Unmarshal([]byte(in.Text), &data); err != nil {
		return nil, err
	}
	item := convert(data)
	return &native.ImportOutput{Items: native.APIJSON(item)}, nil
}

func convert(data map[string]any) map[string]any {
	types := object(data["types"])
	itemType := "journalArticle"
	if citeproc, ok := types["citeproc"].(string); ok {
		if mapped, ok := mappingTypes[citeproc]; ok {
			itemType = mapped
		}
	}
	if schemaOrg, ok := types["schemaOrg"].(string); ok && schemaOrgRe.MatchString(schemaOrg) {
		itemType = "computerProgram"
	}
	if general, ok := types["resourceTypeGeneral"].(string); ok && general == "BookChapter" {
		itemType = "bookSection"
	}

	item := map[string]any{
		"itemType": itemType,
		"creators": []any{},
		"tags":     []any{},
	}

	title := ""
	alternateTitle := ""
	for _, raw := range list(data["titles"]) {
		entry := object(raw)
		value, _ := entry["title"].(string)
		if value == "" {
			continue
		}
		titleType, _ := entry["titleType"].(string)
		switch {
		case titleType == "":
			title = value + title
		case strings.ToLower(titleType) == "subtitle":
			title = title + ": " + value
		case alternateTitle == "":
			alternateTitle = value
		}
	}
	if title != "" {
		item["title"] = title
	} else if alternateTitle != "" {
		item["title"] = alternateTitle
	}

	if creators, ok := data["creators"].([]any); ok {
		for _, raw := range creators {
			creator := object(raw)
			family, _ := creator["familyName"].(string)
			given, _ := creator["givenName"].(string)
			name, _ := creator["name"].(string)
			nameType, _ := creator["nameType"].(string)
			switch {
			case family != "" && given != "":
				item["creators"] = append(item["creators"].([]any), map[string]any{
					"lastName": family, "firstName": given, "creatorType": "author",
				})
			case nameType == "Personal":
				item["creators"] = append(item["creators"].([]any), cleanAuthor(name, "author", true))
			case name != "":
				item["creators"] = append(item["creators"].([]any), map[string]any{
					"lastName": name, "creatorType": "author", "fieldMode": 1,
				})
			}
		}
	}

	if contributors, ok := data["contributors"].([]any); ok {
		for _, raw := range contributors {
			contributor := object(raw)
			role := "contributor"
			if contributorType, ok := contributor["contributorType"].(string); ok {
				switch strings.ToLower(contributorType) {
				case "editor":
					role = "editor"
				case "producer":
					role = "producer"
				}
			}
			item["creators"] = append(item["creators"].([]any), personCreator(contributor, role, false))
		}
	}

	switch publisher := data["publisher"].(type) {
	case map[string]any:
		setString(item, "publisher", publisher["name"])
	case string:
		setString(item, "publisher", publisher)
	}

	dates := map[string]string{}
	for _, raw := range list(data["dates"]) {
		entry := object(raw)
		dateType, _ := entry["dateType"].(string)
		date, _ := entry["date"].(string)
		dates[dateType] = date
	}
	date := firstNonEmpty(
		dates["Issued"], dates["Updated"], dates["Available"],
		dates["Accepted"], dates["Submitted"], dates["Created"],
	)
	if date == "" {
		date = toText(data["publicationYear"])
	}
	setString(item, "date", date)

	setString(item, "DOI", data["doi"])
	setString(item, "url", data["url"])
	setString(item, "language", data["language"])

	for _, raw := range list(data["subjects"]) {
		subject, _ := object(raw)["subject"].(string)
		if subject != "" {
			item["tags"] = append(item["tags"].([]any), subject)
		}
	}

	if formats := list(data["formats"]); len(formats) > 0 {
		var parts []string
		for _, raw := range formats {
			if value, ok := raw.(string); ok {
				parts = append(parts, value)
			}
		}
		setString(item, "medium", strings.Join(parts, ","))
	}
	if sizes := list(data["sizes"]); len(sizes) > 0 {
		var parts []string
		for _, raw := range sizes {
			if value, ok := raw.(string); ok {
				parts = append(parts, value)
			}
		}
		joined := strings.Join(parts, ", ")
		setString(item, "pages", joined)
		setString(item, "artworkSize", joined)
	}
	setString(item, "version", data["version"])
	if rights := list(data["rightsList"]); len(rights) > 0 {
		var parts []string
		for _, raw := range rights {
			value, _ := object(raw)["rights"].(string)
			parts = append(parts, value)
		}
		setString(item, "rights", strings.Join(parts, ", "))
	}

	descriptionNote := ""
	for _, raw := range list(data["descriptions"]) {
		entry := object(raw)
		description, _ := entry["description"].(string)
		descriptionType, _ := entry["descriptionType"].(string)
		if descriptionType == "Abstract" {
			setString(item, "abstractNote", description)
			continue
		}
		descriptionNote += "<h2>" + descriptionType + "</h2>\n" + description
	}
	if descriptionNote != "" {
		item["notes"] = []any{map[string]any{"note": descriptionNote}}
	}

	if container := object(data["container"]); container != nil {
		if containerType, _ := container["type"].(string); containerType == "Series" {
			setString(item, "publicationTitle", container["title"])
			setString(item, "volume", container["volume"])
			firstPage := toText(container["firstPage"])
			lastPage := toText(container["lastPage"])
			pages := firstPage + lastPage
			if current, _ := item["pages"].(string); current == "" && pages != "" {
				setString(item, "pages", pages)
			}
		}
		containerID := toText(container["identifier"])
		identifierType, _ := container["identifierType"].(string)
		if containerID != "" && identifierType != "" {
			switch identifierType {
			case "ISSN":
				setString(item, "ISSN", containerID)
			case "ISBN":
				setString(item, "ISBN", containerID)
			}
		}
	}

	for _, raw := range list(data["relatedItems"]) {
		container := object(raw)
		relationType, _ := container["relationType"].(string)
		if relationType != "IsPublishedIn" {
			continue
		}
		setString(item, "volume", container["volume"])
		titles := container["titles"]
		switch typed := titles.(type) {
		case []any:
			if len(typed) > 0 {
				setString(item, "publicationTitle", object(typed[0])["title"])
			}
		case map[string]any:
			setString(item, "publicationTitle", typed["title"])
		}
		if relatedIdentifier := object(container["relatedItemIdentifier"]); relatedIdentifier != nil {
			identifier := toText(relatedIdentifier["relatedItemIdentifier"])
			identifierType, _ := relatedIdentifier["relatedItemIdentifierType"].(string)
			switch identifierType {
			case "ISSN":
				setString(item, "ISSN", identifier)
			case "ISBN":
				setString(item, "ISBN", identifier)
			}
		}
		setString(item, "issue", container["issue"])
		if publicationYear := toText(container["publicationYear"]); publicationYear != "" {
			setString(item, "date", publicationYear)
		}
		firstPage := toText(container["firstPage"])
		lastPage := toText(container["lastPage"])
		if firstPage != "" && lastPage != "" {
			setString(item, "pages", firstPage+"-"+lastPage)
		} else {
			setString(item, "pages", firstPage+lastPage)
		}
		setString(item, "edition", container["edition"])
		if contributors, ok := container["contributor"].([]any); ok {
			for _, rawContributor := range contributors {
				contributor := object(rawContributor)
				role := "contributor"
				if contributorType, _ := contributor["contributorType"].(string); contributorType == "Editor" {
					role = "editor"
				}
				item["creators"] = append(item["creators"].([]any), personCreator(contributor, role, true))
			}
		}
		break
	}

	for _, raw := range list(data["relatedIdentifiers"]) {
		related := object(raw)
		identifier := toText(related["relatedIdentifier"])
		identifierType, _ := related["relatedIdentifierType"].(string)
		if current, _ := item["ISSN"].(string); current == "" && identifierType == "ISSN" {
			setString(item, "ISSN", identifier)
		}
		if current, _ := item["ISBN"].(string); current == "" && identifierType == "ISBN" {
			setString(item, "ISBN", identifier)
		}
	}

	item["creators"] = uniqueCreators(item["creators"].([]any))
	return item
}

func personCreator(person map[string]any, role string, useComma bool) map[string]any {
	family, _ := person["familyName"].(string)
	given, _ := person["givenName"].(string)
	name, _ := person["name"].(string)
	nameType, _ := person["nameType"].(string)
	switch {
	case family != "" && given != "":
		return map[string]any{"lastName": family, "firstName": given, "creatorType": role}
	case nameType == "Personal":
		return cleanAuthor(name, role, useComma)
	default:
		return map[string]any{"lastName": name, "creatorType": role, "fieldMode": 1}
	}
}

func uniqueCreators(creators []any) []any {
	seen := map[string]bool{}
	out := []any{}
	for _, raw := range creators {
		encoded, err := json.Marshal(raw)
		if err != nil {
			continue
		}
		key := string(encoded)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, raw)
	}
	return out
}

func object(value any) map[string]any {
	entry, _ := value.(map[string]any)
	return entry
}

func list(value any) []any {
	entries, _ := value.([]any)
	return entries
}

func setString(item map[string]any, key string, value any) {
	text := toText(value)
	if text == "" {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	table := native.Schema()
	itemType, _ := item["itemType"].(string)
	if specific := table.FieldForBase(itemType, key); specific != "" {
		key = specific
	}
	item[key] = text
}

func toText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case bool:
		if typed {
			return "true"
		}
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
