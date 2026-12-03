package citavi

import (
	"context"
	"regexp"
	"strings"

	"gotero/internal/translate"
	"gotero/internal/translate/native"
)

const (
	ID       = "e7243cef-a709-4a46-ba46-1b1318051bec"
	Label    = "Citavi 5 XML"
	Target   = "xml"
	Priority = 100
)

func init() {
	native.Register(native.Format{
		ID:             ID,
		Label:          Label,
		Target:         Target,
		Priority:       Priority,
		DisplayOptions: map[string]any{},
		Detect:         detect,
		Import:         importData,
	})
}

func detect(text string) bool {
	if len(text) > 1000 {
		text = text[:1000]
	}
	return strings.Contains(text, "<CitaviExchangeData")
}

var typeMapping = map[string]string{
	"ArchiveMaterial":               "manuscript",
	"AudioBook":                     "book",
	"AudioOrVideoDocument":          "document",
	"Book":                          "book",
	"BookEdited":                    "book",
	"Broadcast":                     "tvBroadcast",
	"CollectedWorks":                "book",
	"ComputerProgram":               "computerProgram",
	"ConferenceProceedings":         "book",
	"Contribution":                  "bookSection",
	"ContributionInLegalCommentary": "bookSection",
	"CourtDecision":                 "case",
	"File":                          "manuscript",
	"InternetDocument":              "webpage",
	"InterviewMaterial":             "interview",
	"JournalArticle":                "journalArticle",
	"Lecture":                       "presentation",
	"LegalCommentary":               "book",
	"Manuscript":                    "manuscript",
	"Map":                           "map",
	"Movie":                         "videoRecording",
	"MusicTrack":                    "audioRecording",
	"MusicAlbum":                    "audioRecording",
	"NewsAgencyReport":              "report",
	"NewspaperArticle":              "newspaperArticle",
	"Patent":                        "patent",
	"PersonalCommunication":         "email",
	"PressRelease":                  "report",
	"RadioPlay":                     "podcast",
	"SpecialIssue":                  "book",
	"Standard":                      "report",
	"StatuteOrRegulation":           "statute",
	"Thesis":                        "thesis",
	"Unknown":                       "document",
	"UnpublishedWork":               "report",
}

var pagesStripRe = regexp.MustCompile(`[^0-9\-–]`)

func extractPages(text string) string {
	if text == "" {
		return ""
	}
	parts := strings.Split(text, "\n")
	return pagesStripRe.ReplaceAllString(parts[len(parts)-1], "")
}

func addExtraLine(item map[string]any, prefix, text string) {
	if text == "" {
		return
	}
	extra, _ := item["extra"].(string)
	item["extra"] = extra + prefix + ": " + text + "\n"
}

func splitIDs(value string) []string {
	return strings.Split(value, ";")
}

type unfinishedItem struct {
	id   string
	item map[string]any
}

type importer struct {
	doc          *doc
	itemIDs      map[string]map[string]any
	itemTypes    map[string]string
	rememberTags map[string][]string
	keys         map[string]string
	unfinished   []unfinishedItem
	collections  []translate.Collection
	atts         []translate.Attachment
	out          []translate.Item
}

func (im *importer) attachName(ids string) []string {
	var out []string
	if ids == "" {
		return out
	}
	for _, id := range splitIDs(ids)[1:] {
		out = append(out, im.name(im.doc.getElementByID(id)))
	}
	return out
}

func (im *importer) name(node *xnode) string {
	if node == nil {
		return ""
	}
	return im.doc.text([]*xnode{node}, "Name")
}

func (im *importer) attachPersons(item map[string]any, ids, creatorType string) {
	if ids == "" {
		return
	}
	creators, _ := item["creators"].([]any)
	for _, id := range splitIDs(ids)[1:] {
		person := im.doc.getElementByID(id)
		if person == nil {
			continue
		}
		lastName := im.doc.text([]*xnode{person}, "LastName")
		firstName := im.doc.text([]*xnode{person}, "FirstName")
		middleName := im.doc.text([]*xnode{person}, "MiddleName")
		if firstName != "" && lastName != "" {
			if middleName != "" {
				firstName += " " + middleName
			}
			creators = append(creators, map[string]any{
				"lastName":    lastName,
				"firstName":   firstName,
				"creatorType": creatorType,
			})
		}
		if firstName == "" && lastName != "" {
			creators = append(creators, map[string]any{
				"lastName":    lastName,
				"creatorType": creatorType,
				"fieldMode":   1,
			})
		}
	}
	item["creators"] = creators
}

func (im *importer) rememberTagsFor(item map[string]any, id string) {
	if tags, ok := im.rememberTags[id]; ok {
		current, _ := item["tags"].([]any)
		for _, tag := range tags {
			current = append(current, tag)
		}
		item["tags"] = current
	}
}

func (im *importer) importItems(references []*xnode) {
	for _, reference := range references {
		typeName := im.doc.text([]*xnode{reference}, "ReferenceType")
		itemType, ok := typeMapping[typeName]
		if !ok {
			itemType = "journalArticle"
		}
		item := map[string]any{"itemType": itemType}
		itemID := im.doc.text([]*xnode{reference}, "@id")
		item["creators"] = []any{}
		item["tags"] = []any{}

		title := im.doc.text([]*xnode{reference}, "Title")
		if subtitle := im.doc.text([]*xnode{reference}, "Subtitle"); subtitle != "" {
			title += ": " + subtitle
		}
		im.set(item, "title", title)
		im.set(item, "abstractNote", im.doc.text([]*xnode{reference}, "Abstract"))
		im.set(item, "url", im.doc.text([]*xnode{reference}, "OnlineAddress"))
		im.set(item, "volume", im.doc.text([]*xnode{reference}, "Volume"))
		im.set(item, "issue", im.doc.text([]*xnode{reference}, "Number"))
		im.set(item, "DOI", im.doc.text([]*xnode{reference}, "DOI"))
		im.set(item, "ISBN", im.doc.text([]*xnode{reference}, "ISBN"))
		im.set(item, "edition", im.doc.text([]*xnode{reference}, "Edition"))
		im.set(item, "place", im.doc.text([]*xnode{reference}, "PlaceOfPublication"))
		im.set(item, "numberOfVolumes", im.doc.text([]*xnode{reference}, "NumberOfVolumes"))

		addExtraLine(item, "PMID", im.doc.text([]*xnode{reference}, "PubMedID"))
		addExtraLine(item, "Citation Key", im.doc.text([]*xnode{reference}, "BibTeXKey"))

		im.set(item, "pages", extractPages(im.doc.text([]*xnode{reference}, "PageRange")))
		im.set(item, "numPages", extractPages(im.doc.text([]*xnode{reference}, "PageCount")))

		date := im.doc.text([]*xnode{reference}, "DateForSorting")
		if date == "" {
			date = im.doc.text([]*xnode{reference}, "Date")
		}
		if date == "" {
			date = im.doc.text([]*xnode{reference}, "Year")
		}
		im.set(item, "date", date)
		im.set(item, "accessDate", im.doc.text([]*xnode{reference}, "AccessDate"))

		var notes []any
		for _, field := range []string{"Notes", "TableOfContents", "Evaluation"} {
			if note := im.doc.text([]*xnode{reference}, field); note != "" {
				notes = append(notes, map[string]any{"note": note, "tags": []any{"#" + field}})
			}
		}

		if seriesID := im.doc.text([]*xnode{reference}, "SeriesTitleID"); seriesID != "" {
			im.set(item, "series", im.name(im.doc.getElementByID(seriesID)))
		}
		if periodicalID := im.doc.text([]*xnode{reference}, "PeriodicalID"); periodicalID != "" {
			periodical := im.doc.getElementByID(periodicalID)
			if periodical != nil {
				nodes := []*xnode{periodical}
				im.set(item, "publicationTitle", im.doc.text(nodes, "Name"))
				im.set(item, "ISSN", im.doc.text(nodes, "ISSN"))
				abbr := im.doc.text(nodes, "StandardAbbreviation")
				if abbr == "" {
					abbr = im.doc.text(nodes, "UserAbbreviation1")
				}
				if abbr == "" {
					abbr = im.doc.text(nodes, "UserAbbreviation2")
				}
				im.set(item, "journalAbbreviation", abbr)
			}
		}

		quote := regexp.QuoteMeta(itemID)
		im.attachPersons(item,
			im.doc.text(nil, `//ReferenceAuthors/OnetoN[starts-with(text(), "`+quote+`")]`), "author")
		im.attachPersons(item,
			im.doc.text(nil, `//ReferenceEditors/OnetoN[starts-with(text(), "`+quote+`")]`), "editor")
		im.attachPersons(item,
			im.doc.text(nil, `//ReferenceCollaborators/OnetoN[starts-with(text(), "`+quote+`")]`), "contributor")
		im.attachPersons(item,
			im.doc.text(nil, `//ReferenceOrganizations/OnetoN[starts-with(text(), "`+quote+`")]`), "contributor")

		if publishers := im.doc.text(nil, `//ReferencePublishers/OnetoN[starts-with(text(), "`+quote+`")]`); publishers != "" {
			item["publisher"] = strings.Join(im.attachName(publishers), "; ")
		}

		if keywords := im.doc.text(nil, `//ReferenceKeywords/OnetoN[starts-with(text(), "`+quote+`")]`); keywords != "" {
			tags := []any{}
			for _, keyword := range im.attachName(keywords) {
				tags = append(tags, keyword)
			}
			item["tags"] = tags
		}
		im.rememberTagsFor(item, itemID)

		for _, citation := range im.doc.query(nil, `//KnowledgeItem[ReferenceID="`+quote+`"]`) {
			nodes := []*xnode{citation}
			noteObject := map[string]any{}
			citationID := im.doc.text(nodes, "@id")
			title := im.doc.text(nodes, "CoreStatement")
			text := im.doc.text(nodes, "Text")
			pages := extractPages(im.doc.text(nodes, "PageRange"))
			note := ""
			if title != "" {
				note += "<h1>" + title + "</h1>\n"
			}
			if text != "" {
				note += "<p>" + text + "</p>\n"
			}
			if pages != "" {
				note += "<i>" + pages + "</i>"
			}
			if tags, ok := im.rememberTags[citationID]; ok {
				noteObject["tags"] = tags
			}
			if note != "" {
				noteObject["note"] = note
				notes = append(notes, noteObject)
			}
		}

		var onlyLibraryInfo []string
		var onlyCallNumber []string
		var attachments []any
		for _, location := range im.doc.query(nil, `//Locations/Location[ReferenceID="`+quote+`"]`) {
			nodes := []*xnode{location}
			address := im.doc.text(nodes, "Address")
			addressType := im.doc.text(nodes, "MirrorsReferencePropertyId")
			if address != "" {
				if addressType == "Doi" && str(item, "DOI") == "" {
					item["DOI"] = address
				} else if addressType == "PubMedId" && !strings.Contains(str(item, "extra"), "PMID") {
					addExtraLine(item, "PMID", address)
				} else {
					if strings.HasPrefix(address, "http://") || strings.HasPrefix(address, "https://") {
						attachments = append(attachments, map[string]any{"url": address, "title": "Online"})
					} else {
						attachments = append(attachments, map[string]any{"path": address, "title": "Full Text"})
					}
				}
			}
			callNumber := im.doc.text(nodes, "CallNumber")
			libraryID := im.doc.text(nodes, "LibraryID")
			if callNumber != "" && libraryID != "" {
				item["callNumber"] = callNumber
				item["libraryCatalog"] = im.name(im.doc.getElementByID(libraryID))
			} else if callNumber != "" {
				onlyCallNumber = append(onlyCallNumber, callNumber)
			} else if libraryID != "" {
				onlyLibraryInfo = append(onlyLibraryInfo, im.name(im.doc.getElementByID(libraryID)))
			}
		}
		if str(item, "callNumber") == "" {
			if len(onlyCallNumber) > 0 {
				item["callNumber"] = onlyCallNumber[0]
			} else if len(onlyLibraryInfo) > 0 {
				item["libraryCatalog"] = onlyLibraryInfo[0]
			}
		}
		if len(attachments) > 0 {
			item["attachments"] = attachments
		}

		if doi := str(item, "DOI"); doi != "" && itemType != "journalArticle" && itemType != "conferencePaper" {
			addExtraLine(item, "DOI", doi)
		}

		if len(notes) > 0 {
			item["notes"] = notes
		}

		im.itemIDs[itemID] = item
		im.itemTypes[itemID] = typeName
		if typeName == "Contribution" {
			im.unfinished = append(im.unfinished, unfinishedItem{id: itemID, item: item})
		} else {
			im.complete(item, itemID)
		}
	}
}

func str(item map[string]any, field string) string {
	v, _ := item[field].(string)
	return v
}

func (im *importer) set(item map[string]any, field, value string) {
	if value == "" {
		return
	}
	itemType, _ := item["itemType"].(string)
	schema := native.Schema()
	target := field
	if !schema.ValidField(itemType, field) {
		if mapped := schema.FieldForBase(itemType, field); mapped != "" {
			target = mapped
		}
	}
	item[target] = value
}

func (im *importer) complete(item map[string]any, itemID string) {
	for key, value := range item {
		if text, ok := value.(string); ok {
			item[key] = strings.TrimSpace(text)
		}
	}
	items, atts := native.APIJSONWithAttachments(item)
	if len(items) > 0 {
		if key, ok := items[0]["key"].(string); ok {
			im.keys[itemID] = key
		}
	}
	im.out = append(im.out, items...)
	im.atts = append(im.atts, atts...)
}

func (im *importer) importUnfinished() {
	for _, pending := range im.unfinished {
		item := pending.item
		containerString := im.doc.text(nil,
			`//ReferenceReferences/OnetoN[contains(text(), "`+regexp.QuoteMeta(pending.id)+`")]`)
		if containerString != "" {
			containerID := strings.Split(containerString, ";")[0]
			containerItem := im.itemIDs[containerID]
			if containerItem != nil {
				if im.itemTypes[containerID] == "ConferenceProceedings" {
					item["itemType"] = "conferencePaper"
				}
				im.set(item, "publicationTitle", str(containerItem, "title"))
				im.set(item, "place", str(containerItem, "place"))
				im.set(item, "publisher", str(containerItem, "publisher"))
				im.set(item, "ISBN", str(containerItem, "ISBN"))
				im.set(item, "volume", str(containerItem, "volume"))
				im.set(item, "edition", str(containerItem, "edition"))
				im.set(item, "series", str(containerItem, "series"))
				creators, _ := containerItem["creators"].([]any)
				itemCreators, _ := item["creators"].([]any)
				for _, raw := range creators {
					creator, _ := raw.(map[string]any)
					copied := map[string]any{}
					for k, v := range creator {
						copied[k] = v
					}
					if copied["creatorType"] == "author" {
						copied["creatorType"] = "bookAuthor"
					}
					itemCreators = append(itemCreators, copied)
				}
				item["creators"] = itemCreators
			}
		}
		im.complete(item, pending.id)
	}
}

func (im *importer) importTasks(tasks []*xnode) {
	for _, task := range tasks {
		nodes := []*xnode{task}
		name := im.doc.text(nodes, "Name")
		dueDate := im.doc.text(nodes, "DueDate")
		note := ""
		if dueDate != "" {
			note = "<h1>" + name + " until " + dueDate + "</h1>"
		} else {
			note = "<h1>" + name + "</h1>"
		}
		if noteText := im.doc.text(nodes, "Notes"); noteText != "" {
			note += "\n" + noteText
		}
		im.out = append(im.out, translate.Item{"itemType": "note", "note": note})
	}
}

func (im *importer) importCategories(categories []*xnode) {
	hierarchy := im.doc.query(nil, "//CategoryCatgories/OnetoN")
	hierarchy = append(hierarchy, im.doc.query(nil, "//CategoryCategories/OnetoN")...)

	parentMap := map[string][]string{}
	for _, node := range hierarchy {
		lists := strings.Split(node.text(), ";")
		parentMap[lists[0]] = lists[1:]
	}

	collectionMap := map[string]int{}
	collections := make([]translate.Collection, 0, len(categories))
	var order []string
	for _, node := range categories {
		nodes := []*xnode{node}
		id := im.doc.text(nodes, "@id")
		collection := translate.Collection{Name: im.doc.text(nodes, "Name")}
		for _, referenceCategories := range im.doc.query(nil, `//ReferenceCategories/OnetoN[contains(text(), "`+regexp.QuoteMeta(id)+`")]`) {
			refid := strings.Split(referenceCategories.text(), ";")[0]
			if key, ok := im.keys[refid]; ok {
				collection.Items = append(collection.Items, key)
			}
		}
		collectionMap[id] = len(collections)
		order = append(order, id)
		collections = append(collections, collection)
	}

	added := map[string]bool{}
	children := map[int][]int{}
	for parentID, childIDs := range parentMap {
		parentIndex, ok := collectionMap[parentID]
		if !ok {
			continue
		}
		for _, childID := range childIDs {
			if childIndex, ok := collectionMap[childID]; ok {
				children[parentIndex] = append(children[parentIndex], childIndex)
				added[childID] = true
			}
		}
	}

	var build func(index int, level string, number int) translate.Collection
	build = func(index int, level string, number int) translate.Collection {
		collection := collections[index]
		label := ""
		if level == "" {
			label = itoa(number)
		} else {
			label = level + "." + itoa(number)
		}
		collection.Name = label + " " + collection.Name
		for i, childIndex := range children[index] {
			collection.Children = append(collection.Children, build(childIndex, label, i+1))
		}
		return collection
	}

	var roots []translate.Collection
	number := 1
	for _, id := range order {
		if added[id] {
			continue
		}
		roots = append(roots, build(collectionMap[id], "", number))
		number++
	}
	im.collections = roots
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func importData(ctx context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	root, err := parseXML(in.Text)
	if err != nil {
		return nil, err
	}
	out := &native.ImportOutput{Items: []translate.Item{}}
	if root == nil {
		return out, nil
	}
	d := &doc{root: root}
	im := &importer{
		doc:          d,
		itemIDs:      map[string]map[string]any{},
		itemTypes:    map[string]string{},
		rememberTags: map[string][]string{},
		keys:         map[string]string{},
	}

	for _, group := range d.query(nil, "//Groups/Group") {
		id := d.text([]*xnode{group}, "@id")
		name := d.text([]*xnode{group}, "Name")
		for _, referenceGroups := range d.query(nil,
			`//ReferenceGroups/OnetoN[contains(text(), "`+regexp.QuoteMeta(id)+`")]`) {
			refid := strings.Split(referenceGroups.text(), ";")[0]
			im.rememberTags[refid] = append(im.rememberTags[refid], name)
		}
		for _, knowledgeGroups := range d.query(nil,
			`//KnowledgeItemGroups/OnetoN[contains(text(), "`+regexp.QuoteMeta(id)+`")]`) {
			refid := strings.Split(knowledgeGroups.text(), ";")[0]
			im.rememberTags[refid] = append(im.rememberTags[refid], name)
		}
	}

	tasks := d.query(nil, "//TaskItems/TaskItem")
	categories := d.query(nil, "//Categories/Category")
	references := d.query(nil, "//References/Reference")

	im.importItems(references)
	im.importUnfinished()
	im.importTasks(tasks)
	im.importCategories(categories)

	out.Items = im.out
	out.Collections = im.collections
	out.Attachments = im.atts
	return out, nil
}
