package bibtex

import (
	"sort"
	"strings"

	"gotero/internal/bibfields"
	"gotero/internal/connector"
)

type Options struct {
	BibLaTeX bool
	Omit     []string
}

type field struct {
	name  string
	value string
	macro bool
}

type entry struct {
	key    string
	typ    string
	fields []field
}

func Render(items []connector.Item, opts Options) []byte {
	entries := make([]entry, 0, len(items))
	for _, it := range items {
		if e, ok := buildEntry(it, opts); ok {
			entries = append(entries, e)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].key != entries[j].key {
			return entries[i].key < entries[j].key
		}
		return entries[i].typ < entries[j].typ
	})
	var b strings.Builder
	for i, e := range entries {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("@")
		b.WriteString(e.typ)
		b.WriteString("{")
		b.WriteString(e.key)
		b.WriteString(",\n")
		for _, f := range e.fields {
			b.WriteString("  ")
			b.WriteString(f.name)
			if f.macro {
				b.WriteString(" = " + f.value + ",\n")
				continue
			}
			b.WriteString(" = {")
			b.WriteString(f.value)
			b.WriteString("},\n")
		}
		b.WriteString("}\n")
	}
	return []byte(b.String())
}

func buildEntry(it connector.Item, opts Options) (entry, bool) {
	d := it.Data
	switch d.ItemType {
	case "attachment", "note", "annotation":
		return entry{}, false
	}
	if d.ParentItem != "" {
		return entry{}, false
	}
	key := plain(d.Field("citationKey"))
	if key == "" {
		key = it.Key
	}
	if key == "" {
		key = d.Key
	}
	e := entry{key: key, typ: bibType(d.ItemType, d.Field("thesisType"), opts.BibLaTeX)}
	omitted := bibfields.Parse(opts.Omit...).For(d.ItemType)
	add := func(name, value string) {
		if value != "" && !omitted.Omits(name) {
			e.fields = append(e.fields, field{name: name, value: value})
		}
	}
	addMacro := func(name, value string) {
		if value != "" && !omitted.Omits(name) {
			e.fields = append(e.fields, field{name: name, value: value, macro: true})
		}
	}
	add("title", protectCase(text(d.Field("title"))))
	add("author", creatorNames(d, "author"))
	add("editor", creatorNames(d, "editor"))
	if opts.BibLaTeX {
		add("journaltitle", text(d.Field("publicationTitle")))
	} else {
		add("journal", text(d.Field("publicationTitle")))
	}
	switch d.ItemType {
	case "bookSection":
		add("booktitle", text(d.Field("bookTitle")))
	case "conferencePaper":
		bt := d.Field("proceedingsTitle")
		if plain(bt) == "" {
			bt = d.Field("conferenceName")
		}
		add("booktitle", text(bt))
	}
	if opts.BibLaTeX {
		add("date", bibDate(plain(d.Field("date"))))
	} else {
		add("year", yearOf(plain(d.Field("date"))))
		addMacro("month", monthOf(plain(d.Field("date"))))
	}
	add("volume", text(d.Field("volume")))
	num := d.Field("issue")
	if num == "" && d.ItemType == "report" {
		num = d.Field("reportNumber")
	}
	if num == "" && (d.ItemType == "book" || d.ItemType == "bookSection") {
		num = d.Field("seriesNumber")
	}
	add("number", text(num))
	add("series", text(d.Field("series")))
	add("pages", text(pagesValue(d.Field("pages"))))
	add("publisher", text(d.Field("publisher")))
	if opts.BibLaTeX {
		add("location", text(d.Field("place")))
		if d.ItemType == "conferencePaper" {
			add("venue", text(d.Field("eventPlace")))
		}
	} else {
		place := d.Field("place")
		if held := d.Field("eventPlace"); d.ItemType == "conferencePaper" && plain(held) != "" {
			place = held
		}
		add("address", text(place))
	}
	if d.ItemType == "thesis" {
		if opts.BibLaTeX {
			add("institution", text(d.Field("university")))
		} else {
			add("school", text(d.Field("university")))
		}
	}
	if d.ItemType == "report" {
		add("institution", text(d.Field("institution")))
	}
	if opts.BibLaTeX {
		switch d.ItemType {
		case "thesis":
			add("type", text(d.Field("thesisType")))
		case "report":
			add("type", text(d.Field("reportType")))
		}
	}
	add("doi", plain(d.Field("DOI")))
	add("isbn", text(d.Field("ISBN")))
	add("issn", text(d.Field("ISSN")))
	add("url", plain(d.Field("url")))
	if opts.BibLaTeX {
		ad := plain(d.Field("accessDate"))
		if len(ad) > 10 {
			ad = ad[:10]
		}
		add("urldate", ad)
	}
	add("abstract", text(d.Field("abstractNote")))
	add("keywords", text(tagKeywords(d.Tags)))
	lang := text(d.Field("language"))
	if opts.BibLaTeX {
		add("langid", lang)
	} else {
		add("language", lang)
	}
	return e, true
}
