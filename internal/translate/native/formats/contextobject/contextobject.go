package contextobject

import (
	"context"
	"fmt"
	"strings"

	"gotero/internal/translate/native"
)

const formatID = "24d9f058-3eb3-4d70-b78f-1ba1aef2128d"

var mapXMLtoKEV = map[string]string{
	"info:ofi/fmt:xml:xsd:book":         "info:ofi/fmt:kev:mtx:book",
	"info:ofi/fmt:xml:xsd:oai_dc":       "info:ofi/fmt:kev:mtx:dc",
	"info:ofi/fmt:xml:xsd:dissertation": "info:ofi/fmt:kev:mtx:dissertation",
	"info:ofi/fmt:xml:xsd:journal":      "info:ofi/fmt:kev:mtx:journal",
	"info:ofi/fmt:xml:xsd:patent":       "info:ofi/fmt:kev:mtx:patent",
	"info:ofi/fmt:xml:xsd:sch_svc":      "info:ofi/fmt:kev:mtx:sch_svc",
}

func init() {
	native.Register(native.Format{
		ID:       formatID,
		Label:    "XML ContextObject",
		Target:   "xml",
		Priority: 100,
		Detect:   detect,
		Import:   importData,
	})
}

func detect(text string) bool {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if i >= 100 {
			break
		}
		if strings.Contains(line, "info:ofi/fmt:xml:xsd:ctx") {
			return true
		}
	}
	return false
}

func isUnreserved(c byte) bool {
	switch {
	case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		return true
	}
	return strings.IndexByte("-_.!~*'()", c) >= 0
}

func encodeURIComponent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isUnreserved(c) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func decodeURIComponent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' || i+2 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		hi, ok1 := unhex(s[i+1])
		lo, ok2 := unhex(s[i+2])
		if !ok1 || !ok2 {
			b.WriteByte(s[i])
			continue
		}
		b.WriteByte(hi<<4 | lo)
		i += 2
	}
	return b.String()
}

func contextObjectToCOinS(node *xmlNode) string {
	pieces := []string{}
	pieces = append(pieces, "ctx_ver="+encodeURIComponent(node.attr("version")))
	format := textOf(node, ".//ctx:format")
	if mapped, ok := mapXMLtoKEV[format]; ok {
		format = mapped
	} else {
		format = "info:ofi/fmt:kev:mtx:journal"
	}
	pieces = append(pieces, "rft_val_fmt="+encodeURIComponent(format))
	for _, metadata := range node.find(".//ctx:metadata") {
		for _, field := range metadata.childrenNamed("*") {
			for _, leaf := range field.childrenNamed("*") {
				name := strings.Replace(leaf.name, ":", ".", 1)
				pieces = append(pieces, name+"="+encodeURIComponent(leaf.textContent()))
			}
		}
	}
	return strings.Join(pieces, "&")
}

type complexCreator struct {
	lastName      string
	firstName     string
	institutional bool
	offset        int
	creatorType   string
}

func newItemMap() map[string]any {
	return map[string]any{
		"creators": []any{},
		"tags":     []any{},
		"notes":    []any{},
	}
}

func parseContextObject(co string, item map[string]any) bool {
	parts := strings.Split(co, "&")
	itemType := ""
	for _, part := range parts {
		if strings.HasPrefix(part, "rft_val_fmt=") {
			switch decodeURIComponent(part[12:]) {
			case "info:ofi/fmt:kev:mtx:journal":
				itemType = "journalArticle"
			case "info:ofi/fmt:kev:mtx:book":
				switch {
				case contains(parts, "rft.genre=bookitem"):
					itemType = "bookSection"
				case contains(parts, "rft.genre=conference"), contains(parts, "rft.genre=proceeding"):
					itemType = "conferencePaper"
				case contains(parts, "rft.genre=report"):
					itemType = "report"
				case contains(parts, "rft.genre=document"):
					itemType = "document"
				default:
					itemType = "book"
				}
			case "info:ofi/fmt:kev:mtx:dissertation":
				itemType = "thesis"
			case "info:ofi/fmt:kev:mtx:patent":
				itemType = "patent"
			case "info:ofi/fmt:kev:mtx:dc":
				itemType = "webpage"
			}
			if itemType != "" {
				break
			}
		}
	}
	if itemType == "" {
		return false
	}
	item["itemType"] = itemType

	pagesKey := ""
	complex := []*complexCreator{}

	for _, part := range parts {
		keyVal := strings.SplitN(part, "=", 2)
		key := keyVal[0]
		if len(keyVal) < 2 {
			continue
		}
		value := decodeURIComponent(strings.NewReplacer("+", " ", "%2B", " ", "%2b", " ").Replace(keyVal[1]))
		if value == "" {
			continue
		}
		switch key {
		case "rft_id":
			firstEight := strings.ToLower(substr(value, 0, 8))
			switch {
			case firstEight == "info:doi":
				item["DOI"] = value[9:]
			case firstEight == "urn:isbn":
				item["ISBN"] = value[9:]
			case strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://"):
				item["url"] = value
			}
		case "rft.btitle":
			switch itemType {
			case "book", "report":
				item["title"] = value
			case "bookSection", "conferencePaper":
				item["publicationTitle"] = value
			}
		case "rft.atitle":
			if itemType == "journalArticle" || itemType == "bookSection" || itemType == "conferencePaper" {
				item["title"] = value
			}
		case "rft.jtitle":
			if itemType == "journalArticle" {
				item["publicationTitle"] = value
			}
		case "rft.stitle":
			if itemType == "journalArticle" {
				item["journalAbbreviation"] = value
			}
		case "rft.title":
			if itemType == "journalArticle" || itemType == "bookSection" || itemType == "conferencePaper" {
				item["publicationTitle"] = value
			} else {
				item["title"] = value
			}
		case "rft.date":
			if itemType == "patent" {
				item["issueDate"] = value
			} else {
				item["date"] = value
			}
		case "rft.volume":
			item["volume"] = value
		case "rft.issue":
			item["issue"] = value
		case "rft.pages":
			pagesKey = key
			item["pages"] = value
		case "rft.spage":
			if pagesKey != "rft.pages" {
				if pagesKey == "rft.epage" {
					if value != item["pages"] {
						item["pages"] = value + "-" + stringValue(item["pages"])
					}
				} else {
					item["pages"] = value
				}
				pagesKey = key
			}
		case "rft.epage":
			if pagesKey != "rft.pages" {
				if pagesKey == "rft.spage" {
					if value != item["pages"] {
						item["pages"] = stringValue(item["pages"]) + "-" + value
					}
				} else {
					item["pages"] = value
				}
				pagesKey = key
			}
		case "rft.issn":
			item["ISSN"] = value
		case "rft.eissn":
			if _, ok := item["ISSN"]; !ok {
				item["ISSN"] = value
			}
		case "rft.aulast", "rft.invlast":
			last := ""
			if len(complex) > 0 {
				last = complex[len(complex)-1].lastName
			}
			if len(complex) > 0 && last == "" && !complex[len(complex)-1].institutional {
				complex[len(complex)-1].lastName = value
			} else {
				creatorType := "author"
				if key == "rft.invlast" {
					creatorType = "inventor"
				}
				complex = append(complex, &complexCreator{lastName: value, creatorType: creatorType, offset: len(creatorsOf(item))})
			}
		case "rft.aufirst", "rft.invfirst":
			first := ""
			if len(complex) > 0 {
				first = complex[len(complex)-1].firstName
			}
			if len(complex) > 0 && first == "" && !complex[len(complex)-1].institutional {
				complex[len(complex)-1].firstName = value
			} else {
				creatorType := "author"
				if key == "rft.invfirst" {
					creatorType = "inventor"
				}
				complex = append(complex, &complexCreator{firstName: value, creatorType: creatorType, offset: len(creatorsOf(item))})
			}
		case "rft.au", "rft.creator", "rft.contributor", "rft.inventor":
			creatorType := "author"
			if key == "rft.contributor" {
				creatorType = "contributor"
			} else if key == "rft.inventor" {
				creatorType = "inventor"
			}
			pushCreator(item, cleanAuthor(value, creatorType, strings.Contains(value, ",")))
		case "rft.aucorp":
			complex = append(complex, &complexCreator{lastName: value, institutional: true})
		case "rft.isbn":
			if _, ok := item["ISBN"]; !ok {
				item["ISBN"] = value
			}
		case "rft.pub", "rft.publisher":
			item["publisher"] = value
		case "rft.place":
			item["place"] = value
		case "rft.tpages":
			item["numPages"] = value
		case "rft.edition":
			item["edition"] = value
		case "rft.series":
			if itemType == "report" {
				item["seriesTitle"] = value
			} else {
				item["series"] = value
			}
		default:
			switch itemType {
			case "thesis":
				if key == "rft.inst" {
					item["publisher"] = value
				} else if key == "rft.degree" {
					item["type"] = value
				}
			case "patent":
				switch key {
				case "rft.assignee":
					item["assignee"] = value
				case "rft.number":
					item["patentNumber"] = value
				case "rft.appldate":
					item["date"] = value
				}
			default:
				switch key {
				case "rft.identifier":
					if len(value) > 8 {
						switch {
						case strings.HasPrefix(value, "ISBN "):
							item["ISBN"] = value[5:]
						case strings.HasPrefix(value, "ISSN "):
							item["ISSN"] = value[5:]
						case strings.HasPrefix(value, "urn:doi:"):
							item["DOI"] = value[4:]
						case strings.HasPrefix(value, "http://"), strings.HasPrefix(value, "https://"):
							item["url"] = value
						}
					}
				case "rft.description":
					item["abstractNote"] = value
				case "rft.rights":
					item["rights"] = value
				case "rft.language":
					item["language"] = value
				case "rft.subject":
					pushTag(item, value)
				case "rft.type":
					if native.Schema().Type(value) != nil {
						item["itemType"] = value
						itemType = value
					}
				case "rft.source":
					item["publicationTitle"] = value
				}
			}
		}
	}

	inserted := 0
	for _, entry := range complex {
		pushMe := true
		for _, existing := range creatorsOf(item) {
			creator, _ := existing.(map[string]any)
			lastName, _ := creator["lastName"].(string)
			firstName, _ := creator["firstName"].(string)
			if lastName != entry.lastName || firstName == "" {
				continue
			}
			if (firstName == "" && entry.firstName == "") ||
				(len(firstName) >= len(entry.firstName) && strings.HasPrefix(firstName, entry.firstName)) {
				pushMe = false
				break
			}
		}
		if pushMe {
			creator := map[string]any{}
			if entry.institutional {
				creator["lastName"] = entry.lastName
				creator["isInstitution"] = true
				creator["fieldMode"] = 1
			} else {
				if entry.lastName != "" {
					creator["lastName"] = entry.lastName
				}
				if entry.firstName != "" {
					creator["firstName"] = entry.firstName
				}
				if entry.creatorType != "" {
					creator["creatorType"] = entry.creatorType
				}
			}
			spliceCreator(item, entry.offset+inserted, creator)
			inserted++
		}
	}
	return true
}

func creatorsOf(item map[string]any) []any {
	list, _ := item["creators"].([]any)
	return list
}

func pushCreator(item map[string]any, creator map[string]any) {
	item["creators"] = append(creatorsOf(item), creator)
}

func pushTag(item map[string]any, tag string) {
	list, _ := item["tags"].([]any)
	item["tags"] = append(list, tag)
}

func spliceCreator(item map[string]any, index int, creator map[string]any) {
	list := creatorsOf(item)
	if index < 0 {
		index = 0
	}
	if index > len(list) {
		index = len(list)
	}
	out := make([]any, 0, len(list)+1)
	out = append(out, list[:index]...)
	out = append(out, creator)
	out = append(out, list[index:]...)
	item["creators"] = out
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func substr(s string, start, length int) string {
	if start > len(s) {
		return ""
	}
	end := start + length
	if end > len(s) {
		end = len(s)
	}
	return s[start:end]
}

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func Parse(text string) ([]map[string]any, error) {
	doc, err := parseXML(text)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, object := range doc.find("//ctx:context-object") {
		co := contextObjectToCOinS(object)
		item := newItemMap()
		if !parseContextObject(co, item) {
			continue
		}
		if abbreviation, _ := item["journalAbbreviation"].(string); abbreviation != "" {
			if title, _ := item["publicationTitle"].(string); title == "" {
				item["publicationTitle"] = abbreviation
			}
		}
		items = append(items, item)
	}
	return items, nil
}

func importData(_ context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	items, err := Parse(in.Text)
	if err != nil {
		return nil, err
	}
	return &native.ImportOutput{Items: native.APIJSONAll(items)}, nil
}
