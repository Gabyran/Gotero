package bibfields

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

const (
	ByType  = "by-type"
	PrefKey = "export.bibFieldsByType"

	otherTypes = "other"
)

type Group struct {
	ID       string
	Required []string
	Optional []string
}

type Profile map[string][]string

var groups = []Group{
	{"journalArticle", []string{"author", "title", "journal", "year"},
		[]string{"volume", "number", "pages", "month", "doi", "issn", "url", "abstract", "keywords", "language"}},
	{"conferencePaper", []string{"author", "title", "booktitle", "year"},
		[]string{"address", "pages", "editor", "volume", "series", "month", "publisher", "doi", "isbn", "url", "abstract", "keywords", "language"}},
	{"book", []string{"author", "title", "publisher", "year"},
		[]string{"editor", "address", "volume", "number", "series", "month", "doi", "isbn", "url", "abstract", "keywords", "language"}},
	{"bookSection", []string{"author", "title", "booktitle", "publisher", "year"},
		[]string{"editor", "pages", "address", "volume", "number", "series", "month", "doi", "isbn", "url", "abstract", "keywords", "language"}},
	{"thesis", []string{"author", "title", "school", "year"},
		[]string{"address", "month", "doi", "isbn", "url", "abstract", "keywords", "language"}},
	{"report", []string{"author", "title", "institution", "year"},
		[]string{"number", "address", "pages", "month", "doi", "isbn", "url", "abstract", "keywords", "language"}},
	{otherTypes, []string{"author", "title", "year"},
		[]string{"editor", "publisher", "address", "volume", "number", "pages", "series", "month", "doi", "isbn", "issn", "url", "abstract", "keywords", "language"}},
}

var alwaysWritten = []string{"file", "annote", "annotation", "translator", "edition", "type"}

var sharedNames = map[string]string{
	"journaltitle": "journal",
	"eventtitle":   "booktitle",
	"date":         "year",
	"issue":        "number",
	"location":     "address",
	"venue":        "address",
	"langid":       "language",
	"urldate":      "url",
}

func Groups() []Group { return groups }

func groupOf(itemType string) Group {
	for _, group := range groups {
		if group.ID == itemType {
			return group
		}
	}
	return groups[len(groups)-1]
}

func DefaultProfile() Profile {
	return Profile{
		"journalArticle":  {"volume", "number", "pages"},
		"conferencePaper": {"address", "pages"},
	}
}

func ParseProfile(raw string) Profile {
	var p Profile
	if json.Unmarshal([]byte(raw), &p) != nil || p == nil {
		return DefaultProfile()
	}
	return p
}

func (p Profile) String() string {
	raw, err := json.Marshal(p)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func (p Profile) Keeps(group Group, name string) bool {
	kept, chosen := p[group.ID]
	return !chosen || slices.Contains(group.Required, name) || slices.Contains(kept, name)
}

func (p Profile) omitted(itemType string, name string) bool {
	group := groupOf(itemType)
	if _, chosen := p[group.ID]; !chosen || slices.Contains(alwaysWritten, name) {
		return false
	}
	if shared, ok := sharedNames[name]; ok {
		name = shared
	}
	if itemType == "thesis" && name == "institution" {
		name = "school"
	}
	if group.ID == otherTypes && !slices.Contains(group.Optional, name) {
		return false
	}
	if name == "url" && keepsAddress(itemType) {
		return false
	}
	return !p.Keeps(group, name)
}

type Rules struct {
	names   Omitted
	profile Profile
}

type Filter struct {
	names    Omitted
	profile  Profile
	itemType string
}

func Parse(choices ...string) Rules {
	names := Omitted{}
	var profile Profile
	for _, choice := range choices {
		if strings.HasPrefix(strings.TrimSpace(choice), "{") {
			profile = ParseProfile(choice)
			continue
		}
		maps.Copy(names, Omit(choice))
	}
	return Rules{names: names, profile: profile}
}

func (r Rules) For(itemType string) Filter {
	return Filter{names: r.names.For(itemType), profile: r.profile, itemType: itemType}
}

func (f Filter) Omits(name string) bool {
	return f.names[name] || f.profile.omitted(f.itemType, name)
}

func Resolve(choice string, pref func(key, fallback string) string) string {
	if choice != ByType {
		return choice
	}
	return ParseProfile(pref(PrefKey, "")).String()
}
