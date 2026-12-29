package bibmerge

import (
	"strings"

	"gotero/internal/citations"
	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/translate/native/formats/bibtex"
)

const (
	arXivDOIPrefix   = "10.48550/"
	shortTitleRunes  = 12
	similarWordShare = 0.6
)

type hit struct {
	item int
	by   Match
}

func matchAll(library []connector.ItemData, existing []int, incoming []connector.ItemData, tops []int) map[int]hit {
	found := map[int]hit{}
	claimed := map[int]bool{}
	rounds := []struct {
		by     Match
		id     func(connector.ItemData) string
		accept func(current, next connector.ItemData) bool
	}{
		{ByCitationKey, citationKey, sameWork},
		{ByDOI, doiOf, func(_, _ connector.ItemData) bool { return true }},
		{ByTitle, titleID, sameTitledWork},
	}
	for _, round := range rounds {
		index := map[string][]int{}
		for _, e := range existing {
			if id := round.id(library[e]); id != "" && !claimed[e] {
				index[id] = append(index[id], e)
			}
		}
		for _, i := range tops {
			if _, done := found[i]; done {
				continue
			}
			for _, e := range index[round.id(incoming[i])] {
				if claimed[e] || !round.accept(library[e], incoming[i]) {
					continue
				}
				found[i] = hit{item: e, by: round.by}
				claimed[e] = true
				break
			}
		}
	}
	return found
}

func foldedKeys(keys map[string]bool) map[string]bool {
	out := make(map[string]bool, len(keys))
	for key, taken := range keys {
		if taken {
			out[strings.ToLower(key)] = true
		}
	}
	return out
}

func citationKey(item connector.ItemData) string {
	return strings.ToLower(strings.TrimSpace(item.Field("citationKey")))
}

func doiOf(item connector.ItemData) string {
	if doi := item.Field("DOI"); doi != "" {
		return citations.NormalizeDOI(doi)
	}
	value, _ := extraValue(item.Field("extra"), "DOI")
	return citations.NormalizeDOI(value)
}

func titleID(item connector.ItemData) string {
	return foldText(item.Title)
}

func sameWork(current, next connector.ItemData) bool {
	if a, b := doiOf(current), doiOf(next); a != "" && a == b {
		return true
	}
	a, b := titleID(current), titleID(next)
	return a == "" || b == "" || similarTitles(a, b)
}

func similarTitles(a, b string) bool {
	if a == b {
		return true
	}
	if len([]rune(a)) > len([]rune(b)) {
		a, b = b, a
	}
	if len([]rune(a)) >= shortTitleRunes && strings.HasPrefix(b, a) {
		return true
	}
	short, long := strings.Fields(a), map[string]bool{}
	for _, word := range strings.Fields(b) {
		long[word] = true
	}
	shared := 0
	union := len(long)
	for _, word := range short {
		if long[word] {
			shared++
		} else {
			union++
		}
	}
	return union > 0 && float64(shared)/float64(union) >= similarWordShare
}

func sameTitledWork(current, next connector.ItemData) bool {
	a, b := doiOf(current), doiOf(next)
	if a != "" && b != "" && a != b && !strings.HasPrefix(a, arXivDOIPrefix) && !strings.HasPrefix(b, arXivDOIPrefix) {
		return false
	}
	authorsKnown := len(current.Creators) > 0 && len(next.Creators) > 0
	yearA, yearB := yearOf(current), yearOf(next)
	if len([]rune(titleID(next))) < shortTitleRunes && (!authorsKnown || yearA == 0 || yearB == 0) {
		return false
	}
	if authorsKnown && !sameFamily(current.Creators[0], next.Creators[0]) {
		return false
	}
	return yearA == 0 || yearB == 0 || yearA-yearB <= 1 && yearB-yearA <= 1
}

func sameFamily(a, b connector.Creator) bool {
	if a.LastName != "" && foldText(a.LastName) == foldText(b.LastName) {
		return true
	}
	return unspaced(wholeName(a)) == unspaced(wholeName(b))
}

func yearOf(item connector.ItemData) int {
	iso := bibtex.StrToISO(cite.MultipartToStr(item.Field("date")))
	if len(iso) < 4 {
		return 0
	}
	year := 0
	for _, r := range iso[:4] {
		if r < '0' || r > '9' {
			return 0
		}
		year = year*10 + int(r-'0')
	}
	return year
}
