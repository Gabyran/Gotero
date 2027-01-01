package bibfields

import (
	"maps"
	"strings"
)

type Omitted map[string]bool

func Omit(names ...string) Omitted {
	out := Omitted{}
	for _, list := range names {
		for _, name := range strings.Split(list, ",") {
			if name = strings.ToLower(strings.TrimSpace(name)); name != "" {
				out[name] = true
			}
		}
	}
	if out["url"] {
		out["urldate"] = true
	}
	return out
}

func (o Omitted) For(itemType string) Omitted {
	if !keepsAddress(itemType) {
		return o
	}
	kept := maps.Clone(o)
	delete(kept, "url")
	delete(kept, "urldate")
	return kept
}

func keepsAddress(itemType string) bool {
	switch itemType {
	case "webpage", "blogPost", "forumPost":
		return true
	}
	return false
}
