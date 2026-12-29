package cite

import (
	"maps"
	"strings"
)

func withoutVariables(item map[string]any, names []string) map[string]any {
	omitted := map[string]bool{}
	for _, name := range names {
		omitted[name] = true
	}
	switch item["type"] {
	case "webpage", "post", "post-weblog":
		delete(omitted, "URL")
	}
	if omitted["URL"] {
		omitted["accessed"] = true
	}
	if len(omitted) == 0 {
		return item
	}
	out := maps.Clone(item)
	for name := range omitted {
		delete(out, name)
	}
	note, ok := out["note"].(string)
	if !ok {
		return out
	}
	var kept []string
	for _, line := range strings.Split(note, "\n") {
		name, _, found := strings.Cut(line, ":")
		if !found || !omitted[strings.TrimSpace(name)] {
			kept = append(kept, line)
		}
	}
	if out["note"] = strings.Join(kept, "\n"); len(kept) == 0 {
		delete(out, "note")
	}
	return out
}
