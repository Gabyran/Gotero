package rdf

import (
	"strconv"
	"strings"

	"gotero/internal/translate/native/formats/rdfcore"
)

const datasetType = "dataset"

type typeInfo struct {
	itemType                   string
	container                  rdfcore.Term
	containerPeriodical        rdfcore.Term
	containerPublicationVolume rdfcore.Term
	containerPublicationIssue  rdfcore.Term
	isPartOf                   []rdfcore.Term
}

type typeGuess struct {
	zotero, bib, bibo, so, dc, eprints, og, prism string
	zoteroGuess, bibGuess, soGuess, dcGuess       string
	ogGuess, prismGuess                           string
}

func (t *typeGuess) value() string {
	for _, v := range []string{
		t.zotero, t.bib, t.prism, t.eprints, t.og, t.dc, t.so,
		t.zoteroGuess, t.bibGuess, t.prismGuess, t.ogGuess, t.dcGuess, t.soGuess,
	} {
		if v != "" {
			return v
		}
	}
	return ""
}

func (p *importer) getNodeByType(nodes []rdfcore.Term, types ...string) rdfcore.Term {
	for _, node := range nodes {
		typ := p.nodeType(node)
		if typ == "" {
			continue
		}
		for _, want := range types {
			if typ == want {
				return node
			}
		}
	}
	return nil
}

func (p *importer) detectType(newItem map[string]any, node rdfcore.Term) typeInfo {
	ret := typeInfo{}
	if node == nil {
		return ret
	}

	isPartOf := p.first([]rdfcore.Term{node}, []string{nsDCTerm + "isPartOf", nsSchema + "isPartOf"})
	if len(isPartOf) > 0 {
		var processed []rdfcore.Term
		for i := 0; i < len(isPartOf); i++ {
			dup := false
			for _, done := range processed {
				if done.NT() == isPartOf[i].NT() {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			subParts := p.first([]rdfcore.Term{isPartOf[i]}, []string{nsDCTerm + "isPartOf", nsSchema + "isPartOf"})
			isPartOf = append(isPartOf, subParts...)
			processed = append(processed, isPartOf[i])
		}
		self := rdfcore.ResourceURI(p.store, node)
		var kept []rdfcore.Term
		for _, part := range isPartOf {
			if rdfcore.ResourceURI(p.store, part) == self {
				continue
			}
			kept = append(kept, part)
		}
		isPartOf = kept
	}

	var container rdfcore.Term
	var containerPeriodical, containerPublicationVolume, containerPublicationIssue rdfcore.Term
	t := typeGuess{}

	typ := p.firstString([]rdfcore.Term{node}, []string{nsRDF + "type"})
	if typ != "" {
		pref := ""
		switch {
		case strings.HasPrefix(typ, nsBib):
			pref = nsBib
		case strings.HasPrefix(typ, nsBibo):
			pref = nsBibo
		case strings.HasPrefix(typ, nsSchema):
			pref = nsSchema
		case typ == nsZ+"Attachment":
			pref = nsZ
		}
		kind := strings.ToLower(strings.TrimPrefix(typ, pref))
		switch kind {
		case "book", "thesis", "letter", "manuscript", "interview", "report", "patent", "map":
			if pref == nsBib || pref == nsBibo {
				t.bib = kind
			}
			if pref == nsZ {
				t.zotero = kind
			}
			if pref == nsSchema {
				t.so = kind
			}
		case "booksection":
			t.bib = "bookSection"
			container = p.getNodeByType(isPartOf, nsBib+"Book")
		case "motionpicture":
			t.bib = "film"
		case "image", "illustration":
			t.bib = "artwork"
		case "legislation":
			t.bib = "statute"
		case "recording":
			t.bib = "audioRecording"
		case "memo":
			t.bib = "note"
		case "document":
			container = p.getNodeByType(isPartOf, nsBib+"CourtReporter", nsBibo+"CourtReporter")
			if container != nil {
				t.bib = "case"
			} else if p.firstString([]rdfcore.Term{node}, []string{nsBibo + "isbn10", nsBibo + "isbn13"}) != "" {
				t.bib = "book"
			} else {
				t.bib = "webpage"
			}
		case "newsarticle", "analysisnewsarticle", "backgroundnewsarticle", "opinionnewsarticle",
			"reportagenewsarticle", "reviewnewsarticle":
			t.so = "newspaperArticle"
		case "scholarlyarticle", "medicalscholarlyarticle":
			t.so = "journalArticle"
			containerPublicationIssue = p.getNodeByType(isPartOf, nsSchema+"PublicationIssue")
			containerPublicationVolume = p.getNodeByType(isPartOf, nsSchema+"PublicationVolume")
			containerPeriodical = p.getNodeByType(isPartOf, nsSchema+"Periodical")
			container = p.getNodeByType(isPartOf, nsSchema+"PublicationIssue", nsSchema+"PublicationVolume", nsSchema+"Periodical")
		case "chapter":
			t.so = "bookSection"
			container = p.getNodeByType(isPartOf, nsSchema+"Book")
		case "socialmediaposting", "blogposting", "liveblogposting":
			t.so = "blogPost"
		case "discussionforumposting":
			t.so = "forumPost"
		case "techarticle", "apireference":
			t.soGuess = "report"
		case "clip", "movieclip", "videogameclip":
			t.soGuess = "videoRecording"
		case "tvclip", "tvepisode":
			t.so = "tvBroadcast"
		case "tvseries", "episode":
			t.soGuess = "tvBroadcast"
		case "radioclip", "radioepisode":
			t.so = "radioBroadcast"
		case "radioseries":
			t.soGuess = "radioBroadcast"
		case "presentationdigitaldocument":
			t.soGuess = "presentation"
		case "message", "emailmessage":
			t.so = "email"
		case "movie":
			t.so = "film"
		case "musicrecording", "musicalbum", "audiobook", "audioobject":
			t.so = "audioRecording"
		case "softwareapplication", "mobileapplication", "videogame", "webapplication", "softwaresourcecode":
			t.so = "computerProgram"
		case "painting", "photograph", "visualartwork", "sculpture":
			t.so = "artwork"
		case "datacatalog", "dataset":
			t.so = datasetType
		case "article":
			container = p.getNodeByType(isPartOf, nsBib+"Journal", nsBibo+"Journal")
			if container != nil {
				t.bib = "journalArticle"
				break
			}
			container = p.getNodeByType(isPartOf, nsBib+"Periodical", nsBibo+"Periodical")
			if container != nil {
				t.bib = "magazineArticle"
				break
			}
			container = p.getNodeByType(isPartOf, nsBib+"Newspaper", nsBibo+"Newspaper")
			if container != nil {
				t.bib = "newspaperArticle"
				break
			}
			if pref == nsSchema {
				container = p.getNodeByType(isPartOf, nsSchema+"PublicationIssue", nsSchema+"PublicationVolume")
				if container != nil {
					t.so = "journalArticle"
				} else {
					t.soGuess = "magazineArticle"
				}
			}
		case "attachment":
			t.zotero = "attachment"
			if path := p.first([]rdfcore.Term{node}, []string{nsZ + "path", nsRDF + "resource"}); len(path) > 0 {
				newItem["path"] = rdfcore.ResourceURI(p.store, path[0])
			}
			if charset := p.firstString([]rdfcore.Term{node}, []string{nsLink + "charset"}); charset != "" {
				newItem["charset"] = charset
			}
			if mime := p.firstString([]rdfcore.Term{node}, []string{nsLink + "type"}); mime != "" {
				newItem["mimeType"] = mime
			}
		}
	}

	typ = p.firstString([]rdfcore.Term{node}, []string{nsZ + "itemType", nsZ + "type"})
	if typ != "" && !isNumericPrefix(typ) && itemTypeExists(typ) {
		t.zotero = typ
		switch typ {
		case "encyclopediaArticle", "dictionaryEntry":
			container = p.getNodeByType(isPartOf, nsBib+"Book")
		case "conferencePaper":
			container = p.getNodeByType(isPartOf, nsBib+"Journal")
		}
	}

	typ = p.firstString([]rdfcore.Term{node}, []string{nsDC + "type", nsDC10 + "type", nsDCTerm + "type"})
	if typ != "" {
		if !isNumericPrefix(typ) && itemTypeExists(typ) {
			t.dc = typ
		} else {
			kind := strings.ToLower(strings.ReplaceAll(typ, " ", ""))
			switch kind {
			case "book", "patent", "report", "thesis":
				t.dc = kind
			case "bookitem":
				t.dc = "bookSection"
			case "conferenceitem", "conferencepaper", "conferenceposter":
				t.dc = "conferencePaper"
			case "dataset":
				t.dc = datasetType
			case "article", "journalitem", "journalarticle", "submittedjournalarticle", "text.serial.journal":
				t.dc = "journalArticle"
			case "newsitem":
				t.dc = "newspaperArticle"
			case "scholarlytext":
				t.dc = "journalArticle"
			case "workingpaper":
				t.dc = "report"
			case "musicitem":
				t.dcGuess = "audioRecording"
			case "artdesignitem":
				t.dcGuess = "artwork`"
			case "authoredbook":
				t.dc = "book"
			case "bookchapter":
				t.dc = "bookSection"
			case "bachelorthesis", "masterthesis", "doctoralthesis":
				t.dc = "thesis"
			case "electronicbook":
				t.dc = "book"
			case "homepage", "webpage":
				t.dc = "webpage"
			case "illustration":
				t.dc = "artwork"
			case "map":
				t.dc = "map"
			case "event":
				t.dcGuess = "presentation"
			case "image":
				t.dcGuess = "artwork"
			case "movingimage":
				t.dcGuess = "videoRecording"
			case "software":
				t.dcGuess = "computerProgram"
			case "sound":
				t.dcGuess = "audioRecording"
			case "stillimage":
				t.dcGuess = "artwork"
			case "text":
				t.dcGuess = "journalArticle"
			}
		}
	}

	typ = p.firstString([]rdfcore.Term{node}, []string{nsEprints + "type"})
	if typ != "" {
		switch typ {
		case "book", "patent", "report", "thesis":
			t.eprints = typ
		case "bookitem":
			t.eprints = "bookSection"
		case "conferenceitem", "conferencepaper", "conferenceposter":
			t.eprints = "conferencePaper"
		case "dataset":
			t.eprints = datasetType
		case "journalitem", "journalarticle", "submittedjournalarticle", "article":
			t.eprints = "journalArticle"
		case "newsitem":
			t.eprints = "newspaperArticle"
		case "scholarlytext":
			t.eprints = "journalArticle"
		case "workingpaper":
			t.eprints = "report"
		case "techreport":
			t.eprints = "report"
		case "bookedit", "proceedings":
			t.eprints = "book"
		case "book_section":
			t.eprints = "bookSection"
		case "ad_item":
			t.eprints = "artwork"
		case "mu_item":
			t.eprints = "audioRecording"
		case "confpaper", "conference_item":
			if p.firstString([]rdfcore.Term{node}, []string{nsEprints + "ispublished"}) == "unpub" {
				t.eprints = "presentation"
			} else {
				t.eprints = "conferencePaper"
			}
		}
	}

	typ = p.firstString([]rdfcore.Term{node}, []string{nsOG + "type"})
	switch typ {
	case "video.movie", "video.episode", "video.tv_show", "video.other":
		t.og = "videoRecording"
	case "article":
		t.ogGuess = "journalArticle"
	case "book":
		t.og = "book"
	case "music.song", "music.album":
		t.og = "audioRecording"
	case "website":
		t.og = "webpage"
	}

	typ = p.firstString([]rdfcore.Term{node}, []string{nsPrism + "aggregationtype", nsPrism20 + "aggregationtype", nsPrism21 + "aggregationtype"})
	switch typ {
	case "book":
		t.prism = "bookSection"
	case "feed":
		t.prismGuess = "blogPost"
	case "journal":
		t.prism = "journalArticle"
	case "magazine":
		t.prism = "magazineArticle"
	case "newsletter":
		t.prism = "newspaperArticle"
	}

	typ = p.firstString([]rdfcore.Term{node}, []string{nsPrism + "genre", nsPrism20 + "genre", nsPrism21 + "genre"})
	switch typ {
	case "abstract", "acknowledgements", "authorbio", "bibliography", "index", "tableofcontents":
		t.prism = "bookSection"
	case "autobiography", "biography":
		t.prism = "book"
	case "blogentry":
		t.prism = "blogPost"
	case "homepage", "webliography":
		t.prism = "webpage"
	case "interview":
		t.prism = "interview"
	case "letters":
		t.prism = "letter"
	case "adaptation", "analysis":
		t.prismGuess = "journalArticle"
	case "column", "newsbulletin", "opinion":
		t.prismGuess = "newspaperArticle"
	case "coverstory", "essay", "feature", "insidecover":
		t.prismGuess = "magazineArticle"
	}

	typ = p.firstString([]rdfcore.Term{node}, []string{nsPrism + "platform", nsPrism20 + "platform", nsPrism21 + "platform"})
	switch typ {
	case "broadcast":
		t.prismGuess = "tvBroadcast"
	case "web":
		t.prismGuess = "webpage"
	}

	itemType := t.value()

	if container == nil {
		switch itemType {
		case "blogPost":
			container = p.getNodeByType(isPartOf, nsZ+"Blog")
		case "forumPost":
			container = p.getNodeByType(isPartOf, nsZ+"Forum")
		case "webpage":
			container = p.getNodeByType(isPartOf, nsZ+"Website")
		case "bookSection":
			container = p.getNodeByType(isPartOf, nsBib+"Book")
		case "case":
			container = p.getNodeByType(isPartOf, nsBib+"CourtReporter", nsBibo+"CourtReporter")
		case "journalArticle":
			container = p.getNodeByType(isPartOf, nsBib+"Journal", nsBibo+"Journal")
		case "magazineArticle":
			container = p.getNodeByType(isPartOf, nsBib+"Periodical", nsBibo+"Periodical", nsSchema+"Periodical")
		case "newspaperArticle":
			container = p.getNodeByType(isPartOf, nsBib+"Newspaper", nsBibo+"Newspaper")
		}
	}

	ret.itemType = itemType
	ret.container = container
	ret.containerPeriodical = containerPeriodical
	ret.containerPublicationVolume = containerPublicationVolume
	ret.containerPublicationIssue = containerPublicationIssue
	ret.isPartOf = isPartOf
	return ret
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
